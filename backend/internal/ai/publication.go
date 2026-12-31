package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// Flow is the complete consent surface for a single recipient and feature.
type Flow struct {
	Feature  string   `json:"feature"`
	Profile  string   `json:"profile"`
	Provider string   `json:"provider"`
	Endpoint string   `json:"endpoint"`
	Model    string   `json:"model"`
	Data     []string `json:"data"`
	Digest   string   `json:"digest"`
	Changed  bool     `json:"changed"`
}

// Impact binds an owner's confirmation to a precise input and options.
type Impact struct {
	Version  int64    `json:"version"`
	Rollback bool     `json:"rollback"`
	Digest   string   `json:"digest"`
	Blocked  []string `json:"blocked"`
	Flows    []Flow   `json:"flows"`
	Rebuild  []string `json:"rebuild"`
	Disabled []string `json:"disabled"`
	Purge    []string `json:"purge"`
	// Changes compares the target with the published revision From. To is the
	// revision a publication would create. RollbackRevision is the revision
	// whose settings a rollback restores.
	Changes          []Change `json:"changes"`
	From             int64    `json:"from"`
	To               int64    `json:"to"`
	RollbackRevision int64    `json:"rollbackRevision"`
	// Restores holds the settings a rollback would publish, so that a review
	// can show each value. It is not part of what the digest confirms twice:
	// the digest already covers these settings.
	Restores *Settings `json:"restores,omitempty"`
}

// Approval includes individual approved flow digests and a separate
// acknowledgement for destructive clearing of restricted derived data.
type Approval struct {
	Version int64    `json:"version"`
	Digest  string   `json:"digest"`
	Approve []string `json:"approve"`
	Clear   bool     `json:"clear"`
}

// FlowID intentionally excludes key rotation, unrelated revisions, limits,
// display names, and whether the selected-tags workflow is available.
func (b Binding) FlowID() string {
	p := b.profile
	p.Name, p.Daily, p.ReviewSelected = " ", 0, false
	fields := slices.Clone(b.data)
	slices.Sort(fields)
	if b.feature == FeatureEnrichDefault {
		return digest([]any{b.scope.Group, b.feature, b.connection.ID, b.target.destination(), p, fields, b.inherits})
	}
	return digest([]any{b.scope.Group, b.feature, b.connection.ID, b.target.destination(), p, fields})
}

func (b Binding) fingerprint() string {
	p := b.profile
	if p.Operation == opEmbed {
		p.Threshold = 0
	}
	p.ID, p.Name, p.Connection, p.BatchSize, p.Daily = "", "", "", 0, 0
	data := slices.Clone(b.data)
	slices.Sort(data)
	return digest([]any{"homebox-vector-v1", b.target.Provider, b.target.Endpoint, b.target.Account, p, data})
}

// permittedData is the data half of ready.
func (b Binding) permittedData() bool {
	r, _ := requirement(b.feature)
	for _, field := range b.data {
		if !slices.Contains(r.Data, field) || !slices.Contains(b.target.Data, field) {
			return false
		}
	}
	return b.validData()
}

func (b Binding) ready(ctx context.Context, q reader) error {
	if !b.permittedData() {
		return ErrPolicy
	}
	if b.target.Source == sourceSecret {
		if _, err := b.runtime.secret(ctx, q, b.scope.Group, b.connection, b.target); err != nil {
			return err
		}
	}
	return b.verifyEvidence(ctx, q)
}

func (rt route) verifyEvidence(ctx context.Context, q reader) error {
	b := Binding{route: rt}
	r, _ := requirement(b.feature)
	enrich := enrichFeature(b.feature)
	if enrich && b.connection.Timeout < EnrichTimeout {
		return ErrConnectionTimeout
	}
	e, err := b.evidence(ctx, q)
	if err != nil {
		return err
	}
	if e.Status != supportedStatus || e.Dimensions != b.profile.Dimensions || enrich && e.Timeout < EnrichTimeout {
		return ErrProbe
	}
	for _, signal := range r.Required {
		if !slices.Contains(e.Signals, signal) {
			return ErrProbe
		}
	}
	vision := b.profile.Vision && (!enrich || slices.Contains(r.Data, FeaturePhotos))
	if vision && !slices.Contains(e.Signals, signalVision) || b.profile.CrossModal && !slices.Contains(e.Signals, opCrossModal) || b.profile.Joint && !slices.Contains(e.Signals, opJoint) {
		return ErrProbe
	}
	return nil
}

