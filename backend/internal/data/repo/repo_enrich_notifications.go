package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichnotification"
)

// EnrichNotification identifies one destination and the delivery attempt
// that may finish it. Destination URLs are resolved again before sending.
type EnrichNotification struct {
	ID, GroupID, BatchID, NotifierID uuid.UUID
	Attempts                         int
}

// ClaimNotification reclaims a delivery after a sender crash or timeout.
func (r *EnrichRepository) ClaimNotification(ctx context.Context, now time.Time) (EnrichNotification, bool, error) {
	eligible := enrichnotification.Or(enrichnotification.State("pending"), enrichnotification.And(enrichnotification.State("claimed"), enrichnotification.ClaimedAtLT(now.Add(-15*time.Minute))))
	for {
		row, err := r.db.EnrichNotification.Query().Where(eligible).Order(ent.Asc(enrichnotification.FieldCreatedAt, enrichnotification.FieldID)).First(ctx)
		if ent.IsNotFound(err) {
			return EnrichNotification{}, false, nil
		}
		if err != nil {
			return EnrichNotification{}, false, err
		}
		n, err := r.db.EnrichNotification.Update().
			Where(enrichnotification.ID(row.ID), eligible, enrichnotification.Attempts(row.Attempts)).
			SetState("claimed").
			AddAttempts(1).
			SetClaimedAt(now).
			Save(ctx)
		if err != nil {
			return EnrichNotification{}, false, err
		}
		if n == 1 {
			return EnrichNotification{row.ID, row.GroupID, row.BatchID, row.NotifierID, row.Attempts + 1}, true, nil
		}
	}
}

// FinishNotification accepts only the current delivery attempt. A definite
// failure gets three retries after the initial attempt.
func (r *EnrichRepository) FinishNotification(ctx context.Context, c EnrichNotification, state string, now time.Time) error {
	u := r.db.EnrichNotification.UpdateOneID(c.ID).Where(enrichnotification.GroupID(c.GroupID), enrichnotification.Attempts(c.Attempts), enrichnotification.State("claimed"))
	switch state {
	case "sent":
		u.SetSentAt(now)
	case "skipped":
	case "failed":
		if c.Attempts <= 3 {
			state = "pending"
		}
	default:
		return enrichInvalid("invalid notification status")
	}
	return u.SetState(state).Exec(ctx)
}
