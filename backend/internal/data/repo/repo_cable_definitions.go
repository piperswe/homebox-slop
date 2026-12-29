package repo

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabledefinition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablematingrule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

// Collection keys survive archive remapping. They cannot shadow shipped keys.
var localCableKey = regexp.MustCompile(`^custom\.[a-z0-9][a-z0-9._-]{0,95}$`)

type CableDefinitionInput struct {
	RequestKey       string `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64  `json:"expectedRevision"`
	Key              string `json:"key"`
	Category         string `json:"category"`
	Label            string `json:"label"`
	ValueKind        string `json:"valueKind"`
	Unit             string `json:"unit"`
	Mate             string `json:"mate"`
	Requirements     string `json:"requirements"`
}

func (r *EntityRepository) SaveCableDefinition(ctx context.Context, gid uuid.UUID, in CableDefinitionInput) (cables.Catalog, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return cables.Catalog{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, true); err != nil {
		return cables.Catalog{}, err
	}
	actor, _ := ctx.Value(cableActorKey{}).(cableActor)
	owner, err := db.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(actor.user), usergroup.RoleEQ(usergroup.RoleOwner)).Exist(ctx)
	if err != nil {
		return cables.Catalog{}, err
	}
	if !owner {
		return cables.Catalog{}, ErrCableAccess
	}
	replay, err := claimCableRequest(ctx, db, gid, gid, "definition", in.RequestKey, in)
	if err != nil {
		return cables.Catalog{}, err
	}
	if !replay {
		if err := saveDefinition(ctx, db, gid, in); err != nil {
			return cables.Catalog{}, err
		}
	}
	result, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return cables.Catalog{}, err
	}
	return result, finishCableWrite(ctx, tx)
}

func saveDefinition(ctx context.Context, db *ent.Client, gid uuid.UUID, in CableDefinitionInput) error {
	if !localCableKey.MatchString(in.Key) || strings.TrimSpace(in.Label) == "" || len(in.Label) > 200 || len(in.Unit) > 32 || len(in.Requirements) > 2048 {
		return cables.ErrInvalid
	}
	switch in.Category {
	case "property":
		if !slices.Contains([]string{cables.Number, "boolean", "key", "mode", "set", "range"}, in.ValueKind) || in.Mate != "" || in.Requirements != "" {
			return cables.ErrInvalid
		}
	case "connector":
		if in.ValueKind != "" || in.Unit != "" {
			return cables.ErrInvalid
		}
		if in.Mate != "" {
			catalog, err := cableCatalog(ctx, db, gid)
			if err != nil {
				return err
			}
			if (in.Mate != in.Key && !catalog.HasConnector(in.Mate)) || strings.TrimSpace(in.Requirements) == "" {
				return cables.ErrInvalid
			}
		}
	default:
		return cables.ErrInvalid
	}
	existing, err := db.CableDefinition.Query().Where(cabledefinition.GroupID(gid), cabledefinition.RegistryKey(in.Key)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
		if in.ExpectedRevision != 0 {
			return ErrCableConflict
		}
		err = db.CableDefinition.Create().SetGroupID(gid).SetRegistryKey(in.Key).SetLabel(in.Label).SetVersion(1).SetCategory(in.Category).SetValueKind(in.ValueKind).SetUnit(in.Unit).SetSpecification(in.Requirements).SetRetired(false).Exec(ctx)
	case err != nil:
		return err
	default:
		if existing.Version != in.ExpectedRevision || existing.Category != in.Category || existing.ValueKind != in.ValueKind || existing.Unit != in.Unit {
			return ErrCableConflict
		}
		err = db.CableDefinition.UpdateOne(existing).AddVersion(1).SetLabel(in.Label).SetSpecification(in.Requirements).Exec(ctx)
	}
	if err != nil {
		return err
	}
	if _, err := db.CableMatingRule.Delete().Where(cablematingrule.GroupID(gid), cablematingrule.LeftKey(in.Key)).Exec(ctx); err != nil {
		return err
	}
	if in.Mate == "" {
		return nil
	}
	return db.CableMatingRule.Create().SetGroupID(gid).SetLeftKey(in.Key).SetRightKey(in.Mate).SetRequirements(in.Requirements).SetRevision(in.ExpectedRevision + 1).Exec(ctx)
}
