package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagecorrectionlink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const lastUsageCalendarDay = "9999-12-31"

var errUsageStoredHistory = errors.New("invalid stored usage history")

type meterHistory struct {
	meter          *ent.UsageMeter
	initial        uuid.UUID
	records        []garage.UsageRecord
	readings       map[uuid.UUID]*ent.UsageReading
	storedSegments map[uuid.UUID]uuid.UUID
}

func unpackMeterHistory(meter *ent.UsageMeter) (meterHistory, error) {
	state := meterHistory{
		meter: meter, records: make([]garage.UsageRecord, 0, len(meter.Edges.Readings)),
		readings:       make(map[uuid.UUID]*ent.UsageReading, len(meter.Edges.Readings)),
		storedSegments: make(map[uuid.UUID]uuid.UUID, len(meter.Edges.Segments)),
	}
	segments := make(map[uuid.UUID]*ent.MeterSegment, len(meter.Edges.Segments))
	for _, segment := range meter.Edges.Segments {
		segments[segment.ID] = segment
		if segment.Kind == metersegment.KindInitial {
			if state.initial != uuid.Nil || segment.Unit != "" || segment.Capacity != "" || segment.PriorFinal != "" || segment.NewStart != "" {
				return meterHistory{}, errUsageStoredHistory
			}
			state.initial = segment.ID
			state.storedSegments[segment.ID] = segment.ID
		}
	}
	if state.initial == uuid.Nil {
		return meterHistory{}, errUsageStoredHistory
	}
	for _, row := range meter.Edges.Readings {
		segment, ok := segments[row.SegmentID]
		if !ok {
			return meterHistory{}, errUsageStoredHistory
		}
		observation := garage.UsageObservation{
			At:       garage.UsagePoint{Date: row.ObservedDate, Time: row.ObservedTime, Order: row.DayOrder},
			RawValue: row.RawValue, Unit: row.RawUnit,
		}
		if row.TripStartDate != "" || row.TripStartTime != "" || row.TripStartOrder != 0 {
			observation.TripStart = &garage.UsagePoint{Date: row.TripStartDate, Time: row.TripStartTime, Order: row.TripStartOrder}
		}
		if row.OpensSegment {
			if row.SegmentID == state.initial {
				return meterHistory{}, errUsageStoredHistory
			}
			observation.Transition = &garage.CounterTransition{
				Kind: garage.TransitionKind(segment.Kind), Unit: segment.Unit, Capacity: segment.Capacity,
				PriorFinal: segment.PriorFinal, NewStart: segment.NewStart,
			}
			state.storedSegments[row.ID] = segment.ID
		}
		state.records = append(state.records, garage.UsageRecord{ID: row.ID, UsageObservation: observation})
		state.readings[row.ID] = row
	}
	if len(state.storedSegments) != len(segments) {
		return meterHistory{}, errUsageStoredHistory
	}
	return state, nil
}

func (h meterHistory) replay() (garage.UsageHistory, error) {
	return garage.ReplayUsage(garage.Dimension(h.meter.Dimension), garage.MeterMode(h.meter.Mode),
		h.meter.PriorKnown, h.initial, h.records, lastUsageCalendarDay)
}

func (h meterHistory) validateStored(history garage.UsageHistory) error {
	for _, sample := range history.Samples {
		row := h.readings[sample.ID]
		if row.SegmentID != h.storedSegments[sample.Segment] || row.NormalizedValue != sample.Normalized {
			return errUsageStoredHistory
		}
	}
	return nil
}

func loadMeterHistory(ctx context.Context, query *ent.UsageMeterQuery) (meterHistory, error) {
	meter, err := query.WithSegments().WithReadings().Only(ctx)
	if err != nil {
		return meterHistory{}, err
	}
	return unpackMeterHistory(meter)
}

func readingView(meter *ent.UsageMeter, observation garage.UsageObservation, sample garage.UsageSample, segmentID uuid.UUID, revision int, source string) (ReadingView, error) {
	dimension := garage.Dimension(meter.Dimension)
	display, err := garage.DisplayQuantity(sample.Normalized, meter.DisplayUnit, dimension)
	if err != nil {
		return ReadingView{}, err
	}
	known, err := garage.DisplayQuantity(sample.Known, meter.DisplayUnit, dimension)
	if err != nil {
		return ReadingView{}, err
	}
	return ReadingView{UsageObservation: observation, ID: sample.ID, SegmentID: segmentID,
		Display: display, Known: known, Lifetime: sample.Lifetime, Revision: revision, Source: source}, nil
}

