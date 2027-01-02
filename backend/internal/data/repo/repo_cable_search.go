package repo

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablechannel"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconfiguration"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablepath"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabletip"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
)

const cableSortLocation = "location"

type CableQuery struct {
	cables.Specification
	RequireTip      bool       `json:"requireTip"`
	Text            string     `json:"text"`
	RankText        string     `json:"rankText"`
	Asset           int64      `json:"asset"`
	Kind            string     `json:"kind"`
	Stock           bool       `json:"stock"`
	MinimumMM       *int64     `json:"minimumMm"       extensions:"x-nullable"`
	MaximumMM       *int64     `json:"maximumMm"       extensions:"x-nullable"`
	RemainingMM     *int64     `json:"remainingMm"     extensions:"x-nullable"`
	Construction    string     `json:"construction"`
	LocationID      *uuid.UUID `json:"locationId"      extensions:"x-nullable"`
	Subtree         bool       `json:"subtree"`
	IncludeArchived bool       `json:"includeArchived"`
	IncludeSold     bool       `json:"includeSold"`
	Availability    string     `json:"availability"`
	Sort            string     `json:"sort"`
	Offset          int        `json:"offset"`
	Limit           int        `json:"limit"`
}

type CableRow struct {
	Configuration  *cables.Configuration `json:"configuration"  extensions:"x-nullable"`
	TipUnavailable bool                  `json:"tipUnavailable"`
	Item           EntitySummary         `json:"item"`
	Kind           string                `json:"kind"`
	Endpoints      []cables.Endpoint     `json:"endpoints"`
	LengthMM       *int64                `json:"lengthMm"       extensions:"x-nullable"`
	RemainingMM    *int64                `json:"remainingMm"    extensions:"x-nullable"`
	Installed      bool                  `json:"installed"`
	Reserved       bool                  `json:"reserved"`
	Sold           bool                  `json:"sold"`
	LastTest       *time.Time            `json:"lastTest"       extensions:"x-nullable"`
	Match          cables.Match          `json:"match"`
	Evidence       []CableResult         `json:"evidence"`
	rate           int64
}

type CablePage struct {
	Applied CableQuery `json:"applied"`
	Items   []CableRow `json:"items"`
	Total   int        `json:"total"`
	Ranked  bool       `json:"ranked"`
}

func (r *EntityRepository) SearchCables(ctx context.Context, gid uuid.UUID, q CableQuery) (CablePage, error) {
	c, err := r.CableCatalog(ctx, gid)
	if err != nil {
		return CablePage{}, err
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if !q.valid(c) {
		return CablePage{}, cables.ErrInvalid
	}
	query := r.db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if err := r.filterProfiles(ctx, gid, q, query); err != nil {
		return CablePage{}, err
	}
	var rows []CableRow
	var after uuid.UUID
	const batch = 500
	for {
		qb := query.Clone().Order(ent.Asc(cableprofile.FieldID)).Limit(batch)
		if after != uuid.Nil {
			qb.Where(cableprofile.IDGT(after))
		}
		profiles, err := qb.Select(cableprofile.FieldEntityID, cableprofile.FieldKind, cableprofile.FieldLengthMm, cableprofile.FieldReserved).
			WithEntity(func(eq *ent.EntityQuery) {
				eq.Select(entity.FieldName, entity.FieldArchived, entity.FieldSoldDate, entity.FieldGarageDispositionKind)
				if q.Sort == cableSortLocation {
					name := func(q *ent.EntityQuery) { q.Select(entity.FieldName) }
					eq.WithLocation(name).WithParent(name)
				}
			}).All(ctx)
		if err != nil {
			return CablePage{}, err
		}
		if len(profiles) == 0 {
			break
		}
		matches, err := loadCableBatch(ctx, r.db, gid, q, profiles)
		if err != nil {
			return CablePage{}, err
		}
		rows = append(rows, matches...)
		if len(profiles) < batch {
			break
		}
		after = profiles[len(profiles)-1].ID
	}
	sortCableRows(rows, q.Sort)
	ranked := false
	if q.RankText != "" && len(rows) > 1 {
		ranked = r.rankCables(ctx, gid, q.RankText, rows)
	}
	start := min(len(rows), q.Offset)
	page := CablePage{Applied: q, Total: len(rows), Items: append([]CableRow{}, rows[start:start+min(q.Limit, len(rows)-start)]...), Ranked: ranked}
	if len(page.Items) > 0 {
		ids := make([]uuid.UUID, len(page.Items))
		for i, row := range page.Items {
			ids[i] = row.Item.ID
		}
		items, err := withEntitySummaryEdges(r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.IDIn(ids...))).All(ctx)
		if err != nil {
			return CablePage{}, err
		}
		summaries := map[uuid.UUID]EntitySummary{}
		for _, item := range items {
			summaries[item.ID] = mapEntitySummary(item)
		}
		// A concurrent delete can invalidate a candidate between the reads.
		page.Items = slices.DeleteFunc(page.Items, func(row CableRow) bool {
			_, ok := summaries[row.Item.ID]
			return !ok
		})
		for i := range page.Items {
			page.Items[i].Item = summaries[page.Items[i].Item.ID]
		}
	}
	return page, nil
}

