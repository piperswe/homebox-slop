package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspectionchecklist"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuefollowup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuetransition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var restoredIssueChecks = []serviceRestoreCheck{
	{"issue or restoration item", `SELECT count(*) FROM entities e JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE e.group_entities = ? AND (e.quantity <> 1 OR et.is_location) AND (
		EXISTS (SELECT 1 FROM garage_issues i WHERE i.entity_id = e.id) OR
		EXISTS (SELECT 1 FROM garage_inspection_checklists c WHERE c.entity_id = e.id) OR
		EXISTS (SELECT 1 FROM garage_inspections r WHERE r.entity_id = e.id) OR
		EXISTS (SELECT 1 FROM garage_restoration_projects p WHERE p.entity_id = e.id))`},
	{"inspection references", `SELECT count(*) FROM garage_inspections i JOIN entities e ON e.id = i.entity_id
		JOIN garage_inspection_checklists c ON c.id = i.checklist_id LEFT JOIN service_visits v ON v.id = i.visit_id
		WHERE e.group_entities = ? AND (c.entity_id <> e.id OR c.revision < i.checklist_revision OR
		(v.id IS NOT NULL AND (v.entity_id <> e.id OR v.group_id <> e.group_entities)))`},
	{"issue inspection references", `SELECT count(*) FROM garage_issues i JOIN entities e ON e.id = i.entity_id
		JOIN garage_inspections r ON r.id = i.inspection_id WHERE e.group_entities = ? AND r.entity_id <> e.id`},
	{"issue chronology or state", `SELECT count(*) FROM garage_issues i JOIN entities e ON e.id = i.entity_id
		WHERE e.group_entities = ? AND (
		NOT EXISTS (SELECT 1 FROM garage_issue_transitions t WHERE t.issue_id = i.id AND t.revision = 1 AND t.state = 'open' AND t.timeline_sequence = 1) OR
		i.state <> (SELECT t.state FROM garage_issue_transitions t WHERE t.issue_id = i.id ORDER BY t.revision DESC LIMIT 1) OR
		EXISTS (SELECT 1 FROM garage_issue_transitions t WHERE t.issue_id = i.id AND t.revision > i.revision) OR
		(i.state = 'resolved' AND EXISTS (SELECT 1 FROM garage_issue_followups f WHERE f.issue_id = i.id AND f.closed_date = '')))`},
	{"issue timeline sequence", `SELECT count(*) FROM (
		SELECT i.id
		FROM garage_issues i JOIN entities e ON e.id = i.entity_id JOIN (
			SELECT issue_id, timeline_sequence FROM garage_issue_transitions
			UNION ALL SELECT issue_id, timeline_sequence FROM garage_observations
			UNION ALL SELECT issue_id, timeline_sequence FROM garage_issue_visits
		) AS timeline ON timeline.issue_id = i.id
		WHERE e.group_entities = ?
		GROUP BY i.id, i.timeline_sequence
		HAVING count(DISTINCT timeline.timeline_sequence) <> i.timeline_sequence
			OR count(*) <> i.timeline_sequence OR max(timeline.timeline_sequence) <> i.timeline_sequence
	) AS bad_timeline`},
	{"repair visit references", `SELECT count(*) FROM garage_issue_visits r JOIN garage_issues i ON i.id = r.issue_id
		JOIN entities e ON e.id = i.entity_id JOIN service_visits v ON v.id = r.visit_id
		WHERE e.group_entities = ? AND (v.entity_id <> e.id OR v.group_id <> e.group_entities)`},
	{"issue reading references", `SELECT count(*) FROM garage_observations o JOIN garage_issues i ON i.id = o.issue_id
		JOIN entities e ON e.id = i.entity_id JOIN usage_readings r ON r.id = o.reading_id JOIN usage_meters m ON m.id = r.meter_id
		WHERE e.group_entities = ? AND m.entity_id <> e.id`},
	{"restoration task references", `SELECT count(*) FROM garage_restoration_tasks t
		JOIN garage_restoration_projects p ON p.id = t.project_id JOIN entities e ON e.id = p.entity_id
		LEFT JOIN garage_issues i ON i.id = t.issue_id LEFT JOIN service_visits v ON v.id = t.visit_id
		LEFT JOIN entities part ON part.id = t.part_id LEFT JOIN entities location ON location.id = t.location_id
		LEFT JOIN entity_types part_type ON part_type.id = part.entity_type_entities
		LEFT JOIN entity_types storage_type ON storage_type.id = location.entity_type_entities
		WHERE e.group_entities = ? AND (
		(i.id IS NOT NULL AND i.entity_id <> e.id) OR
		(v.id IS NOT NULL AND (v.entity_id <> e.id OR v.group_id <> e.group_entities)) OR
		(part.id IS NOT NULL AND (part.id = e.id OR part.group_entities <> e.group_entities OR part_type.is_location IS NULL OR part_type.is_location)) OR
		(location.id IS NOT NULL AND (location.group_entities <> e.group_entities OR storage_type.is_location IS NULL OR NOT storage_type.is_location)))`},
	{"issue evidence references", `SELECT count(*) FROM garage_issue_evidences a
		LEFT JOIN garage_observations o ON o.id = a.observation_id LEFT JOIN garage_issues i ON i.id = o.issue_id
		LEFT JOIN garage_inspections r ON r.id = a.inspection_id LEFT JOIN garage_restoration_tasks t ON t.id = a.task_id
		LEFT JOIN garage_restoration_projects p ON p.id = t.project_id
		JOIN entities e ON e.id = COALESCE(i.entity_id, r.entity_id, p.entity_id)
		JOIN attachments f ON f.id = a.attachment_id LEFT JOIN entities owner ON owner.id = f.entity_attachments
		WHERE e.group_entities = ? AND (f.type = 'thumbnail' OR owner.id IS NULL OR owner.group_entities <> e.group_entities OR
		(a.kind <> 'evidence' AND t.id IS NULL))`},
	{"issue or restoration document ownership", `SELECT count(*) FROM garage_work_documents l
		LEFT JOIN garage_issues i ON i.id = l.issue_id LEFT JOIN garage_restoration_projects p ON p.id = l.project_id
		JOIN entities e ON e.id = COALESCE(i.entity_id, p.entity_id)
		JOIN garage_documents d ON d.id = l.document_id JOIN attachments a ON a.id = d.attachment_id
		LEFT JOIN entities owner ON owner.id = a.entity_attachments
		WHERE e.group_entities = ? AND (d.entity_id <> e.id OR owner.id IS NULL OR owner.group_entities <> e.group_entities OR a.type = 'thumbnail')`},
	{"issue evidence limit", fmt.Sprintf(`SELECT count(*) FROM (
		SELECT a.observation_id, a.inspection_id, a.task_id FROM garage_issue_evidences a
		LEFT JOIN garage_observations o ON o.id = a.observation_id
		LEFT JOIN garage_issues i ON i.id = o.issue_id
		LEFT JOIN garage_inspections r ON r.id = a.inspection_id
		LEFT JOIN garage_restoration_tasks t ON t.id = a.task_id
		LEFT JOIN garage_restoration_projects p ON p.id = t.project_id
		JOIN entities e ON e.id = COALESCE(i.entity_id, r.entity_id, p.entity_id)
		WHERE e.group_entities = ?
		GROUP BY a.observation_id, a.inspection_id, a.task_id HAVING count(*) > %d
	) AS excessive_evidence`, maxIssueEvidence)},
	{"issue or restoration document limit", fmt.Sprintf(`SELECT count(*) FROM (
		SELECT l.issue_id, l.project_id FROM garage_work_documents l
		LEFT JOIN garage_issues i ON i.id = l.issue_id LEFT JOIN garage_restoration_projects p ON p.id = l.project_id
		JOIN entities e ON e.id = COALESCE(i.entity_id, p.entity_id)
		WHERE e.group_entities = ?
		GROUP BY l.issue_id, l.project_id HAVING count(*) > %d
	) AS excessive_work_documents`, maxWorkDocuments)},
}

