package repo

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabledefinition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablematingrule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/export"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

const (
	CableNone  = "none"
	CableRead  = "read"
	CableWrite = "write"
)

var ErrCableAccess = errors.New("cable library access denied for this membership or credential")

type cableActorKey struct{}
type cableActor struct {
	user  uuid.UUID
	scope string
}

func WithCableActor(ctx context.Context, user uuid.UUID, scope string) context.Context {
	return context.WithValue(ctx, cableActorKey{}, cableActor{user, scope})
}

func cableAccess(ctx context.Context, db *ent.Client, gid uuid.UUID, write bool) error {
	actor, ok := ctx.Value(cableActorKey{}).(cableActor)
	if !ok {
		return ErrCableAccess
	}
	if actor.scope != CableWrite && (write || actor.scope != CableRead) {
		return ErrCableAccess
	}
	member, err := db.UserGroup.Query().Where(usergroup.UserID(actor.user), usergroup.GroupID(gid)).Only(ctx)
	if ent.IsNotFound(err) {
		return ErrCableAccess
	}
	if err != nil {
		return err
	}
	if write && member.CableReadOnly {
		return ErrCableAccess
	}
	return nil
}

func (r *GroupRepository) CableAccess(ctx context.Context, gid uuid.UUID, write bool) error {
	return cableAccess(ctx, r.db, gid, write)
}

// Retained archives remain protected after inventory is wiped.
func (r *ExportRepository) CheckCableExport(ctx context.Context, gid uuid.UUID) error {
	if err := cableAccess(ctx, r.db, gid, false); err == nil {
		return nil
	}
	return protectCableInventory(ctx, r.db, gid)
}

func protectCableInventory(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	checks := []func(context.Context) (bool, error){
		db.Export.Query().Where(export.GroupID(gid), export.ContainsCables(true)).Exist,
		db.CableProfile.Query().Where(cableprofile.GroupID(gid)).Exist,
		db.CablePort.Query().Where(cableport.GroupID(gid)).Exist,
		db.CableDefinition.Query().Where(cabledefinition.GroupID(gid)).Exist,
		db.CableMatingRule.Query().Where(cablematingrule.GroupID(gid)).Exist,
		db.CableLink.Query().Where(cablelink.GroupID(gid)).Exist,
		db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid)).Exist,
	}
	for _, check := range checks {
		exists, err := check(ctx)
		if err != nil {
			return err
		}
		if exists {
			return ErrCableAccess
		}
	}
	return nil
}

func (r *ExportRepository) MarkCableArchive(ctx context.Context, gid, id uuid.UUID) error {
	return r.db.Export.UpdateOneID(id).Where(export.GroupID(gid)).SetContainsCables(true).Exec(ctx)
}

// SetCableViewer is exposed only to interactive collection owners.
func (r *GroupRepository) SetCableViewer(ctx context.Context, gid, userID uuid.UUID, viewer bool) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	actor, ok := ctx.Value(cableActorKey{}).(cableActor)
	if !ok || actor.scope != CableWrite {
		return ErrCableAccess
	}
	owner, err := tx.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(actor.user), usergroup.RoleEQ(usergroup.RoleOwner)).Exist(ctx)
	if err != nil {
		return err
	}
	if !owner {
		return ErrCableAccess
	}
	count, err := tx.UserGroup.Update().Where(usergroup.GroupID(gid), usergroup.UserID(userID), usergroup.RoleEQ(usergroup.RoleUser)).SetCableReadOnly(viewer).Save(ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrCableAccess
	}
	return tx.Commit()
}

func guardCableWipe(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	if err := protectCableInventory(ctx, db, gid); err != nil {
		if !errors.Is(err, ErrCableAccess) {
			return err
		}
		return cableAccess(ctx, db, gid, true)
	}
	return nil
}