func (r *EntityRepository) filterProfiles(ctx context.Context, gid uuid.UUID, q CableQuery, qb *ent.CableProfileQuery) error {
	if q.Stock {
		qb.Where(cableprofile.Kind(cables.Spool))
	} else {
		qb.Where(cableprofile.KindNEQ(cables.Spool))
	}
	if q.Kind != "" {
		qb.Where(cableprofile.Kind(q.Kind))
	}
	if q.Construction != "" {
		qb.Where(cableprofile.Construction(q.Construction))
	}
	if q.MinimumMM != nil {
		qb.Where(cableprofile.LengthMmGTE(*q.MinimumMM))
	}
	if q.MaximumMM != nil {
		qb.Where(cableprofile.LengthMmLTE(*q.MaximumMM))
	}
	if !q.IncludeArchived {
		qb.Where(cableprofile.HasEntityWith(entity.Archived(false)))
	}
	if !q.IncludeSold {
		qb.Where(cableprofile.HasEntityWith(entity.SoldDateIsNil(), entity.GarageDispositionKind("")))
	}
	if q.Asset != 0 {
		qb.Where(cableprofile.HasEntityWith(entity.AssetID(q.Asset)))
	}
	if q.Text != "" {
		qb.Where(cableprofile.HasEntityWith(entity.Or(entity.NameContainsFold(q.Text), entity.DescriptionContainsFold(q.Text), entity.ModelNumberContainsFold(q.Text))))
	}
	if q.LocationID != nil {
		if q.Subtree {
			ids, err := r.robustPhysicalDescendants(ctx, gid, []uuid.UUID{*q.LocationID})
			if err != nil {
				return err
			}
			qb.Where(cableprofile.EntityIDIn(ids...))
		} else {
			qb.Where(cableprofile.HasEntityWith(entity.Or(entity.HasLocationWith(entity.ID(*q.LocationID)), entity.And(entity.Not(entity.HasLocation()), entity.HasParentWith(entity.ID(*q.LocationID))))))
		}
	}
	for _, req := range q.Requirements {
		if q.IncludeUnknown || req.Comparator == cables.Unknown {
			continue
		}
		qb.Where(func(s *sql.Selector) {
			a := sql.Table(cableassertion.Table)
			pred := sql.And(sql.ColumnsEQ(a.C(cableassertion.FieldProfileID), s.C(cableprofile.FieldID)), sql.EQ(a.C(cableassertion.FieldGroupID), gid), sql.EQ(a.C(cableassertion.FieldPropertyKey), req.Property), sql.EQ(a.C(cableassertion.FieldIsCurrent), true))
			if req.NumberValue != nil && req.Comparator == "gte" {
				pred = sql.And(pred, sql.GTE(a.C(cableassertion.FieldNumberValue), *req.NumberValue))
			}
			s.Where(sql.Exists(sql.Select(a.C(cableassertion.FieldID)).From(a).Where(pred)))
		})
	}
	return nil
}

