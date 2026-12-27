package repo

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceoperationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const serviceRestoredLastDay = "9999-12-31"

// ValidateRestoredService runs in the archive transaction after UUID remapping.
// Foreign keys check existence. These joins check ownership and relationships
// between rows whose IDs have all been remapped into the same collection.
func ValidateRestoredService(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	if err := validateServiceRestoreReferences(ctx, tx, dbDialect, gid); err != nil {
		return err
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return err
	}
	return validateServiceRestoreValues(ctx, db, g)
}

type serviceRestoreCheck struct {
	label string
	sql   string
}

var serviceRestoreChecks = []serviceRestoreCheck{
	{"visit item, entry or reading", `SELECT COUNT(*) FROM service_visits v
		JOIN maintenance_entries me ON me.id = v.entry_id JOIN entities e ON e.id = v.entity_id
		JOIN entity_types t ON t.id = e.entity_type_entities
		LEFT JOIN usage_readings ur ON ur.id = v.reading_id LEFT JOIN usage_meters m ON m.id = ur.meter_id
		LEFT JOIN garage_providers p ON p.id = v.provider_id WHERE v.group_id = ?
		AND (me.entity_id <> v.entity_id OR e.group_entities <> v.group_id OR e.quantity <> 1 OR t.is_location
		OR (m.id IS NOT NULL AND (m.entity_id <> v.entity_id OR m.mode <> 'counter'))
		OR (p.id IS NOT NULL AND p.group_id <> v.group_id))`},
	{"historical item or reconciliation", `SELECT COUNT(*) FROM historical_events h
		JOIN entities e ON e.id = h.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		LEFT JOIN service_visits v ON v.id = h.reconciled_visit_id LEFT JOIN garage_providers p ON p.id = h.provider_id
		WHERE h.group_id = ? AND (e.group_entities <> h.group_id OR e.quantity <> 1 OR t.is_location
		OR (p.id IS NOT NULL AND p.group_id <> h.group_id) OR (v.id IS NOT NULL AND
		(v.entity_id <> h.entity_id OR v.group_id <> h.group_id OR v.payer <> h.payer OR v.cost_kind <> h.cost_kind
		OR COALESCE(v.total_minor,-1) <> COALESCE(h.total_minor,-1)
		OR EXISTS (SELECT 1 FROM service_lines l WHERE l.historical_event_id = h.id))))`},
	{"component item", `SELECT COUNT(*) FROM equipment_roles r JOIN entities e ON e.id = r.entity_id
		JOIN entity_types t ON t.id = e.entity_type_entities WHERE e.group_entities = ? AND (e.quantity <> 1 OR t.is_location)`},
	{"service line references", `SELECT COUNT(*) FROM service_lines l LEFT JOIN service_visits v ON v.id = l.visit_id
		LEFT JOIN historical_events h ON h.id = l.historical_event_id LEFT JOIN equipment_roles r ON r.id = l.role_id
		LEFT JOIN service_operation_revisions o ON o.id = l.custom_revision_id
		WHERE COALESCE(v.group_id, h.group_id) = ? AND
		((r.id IS NOT NULL AND r.entity_id <> COALESCE(v.entity_id, h.entity_id))
		OR (o.id IS NOT NULL AND (o.group_id <> COALESCE(v.group_id, h.group_id) OR o.key <> l.operation_key
		OR o.revision <> l.operation_revision OR o.definition <> l.definition))
		OR ((o.id IS NULL) <> (l.operation_key NOT LIKE 'custom.%')))`},
	{"receipt details used as completed work", `SELECT COUNT(*) FROM service_lines l
		LEFT JOIN service_visits v ON v.id = l.visit_id
		LEFT JOIN historical_events h ON h.id = l.historical_event_id
		WHERE COALESCE(v.group_id, h.group_id) = ? AND l.operation_key LIKE 'receipt.%'
		AND (
			EXISTS (SELECT 1 FROM schedule_completions c WHERE c.line_id = l.id)
			OR EXISTS (SELECT 1 FROM schedule_decisions d WHERE d.baseline_line_id = l.id)
			OR EXISTS (SELECT 1 FROM service_appointment_targets a WHERE a.performed_line_id = l.id OR a.baseline_line_id = l.id)
			OR EXISTS (SELECT 1 FROM garage_deadlines d WHERE d.baseline_line_id = l.id)
			OR EXISTS (SELECT 1 FROM catalog_component_observations o WHERE o.accounted_line_id = l.id)
			OR EXISTS (SELECT 1 FROM catalog_observation_lines o WHERE o.line_id = l.id)
			OR EXISTS (SELECT 1 FROM garage_wheel_measurements w WHERE w.line_id = l.id)
			OR EXISTS (SELECT 1 FROM garage_installation_revisions i WHERE i.start_line_id = l.id OR i.end_line_id = l.id)
			OR EXISTS (SELECT 1 FROM garage_stock_movements m WHERE m.line_id = l.id OR m.source_line_id = l.id)
			OR EXISTS (SELECT 1 FROM garage_service_components c WHERE c.line_id = l.id)
		)`},
	{"invoice allocation", `SELECT COUNT(*) FROM service_invoices i LEFT JOIN garage_providers p ON p.id = i.provider_id
		WHERE i.group_id = ? AND (i.total_minor IS NULL OR i.price_currency IS NULL OR (p.id IS NOT NULL AND p.group_id <> i.group_id)
		OR (SELECT COUNT(*) FROM invoice_allocations a WHERE a.invoice_id = i.id) < 2
		OR (SELECT COUNT(*) FROM invoice_allocations a WHERE a.invoice_id = i.id) <>
			(SELECT COUNT(DISTINCT v.entity_id) FROM invoice_allocations a JOIN service_visits v ON v.id = a.visit_id WHERE a.invoice_id = i.id)
		OR i.total_minor <> (SELECT SUM(a.amount_minor) FROM invoice_allocations a WHERE a.invoice_id = i.id)
		OR EXISTS (SELECT 1 FROM invoice_allocations a JOIN service_visits v ON v.id = a.visit_id WHERE a.invoice_id = i.id AND
			(v.group_id <> i.group_id OR v.total_minor IS NULL OR v.total_minor <> a.amount_minor
			OR v.cost_kind NOT IN ('actual', 'no_charge') OR v.currency_exponent <> i.currency_exponent
			OR COALESCE(v.transaction_currency, v.price_currency) <> COALESCE(i.transaction_currency, i.price_currency))))`},
	{"service evidence attachment", `SELECT COUNT(*) FROM service_evidences d
		JOIN attachments a ON a.id = d.attachment_id LEFT JOIN entities e ON e.id = a.entity_attachments
		LEFT JOIN service_visits v ON v.id = d.visit_id LEFT JOIN historical_events h ON h.id = d.historical_event_id
		LEFT JOIN service_invoices i ON i.id = d.invoice_id WHERE COALESCE(v.group_id,h.group_id,i.group_id) = ?
		AND (e.id IS NULL OR e.group_entities <> COALESCE(v.group_id,h.group_id,i.group_id) OR a.type = 'thumbnail')`},
}

