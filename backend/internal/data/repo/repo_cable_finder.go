package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconverter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablepath"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

func resolveSocket(ctx context.Context, db *ent.Client, gid uuid.UUID, s *cables.Socket) error {
	if s.PortID != nil {
		p, err := db.CablePort.Query().Where(cableport.GroupID(gid), cableport.ID(*s.PortID)).Only(ctx)
		if err != nil {
			return err
		}
		if s.DeviceID != nil && *s.DeviceID != p.EntityID {
			return cables.ErrInvalid
		}
		busy, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.PortID(p.ID), cablelink.DisconnectedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if busy {
			return ErrCableConflict
		}
		d := portDetails(p)
		*s = cables.Socket{Claims: d.Claims, PortID: &p.ID, DeviceID: &p.EntityID, Connector: d.Connector, Subtype: d.Subtype, Termination: d.Termination, Role: d.Role}
		for _, o := range d.Claims {
			if o.Property == "power.polarity" && o.Status == cables.Supported && o.KeyValue != nil {
				if s.Polarity != "" && s.Polarity != *o.KeyValue {
					return cables.ErrInvalid
				}
				s.Polarity = *o.KeyValue
			}
		}
	}
	if s.DeviceID != nil {
		_, err := activeDevice(db, gid, *s.DeviceID).OnlyID(ctx)
		return err
	}
	return nil
}

func (r *EntityRepository) FindCables(ctx context.Context, gid uuid.UUID, q cables.Finder) (cables.Suggestions, error) {
	var out cables.Suggestions
	catalog, err := r.CableCatalog(ctx, gid)
	if err != nil {
		return out, err
	}
	for _, s := range []*cables.Socket{&q.Source, &q.Destination} {
		if err = resolveSocket(ctx, r.db, gid, s); err != nil {
			return out, err
		}
	}
	if !q.Valid(catalog) || q.Source.PortID != nil && q.Destination.PortID != nil && *q.Source.PortID == *q.Destination.PortID {
		return out, cables.ErrInvalid
	}
	const capItems = 500
	eligible := r.db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.KindNEQ(cables.Spool), cableprofile.Reserved(false), cableprofile.HasEntityWith(entity.HasGroupWith(group.ID(gid)), entity.Quantity(1), entity.Archived(false), entity.SoldDateIsNil(), entity.GarageDispositionKind(""))).WithEntity(func(eq *ent.EntityQuery) { eq.WithLocation().WithParent() })
	var profiles []*ent.CableProfile
	if q.RequiredItemID != nil {
		// Resolve the selected item before applying the collection-wide work
		// bound. All normal availability and group restrictions still apply.
		selected, err := eligible.Clone().Where(cableprofile.EntityID(*q.RequiredItemID)).Only(ctx)
		if ent.IsNotFound(err) {
			return cables.Suggestions{Routes: []cables.Proposal{}}, nil
		}
		if err != nil {
			return out, err
		}
		profiles = append(profiles, selected)
		eligible.Where(cableprofile.EntityIDNEQ(*q.RequiredItemID))
	}
	if q.RequiredItemID == nil || q.Intermediates > 0 {
		rest, err := eligible.Order(ent.Asc(cableprofile.FieldID)).Limit(capItems + 1 - len(profiles)).All(ctx)
		if err != nil {
			return out, err
		}
		profiles = append(profiles, rest...)
	}
	if err != nil {
		return out, err
	}
	items, err := finderCandidates(ctx, r.db, gid, profiles[:min(capItems, len(profiles))])
	if err != nil {
		return out, err
	}
	out = q.Find(catalog, items)
	out.Truncated = out.Truncated || len(profiles) > capItems
	return out, nil
}

func finderCandidates(ctx context.Context, db *ent.Client, gid uuid.UUID, profiles []*ent.CableProfile) ([]cables.Candidate, error) {
	candidates := map[uuid.UUID]*cableCandidate{}
	ids := make([]uuid.UUID, 0, len(profiles))
	for _, p := range profiles {
		if p.Edges.Entity == nil {
			continue
		}
		ids = append(ids, p.ID)
		candidates[p.ID] = &cableCandidate{profile: cables.Profile{Kind: p.Kind, LengthMM: p.LengthMm}, row: CableRow{Item: mapEntitySummary(p.Edges.Entity)}}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := loadSearchPaths(ctx, db, gid, ids, candidates); err != nil {
		return nil, err
	}
	if err := loadSearchConfigurations(ctx, db, gid, ids, candidates); err != nil {
		return nil, err
	}
	converters, err := db.CableConverter.Query().Where(cableconverter.GroupID(gid), cableconverter.HasPathWith(cablepath.GroupID(gid), cablepath.ProfileIDIn(ids...))).All(ctx)
	if err != nil {
		return nil, err
	}
	byPath := map[uuid.UUID]*cables.Converter{}
	for _, v := range converters {
		byPath[v.PathID] = &cables.Converter{InputMinMV: v.InputMinMv, InputMaxMV: v.InputMaxMv, OutputMV: v.OutputMv, CutoffMV: v.CutoffMv, FuseMA: v.FuseMa, Details: v.Details}
	}
	results, err := readCableResults(ctx, db, gid, ids)
	if err != nil {
		return nil, err
	}
	var items []cables.Candidate
	for _, id := range ids {
		c := candidates[id]
		if c.row.Installed || c.configs > 0 && len(c.profile.Configurations) == 0 {
			continue
		}
		for i, path := range c.profile.Paths {
			c.profile.Paths[i].Converter = byPath[path.ID]
		}
		item := cables.Candidate{ID: c.row.Item.ID, Name: c.row.Item.Name, Profile: c.profile}
		if loc := c.row.Item.Location; loc != nil {
			item.Location = loc.Name
		}
		for _, r := range results[id] {
			if r.Current {
				item.Facts = append(item.Facts, cables.Fact{Reading: r.Reading, Assessment: r.Assessment})
			}
		}
		items = append(items, item)
	}
	return items, nil
}