func (r *EntityRepository) rankCables(ctx context.Context, gid uuid.UUID, text string, rows []CableRow) bool {
	r = r.scopedSearch(ctx, gid)
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok || !engine.Experimental() {
		return false
	}
	return rankCableRows(ctx, rows, func(timed context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		_, order, err := engine.RankEligible(timed, gid, text, ids)
		return order, err
	})
}

func rankCableRows(ctx context.Context, rows []CableRow, rank func(context.Context, []uuid.UUID) ([]uuid.UUID, error)) bool {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.Item.ID
	}
	timed, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	order, err := rank(timed, ids)
	if err != nil || timed.Err() != nil || len(order) == 0 {
		return false
	}
	ranks := map[uuid.UUID]int{}
	for i, id := range order {
		if ranks[id] == 0 {
			ranks[id] = len(order) - i
		}
	}
	if !slices.ContainsFunc(ids, func(id uuid.UUID) bool { return ranks[id] > 0 }) {
		return false
	}
	slices.SortStableFunc(rows, func(a, b CableRow) int { return cmp.Compare(ranks[b.Item.ID], ranks[a.Item.ID]) })
	return true
}

func sortCableRows(rows []CableRow, by string) {
	location := func(row CableRow) string {
		if row.Item.Location != nil && row.Item.Location.Name != "" {
			return row.Item.Location.Name
		}
		if row.Item.Parent != nil {
			return row.Item.Parent.Name
		}
		return ""
	}
	length := func(row *CableRow) int64 {
		if row.LengthMM != nil {
			return *row.LengthMM
		}
		return 1 << 62
	}
	date := func(row *CableRow) time.Time {
		if row.LastTest != nil {
			return *row.LastTest
		}
		return time.Time{}
	}
	// Names and places sort naturally, so that "Cable 2" comes before "Cable 10".
	type keyed struct {
		index       int
		name, place nameKey
	}
	list := make([]keyed, len(rows))
	for i, row := range rows {
		list[i] = keyed{index: i, name: newNameKey(row.Item.Name, row.Item.ID)}
		if by == cableSortLocation {
			list[i].place = newNameKey(location(row), uuid.Nil)
		}
	}
	slices.SortFunc(list, func(x, y keyed) int {
		a, b := &rows[x.index], &rows[y.index]
		var n int
		switch by {
		case "length":
			n = cmp.Compare(length(a), length(b))
		case "recent":
			n = date(b).Compare(date(a))
		case "rate":
			n = cmp.Compare(b.rate, a.rate)
		case cableSortLocation:
			n = x.place.compare(y.place)
		}
		return cmp.Or(n, x.name.compare(y.name))
	})
	// Apply the sorted index permutation in place, moving each row once.
	for i := range list {
		if list[i].index == i {
			continue
		}
		row := rows[i]
		current := i
		for list[current].index != i {
			next := list[current].index
			rows[current] = rows[next]
			list[current].index = current
			current = next
		}
		rows[current] = row
		list[current].index = current
	}
}

type cableCandidate struct {
	profile cables.Profile
	row     CableRow
	configs int
	blocked []cables.Configuration
}

func cableCandidateSummary(e *ent.Entity) EntitySummary {
	item := EntitySummary{ID: e.ID, Name: e.Name, Archived: e.Archived}
	if e.Edges.Location != nil {
		item.Location = &EntitySummary{Name: e.Edges.Location.Name}
	}
	if e.Edges.Parent != nil {
		item.Parent = &EntitySummary{Name: e.Edges.Parent.Name}
	}
	return item
}