func ValidateRestoredIssues(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	for _, check := range restoredIssueChecks {
		query := check.sql
		if dbDialect == dialect.Postgres {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var bad int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&bad); err != nil {
			return err
		}
		if bad != 0 {
			return fmt.Errorf("invalid %s", check.label)
		}
	}
	if err := validateRestoredIssueTimeline(ctx, tx, dbDialect, gid); err != nil {
		return err
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	if err := validateRestoredInspections(ctx, db, gid); err != nil {
		return err
	}
	if err := validateRestoredIssueText(ctx, db, gid); err != nil {
		return err
	}
	if err := validateRestoredObservations(ctx, db, gid); err != nil {
		return err
	}
	return validateRestoredRestorationProjects(ctx, db, gid)
}

func validateRestoredIssueTimeline(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	query := `WITH scoped_issues AS (
		SELECT i.id, i.first_date FROM garage_issues i JOIN entities e ON e.id = i.entity_id
		WHERE e.group_entities = ?
	)
	SELECT 'first occurrence', NULLIF(first_date, ''), '', '', 0, 0, CAST(NULL AS TEXT) FROM scoped_issues
	UNION ALL SELECT 'issue transition', t.date, t.state,
		LAG(t.state, 1, '') OVER issue_transitions, t.timeline_sequence,
		LAG(t.timeline_sequence, 1, 0) OVER issue_transitions, NULL
		FROM garage_issue_transitions t JOIN scoped_issues i ON i.id = t.issue_id
		WINDOW issue_transitions AS (PARTITION BY t.issue_id ORDER BY t.revision)
	UNION ALL SELECT 'issue observation', o.date, '', '', 0, 0, CAST(o.codes AS TEXT)
		FROM garage_observations o JOIN scoped_issues i ON i.id = o.issue_id
	UNION ALL SELECT 'issue repair visit', v.date, '', '', 0, 0, NULL
		FROM garage_issue_visits v JOIN scoped_issues i ON i.id = v.issue_id
	UNION ALL SELECT 'issue follow-up due', f.due_date, '', '', 0, 0, NULL
		FROM garage_issue_followups f JOIN scoped_issues i ON i.id = f.issue_id
	UNION ALL SELECT 'issue follow-up closure', NULLIF(f.closed_date, ''), '', '', 0, 0, NULL
		FROM garage_issue_followups f JOIN scoped_issues i ON i.id = f.issue_id`
	if dbDialect == dialect.Postgres {
		query = strings.ReplaceAll(query, "?", "$1")
	}
	rows, err := tx.QueryContext(ctx, query, gid)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, state, previous string
		var date, rawCodes sql.NullString
		var sequence, previousSequence int
		if err := rows.Scan(&kind, &date, &state, &previous, &sequence, &previousSequence, &rawCodes); err != nil {
			return err
		}
		if date.Valid && garage.IssueDate(date.String, "") != nil {
			return fmt.Errorf("invalid %s date", kind)
		}
		if previous != "" && (!garage.IssueState(previous).CanTransition(garage.IssueState(state)) || sequence <= previousSequence) {
			return fmt.Errorf("invalid issue transition history")
		}
		if rawCodes.Valid {
			var codes []string
			if err := json.Unmarshal([]byte(rawCodes.String), &codes); err != nil {
				return fmt.Errorf("invalid issue observation codes: %w", err)
			}
			normalized, err := issueObservationCodes(codes)
			if err != nil || !slices.Equal(codes, normalized) {
				return fmt.Errorf("invalid issue observation codes")
			}
		}
	}
	return rows.Err()
}

