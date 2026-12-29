package services

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

// ErrNotGroupOwner is returned when a member of a collection attempts an action
// reserved for the collection's owner.
var ErrNotGroupOwner = errors.New("only the owner of this collection can perform this action")

type GroupService struct {
	repos *repo.AllRepos
}

// requireOwner asserts the acting user owns the collection identified by
// ctx.GID. The mwGroupOwner route middleware is the first line of defense; this
// is the backstop, so an admin action wired onto ordinary member middleware
// can't silently reintroduce the bypass.
func (svc *GroupService) requireOwner(ctx Context) error {
	isOwner, err := svc.repos.Groups.IsOwnerOf(ctx.Context, ctx.UID, ctx.GID)
	if err != nil {
		return err
	}

	if !isOwner {
		return validate.NewRequestError(ErrNotGroupOwner, http.StatusForbidden)
	}

	return nil
}

func (svc *GroupService) UpdateGroup(ctx Context, data repo.GroupUpdate) (repo.Group, error) {
	return svc.PatchGroupSettings(ctx, data.AsPatch())
}

// PatchGroupSettings updates supplied fields for an authorized collection owner.
func (svc *GroupService) PatchGroupSettings(ctx Context, data repo.GroupSettingsPatch) (repo.Group, error) {
	if err := svc.requireOwner(ctx); err != nil {
		return repo.Group{}, err
	}

	if data.Name != nil && strings.TrimSpace(*data.Name) == "" {
		return repo.Group{}, validate.NewRequestError(errors.New("group name cannot be empty"), http.StatusBadRequest)
	}

	if data.Currency != nil && *data.Currency == "" {
		return repo.Group{}, validate.NewRequestError(errors.New("currency cannot be empty"), http.StatusBadRequest)
	}

	if data.CablesEnabled != nil {
		if err := svc.repos.Groups.CableAccess(ctx, ctx.GID, true); err != nil {
			return repo.Group{}, validate.NewRequestError(err, http.StatusForbidden)
		}
	}
	if data.Garage != nil && data.Garage.TimeZone != nil {
		if err := repo.ValidateGarageTimeZone(*data.Garage.TimeZone); err != nil {
			return repo.Group{}, validate.NewRequestError(err, http.StatusBadRequest)
		}
	}
	g, err := svc.repos.Groups.PatchGroupSettings(ctx.Context, ctx.GID, data)
	if errors.Is(err, repo.ErrGarageCurrencyLocked) {
		return repo.Group{}, validate.NewRequestError(repo.ErrGarageCurrencyLocked, http.StatusConflict)
	}
	return g, err
}

func (svc *GroupService) CreateGroup(ctx Context, name string) (repo.Group, error) {
	if strings.TrimSpace(name) == "" {
		return repo.Group{}, validate.NewRequestError(errors.New("group name cannot be empty"), http.StatusBadRequest)
	}

	if ctx.UID == uuid.Nil {
		return repo.Group{}, validate.NewRequestError(errors.New("user ID cannot be empty when creating a group"), http.StatusBadRequest)
	}

	return svc.repos.Groups.GroupCreate(ctx.Context, name, ctx.UID)
}

func (svc *GroupService) DeleteGroup(ctx Context) error {
	if err := svc.requireOwner(ctx); err != nil {
		return err
	}

	_, err := svc.repos.Groups.GroupDelete(ctx.Context, ctx.GID)
	return err
}

// EnsureCanDeleteGroup refuses a user-initiated delete of the only group the
// acting user belongs to. It is separate from DeleteGroup, which handles
// orphaned members itself, and is called by the REST and MCP entry points.
func (svc *GroupService) EnsureCanDeleteGroup(ctx Context) error {
	currentUser, err := svc.repos.Users.GetOneID(ctx.Context, ctx.UID)
	if err != nil {
		return err
	}

	if len(currentUser.GroupIDs) <= 1 {
		return validate.NewRequestError(errors.New("cannot delete the only group you are a member of"), http.StatusBadRequest)
	}

	return nil
}

func (svc *GroupService) NewInvitation(ctx Context, uses int, expiresAt time.Time) (repo.GroupInvitation, string, error) {
	if err := svc.requireOwner(ctx); err != nil {
		return repo.GroupInvitation{}, "", err
	}

	if err := svc.repos.Groups.CableAccess(ctx, ctx.GID, true); err != nil {
		return repo.GroupInvitation{}, "", validate.NewRequestError(err, http.StatusForbidden)
	}
	if !expiresAt.After(time.Now()) {
		return repo.GroupInvitation{}, "", validate.NewRequestError(errors.New("invitation expiration must be in the future"), http.StatusBadRequest)
	}
	token := hasher.GenerateToken()

	invitation, err := svc.repos.Groups.InvitationCreate(ctx, ctx.GID, repo.GroupInvitationCreate{
		Token:     token.Hash,
		Uses:      uses,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return repo.GroupInvitation{}, "", err
	}

	return invitation, token.Raw, nil
}

func (svc *GroupService) RemoveMember(ctx Context, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return validate.NewRequestError(errors.New("user ID cannot be empty"), http.StatusBadRequest)
	}

	// Every member may leave their own collection, but cannot orphan it.
	// Administrative removal of anyone else still requires ownership.
	if userID == ctx.UID {
		err := svc.repos.Groups.LeaveMember(ctx.Context, ctx.GID, ctx.UID)
		if errors.Is(err, repo.ErrLeaveNeedsOwner) {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		return err
	}

	if err := svc.requireOwner(ctx); err != nil {
		return err
	}

	// Recheck ownership within the transaction. A valid actor remaining in
	// this group guarantees a surviving member and owner.
	_, err := svc.repos.Groups.RemoveMember(ctx.Context, ctx.GID, userID, ctx.UID)
	if errors.Is(err, repo.ErrCollectionMembershipChanged) {
		return validate.NewRequestError(ErrNotGroupOwner, http.StatusForbidden)
	}
	if errors.Is(err, repo.ErrLastCollectionMember) {
		return validate.NewRequestError(err, http.StatusBadRequest)
	}
	if err != nil {
		return err
	}

	return nil
}

func (svc *GroupService) DeleteInvitation(ctx Context, id uuid.UUID) error {
	if err := svc.requireOwner(ctx); err != nil {
		return err
	}

	return svc.repos.Groups.InvitationDelete(ctx.Context, ctx.GID, id)
}

func (svc *GroupService) AcceptInvitation(ctx Context, token string) (repo.Group, error) {
	hashedToken := hasher.HashToken(token)
	g, err := svc.repos.Groups.InvitationAccept(ctx.Context, hashedToken, ctx.UID)
	if ent.IsNotFound(err) {
		return repo.Group{}, validate.NewRequestError(errors.New("invalid invitation"), http.StatusBadRequest)
	}
	if errors.Is(err, repo.ErrInvitationExpired) || errors.Is(err, repo.ErrInvitationUsed) || errors.Is(err, repo.ErrInvitationAlreadyMember) {
		return repo.Group{}, validate.NewRequestError(err, http.StatusBadRequest)
	}
	return g, err
}
