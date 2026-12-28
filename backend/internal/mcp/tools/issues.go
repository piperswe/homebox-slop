package tools

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	issueTitleField    = "title"
	issueStatusField   = "status"
	issueEvidenceField = "evidence"
)

func issueTimelineSchema() map[string]any {
	schema := schemaObj(map[string]any{
		"id": propSafeID("Item UUID"), scheduleRecordArg: propSafeID("Issue UUID"), serviceCursor: propSafeID("Timeline cursor ID paired with beforeDate"),
		"beforeDate": propStr("Timeline cursor date paired with cursor"), usageLimit: propInt("Page size", intPtr(1), intPtr(100)),
	}, "id", scheduleRecordArg)
	schema["dependentRequired"] = map[string][]string{
		serviceCursor: {"beforeDate"},
		"beforeDate":  {serviceCursor},
	}
	return schema
}

func issueTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_open_issues", Description: "List unresolved issues for an item, with their total count and nearest open follow-up dates.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Item UUID"), serviceCursor: propSafeID("Issue cursor"), usageLimit: propInt("Page size", intPtr(1), intPtr(100)),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.Issues(auth, item, cursor, limit, true)
			},
		},
		{
			Name: "vehicles_issue_evidence", Description: "Read a shareable issue timeline of dated states, observations, and repair attempts with private text and evidence files omitted.",
			InputSchema: issueTimelineSchema(),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				date, _ := getString(args, "beforeDate")
				var before *repo.IssueTimelineCursor
				if (date != "") != (cursor != uuid.Nil) {
					return nil, NewStructuredError(errCodeValidation, "cursor and beforeDate must be supplied together")
				}
				if date != "" {
					before = &repo.IssueTimelineCursor{ID: cursor, Date: date}
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.CustomerIssueHistory(auth, item, record, before, limit)
			},
		},
		scheduleWriteTool("vehicles_issue_save", "Record or edit a confirmed issue. To confirm a proposed failed check, supply inspectionId and the zero-based inspectionCheck together.",
			scheduleWriteSchema(map[string]any{
				issueTitleField: propStr("Short title"), "symptoms": propStr("Observed symptoms"),
				"severity": propStr("low, moderate, high, or critical"), "firstDate": propStr("First known occurrence date, if known"),
				"inspectionId": propSafeID("Report UUID"), "inspectionCheck": propInt("Zero-based failed check", intPtr(0), intPtr(49)),
			}, issueTitleField, "severity"), false, false, env, (*services.GarageService).SaveIssue),
		scheduleWriteTool("vehicles_issue_transition", "Move an issue to investigating, monitoring, resolved, or reopened. Resolving or reopening requires a reason.",
			scheduleWriteSchema(map[string]any{"state": propStr("New state"), keyNotes: propStr("Private transition notes")},
				"expectedRevision", "state"), true, false, env, (*services.GarageService).TransitionIssue),
		scheduleWriteTool("vehicles_issue_observe", "Append a dated symptom, finding, diagnostic code, or linked reading to an existing issue.",
			scheduleWriteSchema(map[string]any{
				"date": propStr("Observation date"), "source": propStr("Observer or source"), "symptoms": propStr("Observed symptoms"),
				"finding": propStr("Technician finding"), "privateNotes": propStr("Private notes"), keyReadingID: propSafeID("Confirmed reading UUID"),
				"codes":            map[string]any{"type": schemaTypeArray, keyItems: propStr("Diagnostic code"), appointmentMaxItems: 30},
				issueEvidenceField: issueEvidenceSchema(),
			}, "date", "source"), true, false, env, (*services.GarageService).RecordIssueObservation),
		scheduleWriteTool("vehicles_issue_link_visit", "Link an existing visit to an issue as a repair attempt. The visit determines its own cost and the issue retains its state.",
			scheduleWriteSchema(map[string]any{"visitId": propSafeID("Visit UUID"), keyNotes: propStr("Private notes about the repair attempt")},
				"visitId"), true, false, env, (*services.GarageService).LinkIssueVisit),
		issueChildTool("vehicles_issue_followup_save", "Schedule, reschedule, or close an issue follow-up.",
			"issueId", scheduleWriteSchema(map[string]any{
				issueTitleField: propStr("Follow-up action"), "dueDate": propStr("Due date in the collection calendar"), "closed": propBool("Close and retain in history"),
			}, issueTitleField, "dueDate"), env, (*services.GarageService).SaveIssueFollowup),
		scheduleWriteTool("vehicles_inspection_checklist_save", "Create or edit a reusable inspection checklist for an item.",
			scheduleWriteSchema(map[string]any{
				"name": propStr("Checklist name"), "checks": map[string]any{"type": schemaTypeArray, appointmentMaxItems: 50,
					keyItems: schemaObj(map[string]any{"name": propStr("Check name"), "unit": propStr("Unit for measured checks"), "method": propStr("Measurement method")}, "name")},
			}, "name", "checks"), false, false, env, (*services.GarageService).SaveIssueChecklist),
		scheduleWriteTool("vehicles_inspection_record", "Record the results of a specific checklist revision. Mark failed results for explicit issue confirmation.",
			scheduleWriteSchema(map[string]any{
				"checklistId": propSafeID("Checklist UUID"), "checklistRevision": propInt("Current checklist revision", intPtr(1), nil),
				"visitId": propSafeID("Optional visit UUID"), "date": propStr("Performed date"), "privateNotes": propStr("Private notes"),
				"answers": map[string]any{"type": schemaTypeArray, appointmentMaxItems: 50,
					keyItems: schemaObj(map[string]any{"outcome": propStr("pass, fail, or not_checked"), "value": propStr("Measured decimal, if applicable")}, "outcome")},
				issueEvidenceField: issueEvidenceSchema(),
			}, "checklistId", "checklistRevision", "date", "answers"), false, false, env,
			func(g *services.GarageService, auth services.Context, item, _ uuid.UUID, in repo.IssueInspectionInput, now time.Time) (services.IssueWriteResult, error) {
				return g.RecordIssueInspection(auth, item, in, now)
			}),
		scheduleWriteTool("vehicles_restoration_project_save", "Plan or update an item restoration project, with an optional budget in currency minor units.",
			scheduleWriteSchema(map[string]any{"name": propStr("Project name"), issueStatusField: propStr("planned, active, blocked, or completed"),
				"privateNotes": propStr("Private project notes"), "budgetMinor": propInt("Budget in minor units", intPtr(0), nil)},
				"name", issueStatusField), false, false, env, (*services.GarageService).SaveRestorationProject),
		issueChildTool("vehicles_restoration_task_save", "Plan or edit an ordered restoration task and optionally link existing issue, work, inventory, or evidence.",
			"projectId", scheduleWriteSchema(map[string]any{
				"name": propStr("Task name"), "position": propInt("Task order", intPtr(0), intPtr(10000)),
				"phase":          propStr("teardown, storage, sourcing, work, reassembly, or verification"),
				issueStatusField: propStr("planned, active, blocked, or completed"), "progress": propInt("Completion percent", intPtr(0), intPtr(100)),
				"issueId": propSafeID("Issue UUID"), "visitId": propSafeID("Visit UUID"), keyPartID: propSafeID("Inventory part UUID"),
				"locationId": propSafeID("Inventory location UUID"), "storageLabel": propStr("Label on stored parts or their container"),
				"partWanted": propStr("Part sought"), "sourcing": propStr("Supplier or sourcing notes"), "reversal": propStr("Reversal instructions"),
				"privateNotes": propStr("Private notes"), "estimateMinor": propInt("Estimate in minor units", intPtr(0), nil),
				"commitmentMinor": propInt("Commitment in minor units", intPtr(0), nil), issueEvidenceField: issueEvidenceSchema(),
			}, "name", "phase", issueStatusField, "position", "progress"), env, (*services.GarageService).SaveRestorationTask),
	}
}

