package services

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// SeedDemoInventory fills missing demo fixtures while preserving edits in
// installations that preddate the seed marker.
func (svc *EntityService) SeedDemoInventory(ctx context.Context, uid uuid.UUID, email string, data io.Reader) error {
	var sheet reporting.IOSheet
	if err := sheet.Read(data); err != nil {
		return err
	}
	for _, row := range sheet.Rows {
		if row.ImportRef != "" || row.ID != "" || row.EntityKind == "location" {
			return fmt.Errorf("demo fixture %q must be an item without an import reference", row.Name)
		}
	}

	// Demo fixtures are not anyone's change, so they record no history.
	ctx = repo.WithoutHistory(ctx)
	return svc.repo.RunDemoSeed(ctx, uid, email, func(work *repo.InventoryCSVTransaction, gid uuid.UUID) error {
		if err := retainMissingDemoRows(ctx, work, gid, &sheet); err != nil || len(sheet.Rows) == 0 {
			return err
		}
		_, err := svc.csvImportRows(ctx, gid, &sheet, work)
		return err
	})
}

func retainMissingDemoRows(ctx context.Context, work *repo.InventoryCSVTransaction, gid uuid.UUID, sheet *reporting.IOSheet) error {
	names := lo.Map(sheet.Rows, func(row reporting.ExportCSVRow, _ int) string { return row.Name })
	models := lo.Map(sheet.Rows, func(row reporting.ExportCSVRow, _ int) string { return row.ModelNumber })
	candidates, err := work.DemoSeedCandidates(ctx, gid, names, models)
	if err != nil || len(candidates) == 0 {
		return err
	}
	roots, err := work.LocationTree(ctx, gid)
	if err != nil {
		return err
	}
	paths := make(map[uuid.UUID][]string)
	var index func(*repo.TreeItem, []string)
	index = func(node *repo.TreeItem, parent []string) {
		path := append(slices.Clone(parent), node.Name)
		paths[node.ID] = path
		for _, child := range node.Children {
			index(child, path)
		}
	}
	for i := range roots {
		index(&roots[i], nil)
	}

	existing := make(map[int]bool)
	for _, item := range candidates {
		// An interrupted import in older releases might have committed the
		// original name and parent before setting manufacturer and model.
		// Use that same evidence when an edited model now matches another fixture.
		var path []string
		if item.Edges.Parent != nil {
			path = paths[item.Edges.Parent.ID]
		}
		match := slices.IndexFunc(sheet.Rows, func(row reporting.ExportCSVRow) bool {
			return row.Name == item.Name && row.Description == item.Description && slices.Equal([]string(row.Location), path)
		})
		if match < 0 {
			match = slices.IndexFunc(sheet.Rows, func(row reporting.ExportCSVRow) bool {
				return row.ModelNumber != "" && row.ModelNumber == item.ModelNumber && row.Manufacturer == item.Manufacturer
			})
		}
		if match >= 0 {
			existing[match] = true
		}
	}
	sheet.RetainRows(func(i int) bool { return !existing[i] })
	return nil
}
