package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"

const wheelsArchiveVersion = partsArchiveVersion + 1

const wheelMeasurementTable = garagewheelmeasurement.Table

var wheelsArchiveTables = []tableSpec{
	{
		name: "garage_wheel_items", firstVersion: wheelsArchiveVersion, pkCol: "id",
		scope:  "item_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		fkCols: map[string]string{"item_id": entitiesTable},
	},
	{
		name: wheelMeasurementTable, firstVersion: wheelsArchiveVersion, pkCol: "id",
		scope: garageExportGroupScope, groupCols: []string{garagewheelmeasurement.FieldGroupID},
		fkCols: map[string]string{"item_id": entitiesTable, "tire_id": entitiesTable, garagewheelmeasurement.FieldRoleID: serviceRoleTable, garagewheelmeasurement.FieldLineID: partsServiceLinesTable},
	},
}