func validateRestoredInspections(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	scope := entity.HasGroupWith(group.ID(gid))
	checklists, err := db.GarageInspectionChecklist.Query().Where(garageinspectionchecklist.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]*ent.GarageInspectionChecklist, len(checklists))
	for _, checklist := range checklists {
		byID[checklist.ID] = checklist
		if err := errors.Join(
			validateRestoredIssueLabel("inspection checklist name", checklist.Name, 200),
			garage.ValidateInspectionChecks(checklist.Checks),
		); err != nil {
			return err
		}
	}
	inspections, err := db.GarageInspection.Query().Where(garageinspection.HasEntityWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	results := make(map[uuid.UUID][]garage.InspectionResult, len(inspections))
	for _, report := range inspections {
		if err := errors.Join(
			validateRestoredIssueLabel("inspection name", report.Name, 200),
			garage.IssueText("private inspection notes", report.PrivateNotes, 4000, false),
		); err != nil {
			return err
		}
		checks := make([]garage.InspectionCheck, 0, len(report.Results))
		answers := make([]garage.InspectionAnswer, 0, len(report.Results))
		for _, result := range report.Results {
			checks = append(checks, result.InspectionCheck)
			answers = append(answers, result.InspectionAnswer)
		}
		if checklist := byID[report.ChecklistID]; checklist != nil && report.ChecklistRevision == checklist.Revision {
			if report.Name != checklist.Name || !slices.Equal(checks, checklist.Checks) {
				return fmt.Errorf("invalid restored current-revision inspection checklist snapshot")
			}
		}
		if _, err := garage.InspectionResults(checks, answers); err != nil {
			return err
		}
		if err := garage.IssueDate(report.Date, ""); err != nil {
			return err
		}
		results[report.ID] = report.Results
	}
	issues, err := db.GarageIssue.Query().Where(garageissue.HasEntityWith(scope), garageissue.InspectionIDNotNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		checks := results[*issue.InspectionID]
		if issue.InspectionCheck == nil || *issue.InspectionCheck < 0 || *issue.InspectionCheck >= len(checks) ||
			checks[*issue.InspectionCheck].Outcome != "fail" {
			return fmt.Errorf("%w: issue inspection source must reference a failed check", garage.ErrIssueInput)
		}
	}
	return nil
}

