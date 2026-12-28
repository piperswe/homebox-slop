package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecompatibilityevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

var partRestoreChecks = []serviceRestoreCheck{
	{"installation ownership", `SELECT COUNT(*) FROM garage_installations i JOIN entities part ON part.id = i.part_id
		JOIN entities host ON host.id = i.host_id JOIN entity_types pt ON pt.id = part.entity_type_entities
		JOIN entity_types ht ON ht.id = host.entity_type_entities WHERE i.group_id = ? AND
		(part.group_entities <> i.group_id OR host.group_entities <> i.group_id OR pt.is_location OR ht.is_location OR part.quantity <> 1 OR host.quantity <> 1)`},
	{"installation revision", `SELECT COUNT(*) FROM garage_installation_revisions r
		JOIN garage_installations i ON i.id = r.installation_id JOIN garage_installation_actions a ON a.id = r.action_id
		LEFT JOIN equipment_roles ro ON ro.id = r.role_id LEFT JOIN entities adapter ON adapter.id = r.adapter_id
		LEFT JOIN entity_types adt ON adt.id = adapter.entity_type_entities
		WHERE i.group_id = ? AND (a.group_id <> i.group_id OR (ro.id IS NOT NULL AND ro.entity_id <> i.host_id)
		OR (adapter.id IS NOT NULL AND (adapter.group_entities <> i.group_id OR adapter.id IN (i.host_id, i.part_id) OR adapter.quantity <> 1 OR adt.id IS NULL OR adt.is_location))
		OR (r.revision > 1 AND NOT EXISTS (SELECT 1 FROM garage_installation_revisions p WHERE p.installation_id = i.id AND p.revision = r.revision - 1))
		OR (r."current" AND EXISTS (SELECT 1 FROM garage_installation_revisions newer WHERE newer.installation_id = i.id AND newer.revision > r.revision)))`},
	{"installation undo", `SELECT COUNT(*) FROM garage_installation_actions a LEFT JOIN garage_installation_actions old ON old.id = a.undo_of_id
		WHERE a.group_id = ? AND ((a.kind = 'undo') <> (old.id IS NOT NULL) OR (old.id IS NOT NULL AND (old.group_id <> a.group_id OR old.kind <> 'change'))
		OR NOT EXISTS (SELECT 1 FROM garage_installation_revisions r WHERE r.action_id = a.id))`},
	{"installation reading", `SELECT COUNT(*) FROM garage_installation_readings link
		JOIN garage_installation_revisions r ON r.id = link.revision_id JOIN garage_installations i ON i.id = r.installation_id
		JOIN usage_readings rd ON rd.id = link.reading_id JOIN usage_meters m ON m.id = link.meter_id JOIN entities item ON item.id = m.entity_id
		WHERE i.group_id = ? AND (item.group_entities <> i.group_id OR rd.meter_id <> m.id OR (link.boundary = 'end' AND r.end_date = ''))`},
	{"physical service target", `SELECT COUNT(*) FROM garage_service_components c JOIN entities part ON part.id = c.part_id
		JOIN service_lines l ON l.id = c.line_id LEFT JOIN service_visits v ON v.id = l.visit_id
		LEFT JOIN historical_events h ON h.id = l.historical_event_id LEFT JOIN garage_installations i ON i.id = c.installation_id
		WHERE c.group_id = ? AND (part.group_entities <> c.group_id OR part.quantity <> 1 OR COALESCE(v.group_id, h.group_id) <> c.group_id
		OR (i.id IS NOT NULL AND (i.group_id <> c.group_id OR i.part_id <> c.part_id))
		OR (i.id IS NULL AND c.part_id <> COALESCE(v.entity_id,h.entity_id)))`},
	{"compatibility ownership", `SELECT COUNT(*) FROM garage_compatibility_evidences e JOIN entities part ON part.id = e.part_id
		JOIN equipment_roles r ON r.id = e.role_id JOIN entities host ON host.id = r.entity_id
		JOIN entity_types pt ON pt.id = part.entity_type_entities JOIN entity_types ht ON ht.id = host.entity_type_entities
		LEFT JOIN entities adapter ON adapter.id = e.adapter_id LEFT JOIN entity_types at ON at.id = adapter.entity_type_entities
		WHERE e.group_id = ? AND (part.group_entities <> e.group_id OR host.group_entities <> e.group_id OR
		part.id = host.id OR part.quantity <> 1 OR host.quantity <> 1 OR pt.is_location OR ht.is_location
		OR (adapter.id IS NOT NULL AND (adapter.group_entities <> e.group_id OR adapter.quantity <> 1 OR
			adapter.id IN (part.id, host.id) OR at.id IS NULL OR at.is_location)))`},
	{"stock ownership or reversal", `SELECT COUNT(*) FROM garage_stock_movements m JOIN entities e ON e.id = m.item_id
		JOIN entity_types t ON t.id = e.entity_type_entities LEFT JOIN garage_stock_movements orig ON orig.id = m.reversal_of_id
		LEFT JOIN service_lines l ON l.id = m.line_id LEFT JOIN service_visits v ON v.id = l.visit_id LEFT JOIN historical_events h ON h.id = l.historical_event_id
		WHERE m.group_id = ? AND (e.group_entities <> m.group_id OR t.is_location OR (m.purchase_item_id IS NOT NULL AND m.purchase_item_id <> m.item_id)
		OR (l.id IS NOT NULL AND (l.id <> m.source_line_id OR COALESCE(v.group_id,h.group_id) <> m.group_id))
		OR (m.delta > 0 AND (orig.id IS NULL OR orig.delta <> -m.delta OR orig.group_id <> m.group_id OR orig.item_id <> m.item_id OR orig.source_line_id <> m.source_line_id
		OR (orig.purchase_item_id IS NULL) <> (m.purchase_item_id IS NULL)))
		OR (m.delta < 0 AND m.line_id IS NULL AND NOT EXISTS (SELECT 1 FROM garage_stock_movements undo WHERE undo.reversal_of_id = m.id)))`},
	{"duplicate live stock debit", `SELECT COUNT(*) FROM (SELECT m.source_line_id, m.item_id FROM garage_stock_movements m
		WHERE m.group_id = ? AND m.delta < 0 AND NOT EXISTS (SELECT 1 FROM garage_stock_movements undo WHERE undo.reversal_of_id = m.id)
		GROUP BY m.source_line_id, m.item_id HAVING COUNT(*) > 1) duplicates`},
}