func (r *GarageRepository) UsageHistory(ctx context.Context, gid, itemID, meterID, cursor uuid.UUID, pageSize int, now time.Time) (UsagePage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return UsagePage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := usageItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return UsagePage{}, err
	}
	query := usageMetersForItem(tx.Client(), gid, itemID).Where(usagemeter.ID(meterID))
	state, err := loadMeterHistory(ctx, query)
	if err != nil {
		return UsagePage{}, err
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return UsagePage{}, err
	}
	history, err := state.replay()
	if err != nil {
		return UsagePage{}, err
	}
	if err := state.validateStored(history); err != nil {
		return UsagePage{}, err
	}
	summary, err := meterSummary(state.meter)
	if err != nil {
		return UsagePage{}, err
	}
	out := UsagePage{GroupID: gid, EntityID: itemID, Meter: summary, Readings: []ReadingView{},
		Lifecycle: itemLifecycle(item)}
	if out.Lifecycle == garage.Active {
		var override string
		if state.meter.AnnualOverride != nil {
			override = *state.meter.AnnualOverride
		}
		out.Forecast, err = history.Forecast(today, summary.DisplayUnit, summary.Dimension, override)
		if err != nil {
			return UsagePage{}, err
		}
		out.Stale = history.Stale(today)
	}
	if len(history.Samples) == 0 && cursor == uuid.Nil {
		return out, nil
	}
	observations := make(map[uuid.UUID]garage.UsageObservation, len(state.records))
	for _, record := range state.records {
		observations[record.ID] = record.UsageObservation
	}
	view := func(sample garage.UsageSample) (ReadingView, error) {
		row := state.readings[sample.ID]
		return readingView(state.meter, observations[sample.ID], sample, row.SegmentID, row.Revision, row.Source)
	}
	start := len(history.Samples) - 1
	if cursor != uuid.Nil {
		for start >= 0 && history.Samples[start].ID != cursor {
			start--
		}
		if start < 0 {
			return UsagePage{}, &ent.NotFoundError{}
		}
		start--
	}
	latest, err := view(history.Samples[len(history.Samples)-1])
	if err != nil {
		return UsagePage{}, err
	}
	out.Latest = &latest
	for i := start; i >= 0; i-- {
		if len(out.Readings) == pageSize {
			out.NextCursor = &out.Readings[len(out.Readings)-1].ID
			break
		}
		entry, err := view(history.Samples[i])
		if err != nil {
			return UsagePage{}, err
		}
		out.Readings = append(out.Readings, entry)
	}
	return out, nil
}

type UsageReadingChange struct {
	ReviewedCapture bool `json:",omitempty"`
	ItemID          uuid.UUID
	MeterID         uuid.UUID
	ReadingID       uuid.UUID
	Odometer        bool
	Source          string
	Update          ReadingUpdate
	ActorID         uuid.UUID
	Actor           string
}

type plannedUsageReading struct {
	meter       *ent.UsageMeter
	old         *ent.UsageReading
	oldValue    garage.UsageObservation
	observation garage.UsageObservation
	sample      garage.UsageSample
	segmentID   uuid.UUID
	source      string
}

func (p plannedUsageReading) view() (ReadingView, error) {
	revision := 1
	if p.old != nil {
		revision += p.old.Revision
	}
	return readingView(p.meter, p.observation, p.sample, p.segmentID, revision, p.source)
}

