package repo

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageplateperiod"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

var ownershipRestoreChecks = []serviceRestoreCheck{
	{"document original", `SELECT COUNT(*) FROM garage_documents d
		JOIN entities item ON item.id = d.entity_id JOIN attachments a ON a.id = d.attachment_id
		LEFT JOIN entities original ON original.id = a.entity_attachments
		JOIN entity_types t ON t.id = item.entity_type_entities
		WHERE item.group_entities = ? AND
		(t.is_location OR item.quantity <> 1 OR original.group_entities IS NULL
			OR original.group_entities <> item.group_entities OR a.type = 'thumbnail')`},
	{"document evidence owner", `SELECT COUNT(*) FROM garage_document_evidences x
		JOIN garage_documents d ON d.id = x.document_id JOIN entities item ON item.id = d.entity_id
		LEFT JOIN garage_provenances p ON p.id = x.provenance_id
		LEFT JOIN garage_renewal_terms r ON r.id = x.renewal_id
		LEFT JOIN garage_coverage_terms c ON c.id = x.coverage_id
		LEFT JOIN catalog_component_observations o ON o.id = x.observation_id
		LEFT JOIN equipment_roles role ON role.id = o.role_id
		WHERE item.group_entities = ? AND
		(d.entity_id <> COALESCE(p.entity_id, r.entity_id, c.entity_id, role.entity_id))`},
	{"provenance item", `SELECT COUNT(*) FROM garage_provenances p
		JOIN entities e ON e.id = p.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		LEFT JOIN entities part ON part.id = p.part_id
		LEFT JOIN entity_types part_type ON part_type.id = part.entity_type_entities
		WHERE e.group_entities = ? AND
		(t.is_location OR e.quantity <> 1 OR (part.id IS NOT NULL AND (part.id = e.id OR part.group_entities <> e.group_entities OR
			part_type.is_location IS NULL OR part_type.is_location OR part.quantity <> 1)))`},
	{"renewal predecessor or owner", `SELECT COUNT(*) FROM garage_renewal_terms r
		JOIN entities e ON e.id = r.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		LEFT JOIN garage_renewal_terms prev ON prev.id = r.previous_id
		WHERE e.group_entities = ? AND (t.is_location OR e.quantity <> 1 OR
		(prev.id IS NOT NULL AND (prev.entity_id <> r.entity_id OR prev.kind <> r.kind OR prev.effective_on >= r.effective_on)))`},
	{"plate owner", `SELECT COUNT(*) FROM garage_plate_periods p
		JOIN entities e ON e.id = p.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		WHERE e.group_entities = ? AND (t.is_location OR e.quantity <> 1)`},
	{"warranty owner or meter", `SELECT COUNT(*) FROM garage_coverage_terms c
		JOIN entities e ON e.id = c.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		LEFT JOIN garage_coverage_terms prev ON prev.id = c.previous_id
		LEFT JOIN usage_meters m ON m.id = c.meter_id LEFT JOIN usage_readings r ON r.id = c.baseline_reading_id
		LEFT JOIN garage_wheel_items w ON w.id = c.wheel_source_id
		LEFT JOIN garage_wheel_items mounted ON mounted.item_id = c.entity_id
		WHERE e.group_entities = ? AND (t.is_location OR e.quantity <> 1 OR
		(prev.id IS NOT NULL AND (prev.entity_id <> c.entity_id OR prev.legacy_linked OR
			(prev.starts_on <> '' AND c.starts_on <> '' AND prev.starts_on >= c.starts_on))) OR
		(m.id IS NOT NULL AND (m.entity_id <> c.entity_id OR (c.usage_mode = 'absolute' AND m.mode <> 'counter'))) OR
		(r.id IS NOT NULL AND (m.id IS NULL OR r.meter_id <> m.id OR
			(c.starts_on <> '' AND r.observed_date <> c.starts_on))) OR
		(c.usage_source = 'mounted' AND mounted.id IS NULL) OR
		(w.id IS NOT NULL AND (w.item_id <> c.entity_id OR c.legacy_linked OR c.kind <> 'tire' OR
			(w.warranty_distance = '' AND w.warranty_months = 0 AND w.warranty_notes = ''))))`},
}