func (b Binding) validData() bool {
	switch b.feature {
	case FeatureSearch, FeatureRerank:
		return b.Allows(fieldQuery) && len(b.data) >= 2
	case FeatureTags:
		return b.Allows("name") && b.Allows("paths") && (!b.Allows(FeaturePhotos) || b.profile.Vision)
	case FeatureReceipts:
		return b.Allows(FeatureReceipts) && b.Allows("documents")
	case FeatureReceiptsIndex:
		return b.Allows(FeatureReceipts) && b.Allows(fieldQuery)
	case FeatureInvoice:
		return b.Allows("documents") && b.Allows(FeaturePhotos)
	case FeaturePhotos:
		return b.Allows(FeaturePhotos) && (!b.profile.CrossModal || b.Allows(fieldQuery)) && (!b.profile.Joint || b.Allows("name"))
	case FeatureRegions:
		return b.Allows(FeaturePhotos) && !slices.ContainsFunc(b.contract().requires[opRegions], func(f string) bool { return !b.Allows(f) })
	case FeatureOdometer:
		return b.Allows(FeaturePhotos)
	}
	return enrichFeature(b.feature) && b.validEnrichData(b.feature)
}

// validEnrichData checks the classes against one stage's row, which may be
// narrower than the feature the binding was approved for.
func (b Binding) validEnrichData(feature string) bool {
	r, ok := requirement(feature)
	if !ok || !b.Allows("name") || b.Allows(FeaturePhotos) && !b.profile.Vision {
		return false
	}
	for _, class := range b.data {
		if !slices.Contains(r.Data, class) {
			return false
		}
	}
	return true
}

// blocker words a ready failure for the review. It decides nothing: it only
// tells apart the two causes that ready reports as the same policy error.
// blockers lists everything that keeps this route from being published, so
// that one review shows all of it instead of one cause per attempt.
func (b Binding) blockers(ctx context.Context, q reader) []string {
	var out []string
	add := func(code string) {
		if !slices.Contains(out, code) {
			out = append(out, code)
		}
	}
	if !b.permittedData() {
		add("data")
	}
	if b.target.Source == sourceSecret {
		if _, err := b.runtime.secret(ctx, q, b.scope.Group, b.connection, b.target); err != nil {
			code := failureCode(err)
			if code == "access" {
				code = "key"
			}
			add(code)
		}
	}
	if err := b.verifyEvidence(ctx, q); err != nil {
		add(b.blocker(err))
	}
	return out
}

func (b Binding) blocker(err error) string {
	code := failureCode(err)
	if code != "access" {
		return code
	}
	if !b.permittedData() {
		return "data"
	}
	if b.target.Source == sourceSecret {
		return "key"
	}
	return code
}

// ErrProbe indicates that no valid synthetic evidence covers this route.
var ErrProbe = errors.New("test the current model and credential before applying")

func (rt *Runtime) target(ctx context.Context, q reader, scope Scope, st State, rollback bool) (Settings, error) {
	if !rollback {
		return st.Draft, nil
	}
	if st.PreviousRevision == 0 || st.PreviousUntil <= rt.now().Unix() {
		return Settings{}, problem(ErrConflict, "rollback.unavailable", "")
	}
	s, err := revision(ctx, q, scope.Group, st.PreviousRevision)
	if err != nil {
		return Settings{}, err
	}
	for i, c := range s.Connections {
		current, ok := st.Active.connection(c.ID)
		reason := ""
		switch {
		case !ok:
			reason = "removed"
		// A connection that was switched off matters only if the revision would use it.
		case slices.Contains(st.Disabled, c.ID) && slices.ContainsFunc(s.Profiles, func(p Profile) bool { return p.Connection == c.ID }):
			reason = "disabled"
		case !current.sameDestination(c):
			reason = "changed"
		}
		if reason != "" {
			// The place is the connection's position in the draft, so that
			// the page can name it. The name itself is never sent back.
			path := ""
			if at := slices.IndexFunc(st.Draft.Connections, func(d Connection) bool { return d.ID == c.ID }); at >= 0 {
				path = "connections[" + strconv.Itoa(at) + "]"
			}
			return Settings{}, problem(ErrPolicy, "rollback.connection", path, "revision", strconv.FormatInt(st.PreviousRevision, 10), "reason", reason)
		}
		s.Connections[i].CredentialVersion = current.CredentialVersion
	}
	return s, nil
}