func planUsageReading(ctx context.Context, db *ent.Client, gid uuid.UUID, change UsageReadingChange, now time.Time) (plannedUsageReading, error) {
	item, err := usageItem(ctx, db, gid, change.ItemID)
	if err != nil {
		return plannedUsageReading{}, err
	}
	if !meterEligible(item) {
		return plannedUsageReading{}, ErrGarageIdentity
	}
	query := usageMetersForItem(db, gid, change.ItemID)
	if change.Odometer {
		profile, err := item.QueryVehicleProfile().Exist(ctx)
		if err != nil {
			return plannedUsageReading{}, err
		}
		if !profile {
			return plannedUsageReading{}, &ent.NotFoundError{}
		}
		query.Where(usagemeter.IsPrimary(true), usagemeter.DimensionEQ(usagemeter.DimensionDistance),
			usagemeter.ModeEQ(usagemeter.ModeCounter))
	} else {
		query.Where(usagemeter.ID(change.MeterID))
	}
	state, err := loadMeterHistory(ctx, query)
	if err != nil {
		return plannedUsageReading{}, err
	}
	return state.plan(ctx, db, gid, item, change, now)
}

func (h meterHistory) plan(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, change UsageReadingChange, now time.Time) (plannedUsageReading, error) {
	p := plannedUsageReading{meter: h.meter, source: change.Source, observation: change.Update.UsageObservation}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return p, err
	}
	if err := p.observation.At.Validate(today); err != nil {
		return p, err
	}
	id := change.ReadingID
	if id != uuid.Nil {
		if err := h.replaceRecord(&p, change); err != nil {
			return p, err
		}
		if err := checkInstallationReadingCorrection(ctx, db, gid, id, p.observation.At); err != nil {
			return p, err
		}
		if p.old.ObservedDate != p.observation.At.Date {
			linked, err := db.ServiceVisit.Query().Where(servicevisit.ReadingID(id)).Exist(ctx)
			if err != nil {
				return p, err
			}
			if linked {
				return p, ErrServiceReading
			}
		}
	} else {
		id = uuid.New()
		if err := h.appendRecord(p, change.Update.SourceKey, id); err != nil {
			return p, err
		}
	}
	source := change.Source
	if source == "capture" && change.ReviewedCapture && itemLifecycle(item) != garage.Active {
		source = "manual"
	}
	if err := checkUsageSale(item, p.observation.At.Date, source); err != nil {
		return p, err
	}
	history, err := h.replay()
	if err != nil {
		return p, err
	}
	for _, sample := range history.Samples {
		physicalSegment := h.storedSegments[sample.Segment]
		if sample.ID == id {
			p.sample, p.segmentID = sample, physicalSegment
		}
		if stored := h.readings[sample.ID]; stored != nil {
			if stored.SegmentID != physicalSegment {
				return p, ErrUsageSegment
			}
			if sample.ID != id && stored.NormalizedValue != sample.Normalized {
				return p, errUsageStoredHistory
			}
		}
	}
	if p.segmentID == uuid.Nil {
		// A new transition logically opens a segment whose storage identity
		// will be assigned by the transaction.
		if p.old != nil || p.observation.Transition == nil || p.sample.Segment != id {
			return p, ErrUsageSegment
		}
		p.segmentID = uuid.New()
	}
	return p, nil
}

func (h *meterHistory) appendRecord(p plannedUsageReading, sourceKey string, id uuid.UUID) error {
	if sourceKey != "" {
		for _, row := range h.readings {
			if row.Source == p.source && row.SourceKey != nil && *row.SourceKey == sourceKey {
				return ErrUsageSource
			}
		}
	}
	h.records = append(h.records, garage.UsageRecord{ID: id, UsageObservation: p.observation})
	return nil
}

func (h *meterHistory) replaceRecord(p *plannedUsageReading, change UsageReadingChange) error {
	p.old = h.readings[change.ReadingID]
	if p.old == nil {
		return &ent.NotFoundError{}
	}
	if p.old.Revision != change.Update.ExpectedRevision {
		return ErrUsageRevision
	}
	if p.observation.Transition != nil && !p.old.OpensSegment {
		return ErrUsageSegment
	}
	p.source = p.old.Source
	for i, record := range h.records {
		if record.ID != change.ReadingID {
			continue
		}
		p.oldValue = record.UsageObservation
		if p.observation.Transition == nil {
			p.observation.Transition = p.oldValue.Transition
		}
		h.records[i].UsageObservation = p.observation
		return nil
	}
	return errUsageStoredHistory
}

