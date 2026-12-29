package services

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecompatibilityevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const partsArchiveVersion = 9

const (
	partsComponentsTable   = "garage_components"
	partsInstallations     = "garage_installations"
	partsActions           = "garage_installation_actions"
	partsRevisions         = "garage_installation_revisions"
	partsStock             = "garage_stock_movements"
	partsServiceLinesTable = "service_lines"
	partsScope             = "SELECT id FROM garage_installations WHERE group_id = ?"
)

func partsArchiveTable(name, scope string, groupOwned bool, relations, deferred map[string]string) tableSpec {
	table := tableSpec{name: name, firstVersion: partsArchiveVersion, scope: scope, pkCol: "id", fkCols: relations, deferCols: deferred}
	if groupOwned {
		table.groupCols = []string{garageinstallation.FieldGroupID}
	}
	return table
}

var partsArchiveTables = []tableSpec{
	partsArchiveTable(partsComponentsTable, "part_id IN (SELECT id FROM entities WHERE group_entities = ?)", false,
		map[string]string{archivePartColumn: entitiesTable, "original_host_id": entitiesTable, "designated_host_id": entitiesTable}, nil),
	partsArchiveTable("garage_component_prior_usages", "component_id IN (SELECT c.id FROM garage_components c JOIN entities e ON e.id = c.part_id WHERE e.group_entities = ?)", false,
		map[string]string{"component_id": partsComponentsTable}, nil),
	partsArchiveTable("garage_compatibility_evidences", "group_id = ?", true,
		map[string]string{archivePartColumn: entitiesTable, garagecompatibilityevidence.FieldRoleID: serviceRoleTable, "adapter_id": entitiesTable}, nil),
	partsArchiveTable(partsInstallations, "group_id = ?", true,
		map[string]string{archivePartColumn: entitiesTable, "host_id": entitiesTable}, nil),
	partsArchiveTable(partsActions, "group_id = ?", true, nil, map[string]string{"undo_of_id": partsActions}),
	partsArchiveTable(partsRevisions, "installation_id IN ("+partsScope+")", false,
		map[string]string{"installation_id": partsInstallations, "action_id": partsActions, garageinstallationrevision.FieldRoleID: serviceRoleTable,
			"adapter_id": entitiesTable, "start_line_id": partsServiceLinesTable, "end_line_id": partsServiceLinesTable}, nil),
	partsArchiveTable("garage_installation_readings", "revision_id IN (SELECT id FROM garage_installation_revisions WHERE installation_id IN ("+partsScope+"))", false,
		map[string]string{"revision_id": partsRevisions, archiveMeterColumn: scheduleMeterTable, "reading_id": usagereading.Table}, nil),
	partsArchiveTable("garage_service_components", "group_id = ?", true,
		map[string]string{"installation_id": partsInstallations, "line_id": partsServiceLinesTable, archivePartColumn: entitiesTable}, nil),
	partsArchiveTable(partsStock, "group_id = ?", true, map[string]string{
		"item_id": entitiesTable, "purchase_item_id": entitiesTable, "line_id": partsServiceLinesTable,
	}, map[string]string{"reversal_of_id": partsStock}),
}

func remapPartsArchiveRow(table string, row map[string]any, ids archiveRowIDs, deleted map[string]string) error {
	if table != partsStock {
		return nil
	}
	old, err := normalizeImportUUID(row["source_line_id"])
	if err != nil {
		return fmt.Errorf("stock movement has an invalid source line: %w", err)
	}
	if row["line_id"] != nil {
		live, err := normalizeImportUUID(row["line_id"])
		if err != nil || live != old {
			return fmt.Errorf("stock movement source must match its service line")
		}
	}
	if remapped, exists := ids[partsServiceLinesTable][old]; exists {
		row["source_line_id"] = remapped
		return nil
	}
	if _, exists := deleted[old]; !exists {
		deleted[old] = uuid.NewString()
	}
	row["source_line_id"] = deleted[old]
	return nil
}

// Wheel warnings are encoded as an archive scalar so old rows can omit the column.
func validateWheelArchiveAction(version int, row map[string]any) error {
	value, exists := row[garageinstallationaction.FieldWheelWarnings]
	if !exists {
		return nil
	}
	if version < wheelWarningsArchiveVersion {
		return fmt.Errorf("wheel warnings require archive version %d", wheelWarningsArchiveVersion)
	}
	if value == nil {
		return nil
	}
	encoded, ok := value.(string)
	if !ok || row[garageinstallationaction.FieldKind] != "change" {
		return fmt.Errorf("invalid wheel warning metadata on installation action")
	}
	_, err := garage.ParseWheelWarnings(encoded)
	return err
}
