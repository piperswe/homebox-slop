package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichattempt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichreservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

// ErrCeiling identifies the first limit that admission would exceed.
type ErrCeiling struct{ Which string }

func (e ErrCeiling) Error() string { return "enrichment ceiling: " + e.Which }

// ErrUnpriced refuses unbounded charges while a ceiling is active.
var ErrUnpriced = errors.New("unpriced enrichment attempt")

// Reserve and the running-row count serialize on the same collection row.
// Always lock settings before the run, as in ClaimRun.
func (r *EnrichRepository) Reserve(ctx context.Context, gid, id, token, aid uuid.UUID, kind string, bound int64, priced bool) (uuid.UUID, error) {
	if bound < 0 || (!priced && bound != 0) || (kind != "model" && kind != "source" && kind != "embedding") {
		return uuid.Nil, enrichInvalid("invalid reservation")
	}
	var reservation uuid.UUID
	err := r.transact(ctx, func(tx *ent.Tx) error {
		settings, err := lockSettings(ctx, tx, gid)
		if err != nil {
			return err
		}
		run, err := checkLease(ctx, tx, gid, id, token)
		if err != nil {
			return err
		}
		s := DefaultEnrichSettings()
		if err := json.Unmarshal([]byte(settings.Body), &s); err != nil {
			return err
		}
		if err := checkCeilings(ctx, tx, run, s, bound, priced); err != nil {
			return err
		}
		q := tx.EnrichReservation.Create().SetGroupID(gid).SetRunID(id).SetBatchID(run.BatchID).SetReservedMicros(bound).SetKind(kind)
		if aid != uuid.Nil {
			if _, err := tx.EnrichAttempt.Query().
				Where(enrichattempt.ID(aid), enrichattempt.RunID(id), enrichattempt.GroupID(gid), enrichattempt.State(batchRunning)).
				Only(ctx); err != nil {
				return err
			}
			q.SetAttemptID(aid)
		}
		row, err := q.Save(ctx)
		if err != nil {
			return err
		}
		reservation = row.ID
		return nil
	})
	return reservation, err
}

func checkCeilings(ctx context.Context, tx *ent.Tx, run *ent.EnrichRun, s EnrichSettings, bound int64, priced bool) error {
	now := time.Now().UTC()
	day := now.Truncate(24 * time.Hour)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, limit := range []struct {
		name  string
		max   int64
		scope predicate.EnrichReservation
	}{
		{"item", s.PerItemMicros, enrichreservation.RunID(run.ID)},
		{"batch", s.PerBatchMicros, enrichreservation.BatchID(run.BatchID)},
		{"day", s.DailyMicros, enrichreservation.CreatedAtGTE(day)},
		{"month", s.MonthlyMicros, enrichreservation.CreatedAtGTE(month)},
	} {
		if limit.max == 0 {
			continue
		}
		if !priced {
			return ErrUnpriced
		}
		spent, err := tx.EnrichReservation.Query().Where(enrichreservation.GroupID(run.GroupID), limit.scope).Aggregate(func(*sql.Selector) string { return "COALESCE(SUM(COALESCE(settled_micros,reserved_micros)),0)" }).Int(ctx)
		if err != nil {
			return err
		}
		if bound > limit.max-int64(spent) {
			return ErrCeiling{Which: limit.name}
		}
	}
	return nil
}

// Settle is independent of the lease. A late bill can correct a reaped
// reservation, while retries cannot change an already settled bill.
func (r *EnrichRepository) Settle(ctx context.Context, id uuid.UUID, cost int64, known bool) error {
	if cost < 0 {
		return enrichInvalid("negative charge")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var err error
	for range 3 {
		err = r.transact(ctx, func(tx *ent.Tx) error {
			row, err := tx.EnrichReservation.Get(ctx, id)
			if err != nil {
				return err
			}
			amount := cost
			if !known {
				amount = row.ReservedMicros
			}
			return tx.EnrichReservation.Update().
				Where(enrichreservation.ID(id), enrichreservation.Or(enrichreservation.SettledMicrosIsNil(), enrichreservation.Reaped(true))).
				SetSettledMicros(amount).
				SetCostKnown(known).
				SetReaped(false).
				Exec(ctx)
		})
		if err == nil || ent.IsNotFound(err) || ctx.Err() != nil {
			break
		}
	}
	return err
}

func (r *EnrichRepository) settledCost(ctx context.Context, gid uuid.UUID, scope predicate.EnrichReservation) (int64, int, error) {
	q := r.db.EnrichReservation.Query().Where(enrichreservation.GroupID(gid), scope, enrichreservation.SettledMicrosNotNil())
	var totals []struct {
		Cost    int64
		Unknown int
	}
	err := q.Aggregate(func(*sql.Selector) string { return "COALESCE(SUM(settled_micros),0) AS cost" }, func(*sql.Selector) string {
		return "COALESCE(SUM(CASE WHEN cost_known THEN 0 ELSE 1 END),0) AS unknown"
	}).Scan(ctx, &totals)
	if err != nil {
		return 0, 0, err
	}
	return totals[0].Cost, totals[0].Unknown, nil
}