func validateRestoredIssueLabel(name, label string, limit int) error {
	if strings.TrimSpace(label) != label {
		return fmt.Errorf("%w: %s must be trimmed", garage.ErrIssueInput, name)
	}
	return garage.IssueText(name, label, limit, true)
}

func validateRestoredIssueText(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	scope := garageissue.HasEntityWith(entity.HasGroupWith(group.ID(gid)))
	issues, err := db.GarageIssue.Query().Where(scope).All(ctx)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if !slices.Contains([]string{"low", "moderate", "high", "critical"}, issue.Severity) {
			return fmt.Errorf("invalid restored issue severity")
		}
		if err := errors.Join(validateRestoredIssueLabel("issue title", issue.Title, 200),
			garage.IssueText("issue symptoms", issue.Symptoms, 4000, false)); err != nil {
			return err
		}
	}
	followups, err := db.GarageIssueFollowup.Query().Where(garageissuefollowup.HasIssueWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range followups {
		if err := validateRestoredIssueLabel("follow-up title", row.Title, 200); err != nil {
			return err
		}
	}
	transitions, err := db.GarageIssueTransition.Query().Where(garageissuetransition.HasIssueWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range transitions {
		required := row.State == "resolved" || row.State == "reopened"
		if err := garage.IssueText("transition notes", row.Notes, 4000, required); err != nil {
			return err
		}
	}
	visits, err := db.GarageIssueVisit.Query().Where(garageissuevisit.HasIssueWith(scope)).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range visits {
		if err := errors.Join(garage.IssueText("repair visit title", row.Title, 255, true),
			garage.IssueText("repair visit notes", row.Notes, 4000, false)); err != nil {
			return err
		}
		if visit := row.Edges.Visit; visit != nil {
			if entry := visit.Edges.Entry; entry == nil || entry.Name != row.Title ||
				types.DateFromDBTime(entry.Date).String() != row.Date {
				return fmt.Errorf("invalid restored linked repair visit snapshot")
			}
		}
	}
	return nil
}

func validateRestoredObservations(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	observations, err := db.GarageObservation.Query().
		Where(garageobservation.HasIssueWith(garageissue.HasEntityWith(entity.HasGroupWith(group.ID(gid))))).
		All(ctx)
	if err != nil {
		return err
	}
	var needsEvidence []uuid.UUID
	for _, row := range observations {
		if err := errors.Join(
			validateRestoredIssueLabel("observation source", row.Source, 100),
			garage.IssueText("observed symptoms", row.Symptoms, 4000, false),
			garage.IssueText("technician finding", row.Finding, 4000, false),
			garage.IssueText("private observation notes", row.PrivateNotes, 4000, false),
		); err != nil {
			return err
		}
		if strings.TrimSpace(row.Symptoms+row.Finding+row.PrivateNotes) == "" && row.ReadingID == nil && len(row.Codes) == 0 {
			needsEvidence = append(needsEvidence, row.ID)
		}
	}
	// Batch high-volume archives without exceeding SQLite's SQL bind limit.
	for batch := range slices.Chunk(needsEvidence, 500) {
		var owners []uuid.UUID
		err := db.GarageIssueEvidence.Query().Where(garageissueevidence.ObservationIDIn(batch...)).
			Unique(true).Select(garageissueevidence.FieldObservationID).Scan(ctx, &owners)
		if err != nil {
			return err
		}
		if len(owners) != len(batch) {
			return fmt.Errorf("invalid empty restored issue observation")
		}
	}
	return nil
}

func validateRestoredRestorationProjects(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	projects, err := db.GarageRestorationProject.Query().
		Where(garagerestorationproject.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).All(ctx)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if err := errors.Join(validateRestoredIssueLabel("project name", project.Name, 200),
			garage.IssueText("private project notes", project.PrivateNotes, 4000, false), planningMoney(project.BudgetMinor)); err != nil {
			return err
		}
		if !validRestorationStatus(project.Status) || (project.BudgetMinor != nil) != (project.BudgetCurrency != "") {
			return fmt.Errorf("%w: invalid restored project status, budget currency, or task count", garage.ErrIssueInput)
		}
	}
	scope := garagerestorationproject.HasEntityWith(entity.HasGroupWith(group.ID(gid)))
	tasks, err := db.GarageRestorationTask.Query().Where(garagerestorationtask.HasProjectWith(scope)).All(ctx)
	if err != nil {
		return err
	}
	counts := make(map[uuid.UUID]int, len(projects))
	for _, task := range tasks {
		counts[task.ProjectID]++
		if counts[task.ProjectID] > maxRestorationTasks {
			return fmt.Errorf("%w: too many restored tasks for one project", garage.ErrIssueInput)
		}
		in := RestorationTaskInput{Name: task.Name, Position: task.Position, Phase: task.Phase, Status: task.Status,
			Progress: task.Progress, StorageLabel: task.StorageLabel, PartWanted: task.PartWanted, Sourcing: task.Sourcing,
			Reversal: task.Reversal, PrivateNotes: task.PrivateNotes, EstimateMinor: task.EstimateMinor, CommitmentMinor: task.CommitmentMinor}
		if err := validateRestorationTaskValues(in); err != nil {
			return err
		}
		if (task.EstimateMinor != nil || task.CommitmentMinor != nil) != (task.PlanningCurrency != "") {
			return fmt.Errorf("%w: invalid restored task planning currency", garage.ErrIssueInput)
		}
	}
	return nil
}