func (rt *Runtime) impact(ctx context.Context, q reader, scope Scope, st State, rollback bool) (Impact, Settings, error) {
	plan := Impact{Version: st.Version, Rollback: rollback, Blocked: []string{}, Flows: []Flow{}, Disabled: []string{}, Rebuild: []string{}, Purge: []string{}, Changes: []Change{}, From: st.ActiveRevision, To: st.Version + 1}
	if rollback {
		plan.RollbackRevision = st.PreviousRevision
	}
	if scope.Actor == uuid.Nil || st.Version == 0 {
		return plan, Settings{}, ErrPolicy
	}
	if st.PendingRevision > 0 {
		plan.Blocked = append(plan.Blocked, "pending_build")
	}
	s, err := rt.target(ctx, q, scope, st, rollback)
	if err != nil {
		return plan, s, err
	}
	if rollback && !rt.warrantyApproved(scope, s, st.PreviousRevision) {
		return plan, s, ErrPolicy
	}
	s.pruneRetiredGrants()
	if err := rt.options.validateProfiles(scope.Group, s); err != nil {
		return plan, s, err
	}
	plan.Changes = changes(st.Active, s)
	s.Reactivate = nil
	s.Approvals = map[string]string{}
	s.Spaces = map[string]Space{}
	for _, c := range s.Connections {
		g, err := rt.options.target(scope.Group, c)
		if err != nil || validateConnection(c, g) != nil {
			return plan, s, ErrPolicy
		}
		if rollback && s.Destinations[c.ID] != g.destination() {
			return plan, s, ErrPolicy
		}
	}
	s.Destinations = map[string]string{}
	for _, c := range s.Connections {
		g, _ := rt.options.target(scope.Group, c)
		s.Destinations[c.ID] = g.destination()
	}
	for _, req := range Requirements() {
		f := req.Feature
		a := s.Assignments[f]
		if !rt.planFeature(&plan, st, s, f) {
			continue
		}
		if !rt.available(f) {
			plan.Blocked = append(plan.Blocked, f+"/driver")
		}
		for _, id := range append([]string{a.Profile}, a.Alternatives...) {
			b, err := rt.binding(scope, s, st.Version, f, id)
			if err != nil {
				return plan, s, at("profiles["+strconv.Itoa(slices.IndexFunc(s.Profiles, func(p Profile) bool { return p.ID == id }))+"]", err)
			}
			for _, code := range b.blockers(ctx, q) {
				plan.Blocked = append(plan.Blocked, f+"/"+id+"/"+code)
			}
			key := f + "/" + id
			flow := b.FlowID()
			s.Approvals[key] = flow
			if slices.Contains(st.Disabled, b.connection.ID) && !slices.Contains(s.Reactivate, b.connection.ID) {
				s.Reactivate = append(s.Reactivate, b.connection.ID)
			}
			plan.Flows = append(plan.Flows, Flow{f, id, b.target.Provider, b.target.Endpoint, b.profile.Model, a.Data, flow, !rt.approved(scope, st, f, id, flow) || slices.Contains(st.Disabled, b.connection.ID)})
			plan.indexChange(b, s, st)
		}
	}
	if s.Assignments[FeatureRegions].Mode == ModeAssigned && (s.Assignments[FeaturePhotos].Mode != ModeAssigned || !slices.Contains(s.Assignments[FeaturePhotos].Data, "crops")) {
		plan.Blocked = append(plan.Blocked, "regions/crops")
	}
	if len(plan.Rebuild) > 0 && rt.index == nil {
		plan.Blocked = append(plan.Blocked, "index/unavailable")
	}
	plan.Digest = digest([]any{scope, plan, s, rt.options, st.ActiveRevision, st.Disabled})
	if rollback {
		restored := s
		plan.Restores = &restored
	}
	return plan, s, nil
}

