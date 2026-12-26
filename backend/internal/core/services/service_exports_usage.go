package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"

const usageArchiveVersion = 4
const usageReadingsArchiveTable = "usage_readings"

const scopedUsageMeters = "SELECT id FROM usage_meters WHERE entity_id IN (SELECT id FROM entities WHERE group_entities = ?)"

var usageArchiveTables = []tableSpec{
	{
		name:         scheduleMeterTable,
		firstVersion: usageArchiveVersion,
		scope:        "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:        "id",
		fkCols:       map[string]string{usagemeter.FieldEntityID: entitiesTable},
	},
	{
		name:         "meter_segments",
		firstVersion: usageArchiveVersion,
		scope:        "meter_id IN (" + scopedUsageMeters + ")",
		pkCol:        "id",
		fkCols:       map[string]string{archiveMeterColumn: scheduleMeterTable},
	},
	{
		name:         usageReadingsArchiveTable,
		firstVersion: usageArchiveVersion,
		scope:        "meter_id IN (" + scopedUsageMeters + ")",
		pkCol:        "id",
		fkCols:       map[string]string{archiveMeterColumn: scheduleMeterTable, "segment_id": "meter_segments"},
	},
	{
		name:         "usage_correction_links",
		firstVersion: usageArchiveVersion,
		scope:        "reading_id IN (SELECT id FROM usage_readings WHERE meter_id IN (" + scopedUsageMeters + "))",
		pkCol:        "id",
		fkCols:       map[string]string{"reading_id": usageReadingsArchiveTable, "correction_id": "garage_corrections"},
	},
}
