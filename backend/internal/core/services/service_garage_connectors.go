package services

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const connectorSecretPrefix = "hbg_"

func (s *GarageService) Connectors(ctx Context, itemID uuid.UUID, now time.Time) (repo.ConnectorView, error) {
	return s.repos.Garage.Connectors(ctx, ctx.GID, itemID, now)
}

func (s *GarageService) IssueConnectorGrant(ctx Context, itemID, rotateID uuid.UUID, input repo.ConnectorGrantInput, now time.Time) (repo.ConnectorGrantIssued, error) {
	if s.emergencyStop {
		return repo.ConnectorGrantIssued{}, repo.ErrGarageEmergencyStop
	}
	// Diagnostics can only be enabled together with the M9 confirmation route.
	if input.Source == garage.ConnectorOBD {
		return repo.ConnectorGrantIssued{}, repo.ErrConnectorForbidden
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return repo.ConnectorGrantIssued{}, err
	}
	secret := connectorSecretPrefix + base64.RawURLEncoding.EncodeToString(random[:])
	grant, err := s.repos.Garage.IssueConnectorGrant(ctx, ctx.GID, itemID, rotateID, input, hasher.HashAPIKey(secret), now)
	if err != nil {
		return repo.ConnectorGrantIssued{}, err
	}
	return repo.ConnectorGrantIssued{Grant: grant, Secret: secret}, nil
}

func (s *GarageService) RevokeConnectorGrant(ctx Context, itemID, id uuid.UUID, now time.Time) error {
	return s.repos.Garage.RevokeConnectorGrant(ctx, ctx.GID, itemID, id, now)
}

func (s *GarageService) DismissConnectorDraft(ctx Context, itemID, id uuid.UUID, now time.Time) error {
	return s.repos.Garage.DismissConnectorDraft(ctx, ctx.GID, itemID, id, now)
}

func (s *GarageService) AuthorizeConnectorRequest(ctx Context, secret string, now time.Time) ([]byte, error) {
	encoded, valid := strings.CutPrefix(secret, connectorSecretPrefix)
	if !valid || len(encoded) != base64.RawURLEncoding.EncodedLen(32) {
		return nil, repo.ErrConnectorUnauthorized
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(encoded); err != nil {
		return nil, repo.ErrConnectorUnauthorized
	}
	if s.emergencyStop {
		return nil, repo.ErrGarageEmergencyStop
	}
	digest := hasher.HashAPIKey(secret)
	if err := s.repos.Garage.ChargeConnectorRequest(ctx, digest, now); err != nil {
		return nil, err
	}
	return digest, nil
}

func (s *GarageService) IngestConnectorReading(ctx Context, digest []byte, reading garage.ConnectorReading, now time.Time) (repo.ConnectorResult, error) {
	out, gid, err := s.repos.Garage.IngestConnectorReading(ctx, digest, reading, now)
	if err == nil && out.Status == "accepted" {
		s.repos.Entities.PublishVehicleMutation(gid)
	}
	return out, err
}

func (s *GarageService) ConnectorSummary(ctx Context, digest []byte, now time.Time) (repo.ConnectorSummary, error) {
	return s.repos.Garage.ConnectorSummary(ctx, digest, now)
}

func (s *GarageService) IngestConnectorDiagnostics(ctx Context, digest []byte, sample garage.ConnectorDiagnostics, now time.Time) (repo.ConnectorResult, error) {
	return s.repos.Garage.IngestConnectorDiagnostics(ctx, digest, sample, now)
}
