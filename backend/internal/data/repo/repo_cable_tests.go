package repo

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// RecordCableTest executes previews in a rolled-back transaction, using the
// same validation, correction and assessment paths as a confirmed submission.
func (r *EntityRepository) RecordCableTest(ctx context.Context, gid, id uuid.UUID, in CableTestInput) (CableHistory, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return CableHistory{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, true); err != nil {
		return CableHistory{}, err
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "test", in.RequestKey, in)
	if err != nil {
		return CableHistory{}, err
	}
	if !replay {
		if err := appendCableTest(ctx, db, gid, id, in); err != nil {
			return CableHistory{}, err
		}
	}
	out, err := readHistory(ctx, db, gid, id)
	if err != nil || in.Preview {
		return out, err
	}
	return out, finishCableWrite(ctx, tx)
}

func appendCableTest(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in CableTestInput) error {
	if len(in.Measurements) == 0 || len(in.Measurements) > 128 || in.ObservedAt.IsZero() || strings.TrimSpace(in.Method) == "" || len(in.Method) > 255 || len(in.Tester) > 255 || len(in.Conditions) > 2048 || len(in.Citation) > 2048 || len(in.RawText) > 65536 {
		return cables.ErrInvalid
	}
	detail, err := readCable(ctx, db, gid, id)
	if err != nil {
		return err
	}
	if detail.Revision != in.ExpectedRevision {
		return ErrCableConflict
	}
	catalog, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return err
	}
	props := map[string]cables.Property{}
	for _, p := range catalog.Properties {
		props[p.Key] = p
	}
	for _, o := range in.Measurements {
		p, ok := props[o.Property]
		if allowed, known := catalog.Presets[strings.TrimSpace(in.Method)]; known && !slices.Contains(allowed, o.Source) {
			return cables.ErrInvalid
		}
		if !ok || !o.Valid(p) || !validTestScope(detail.Profile, o) || (o.Replaces == nil) != (in.CorrectsID == nil) {
			return cables.ErrInvalid
		}
		if _, physical := cables.MethodProperties[o.Source]; physical && o.Source != cables.Marker && strings.TrimSpace(in.Conditions) == "" {
			return cables.ErrInvalid
		}
	}
	if in.CorrectsID != nil {
		if err := correctCableTest(ctx, db, gid, id, in); err != nil {
			return err
		}
	}
	run, err := newCableRun(ctx, db, gid, detail, in)
	if err != nil {
		return err
	}
	for _, o := range in.Measurements {
		if err := writeObservation(ctx, db, run, in, o, props[o.Property]); err != nil {
			return err
		}
	}
	return db.CableProfile.UpdateOneID(detail.ID).AddRevision(1).Exec(ctx)
}

func validTestScope(p cables.Profile, o cables.Observation) bool {
	if _, measured := cables.MethodProperties[o.Source]; measured && o.Source != cables.Marker {
		if len(p.Configurations) > 0 && o.ConfigurationID == nil {
			return false
		}
		if (len(p.Paths) > 1 || len(p.Endpoints) > 2) && o.PathID == nil && o.EndpointID == nil {
			return false
		}
	}
	if o.EndpointID != nil && !slices.ContainsFunc(p.Endpoints, func(e cables.Endpoint) bool { return e.ID == *o.EndpointID }) {
		return false
	}
	if o.ConfigurationID != nil && !slices.ContainsFunc(p.Configurations, func(c cables.Configuration) bool { return c.ID == *o.ConfigurationID }) {
		return false
	}
	if o.PathID == nil {
		return true
	}
	for _, path := range p.Paths {
		if path.ID != *o.PathID {
			continue
		}
		if path.ConfigurationID != nil && !reflect.DeepEqual(path.ConfigurationID, o.ConfigurationID) {
			return false
		}
		return o.ChannelID == nil || slices.ContainsFunc(path.Channels, func(c cables.Channel) bool { return c.ID != nil && *o.ChannelID == *c.ID })
	}
	return false
}

