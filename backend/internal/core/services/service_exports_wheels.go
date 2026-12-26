package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"

const wheelsArchiveVersion = partsArchiveVersion + 1

var wheelsArchiveTables = []tableSpec{
	{
		name: "garage_wheel_items", firstVersion: wheelsArchiveVersion, pkCol: "id",
		scope:  "item_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		fkCols: map[string]string{"item_id": entitiesTable},
	},
	{
		name: "garage_wheel_measurements", firstVersion: wheelsArchiveVersion, pkCol: "id",
		scope: "group_id = ?", groupCols: []string{garagewheelmeasurement.FieldGroupID},
		fkCols: map[string]string{"item_id": entitiesTable, "tire_id": entitiesTable, "role_id": serviceRoleTable, "line_id": partsServiceLinesTable},
	},
}
