package tools

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	schedulePayload   = "settings"
	schedulePlanArg   = "planId"
	scheduleRecordArg = "recordId"
	scheduleMeterID   = "meterId"
)

func serviceScheduleTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_component_status", Description: "Read service plans and derived component status for any eligible item, including due reasons, readings, uncertainty, and separately labeled forecasts.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.ServiceSchedules(auth, item, time.Now())
			},
		},
		{
			Name: "vehicles_upcoming_maintenance", Description: "Read upcoming derived work and independent plan reasons for one item or a page of active collection items. Snoozed work remains visible. Items over the schedule budget have projectionLimited set.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Optional item UUID"), serviceCursor: propSafeID("Item cursor"), usageLimit: propInt("Requested page size. Scans up to 5 items per page. Follow nextCursor to continue.", intPtr(1), intPtr(100))}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				if _, present := args["id"]; present {
					item, err := requireUUID(args, "id")
					if err != nil {
						return nil, err
					}
					out, err := env.Services.Garage.ServiceSchedules(auth, item, time.Now())
					return map[string]any{"itemId": item, "today": out.Today, "upcoming": out.Upcoming, "projectionLimited": out.ProjectionLimited}, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ServiceUpcoming(auth, cursor, limit, time.Now())
			},
		},
		{
			Name: "vehicles_service_rule_revisions", Description: "Read the retained immutable revisions and original/overridden intervals of a rule.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Item UUID"), schedulePlanArg: propSafeID("Plan UUID"), scheduleRecordArg: propSafeID("Rule UUID"),
				"before": propInt("Show earlier revisions", intPtr(1), nil), usageLimit: propInt("Page size", intPtr(1), intPtr(100)),
			}, "id", schedulePlanArg, scheduleRecordArg),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, rule, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				plan, err := requireUUID(args, schedulePlanArg)
				if err != nil {
					return nil, err
				}
				before, _ := getInt(args, "before")
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ScheduleRuleRevisions(auth, item, plan, rule, before, limit)
			},
		},
		scheduleWriteTool("vehicles_service_plan_save", "Create or revision-check an edit to a manufacturer, preventive, or track plan. Set enabled to pause or resume it.",
			scheduleWriteSchema(map[string]any{
				"name": propStr("Plan name"), "basis": propStr("manufacturer, preventive or track"), "enabled": propBool("Enable this plan"),
				"severeDuty": propBool("Use severe-duty limits where configured"), "from": propStr("Optional local start date"), "through": propStr("Optional last active date"),
			}, "name", "basis"), false, false, env, (*services.GarageService).SaveSchedulePlan),
		scheduleWriteTool("vehicles_service_plan_clone", "Clone a plan and its latest rule revisions into an independent paused plan.",
			scheduleWriteSchema(map[string]any{"name": propStr("Name of the new plan")}, "name", "expectedRevision"), true, false, env, (*services.GarageService).CloneSchedulePlan),
		scheduleWriteTool("vehicles_service_plan_delete", "Permanently delete a plan and its rules, decisions and checklist links. Review it with vehicles_component_status first.",
			scheduleWriteSchema(map[string]any{}, "expectedRevision"), true, true, env, (*services.GarageService).DeleteSchedulePlan),
		scheduleRuleTool("vehicles_service_rule_save", "Save a new or edited service rule as an immutable revision. Use confirmed to authorize the selected intervals.",
			false, env, (*services.GarageService).SaveScheduleRule),
		scheduleRuleTool("vehicles_service_rule_preview", "Validate a proposed service rule with the save path and project its status without saving.",
			true, env, (*services.GarageService).PreviewScheduleRule),
		scheduleWriteTool("vehicles_service_event_save", "Create or update a track occurrence, ride, or seasonal storage period. For an occurrence generated from a series, select seriesId and occurrence.",
			scheduleContextSchema(), false, false, env, (*services.GarageService).SaveScheduleContext),
		scheduleWriteTool("vehicles_service_event_delete", "Permanently delete an event or storage period and its scoped checklist links. Deleting a series root also removes its occurrences.",
			scheduleWriteSchema(map[string]any{}, "expectedRevision"), true, true, env, (*services.GarageService).DeleteScheduleContext),
		scheduleWriteTool("vehicles_service_condition_save", "Record or correct a component observation or onboard indicator. Observations do not record a replacement.",
			scheduleConditionSchema(), false, false, env, (*services.GarageService).SaveScheduleCondition),
		scheduleWriteTool("vehicles_service_condition_delete", "Permanently delete a component measurement or condition report.",
			scheduleWriteSchema(map[string]any{}, "expectedRevision"), true, true, env, (*services.GarageService).DeleteScheduleCondition),
		scheduleWriteTool("vehicles_service_decision_apply", "Snooze, skip or clear a decision for one occurrence copied from component status.", scheduleDecisionSchema(), false, false, env,
			func(garage *services.GarageService, auth services.Context, item, _ uuid.UUID, in repo.ScheduleDecisionUpdate, now time.Time) (services.ScheduleWriteResult, error) {
				return garage.ApplyScheduleDecision(auth, item, in, now)
			}),
		scheduleWriteTool("vehicles_service_checklist_complete", "Link a qualifying recorded service line to a specific event, session, ride or storage checklist task.",
			scheduleWriteSchema(map[string]any{
				"occurrence": scheduleOccurrenceSchema(), "serviceLineId": propSafeID("Qualifying service line UUID"),
				"expectedLink": propSafeID("The current checklistLinkId from component status, required when replacing a link even if completionId is absent"),
			}, "occurrence", "serviceLineId"), false, false, env,
			func(garage *services.GarageService, auth services.Context, item, _ uuid.UUID, in repo.ScheduleCompletionUpdate, now time.Time) (services.ScheduleWriteResult, error) {
				return garage.LinkScheduleCompletion(auth, item, in, now)
			}),
	}
}

