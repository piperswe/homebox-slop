package repo

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var ErrUserEmailConflict = errors.New("this email address is already in use")

func userWriteError(err error) error {
	if !ent.IsConstraintError(err) {
		return err
	}
	var postgres *pgconn.PgError
	if errors.As(err, &postgres) && postgres.Code == "23505" &&
		(postgres.ConstraintName == "users_email_key" || postgres.ConstraintName == "user_email") {
		return errors.Join(ErrUserEmailConflict, err)
	}
	var sqlite interface{ Code() int }
	const sqliteUniqueConstraint = 2067
	if errors.As(err, &sqlite) && sqlite.Code() == sqliteUniqueConstraint && strings.Contains(err.Error(), "UNIQUE constraint failed: users.email") {
		return errors.Join(ErrUserEmailConflict, err)
	}
	return err
}

type UserRepository struct {
	db *ent.Client
}

// normalizeEmail canonicalizes an email address for storage and lookup. Emails are
// treated case-insensitively throughout the app (login uses a case-folding lookup),
// but the database UNIQUE constraint on users.email is case-sensitive. Storing a
// lowercased, trimmed form makes that constraint reject case-variant duplicates —
// without it an attacker could register USER@EXAMPLE.COM against an existing
// user@example.com, after which the case-insensitive login lookup matches >1 row
// and denies both accounts access.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// checkEmailAvailable uses the same case-folded lookup as login. Legacy rows
// may predate canonicalized writes, so the case-sensitive unique index alone
// cannot reject all aliases. Callers hold the storage mutation lock through
// their write, while the unique index remains the final guard for normalized
// email values. Existing ambiguous accounts are not silently merged or renamed.
func checkEmailAvailable(ctx context.Context, tx *ent.Tx, email string, exceptID *uuid.UUID) error {
	q := tx.User.Query().Where(user.EmailEqualFold(email))
	if exceptID != nil {
		q.Where(user.IDNEQ(*exceptID))
	}
	exists, err := q.Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrUserEmailConflict
	}
	return nil
}

type (
	// UserCreate is the Data object contain the requirements of creating a user
	// in the database. It should to create users from an API unless the user has
	// rights to create SuperUsers. For regular user in data use the UserIn struct.
	UserCreate struct {
		Name           string    `json:"name"`
		Email          string    `json:"email"`
		Password       *string   `json:"password"`
		IsSuperuser    bool      `json:"isSuperUser"`
		DefaultGroupID uuid.UUID `json:"defaultGroupID"`
		// IsOwner controls the role on the membership row created for
		// (user, DefaultGroupID). It does not grant any cross-group privilege.
		IsOwner bool `json:"isOwner"`
	}

	UserUpdate struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}

	// UserPatch only replaces explicitly supplied profile fields.
	UserPatch struct {
		Name  *string
		Email *string
	}

	UserOut struct {
		CredentialCableScope string `json:"-" swaggerignore:"true"`
		// CredentialLabel is the name of the API key or federated credential
		// that authenticated the request, for the history actor.
		CredentialLabel string      `json:"-"              swaggerignore:"true"`
		ID              uuid.UUID   `json:"id"`
		Name            string      `json:"name"`
		Email           string      `json:"email"`
		IsSuperuser     bool        `json:"isSuperuser"`
		DefaultGroupID  uuid.UUID   `json:"defaultGroupId"`
		GroupIDs        []uuid.UUID `json:"groupIds"`
		PasswordHash    string      `json:"-"`
		HasPassword     bool        `json:"hasPassword"`
		OidcIssuer      *string     `json:"oidcIssuer"`
		OidcSubject     *string     `json:"oidcSubject"`
	}

	UserSummary struct {
		Name  string    `json:"name"`
		Email string    `json:"email"`
		ID    uuid.UUID `json:"id"`
	}
)

var (
	mapUserOutErr      = mapTErrFunc(mapUserOut)
	mapUsersOutErr     = mapTEachErrFunc(mapUserOut)
	mapUsersSummaryErr = mapTEachErrFunc(mapUserSummary)
)

