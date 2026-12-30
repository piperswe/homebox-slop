package enrich

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

type auditKey struct {
	item, ref   uuid.UUID
	kind, field string
}

func auditField(h *ent.ItemHistory) auditKey {
	key := auditKey{item: h.EntityID, kind: h.Kind, field: h.Field}
	if h.RefID != nil {
		key.ref = *h.RefID
	}
	return key
}

func auditAuto(h, previous *ent.ItemHistory, runs map[uuid.UUID]bool) bool {
	return previous != nil && auditField(previous) == auditField(h) && previous.RunID != nil && runs[*previous.RunID] && !previous.Imported && previous.ActorKind == repo.ActorEnrichment && previous.NewValue == h.OldValue
}

func auditApproval(h *ent.ItemHistory, q *ent.EnrichQuestion) bool {
	if h.RunID == nil || *h.RunID != q.RunID || h.EntityID != q.EntityID || q.State != "answered" || q.Answer != applyChoice || q.AnsweredAt == nil || q.CreatedAt.After(h.CreatedAt) || q.AnsweredAt.Before(h.CreatedAt) || q.AnsweredAt.Sub(h.CreatedAt) > time.Second {
		return false
	}
	var c struct {
		spec.Change
		Move    *struct{ Rest string }
		Profile *struct{ Changes []spec.Change }
	}
	if json.Unmarshal([]byte(q.Change), &c) != nil {
		return false
	}
	key := auditField(h)
	field := repo.ChangeField(h.Kind, h.Field)
	if c.Move != nil && field == "description" {
		return auditText(h.NewValue) == c.Move.Rest
	}
	if c.Profile != nil {
		if h.ChangeSet != q.ID {
			return false
		}
		if h.Field == "created" {
			return q.Subject == "cable:create"
		}
		for _, v := range c.Profile.Changes {
			if field == v.Field && auditText(h.NewValue) == auditText(string(v.Value)) {
				return true
			}
			if field == "cable:lengthEvidence" && v.Field == "cable:lengthMm" && auditText(h.NewValue) == brandField {
				return true
			}
		}
		return false
	}
	if q.Stage == string(spec.StageValue) && h.Field == repo.HistoryFieldMarketValue {
		var next struct{ Value json.RawMessage }
		var offer struct{ Amount json.RawMessage }
		return json.Unmarshal([]byte(h.NewValue), &next) == nil && json.Unmarshal([]byte(q.ProposedValue), &offer) == nil && len(next.Value) > 0 && auditText(string(next.Value)) == auditText(string(offer.Amount))
	}
	return c.Field == field && c.Ref == key.ref && auditText(string(c.Value)) == auditText(h.NewValue)
}

func auditText(raw string) string {
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		return s
	}
	return raw
}

func auditHistory(t *testing.T, db *ent.Client, gid uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	rows, err := db.ItemHistory.Query().Where(itemhistory.GroupID(gid)).Order(ent.Asc(itemhistory.FieldCreatedAt), ent.Asc(itemhistory.FieldID)).All(ctx)
	require.NoError(t, err)
	qs, err := db.EnrichQuestion.Query().Where(enrichquestion.GroupID(gid)).All(ctx)
	require.NoError(t, err)
	ids, err := db.EnrichRun.Query().Where(enrichrun.GroupID(gid)).IDs(ctx)
	require.NoError(t, err)
	runs := map[uuid.UUID]bool{}
	for _, id := range ids {
		runs[id] = true
	}
	previous := map[auditKey]*ent.ItemHistory{}
	for _, h := range rows {
		k := auditField(h)
		old := previous[k]
		previous[k] = h
		if h.Kind != repo.HistoryFieldKind && h.Kind != repo.HistoryCustomField && h.Kind != repo.HistoryVehicleProfile && h.Kind != repo.HistoryCableProfile {
			continue
		}
		if h.Basis == "enrich_answer" {
			valid := false
			for _, q := range qs {
				if auditApproval(h, q) {
					valid = true
					break
				}
			}
			require.True(t, valid, "unmatched approval for %s in %s", h.Field, t.Name())
			continue
		}
		if h.ActorKind != repo.ActorEnrichment || h.Basis == string(spec.QuestionMoveAIResearched) || auditEmpty(h) {
			continue
		}
		require.True(t, auditAuto(h, old, runs), "silent overwrite of %s in %s", h.Field, t.Name())
		if h.Kind == repo.HistoryCableProfile && h.Field == "lengthMm" {
			k.field = "lengthEvidence"
			if evidence := previous[k]; evidence != nil {
				require.Equal(t, repo.ActorEnrichment, evidence.ActorKind)
			}
		}
	}
}

func auditEmpty(h *ent.ItemHistory) bool {
	old := auditText(h.OldValue)
	if old == "" || old == "null" || old == "false" || strings.HasPrefix(old, "0001-01-01") {
		return true
	}
	if h.Kind == repo.HistoryCableProfile && h.Field == "lengthEvidence" && old == cables.Unknown {
		return true
	}
	if h.Field == repo.HistoryFieldPurchasePrice {
		var price struct {
			Amount *json.RawMessage
			Known  bool
		}
		return json.Unmarshal([]byte(old), &price) == nil && !price.Known && price.Amount != nil && auditText(string(*price.Amount)) == "0"
	}
	return false
}

func TestAcceptance_NoSilentOverwrite(t *testing.T) {
	run := uuid.New()
	now := time.Now()
	h := &ent.ItemHistory{EntityID: uuid.New(), RunID: &run, Kind: repo.HistoryFieldKind, Field: "name", OldValue: `"one"`, NewValue: `"two"`, CreatedAt: now}
	p := *h
	p.ActorKind = repo.ActorEnrichment
	p.NewValue = h.OldValue
	runs := map[uuid.UUID]bool{run: true}
	require.True(t, auditAuto(h, &p, runs))
	p.Imported = true
	require.False(t, auditAuto(h, &p, runs))
	p.Imported = false
	p.NewValue = `"wrong"`
	require.False(t, auditAuto(h, &p, runs))
	q := &ent.EnrichQuestion{EntityID: h.EntityID, RunID: run, Answer: applyChoice, State: "answered", AnsweredAt: &now, Change: `{"field":"name","value":"two"}`}
	require.True(t, auditApproval(h, q))
	q.Answer = "keep"
	require.False(t, auditApproval(h, q))
	q.Answer = applyChoice
	q.AnsweredAt = new(now.Add(time.Hour))
	require.False(t, auditApproval(h, q))
	q.AnsweredAt = &now
	q.Change = `{"field":"description","value":"two"}`
	require.False(t, auditApproval(h, q))
	h.Kind = repo.HistoryCableProfile
	h.Field = "lengthEvidence"
	p = *h
	p.ActorKind = repo.ActorUser
	p.NewValue = h.OldValue
	require.False(t, auditAuto(h, &p, runs))
}

func TestAcceptance_AllStages(t *testing.T) {
	defs := Definitions()
	require.Len(t, defs, 10)
	for i, stage := range spec.Stages() {
		require.Equal(t, stage, defs[i].Stage)
	}
}

// CheckAcceptanceHistory registers the same teardown check for internal and external fixtures.
func CheckAcceptanceHistory(t *testing.T, db *ent.Client, gid uuid.UUID) {
	t.Helper()
	t.Cleanup(func() { auditHistory(t, db, gid) })
}
