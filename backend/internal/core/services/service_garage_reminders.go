package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type garageReminderSender func(context.Context, reminders.Dispatch) reminders.Result

func (svc *BackgroundService) RunGarageReminders(ctx context.Context, startup bool) error {
	return svc.sweepGarageReminders(ctx, time.Now, svc.sendGarageReminder, startup)
}

func (svc *BackgroundService) sweepGarageReminders(ctx context.Context, now func() time.Time, send garageReminderSender, startup bool) error {
	if svc.garageEmergencyStop {
		return nil
	}
	groups, err := svc.repos.Groups.GetAllGroups(ctx, uuid.Nil)
	if err != nil {
		return err
	}
	store := svc.repos.Garage.ReminderStore(svc.garageEmergencyStop)
	engine := reminders.Engine{Store: store, Now: now, Send: send}
	var failures []error
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if !group.Garage.Enabled || group.Garage.RemindersPaused {
			continue
		}
		if err := svc.sweepGarageCollection(ctx, store, engine, group, startup); err != nil {
			failures = append(failures, fmt.Errorf("garage reminder collection %s: %w", group.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (svc *BackgroundService) sweepGarageCollection(ctx context.Context, store repo.GarageReminderStore, engine reminders.Engine, group repo.Group, startup bool) error {
	now := engine.Now()
	if err := store.ExpireInterrupted(ctx, group.ID, now); err != nil {
		return err
	}
	run, err := store.RunState(ctx, group.ID)
	if err != nil {
		return err
	}
	fullPass, err := garageReminderFullPass(run, group.Garage.TimeZone, now, startup)
	if err != nil {
		return err
	}
	notifiers, err := svc.repos.Notifiers.GetActiveByGroup(ctx, group.ID)
	if err != nil {
		return err
	}
	destinations := make([]uuid.UUID, 0, len(notifiers))
	for _, destination := range notifiers {
		destinations = append(destinations, destination.ID)
	}
	load := store.RetryItems
	if fullPass {
		load = store.Page
	}
	var failures []error
	evaluated := fullPass
	cursor := uuid.Nil
	if len(destinations) != 0 {
		for {
			items, next, loadErr := load(ctx, group.ID, cursor, now)
			if loadErr != nil {
				failures = append(failures, loadErr)
				evaluated = false
				break
			}
			for _, item := range items {
				if err := engine.Deliver(ctx, group.ID, item.ID, item.Notices, destinations); err != nil {
					failures = append(failures, err)
					evaluated = false
				}
			}
			if next == uuid.Nil || ctx.Err() != nil {
				break
			}
			cursor = next
		}
	}
	if evaluated || len(failures) != 0 {
		var generation int64
		if run != nil {
			generation = run.DesiredGeneration
		}
		if err := store.RecordRun(ctx, group.ID, generation, evaluated && ctx.Err() == nil, len(failures) != 0, now); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func garageReminderFullPass(run *ent.GarageReminderRun, zoneName string, now time.Time, startup bool) (bool, error) {
	if startup || run == nil || run.LastEvaluatedAt == nil || run.DesiredGeneration != run.EvaluatedGeneration {
		return true, nil
	}
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		return false, err
	}
	return now.In(zone).Format(time.DateOnly) != run.LastEvaluatedAt.In(zone).Format(time.DateOnly), nil
}

func (svc *BackgroundService) sendGarageReminder(ctx context.Context, dispatch reminders.Dispatch) reminders.Result {
	if ctx.Err() != nil {
		return reminders.Rejected
	}
	err := validate.SendNotifierMessage(dispatch.URL, garageReminderMessage(dispatch), svc.notifierConfig)
	if err == nil {
		return reminders.Accepted
	}
	var networkError net.Error
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &networkError) && networkError.Timeout()) {
		return reminders.Unknown
	}
	return reminders.Rejected
}

func garageReminderMessage(dispatch reminders.Dispatch) string {
	var body strings.Builder
	fmt.Fprintf(&body, "Homebox Garage · %s\n", strings.Join(strings.Fields(dispatch.ItemName), " "))
	shown := make(map[reminders.Work]reminders.Source)
	var order []reminders.Work
	for _, source := range dispatch.Sources {
		if source.IssueFollowupID != uuid.Nil {
			fmt.Fprintf(&body, "Issue follow-up due %s — %s\n", source.Day, strings.Join(strings.Fields(source.Name), " "))
			continue
		}
		if source.BookingID != uuid.Nil {
			fmt.Fprintf(&body, "Appointment on %s — %s\n", source.Day, strings.Join(strings.Fields(source.Name), " "))
			continue
		}
		previous, exists := shown[source.Work]
		if !exists {
			order = append(order, source.Work)
		}
		if !exists || !reminders.StageCovered(source.Stage, previous.Stage) ||
			(source.Stage == previous.Stage && source.Day != "" && (previous.Day == "" || source.Day < previous.Day)) {
			shown[source.Work] = source
		}
	}
	for _, work := range order {
		source := shown[work]
		name := strings.Join(strings.Fields(source.Name), " ")
		switch source.Stage {
		case reminders.CheckReading:
			fmt.Fprintf(&body, "Check the meter reading for %s\n", name)
		case reminders.Approaching:
			fmt.Fprintf(&body, "Coming due — %s", name)
		case reminders.Due:
			fmt.Fprintf(&body, "Due — %s", name)
		}
		if source.Stage != reminders.CheckReading {
			if source.Day != "" {
				fmt.Fprintf(&body, " (%s)", source.Day)
			}
			body.WriteByte('\n')
		}
	}
	return body.String()
}
