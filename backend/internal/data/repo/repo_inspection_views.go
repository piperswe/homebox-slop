package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspectionchecklist"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageworkdocument"
)

type IssueChecklistView struct {
	ID       uuid.UUID                `json:"id"`
	Name     string                   `json:"name"`
	Revision int                      `json:"revision"`
	Checks   []garage.InspectionCheck `json:"checks"`
}

type IssueInspectionView struct {
	ID           uuid.UUID               `json:"id"`
	Name         string                  `json:"name"`
	Date         string                  `json:"date"`
	VisitID      *uuid.UUID              `json:"visitId,omitempty"      extensions:"x-nullable,x-omitempty"`
	PrivateNotes string                  `json:"privateNotes,omitempty" extensions:"x-nullable,x-omitempty"`
	Results      []IssueInspectionResult `json:"results"`
	Evidence     []EvidenceLink          `json:"evidence"`
}

type IssueInspectionResult struct {
	garage.InspectionResult
	IssueID *uuid.UUID `json:"issueId,omitempty" extensions:"x-nullable,x-omitempty"`
}

type IssueInspectionsPage struct {
	GroupID       uuid.UUID             `json:"groupId"`
	Checklists    []IssueChecklistView  `json:"checklists"`
	Inspections   []IssueInspectionView `json:"inspections"`
	NextChecklist *uuid.UUID            `json:"nextChecklist,omitempty" extensions:"x-nullable,x-omitempty"`
	NextReport    *uuid.UUID            `json:"nextReport,omitempty"    extensions:"x-nullable,x-omitempty"`
}

func (r *GarageRepository) IssueInspections(ctx context.Context, gid, itemID, checklistCursor, reportCursor uuid.UUID, limit int) (IssueInspectionsPage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return IssueInspectionsPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
		return IssueInspectionsPage{}, err
	}
	list := tx.GarageInspectionChecklist.Query().Where(garageinspectionchecklist.EntityID(itemID))
	reports := tx.GarageInspection.Query().Where(garageinspection.EntityID(itemID))
	if checklistCursor != uuid.Nil {
		list.Where(garageinspectionchecklist.IDGT(checklistCursor))
	}
	if reportCursor != uuid.Nil {
		anchor, err := reports.Clone().Where(garageinspection.ID(reportCursor)).
			Select(garageinspection.FieldDate, garageinspection.FieldCreatedAt).Only(ctx)
		if err != nil {
			return IssueInspectionsPage{}, err
		}
		reports.Where(garageinspection.Or(
			garageinspection.DateLT(anchor.Date),
			garageinspection.And(garageinspection.DateEQ(anchor.Date), garageinspection.Or(
				garageinspection.CreatedAtLT(anchor.CreatedAt),
				garageinspection.And(garageinspection.CreatedAtEQ(anchor.CreatedAt), garageinspection.IDLT(reportCursor)),
			)),
		))
	}
	checklists, err := list.Order(ent.Asc(garageinspectionchecklist.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return IssueInspectionsPage{}, err
	}
	reportRows, err := reports.Order(ent.Desc(garageinspection.FieldDate, garageinspection.FieldCreatedAt, garageinspection.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return IssueInspectionsPage{}, err
	}
	out := IssueInspectionsPage{GroupID: gid, Checklists: []IssueChecklistView{}, Inspections: []IssueInspectionView{}}
	if len(checklists) > limit {
		out.NextChecklist = &checklists[limit-1].ID
		checklists = checklists[:limit]
	}
	for _, row := range checklists {
		out.Checklists = append(out.Checklists, IssueChecklistView{ID: row.ID, Name: row.Name, Revision: row.Revision, Checks: row.Checks})
	}
	if len(reportRows) > limit {
		out.NextReport = &reportRows[limit-1].ID
		reportRows = reportRows[:limit]
	}
	out.Inspections, err = inspectionViews(ctx, tx.Client(), reportRows)
	return out, err
}

func inspectionViews(ctx context.Context, db *ent.Client, reports []*ent.GarageInspection) ([]IssueInspectionView, error) {
	out := make([]IssueInspectionView, 0, len(reports))
	if len(reports) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(reports))
	for i, report := range reports {
		ids[i] = report.ID
	}
	confirmed, err := db.GarageIssue.Query().Where(garageissue.InspectionIDIn(ids...)).
		Select(garageissue.FieldID, garageissue.FieldInspectionID, garageissue.FieldInspectionCheck).All(ctx)
	if err != nil {
		return nil, err
	}
	type proposedCheck struct {
		inspection uuid.UUID
		index      int
	}
	confirmedByCheck := make(map[proposedCheck]uuid.UUID, len(confirmed))
	for _, issue := range confirmed {
		confirmedByCheck[proposedCheck{*issue.InspectionID, *issue.InspectionCheck}] = issue.ID
	}
	links, err := queryIssueEvidence(db).Where(garageissueevidence.InspectionIDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	evidence := make(map[uuid.UUID][]EvidenceLink)
	for _, link := range links {
		evidence[*link.InspectionID] = append(evidence[*link.InspectionID], issueEvidenceLink(link))
	}
	for _, row := range reports {
		view := IssueInspectionView{ID: row.ID, Name: row.Name, Date: row.Date, VisitID: row.VisitID,
			PrivateNotes: row.PrivateNotes, Evidence: append([]EvidenceLink{}, evidence[row.ID]...), Results: make([]IssueInspectionResult, len(row.Results))}
		for i, result := range row.Results {
			view.Results[i].InspectionResult = result
			if id, ok := confirmedByCheck[proposedCheck{row.ID, i}]; ok {
				view.Results[i].IssueID = &id
			}
		}
		out = append(out, view)
	}
	return out, nil
}

type RestorationProjectSummary struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	Status         string    `json:"status"`
	Revision       int       `json:"revision"`
	BudgetMinor    *int64    `json:"budgetMinor,omitempty"    extensions:"x-nullable,x-omitempty"`
	BudgetCurrency string    `json:"budgetCurrency,omitempty" extensions:"x-nullable,x-omitempty"`
}