func scheduleWriteTool[T, R any](name, description string, payload map[string]any, existing, destructive bool, env *Env, write func(*services.GarageService, services.Context, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) ToolDef {
	required := []string{"id", schedulePayload}
	if existing {
		required = append(required, scheduleRecordArg)
	}
	tool := ToolDef{
		Name: name, Description: description, Write: true,
		InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID"), scheduleRecordArg: propSafeID("Existing record UUID"), schedulePayload: payload}, required...),
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			auth, item, record, err := serviceArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			in, err := decodeUsagePayload[T](args, schedulePayload)
			if err != nil {
				return nil, err
			}
			return write(env.Services.Garage, auth, item, record, in, time.Now())
		},
	}
	if destructive {
		tool.Annotations = &ToolAnnotations{Destructive: true}
	}
	return tool
}

func scheduleRuleTool[R any](name, description string, preview bool, env *Env, write func(*services.GarageService, services.Context, uuid.UUID, uuid.UUID, uuid.UUID, repo.ScheduleRuleUpdate, time.Time) (R, error)) ToolDef {
	return ToolDef{Name: name, Description: description, Write: !preview, Annotations: &ToolAnnotations{ReadOnly: preview, Idempotent: preview},
		InputSchema: schemaObj(map[string]any{
			"id": propSafeID("Item UUID"), schedulePlanArg: propSafeID("Plan UUID"), scheduleRecordArg: propSafeID("Rule UUID for editing"), schedulePayload: scheduleRuleSchema(preview),
		}, "id", schedulePlanArg, schedulePayload),
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			auth, item, rule, err := serviceArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			plan, err := requireUUID(args, schedulePlanArg)
			if err != nil {
				return nil, err
			}
			in, err := decodeUsagePayload[repo.ScheduleRuleUpdate](args, schedulePayload)
			if err != nil {
				return nil, err
			}
			return write(env.Services.Garage, auth, item, plan, rule, in, time.Now())
		},
	}
}

func scheduleWriteSchema(props map[string]any, required ...string) map[string]any {
	props[serviceRequestKey] = propStr("Unique retry key for this command")
	props["expectedRevision"] = propInt("Current revision when editing, zero when creating", intPtr(0), nil)
	return schemaObj(props, append(required, serviceRequestKey)...)
}

func scheduleRuleSchema(preview bool) map[string]any {
	props := map[string]any{
		"name": propStr("Rule name"), "operationRevision": propInt("Selected operation revision", intPtr(1), nil),
		"target": schemaObj(map[string]any{serviceRoleID: propStr("Role UUID; omit for the whole item"), "operation": propStr("Stable operation key"),
			"effect": propStr("Explicit effect from the operation catalog")}, "operation", "effect"),
		"mode":      propStr("rolling, once, fixed, condition, pre_ride, preparation, pre_session, post_event, storage_prep or storage_return"),
		"confirmed": propBool("The owner confirmed the values"), "retired": propBool("Retire an existing rule without deleting history"),
		"sourceName": propStr("Optional guideline source"), "sourceReference": propStr("Optional document name, section or source reference"),
		"effectiveFrom": propStr("Start using this revision on this local date"), "eligibleFrom": propStr("Earliest eligible work date"),
		"baseline":       schemaObj(map[string]any{"earliest": propStr("Earliest verified baseline date"), "latest": propStr("Latest verified baseline date")}),
		"baselineOrder":  propInt("Explicit same-day order where known", intPtr(0), intPtr(1_000_000)),
		"baselinePhase":  propStr("initial, subsequent, or omitted when unknown"),
		"fixedEarlyDays": propInt("Allowed fixed calendar completion lead", intPtr(0), nil), "fixedEarlyUsage": propStr("Allowed early fixed usage, in the subsequent unit"),
		"conditionSignal": propStr("Observation key"), "conditionComparison": propStr("reported_due, at_or_above or at_or_below"),
		"conditionThreshold": propStr("Exact decimal condition threshold"), "conditionUnit": propStr("Measurement unit"),
		"taskDays": propInt("Preparation lead or allowed completion days", intPtr(0), nil), "ridingOnly": propBool("Suppress prompts during storage"),
		"limits": map[string]any{"type": schemaTypeArray, "items": scheduleLimitSchema(), "maxItems": repo.MaxScheduleLimitVariants},
	}
	required := []string{"name", "target", "operationRevision", "mode"}
	if preview {
		props[serviceRequestKey] = propStr("Optional retry key accepted for compatibility")
		props[serviceExpectedRevision] = propInt("Current revision when editing, zero when creating", intPtr(0), nil)
		return schemaObj(props, required...)
	}
	return scheduleWriteSchema(props, required...)
}