// Plan performs only local validation, including stored probe evidence.
func (rt *Runtime) Plan(ctx context.Context, scope Scope, version int64, rollback bool) (Impact, error) {
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return Impact{}, err
	}
	if st.Version != version {
		return Impact{}, ErrConflict
	}
	plan, target, err := rt.impact(ctx, rt.db, scope, st, rollback)
	if err == nil && len(plan.Rebuild) > 0 && rt.index != nil {
		tx, beginErr := rt.db.BeginTx(ctx, nil)
		if beginErr != nil {
			return Impact{}, beginErr
		}
		defer func() { _ = tx.Rollback() }()
		if err := rt.index(ctx, tx, scope.Group, target); err != nil {
			plan.Blocked = append(plan.Blocked, "index/headroom")
			plan.Digest = ""
		}
	}
	return plan, err
}

// Apply validates the preview inside the same transaction as the publication,
// audit and durable build intent. No network calls occur in the transaction.
func (rt *Runtime) Apply(ctx context.Context, scope Scope, in Approval, rollback bool) (int64, error) {
	action := "apply"
	if rollback {
		action = "rollback"
	}
	var staged bool
	version, err := rt.edit(ctx, scope, in.Version, action, []string{"revision"}, func(tx *sql.Tx, st *State) error {
		before := *st
		before.Version--
		plan, target, err := rt.impact(ctx, tx, scope, before, rollback)
		if err != nil {
			return err
		}
		if plan.Digest == "" || plan.Digest != in.Digest {
			return ErrConflict
		}
		if len(plan.Blocked) != 0 || len(plan.Purge) > 0 && !in.Clear {
			return ErrPolicy
		}
		for _, flow := range plan.Flows {
			if flow.Changed && !slices.Contains(in.Approve, flow.Digest) {
				return ErrPolicy
			}
		}
		raw, err := json.Marshal(target)
		if err != nil {
			return ErrInvalid
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,$2,$3,$4)", scope.Group, st.Version, rt.now().Unix(), string(raw))
		if err != nil {
			return err
		}
		st.Draft = target
		if len(plan.Rebuild) > 0 {
			if err := rt.index(ctx, tx, scope.Group, target); err != nil {
				return err
			}
			if st.ActiveRevision == 0 && target.Spaces[FeatureSearch].LegacyText {
				if err := rt.seedLegacyText(ctx, tx, scope.Group, target); err != nil {
					return err
				}
			}
			staged = true
			st.PendingRevision = st.Version
			_, err = tx.ExecContext(ctx, "INSERT INTO ai_index_jobs(group_id,revision,request_key,status) VALUES($1,$2,$3,'queued')", scope.Group, st.Version, plan.Digest)
			return err
		}
		if err := rt.purgeRestricted(ctx, tx, scope.Group, *st, target); err != nil {
			return err
		}
		activate(st, target, st.Version, rt.now())
		return nil
	})
	if err == nil && !staged {
		rt.scheduleGroup(ctx, scope.Group)
	}
	return version, err
}

func activate(st *State, target Settings, rev int64, now time.Time) {
	st.PreviousRevision = st.ActiveRevision
	st.PreviousUntil = now.Add(7 * 24 * time.Hour).Unix()
	st.ActiveRevision = rev
	st.PendingRevision = 0
	st.Disabled = slices.DeleteFunc(st.Disabled, func(id string) bool { return slices.Contains(target.Reactivate, id) })
}

