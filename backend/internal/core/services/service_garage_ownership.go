package services

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// RequireGaragePrivateAccess is the shared REST/MCP policy for private Garage
// ownership records and ownership-import commands. Workload identities may
// still use redacted lookups and ordinary Garage automation operations.
func RequireGaragePrivateAccess(ctx context.Context) error {
	if IsWorkloadIdentityAuth(ctx) {
		return validate.NewRequestError(errors.New("private Garage records are not available to workload identity tokens"), http.StatusForbidden)
	}
	return nil
}

type GarageOwnershipWrite struct {
	ID uuid.UUID `json:"id"`
}

func (s *GarageService) GarageOwnership(ctx Context, itemID uuid.UUID, now time.Time) (repo.GarageOwnershipSnapshot, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.GarageOwnershipSnapshot{}, err
	}
	return s.repos.Garage.GarageOwnership(ctx, ctx.GID, itemID, s.emergencyStop, now)
}

func (s *GarageService) GarageOwnershipLookup(ctx Context, itemID uuid.UUID, now time.Time) (repo.GarageCoverageLookup, error) {
	return s.repos.Garage.GarageOwnershipLookup(ctx, ctx.GID, itemID, now)
}

func (s *GarageService) GarageDocuments(ctx Context, itemID, cursor uuid.UUID, category, search string, limit int) (repo.GarageDocumentPage, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.GarageDocumentPage{}, err
	}
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.GarageDocumentPage{}, err
	}
	return s.repos.Garage.GarageDocuments(ctx, ctx.GID, itemID, cursor, category, search, size, s.emergencyStop)
}

func ownershipWrite[T any](s *GarageService, ctx Context, itemID, id uuid.UUID, name, key string, input T, now time.Time,
	apply func(context.Context, *ent.Tx, uuid.UUID, uuid.UUID, uuid.UUID, T, time.Time) (uuid.UUID, error),
) (GarageOwnershipWrite, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return GarageOwnershipWrite{}, err
	}
	payload := struct {
		ItemID uuid.UUID
		ID     uuid.UUID
		Input  T
	}{itemID, id, input}
	result, err := s.usageCommand(ctx, now, name, key, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return apply(ctx, tx, ctx.GID, itemID, id, input, now)
	})
	return GarageOwnershipWrite{ID: result}, err
}

func (s *GarageService) SaveGarageDocument(ctx Context, itemID, id uuid.UUID, in repo.GarageDocumentUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "document_save", in.RequestKey, in, now, repo.IndexGarageDocument)
}

func (s *GarageService) RemoveGarageDocument(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) error {
	_, err := ownershipWrite(s, ctx, itemID, id, "document_remove", in.RequestKey, in, now,
		func(ctx context.Context, tx *ent.Tx, gid, item, docID uuid.UUID, input repo.ServiceCommand, _ time.Time) (uuid.UUID, error) {
			return docID, s.repos.Garage.RemoveGarageDocument(ctx, tx, gid, item, docID, input.ExpectedRevision)
		})
	return err
}

func (s *GarageService) LinkGarageDocument(ctx Context, itemID, id uuid.UUID, in repo.GarageDocumentLinkUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "document_link", in.RequestKey, in, now,
		func(ctx context.Context, tx *ent.Tx, gid, item, docID uuid.UUID, input repo.GarageDocumentLinkUpdate, now time.Time) (uuid.UUID, error) {
			return repo.LinkGarageDocument(ctx, tx, gid, item, docID, input.Target, now)
		})
}

type GarageDocumentUnlink struct {
	RequestKey string    `json:"requestKey" schema:"requestKey"`
	LinkID     uuid.UUID `json:"linkId"     schema:"linkId"`
}

func (s *GarageService) UnlinkGarageDocument(ctx Context, itemID, id uuid.UUID, in GarageDocumentUnlink, now time.Time) error {
	_, err := ownershipWrite(s, ctx, itemID, id, "document_unlink", in.RequestKey, in, now,
		func(ctx context.Context, tx *ent.Tx, gid, item, docID uuid.UUID, input GarageDocumentUnlink, _ time.Time) (uuid.UUID, error) {
			return in.LinkID, s.repos.Garage.UnlinkGarageDocument(ctx, tx, gid, item, docID, input.LinkID)
		})
	return err
}

func (s *GarageService) SaveGarageRenewal(ctx Context, itemID, id uuid.UUID, in repo.GarageRenewalUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "renewal_save", in.RequestKey, in, now, s.repos.Garage.SaveGarageRenewal)
}

func (s *GarageService) SaveGaragePlate(ctx Context, itemID, id uuid.UUID, in repo.GaragePlateUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "plate_save", in.RequestKey, in, now, s.repos.Garage.SaveGaragePlate)
}

func (s *GarageService) SaveGarageCoverage(ctx Context, itemID, id uuid.UUID, in repo.GarageCoverageUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "coverage_save", in.RequestKey, in, now, s.repos.Garage.SaveGarageCoverage)
}

func (s *GarageService) AdoptGarageWheelWarranty(ctx Context, itemID uuid.UUID, in repo.GarageWheelWarrantyAdoption, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, uuid.Nil, "coverage_wheel_adopt", in.RequestKey, in, now,
		func(ctx context.Context, tx *ent.Tx, gid, item, _ uuid.UUID, input repo.GarageWheelWarrantyAdoption, now time.Time) (uuid.UUID, error) {
			return s.repos.Garage.AdoptGarageWheelWarranty(ctx, tx, gid, item, input, now)
		})
}

func (s *GarageService) EnrollGarageLegacy(ctx Context, itemID uuid.UUID, in repo.GarageLegacyEnrollment, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, uuid.Nil, "coverage_legacy_enroll", in.RequestKey, in, now,
		func(ctx context.Context, tx *ent.Tx, gid, item, _ uuid.UUID, input repo.GarageLegacyEnrollment, now time.Time) (uuid.UUID, error) {
			return s.repos.Garage.EnrollGarageLegacy(ctx, tx, gid, item, input, now)
		})
}

func (s *GarageService) SaveGarageProvenance(ctx Context, itemID, id uuid.UUID, in repo.GarageProvenanceUpdate, now time.Time) (GarageOwnershipWrite, error) {
	return ownershipWrite(s, ctx, itemID, id, "provenance_save", in.RequestKey, in, now, s.repos.Garage.SaveGarageProvenance)
}