// ValidateRestoredOwnership reruns the scope checks and the value validation
// used in live writes after the archive transaction has remapped typed IDs.
func ValidateRestoredOwnership(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	for _, check := range ownershipRestoreChecks {
		query := check.sql
		if dbDialect == dialect.Postgres {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var count int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("invalid restored %s", check.label)
		}
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	if err := validateRestoredOwnershipDetails(ctx, db, gid); err != nil {
		return err
	}
	return validateRestoredWarrantyDetails(ctx, db, gid)
}

func validateRestoredOwnershipDetails(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	scope := entity.HasGroupWith(group.ID(gid))
	docs, err := db.GarageDocument.Query().Where(garagedocument.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range docs {
		if !slices.Contains(garageDocumentCategories, row.Category) || !garage.ValidateOwnershipLabel(row.Title, 255, true) ||
			!garage.ValidateOwnershipLabel(row.Notes, 2500, false) || garage.ValidateOwnershipDates(row.DocumentOn, "") != nil {
			return fmt.Errorf("invalid restored document metadata")
		}
	}
	provenance, err := db.GarageProvenance.Query().Where(garageprovenance.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range provenance {
		if err := validateGarageProvenance(provenanceFields(row), serviceRestoredLastDay); err != nil {
			return err
		}
	}
	terms, err := db.GarageRenewalTerm.Query().Where(garagerenewalterm.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range terms {
		if err := validateRenewalFields(renewalFields(row)); err != nil {
			return err
		}
	}
	plates, err := db.GaragePlatePeriod.Query().Where(garageplateperiod.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range plates {
		if err := validatePlateFields(GaragePlateFields{Jurisdiction: row.Jurisdiction, Plate: row.Plate, EffectiveOn: row.EffectiveOn}); err != nil {
			return err
		}
	}
	return nil
}

func validateRestoredWarrantyDetails(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.GarageCoverageTerm.Query().Where(garagecoverageterm.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		WithMeter().All(ctx)
	if err != nil {
		return err
	}
	successors := coverageSuccessors(rows)
	visited := make(map[uuid.UUID]bool, len(rows))
	for _, root := range rows {
		if root.PreviousID != nil {
			continue
		}
		for row := root; row != nil && !visited[row.ID]; row = successors[row.ID] {
			visited[row.ID] = true
		}
	}
	if len(visited) != len(rows) {
		return fmt.Errorf("invalid restored warranty renewal chain")
	}
	for _, row := range rows {
		if row.LegacyLinked && row.Notes != "" {
			return fmt.Errorf("invalid restored linked warranty notes")
		}
		if row.Kind == legacyCoverageKind && (row.StartsOn != "" || row.DurationMonths != 0 ||
			row.DurationDays != 0 || row.UsageLimit != "" || row.UsageUnit != "" || row.UsageMode != "" ||
			row.UsageSource != "" || row.MeterID != nil || row.BaselineReadingID != nil || row.WheelSourceID != nil) {
			return fmt.Errorf("invalid restored legacy warranty details")
		}
		in := garageCoverageFields(row, &ent.Entity{})
		if row.Kind == legacyCoverageKind && in.Lifetime {
			// A legacy item can record lifetime and expiry simultaneously.
			in.ExpiresOn = ""
		}
		dimension, err := validateGarageCoverage(in, row.Kind == legacyCoverageKind)
		if err != nil {
			return err
		}
		if meter := row.Edges.Meter; meter != nil && garage.Dimension(meter.Dimension) != dimension {
			return fmt.Errorf("invalid restored warranty limit unit")
		}
	}
	return nil
}
