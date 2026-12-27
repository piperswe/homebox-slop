package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablerun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablevalue"
)

type TestContext struct {
	Method       string     `json:"method"`
	Conditions   string     `json:"conditions"`
	TesterID     *uuid.UUID `json:"testerId"     extensions:"x-nullable"`
	Tester       string     `json:"tester"`
	RawText      string     `json:"rawText"`
	CorrectsID   *uuid.UUID `json:"correctsId"   extensions:"x-nullable"`
	AttachmentID *uuid.UUID `json:"attachmentId" extensions:"x-nullable"`
	Citation     string     `json:"citation"`
}

type CableTestInput struct {
	TestContext
	RequestKey       string               `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64                `json:"expectedRevision"`
	ObservedAt       time.Time            `json:"observedAt"`
	Measurements     []cables.Observation `json:"measurements"`
	Preview          bool                 `json:"preview"`
}

type CableResult struct {
	cables.Reading
	cables.Assessment
	TestContext
	RunID        *uuid.UUID `json:"runId"        extensions:"x-nullable"`
	Operator     string     `json:"operator"`
	SupersedesID *uuid.UUID `json:"supersedesId" extensions:"x-nullable"`
}

type CableHistory struct {
	Revision int64         `json:"revision"`
	Results  []CableResult `json:"results"`
}

func (r *EntityRepository) CableHistory(ctx context.Context, gid, id uuid.UUID) (CableHistory, error) {
	if err := cableEnabled(ctx, r.db, gid, false); err != nil {
		return CableHistory{}, err
	}
	return readHistory(ctx, r.db, gid, id)
}

func readHistory(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (CableHistory, error) {
	p, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Only(ctx)
	if err != nil {
		return CableHistory{}, err
	}
	all, err := readCableResults(ctx, db, gid, []uuid.UUID{p.ID})
	if err != nil {
		return CableHistory{}, err
	}
	return CableHistory{Revision: p.Revision, Results: all[p.ID]}, nil
}

func readCableResults(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]CableResult, error) {
	rows, err := db.CableAssertion.Query().Where(cableassertion.GroupID(gid), cableassertion.ProfileIDIn(ids...)).
		WithEvidence(func(q *ent.CableEvidenceQuery) {
			q.Where(cableevidence.GroupID(gid), cableevidence.ProfileIDIn(ids...)).WithRun(func(q *ent.CableRunQuery) { q.Where(cablerun.GroupID(gid), cablerun.ProfileIDIn(ids...)) })
		}).Order(ent.Desc(cableassertion.FieldObservedAt), ent.Asc(cableassertion.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	values, err := db.CableValue.Query().Where(cablevalue.GroupID(gid), cablevalue.HasAssertionWith(cableassertion.ProfileIDIn(ids...))).Order(ent.Asc(cablevalue.FieldMemberKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID][]*ent.CableValue{}
	for _, v := range values {
		byID[v.AssertionID] = append(byID[v.AssertionID], v)
	}
	results := map[uuid.UUID][]CableResult{}
	for _, id := range ids {
		results[id] = []CableResult{}
	}
	for _, a := range rows {
		if a.Edges.Evidence == nil || a.Edges.Evidence.ProfileID != a.ProfileID {
			return nil, cables.ErrInvalid
		}
		results[a.ProfileID] = append(results[a.ProfileID], resultFor(a, byID[a.ID]))
	}
	for _, list := range results {
		readings := make([]cables.Reading, len(list))
		for i, r := range list {
			readings[i] = r.Reading
		}
		for i, s := range cables.Assess(readings) {
			list[i].Assessment = s
		}
	}
	return results, nil
}

func resultFor(a *ent.CableAssertion, values []*ent.CableValue) CableResult {
	e := a.Edges.Evidence
	o := cables.Observation{Scope: cables.Scope{PathID: a.PathID, EndpointID: a.EndpointID, ConfigurationID: a.ConfigurationID, ChannelID: a.ChannelID},
		Property: a.PropertyKey, Status: a.Status, Source: e.SourceClass, Outcome: e.Outcome, Notes: e.Notes, Unit: a.Unit, NumberValue: a.NumberValue, BoolValue: a.BoolValue, KeyValue: a.KeyValue, Members: []string{}}
	for _, v := range values {
		switch {
		case v.MemberKey != nil:
			o.Members = append(o.Members, *v.MemberKey)
		case v.WidthPx != nil && v.HeightPx != nil && v.RefreshMhz != nil:
			o.Mode = &cables.VideoMode{Width: *v.WidthPx, Height: *v.HeightPx, RefreshMHZ: *v.RefreshMhz, DepthBits: v.DepthBits}
			if v.Hdr != nil {
				o.Mode.HDR = *v.Hdr
			}
			if v.Chroma != nil {
				o.Mode.Chroma = *v.Chroma
			}
		case v.LowerBound != nil && v.UpperBound != nil && v.LowerInclusive != nil && v.UpperInclusive != nil:
			o.Range = &cables.Interval{Lower: *v.LowerBound, Upper: *v.UpperBound, LowerInclusive: *v.LowerInclusive, UpperInclusive: *v.UpperInclusive}
		}
	}
	result := CableResult{Reading: cables.Reading{Observation: o, ID: a.ID, ObservedAt: a.ObservedAt, Corrected: !a.IsCurrent}, RunID: e.RunID, SupersedesID: a.SupersedesID}
	result.AttachmentID = e.AttachmentID
	result.Citation = e.Citation
	if run := e.Edges.Run; run != nil {
		result.Method = run.Method
		result.Conditions = run.Conditions
		result.Tester = run.TesterSnapshot
		result.TesterID = run.TesterID
		result.RawText = run.RawText
		result.Operator = run.OperatorLabel
		result.CorrectsID = run.CorrectsID
		if run.Conditions != "" {
			result.Setup = run.Method + "\x00" + run.TesterSnapshot + "\x00" + run.Conditions
		}
	}
	return result
}
