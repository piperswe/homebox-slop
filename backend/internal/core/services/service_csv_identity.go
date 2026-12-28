package services

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// A standard export does not write missing references into its source group.
// When the sheet is later imported into that same group, bind the exact
// generated ref to the matching existing UUID before ordinary CSV preflight.
// This is in the import transaction: failed input cannot leave partial binds.
// Foreign IDs and arbitrary legacy HB.id values never resolve records.
func bindCSVExportRefs(ctx context.Context, gid uuid.UUID, rows []reporting.ExportCSVRow, work *repo.InventoryCSVTransaction) error {
	for i, row := range rows {
		id, err := uuid.Parse(row.ID)
		if err != nil || !reporting.GeneratedCSVRefMatchesID(row.ImportRef, id) {
			continue
		}
		current, err := work.GetOneByGroup(ctx, gid, id)
		if ent.IsNotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("CSV row %d: resolve exported identity: %w", i+2, err)
		}
		if current.ImportRef == row.ImportRef {
			continue
		}
		if current.ImportRef != "" {
			return fmt.Errorf("CSV row %d: exported identity has a different import reference", i+2)
		}
		_, err = work.GetByRef(ctx, gid, row.ImportRef)
		if err == nil {
			return fmt.Errorf("CSV row %d: exported identity reference belongs to another entity", i+2)
		}
		if !ent.IsNotFound(err) {
			return fmt.Errorf("CSV row %d: check exported identity reference: %w", i+2, err)
		}
		if err := work.Patch(ctx, gid, id, repo.EntityPatch{ImportRef: &row.ImportRef}); err != nil {
			return fmt.Errorf("CSV row %d: bind exported identity: %w", i+2, err)
		}
	}
	return nil
}
