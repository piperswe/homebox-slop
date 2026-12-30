package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// Product barcodes were once kept in a custom field named
// ProductBarcodeFieldName. They now live in entities.product_barcode. A
// collection that predates the column is moved over once, and after that a
// custom field with that name is an ordinary custom field.

// MoveLegacyBarcodes moves a collection's barcodes out of the old custom
// field, in one transaction. It does nothing for a collection already moved.
// It returns how many items it changed.
func (r *EntityRepository) MoveLegacyBarcodes(ctx context.Context, gid uuid.UUID) (int, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := MoveLegacyBarcodesTx(ctx, tx.Client(), gid)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// MoveLegacyBarcodesAtStartup moves every collection that has not been moved.
// Collections made after the column existed are marked moved when they are
// created, so this finds only older ones, once each.
func (r *EntityRepository) MoveLegacyBarcodesAtStartup(ctx context.Context) (map[uuid.UUID]int, error) {
	ids, err := r.db.Group.Query().Where(group.LegacyBarcodesMovedAtIsNil()).IDs(ctx)
	if err != nil {
		return nil, err
	}
	moved := map[uuid.UUID]int{}
	var failed error
	for _, gid := range ids {
		// One collection that cannot be moved does not hold up the others.
		// Its marker stays unset, so the next start tries it again.
		n, err := r.MoveLegacyBarcodes(ctx, gid)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("collection %s: %w", gid, err))
			continue
		}
		if n > 0 {
			moved[gid] = n
		}
	}
	return moved, failed
}

// sqlTxDriver runs Ent on a database/sql transaction that the caller owns.
// Ent opens a transaction of its own for some writes. Here that is the
// caller's transaction again, and committing or rolling it back is left to
// the caller.
type sqlTxDriver struct {
	entsql.Conn
	dialect string
}

func (d sqlTxDriver) Dialect() string                        { return d.dialect }
func (d sqlTxDriver) Tx(context.Context) (dialect.Tx, error) { return d, nil }
func (d sqlTxDriver) Commit() error                          { return nil }
func (d sqlTxDriver) Rollback() error                        { return nil }
func (d sqlTxDriver) Close() error                           { return nil }

// RestoreLegacyBarcodes runs inside the transaction of a backup restore. An
// archive older than the barcode column carries barcodes in the custom field,
// so the collection is moved again, whatever its marker said. A newer archive
// has nothing to move, and the collection is marked moved.
func RestoreLegacyBarcodes(ctx context.Context, tx *sql.Tx, driver string, gid uuid.UUID, legacyArchive bool) error {
	client := ent.NewClient(ent.Driver(sqlTxDriver{Conn: entsql.Conn{ExecQuerier: tx}, dialect: driver}))
	if !legacyArchive {
		return client.Group.Update().Where(group.ID(gid), group.LegacyBarcodesMovedAtIsNil()).
			SetLegacyBarcodesMovedAt(time.Now().UTC()).Exec(ctx)
	}
	if err := client.Group.Update().Where(group.ID(gid)).ClearLegacyBarcodesMovedAt().Exec(ctx); err != nil {
		return err
	}
	_, err := MoveLegacyBarcodesTx(ctx, client, gid)
	return err
}

