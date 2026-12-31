package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const profileGrant = "profile"
const cableProfileTool = "cable_profile"
const cableCatalogTool = "cable_catalog"

type nativeInputs struct {
	stop, forget bool
	vehicle      *repo.VehicleProfileData
	tuple        spec.VehicleTuple
	recalls      *spec.RecallCheck
	blocked      *Result
	revision     int64
	catalog      string
}

// ProfileBlocker reports a reason to skip the model call.
func (rc *RunContext) ProfileBlocker() *Result { return rc.native.blocked }

func cableView(d repo.CableDetail) map[string]any {
	p := d.Profile
	catalog := cables.Registry()
	out := map[string]any{"exists": d.Revision > 0}
	if d.Revision == 0 {
		return out
	}
	out["kind"] = p.Kind
	out["lengthMm"] = p.LengthMM
	out["lengthEvidence"] = p.LengthEvidence
	var keys []string
	for _, e := range p.Endpoints {
		if catalog.HasConnector(e.Connector) {
			keys = append(keys, e.Connector)
		}
	}
	out["connectors"] = keys
	for key, value := range cableText(&p) {
		if key != cableKind {
			out[key+"Empty"] = *value == ""
		}
	}
	return out
}

// CableInputs checks the initiating principal before offering any research.
func (rc *RunContext) CableInputs(ctx context.Context) (Inputs, error) {
	in := rc.Item
	blocked := func(reason string) (Inputs, error) {
		rc.native.blocked = &Result{State: StateNotApplicable, Reason: reason}
		return in, nil
	}
	if !rc.Caller.CableAccess || rc.Repos == nil {
		return blocked("Cables are not enabled")
	}
	d, err := rc.Repos.Entities.CableProfile(ctx, rc.GroupID, rc.EntityID)
	switch {
	case errors.Is(err, repo.ErrCableAccess), errors.Is(err, repo.ErrCableDisabled):
		return blocked("Cables are not enabled")
	case ent.IsNotFound(err):
		if rc.Identity == nil || !strings.EqualFold(strings.TrimSpace(rc.Identity.Category), "cable") {
			return blocked("This item has no cable profile")
		}
	case err != nil:
		return in, err
	}
	item, err := rc.Repos.Entities.GetOneByGroup(ctx, rc.GroupID, rc.EntityID)
	if err != nil {
		return in, err
	}
	if item.Quantity != 1 {
		rc.native.blocked = &Result{State: StateUnresolved, Reason: "One cable profile requires a single item"}
		return in, nil
	}
	catalog, err := rc.Repos.Entities.CableCatalog(ctx, rc.GroupID)
	if err != nil {
		return in, err
	}
	rc.native.revision = d.Revision
	rc.native.catalog = inputDigest(writerJSON(catalog))
	if rc.Model != nil && rc.Model.Allows(profileGrant) {
		rc.publicData = map[string]json.RawMessage{profileGrant: writerJSON(cableView(d))}
	}
	in.PrivateDigest = rc.profileDigest(StageCable)
	return in, nil
}

func (rc *RunContext) profileDigest(stage Stage) string {
	return inputDigest(writerJSON([]any{rc.native.revision, rc.native.catalog, rc.native.tuple, rc.native.stop, rc.Caller.CredentialKind, rc.Caller.CableAccess, rc.researchDigest(stage, "")}))
}

func cableProfile(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	if _, err := rc.Repos.Entities.CableProfile(ctx, rc.GroupID, rc.EntityID); err != nil && !ent.IsNotFound(err) {
		return ToolOutput{}, err
	}
	return ToolOutput{Value: rc.publicData[profileGrant]}, nil
}
func cableCatalog(ctx context.Context, rc *RunContext, raw json.RawMessage) (ToolOutput, error) {
	if _, err := cableProfile(ctx, rc, raw); err != nil {
		return ToolOutput{}, err
	}
	c := cables.Registry()
	var keys []string
	for _, v := range c.Connectors {
		keys = append(keys, v.Key)
	}
	return ToolOutput{Value: map[string]any{"kinds": c.Kinds, "connectors": keys}}, nil
}
