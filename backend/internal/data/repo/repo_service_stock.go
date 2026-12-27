package repo

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

func deleteServiceLineEffects(ctx context.Context, tx *ent.Tx, gid uuid.UUID, now time.Time, parents ...serviceParent) error {
	stock := new(stockEdit)
	for _, parent := range parents {
		if err := guardInstallationLines(ctx, tx.Client(), parent.lines()); err != nil {
			return err
		}
		if err := stock.capture(ctx, tx, gid, parent); err != nil {
			return err
		}
	}
	return stock.apply(ctx, tx, gid, now)
}

func guardInstallationLines(ctx context.Context, db *ent.Client, filters ...predicate.ServiceLine) error {
	return checkInstallationLineBounds(ctx, db, "", "", filters...)
}

func checkInstallationLineBounds(ctx context.Context, db *ent.Client, first, last string, filters ...predicate.ServiceLine) error {
	start := garageinstallationrevision.HasStartLineWith(filters...)
	end := garageinstallationrevision.HasEndLineWith(filters...)
	if first != "" && last != "" {
		start = garageinstallationrevision.And(start, garageinstallationrevision.Or(
			garageinstallationrevision.StartDateLT(first), garageinstallationrevision.StartDateGT(last)))
		end = garageinstallationrevision.And(end, garageinstallationrevision.Or(
			garageinstallationrevision.EndDateLT(first), garageinstallationrevision.EndDateGT(last)))
	}
	linked, err := db.GarageInstallationRevision.Query().Where(garageinstallationrevision.Current(true),
		garageinstallationrevision.Voided(false), garageinstallationrevision.Or(start, end)).Exist(ctx)
	if linked {
		return fmt.Errorf("%w: correct or detach the associated installation before changing this service line", garage.ErrInstallationConflict)
	}
	return err
}

func populateServiceStock(ctx context.Context, db *ent.Client, gid uuid.UUID, lines []ServiceLineView) error {
	ids := make([]uuid.UUID, 0, len(lines))
	uses := make(map[uuid.UUID][]ServiceStockUse)
	for _, line := range lines {
		ids = append(ids, line.ID)
	}
	rows, err := activeServiceStock(ctx, db, gid, ids)
	if err != nil {
		return err
	}
	for _, row := range rows {
		uses[row.SourceLineID] = append(uses[row.SourceLineID], ServiceStockUse{
			ItemID: row.ItemID, Quantity: garage.StockQuantity(-row.Delta).String(), ExistingPurchase: row.PurchaseItemID != nil,
		})
	}
	for i := range lines {
		if items := uses[lines[i].ID]; len(items) > 0 {
			lines[i].Stock = &items
		}
	}
	return populateComponentTargets(ctx, db, gid, lines)
}

type ServiceStockUse struct {
	ItemID           uuid.UUID `json:"itemId"`
	Quantity         string    `json:"quantity"`
	ExistingPurchase bool      `json:"existingPurchase"`
}

type stockEdit struct {
	active  []*ent.GarageStockMovement
	desired []garage.StockUse
	days    map[uuid.UUID]stockServiceDay
}

type stockServiceDay struct {
	value   string
	changed bool
}

