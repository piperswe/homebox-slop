package repo

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const restorationComplete = "completed"

type OwnershipProjectReport struct {
	garage.RestorationCosts
	ID     uuid.UUID `json:"id"`
	ItemID uuid.UUID `json:"itemId"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type ownershipProject struct {
	row    *ent.GarageRestorationProject
	tasks  []garage.RestorationPlanningCost
	actual garage.CostLedger
}

func (s ownershipScope) reportProjects(ctx context.Context, db *ent.Client, report *OwnershipReport, ledger *garage.CostLedger,
	category garage.CostCategory, decimals func(string) (int, error)) error {
	filter := garagerestorationproject.HasEntityWith(s.items())
	rows, err := db.GarageRestorationProject.Query().Where(filter).WithEntity().
		Order(ent.Asc(garagerestorationproject.FieldName, garagerestorationproject.FieldID)).Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	projects := make(map[uuid.UUID]*ownershipProject, len(rows))
	for _, row := range rows {
		projects[row.ID] = &ownershipProject{row: row}
	}
	visits, err := projectCostVisits(ctx, db, filter, projects, decimals)
	if err != nil {
		return err
	}
	for _, event := range ledger.Events(report.Period, category) {
		id, ambiguous := ownershipEventProject(event, visits)
		if ambiguous {
			report.ProjectAllocationGaps++
		}
		if project := projects[id]; project != nil {
			project.actual.Record(event)
		}
	}
	activeTasks := []garage.RestorationPlanningCost{}
	for _, row := range rows {
		project := projects[row.ID]
		item := row.Edges.Entity
		active := row.Status != restorationComplete && garage.ItemLifecycle(item.Archived, item.SoldDate) == garage.Active
		if active {
			activeTasks = append(activeTasks, project.tasks...)
		}
		cost := garage.RestorationCostRollup(planningCostAmount(row.BudgetMinor, row.BudgetCurrency, decimals),
			project.tasks, project.actual.Total(report.Period, category), active)
		report.Projects = append(report.Projects, OwnershipProjectReport{RestorationCosts: cost, ID: row.ID,
			ItemID: row.EntityID, Name: row.Name, Status: row.Status})
	}
	projection := garage.RestorationCostRollup(nil, activeTasks, garage.CostTotals{}, true)
	report.Projected, report.ProjectionGaps = projection.Projected, projection.Unpriced
	return nil
}

func ownershipEventProject(event garage.CostEvent, visits map[uuid.UUID][]uuid.UUID) (uuid.UUID, bool) {
	if event.ProjectID != nil {
		return *event.ProjectID, false
	}
	if event.VisitID == nil {
		return uuid.Nil, false
	}
	projects := visits[*event.VisitID]
	switch len(projects) {
	case 0:
		return uuid.Nil, false
	case 1:
		return projects[0], false
	default:
		return uuid.Nil, true
	}
}

func assignProjectVisit(visits map[uuid.UUID][]uuid.UUID, visitID, projectID uuid.UUID) {
	if !slices.Contains(visits[visitID], projectID) {
		visits[visitID] = append(visits[visitID], projectID)
	}
}

func projectCostVisits(ctx context.Context, db *ent.Client, projectFilter predicate.GarageRestorationProject, projects map[uuid.UUID]*ownershipProject,
	decimals func(string) (int, error)) (map[uuid.UUID][]uuid.UUID, error) {
	tasks, err := db.GarageRestorationTask.Query().Where(garagerestorationtask.HasProjectWith(projectFilter)).
		Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(tasks) > ownershipSourceLimit {
		return nil, errOwnershipSourceLimit
	}
	visits := make(map[uuid.UUID][]uuid.UUID)
	issues := make(map[uuid.UUID][]uuid.UUID)
	for _, task := range tasks {
		project := projects[task.ProjectID]
		if project == nil {
			continue
		}
		project.tasks = append(project.tasks, garage.RestorationPlanningCost{
			Estimate:   planningCostAmount(task.EstimateMinor, task.PlanningCurrency, decimals),
			Commitment: planningCostAmount(task.CommitmentMinor, task.PlanningCurrency, decimals),
			Complete:   task.Status == restorationComplete,
		})
		if task.VisitID != nil {
			assignProjectVisit(visits, *task.VisitID, task.ProjectID)
		}
		if task.IssueID != nil {
			issues[*task.IssueID] = append(issues[*task.IssueID], task.ProjectID)
		}
	}
	if err := appendIssueProjectVisits(ctx, db, issues, visits); err != nil {
		return nil, err
	}
	return visits, nil
}

func appendIssueProjectVisits(ctx context.Context, db *ent.Client, issues, visits map[uuid.UUID][]uuid.UUID) error {
	keys := make([]uuid.UUID, 0, len(issues))
	for id := range issues {
		keys = append(keys, id)
	}
	remaining := ownershipSourceLimit
	for start := 0; start < len(keys); start += 300 {
		rows, err := db.GarageIssueVisit.Query().Where(garageissuevisit.IssueIDIn(keys[start:min(start+300, len(keys))]...),
			garageissuevisit.VisitIDNotNil()).Limit(remaining + 1).All(ctx)
		if err != nil {
			return err
		}
		remaining -= len(rows)
		if remaining < 0 {
			return errOwnershipSourceLimit
		}
		for _, row := range rows {
			for _, projectID := range issues[row.IssueID] {
				assignProjectVisit(visits, *row.VisitID, projectID)
			}
		}
	}
	return nil
}

func planningCostAmount(minor *int64, currency string, decimals func(string) (int, error)) *garage.CostAmount {
	if minor == nil || currency == "" {
		return nil
	}
	exponent, err := decimals(currency)
	if err != nil || garage.ValidateCurrencyExponent(currency, exponent) != nil {
		return nil
	}
	return costAmount(minor, currency, exponent)
}

func buyerRestorationEntries(ctx context.Context, db *ent.Client, itemID uuid.UUID, period garage.CostPeriod, today string) ([]garage.BuyerHistoryEntry, error) {
	entries := []predicate.MaintenanceEntry{completedMaintenance(types.DateFromString(today).Time())}
	if period.From != "" {
		entries = append(entries, maintenanceentry.DateGTE(types.DateFromString(period.From).Time()))
	}
	if period.To != "" {
		entries = append(entries, maintenanceentry.DateLTE(types.DateFromString(period.To).Time()))
	}
	visits := []predicate.ServiceVisit{servicevisit.EntityID(itemID), servicevisit.HasEntryWith(entries...)}
	query := db.GarageRestorationTask.Query().Where(garagerestorationtask.HasProjectWith(garagerestorationproject.EntityID(itemID)),
		garagerestorationtask.Status(restorationComplete))
	if period.From != "" || period.To != "" {
		query.Where(garagerestorationtask.HasVisitWith(visits...))
	}
	tasks, err := query.
		WithVisit(func(q *ent.ServiceVisitQuery) {
			q.Where(visits...).WithEntry()
		}).
		Order(ent.Asc(garagerestorationtask.FieldPosition, garagerestorationtask.FieldID)).Limit(buyerHistoryMaxRows + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]garage.BuyerHistoryEntry, 0, len(tasks))
	for _, task := range tasks {
		entry := garage.BuyerHistoryEntry{Kind: "build", Title: task.Name, Notes: task.PrivateNotes,
			Operations: []string{"Restoration work recorded"}}
		if visit := task.Edges.Visit; visit != nil {
			entry.Date = types.DateFromDBTime(visit.Edges.Entry.Date).String()
			entry.DateTo = entry.Date
		}
		out = append(out, entry)
	}
	return out, nil
}
