package services

import (
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) ConfirmConnectorDiagnostic(ctx Context, itemID, draftID uuid.UUID, in repo.ConnectorDiagnosticApproval, now time.Time) (repo.ConnectorDiagnosticConfirmation, error) {
	if !in.Confirmed || in.IssueID == uuid.Nil {
		return repo.ConnectorDiagnosticConfirmation{}, garage.ErrConnectorInput
	}
	payload := struct{ ItemID, DraftID, IssueID uuid.UUID }{itemID, draftID, in.IssueID}
	id, err := s.usageCommand(ctx, now, "confirm_connector_diagnostic", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ConfirmConnectorDiagnostic(ctx, tx, ctx.GID, itemID, draftID, in, now)
	})
	if err != nil {
		return repo.ConnectorDiagnosticConfirmation{}, err
	}
	return repo.ConnectorDiagnosticConfirmation{ObservationID: id}, nil
}