func activeServiceStock(ctx context.Context, db *ent.Client, gid uuid.UUID, lines []uuid.UUID) ([]*ent.GarageStockMovement, error) {
	if len(lines) == 0 {
		return nil, nil
	}
	rows, err := db.GarageStockMovement.Query().Where(garagestockmovement.GroupID(gid), garagestockmovement.SourceLineIDIn(lines...)).
		Order(ent.Asc(garagestockmovement.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	reversed := make(map[uuid.UUID]bool)
	for _, row := range rows {
		if row.ReversalOfID != nil {
			reversed[*row.ReversalOfID] = true
		}
	}
	return slices.DeleteFunc(rows, func(row *ent.GarageStockMovement) bool { return row.Delta >= 0 || reversed[row.ID] }), nil
}

func (edit *stockEdit) capture(ctx context.Context, tx *ent.Tx, gid uuid.UUID, p serviceParent) error {
	ids, err := tx.ServiceLine.Query().Where(p.lines()).IDs(ctx)
	if err != nil {
		return err
	}
	rows, err := activeServiceStock(ctx, tx.Client(), gid, ids)
	if err != nil {
		return err
	}
	edit.active = append(edit.active, rows...)
	return nil
}

func (edit *stockEdit) add(ctx context.Context, tx *ent.Tx, p serviceParent, inputs []ServiceLineInput, day string, dateChanged bool) error {
	if len(edit.active) == 0 && !slices.ContainsFunc(inputs, func(line ServiceLineInput) bool { return line.Stock != nil }) {
		return nil
	}
	lines, err := tx.ServiceLine.Query().Where(p.lines()).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return err
	}
	for i, input := range inputs {
		if err := edit.addLine(lines[i].ID, input); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if edit.days == nil {
			edit.days = make(map[uuid.UUID]stockServiceDay)
		}
		edit.days[lines[i].ID] = stockServiceDay{value: day, changed: dateChanged}
	}
	return nil
}

func (edit *stockEdit) addLine(id uuid.UUID, input ServiceLineInput) error {
	if input.Stock == nil {
		for _, row := range edit.active {
			if row.SourceLineID == id {
				if row.PurchaseItemID != nil && input.PartsMinor != nil && *input.PartsMinor != 0 {
					return fmt.Errorf("%w: record separately billed parts on a separate line from previously purchased stock", garage.ErrStockInput)
				}
				edit.desired = append(edit.desired, garage.StockUse{LineID: id, ItemID: row.ItemID,
					Quantity: garage.StockQuantity(-row.Delta), PurchaseItem: optionalID(row.PurchaseItemID)})
			}
		}
		return nil
	}
	if len(*input.Stock) > 25 {
		return fmt.Errorf("%w: record up to 25 stock items per service line", garage.ErrStockInput)
	}
	for _, use := range *input.Stock {
		quantity, err := garage.ParseStockQuantity(use.Quantity)
		if err != nil {
			return err
		}
		if use.ExistingPurchase && input.PartsMinor != nil && *input.PartsMinor != 0 {
			return fmt.Errorf("%w: record separately billed parts on a separate line from previously purchased stock", garage.ErrStockInput)
		}
		planned := garage.StockUse{LineID: id, ItemID: use.ItemID, Quantity: quantity}
		if use.ExistingPurchase {
			planned.PurchaseItem = use.ItemID
		}
		edit.desired = append(edit.desired, planned)
	}
	return nil
}

func (edit *stockEdit) apply(ctx context.Context, tx *ent.Tx, gid uuid.UUID, now time.Time) error {
	if len(edit.active) == 0 && len(edit.desired) == 0 {
		return nil
	}
	previous, items, err := edit.loadStockItems(ctx, tx, gid)
	if err != nil {
		return err
	}
	balances := make(map[uuid.UUID]garage.StockQuantity, len(items))
	for id, item := range items {
		quantity, err := garage.StockQuantityFromInventory(item.Quantity)
		if err != nil {
			return err
		}
		balances[id] = quantity
	}
	plan, err := garage.PlanStockMovements(balances, previous, edit.desired)
	if err != nil {
		return err
	}
	if err := edit.validateNewMovements(ctx, tx.Client(), gid, items, plan.Movements); err != nil {
		return err
	}
	for _, use := range edit.desired {
		if day := edit.days[use.LineID]; day.changed {
			if err := validateStockSaleDay(items[use.ItemID], day.value); err != nil {
				return err
			}
		}
	}
	for id, balance := range plan.Balances {
		if err := rejectCableProfiles(ctx, tx.Client(), gid, entity.ID(id)); err != nil {
			return err
		}
		quantity, err := balance.InventoryQuantity()
		if err != nil {
			return err
		}
		if err := tx.Entity.UpdateOneID(id).SetQuantity(quantity).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
	}
	return edit.record(ctx, tx, gid, now, plan.Movements)
}

func (edit *stockEdit) validateNewMovements(ctx context.Context, db *ent.Client, gid uuid.UUID, items map[uuid.UUID]*ent.Entity, movements []garage.StockMovement) error {
	var used []uuid.UUID
	for _, movement := range movements {
		used = append(used, movement.ItemID)
		if movement.Delta > 0 {
			continue
		}
		item := items[movement.ItemID]
		if item.Archived {
			return fmt.Errorf("%w: archived items cannot supply new debits", garage.ErrStockConflict)
		}
		if day := edit.days[movement.LineID]; !day.changed {
			if err := validateStockSaleDay(item, day.value); err != nil {
				return err
			}
		}
		if movement.PurchaseItem != uuid.Nil && !garage.HasInventoryDate(item.PurchaseDate) && item.PurchasePrice <= 0 {
			return fmt.Errorf("%w: record the stock item's purchase before referencing it", garage.ErrStockInput)
		}
	}
	if len(used) == 0 {
		return nil
	}
	count, err := garageHistoryCount(ctx, db, gid, used...)
	if count > 0 {
		return fmt.Errorf("%w: a tracked physical item cannot be used as disposable stock", garage.ErrStockConflict)
	}
	return err
}

func validateStockSaleDay(item *ent.Entity, day string) error {
	if itemLifecycle(item) == garage.Former && (day == "" || (dispositionLastDay(item) != "" && day > dispositionLastDay(item))) {
		return fmt.Errorf("%w: stock must be available on the service date", garage.ErrStockConflict)
	}
	return nil
}

func checkReconciledStockDay(ctx context.Context, tx *ent.Tx, gid uuid.UUID, p serviceParent, day string) error {
	stock := new(stockEdit)
	if err := stock.capture(ctx, tx, gid, p); err != nil {
		return err
	}
	if len(stock.active) == 0 {
		return nil
	}
	_, items, err := stock.loadStockItems(ctx, tx, gid)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := validateStockSaleDay(item, day); err != nil {
			return err
		}
	}
	return nil
}

