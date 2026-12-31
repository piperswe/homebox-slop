package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// number of days before warranty expiry to send notification
const warrantyNotifyLeadDays = garage.WarrantyReminderLeadDays

type Latest struct {
	Version string `json:"version"`
	Date    string `json:"date"`
}
type BackgroundService struct {
	repos               *repo.AllRepos
	latestMu            sync.RWMutex
	latest              Latest
	notifierConfig      *config.NotifierConf
	garageEmergencyStop bool
}

func (svc *BackgroundService) SendNotifiersToday(ctx context.Context) error {
	// Get All Groups
	groups, err := svc.repos.Groups.GetAllGroups(ctx, uuid.Nil)
	if err != nil {
		return err
	}

	now := time.Now()
	var failures []error
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if err := svc.sendLegacyNotifiers(ctx, group, now); err != nil {
			failures = append(failures, fmt.Errorf("legacy reminders for collection %s: %w", group.ID, err))
		}
	}
	return errors.Join(failures...)
}

func legacyReminderDays(settings repo.GarageSettings, now time.Time) (today, warrantyTarget types.Date, err error) {
	today = types.DateFromTime(now)
	if settings.UsesCollectionCalendar() {
		zone, err := time.LoadLocation(settings.TimeZone)
		if err != nil {
			return today, warrantyTarget, err
		}
		today = types.DateFromTime(now.In(zone))
	}
	return today, types.DateFromTime(today.Time().AddDate(0, 0, warrantyNotifyLeadDays)), nil
}

func (svc *BackgroundService) sendLegacyNotifiers(ctx context.Context, group repo.Group, now time.Time) error {
	today, warrantyTarget, err := legacyReminderDays(group.Garage, now)
	if err != nil {
		return err
	}
	entries, err := svc.repos.MaintEntry.GetScheduled(ctx, group.ID, today)
	if err != nil {
		return err
	}

	warrantyItems, err := svc.repos.Entities.GetWarrantyExpiringOn(ctx, group.ID, warrantyTarget)
	if err != nil {
		return err
	}

	if len(entries) == 0 && len(warrantyItems) == 0 {
		log.Debug().
			Str("group_name", group.Name).
			Str("group_id", group.ID.String()).
			Msg("No scheduled maintenance or expiring warranties for today")
		return nil
	}

	notifiers, err := svc.repos.Notifiers.GetActiveByGroup(ctx, group.ID)
	if err != nil {
		return err
	}

	if len(notifiers) == 0 {
		log.Debug().
			Str("group_name", group.Name).
			Str("group_id", group.ID.String()).
			Msg("No active notifiers configured")
		return nil
	}

	bldr := strings.Builder{}

	if len(entries) > 0 {
		bldr.WriteString("HomeBox Maintenance for (")
		bldr.WriteString(today.String())
		bldr.WriteString("):\n")

		for i := range entries {
			entry := entries[i]
			bldr.WriteString(" - ")
			bldr.WriteString(entry.Name)
			bldr.WriteString("\n")
		}
	}

	if len(warrantyItems) > 0 {
		if bldr.Len() > 0 {
			bldr.WriteString("\n")
		}
		bldr.WriteString("HomeBox Warranties expiring on (")
		bldr.WriteString(warrantyTarget.String())
		bldr.WriteString("):\n")

		for i := range warrantyItems {
			bldr.WriteString(" - ")
			bldr.WriteString(warrantyItems[i].Name)
			bldr.WriteString("\n")
		}
	}

	var sendErrs []error
	for i := range notifiers {
		if ctx.Err() != nil {
			break
		}
		// The collection's destination list may have been read before a
		// membership revocation or notifier change during an earlier delivery.
		// Re-read the active destination and current membership for each send.
		destination, err := svc.repos.Notifiers.GetActiveDestination(ctx, group.ID, notifiers[i].ID)
		if ent.IsNotFound(err) {
			continue
		}
		if err != nil {
			sendErrs = append(sendErrs, fmt.Errorf("notifier %s could not be checked: %w", notifiers[i].ID, err))
			continue
		}
		if err := validate.ValidateNotifierURLContext(ctx, destination.URL, svc.notifierConfig); err != nil {
			log.Error().
				Str("notifier_id", notifiers[i].ID.String()).
				Msg("notifier URL failed validation, skipping")
			sendErrs = append(sendErrs, fmt.Errorf("notifier %s failed validation", notifiers[i].ID))
			continue
		}

		err = validate.SendNotifierMessageContext(ctx, destination.URL, bldr.String(), svc.notifierConfig)

		if err != nil {
			sendErrs = append(sendErrs, fmt.Errorf("notifier %s failed delivery", notifiers[i].ID))
		}
	}

	return errors.Join(sendErrs...)
}

const releasePollTimeout = 15 * time.Second

func (svc *BackgroundService) GetLatestGithubRelease(ctx context.Context) error {
	client := &http.Client{Timeout: releasePollTimeout}
	return svc.fetchLatestGithubRelease(ctx, client, "https://api.github.com/repos/sysadminsmedia/homebox/releases/latest")
}

func (svc *BackgroundService) fetchLatestGithubRelease(ctx context.Context, client *http.Client, endpoint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("failed to create latest version request: %w", err)
	}

	req.Header.Set("User-Agent", "Homebox-Version-Checker")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to make latest version request: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			log.Printf("error closing latest version response body: %v", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("latest version unexpected status code: %d", resp.StatusCode)
	}

	// ignoring fields that are not relevant
	type Release struct {
		ReleaseVersion string    `json:"tag_name"`
		PublishedAt    time.Time `json:"published_at"`
	}

	var release Release
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return fmt.Errorf("failed to decode latest version response: %w", err)
	}

	svc.latestMu.Lock()
	svc.latest = Latest{
		Version: release.ReleaseVersion,
		Date:    release.PublishedAt.String(),
	}
	svc.latestMu.Unlock()

	return nil
}

func (svc *BackgroundService) GetLatestVersion() Latest {
	svc.latestMu.RLock()
	defer svc.latestMu.RUnlock()
	return svc.latest
}