func mapUserOut(user *ent.User) UserOut {
	return UserOut{
		ID:             user.ID,
		Name:           user.Name,
		Email:          user.Email,
		IsSuperuser:    user.IsSuperuser,
		DefaultGroupID: lo.FromPtrOr(user.DefaultGroupID, uuid.Nil),
		GroupIDs: lo.Map(user.Edges.Groups, func(g *ent.Group, _ int) uuid.UUID {
			return g.ID
		}),
		PasswordHash: lo.FromPtrOr(user.Password, ""),
		HasPassword:  lo.FromPtrOr(user.Password, "") != "",
		OidcIssuer:   user.OidcIssuer,
		OidcSubject:  user.OidcSubject,
	}
}

func mapUserSummary(user *ent.User) UserSummary {
	return UserSummary{
		Name:  user.Name,
		Email: user.Email,
		ID:    user.ID,
	}
}

func userSpanAttrs(out UserOut) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("user.id", out.ID.String()),
		attribute.String("user.default_group_id", out.DefaultGroupID.String()),
		attribute.Int("user.groups.count", len(out.GroupIDs)),
		attribute.Bool("user.is_superuser", out.IsSuperuser),
		attribute.Bool("user.has_password_hash", out.PasswordHash != ""),
		attribute.Bool("user.has_oidc", out.OidcIssuer != nil && out.OidcSubject != nil),
	}
}

func (r *UserRepository) GetOneID(ctx context.Context, id uuid.UUID) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneID",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.ID(id)).
		WithGroups().
		Only(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetOneEmail(ctx context.Context, email string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneEmail",
		trace.WithAttributes(attribute.Int("user.email.length", len(email))))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.EmailEqualFold(normalizeEmail(email))).
		WithGroups().
		Only(ctx),
	)
	if err != nil {
		// "not found" is expected on bad logins; record on the span but don't mark
		// it as an error status so dashboards aren't flooded with red.
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.String("user.lookup.error", err.Error()),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetOneEmailNoEdges(ctx context.Context, email string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneEmailNoEdges",
		trace.WithAttributes(attribute.Int("user.email.length", len(email))))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.EmailEqualFold(normalizeEmail(email))).
		Only(ctx),
	)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetAll(ctx context.Context) ([]UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetAll")
	defer span.End()

	out, err := mapUsersOutErr(r.db.User.Query().WithGroups().All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("users.count", len(out)))
	return out, nil
}

// membershipRole returns the per-membership role to assign for a UserCreate.
func membershipRole(isOwner bool) usergroup.Role {
	if isOwner {
		return usergroup.RoleOwner
	}
	return usergroup.RoleUser
}