func validateServiceRestoreReferences(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	for _, check := range serviceRestoreChecks {
		query := check.sql
		if dialect == "postgres" {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var count int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("invalid %s", check.label)
		}
	}
	return nil
}

func validateServiceRestoreValues(ctx context.Context, db *ent.Client, g *ent.Group) error {
	for _, v := range []struct {
		label    string
		validate func() error
	}{
		{"invoice details", func() error { return validateRestoredInvoiceDetails(ctx, db, g.ID) }},
		{"service packages", func() error { return validateRestoredPackages(ctx, db, g.ID) }},
		{"operations", func() error { return validateRestoredOperations(ctx, db, g.ID) }},
		{"visits", func() error { return validateRestoredVisits(ctx, db, g) }},
		{"historical events", func() error { return validateRestoredHistorical(ctx, db, g) }},
	} {
		if err := v.validate(); err != nil {
			return fmt.Errorf("%s: %w", v.label, err)
		}
	}
	return nil
}

func validateRestoredOperations(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.ServiceOperationRevision.Query().Where(serviceoperationrevision.GroupID(gid)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		d, err := decodeServiceDefinition(row.Definition)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(d.Key, "custom.") || d.Key != row.Key || d.Revision != row.Revision {
			return garage.ErrServiceInput
		}
	}
	return nil
}

