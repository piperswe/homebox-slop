package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageworkdocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const issueArchiveVersion = 12

const (
	issueArchiveTable       = "garage_issues"
	inspectionArchiveTable  = "garage_inspections"
	checklistArchiveTable   = "garage_inspection_checklists"
	projectArchiveTable     = "garage_restoration_projects"
	taskArchiveTable        = "garage_restoration_tasks"
	observationArchiveTable = "garage_observations"

	issueEntityScope = "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)"
	issueScope       = "SELECT id FROM garage_issues WHERE " + issueEntityScope
	inspectionScope  = "SELECT id FROM garage_inspections WHERE " + issueEntityScope
	projectScope     = "SELECT id FROM garage_restoration_projects WHERE " + issueEntityScope
	taskScope        = "SELECT id FROM garage_restoration_tasks WHERE project_id IN (" + projectScope + ")"
	observationScope = "SELECT id FROM garage_observations WHERE issue_id IN (" + issueScope + ")"
)

func archivedIssueRecord(name, scope string, references map[string]string) tableSpec {
	return tableSpec{name: name, scope: scope, firstVersion: issueArchiveVersion, pkCol: "id", fkCols: references}
}

var issueArchiveTables = []tableSpec{
	archivedIssueRecord(checklistArchiveTable, issueEntityScope, map[string]string{maintenanceentry.FieldEntityID: entitiesTable}),
	archivedIssueRecord(inspectionArchiveTable, issueEntityScope, map[string]string{
		maintenanceentry.FieldEntityID: entitiesTable, "checklist_id": checklistArchiveTable, garageissuevisit.FieldVisitID: serviceVisitTable,
	}),
	archivedIssueRecord(issueArchiveTable, issueEntityScope, map[string]string{
		maintenanceentry.FieldEntityID: entitiesTable, "inspection_id": inspectionArchiveTable,
	}),
	archivedIssueRecord("garage_issue_transitions", "issue_id IN ("+issueScope+")", map[string]string{garageissuevisit.FieldIssueID: issueArchiveTable}),
	archivedIssueRecord(observationArchiveTable, "issue_id IN ("+issueScope+")", map[string]string{
		garageissuevisit.FieldIssueID: issueArchiveTable, "reading_id": usagereading.Table,
	}),
	archivedIssueRecord("garage_issue_visits", "issue_id IN ("+issueScope+")", map[string]string{
		garageissuevisit.FieldIssueID: issueArchiveTable, garageissuevisit.FieldVisitID: serviceVisitTable,
	}),
	archivedIssueRecord("garage_issue_followups", "issue_id IN ("+issueScope+")", map[string]string{garageissuevisit.FieldIssueID: issueArchiveTable}),
	archivedIssueRecord(projectArchiveTable, issueEntityScope, map[string]string{maintenanceentry.FieldEntityID: entitiesTable}),
	archivedIssueRecord(taskArchiveTable, "project_id IN ("+projectScope+")", map[string]string{
		"project_id": projectArchiveTable, garageissuevisit.FieldIssueID: issueArchiveTable, garageissuevisit.FieldVisitID: serviceVisitTable, garagerestorationtask.FieldPartID: entitiesTable, garagerestorationtask.FieldLocationID: entitiesTable,
	}),
	archivedIssueRecord("garage_issue_evidences",
		"observation_id IN ("+observationScope+") OR inspection_id IN ("+inspectionScope+") OR task_id IN ("+taskScope+")",
		map[string]string{"observation_id": observationArchiveTable, "inspection_id": inspectionArchiveTable, "task_id": taskArchiveTable, "attachment_id": attachmentsTable}),
	archivedIssueRecord(garageworkdocument.Table,
		"issue_id IN ("+issueScope+") OR project_id IN ("+projectScope+")",
		map[string]string{garageworkdocument.FieldIssueID: issueArchiveTable,
			garageworkdocument.FieldProjectID: projectArchiveTable, garageworkdocument.FieldDocumentID: garagedocument.Table}),
}
