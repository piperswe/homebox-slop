package repo

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type InstallationScheduleImpact struct {
	ItemID            uuid.UUID                       `json:"itemId"`
	ItemName          string                          `json:"itemName"`
	ProjectionLimited bool                            `json:"projectionLimited,omitempty"`
	Deadlines         []InstallationDeadlineImpact    `json:"deadlines"`
	Appointments      []InstallationAppointmentImpact `json:"appointments"`
}

type InstallationDeadlineState struct {
	State  garage.ScheduleState `json:"state"`
	Due    string               `json:"due"`
	Review bool                 `json:"review"`
}

type InstallationDeadlineImpact struct {
	Occurrence garage.ServiceOccurrenceKey `json:"occurrence"`
	RuleName   string                      `json:"ruleName"`
	Before     *InstallationDeadlineState  `json:"before,omitempty" extensions:"x-nullable,x-omitempty"`
	After      *InstallationDeadlineState  `json:"after,omitempty"  extensions:"x-nullable,x-omitempty"`
}

type InstallationAppointmentImpact struct {
	AppointmentID uuid.UUID `json:"appointmentId"`
	TargetID      uuid.UUID `json:"targetId"`
	Name          string    `json:"name"`
	TargetName    string    `json:"targetName"`
	Date          string    `json:"date"`
	WasAvailable  bool      `json:"wasAvailable"`
	Available     bool      `json:"available"`
}

type installationScheduleSnapshot struct {
	id                uuid.UUID
	name              string
	projectionLimited bool
	statuses          []garage.ServicePlanProgress
	appointments      []installationAppointmentSnapshot
}

type installationAppointmentSnapshot struct {
	InstallationAppointmentImpact
	affectedRole bool
}

func addInstallationImpactAncestors(affected map[uuid.UUID]map[uuid.UUID]bool, states map[uuid.UUID]installationState, today string) {
	at := garage.UsagePoint{Date: today, Order: 1_000_000}
	parents := make(map[uuid.UUID]uuid.UUID)
	for _, state := range states {
		if !state.Voided && garage.CompareUsagePoints(state.Start, at) <= 0 &&
			(state.End == nil || garage.CompareUsagePoints(*state.End, at) > 0) {
			parents[state.PartID] = state.HostID
		}
	}
	for part := range affected {
		for parent := parents[part]; parent != uuid.Nil; parent = parents[parent] {
			if _, found := affected[parent]; found {
				break
			}
			// Ancestor appointments appear when their availability changes.
			affected[parent] = map[uuid.UUID]bool{}
		}
	}
}

func readInstallationScheduleImpact(ctx context.Context, db *ent.Client, collection *ent.Group, affected map[uuid.UUID]map[uuid.UUID]bool, now time.Time) ([]installationScheduleSnapshot, error) {
	var ids []uuid.UUID
	for id := range affected {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return nil, err
	}
	data, err := loadScheduleData(ctx, db, collection.ID, ids, today)
	if err != nil {
		return nil, err
	}
	result := make([]installationScheduleSnapshot, 0, len(ids))
	for _, id := range ids {
		item, err := usageItem(ctx, db, collection.ID, id)
		if err != nil {
			return nil, err
		}
		snapshot, err := data.snapshot(item, collection, today, now, false)
		if err != nil {
			return nil, err
		}
		appointments, err := readInstallationAppointments(ctx, db, collection.ID, id, affected[id], appointmentStatuses(snapshot.Statuses))
		if err != nil {
			return nil, err
		}
		result = append(result, installationScheduleSnapshot{id: id, name: item.Name, projectionLimited: snapshot.ProjectionLimited,
			statuses: snapshot.Statuses, appointments: appointments})
	}
	return result, nil
}

func readInstallationAppointments(ctx context.Context, db *ent.Client, gid, item uuid.UUID, roles map[uuid.UUID]bool, statuses map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress) ([]installationAppointmentSnapshot, error) {
	rows, err := appointmentsForItem(db, gid, item).Where(serviceappointment.StateEQ(serviceappointment.StatePending)).
		Order(serviceappointment.ByID()).WithEntry().WithTargets(appointmentTargets).All(ctx)
	if err != nil {
		return nil, err
	}
	var result []installationAppointmentSnapshot
	for _, row := range rows {
		for _, target := range row.Edges.Targets {
			if target.Outcome != serviceappointmenttarget.OutcomePending {
				continue
			}
			view := appointmentTargetView(target, statuses)
			result = append(result, installationAppointmentSnapshot{
				InstallationAppointmentImpact: InstallationAppointmentImpact{AppointmentID: row.ID, TargetID: target.ID, Name: row.Edges.Entry.Name,
					TargetName: view.Name, Date: types.DateFromDBTime(row.Edges.Entry.ScheduledDate).String(), Available: view.Available},
				affectedRole: roles == nil || roles[view.Target.RoleID],
			})
		}
	}
	return result, nil
}

func installationDeadlineState(progress garage.ServicePlanProgress) *InstallationDeadlineState {
	if progress.RuleID == uuid.Nil || progress.Suppression != "" ||
		(progress.Decision != nil && (progress.Decision.Kind == garage.ServiceSkip || progress.Decision.Kind == garage.ServiceSnooze)) {
		return nil
	}
	state := InstallationDeadlineState{State: progress.State, Review: progress.ApplicabilityReview}
	if progress.Calendar != nil && progress.Calendar.Due != nil {
		state.Due = progress.Calendar.Due.Earliest
	}
	return &state
}

func compareInstallationScheduleImpact(before, after []installationScheduleSnapshot) []InstallationScheduleImpact {
	var changes []InstallationScheduleImpact
	for i, current := range after {
		previous := before[i]
		impact := InstallationScheduleImpact{ItemID: current.id, ItemName: current.name,
			ProjectionLimited: previous.projectionLimited || current.projectionLimited,
			Deadlines:         []InstallationDeadlineImpact{}, Appointments: []InstallationAppointmentImpact{}}
		if !impact.ProjectionLimited {
			impact.Deadlines = compareInstallationDeadlines(previous.statuses, current.statuses)
		}
		oldAvailability := make(map[uuid.UUID]bool, len(previous.appointments))
		for _, target := range previous.appointments {
			oldAvailability[target.TargetID] = target.Available
		}
		for _, target := range current.appointments {
			target.WasAvailable = oldAvailability[target.TargetID]
			if impact.ProjectionLimited || target.affectedRole || target.WasAvailable != target.Available {
				impact.Appointments = append(impact.Appointments, target.InstallationAppointmentImpact)
			}
		}
		if impact.ProjectionLimited || len(impact.Deadlines) > 0 || len(impact.Appointments) > 0 {
			changes = append(changes, impact)
		}
	}
	return changes
}

func compareInstallationDeadlines(before, after []garage.ServicePlanProgress) []InstallationDeadlineImpact {
	changes := []InstallationDeadlineImpact{}
	oldStatuses := appointmentStatuses(before)
	for _, progress := range after {
		old := installationDeadlineState(oldStatuses[progress.Occurrence])
		updated := installationDeadlineState(progress)
		if updated != nil && (old == nil || *old != *updated) {
			changes = append(changes, InstallationDeadlineImpact{progress.Occurrence, progress.RuleName, old, updated})
		}
		delete(oldStatuses, progress.Occurrence)
	}
	for _, progress := range before {
		if _, removed := oldStatuses[progress.Occurrence]; removed {
			if state := installationDeadlineState(progress); state != nil {
				changes = append(changes, InstallationDeadlineImpact{Occurrence: progress.Occurrence, RuleName: progress.RuleName,
					Before: state})
			}
		}
	}
	return changes
}
