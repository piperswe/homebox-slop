package repo

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectordraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectorgrant"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

const (
	connectorMaxLifetime = 30 * 24 * time.Hour
	connectorRateLimit   = 12
	connectorDraftLimit  = 64
	connectorRetention   = 30 * 24 * time.Hour
)

var (
	ErrConnectorUnauthorized = errors.New("a valid Garage connector grant is required")
	ErrConnectorForbidden    = errors.New("this Garage connector grant lacks the requested permission")
	ErrConnectorLimit        = errors.New("connector request limit reached")
	ErrConnectorCapacity     = errors.New("connector storage limit reached")
	ErrConnectorConflict     = errors.New("the Garage connector record conflicts with an existing record")
)

type ConnectorGrantInput struct {
	Source        garage.ConnectorSource `json:"source"`
	MeterID       *uuid.UUID             `json:"meterId,omitempty" extensions:"x-nullable,x-omitempty"`
	AllowReadings bool                   `json:"allowReadings"`
	AllowSummary  bool                   `json:"allowSummary"`
	Consent       bool                   `json:"consent"`
	ExpiresAt     time.Time              `json:"expiresAt"`
}

type ConnectorGrantView struct {
	ID            uuid.UUID              `json:"id"`
	Source        garage.ConnectorSource `json:"source"`
	MeterID       *uuid.UUID             `json:"meterId,omitempty"     extensions:"x-nullable,x-omitempty"`
	AllowReadings bool                   `json:"allowReadings"`
	AllowSummary  bool                   `json:"allowSummary"`
	ExpiresAt     time.Time              `json:"expiresAt"`
	RevokedAt     *time.Time             `json:"revokedAt,omitempty"   extensions:"x-nullable,x-omitempty"`
	LastSyncAt    *time.Time             `json:"lastSyncAt,omitempty"  extensions:"x-nullable,x-omitempty"`
	SourceClock   *time.Time             `json:"sourceClock,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ConnectorGrantIssued struct {
	Grant  ConnectorGrantView `json:"grant"`
	Secret string             `json:"secret"`
}

type ConnectorDraftView struct {
	ID         uuid.UUID              `json:"id"`
	Source     garage.ConnectorSource `json:"source"`
	MeterID    *uuid.UUID             `json:"meterId,omitempty" extensions:"x-nullable,x-omitempty"`
	ObservedAt time.Time              `json:"observedAt"`
	ExpiresAt  time.Time              `json:"expiresAt"`
	Reason     string                 `json:"reason"`
	Value      string                 `json:"value"`
	Unit       string                 `json:"unit"`
	Codes      []string               `json:"codes"`
}

type ConnectorView struct {
	Grants []ConnectorGrantView `json:"grants"`
	Drafts []ConnectorDraftView `json:"drafts"`
}

type ConnectorResult struct {
	Status string `json:"status"`
}

func connectorGrantView(row *ent.GarageConnectorGrant) ConnectorGrantView {
	return ConnectorGrantView{ID: row.ID, Source: garage.ConnectorSource(row.Source), MeterID: row.MeterID,
		AllowReadings: row.AllowReadings, AllowSummary: row.AllowSummary, ExpiresAt: row.ExpiresAt,
		RevokedAt: row.RevokedAt, LastSyncAt: row.LastSyncAt, SourceClock: row.SourceClock}
}

func connectorGrants(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageConnectorGrantQuery {
	return db.GarageConnectorGrant.Query().Where(garageconnectorgrant.GroupID(gid), garageconnectorgrant.EntityID(itemID))
}

func (r *GarageRepository) Connectors(ctx context.Context, gid, itemID uuid.UUID, now time.Time) (ConnectorView, error) {
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, itemID); err != nil {
		return ConnectorView{}, err
	}
	rows, err := connectorGrants(r.db, gid, itemID).Order(ent.Asc(garageconnectorgrant.FieldSource)).
		WithDrafts(func(query *ent.GarageConnectorDraftQuery) {
			query.Where(garageconnectordraft.StateEQ(garageconnectordraft.StatePending), garageconnectordraft.Not(expiredConnectorDraft(now)))
		}).All(ctx)
	if err != nil {
		return ConnectorView{}, err
	}
	created := make(map[uuid.UUID]time.Time)
	out := ConnectorView{Grants: []ConnectorGrantView{}, Drafts: []ConnectorDraftView{}}
	for _, row := range rows {
		out.Grants = append(out.Grants, connectorGrantView(row))
		for _, draft := range row.Edges.Drafts {
			created[draft.ID] = draft.CreatedAt
			out.Drafts = append(out.Drafts, ConnectorDraftView{ID: draft.ID, Source: garage.ConnectorSource(row.Source),
				MeterID: row.MeterID, ObservedAt: draft.ObservedAt, ExpiresAt: draft.ExpiresAt, Reason: string(draft.Reason),
				Value: draft.Value, Unit: draft.Unit, Codes: append([]string{}, draft.Codes...)})
		}
	}
	slices.SortFunc(out.Drafts, func(a, b ConnectorDraftView) int {
		if order := created[b.ID].Compare(created[a.ID]); order != 0 {
			return order
		}
		return bytes.Compare(b.ID[:], a.ID[:])
	})
	return out, nil
}

func (in ConnectorGrantInput) validate(now time.Time) error {
	if !in.Consent || !in.ExpiresAt.After(now) || in.ExpiresAt.After(now.Add(connectorMaxLifetime)) {
		return garage.ErrConnectorInput
	}
	switch in.Source {
	case garage.ConnectorBMW:
		if in.MeterID != nil && *in.MeterID != uuid.Nil && (in.AllowReadings || in.AllowSummary) {
			return nil
		}
	case garage.ConnectorOBD:
		if in.MeterID == nil && !in.AllowReadings && !in.AllowSummary {
			return nil
		}
	}
	return garage.ErrConnectorInput
}

func connectorTarget(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, meterID *uuid.UUID) (*ent.Group, error) {
	item, err := usageItem(ctx, db, gid, itemID)
	if err != nil {
		return nil, err
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return nil, err
	}
	if !collection.GarageEnabled {
		return nil, ErrGarageDisabled
	}
	if !meterEligible(item) || itemLifecycle(item) != garage.Active {
		return nil, ErrGarageIdentity
	}
	profile, err := item.QueryVehicleProfile().Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !profile {
		return nil, &ent.NotFoundError{}
	}
	if meterID != nil {
		found, err := usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(*meterID), usagemeter.IsPrimary(true),
			usagemeter.DimensionEQ(usagemeter.DimensionDistance), usagemeter.ModeEQ(usagemeter.ModeCounter)).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, &ent.NotFoundError{}
		}
	}
	return collection, nil
}

// IssueConnectorGrant either creates a binding or issues a fresh secret for
// the existing binding. The same transaction invalidates the previous secret.
func (r *GarageRepository) IssueConnectorGrant(ctx context.Context, gid, itemID, rotateID uuid.UUID, in ConnectorGrantInput, digest []byte, now time.Time) (ConnectorGrantView, error) {
	in.ExpiresAt = in.ExpiresAt.UTC()
	if err := in.validate(now); err != nil {
		return ConnectorGrantView{}, err
	}
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ConnectorGrantView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := connectorTarget(ctx, tx.Client(), gid, itemID, in.MeterID); err != nil {
		return ConnectorGrantView{}, err
	}
	source := garageconnectorgrant.Source(in.Source)
	previous, err := connectorGrants(tx.Client(), gid, itemID).Where(garageconnectorgrant.SourceEQ(source)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return ConnectorGrantView{}, err
	}
	var row *ent.GarageConnectorGrant
	if previous == nil {
		if rotateID != uuid.Nil {
			return ConnectorGrantView{}, &ent.NotFoundError{}
		}
		row, err = tx.GarageConnectorGrant.Create().SetGroupID(gid).SetEntityID(itemID).SetSource(source).
			SetNillableMeterID(in.MeterID).SetAllowReadings(in.AllowReadings).SetAllowSummary(in.AllowSummary).
			SetSecretDigest(digest).SetExpiresAt(in.ExpiresAt).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	} else {
		active := previous.RevokedAt == nil && previous.ExpiresAt.After(now)
		if rotateID == uuid.Nil && active {
			return ConnectorGrantView{}, ErrConnectorConflict
		}
		if rotateID != uuid.Nil && previous.ID != rotateID {
			return ConnectorGrantView{}, &ent.NotFoundError{}
		}
		sameMeter := equalConnectorMeter(previous.MeterID, in.MeterID)
		if rotateID != uuid.Nil && (!sameMeter || previous.AllowReadings != in.AllowReadings || previous.AllowSummary != in.AllowSummary) {
			return ConnectorGrantView{}, ErrConnectorConflict
		}
		update := tx.GarageConnectorGrant.UpdateOneID(previous.ID).SetAllowReadings(in.AllowReadings).
			SetAllowSummary(in.AllowSummary).SetSecretDigest(digest).SetExpiresAt(in.ExpiresAt).ClearRevokedAt().SetUpdatedAt(now)
		if !sameMeter {
			if _, err := tx.GarageConnectorDraft.Delete().Where(garageconnectordraft.GrantID(previous.ID)).Exec(ctx); err != nil {
				return ConnectorGrantView{}, err
			}
			update.SetNillableMeterID(in.MeterID).ClearLastSyncAt().ClearSourceClock()
		}
		row, err = update.Save(ctx)
	}
	if err != nil {
		return ConnectorGrantView{}, err
	}
	return connectorGrantView(row), tx.Commit()
}

func equalConnectorMeter(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (r *GarageRepository) RevokeConnectorGrant(ctx context.Context, gid, itemID, id uuid.UUID, now time.Time) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := connectorGrants(tx.Client(), gid, itemID).Where(garageconnectorgrant.ID(id)).Only(ctx)
	if err != nil {
		return err
	}
	if row.RevokedAt != nil {
		return nil
	}
	if err := tx.GarageConnectorGrant.UpdateOneID(id).ClearSecretDigest().SetRevokedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *GarageRepository) PurgeConnectorDrafts(ctx context.Context, now time.Time) error {
	_, err := r.db.GarageConnectorDraft.Delete().Where(expiredConnectorDraft(now)).Exec(ctx)
	return err
}

func expiredConnectorDraft(now time.Time) predicate.GarageConnectorDraft {
	return func(s *sql.Selector) {
		if s.Dialect() == dialect.Postgres {
			garageconnectordraft.ExpiresAtLTE(now)(s)
			return
		}
		whereSQLiteInstantLTE(s, garageconnectordraft.FieldExpiresAt, now)
	}
}

// SQLite may store RFC3339 timestamps or Go time.String values with an offset.
// julianday normalizes offsets, with the sub-millisecond precision of SQLite's date parser.
func whereSQLiteInstantLTE(s *sql.Selector, field string, now time.Time) {
	column := s.C(field)
	offsetStart := "(instr(substr(" + column + ", 12), ' ') + 12)"
	legacy := "substr(" + column + ", 1, " + offsetStart + " - 2) || " +
		"substr(" + column + ", " + offsetStart + ", 3) || ':' || substr(" + column + ", " + offsetStart + " + 3, 2)"
	s.Where(sql.ExprP("coalesce(julianday("+column+"), julianday("+legacy+")) <= julianday(?)", now.UTC().Format(time.RFC3339Nano)))
}

func pendingConnectorDraft(ctx context.Context, tx *ent.Tx, gid, itemID, draftID uuid.UUID, now time.Time) (*ent.GarageConnectorDraft, error) {
	return tx.GarageConnectorDraft.Query().Where(garageconnectordraft.ID(draftID),
		garageconnectordraft.HasGrantWith(garageconnectorgrant.GroupID(gid), garageconnectorgrant.EntityID(itemID)),
		garageconnectordraft.StateEQ(garageconnectordraft.StatePending), garageconnectordraft.Not(expiredConnectorDraft(now))).Only(ctx)
}

func (r *GarageRepository) DismissConnectorDraft(ctx context.Context, gid, itemID, draftID uuid.UUID, now time.Time) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	draft, err := pendingConnectorDraft(ctx, tx, gid, itemID, draftID, now)
	if err != nil {
		return err
	}
	if err := tx.GarageConnectorDraft.UpdateOneID(draft.ID).SetState(garageconnectordraft.StateDismissed).SetUpdatedAt(now).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