// createUserWithMembership inserts the user row and the (user, default_group)
// membership in a single transaction so the user always has exactly one
// membership row when Create returns.
func (r *UserRepository) createUserWithMembership(
	ctx context.Context,
	usr UserCreate,
	configure func(*ent.UserCreate) *ent.UserCreate,
) (uuid.UUID, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := createUserWithMembershipTx(ctx, tx, usr, configure)
	if err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func createUserWithMembershipTx(
	ctx context.Context,
	tx *ent.Tx,
	usr UserCreate,
	configure func(*ent.UserCreate) *ent.UserCreate,
) (uuid.UUID, error) {
	email := normalizeEmail(usr.Email)
	if err := checkEmailAvailable(ctx, tx, email, nil); err != nil {
		return uuid.Nil, err
	}
	q := tx.User.
		Create().
		SetName(usr.Name).
		SetEmail(email).
		SetIsSuperuser(usr.IsSuperuser).
		SetDefaultGroupID(usr.DefaultGroupID)

	if usr.Password != nil {
		q = q.SetPassword(*usr.Password)
	}
	if configure != nil {
		q = configure(q)
	}

	entUser, err := q.Save(ctx)
	if err != nil {
		return uuid.Nil, userWriteError(err)
	}

	if _, err := tx.UserGroup.Create().
		SetUserID(entUser.ID).
		SetGroupID(usr.DefaultGroupID).
		SetRole(membershipRole(usr.IsOwner)).
		Save(ctx); err != nil {
		return uuid.Nil, err
	}

	return entUser.ID, nil
}

// PersonalCollectionSeed contains the server-defined initial contents of a
// personal collection, not arbitrary inventory input.
type PersonalCollectionSeed struct {
	Name          string
	Tags          []TagCreate
	Locations     []EntityCreate
	DemoInventory bool
}

func (r *UserRepository) CreatePersonal(ctx context.Context, usr UserCreate, seed PersonalCollectionSeed) (UserOut, error) {
	return r.createPersonal(ctx, usr, seed, nil)
}

func (r *UserRepository) CreatePersonalWithOIDC(ctx context.Context, usr UserCreate, seed PersonalCollectionSeed, issuer, subject string) (UserOut, error) {
	return r.createPersonal(ctx, usr, seed, func(uc *ent.UserCreate) *ent.UserCreate {
		return uc.SetOidcIssuer(issuer).SetOidcSubject(subject)
	})
}

// A failed registration must not expose a partial account, unowned collection,
// or incomplete starter inventory. All of these rows commit together.
func (r *UserRepository) createPersonal(ctx context.Context, usr UserCreate, seed PersonalCollectionSeed, configure func(*ent.UserCreate) *ent.UserCreate) (UserOut, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return UserOut{}, err
	}
	defer func() { _ = tx.Rollback() }()

	g, err := tx.Group.Create().SetName(seed.Name).Save(ctx)
	if err != nil {
		return UserOut{}, err
	}
	usr.DefaultGroupID = g.ID
	usr.IsOwner = true
	id, err := createUserWithMembershipTx(ctx, tx, usr, configure)
	if err != nil {
		return UserOut{}, err
	}

	locationTypeID, err := seedGroupTypes(ctx, tx, g.ID)
	if err != nil {
		return UserOut{}, err
	}
	// Starter rows are not anyone's change: a new collection has no history,
	// which is also what lets an archive be restored into it.
	seedCtx := WithoutHistory(ctx)
	for _, data := range seed.Tags {
		if err := tx.Tag.Create().SetGroupID(g.ID).SetName(data.Name).SetDescription(data.Description).
			SetColor(data.Color).SetIcon(data.Icon).Exec(seedCtx); err != nil {
			return UserOut{}, err
		}
	}
	for _, data := range seed.Locations {
		if err := tx.Entity.Create().SetGroupID(g.ID).SetName(data.Name).SetDescription(data.Description).
			SetEntityTypeID(locationTypeID).SetAssetID(int64(data.AssetID)).Exec(seedCtx); err != nil {
			return UserOut{}, err
		}
	}
	if seed.DemoInventory {
		if err := tx.Exec(ctx, "INSERT INTO demo_inventory_seeds (user_id, group_id) VALUES ($1, $2)", id, g.ID); err != nil {
			return UserOut{}, err
		}
	}
	out, err := tx.User.Query().Where(user.ID(id)).WithGroups().Only(ctx)
	if err != nil {
		return UserOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return UserOut{}, err
	}
	return mapUserOut(out), nil
}

func (r *UserRepository) Create(ctx context.Context, usr UserCreate) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Create",
		trace.WithAttributes(
			attribute.String("user.default_group_id", usr.DefaultGroupID.String()),
			attribute.Bool("user.is_superuser", usr.IsSuperuser),
			attribute.Bool("user.is_owner", usr.IsOwner),
			attribute.Bool("user.has_password", usr.Password != nil),
		))
	defer span.End()

	id, err := r.createUserWithMembership(ctx, usr, nil)
	if err != nil {
		recordSpanError(span, err)
		return UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", id.String()))

	out, err := r.GetOneID(ctx, id)
	if err != nil {
		recordSpanError(span, err)
	}
	return out, err
}