func loadCableBatch(ctx context.Context, db *ent.Client, gid uuid.UUID, q CableQuery, profiles []*ent.CableProfile) ([]CableRow, error) {
	ids := make([]uuid.UUID, 0, len(profiles))
	items := make([]uuid.UUID, 0, len(profiles))
	candidates := map[uuid.UUID]*cableCandidate{}
	for _, p := range profiles {
		if p.Edges.Entity == nil {
			continue
		}
		ids = append(ids, p.ID)
		items = append(items, p.EntityID)
		e := p.Edges.Entity
		candidates[p.ID] = &cableCandidate{profile: cables.Profile{Kind: p.Kind, Endpoints: []cables.Endpoint{}}, row: CableRow{Item: cableCandidateSummary(e), LengthMM: p.LengthMm, Kind: p.Kind, Reserved: p.Reserved, Sold: !e.SoldDate.IsZero() || e.GarageDispositionKind != "", Evidence: []CableResult{}}}
	}
	if err := loadSearchPaths(ctx, db, gid, ids, candidates); err != nil {
		return nil, err
	}
	if err := loadSearchConfigurations(ctx, db, gid, ids, candidates); err != nil {
		return nil, err
	}
	if q.Stock {
		stock, err := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolIDIn(items...)).Order(ent.Asc(cablestockmovement.FieldSequenceNo)).All(ctx)
		if err != nil {
			return nil, err
		}
		remaining := map[uuid.UUID]*int64{}
		for _, s := range stock {
			if s.SpoolID != nil {
				remaining[*s.SpoolID] = s.RemainingMm
			}
		}
		for _, c := range candidates {
			c.row.RemainingMM = remaining[c.row.Item.ID]
		}
	}
	results, err := readCableResults(ctx, db, gid, ids)
	if err != nil {
		return nil, err
	}
	rows := []CableRow{}
	for _, id := range ids {
		c := candidates[id]
		if c.matches(q, results[id]) {
			rows = append(rows, c.row)
		}
	}
	return rows, nil
}

func (c *cableCandidate) matches(q CableQuery, results []CableResult) bool {
	row := &c.row
	if q.RemainingMM != nil && (row.RemainingMM == nil || *row.RemainingMM < *q.RemainingMM) {
		return false
	}
	if q.Availability == "installed" && !row.Installed || q.Availability == "available" && (row.Installed || row.Reserved || row.Item.Archived || row.Sold) {
		return false
	}
	if c.configs > 0 && len(c.profile.Configurations) == 0 && (q.Availability == "available" || len(q.Requirements) > 0) {
		return false
	}
	var facts []cables.Fact
	for _, r := range results {
		if !r.Current {
			continue
		}
		if len(q.Requirements) != 0 {
			facts = append(facts, cables.Fact{Reading: r.Reading, Assessment: r.Assessment})
		}
		if _, ok := cables.MethodProperties[r.Source]; ok && r.Outcome != "not_attempted" && row.LastTest == nil {
			row.LastTest = &r.ObservedAt
		}
		if r.Verified && r.Unit == "bit/s" && r.NumberValue != nil {
			row.rate = max(row.rate, *r.NumberValue)
		}
		// Keep raw tester payloads and operator details out of library responses.
		r.RawText, r.Operator, r.Setup, r.Notes, r.Citation = "", "", "", "", ""
		r.AttachmentID = nil
		row.Evidence = append(row.Evidence, r)
	}
	row.Endpoints = c.profile.Endpoints
	return c.matchConfiguration(q, facts)
}

func (c *cableCandidate) matchConfiguration(q CableQuery, facts []cables.Fact) bool {
	row := &c.row
	profile := c.profile
	// Inventory searches retain the topology even when a required tip is unavailable.
	if q.RequireTip {
		profile.Configurations = slices.DeleteFunc(slices.Clone(profile.Configurations), func(cfg cables.Configuration) bool { return len(cfg.Tips) == 0 })
		if len(profile.Configurations) == 0 {
			return false
		}
	} else if q.Availability != "available" && len(q.Requirements) == 0 && len(c.blocked) > 0 {
		profile.Configurations = slices.Concat(profile.Configurations, c.blocked)
	}
	match, ok := q.MatchProfile(profile, facts)
	row.Match = match
	if ok && match.ConfigurationID != nil {
		for _, cfg := range profile.Configurations {
			if cfg.ID == *match.ConfigurationID {
				row.Configuration = &cfg
				row.TipUnavailable = slices.ContainsFunc(c.blocked, func(b cables.Configuration) bool { return b.ID == cfg.ID })
				break
			}
		}
	}
	return ok
}

