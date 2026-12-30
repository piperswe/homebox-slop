package enrich

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// ValueSourceAvailable checks stage consent for the selected search backend.
// Injected providers are checked separately by the runner after construction.
func ValueSourceAvailable(settings repo.EnrichSettings) bool {
	backend := settings.SearchBackend
	if backend == "" {
		backend = "exa"
	}
	return enabled(&RunContext{Settings: settings}, StageValue, backend)
}

func (r *Runner) prepareValue(ctx context.Context, rc *RunContext, item repo.EntityOut) error {
	rel, err := rc.Repos.Enrich.ValueContext(ctx, rc.GroupID, rc.BatchID, &item, rc.DryRun)
	if err != nil {
		return err
	}
	rc.value = snapshotForValue(item, rel, r.d.Writer.registry)
	in := &rc.Item
	in.PrivateDigest = rc.value.digest(rc.Settings)
	in.Values["currency"] = writerJSON(rel.Currency)
	in.Values["decimals"] = writerJSON(rc.value.Exponent)
	if rc.Model != nil && rc.Model.Allows("quantity") {
		in.Values["quantity"] = writerJSON(item.Quantity)
	}
	if rc.Model != nil && rc.Model.Allows("relatedItems") {
		names := map[string][]string{}
		if rel.Parent != nil && safeRelative(ctx, rc, *rel.Parent) {
			names["parent"] = []string{rel.Parent.Name}
		}
		for _, c := range rel.Children {
			if safeRelative(ctx, rc, c) {
				names["children"] = append(names["children"], c.Name)
			}
		}
		in.Values["relatedItems"] = writerJSON(names)
	}
	rc.publicData = map[string]json.RawMessage{}
	for _, key := range []string{"currency", "decimals", "quantity", "relatedItems"} {
		if v, ok := in.Values[key]; ok {
			rc.publicData[key] = v
		}
	}
	in.Text = string(writerJSON(in.Values))
	return nil
}

func safeRelative(ctx context.Context, rc *RunContext, rel repo.ValueRelative) bool {
	if rc.Guard.Check(rel.Name) != nil {
		return false
	}
	item, err := rc.Repos.Entities.GetOneByGroup(ctx, rc.GroupID, rel.ID)
	if err != nil || item.Name != rel.Name {
		return false
	}
	vehicle, err := rc.Repos.Garage.GetVehicle(ctx, rc.GroupID, rel.ID, item, garage.Definitions(), true)
	if err != nil {
		return false
	}
	var vin, frame string
	if vehicle.Profile != nil && vehicle.Profile.Identifiers != nil {
		vin = vehicle.Profile.Identifiers.VIN
		frame = vehicle.Profile.Identifiers.FrameNumber
	}
	other := &RunContext{GroupID: rc.GroupID, EntityID: rel.ID, Runtime: rc.Runtime, Guard: runGuard(item, vin, frame)}
	mem, err := rc.Repos.Enrich.Memory(ctx, rc.GroupID, rel.ID)
	if err != nil {
		return false
	}
	identify, ok := Lookup(StageIdentify)
	if !ok || identify.Restore == nil || identify.Restore(other, mem[string(StageIdentify)].Secrets) != nil {
		return false
	}
	return other.Guard.Check(rel.Name) == nil
}

// SkipValue reopens verified estimates strictly before the UTC cutoff.
func SkipValue(rc *RunContext, m repo.EnrichMemory, _ Inputs, fp string, force bool, now time.Time) bool {
	if !SkipByMemory(m, fp, force) {
		return false
	}
	days := rc.Settings.RevaluationDays
	day := rc.value.Day.Time()
	return m.State != string(StateVerified) || days == 0 || rc.value.Amount == nil || day.IsZero() || !day.Before(types.DateFromTime(now.UTC()).Time().AddDate(0, 0, -days))
}
