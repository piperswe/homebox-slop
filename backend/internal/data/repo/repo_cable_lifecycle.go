package repo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablerun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabletip"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabledefinition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablematingrule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablereceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

var (
	ErrCableIdentity = errors.New("a cable profile requires a separate single-quantity item")
	ErrCableAsset    = errors.New("a cable asset ID must be unique within its collection")
	ErrCableLinks    = errors.New("review the current cable connections and confirm disconnection before deleting this item")
)

func (r *EntityRepository) CheckCableIdentity(ctx context.Context, gid, id uuid.UUID) error {
	return rejectCableProfiles(ctx, r.db, gid, entity.ID(id))
}

func rejectCableProfiles(ctx context.Context, db *ent.Client, gid uuid.UUID, items ...predicate.Entity) error {
	exists, err := db.Entity.Query().Where(items...).Where(entity.HasGroupWith(group.ID(gid)), entity.HasCableProfile()).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrCableIdentity
	}
	return nil
}

func checkCableAsset(ctx context.Context, db *ent.Client, gid, id uuid.UUID, asset int64, profiling bool) error {
	if asset == 0 {
		return nil
	}
	conflicts := db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.IDNEQ(id), entity.AssetID(asset))
	if !profiling {
		own, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Exist(ctx)
		if err != nil {
			return err
		}
		if !own {
			conflicts.Where(entity.HasCableProfile())
		}
	}
	used, err := conflicts.Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrCableAsset
	}
	return nil
}

type CableDeletion struct {
	Connections  []string `json:"connections,omitempty"`
	Confirmation string   `json:"confirmation,omitempty"`
}

func activeCableLinks(ctx context.Context, db *ent.Client, gid, id uuid.UUID) ([]*ent.CableLink, error) {
	ports, err := db.CablePort.Query().Where(cableport.GroupID(gid), cableport.EntityID(id)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	var ends []uuid.UUID
	if len(profiles) > 0 {
		ends, err = db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.ProfileIDIn(profiles...)).IDs(ctx)
		if err != nil {
			return nil, err
		}
	}
	tips, err := db.CableTip.Query().Where(cabletip.GroupID(gid), cabletip.TipID(id)).All(ctx)
	if err != nil {
		return nil, err
	}
	configs := make([]uuid.UUID, 0, len(tips))
	for _, tip := range tips {
		configs = append(configs, tip.ConfigurationID)
	}
	if len(ports)+len(ends)+len(configs) == 0 {
		return nil, nil
	}
	return db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil(), cablelink.Or(cablelink.ConfigurationIDIn(configs...), cablelink.PortIDIn(ports...), cablelink.EndpointIDIn(ends...))).Order(ent.Asc(cablelink.FieldID)).All(ctx)
}

func cableDeletion(ctx context.Context, db *ent.Client, gid, id uuid.UUID, links []*ent.CableLink) (*CableDeletion, error) {
	if len(links) == 0 {
		return nil, nil
	}
	catalog, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return nil, err
	}
	preview := &CableDeletion{Confirmation: cableConfirmation(id, links)}
	for _, link := range links {
		preview.Connections = append(preview.Connections, catalog.DescribeConnection(link.Snapshot))
	}
	return preview, nil
}

func cableConfirmation(id uuid.UUID, links []*ent.CableLink) string {
	h := sha256.New()
	_, _ = fmt.Fprintln(h, id)
	for _, link := range links {
		_, _ = fmt.Fprintln(h, link.ID, link.Revision)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// A nil confirmation means the item is leaving service but is not being deleted.
func disconnectCables(ctx context.Context, db *ent.Client, gid, id uuid.UUID, confirmation *string) error {
	links, err := activeCableLinks(ctx, db, gid, id)
	if err != nil {
		return err
	}
	if len(links) == 0 {
		if confirmation != nil && *confirmation != "" {
			return ErrCableLinks
		}
		return nil
	}
	if err := cableAccess(ctx, db, gid, true); err != nil {
		return err
	}
	if confirmation != nil && *confirmation != cableConfirmation(id, links) {
		return ErrCableLinks
	}
	ids := make([]uuid.UUID, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.ID)
	}
	return db.CableLink.Update().Where(cablelink.GroupID(gid), cablelink.IDIn(ids...)).SetDisconnectedAt(time.Now().UTC()).AddRevision(1).Exec(ctx)
}

func wipeCables(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	if err := guardCableWipe(ctx, tx.Client(), gid); err != nil {
		return err
	}
	if _, err := tx.CableLink.Delete().Where(cablelink.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CableStockMovement.Delete().Where(cablestockmovement.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CablePort.Delete().Where(cableport.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CableProfile.Delete().Where(cableprofile.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CableDefinition.Delete().Where(cabledefinition.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CableMatingRule.Delete().Where(cablematingrule.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.CableReceipt.Delete().Where(cablereceipt.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	return nil
}

func guardCableRemoval(ctx context.Context, db *ent.Client, gid, id uuid.UUID) error {
	checks := []func(context.Context) (bool, error){
		db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Exist,
		db.CablePort.Query().Where(cableport.GroupID(gid), cableport.EntityID(id)).Exist,
		db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.HostID(id)).Exist,
		db.CableTip.Query().Where(cabletip.GroupID(gid), cabletip.TipID(id)).Exist,
		db.CableRun.Query().Where(cablerun.GroupID(gid), cablerun.TesterID(id)).Exist,
		db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.Or(cablestockmovement.SpoolID(id), cablestockmovement.LeadID(id))).Exist,
	}
	for _, check := range checks {
		used, err := check(ctx)
		if err != nil {
			return err
		}
		if used {
			return cableAccess(ctx, db, gid, true)
		}
	}
	return nil
}

func externalCableEvidence(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (bool, error) {
	file := attachment.HasEntityWith(entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	external := cableprofile.EntityIDNEQ(id)
	used, err := db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.HasProfileWith(external), cableendpoint.HasPhotoWith(file)).Exist(ctx)
	if err != nil || used {
		return used, err
	}
	return db.CableEvidence.Query().Where(cableevidence.GroupID(gid), cableevidence.HasProfileWith(external), cableevidence.HasAttachmentWith(file)).Exist(ctx)
}

func (r *EntityRepository) PreflightCableEdit(ctx context.Context, gid, id uuid.UUID, asset AssetID, leaving bool) (bool, error) {
	if leaving {
		links, err := activeCableLinks(ctx, r.db, gid, id)
		if err != nil {
			return false, err
		}
		if len(links) > 0 {
			if err := cableAccess(ctx, r.db, gid, true); err != nil {
				return false, err
			}
		}
	}
	profiled, err := r.db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Exist(ctx)
	if err != nil {
		return false, err
	}
	return profiled, checkCableAsset(ctx, r.db, gid, id, int64(asset), profiled)
}

func removeOwnCableProfile(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) error {
	_, err := tx.CableProfile.Delete().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Exec(ctx)
	return err
}
