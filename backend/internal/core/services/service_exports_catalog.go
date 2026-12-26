package services

const catalogArchiveVersion = 7

const catalogObservationTable = "catalog_component_observations"

var catalogArchiveTables = []tableSpec{
	{
		name: catalogObservationTable, firstVersion: catalogArchiveVersion, pkCol: "id",
		scope:  "role_id IN (SELECT id FROM equipment_roles WHERE " + scheduleItemScope + ")",
		fkCols: map[string]string{"role_id": serviceRoleTable, "accounted_line_id": "service_lines"},
	},
	{
		name: "catalog_observation_lines", firstVersion: catalogArchiveVersion, pkCol: "id",
		scope:  "observation_id IN (SELECT id FROM catalog_component_observations WHERE role_id IN (SELECT id FROM equipment_roles WHERE " + scheduleItemScope + "))",
		fkCols: map[string]string{"observation_id": catalogObservationTable, "line_id": "service_lines"},
	},
	{
		name: "schedule_catalog_sources", firstVersion: catalogArchiveVersion, pkCol: "id",
		scope:  "schedule_revision_id IN (" + scheduleRevisionScope + ")",
		fkCols: map[string]string{"schedule_revision_id": scheduleRevisionTable, "observation_id": catalogObservationTable},
	},
}
