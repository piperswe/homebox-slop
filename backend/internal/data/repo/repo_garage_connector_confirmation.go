package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectordraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectorgrant"
)

type ConnectorDiagnosticApproval struct {
	IssueID    uuid.UUID `json:"issueId"`
	RequestKey string    `json:"requestKey"`
	Confirmed  bool      `json:"confirmed"`
}

type ConnectorDiagnosticConfirmation struct {
	ObservationID uuid.UUID `json:"observationId"`
}

// ConfirmConnectorDiagnostic records the observation and consumes its draft
// inside the caller's Garage command transaction.
func (r *GarageRepository) ConfirmConnectorDiagnostic(ctx context.Context, tx *ent.Tx, gid, itemID, draftID uuid.UUID, in ConnectorDiagnosticApproval, now time.Time) (uuid.UUID, error) {
	draft, err := pendingConnectorDraft(ctx, tx, gid, itemID, draftID, now)
	if err != nil {
		return uuid.Nil, err
	}
	grant, err := draft.QueryGrant().Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if draft.Reason != garageconnectordraft.ReasonDiagnostics || grant.Source != garageconnectorgrant.SourceElm327Obd2 {
		return uuid.Nil, ErrConnectorForbidden
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return uuid.Nil, err
	}
	observation, err := r.RecordIssueObservation(ctx, tx, gid, itemID, in.IssueID, IssueObservationInput{
		IssueRequest: IssueRequest{RequestKey: in.RequestKey},
		Date:         draft.ObservedAt.In(zone).Format(time.DateOnly),
		Source:       garage.ConnectorOBD.Label(),
		Codes:        draft.Codes,
	}, now)
	if err != nil {
		return uuid.Nil, err
	}
	err = tx.GarageConnectorDraft.UpdateOneID(draft.ID).SetState(garageconnectordraft.StateConfirmed).SetUpdatedAt(now).Exec(ctx)
	return observation, err
}