func loadSearchPaths(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, candidates map[uuid.UUID]*cableCandidate) error {
	ends, err := db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.ProfileIDIn(ids...)).Order(ent.Asc(cableendpoint.FieldOrdinal)).All(ctx)
	if err != nil {
		return err
	}
	byEnd := map[uuid.UUID]*cableCandidate{}
	for _, e := range ends {
		c := candidates[e.ProfileID]
		byEnd[e.ID] = c
		c.profile.Endpoints = append(c.profile.Endpoints, cables.Endpoint{ID: e.ID, Connector: e.ConnectorKey, Termination: e.Termination, Label: e.Label, Role: e.Role, Subtype: e.Subtype, HostID: e.HostID})
	}
	links, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil(), cablelink.HasEndpointWith(cableendpoint.ProfileIDIn(ids...))).All(ctx)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.EndpointID != nil && byEnd[*l.EndpointID] != nil {
			byEnd[*l.EndpointID].row.Installed = true
		}
	}
	paths, err := db.CablePath.Query().Where(cablepath.GroupID(gid), cablepath.ProfileIDIn(ids...)).Order(ent.Asc(cablepath.FieldID)).All(ctx)
	if err != nil || len(paths) == 0 {
		return err
	}
	channels, err := db.CableChannel.Query().Where(cablechannel.GroupID(gid), cablechannel.HasPathWith(cablepath.ProfileIDIn(ids...))).All(ctx)
	if err != nil {
		return err
	}
	byPath := map[uuid.UUID][]cables.Channel{}
	for _, ch := range channels {
		byPath[ch.PathID] = append(byPath[ch.PathID], cables.Channel{ID: &ch.ID, Signal: ch.Signal, InputRole: ch.InputRole, OutputRole: ch.OutputRole, Mapping: ch.Mapping})
	}
	for _, p := range paths {
		c := candidates[p.ProfileID]
		path := cables.Path{ID: p.ID, From: p.FromID, To: p.ToID, LengthMM: p.LengthMm, Mapping: p.Mapping, ConfigurationID: p.ConfigurationID, Direction: p.Direction, Kind: p.Kind, Channels: byPath[p.ID]}
		if err := json.Unmarshal([]byte(p.Protocols), &path.Protocols); err != nil {
			return err
		}
		c.profile.Paths = append(c.profile.Paths, path)
	}
	return nil
}

func loadSearchConfigurations(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, candidates map[uuid.UUID]*cableCandidate) error {
	occupied, err := installedTips(ctx, db, gid)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if _, ok := occupied[candidate.row.Item.ID]; ok {
			candidate.row.Installed = true
		}
	}
	configs, err := db.CableConfiguration.Query().Where(cableconfiguration.GroupID(gid), cableconfiguration.ProfileIDIn(ids...)).Order(ent.Asc(cableconfiguration.FieldID)).All(ctx)
	if err != nil || len(configs) == 0 {
		return err
	}
	tips, err := db.CableTip.Query().Where(cabletip.GroupID(gid), cabletip.HasConfigurationWith(cableconfiguration.ProfileIDIn(ids...))).WithTip(func(q *ent.EntityQuery) { q.Where(entity.HasGroupWith(group.ID(gid))).WithCableProfile() }).All(ctx)
	if err != nil {
		return err
	}
	linked, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil()).WithEndpoint().All(ctx)
	if err != nil {
		return err
	}
	installed := map[uuid.UUID]bool{}
	for _, link := range linked {
		if e := link.Edges.Endpoint; e != nil {
			installed[e.ProfileID] = true
		}
	}
	blocked := map[uuid.UUID]bool{}
	components := map[uuid.UUID][]cables.Tip{}
	for _, t := range tips {
		e := t.Edges.Tip
		if e != nil {
			components[t.ConfigurationID] = append(components[t.ConfigurationID], cables.Tip{ItemID: t.TipID, InterfaceID: t.InterfaceID, Snapshot: e.Name})
			if owner, ok := occupied[e.ID]; ok && owner != t.ConfigurationID {
				blocked[t.ConfigurationID] = true
			}
		}
		if e == nil || e.Archived || !e.SoldDate.IsZero() || e.GarageDispositionKind != "" || e.Quantity != 1 || e.Edges.CableProfile != nil && (e.Edges.CableProfile.Reserved || installed[e.Edges.CableProfile.ID]) {
			blocked[t.ConfigurationID] = true
		}
	}
	for _, config := range configs {
		c := candidates[config.ProfileID]
		c.configs++
		cfg := cables.Configuration{ID: config.ID, Label: config.Label, Tips: components[config.ID]}
		if blocked[config.ID] {
			c.blocked = append(c.blocked, cfg)
		} else {
			c.profile.Configurations = append(c.profile.Configurations, cfg)
		}
	}
	return nil
}

