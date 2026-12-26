package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"

const scheduleArchiveVersion = 6

const (
	schedulePlanTable     = "schedule_plans"
	scheduleRuleTable     = "schedule_rules"
	scheduleRevisionTable = "schedule_rule_revisions"
	scheduleContextTable  = "schedule_contexts"
	scheduleReportTable   = "schedule_condition_reports"
	scheduleMeterTable    = "usage_meters"
	scheduleItemScope     = "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)"
	schedulePlanScope     = "SELECT id FROM schedule_plans WHERE " + scheduleItemScope
	scheduleRuleScope     = "SELECT id FROM schedule_rules WHERE plan_id IN (" + schedulePlanScope + ")"
	scheduleRevisionScope = "SELECT id FROM schedule_rule_revisions WHERE rule_id IN (" + scheduleRuleScope + ")"
)

func scheduleArchiveTable(name, scope string, references map[string]string) tableSpec {
	return tableSpec{name: name, scope: scope, firstVersion: scheduleArchiveVersion, pkCol: "id", fkCols: references}
}

var scheduleArchiveTables = []tableSpec{
	scheduleArchiveTable(schedulePlanTable, scheduleItemScope, map[string]string{maintenanceentry.FieldEntityID: entitiesTable}),
	scheduleArchiveTable(scheduleRuleTable, "plan_id IN ("+schedulePlanScope+")", map[string]string{"plan_id": schedulePlanTable}),
	scheduleArchiveTable(scheduleRevisionTable, "rule_id IN ("+scheduleRuleScope+")", map[string]string{
		"rule_id": scheduleRuleTable, "role_id": serviceRoleTable, "operation_revision_id": serviceOperationTable,
	}),
	scheduleArchiveTable("schedule_rule_limits", "schedule_revision_id IN ("+scheduleRevisionScope+")", map[string]string{
		"schedule_revision_id": scheduleRevisionTable, archiveMeterColumn: scheduleMeterTable, "baseline_reading_id": "usage_readings",
	}),
	{
		name: scheduleContextTable, scope: scheduleItemScope, firstVersion: scheduleArchiveVersion, pkCol: "id",
		fkCols: map[string]string{maintenanceentry.FieldEntityID: entitiesTable}, deferCols: map[string]string{"series_id": scheduleContextTable},
	},
	scheduleArchiveTable(scheduleReportTable, scheduleItemScope, map[string]string{
		maintenanceentry.FieldEntityID: entitiesTable, "role_id": serviceRoleTable, "visit_id": serviceVisitTable,
	}),
	scheduleArchiveTable("schedule_decisions", "schedule_revision_id IN ("+scheduleRevisionScope+")", map[string]string{
		"schedule_revision_id": scheduleRevisionTable, "baseline_line_id": "service_lines", "context_id": scheduleContextTable,
		"condition_report_id": scheduleReportTable, "wheel_measurement_id": wheelMeasurementTable, "until_meter_id": scheduleMeterTable,
	}),
	scheduleArchiveTable("schedule_completions", "schedule_revision_id IN ("+scheduleRevisionScope+")", map[string]string{
		"schedule_revision_id": scheduleRevisionTable, "context_id": scheduleContextTable, "line_id": "service_lines",
	}),
}
