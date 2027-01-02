package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconfiguration"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablerun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
)

// CableProfileDelete identifies the version to remove and the command to replay.
type CableProfileDelete struct {
	RequestKey       string `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64  `json:"expectedRevision" validate:"required,min=1"`
}

// DeleteCableProfile removes only the profile and its owned topology.
func (r *EntityRepository) DeleteCableProfile(ctx context.Context, gid, id uuid.UUID, in CableProfileDelete) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, true); err != nil {
		return err
	}
	if in.ExpectedRevision < 1 {
		return cables.ErrInvalid
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "profile_delete", in.RequestKey, in)
	if err != nil || replay {
		return err
	}
	profile, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Only(ctx)
	if err != nil {
		return err
	}
	if profile.Revision != in.ExpectedRevision || profile.DefinitionVersion != cables.Version {
		return ErrCableConflict
	}
	if err := checkProfileDependencies(ctx, db, profile.ID, id); err != nil {
		return err
	}
	n, err := db.CableProfile.Delete().Where(cableprofile.ID(profile.ID), cableprofile.GroupID(gid), cableprofile.Revision(in.ExpectedRevision)).Exec(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrCableConflict
	}
	if err := finishCableWrite(ctx, tx); err != nil {
		return err
	}
	if !cablePreview(ctx) {
		r.publishMutationEvent(gid)
	}
	return nil
}

// Check historical links too. Cascades and SET NULL would otherwise erase evidence.
func checkProfileDependencies(ctx context.Context, db *ent.Client, pid, id uuid.UUID) error {
	checks := []struct {
		exists func(context.Context) (bool, error)
		reason error
	}{
		{db.CableLink.Query().Where(cablelink.Or(cablelink.HasEndpointWith(cableendpoint.ProfileID(pid)), cablelink.HasConfigurationWith(cableconfiguration.ProfileID(pid)))).Exist, ErrCableLinkHistory},
		{db.CableStockMovement.Query().Where(cablestockmovement.Or(cablestockmovement.SpoolID(id), cablestockmovement.LeadID(id))).Exist, ErrCableStockHistory},
		{db.CableRun.Query().Where(cablerun.ProfileID(pid)).Exist, ErrCableTestHistory},
		{db.CableEvidence.Query().Where(cableevidence.ProfileID(pid)).Exist, ErrCableTestHistory},
		{db.CableAssertion.Query().Where(cableassertion.ProfileID(pid)).Exist, ErrCableTestHistory},
	}
	for _, check := range checks {
		used, err := check.exists(ctx)
		if err != nil {
			return err
		}
		if used {
			return check.reason
		}
	}
	return nil
}
