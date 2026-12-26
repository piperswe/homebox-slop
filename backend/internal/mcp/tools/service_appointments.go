package tools

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const appointmentMaxItems = "maxItems"

func serviceAppointmentTools(env *Env) []ToolDef {
	book := scheduleWriteSchema(map[string]any{
		"name": propStr("Appointment title"), "notes": propStr("Appointment notes"),
		"scheduledDate": propStr("Local appointment day in YYYY-MM-DD"),
		"targets":       map[string]any{"type": schemaTypeArray, keyItems: scheduleOccurrenceSchema(), "minItems": 1, appointmentMaxItems: 50},
	}, "name", "scheduledDate", "targets")
	complete := scheduleWriteSchema(map[string]any{
		"visit": serviceVisitSchema(),
		"performed": map[string]any{"type": schemaTypeArray, appointmentMaxItems: 50, keyItems: schemaObj(map[string]any{
			"targetId":     propSafeID("Appointment target UUID"),
			"lineIndex":    propInt("Zero-based position of the qualifying actual visit line", intPtr(0), intPtr(99)),
			"expectedLink": propSafeID("Current checklist link UUID when replacing invalidated evidence"),
		}, "targetId", "lineIndex")},
	}, "visit", "performed", "expectedRevision")
	return []ToolDef{
		{
			Name:        "vehicles_reminder_status",
			Description: "Read whether this collection's Garage reminders are paused, need restore review, or have uncertain delivery outcomes. Includes the last evaluation and failure times.",
			InputSchema: schemaObj(map[string]any{}),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.ReminderStatus(auth)
			},
		},
		{
			Name:        "vehicles_service_appointments",
			Description: "Read one appointment or a page for one item. Includes its Maintenance entry, revision, outstanding and performed targets, and current checklist link tokens.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Item UUID"), scheduleRecordArg: propSafeID("Optional appointment UUID"),
				serviceCursor: propSafeID("Appointment cursor"), usageLimit: propInt("Page size", intPtr(1), intPtr(100)),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, id, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				if id != uuid.Nil {
					return env.Services.Garage.ServiceAppointment(auth, item, id, time.Now())
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ServiceAppointments(auth, item, cursor, limit, time.Now())
			},
		},
		scheduleWriteTool("vehicles_service_appointment_save", "Book several current service occurrences in one visit. Supply the appointment ID and revision to reschedule or edit its targets.",
			book, false, false, env, (*services.GarageService).SaveServiceAppointment),
		scheduleWriteTool("vehicles_service_appointment_cancel", "Cancel a pending appointment and return its work to the schedule. The original appointment is retained.",
			scheduleWriteSchema(map[string]any{}, "expectedRevision"), true, true, env, (*services.GarageService).CancelServiceAppointment),
		scheduleWriteTool("vehicles_service_appointment_preview", "Preview the actual visit and its performed target selections. Non-selected targets will remain outstanding.",
			complete, true, false, env,
			func(g *services.GarageService, auth services.Context, item, id uuid.UUID, in repo.ServiceAppointmentCompletion, now time.Time) (repo.ServiceVisit, error) {
				return g.CompleteServiceAppointment(auth, item, id, in, true, now)
			}),
		scheduleWriteTool("vehicles_service_appointment_complete", "Complete the appointment as one actual service visit. Select performed targets and the qualifying actual line for each. Unperformed work remains outstanding.",
			complete, true, false, env,
			func(g *services.GarageService, auth services.Context, item, id uuid.UUID, in repo.ServiceAppointmentCompletion, now time.Time) (repo.ServiceVisit, error) {
				return g.CompleteServiceAppointment(auth, item, id, in, false, now)
			}),
	}
}