// Space is persisted with the approved immutable revision.
type Space struct {
	LegacyText  bool   `json:"legacyText,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Generation  int64  `json:"generation"`
}

// IndexCheck validates headroom before building another generation.
type IndexCheck func(context.Context, *sql.Tx, uuid.UUID, Settings) error

func (plan *Impact) indexChange(b Binding, s Settings, st State) {
	f := b.feature
	a, active := s.Assignments[f], st.Active.Assignments[f]
	if f == FeatureSearch || f == FeaturePhotos || f == FeatureRegions {
		fingerprint := b.fingerprint()
		if f == FeatureRegions {
			fingerprint = digest([]string{fingerprint, s.Spaces[FeaturePhotos].Fingerprint})
		}
		old := st.Active.Spaces[f]
		legacyText := f == FeatureSearch && b.matchesLegacyText()
		if f == FeatureSearch {
			fingerprint = digest([]any{fingerprint, legacyText, b.runtime.deployment.Experimental, b.runtime.deployment.Recommended})
		}
		if old.Fingerprint != fingerprint || plan.Rollback {
			plan.Rebuild = append(plan.Rebuild, f)
			old = Space{Fingerprint: fingerprint, Generation: st.Version + 1, LegacyText: legacyText}
		}
		s.Spaces[f] = old
		for _, field := range active.Data {
			if !slices.Contains(a.Data, field) {
				plan.Purge = append(plan.Purge, f)
				break
			}
		}
	}
}

func (rt *Runtime) planFeature(plan *Impact, st State, s Settings, f string) bool {
	a, active := s.Assignments[f], st.Active.Assignments[f]
	if a.Mode != ModeAssigned {
		if !s.effective(f) && (st.Active.effective(f) || st.ActiveRevision == 0 && rt.hasLegacy(f)) {
			plan.Disabled = append(plan.Disabled, f)
		}
		return false
	}
	if active.Mode != ModeAssigned && (f == FeatureSearch || f == FeaturePhotos) && (rt.hasLegacy(f) || st.ActiveRevision != 0) {
		plan.Purge = append(plan.Purge, f)
	}
	return true
}

// Match the entire vector contract, including the exact input permissions.
// A narrower target must always go through the filtered renderer.
func (b Binding) matchesLegacyText() bool {
	rt := b.runtime
	endpoint, err := b.endpoint()
	if err != nil {
		return false
	}
	for _, r := range rt.deployment.Routes {
		if !r.Available || r.Feature != FeatureSearch || r.Provider != b.target.Provider || r.Model != b.profile.Model || endpoint != rt.legacyEndpoints[FeatureSearch+"/"+r.Model] {
			continue
		}
		// Compare the vector contract without exposing or copying the deployment key.
		req, _ := requirement(FeatureSearch)
		legacy := b
		legacy.profile = Profile{Operation: opEmbed, Model: r.Model, Dimensions: r.Dimensions, OmitDimensions: !r.RequestDimensions, QueryPrefix: r.QueryPrefix}
		legacy.data = rt.legacyData(r, req)
		return b.fingerprint() == legacy.fingerprint()
	}
	return false
}

// Copy eligible generation-zero rows under the publication lock. The normal
// worker still checks each content hash and reconciles edits before cutover.
func (rt *Runtime) seedLegacyText(ctx context.Context, tx *sql.Tx, gid uuid.UUID, s Settings) error {
	p, ok := s.profile(s.Assignments[FeatureSearch].Profile)
	if !ok {
		return ErrInvalid
	}
	c, _ := s.connection(p.Connection)
	g, err := rt.options.target(gid, c)
	if err != nil {
		return err
	}
	model, dims := p.Model, p.Dimensions
	if rt.deployment.Recommended {
		model += ":homebox-rich-v3"
	} else if rt.deployment.Experimental {
		model += ":homebox-exp-v2"
		dims *= 2
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_text_vectors(generation,entity_id,group_id,provider,model,dimensions,content_hash,vector,updated_at)
 SELECT $1,entity_id,group_id,provider,model,dimensions,content_hash,vector,updated_at
 FROM entity_embeddings WHERE group_id=$2 AND generation=0 AND provider=$3 AND model=$4 AND dimensions=$5 AND LENGTH(vector)=4*dimensions`, s.Spaces[FeatureSearch].Generation, gid, g.Provider, model, dims)
	return err
}

// Verify consent against the original grants before comparing effective flows.
func (rt *Runtime) approved(scope Scope, st State, feature, id, flow string) bool {
	prior := st.Active.Approvals[feature+"/"+id]
	if feature != FeatureEnrichWarranty {
		return prior == flow
	}
	b, err := rt.binding(scope, st.Active, st.ActiveRevision, feature, id)
	if err != nil || prior != b.FlowID() {
		return false
	}
	b.data = effectiveGrants(feature, b.data)
	return b.FlowID() == flow
}

// A rollback target still carries the approval of the original publication.
func (rt *Runtime) warrantyApproved(scope Scope, s Settings, rev int64) bool {
	a := s.Assignments[FeatureEnrichWarranty]
	if a.Mode != ModeAssigned {
		return true
	}
	for _, id := range append([]string{a.Profile}, a.Alternatives...) {
		b, err := rt.binding(scope, s, rev, FeatureEnrichWarranty, id)
		if err != nil || s.Approvals[FeatureEnrichWarranty+"/"+id] != b.FlowID() {
			return false
		}
	}
	return true
}