// MoveLegacyBarcodesTx is MoveLegacyBarcodes on a client the caller has in a
// transaction, so the move commits or rolls back with the caller's work.
//
// For each item with fields named ProductBarcodeFieldName:
//   - A text field whose value is a valid code, when the item's barcode is
//     empty and every such field of the item gives the same code, or when
//     the item's barcode already is that code, is removed and the code is
//     the item's barcode.
//   - Every other field is renamed to LegacyProductBarcodeFieldName and
//     keeps its type and value: a field of another type, an empty or invalid
//     value, codes that disagree, or a code that differs from the item's.
//
// The changes are recorded in history as made by the system. The collection
// is marked moved in the same transaction.
func MoveLegacyBarcodesTx(ctx context.Context, client *ent.Client, gid uuid.UUID) (int, error) {
	// Claiming the marker first makes a second run wait and then find it set.
	claimed, err := client.Group.Update().Where(group.ID(gid), group.LegacyBarcodesMovedAtIsNil()).
		SetLegacyBarcodesMovedAt(time.Now().UTC()).Save(ctx)
	if err != nil || claimed == 0 {
		return 0, err
	}
	fields, err := client.EntityField.Query().
		Where(entityfield.Name(ProductBarcodeFieldName), entityfield.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		WithEntity(func(q *ent.EntityQuery) { q.Select(entity.FieldID, entity.FieldProductBarcode) }).
		Order(ent.Asc(entityfield.FieldCreatedAt), ent.Asc(entityfield.FieldID)).
		All(ctx)
	if err != nil {
		return 0, err
	}
	byItem := map[uuid.UUID][]*ent.EntityField{}
	var order []uuid.UUID
	for _, field := range fields {
		item := field.Edges.Entity
		if item == nil {
			continue
		}
		if _, seen := byItem[item.ID]; !seen {
			order = append(order, item.ID)
		}
		byItem[item.ID] = append(byItem[item.ID], field)
	}
	quiet := WithoutHistory(ctx)
	for _, id := range order {
		if err := moveItemBarcode(ctx, quiet, client, gid, byItem[id]); err != nil {
			return 0, err
		}
	}
	return len(order), nil
}

// moveItemBarcode moves or renames the legacy fields of one item.
func moveItemBarcode(ctx, quiet context.Context, client *ent.Client, gid uuid.UUID, fields []*ent.EntityField) error {
	item := fields[0].Edges.Entity
	native := item.ProductBarcode
	target := native
	if canonical, ok := gtin.Parse(native); ok {
		target = canonical
	}
	codes := make([]string, len(fields))
	agreed, agree := "", true
	for i, field := range fields {
		if field.Type != entityfield.TypeText {
			continue
		}
		code, ok := gtin.Parse(field.TextValue)
		if !ok {
			continue
		}
		codes[i] = code
		if agreed == "" {
			agreed = code
		} else if agreed != code {
			agree = false
		}
	}
	if native == "" && agree {
		target = agreed
	}

	var rows []historyRow
	var consumed, renamed []uuid.UUID
	for i, field := range fields {
		snap := &fieldSnapshot{row: field, entity: item.ID}
		was := customFieldValue(field)
		if codes[i] != "" && codes[i] == target {
			consumed = append(consumed, field.ID)
			rows = append(rows, fieldRow(snap, gid, was, historyNull))
			continue
		}
		renamed = append(renamed, field.ID)
		after := *field
		after.Name = LegacyProductBarcodeFieldName
		rows = append(rows, fieldRow(&fieldSnapshot{row: &after, entity: item.ID}, gid, was, customFieldValue(&after)))
	}
	if native == "" && target != "" && len(consumed) > 0 {
		if err := client.Entity.UpdateOneID(item.ID).SetProductBarcode(target).Exec(quiet); err != nil {
			return err
		}
		rows = append(rows, historyRow{
			entityID: item.ID, groupID: gid, kind: HistoryFieldKind, field: historyColumns[entity.FieldProductBarcode],
			old: historyJSON(""), new: historyJSON(target),
		})
	}
	if len(consumed) > 0 {
		if _, err := client.EntityField.Delete().Where(entityfield.IDIn(consumed...)).Exec(quiet); err != nil {
			return err
		}
	}
	if len(renamed) > 0 {
		if err := client.EntityField.Update().Where(entityfield.IDIn(renamed...)).
			SetName(LegacyProductBarcodeFieldName).Exec(quiet); err != nil {
			return err
		}
	}
	// One change set per item, written by the system whoever started the run.
	own := context.WithValue(ctx, changeSetCtxKey{}, &changeSet{id: uuid.New(), creating: map[uuid.UUID]struct{}{}})
	return writeHistoryRows(WithActor(own, Actor{Kind: ActorSystem}), client.ItemHistory, rows)
}

// CopyBarcodesFromField copies the value of the custom field named field
// into the barcode of every item that has none. It returns how many items it
// changed. A value that is not a valid product barcode is skipped, and so is
// an item whose fields of that name give different codes. The custom field
// is left as it is.
func (r *EntityRepository) CopyBarcodesFromField(ctx context.Context, gid uuid.UUID, field string) (int, error) {
	field = strings.TrimSpace(field)
	if field == "" {
		return 0, validate.NewFieldErrors(validate.NewFieldError("field", "is required"))
	}
	ctx = withChangeSet(ctx)
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	fields, err := tx.EntityField.Query().
		Where(
			entityfield.Name(field), entityfield.TypeEQ(entityfield.TypeText),
			entityfield.HasEntityWith(entity.HasGroupWith(group.ID(gid)), entity.ProductBarcode("")),
		).
		WithEntity(func(q *ent.EntityQuery) { q.Select(entity.FieldID) }).
		Order(ent.Asc(entityfield.FieldCreatedAt), ent.Asc(entityfield.FieldID)).
		All(ctx)
	if err != nil {
		return 0, err
	}
	codes := map[uuid.UUID]string{}
	conflict := map[uuid.UUID]bool{}
	var order []uuid.UUID
	for _, row := range fields {
		item := row.Edges.Entity
		if item == nil {
			continue
		}
		code, ok := gtin.Parse(row.TextValue)
		if !ok {
			continue
		}
		switch known, seen := codes[item.ID]; {
		case !seen:
			codes[item.ID] = code
			order = append(order, item.ID)
		case known != code:
			conflict[item.ID] = true
		}
	}
	copied := 0
	for _, id := range order {
		if conflict[id] {
			continue
		}
		if err := tx.Entity.UpdateOneID(id).SetProductBarcode(codes[id]).Exec(ctx); err != nil {
			return 0, err
		}
		copied++
	}
	return copied, tx.Commit()
}