type RestorationProjectsPage struct {
	GroupID    uuid.UUID                   `json:"groupId"`
	Projects   []RestorationProjectSummary `json:"projects"`
	NextCursor *uuid.UUID                  `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type RestorationProjectView struct {
	RestorationProjectSummary
	GroupID      uuid.UUID             `json:"groupId"`
	PrivateNotes string                `json:"privateNotes"`
	Tasks        []RestorationTaskView `json:"tasks"`
	Documents    []WorkDocumentView    `json:"documents"`
}

type RestorationTaskView struct {
	ID               uuid.UUID      `json:"id"`
	Revision         int            `json:"revision"`
	Name             string         `json:"name"`
	Position         int            `json:"position"`
	Phase            string         `json:"phase"`
	Status           string         `json:"status"`
	Progress         int            `json:"progress"`
	IssueID          *uuid.UUID     `json:"issueId,omitempty"          extensions:"x-nullable,x-omitempty"`
	VisitID          *uuid.UUID     `json:"visitId,omitempty"          extensions:"x-nullable,x-omitempty"`
	PartID           *uuid.UUID     `json:"partId,omitempty"           extensions:"x-nullable,x-omitempty"`
	LocationID       *uuid.UUID     `json:"locationId,omitempty"       extensions:"x-nullable,x-omitempty"`
	StorageLabel     string         `json:"storageLabel"`
	PartWanted       string         `json:"partWanted"`
	Sourcing         string         `json:"sourcing"`
	Reversal         string         `json:"reversal"`
	PrivateNotes     string         `json:"privateNotes"`
	EstimateMinor    *int64         `json:"estimateMinor,omitempty"    extensions:"x-nullable,x-omitempty"`
	CommitmentMinor  *int64         `json:"commitmentMinor,omitempty"  extensions:"x-nullable,x-omitempty"`
	PlanningCurrency string         `json:"planningCurrency,omitempty" extensions:"x-nullable,x-omitempty"`
	Evidence         []EvidenceLink `json:"evidence"`
}

func summarizeRestoration(row *ent.GarageRestorationProject) RestorationProjectSummary {
	return RestorationProjectSummary{ID: row.ID, Name: row.Name, Status: row.Status, Revision: row.Revision,
		BudgetMinor: row.BudgetMinor, BudgetCurrency: row.BudgetCurrency}
}

func (r *GarageRepository) RestorationProjects(ctx context.Context, gid, itemID, cursor uuid.UUID, limit int) (RestorationProjectsPage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return RestorationProjectsPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
		return RestorationProjectsPage{}, err
	}
	query := tx.GarageRestorationProject.Query().Where(garagerestorationproject.EntityID(itemID))
	if cursor != uuid.Nil {
		query.Where(garagerestorationproject.IDGT(cursor))
	}
	rows, err := query.Order(ent.Asc(garagerestorationproject.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return RestorationProjectsPage{}, err
	}
	page := RestorationProjectsPage{GroupID: gid, Projects: []RestorationProjectSummary{}}
	if len(rows) > limit {
		page.NextCursor = &rows[limit-1].ID
		rows = rows[:limit]
	}
	for _, row := range rows {
		page.Projects = append(page.Projects, summarizeRestoration(row))
	}
	return page, nil
}

func (r *GarageRepository) RestorationProject(ctx context.Context, gid, itemID, id uuid.UUID) (RestorationProjectView, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return RestorationProjectView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	project, err := restorationProject(ctx, tx.Client(), gid, itemID, id)
	if err != nil {
		return RestorationProjectView{}, err
	}
	tasks, err := tx.GarageRestorationTask.Query().Where(garagerestorationtask.ProjectID(project.ID)).
		Order(ent.Asc(garagerestorationtask.FieldPosition, garagerestorationtask.FieldID)).Limit(maxRestorationTasks).All(ctx)
	if err != nil {
		return RestorationProjectView{}, err
	}
	out := RestorationProjectView{RestorationProjectSummary: summarizeRestoration(project),
		GroupID: gid, PrivateNotes: project.PrivateNotes, Tasks: []RestorationTaskView{}}
	out.Documents, err = workDocuments(ctx, tx.Client(), gid, itemID, garageworkdocument.ProjectID(id))
	if err != nil {
		return RestorationProjectView{}, err
	}
	if len(tasks) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(tasks))
	for i, row := range tasks {
		ids[i] = row.ID
	}
	evidence := make(map[uuid.UUID][]EvidenceLink)
	links, err := queryIssueEvidence(tx.Client()).Where(garageissueevidence.TaskIDIn(ids...)).All(ctx)
	if err != nil {
		return RestorationProjectView{}, err
	}
	for _, row := range links {
		evidence[*row.TaskID] = append(evidence[*row.TaskID], issueEvidenceLink(row))
	}
	for _, row := range tasks {
		out.Tasks = append(out.Tasks, RestorationTaskView{ID: row.ID, Revision: row.Revision, Name: row.Name,
			Position: row.Position, Phase: row.Phase, Status: row.Status, Progress: row.Progress, IssueID: row.IssueID,
			VisitID: row.VisitID, PartID: row.PartID, LocationID: row.LocationID, StorageLabel: row.StorageLabel,
			PartWanted: row.PartWanted, Sourcing: row.Sourcing, Reversal: row.Reversal, PrivateNotes: row.PrivateNotes,
			EstimateMinor: row.EstimateMinor, CommitmentMinor: row.CommitmentMinor, PlanningCurrency: row.PlanningCurrency,
			Evidence: append([]EvidenceLink{}, evidence[row.ID]...)})
	}
	return out, nil
}