func (r *UserRepository) CreateWithOIDC(ctx context.Context, usr UserCreate, issuer, subject string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.CreateWithOIDC",
		trace.WithAttributes(
			attribute.String("user.default_group_id", usr.DefaultGroupID.String()),
			attribute.Bool("user.is_superuser", usr.IsSuperuser),
			attribute.Bool("user.is_owner", usr.IsOwner),
			attribute.Bool("user.has_password", usr.Password != nil),
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	id, err := r.createUserWithMembership(ctx, usr, func(uc *ent.UserCreate) *ent.UserCreate {
		return uc.SetOidcIssuer(issuer).SetOidcSubject(subject)
	})
	if err != nil {
		recordSpanError(span, err)
		return UserOut{}, err
	}
	span.SetAttributes(attribute.String("user.id", id.String()))

	out, err := r.GetOneID(ctx, id)
	if err != nil {
		recordSpanError(span, err)
	}
	return out, err
}

func (r *UserRepository) Update(ctx context.Context, id uuid.UUID, data UserUpdate) error {
	return r.Patch(ctx, id, UserPatch{Name: &data.Name, Email: &data.Email})
}

// Patch updates supplied fields together under the collection storage lock.
func (r *UserRepository) Patch(ctx context.Context, id uuid.UUID, data UserPatch) error {
	if data.Name == nil && data.Email == nil {
		return nil
	}
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Update",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Report a missing target before checking whether its requested email is available.
	if _, err := tx.User.Get(ctx, id); err != nil {
		recordSpanError(span, err)
		return err
	}
	update := tx.User.UpdateOneID(id).SetNillableName(data.Name)
	if data.Email != nil {
		email := normalizeEmail(*data.Email)
		if err := checkEmailAvailable(ctx, tx, email, &id); err != nil {
			recordSpanError(span, err)
			return err
		}
		update.SetEmail(email)
	}
	if err := update.Exec(ctx); err != nil {
		recordSpanError(span, err)
		return userWriteError(err)
	}
	err = tx.Commit()
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) UpdateDefaultGroup(ctx context.Context, id uuid.UUID, groupID uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.UpdateDefaultGroup",
		trace.WithAttributes(
			attribute.String("user.id", id.String()),
			attribute.String("group.id", groupID.String()),
		))
	defer span.End()

	// Serialize with membership removals and collection deletion so a choice
	// cannot become the default after the actor has lost that membership.
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := tx.User.UpdateOneID(id).
		Where(user.HasGroupsWith(group.ID(groupID))).
		SetDefaultGroupID(groupID).Exec(ctx); err != nil {
		recordSpanError(span, err)
		return err
	}
	err = tx.Commit()
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.Delete",
		trace.WithAttributes(attribute.String("user.id", id.String())))
	defer span.End()

	_, err := r.db.User.Delete().Where(user.ID(id)).Exec(ctx)
	recordSpanError(span, err)
	return err
}

// DeleteAccount deletes the user and any collections where the user is the
// final member. Keep all surviving collections owned and roll back the whole
// operation if one requires an ownership transfer.
func (r *UserRepository) DeleteAccount(ctx context.Context, id uuid.UUID) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	memberships, err := tx.UserGroup.Query().Where(usergroup.UserID(id)).All(ctx)
	if err != nil {
		return err
	}

	var emptyCollections []uuid.UUID
	for _, membership := range memberships {
		others := tx.UserGroup.Query().Where(
			usergroup.GroupID(membership.GroupID),
			usergroup.UserIDNEQ(id),
		)
		count, err := others.Count(ctx)
		if err != nil {
			return err
		}
		if count == 0 {
			emptyCollections = append(emptyCollections, membership.GroupID)
			continue
		}
		if membership.Role == usergroup.RoleOwner {
			hasOwner, err := others.Where(usergroup.RoleEQ(usergroup.RoleOwner)).Exist(ctx)
			if err != nil {
				return err
			}
			if !hasOwner {
				return ErrCollectionNeedsOwner
			}
		}
	}

	if err := tx.User.DeleteOneID(id).Exec(ctx); err != nil {
		return err
	}
	for _, gid := range emptyCollections {
		if err := deleteGroupContents(ctx, tx, gid); err != nil {
			return err
		}
		if err := tx.Group.DeleteOneID(gid).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *UserRepository) DeleteAll(ctx context.Context) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.DeleteAll")
	defer span.End()

	_, err := r.db.User.Delete().Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetSuperusers(ctx context.Context) ([]*ent.User, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetSuperusers")
	defer span.End()

	users, err := r.db.User.Query().Where(user.IsSuperuser(true)).All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("users.count", len(users)))
	return users, nil
}

