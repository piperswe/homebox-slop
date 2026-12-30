package repo

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectordraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectorgrant"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

type ConnectorPermission int

const (
	ConnectorReadings ConnectorPermission = iota + 1
	ConnectorSummaries
	ConnectorDiagnosticDrafts
	connectorHistoryLimit = 5000
)

func permitsConnector(row *ent.GarageConnectorGrant, permission ConnectorPermission) bool {
	switch permission {
	case ConnectorReadings:
		return row.AllowReadings && row.Source == garageconnectorgrant.SourceBmwCardata && row.MeterID != nil
	case ConnectorSummaries:
		return row.AllowSummary && row.Source == garageconnectorgrant.SourceBmwCardata && row.MeterID != nil
	case ConnectorDiagnosticDrafts:
		return row.Source == garageconnectorgrant.SourceElm327Obd2 && row.MeterID == nil
	default:
		return false
	}
}

func activeConnectorGrant(ctx context.Context, db *ent.Client, digest []byte, now time.Time) (*ent.GarageConnectorGrant, error) {
	grant, err := db.GarageConnectorGrant.Query().Where(garageconnectorgrant.SecretDigestEQ(digest),
		garageconnectorgrant.RevokedAtIsNil()).Only(ctx)
	// SQLite stores offsets as text. Compare the decoded instant so existing
	// grants and servers in any timezone use the same expiry boundary.
	if ent.IsNotFound(err) || (err == nil && !grant.ExpiresAt.After(now)) {
		return nil, ErrConnectorUnauthorized
	}
	return grant, err
}