type CableCounts struct {
	Profiles       int `json:"profiles"`
	Candidates     int `json:"candidates"`
	Untested       int `json:"untested"`
	Installed      int `json:"installed"`
	RecentFailures int `json:"recentFailures"`
}

func (r *EntityRepository) CableCounts(ctx context.Context, gid uuid.UUID) (CableCounts, error) {
	var counts CableCounts
	if err := cableEnabled(ctx, r.db, gid, false); err != nil {
		return counts, err
	}
	profiles := r.db.CableProfile.Query().Where(cableprofile.GroupID(gid))
	var err error
	counts.Profiles, err = profiles.Clone().Count(ctx)
	if err != nil {
		return counts, err
	}
	counts.Candidates, err = r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.Not(entity.HasCableProfile()), entity.Not(entity.HasVehicleProfile()), entity.Archived(false), entity.SoldDateIsNil(), entity.Quantity(1), entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Or(entity.NameContainsFold("cable"), entity.NameContainsFold("cord"), entity.NameContainsFold("adapter"), entity.HasTagWith(tag.NameEqualFold("Cables & Power")))).Count(ctx)
	if err != nil {
		return counts, err
	}
	counts.Installed, err = r.db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil()).QueryEndpoint().QueryProfile().Where(cableprofile.GroupID(gid)).Unique(true).Count(ctx)
	if err != nil {
		return counts, err
	}
	current := r.db.CableAssertion.Query().Where(cableassertion.GroupID(gid), cableassertion.IsCurrent(true))
	tested, err := current.Clone().Where(cableassertion.HasEvidenceWith(cableevidence.RunIDNotNil(), cableevidence.OutcomeNEQ("not_attempted"))).Select(cableassertion.FieldProfileID).Strings(ctx)
	if err != nil {
		return counts, err
	}
	seen := map[string]bool{}
	for _, id := range tested {
		seen[id] = true
	}
	counts.Untested = max(0, counts.Profiles-len(seen))
	counts.RecentFailures, err = current.Where(cableassertion.ObservedAtGTE(time.Now().AddDate(0, 0, -30)), cableassertion.HasEvidenceWith(cableevidence.OutcomeIn("fail", "error"))).Count(ctx)
	return counts, err
}
func (q CableQuery) valid(c cables.Catalog) bool {
	if q.Stock && q.RequireTip {
		return false
	}
	if q.Limit < 1 || q.Limit > 100 || q.Offset < 0 || len(q.Requirements) > 32 || len(q.Signals) > 128 || len(q.Text) > 512 || len(q.RankText) > 512 || q.RemainingMM != nil && !q.Stock || !slices.Contains([]string{"", "installed", "available"}, q.Availability) || !slices.Contains([]string{"", "name", "length", cableSortLocation, "recent", "rate"}, q.Sort) {
		return false
	}
	for _, req := range q.Requirements {
		if !req.Valid(c) {
			return false
		}
	}
	return true
}

func installedTips(ctx context.Context, db *ent.Client, gid uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	links, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil(), cablelink.ConfigurationIDNotNil()).Select(cablelink.FieldConfigurationID).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(links))
	for _, l := range links {
		if l.ConfigurationID != nil {
			ids = append(ids, *l.ConfigurationID)
		}
	}
	tips, err := db.CableTip.Query().Where(cabletip.GroupID(gid), cabletip.ConfigurationIDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]uuid.UUID{}
	for _, tip := range tips {
		if tip.TipID != nil {
			out[*tip.TipID] = tip.ConfigurationID
		}
	}
	return out, nil
}