func (r *UserRepository) ChangePassword(ctx context.Context, uid uuid.UUID, pw string) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.ChangePassword",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.Int("password.hash.length", len(pw)),
		))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).SetPassword(pw).Exec(ctx)
	recordSpanError(span, err)
	return err
}

// ChangePasswordAndRevokeSessions atomically rotates an administratively set
// password and removes existing session/attachment credentials. If either
// operation fails, the next rotation attempt still sees the old password.
func (r *UserRepository) ChangePasswordAndRevokeSessions(ctx context.Context, uid uuid.UUID, hashed string) error {
	ctx = withChangeSet(ctx)
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.User.UpdateOneID(uid).SetPassword(hashed).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.AuthTokens.Delete().Where(authtokens.HasUserWith(user.ID(uid))).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *UserRepository) MembershipGroupIDs(ctx context.Context, uid uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.UserGroup.Query().Where(usergroup.UserID(uid)).Unique(true).Select(usergroup.FieldGroupID).Scan(ctx, &ids)
	return ids, err
}

func (r *UserRepository) SetSettings(ctx context.Context, uid uuid.UUID, settings map[string]interface{}) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.SetSettings",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.Int("settings.keys.count", len(settings)),
		))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).SetSettings(settings).Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetSettings(ctx context.Context, uid uuid.UUID) (map[string]interface{}, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetSettings",
		trace.WithAttributes(attribute.String("user.id", uid.String())))
	defer span.End()

	usr, err := r.db.User.Get(ctx, uid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("settings.keys.count", len(usr.Settings)))
	return usr.Settings, nil
}

// SetOIDCIdentityIfUnset links issuer+subject to the user only when the user has
// no OIDC identity yet, in a single conditional update. It reports whether the
// identity was set; false means the user already had an identity, which is left
// untouched. A unique-constraint error means another user already holds it.
func (r *UserRepository) SetOIDCIdentityIfUnset(ctx context.Context, uid uuid.UUID, issuer, subject string) (bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.SetOIDCIdentityIfUnset",
		trace.WithAttributes(
			attribute.String("user.id", uid.String()),
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	n, err := r.db.User.Update().
		Where(
			user.ID(uid),
			user.OidcIssuerIsNil(),
			user.OidcSubjectIsNil(),
		).
		SetOidcIssuer(issuer).
		SetOidcSubject(subject).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return false, err
	}
	span.SetAttributes(attribute.Bool("oidc.identity.set", n == 1))
	return n == 1, nil
}

// ClearOIDCIdentity removes the user's linked OIDC identity.
func (r *UserRepository) ClearOIDCIdentity(ctx context.Context, uid uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.ClearOIDCIdentity",
		trace.WithAttributes(attribute.String("user.id", uid.String())))
	defer span.End()

	err := r.db.User.UpdateOneID(uid).ClearOidcIssuer().ClearOidcSubject().Exec(ctx)
	recordSpanError(span, err)
	return err
}

func (r *UserRepository) GetOneOIDC(ctx context.Context, issuer, subject string) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetOneOIDC",
		trace.WithAttributes(
			attribute.String("oidc.issuer", issuer),
			attribute.Int("oidc.subject.length", len(subject)),
		))
	defer span.End()

	out, err := mapUserOutErr(r.db.User.Query().
		Where(user.OidcIssuerEQ(issuer), user.OidcSubjectEQ(subject)).
		WithGroups().
		Only(ctx))
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.Bool("user.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return out, err
	}
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

func (r *UserRepository) GetUsersByGroupID(ctx context.Context, gid uuid.UUID) ([]UserSummary, error) {
	ctx, span := entityTracer().Start(ctx, "repo.UserRepository.GetUsersByGroupID",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	out, err := mapUsersSummaryErr(r.db.User.Query().
		Where(user.HasGroupsWith(group.ID(gid))).
		All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("users.count", len(out)))
	return out, nil
}