func scheduleLimitSchema() map[string]any {
	return schemaObj(map[string]any{
		"variant": propStr("initial, subsequent, severe_initial or severe_subsequent"), scheduleMeterID: propSafeID("Meter UUID when usage applies"),
		"baselineReadingId": propSafeID("Exact reading UUID for a confirmed starting baseline"), "baselineLifetime": propStr("Verified lifetime baseline in the selected unit"),
		"dimension": propStr("Meter dimension returned by meters_list"), "months": propInt("Calendar months", intPtr(0), intPtr(1200)),
		"days": propInt("Calendar days", intPtr(0), intPtr(36600)), "leadDays": propInt("Calendar days for due soon", intPtr(0), nil),
		"amount": propStr("Exact usage limit"), "unit": propStr("Meter unit"), "leadUsage": propStr("Observed usage lead for due soon"),
		"sourceMonths": propInt("Original guideline months", intPtr(0), nil), "sourceDays": propInt("Original guideline days", intPtr(0), nil),
		"sourceAmount": propStr("Original guideline usage limit"), "sourceUnit": propStr("Original guideline usage unit"),
	}, "variant")
}

func scheduleContextSchema() map[string]any {
	return scheduleWriteSchema(map[string]any{
		"kind": propStr("track, ride or storage"), "name": propStr("Event or storage name"), "date": propStr("Start or event date"),
		"finishDate": propStr("Actual completion date or planned return from storage"), "timeZone": propStr("IANA time zone"),
		"repeatMonths": propInt("Months between occurrences", intPtr(0), intPtr(1200)), "repeatDays": propInt("Days between occurrences", intPtr(0), intPtr(36600)),
		"cancelled": propBool("Cancel pending prompts without deleting recorded work"), "seriesDate": propStr("Original recurring series date"),
		"seriesId": propSafeID("Parent series UUID for generating an occurrence"), "occurrence": propInt("One-based occurrence ordinal", intPtr(1), nil),
		"sessionCount": propInt("Track sessions", intPtr(0), intPtr(100)), "sessionsOpened": propInt("Sessions opened", intPtr(0), intPtr(100)),
		"sessionsClosed": propInt("Sessions closed", intPtr(0), intPtr(100)), "distance": propStr("Recorded track distance"),
		"distanceUnit": propStr("Track distance unit"), "duration": propStr("Recorded track time"), "durationUnit": propStr("Track time unit"),
	}, "kind")
}

func scheduleConditionSchema() map[string]any {
	return scheduleWriteSchema(map[string]any{
		serviceRoleID: propSafeID("Optional equipment role UUID"), "visitId": propSafeID("Visit UUID for independent before or after evidence"),
		"signal": propStr("Condition or measurement key"), "date": propStr("Local date observed"), serviceDayOrder: propInt("Same-day order where known", intPtr(0), nil),
		"value": propStr("Exact observation when numeric"), "unit": propStr("Measurement unit"), "method": propStr("How the condition was checked"),
		"source": propStr("Observation source"), "indicatedDue": propBool("Indicator reports service is due"),
		"afterService": propBool("This observation came after the linked service"), "verified": propBool("Confirm this observation"),
	}, "signal", "date")
}

func scheduleOccurrenceSchema() map[string]any {
	return schemaObj(map[string]any{
		"revisionId": propSafeID("Rule revision UUID"), "anchorId": propStr("Baseline UUID, copied from status"), "slot": propInt("Occurrence number", intPtr(1), nil),
		"contextId": propStr("Context UUID, copied from status"), "phase": propStr("Checklist phase or condition, copied from status"),
		"session": propInt("Session number", intPtr(0), intPtr(100)),
	}, "revisionId", "slot")
}

func scheduleDecisionSchema() map[string]any {
	return scheduleWriteSchema(map[string]any{
		"occurrence": scheduleOccurrenceSchema(), "kind": propStr("snooze, skip, or clear"), "reason": propStr("Why work was deferred; required for skip"),
		"untilDate": propStr("Local date to resume prompts"), "untilUsage": schemaObj(map[string]any{
			scheduleMeterID: propSafeID("Meter UUID"), "quantity": propStr("Normalized observed total to resume prompts"),
			"continuity": propInt("Confirmed meter run", intPtr(0), nil),
		}, "meterId", "quantity", "continuity"),
		"untilReading": schemaObj(map[string]any{
			scheduleMeterID: propSafeID("Meter UUID"), "quantity": propStr("Accumulated usage total"), "unit": propStr("Meter unit for the quantity"),
		}, "meterId", "quantity", "unit"),
	}, "occurrence", "kind")
}