func (r *GarageRepository) PreviewUsageReading(ctx context.Context, gid uuid.UUID, change UsageReadingChange, now time.Time) (ReadingView, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ReadingView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ReadingView{}, err
	}
	if !collection.GarageEnabled {
		return ReadingView{}, ErrGarageDisabled
	}
	plan, err := planUsageReading(ctx, tx.Client(), gid, change, now)
	if err != nil {
		return ReadingView{}, err
	}
	return plan.view()
}

func (r *GarageRepository) ApplyUsageReading(ctx context.Context, tx *ent.Tx, gid uuid.UUID, change UsageReadingChange, now time.Time) (uuid.UUID, error) {
	plan, err := planUsageReading(ctx, tx.Client(), gid, change, now)
	if err != nil {
		return uuid.Nil, err
	}
	if plan.old != nil {
		return plan.correct(ctx, tx, gid, change, now)
	}
	return plan.insert(ctx, tx, change.Update.SourceKey, now)
}

func (p plannedUsageReading) insert(ctx context.Context, tx *ent.Tx, sourceKey string, now time.Time) (uuid.UUID, error) {
	observation := p.observation
	if transition := observation.Transition; transition != nil {
		if err := tx.MeterSegment.Create().SetID(p.segmentID).SetMeterID(p.meter.ID).
			SetKind(metersegment.Kind(transition.Kind)).SetUnit(transition.Unit).
			SetCapacity(transition.Capacity).SetPriorFinal(transition.PriorFinal).SetNewStart(transition.NewStart).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	b := tx.UsageReading.Create().SetID(p.sample.ID).SetMeterID(p.meter.ID).SetSegmentID(p.segmentID).
		SetOpensSegment(observation.Transition != nil).SetObservedDate(observation.At.Date).
		SetObservedTime(observation.At.Time).SetDayOrder(observation.At.Order).
		SetRawValue(observation.RawValue).SetRawUnit(observation.Unit).SetNormalizedValue(p.sample.Normalized).
		SetSource(p.source).SetCreatedAt(now).SetUpdatedAt(now)
	if sourceKey != "" {
		b.SetSourceKey(sourceKey)
	}
	if start := observation.TripStart; start != nil {
		b.SetTripStartDate(start.Date).SetTripStartTime(start.Time).SetTripStartOrder(start.Order)
	}
	return p.sample.ID, b.Exec(ctx)
}

func (p plannedUsageReading) correct(ctx context.Context, tx *ent.Tx, gid uuid.UUID, change UsageReadingChange, now time.Time) (uuid.UUID, error) {
	observation := p.observation
	if transition := observation.Transition; transition != nil && *transition != *p.oldValue.Transition {
		if err := tx.MeterSegment.UpdateOneID(p.segmentID).SetKind(metersegment.Kind(transition.Kind)).
			SetUnit(transition.Unit).SetCapacity(transition.Capacity).SetPriorFinal(transition.PriorFinal).
			SetNewStart(transition.NewStart).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	b := tx.UsageReading.UpdateOneID(p.sample.ID).SetObservedDate(observation.At.Date).
		SetObservedTime(observation.At.Time).SetDayOrder(observation.At.Order).
		SetRawValue(observation.RawValue).SetRawUnit(observation.Unit).SetNormalizedValue(p.sample.Normalized).
		AddRevision(1).SetUpdatedAt(now)
	if start := observation.TripStart; start != nil {
		b.SetTripStartDate(start.Date).SetTripStartTime(start.Time).SetTripStartOrder(start.Order)
	}
	if err := b.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	before, err := json.Marshal(p.oldValue)
	if err != nil {
		return uuid.Nil, err
	}
	after, err := json.Marshal(observation)
	if err != nil {
		return uuid.Nil, err
	}
	correction, err := NewCorrection(ctx, tx, gid, change.ItemID, change.ActorID, change.Actor,
		change.Update.Reason, string(before), string(after), now)
	if err != nil {
		return uuid.Nil, err
	}
	err = tx.UsageCorrectionLink.Create().SetReadingID(p.sample.ID).SetCorrectionID(correction.ID).
		SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
	return p.sample.ID, err
}

func (r *GarageRepository) UsageReading(ctx context.Context, gid, itemID, readingID uuid.UUID) (ReadingView, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ReadingView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	query := usageMetersForItem(tx.Client(), gid, itemID).Where(usagemeter.HasReadingsWith(usagereading.ID(readingID)))
	return singleUsageReading(ctx, query, readingID)
}

func singleUsageReading(ctx context.Context, query *ent.UsageMeterQuery, id uuid.UUID) (ReadingView, error) {
	state, err := loadMeterHistory(ctx, query)
	if err != nil {
		return ReadingView{}, err
	}
	history, err := state.replay()
	if err != nil {
		return ReadingView{}, err
	}
	if err := state.validateStored(history); err != nil {
		return ReadingView{}, err
	}
	for _, sample := range history.Samples {
		if sample.ID == id {
			row := state.readings[id]
			for _, record := range state.records {
				if record.ID == id {
					return readingView(state.meter, record.UsageObservation, sample, row.SegmentID, row.Revision, row.Source)
				}
			}
		}
	}
	return ReadingView{}, &ent.NotFoundError{}
}

func (r *GarageRepository) UsageCorrections(ctx context.Context, gid, itemID, meterID, readingID, cursor uuid.UUID, pageSize int) (ReadingCorrectionPage, error) {
	meter, err := usageMetersForItem(r.db, gid, itemID).Where(usagemeter.ID(meterID)).Only(ctx)
	if err != nil {
		return ReadingCorrectionPage{}, err
	}
	reading, err := meter.QueryReadings().Where(usagereading.ID(readingID)).Only(ctx)
	if err != nil {
		return ReadingCorrectionPage{}, err
	}
	query := reading.QueryCorrectionLinks()
	if cursor != uuid.Nil {
		last, err := query.Clone().Where(usagecorrectionlink.ID(cursor)).Only(ctx)
		if err != nil {
			return ReadingCorrectionPage{}, err
		}
		query.Where(usagecorrectionlink.Or(usagecorrectionlink.CreatedAtLT(last.CreatedAt),
			usagecorrectionlink.And(usagecorrectionlink.CreatedAtEQ(last.CreatedAt), usagecorrectionlink.IDLT(last.ID))))
	}
	links, err := query.WithCorrection().Order(ent.Desc(usagecorrectionlink.FieldCreatedAt, usagecorrectionlink.FieldID)).
		Limit(pageSize + 1).All(ctx)
	if err != nil {
		return ReadingCorrectionPage{}, err
	}
	out := ReadingCorrectionPage{Corrections: []ReadingCorrection{}}
	for i, link := range links {
		if i == pageSize {
			out.NextCursor = &links[i-1].ID
			break
		}
		audit, err := readUsageCorrection(link)
		if err != nil {
			return ReadingCorrectionPage{}, err
		}
		out.Corrections = append(out.Corrections, audit)
	}
	return out, nil
}

func readUsageCorrection(link *ent.UsageCorrectionLink) (ReadingCorrection, error) {
	row := link.Edges.Correction
	if row == nil {
		return ReadingCorrection{}, errUsageStoredHistory
	}
	out := ReadingCorrection{ID: link.ID, At: row.CreatedAt, Actor: row.ActorLabel,
		Historical: row.Historical, Reason: row.Reason}
	if err := json.Unmarshal([]byte(row.OldValue), &out.Before); err != nil {
		return ReadingCorrection{}, err
	}
	if err := json.Unmarshal([]byte(row.NewValue), &out.After); err != nil {
		return ReadingCorrection{}, err
	}
	return out, nil
}

func ValidateUsageChange(change UsageReadingChange) error {
	update := change.Update
	if !garage.ServiceText(change.Source, 100, true) || !garage.ServiceText(update.SourceKey, 255, false) {
		return fmt.Errorf("%w: invalid reading source", garage.ErrUsageInput)
	}
	if change.ReadingID == uuid.Nil {
		if update.ExpectedRevision != 0 || update.Reason != "" {
			return fmt.Errorf("%w: a new reading does not take a revision or correction reason", garage.ErrUsageInput)
		}
	} else if update.ExpectedRevision < 1 || !garage.ServiceText(update.Reason, 2000, true) || update.SourceKey != "" {
		return fmt.Errorf("%w: a correction requires a revision and reason and retains the original source", garage.ErrUsageInput)
	}
	return nil
}