func ValidateRestoredParts(ctx context.Context, tx *sql.Tx, dial string, gid uuid.UUID) error {
	for _, check := range partRestoreChecks {
		query := check.sql
		if dial == dialect.Postgres {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var invalid int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&invalid); err != nil {
			return err
		}
		if invalid != 0 {
			return fmt.Errorf("invalid %s", check.label)
		}
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dial, "3"), entsql.Conn{ExecQuerier: tx})))
	if err := validateRestoredInstallationHistory(ctx, db, gid); err != nil {
		return err
	}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return err
	}
	if err := validateInstallationPositions(ctx, db, states, serviceRestoredLastDay); err != nil {
		return err
	}
	if err := validateRestoredWheels(ctx, db, gid, states); err != nil {
		return err
	}
	if err := validateInstallationEvidence(ctx, db, gid, states, nil); err != nil {
		return err
	}
	if err := checkComponentInstallations(ctx, db, gid, states); err != nil {
		return err
	}
	if err := validateRestoredComponents(ctx, db, gid); err != nil {
		return err
	}
	if err := validateRestoredCompatibility(ctx, db, gid); err != nil {
		return err
	}
	return validateRestoredStockBalances(ctx, db, gid)
}

func validateRestoredComponents(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.GarageComponent.Query().Where(garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)))).WithPriorUsage().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		input := ComponentInput{
			Kind: string(row.Kind), Origin: garage.ComponentOrigin(row.Origin), Confidence: string(row.Confidence), Source: row.Source,
			OriginalHostID: row.OriginalHostID, DesignatedHostID: row.DesignatedHostID,
		}
		for _, prior := range row.Edges.PriorUsage {
			input.PriorUsage = append(input.PriorUsage, ComponentPriorUsage{
				Measure: prior.Measure, Value: prior.RawValue, Unit: prior.RawUnit, Dimension: garage.Dimension(prior.Dimension),
			})
		}
		if err := validateComponentInput(row.PartID, input); err != nil {
			return err
		}
		if _, err := serviceItem(ctx, db, gid, row.PartID); err != nil {
			return err
		}
		if row.OriginalHostID != nil {
			if _, err := serviceItem(ctx, db, gid, *row.OriginalHostID); err != nil {
				return err
			}
		}
		if row.DesignatedHostID != nil {
			if _, err := serviceItem(ctx, db, gid, *row.DesignatedHostID); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRestoredCompatibility(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.GarageCompatibilityEvidence.Query().Where(garagecompatibilityevidence.GroupID(gid)).WithRole().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		value := garage.CompatibilityEvidence{PartID: row.PartID, HostID: row.Edges.Role.EntityID, PositionID: row.RoleID,
			AdapterID: optionalID(row.AdapterID), State: garage.CompatibilityState(row.State), Source: string(row.Source),
			Reference: row.Reference, Constraints: row.Constraints}
		if err := value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func validateRestoredStockBalances(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	items, err := db.GarageStockMovement.Query().Where(garagestockmovement.GroupID(gid)).QueryItem().All(ctx)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		if _, err := garage.StockQuantityFromInventory(item.Quantity); err != nil {
			return err
		}
	}
	count, err := garageHistoryCount(ctx, db, gid, ids...)
	if count > 0 {
		return fmt.Errorf("%w: a tracked physical component is recorded as disposable stock", garage.ErrStockConflict)
	}
	return err
}
