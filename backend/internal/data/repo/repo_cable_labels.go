package repo

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// CableLabelFields exposes only printable summaries. Ordinary label clients
// without Cable Library access still receive their ordinary item fields.
func (r *EntityRepository) CableLabelFields(ctx context.Context, gid, id uuid.UUID) (map[string]string, error) {
	d, err := r.CableProfile(ctx, gid, id)
	if errors.Is(err, ErrCableDisabled) || errors.Is(err, ErrCableAccess) || ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	catalog, err := cableCatalog(ctx, r.db, gid)
	if err != nil {
		return nil, err
	}
	history, err := readHistory(ctx, r.db, gid, id)
	if err != nil {
		return nil, err
	}
	out := profileFields(d.Profile, catalog)
	addLabelEvidence(out, history.Results)
	if d.Profile.Kind == cables.Spool {
		stock, err := readStock(ctx, r.db, gid, id)
		if err != nil {
			return nil, err
		}
		if len(stock.Movements) > 0 {
			out["wire_remaining_length"] = labelLength(stock.Movements[0].RemainingMM)
		}
	}
	var targets []string
	for _, e := range d.Profile.Endpoints {
		if e.HostID == nil {
			continue
		}
		host, err := r.db.Entity.Query().Where(entity.ID(*e.HostID), entity.HasGroupWith(group.ID(gid))).Only(ctx)
		if ent.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		targets = append(targets, host.Name)
	}
	out["cable_target_device"] = strings.Join(targets, ", ")
	return out, nil
}

func labelLength(mm *int64) string {
	if mm == nil {
		return ""
	}
	return strconv.FormatFloat(float64(*mm)/1000, 'f', -1, 64) + " m"
}

func profileFields(p cables.Profile, c cables.Catalog) map[string]string {
	out := map[string]string{"cable_family": strings.ReplaceAll(p.Kind, "_", " "), "cable_length": labelLength(p.LengthMM)}
	names := map[string]string{}
	for _, connector := range c.Connectors {
		names[connector.Key] = connector.Label
	}
	var ends, channels, configs []string
	for _, e := range p.Endpoints {
		ends = append(ends, names[e.Connector])
	}
	if len(ends) > 0 {
		out["cable_connector_a"] = ends[0]
	}
	if len(ends) > 1 {
		out["cable_connector_b"] = ends[1]
		out["cable_connector_pair"] = strings.Join(ends, " / ")
	}
	for _, path := range p.Paths {
		for _, ch := range path.Channels {
			channels = append(channels, ch.Signal)
		}
	}
	if len(p.Paths) == 1 && len(ends) == 2 {
		path := p.Paths[0]
		arrow := map[string]string{"forward": "A → B", "reverse": "B → A", "both": "A ↔ B"}
		if path.From == p.Endpoints[1].ID {
			arrow["forward"], arrow["reverse"] = arrow["reverse"], arrow["forward"]
		}
		out["cable_direction"] = arrow[path.Direction]
	}
	for _, cfg := range p.Configurations {
		configs = append(configs, cfg.Label)
	}
	out["cable_configuration"] = strings.Join(configs, ", ")
	out["cable_channels"] = strings.Join(channels, ", ")
	return out
}

func addLabelEvidence(out map[string]string, results []CableResult) {
	var last time.Time
	status := "Untested"
	attention := false
	for _, r := range results {
		if !r.Current {
			continue
		}
		if r.RunID != nil && r.Source != cables.Marker && r.Outcome != "not_attempted" && r.ObservedAt.After(last) {
			last = r.ObservedAt
			status = r.Outcome
			out["cable_last_tested"] = last.UTC().Format(time.DateOnly)
		}
		if r.Conflict || r.NeedsRetest || r.Outcome == "fail" || r.Outcome == "error" {
			attention = true
			continue
		}
		if r.Status != cables.Supported || r.NumberValue == nil || r.Source == "inference" {
			continue
		}
		// Scoped readings cannot be advertised as a whole-cable capability.
		if r.ConfigurationID != nil || r.ChannelID != nil || r.EndpointID != nil || r.PathID != nil {
			continue
		}
		prefix := "cable_claimed_"
		if r.Verified {
			prefix = "cable_verified_"
		} else if r.RunID != nil && r.Source != cables.Marker && r.Method != "Documented claim" {
			continue
		}
		n := *r.NumberValue
		switch r.Unit {
		case "mW":
			out[prefix+"power"] = strconv.FormatFloat(float64(n)/1000, 'f', -1, 64) + " W"
		case "bit/s":
			out[prefix+"data_rate"] = strconv.FormatFloat(float64(n)/1e9, 'f', -1, 64) + " Gbit/s"
		case "AWG":
			out["wire_gauge"] = strconv.FormatInt(n, 10) + " AWG"
		}
	}
	if attention {
		status = "Check evidence"
	}
	out["cable_test_status"] = status
	var summary []string
	for _, field := range []string{"data_rate", "power"} {
		var values []string
		for _, kind := range []string{"verified", "claimed"} {
			if v := out["cable_"+kind+"_"+field]; v != "" {
				values = append(values, kind+" "+v)
			}
		}
		if len(values) > 0 {
			out["cable_"+field] = strings.Join(values, ", ")
			summary = append(summary, out["cable_"+field])
		}
	}
	out["cable_capability_summary"] = strings.Join(summary, " · ")
}