func validateRestoredVisits(ctx context.Context, db *ent.Client, g *ent.Group) error {
	rows, err := db.ServiceVisit.Query().Where(servicevisit.GroupID(g.ID)).WithEntry().WithReading().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		entry := row.Edges.Entry
		day := types.DateFromDBTime(entry.Date).String()
		// A later sale-date correction does not invalidate already recorded history.
		if !garage.ValidServiceDay(day) {
			return fmt.Errorf("%w: invalid stored completion date", garage.ErrServiceInput)
		}
		if row.Edges.Reading != nil && day != row.Edges.Reading.ObservedDate {
			return ErrServiceReading
		}
		cost := visitStoredCost(row)
		if err := cost.ValidateTransaction(g.Currency); err != nil {
			return err
		}
		if math.Abs(entry.Cost-cost.LegacyCostIn(g.Currency, row.CurrencyExponent)) > 0.000001 {
			return fmt.Errorf("%w: mirrored cost differs from the visit", garage.ErrServiceInput)
		}
		if err := validateRestoredLines(ctx, db, serviceParent{visit: &row.ID}, row.TotalMinor); err != nil {
			return err
		}
	}
	return nil
}

func validateRestoredHistorical(ctx context.Context, db *ent.Client, g *ent.Group) error {
	rows, err := db.HistoricalEvent.Query().Where(historicalevent.GroupID(g.ID)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		h := historicalSummary(row)
		in := HistoricalServiceInput{Title: h.Title, Notes: h.Notes, HistoricalDate: h.HistoricalDate, ServiceCost: h.ServiceCost,
			Confidence: h.Confidence, Provenance: h.Provenance, ReadingUnit: h.ReadingUnit, ReportedReading: h.ReportedReading}
		if err := validateHistorical(in, serviceRestoredLastDay, g.Currency); err != nil {
			return err
		}
		if err := validateRestoredLines(ctx, db, serviceParent{history: &row.ID}, row.TotalMinor); err != nil {
			return err
		}
	}
	return nil
}

func validateRestoredLines(ctx context.Context, db *ent.Client, p serviceParent, total *int64) error {
	rows, err := db.ServiceLine.Query().Where(p.lines()).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return err
	}
	lines, err := mapServiceLines(rows)
	if err != nil {
		return err
	}
	if len(lines) > 100 {
		return garage.ErrServiceInput
	}
	var totals garage.ServiceLineTotals
	for index, line := range lines {
		row := rows[index]
		if row.Action != line.Definition.Action || row.Effect != line.Definition.Effect || row.Category != line.Definition.Category {
			return fmt.Errorf("%w: service line semantics differ from its definition", garage.ErrServiceInput)
		}
		if line.Definition.Key != line.OperationKey || line.Definition.Revision != line.OperationRevision ||
			!garage.ServiceText(line.Notes, 1500, false) {
			return garage.ErrServiceInput
		}
		if err := line.Definition.ValidateAnswers(line.Answers); err != nil {
			return err
		}
		amount, err := line.Total()
		if err != nil {
			return err
		}
		if garage.IsReceiptDetail(line.OperationKey) {
			detail, ok := garage.ReceiptDetailByKey(line.OperationKey)
			if !ok || !reflect.DeepEqual(detail.OperationDefinition, line.Definition) {
				return garage.ErrServiceInput
			}
			if row.CustomRevisionID != nil {
				return garage.ErrServiceInput
			}
			if err := validateReceiptLine(detail, line.ServiceLineInput); err != nil {
				return err
			}
		} else if row.CustomRevisionID == nil {
			// Built-in revisions are immutable snapshots. Trust the canonical
			// operation identity; display labels and answer schemas may be
			// retained from a valid earlier catalog, but never change the work
			// category or effect used by reports and schedule completion.
			def, ok := garage.BuiltinOperation(line.OperationKey)
			if !ok || def.Revision != line.OperationRevision || def.Action != row.Action ||
				def.Effect != row.Effect || def.Category != row.Category || def.Component != line.Definition.Component {
				return fmt.Errorf("%w: service line differs from the built-in catalog", garage.ErrServiceInput)
			}
		}
		totals.Add(line.OperationKey, amount)
	}
	if err := totals.Validate(total); err != nil {
		return err
	}
	return validateReceiptRelations(rows)
}

func validateRestoredInvoiceDetails(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.ServiceInvoice.Query().Where(serviceinvoice.GroupID(gid)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := validateStoredInvoice(row); err != nil {
			return err
		}
		if _, err := readInvoiceDetails(ctx, db, row.ID); err != nil {
			return err
		}
	}
	return nil
}