func (edit *stockEdit) loadStockItems(ctx context.Context, tx *ent.Tx, gid uuid.UUID) ([]garage.StockMovement, map[uuid.UUID]*ent.Entity, error) {
	previous := make([]garage.StockMovement, 0, len(edit.active))
	ids := make(map[uuid.UUID]bool)
	for _, use := range edit.desired {
		ids[use.ItemID] = true
	}
	for _, row := range edit.active {
		ids[row.ItemID] = true
		previous = append(previous, garage.StockMovement{ID: row.ID, LineID: row.SourceLineID, ItemID: row.ItemID,
			Delta: garage.StockQuantity(row.Delta), PurchaseItem: optionalID(row.PurchaseItemID)})
	}
	selected := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		selected = append(selected, id)
	}
	rows, err := tx.Entity.Query().Where(entity.IDIn(selected...), entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false))).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) != len(selected) {
		return nil, nil, &ent.NotFoundError{}
	}
	items := make(map[uuid.UUID]*ent.Entity, len(rows))
	for _, item := range rows {
		items[item.ID] = item
	}
	return previous, items, nil
}

func (edit *stockEdit) record(ctx context.Context, tx *ent.Tx, gid uuid.UUID, now time.Time, movements []garage.StockMovement) error {
	for _, movement := range movements {
		b := tx.GarageStockMovement.Create().SetGroupID(gid).SetItemID(movement.ItemID).
			SetSourceLineID(movement.LineID).SetDelta(int64(movement.Delta)).SetCreatedAt(now).SetUpdatedAt(now)
		if movement.PurchaseItem != uuid.Nil {
			b.SetPurchaseItemID(movement.PurchaseItem)
		}
		if movement.ReversalOf != uuid.Nil {
			b.SetReversalOfID(movement.ReversalOf)
			lineExists, err := tx.ServiceLine.Query().Where(serviceline.ID(movement.LineID)).Exist(ctx)
			if err != nil {
				return err
			}
			if lineExists {
				b.SetLineID(movement.LineID)
			}
		} else {
			b.SetLineID(movement.LineID)
		}
		if err := b.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