func issueEvidenceSchema() map[string]any {
	return map[string]any{"type": schemaTypeArray, appointmentMaxItems: 25, keyItems: schemaObj(map[string]any{
		garageImportAttachmentID: propSafeID("Collection attachment UUID"),
		"kind":                   propStr("evidence, or before or after for a restoration task"),
	}, garageImportAttachmentID, "kind")}
}

func issueChildTool[T any](name, desc, parentArg string, payload map[string]any, env *Env,
	write func(*services.GarageService, services.Context, uuid.UUID, uuid.UUID, uuid.UUID, T, time.Time) (services.IssueWriteResult, error),
) ToolDef {
	return ToolDef{Name: name, Description: desc, Write: true,
		InputSchema: schemaObj(map[string]any{
			"id": propSafeID("Item UUID"), parentArg: propSafeID("Parent record UUID"),
			scheduleRecordArg: propSafeID("Existing record UUID"), schedulePayload: payload,
		}, "id", parentArg, schedulePayload),
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			auth, item, record, err := serviceArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			parent, err := requireUUID(args, parentArg)
			if err != nil {
				return nil, err
			}
			in, err := decodeUsagePayload[T](args, schedulePayload)
			if err != nil {
				return nil, err
			}
			return write(env.Services.Garage, auth, item, parent, record, in, time.Now())
		},
	}
}