// ChargeConnectorRequest spends a request before the caller parses its payload.
// The application transaction rechecks authorization, including revocation.
func (r *GarageRepository) ChargeConnectorRequest(ctx context.Context, digest []byte, now time.Time) error {
	if _, err := activeConnectorGrant(ctx, r.db, digest, now); err != nil {
		return err
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	grant, err := activeConnectorGrant(ctx, tx.Client(), digest, now)
	if err != nil {
		return err
	}
	window, count := now.Truncate(time.Minute), grant.RateCount
	if grant.RateWindow == nil || grant.RateWindow.Before(window) {
		count = 0
	} else {
		window = *grant.RateWindow
	}
	if count >= connectorRateLimit {
		return ErrConnectorLimit
	}
	if err := tx.GarageConnectorGrant.UpdateOneID(grant.ID).SetRateWindow(window).SetRateCount(count + 1).SetUpdatedAt(now).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func connectorAccess(ctx context.Context, tx *ent.Tx, digest []byte, now time.Time, permission ConnectorPermission) (*ent.GarageConnectorGrant, *ent.Group, error) {
	grant, err := activeConnectorGrant(ctx, tx.Client(), digest, now)
	if err != nil {
		return nil, nil, err
	}
	if !permitsConnector(grant, permission) {
		return nil, nil, ErrConnectorForbidden
	}
	group, err := connectorTarget(ctx, tx.Client(), grant.GroupID, grant.EntityID, grant.MeterID)
	if ent.IsNotFound(err) || errors.Is(err, ErrGarageIdentity) || errors.Is(err, ErrGarageDisabled) {
		return nil, nil, ErrConnectorForbidden
	}
	return grant, group, err
}

type ConnectorSummary struct {
	Source      garage.ConnectorSource `json:"source"`
	LastSyncAt  *time.Time             `json:"lastSyncAt,omitempty"  extensions:"x-nullable,x-omitempty"`
	SourceClock *time.Time             `json:"sourceClock,omitempty" extensions:"x-nullable,x-omitempty"`
	ReadingDate string                 `json:"readingDate"`
	Value       string                 `json:"value"`
	Unit        string                 `json:"unit"`
	Stale       bool                   `json:"stale"`
}

func (r *GarageRepository) ConnectorSummary(ctx context.Context, digest []byte, now time.Time) (ConnectorSummary, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ConnectorSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()
	grant, collection, err := connectorAccess(ctx, tx, digest, now, ConnectorSummaries)
	if err != nil {
		return ConnectorSummary{}, err
	}
	out := ConnectorSummary{Source: garage.ConnectorSource(grant.Source), LastSyncAt: grant.LastSyncAt, SourceClock: grant.SourceClock, Stale: true}
	latest, err := latestConnectorReading(ctx, tx, *grant.MeterID)
	if err != nil || latest == nil {
		return out, err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return ConnectorSummary{}, err
	}
	out.ReadingDate, out.Value, out.Unit = latest.ObservedDate, latest.RawValue, latest.RawUnit
	out.Stale = latest.ObservedDate < now.In(zone).AddDate(0, 0, -7).Format(time.DateOnly)
	return out, nil
}

func latestConnectorReading(ctx context.Context, tx *ent.Tx, meterID uuid.UUID) (*ent.UsageReading, error) {
	row, err := tx.UsageReading.Query().Where(usagereading.MeterID(meterID)).
		Order(ent.Desc(usagereading.FieldObservedDate), ent.Desc(usagereading.FieldDayOrder)).First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

func (r *GarageRepository) IngestConnectorReading(ctx context.Context, digest []byte, reading garage.ConnectorReading, now time.Time) (ConnectorResult, uuid.UUID, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ConnectorResult{}, uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()
	grant, collection, err := connectorAccess(ctx, tx, digest, now, ConnectorReadings)
	if err != nil {
		return ConnectorResult{}, uuid.Nil, err
	}
	status, err := r.applyConnectorReading(ctx, tx, grant, collection.GarageTimeZone, reading, now)
	if err != nil {
		return ConnectorResult{}, uuid.Nil, err
	}
	if err := markConnectorSync(ctx, tx, grant, reading.ObservedAt, now); err != nil {
		return ConnectorResult{}, uuid.Nil, err
	}
	if status == "accepted" && !collection.GarageEffectsPaused {
		if err := markGarageRemindersDirty(ctx, tx, grant.GroupID); err != nil {
			return ConnectorResult{}, uuid.Nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ConnectorResult{}, uuid.Nil, err
	}
	return ConnectorResult{Status: status}, grant.GroupID, nil
}

func (r *GarageRepository) applyConnectorReading(ctx context.Context, tx *ent.Tx, grant *ent.GarageConnectorGrant, timezone string, reading garage.ConnectorReading, now time.Time) (string, error) {
	value, err := reading.Normalize(now)
	if err != nil {
		return "", err
	}
	km, _ := new(big.Rat).SetString(value)
	if km.Cmp(big.NewRat(10_000_000, 1)) > 0 {
		return "", garage.ErrConnectorInput
	}
	source := garage.ConnectorSource(grant.Source).Label()
	stamp := reading.SourceKey()
	sourceKey := stamp + "." + garage.ConnectorFingerprint(value)
	previous, err := tx.UsageReading.Query().Where(usagereading.MeterID(*grant.MeterID),
		usagereading.Source(source), usagereading.SourceKeyHasPrefix(stamp+".")).Only(ctx)
	if err == nil {
		if previous.SourceKey == nil || *previous.SourceKey != sourceKey {
			return "", ErrConnectorConflict
		}
		return "duplicate", nil
	}
	if !ent.IsNotFound(err) {
		return "", err
	}
	old, err := tx.GarageConnectorDraft.Query().Where(garageconnectordraft.GrantID(grant.ID),
		garageconnectordraft.Fingerprint(stamp), garageconnectordraft.Not(expiredConnectorDraft(now))).Only(ctx)
	if err == nil {
		original, _ := garage.NormalizeQuantity(old.Value, old.Unit, garage.Distance)
		if original != value {
			return "", ErrConnectorConflict
		}
		return "duplicate", nil
	}
	if !ent.IsNotFound(err) {
		return "", err
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return "", err
	}
	local := reading.ObservedAt.In(zone)
	point := garage.UsagePoint{Date: local.Format(time.DateOnly), Time: local.Format("15:04"), Order: 1}
	latest, err := latestConnectorReading(ctx, tx, *grant.MeterID)
	if err != nil {
		return "", err
	}
	var lastClock string
	if latest != nil && latest.ObservedDate == point.Date {
		lastClock = latest.ObservedTime
		if lastClock == "" {
			lastTimed, err := tx.UsageReading.Query().Where(usagereading.MeterID(*grant.MeterID),
				usagereading.ObservedDate(point.Date), usagereading.ObservedTimeNEQ("")).
				Order(ent.Desc(usagereading.FieldDayOrder)).First(ctx)
			if err != nil && !ent.IsNotFound(err) {
				return "", err
			}
			if lastTimed != nil {
				lastClock = lastTimed.ObservedTime
			}
		}
	}
	reason := connectorReadingAnomaly(point, latest, lastClock, km, reading.ObservedAt, now)
	if reason != "" {
		draft := connectorDraft{fingerprint: stamp, observed: reading.ObservedAt, value: reading.Value, unit: reading.Unit, reason: reason}
		return queueConnectorDraft(ctx, tx, grant.ID, draft, now)
	}
	if latest != nil && latest.ObservedDate == point.Date {
		point.Order = latest.DayOrder + 1
		alreadySampled, err := tx.UsageReading.Query().Where(usagereading.MeterID(*grant.MeterID),
			usagereading.Source(source), usagereading.ObservedDate(point.Date)).Exist(ctx)
		if err != nil {
			return "", err
		}
		if alreadySampled {
			return "sampled", nil
		}
	}
	// Check the collection cap before replaying the meter and inserting a row.
	count, err := tx.UsageReading.Query().Where(usagereading.Source(source), usagereading.HasMeterWith(
		usagemeter.HasEntityWith(entity.HasGroupWith(group.ID(grant.GroupID))))).Count(ctx)
	if err != nil {
		return "", err
	}
	if count >= connectorHistoryLimit {
		return "", ErrConnectorCapacity
	}
	change := UsageReadingChange{ItemID: grant.EntityID, MeterID: *grant.MeterID, Source: source,
		Update: ReadingUpdate{UsageObservation: garage.UsageObservation{At: point, RawValue: reading.Value, Unit: reading.Unit}, SourceKey: sourceKey}}
	if _, err := r.ApplyUsageReading(ctx, tx, grant.GroupID, change, now); err != nil {
		return "", err
	}
	return "accepted", nil
}

func connectorReadingAnomaly(point garage.UsagePoint, latest *ent.UsageReading, lastClock string, km *big.Rat, observedAt, now time.Time) garageconnectordraft.Reason {
	if now.Sub(observedAt) > 7*24*time.Hour || (latest != nil && (point.Date < latest.ObservedDate ||
		(point.Date == latest.ObservedDate && (point.Time < lastClock || latest.DayOrder == 1_000_000)))) {
		return garageconnectordraft.ReasonStale
	}
	if latest == nil {
		return ""
	}
	previous, ok := new(big.Rat).SetString(latest.NormalizedValue)
	if !ok || km.Cmp(previous) < 0 {
		return garageconnectordraft.ReasonReset
	}
	day, _ := time.Parse(time.DateOnly, point.Date)
	previousDay, _ := time.Parse(time.DateOnly, latest.ObservedDate)
	days := max(1, int64(day.Sub(previousDay)/(24*time.Hour)))
	if new(big.Rat).Sub(km, previous).Cmp(big.NewRat(2_000*days, 1)) > 0 {
		return garageconnectordraft.ReasonJump
	}
	return ""
}

type connectorDraft struct {
	fingerprint string
	observed    time.Time
	value, unit string
	codes       []string
	reason      garageconnectordraft.Reason
}

func queueConnectorDraft(ctx context.Context, tx *ent.Tx, grantID uuid.UUID, draft connectorDraft, now time.Time) (string, error) {
	now = now.UTC()
	if _, err := tx.GarageConnectorDraft.Delete().Where(garageconnectordraft.GrantID(grantID), expiredConnectorDraft(now)).Exec(ctx); err != nil {
		return "", err
	}
	query := tx.GarageConnectorDraft.Query().Where(garageconnectordraft.GrantID(grantID))
	old, err := query.Clone().Where(garageconnectordraft.Fingerprint(draft.fingerprint)).Only(ctx)
	if err == nil {
		if draft.reason != garageconnectordraft.ReasonDiagnostics {
			oldValue, _ := garage.NormalizeQuantity(old.Value, old.Unit, garage.Distance)
			newValue, _ := garage.NormalizeQuantity(draft.value, draft.unit, garage.Distance)
			if oldValue != newValue {
				return "", ErrConnectorConflict
			}
		}
		return "duplicate", nil
	}
	if !ent.IsNotFound(err) {
		return "", err
	}
	count, err := query.Count(ctx)
	if err != nil {
		return "", err
	}
	if count >= connectorDraftLimit {
		return "", ErrConnectorCapacity
	}
	create := tx.GarageConnectorDraft.Create().SetGrantID(grantID).SetFingerprint(draft.fingerprint).
		SetObservedAt(draft.observed.UTC()).SetExpiresAt(now.Add(connectorRetention)).SetReason(draft.reason).
		SetValue(draft.value).SetUnit(draft.unit).SetCreatedAt(now).SetUpdatedAt(now)
	if len(draft.codes) != 0 {
		create.SetCodes(draft.codes)
	}
	return "quarantined", create.Exec(ctx)
}

func (r *GarageRepository) IngestConnectorDiagnostics(ctx context.Context, digest []byte, sample garage.ConnectorDiagnostics, now time.Time) (ConnectorResult, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ConnectorResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	grant, _, err := connectorAccess(ctx, tx, digest, now, ConnectorDiagnosticDrafts)
	if err != nil {
		return ConnectorResult{}, err
	}
	sample, err = sample.Normalize(now)
	if err != nil {
		return ConnectorResult{}, garage.ErrConnectorInput
	}
	status := "no_codes"
	stale := now.Sub(sample.ObservedAt) > 7*24*time.Hour
	if len(sample.Codes) == 0 && stale {
		return ConnectorResult{}, garage.ErrConnectorInput
	}
	if len(sample.Codes) != 0 {
		draft := connectorDraft{fingerprint: garage.ConnectorFingerprint(strings.Join(sample.Codes, ",")),
			observed: sample.ObservedAt, codes: sample.Codes, reason: garageconnectordraft.ReasonDiagnostics}
		if stale {
			replay, err := tx.GarageConnectorDraft.Query().Where(garageconnectordraft.GrantID(grant.ID),
				garageconnectordraft.Fingerprint(draft.fingerprint),
				garageconnectordraft.Not(expiredConnectorDraft(now))).Exist(ctx)
			if err != nil {
				return ConnectorResult{}, err
			}
			if !replay {
				return ConnectorResult{}, garage.ErrConnectorInput
			}
			status = "duplicate"
		} else {
			status, err = queueConnectorDraft(ctx, tx, grant.ID, draft, now)
			if err != nil {
				return ConnectorResult{}, err
			}
		}
	}
	if err := markConnectorSync(ctx, tx, grant, sample.ObservedAt, now); err != nil {
		return ConnectorResult{}, err
	}
	return ConnectorResult{Status: status}, tx.Commit()
}

func markConnectorSync(ctx context.Context, tx *ent.Tx, grant *ent.GarageConnectorGrant, observedAt, now time.Time) error {
	advanceSync := grant.LastSyncAt == nil || grant.LastSyncAt.Before(now)
	advanceClock := grant.SourceClock == nil || grant.SourceClock.Before(observedAt)
	if !advanceSync && !advanceClock {
		return nil
	}
	update := tx.GarageConnectorGrant.UpdateOneID(grant.ID).SetUpdatedAt(now)
	if advanceSync {
		update.SetLastSyncAt(now)
	}
	if advanceClock {
		update.SetSourceClock(observedAt.UTC())
	}
	return update.Exec(ctx)
}