func correctCableTest(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in CableTestInput) error {
	history, err := readHistory(ctx, db, gid, id)
	if err != nil {
		return err
	}
	old := map[uuid.UUID]CableResult{}
	for _, r := range history.Results {
		if r.RunID != nil && *r.RunID == *in.CorrectsID && !r.Corrected {
			old[r.ID] = r
		}
	}
	if len(old) != len(in.Measurements) {
		return ErrCableConflict
	}
	for _, o := range in.Measurements {
		prev, ok := old[*o.Replaces]
		if !ok || prev.Property != o.Property || !reflect.DeepEqual(prev.Scope, o.Scope) {
			return cables.ErrInvalid
		}
		delete(old, prev.ID)
		if err := db.CableAssertion.Update().Where(cableassertion.GroupID(gid), cableassertion.ID(prev.ID)).SetIsCurrent(false).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func newCableRun(ctx context.Context, db *ent.Client, gid uuid.UUID, d CableDetail, in CableTestInput) (*ent.CableRun, error) {
	if in.AttachmentID != nil {
		_, err := db.Attachment.Query().Where(attachment.ID(*in.AttachmentID), attachment.HasEntityWith(entity.ID(d.EntityID), entity.HasGroupWith(group.ID(gid)))).OnlyID(ctx)
		if err != nil {
			return nil, err
		}
	}
	if in.TesterID != nil {
		tester, err := db.Entity.Query().Where(entity.ID(*in.TesterID), entity.HasGroupWith(group.ID(gid))).Only(ctx)
		if err != nil {
			return nil, err
		}
		if in.Tester != tester.Name && !strings.HasPrefix(in.Tester, tester.Name+" ") {
			in.Tester = strings.TrimSpace(tester.Name + " " + in.Tester)
		}
	}
	actor, _ := ctx.Value(cableActorKey{}).(cableActor)
	user, err := db.User.Get(ctx, actor.user)
	if err != nil {
		return nil, err
	}
	outcome := in.Measurements[0].Outcome
	for _, o := range in.Measurements {
		if o.Outcome != outcome {
			outcome = "inconclusive"
			break
		}
	}
	return db.CableRun.Create().SetGroupID(gid).SetProfileID(d.ID).SetObservedAt(in.ObservedAt).SetMethod(in.Method).SetOperatorLabel(user.Name).SetConditions(in.Conditions).SetOutcome(outcome).SetRawText(in.RawText).SetNillableTesterID(in.TesterID).SetTesterSnapshot(in.Tester).SetNillableCorrectsID(in.CorrectsID).Save(ctx)
}

func writeObservation(ctx context.Context, db *ent.Client, run *ent.CableRun, in CableTestInput, o cables.Observation, p cables.Property) error {
	e, err := db.CableEvidence.Create().SetGroupID(run.GroupID).SetProfileID(run.ProfileID).SetRunID(run.ID).SetSourceClass(o.Source).SetObservedAt(run.ObservedAt).SetOutcome(o.Outcome).SetCitation(in.Citation).SetNotes(o.Notes).SetNillableAttachmentID(in.AttachmentID).Save(ctx)
	if err != nil {
		return err
	}
	family, _, _ := strings.Cut(o.Property, ".")
	a, err := db.CableAssertion.Create().SetGroupID(run.GroupID).SetProfileID(run.ProfileID).SetNillablePathID(o.PathID).SetNillableEndpointID(o.EndpointID).SetNillableConfigurationID(o.ConfigurationID).SetNillableChannelID(o.ChannelID).SetEvidenceID(e.ID).SetPropertyKey(o.Property).SetFamily(family).SetVersion(max(1, p.Revision)).SetStatus(o.Status).SetValueKind(p.Kind).SetUnit(o.Unit).SetNillableNumberValue(o.NumberValue).SetNillableBoolValue(o.BoolValue).SetNillableKeyValue(o.KeyValue).SetObservedAt(run.ObservedAt).SetNillableSupersedesID(o.Replaces).SetIsCurrent(true).Save(ctx)
	if err != nil {
		return err
	}
	value := func() *ent.CableValueCreate {
		return db.CableValue.Create().SetGroupID(run.GroupID).SetAssertionID(a.ID)
	}
	for _, s := range o.Members {
		if err := value().SetMemberKey(s).Exec(ctx); err != nil {
			return err
		}
	}
	if m := o.Mode; m != nil {
		return value().SetWidthPx(m.Width).SetHeightPx(m.Height).SetRefreshMhz(m.RefreshMHZ).SetNillableDepthBits(m.DepthBits).SetHdr(m.HDR).SetChroma(m.Chroma).Exec(ctx)
	}
	if v := o.Range; v != nil {
		return value().SetLowerBound(v.Lower).SetUpperBound(v.Upper).SetLowerInclusive(v.LowerInclusive).SetUpperInclusive(v.UpperInclusive).Exec(ctx)
	}
	return nil
}
