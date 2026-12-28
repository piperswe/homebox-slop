package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func usagePageSize(limit int) (int, error) {
	if limit == 0 {
		return 30, nil
	}
	if limit < 0 || limit > 100 {
		return 0, fmt.Errorf("%w: page size must be between 1 and 100", garage.ErrUsageInput)
	}
	return limit, nil
}

func (s *GarageService) Meters(ctx Context, itemID, cursor uuid.UUID, limit int, now time.Time) (repo.MeterList, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.MeterList{}, err
	}
	return s.repos.Garage.ListUsageMeters(ctx, ctx.GID, itemID, cursor, size, now, s.emergencyStop)
}

func (s *GarageService) MeterHistory(ctx Context, itemID, meterID, cursor uuid.UUID, limit int, now time.Time) (repo.UsagePage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.UsagePage{}, err
	}
	return s.repos.Garage.UsageHistory(ctx, ctx.GID, itemID, meterID, cursor, size, now)
}

func (s *GarageService) ReadingCorrections(ctx Context, itemID, meterID, readingID, cursor uuid.UUID, limit int) (repo.ReadingCorrectionPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ReadingCorrectionPage{}, err
	}
	return s.repos.Garage.UsageCorrections(ctx, ctx.GID, itemID, meterID, readingID, cursor, size)
}

func (s *GarageService) SaveMeter(ctx Context, itemID, meterID uuid.UUID, update repo.MeterUpdate, now time.Time) (repo.MeterSummary, error) {
	update.Name = strings.TrimSpace(update.Name)
	if err := repo.ValidateMeterSettings(update); err != nil {
		return repo.MeterSummary{}, err
	}
	if (meterID == uuid.Nil && update.ExpectedRevision != 0) || (meterID != uuid.Nil && update.ExpectedRevision < 1) {
		return repo.MeterSummary{}, fmt.Errorf("%w: meter edits require its current revision", garage.ErrUsageInput)
	}
	payload := struct {
		Item, Meter uuid.UUID
		Settings    repo.MeterUpdate
	}{itemID, meterID, update}
	result, err := s.usageCommand(ctx, now, "meter_save", update.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveUsageMeter(ctx, tx, ctx.GID, itemID, meterID, update, now)
	})
	if err != nil {
		return repo.MeterSummary{}, err
	}
	return s.repos.Garage.UsageMeter(ctx, ctx.GID, itemID, result)
}

func (s *GarageService) PreviewReading(ctx Context, change repo.UsageReadingChange, now time.Time) (repo.ReadingView, error) {
	if s.emergencyStop {
		return repo.ReadingView{}, repo.ErrGarageEmergencyStop
	}
	if err := prepareUsageReading(ctx, &change); err != nil {
		return repo.ReadingView{}, err
	}
	return s.repos.Garage.PreviewUsageReading(ctx, ctx.GID, change, now)
}

// RecordReading is the common command for manual entry and future visit,
// inspection, import and connector observations. Source is assigned by the
// server, while source keys can identify long-lived submissions.
func (s *GarageService) RecordReading(ctx Context, change repo.UsageReadingChange, now time.Time) (repo.ReadingView, error) {
	if err := prepareUsageReading(ctx, &change); err != nil {
		garage.CountRejectedReading(ctx)
		return repo.ReadingView{}, err
	}
	payload := struct {
		Item, Meter, Reading uuid.UUID
		Odometer             bool
		Source               string
		Update               repo.ReadingUpdate
	}{change.ItemID, change.MeterID, change.ReadingID, change.Odometer, change.Source, change.Update}
	id, err := s.usageCommand(ctx, now, "meter_reading", change.Update.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyUsageReading(ctx, tx, ctx.GID, change, now)
	})
	if err != nil {
		if errors.Is(err, garage.ErrUsageInput) || errors.Is(err, repo.ErrUsageRevision) ||
			errors.Is(err, repo.ErrUsageSegment) || errors.Is(err, repo.ErrUsageSource) || errors.Is(err, repo.ErrGarageRequestConflict) ||
			errors.Is(err, repo.ErrGarageIdentity) || errors.Is(err, repo.ErrServiceReading) {
			garage.CountRejectedReading(ctx)
		}
		return repo.ReadingView{}, err
	}
	return s.repos.Garage.UsageReading(ctx, ctx.GID, change.ItemID, id)
}

func prepareUsageReading(ctx Context, change *repo.UsageReadingChange) error {
	if change.Source == "" {
		change.Source = "manual"
	}
	change.Update.Reason = strings.TrimSpace(change.Update.Reason)
	change.Update.SourceKey = strings.TrimSpace(change.Update.SourceKey)
	if change.ReadingID != uuid.Nil {
		switch {
		case IsWorkloadIdentityAuth(ctx):
			change.Actor = "Workload identity"
		case ctx.UID != uuid.Nil && ctx.User != nil && strings.TrimSpace(ctx.User.Name) != "":
			change.ActorID, change.Actor = ctx.UID, ctx.User.Name
		default:
			change.ActorID, change.Actor = ctx.UID, "Collection member"
		}
	}
	return repo.ValidateUsageChange(*change)
}

func (s *GarageService) usageCommand(ctx Context, now time.Time, name, key string, input any, apply func(*ent.Tx) (uuid.UUID, error)) (uuid.UUID, error) {
	if strings.TrimSpace(key) == "" || len(key) > 255 || strings.ContainsRune(key, 0) {
		return uuid.Nil, fmt.Errorf("%w: provide a request key up to 255 bytes", garage.ErrUsageInput)
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return uuid.Nil, err
	}
	hash := sha256.Sum256(payload)
	caller := "user:" + ctx.UID.String()
	if credential, ok := ctx.Value(ContextWorkloadIdentity).(uuid.UUID); ok {
		caller = "workload:" + credential.String()
	}
	ref, replayed, err := s.Command(ctx, ctx.GID, now, repo.GarageCommand{
		Caller: caller, Name: name, Key: key, Digest: hex.EncodeToString(hash[:]),
	}, func(tx *ent.Tx) (string, error) {
		id, err := apply(tx)
		return id.String(), err
	})
	if err != nil {
		return uuid.Nil, err
	}
	if !replayed {
		s.repos.Entities.PublishVehicleMutation(ctx.GID)
	}
	return uuid.Parse(ref)
}
