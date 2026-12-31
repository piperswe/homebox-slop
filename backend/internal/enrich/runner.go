package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/types"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const lease = 2 * time.Minute

// Deps supplies the shared repositories and published AI runtime.
type Deps struct {
	GarageEmergencyStop bool
	// Listing providers are installed by the application, never by collection settings.
	Listings   map[string]func(ListingConfig) sources.ListingSource
	Currencies *currencies.CurrencyRegistry
	Repos      *repo.AllRepos
	Runtime    *ai.Runtime
	Models     Models
	Writer     *Writer
	Barcode    config.BarcodeAPIConf
	Now        func() time.Time
}

// Runner schedules claims, with collection parallelism enforced at claim time.
type Runner struct {
	d      Deps
	tokens sources.TokenCache
}

// NewRunner constructs a worker pool without starting any goroutines.
func NewRunner(d Deps) *Runner {
	if d.Models == nil {
		d.Models = NewModels(d.Runtime)
	}
	if d.Writer == nil {
		d.Writer = NewWriter(d.Repos, WriterOptions{Currencies: d.Currencies, GarageEmergencyStop: d.GarageEmergencyStop})
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Runner{d: d}
}

// Run polls once per pool, then fills free slots until no batch is eligible.
func (r *Runner) Run(ctx context.Context) {
	cleanStaging(stagingRoot(), r.d.Now())
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, repo.EnrichMaxParallelism)
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		c, ok, err := r.d.Repos.Enrich.ClaimRun(ctx, r.d.Now(), lease)
		if err != nil || !ok {
			<-slots
			if err != nil && ctx.Err() == nil {
				log.Error().Err(err).Msg("claim enrichment run")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := r.Execute(ctx, c); err != nil && ctx.Err() == nil && !errors.Is(err, repo.ErrLeaseLost) && !errors.Is(err, repo.ErrEnrichAccessRevoked) {
				log.Error().Err(err).Str("run", c.Run.ID.String()).Msg("execute enrichment run")
			}
		})
	}
}

// Execute renews a claim until its last fenced write. Expired claims are
// recovered by the reaper, including interruptions during server shutdown.
func (r *Runner) Execute(parent context.Context, c repo.EnrichClaim) error {
	// Queue behind the shared AI rate and concurrency limits. Interactive
	// admission would fail a stage as soon as a fast batch exhausted the burst.
	if r.d.Runtime != nil {
		parent = r.d.Runtime.Limits().Context(parent, true)
	}
	ctx, cancel := context.WithCancelCause(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(lease / 4)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := r.d.Repos.Enrich.RenewRun(ctx, c.Run.GroupID, c.Run.ID, c.Token, r.d.Now().Add(lease)); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	scope := repo.CableNone
	if c.Batch.Initiator.CableAccess {
		scope = repo.CableWrite
	}
	err := r.execute(repo.WithCableActor(ctx, c.Batch.CreatedBy, scope), c)
	cancel(nil)
	<-done
	if errors.Is(err, context.Canceled) {
		return context.Cause(ctx)
	}
	if err != nil && parent.Err() == nil {
		if run, e := r.d.Repos.Enrich.Run(parent, c.Run.GroupID, c.Run.ID); e == nil && run.State == "removed" {
			return nil
		}
	}
	return err
}

func stageList(names []string) []Stage {
	out := make([]Stage, len(names))
	for i, name := range names {
		out[i] = Stage(name)
	}
	return out
}

func (r *Runner) execute(ctx context.Context, c repo.EnrichClaim) error {
	store := r.d.Repos.Enrich
	gid, id := c.Run.GroupID, c.Run.ID
	for {
		run, err := store.Run(ctx, gid, id)
		if err != nil {
			return err
		}
		if run.EntityID == nil {
			return nil
		}
		if run.State != "running" {
			return repo.ErrLeaseLost
		}
		states := map[Stage]State{}
		end := "done"
		for _, s := range run.Stages {
			states[Stage(s.Stage)] = State(s.State)
			if State(s.State) == StateRetry {
				end = "failed"
			}
		}
		if spec.Settled(states) || run.RequeuePending {
			return store.ReleaseRun(ctx, gid, id, c.Token, end)
		}
		settings, err := store.Settings(ctx, gid)
		if err != nil {
			return err
		}
		var identity *Identity
		if len(run.Identity) > 0 {
			if err := json.Unmarshal(run.Identity, &identity); err != nil {
				return err
			}
		}
		disabled := stageList(settings.DisabledStages)
		for _, s := range spec.Stages() {
			if _, ok := Lookup(s); !ok {
				disabled = append(disabled, s)
			}
		}
		ready, blocked := Next(states, identity, disabled, stageList(c.Batch.Stages))
		if len(blocked) > 0 {
			err = store.Apply(ctx, gid, id, c.Token, func(w *repo.EnrichWrite) error {
				for stage, why := range blocked {
					state := StateBlocked
					if why == "stage_off" || why == "not_selected" {
						state = StateNotApplicable
					}
					if err := w.SaveStage(string(stage), repo.EnrichStageUpdate{State: string(state), Reason: why}); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		if len(ready) == 0 {
			if len(blocked) > 0 {
				continue
			}
			return errors.New("enrichment graph has no runnable stage")
		}
		c.Run = run
		err = r.dispatch(ctx, c, ready, settings, identity)
		if reason := PauseReason(err); reason != "" {
			return store.PauseClaim(ctx, c, reason)
		}
		if err != nil {
			return err
		}
	}
}

type evaluation struct {
	model  Model
	def    Definition
	rc     *RunContext
	in     Inputs
	result Result
	memory *repo.EnrichMemory
	err    error
}

// Only this loop applies results to the item. Drain all workers on a failed
// fence before returning the slot to the pool.
func (r *Runner) dispatch(ctx context.Context, c repo.EnrichClaim, ready []Stage, settings repo.EnrichSettings, id *Identity) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(map[Stage]chan evaluation, len(ready))
	for _, s := range ready {
		ch := make(chan evaluation, 1)
		results[s] = ch
		go func() {
			d, _ := Lookup(s)
			e := evaluation{def: d}
			e.err = r.evaluate(ctx, c, &e, settings, id)
			ch <- e
		}()
	}
	var first error
	for _, stage := range spec.Stages() {
		ch, ok := results[stage]
		if !ok {
			continue
		}
		e := <-ch
		defer e.rc.closeStager()
		if first != nil {
			continue
		}
		err := e.err
		if err == nil {
			switch {
			case e.memory != nil:
				err = r.restore(ctx, e)
			case e.rc.AttemptID == uuid.Nil:
				err = r.d.Repos.Enrich.SaveStage(ctx, c.Run.GroupID, c.Run.ID, c.Token, string(e.def.Stage), repo.EnrichStageUpdate{State: string(e.result.State), Reason: e.result.Reason})
			default:
				_, err = r.d.Writer.Apply(ctx, e.rc, e.def, e.in, e.result)
			}
		}
		if err != nil && !errors.Is(err, ErrStaleInput) {
			first = err
			cancel()
		}
	}
	return first
}

func (r *Runner) restore(ctx context.Context, e evaluation) error {
	rc, m := e.rc, e.memory
	stale := false
	apply := rc.Repos.Enrich.Apply
	if e.def.Stage == StageCable || e.def.Stage == StageGarage {
		apply = rc.Repos.Enrich.ApplyFiles
	}
	if e.def.Stage == StageValue {
		apply = rc.Repos.Enrich.ApplyValue
	}
	err := apply(ctx, rc.GroupID, rc.RunID, rc.Token, func(w *repo.EnrichWrite) error {
		// The memory matched the item as it was read. A member may have
		// edited it since, so compare again under the lock, as Apply does.
		item, err := w.Item()
		if err != nil {
			return err
		}
		stale, err = r.nativeStale(w, e, item)
		if err != nil {
			return err
		}
		if e.def.Stage == StagePurchase && rc.Model != nil && rc.Model.Allows(receiptClass) {
			rev, currency, err := w.ReceiptContext()
			if err != nil {
				return err
			}
			stale = rev != e.in.ReceiptRevision || !bytes.Equal(e.in.Values[purchasePrivate], purchasePrivateInputs(item, currency, r.d.Writer.registry))
		}
		if fileStage(e.def) {
			items, err := w.Attachments()
			if err != nil {
				return err
			}
			settings, err := w.Settings()
			if err != nil {
				return err
			}
			_, private := FileInputs(e.def, items, settings)
			stale = stale || !bytes.Equal(e.in.Values[fileInputKey(e.def)], private)
			if e.def.Stage == StageWarranty {
				now := warrantySnapshot(item)
				if rc.DryRun {
					run, err := w.Run()
					if err != nil {
						return err
					}
					now, err = now.simulated(run)
					if err != nil {
						return err
					}
				}
				stale = stale || rc.warranty != now
			}
		}
		if stale || inputsChanged(item, e.in, nil) {
			stale = true
			return w.SaveStage(m.Stage, repo.EnrichStageUpdate{State: string(StateQueued), Reason: "inputs_changed"})
		}
		if e.def.Stage == StageIdentify && e.result.Identity != nil {
			if err := w.SaveIdentity(writerJSON(e.result.Identity)); err != nil {
				return err
			}
		}
		var decision json.RawMessage
		if fileStage(e.def) {
			decision = writerJSON(Decision{Simulated: rc.DryRun, Platforms: e.result.Platforms, Recalls: e.result.Recalls})
		}
		return w.SaveStage(m.Stage, repo.EnrichStageUpdate{Decision: decision, State: m.State, Reason: m.Reason + " (Skipped: unchanged since the last run)", Result: m.Output, Fingerprint: m.Fingerprint, Applied: true})
	})
	if err == nil && stale {
		return ErrStaleInput
	}
	return err
}

func (r *Runner) prepare(ctx context.Context, c repo.EnrichClaim, e *evaluation, settings repo.EnrichSettings, id *Identity) (repo.EnrichMemory, error) {
	rc := &RunContext{Currencies: r.d.Currencies, Runtime: r.d.Runtime, Caller: c.Batch.Initiator, GroupID: c.Run.GroupID, BatchID: c.Batch.ID, RunID: c.Run.ID, EntityID: *c.Run.EntityID, Token: c.Token, Identity: id, Settings: settings, Repos: r.d.Repos, Retrieved: &Retrieved{}, DryRun: c.Batch.DryRun}
	rc.filePolicy = settings.ProductPolicy(string(e.def.Stage))
	rc.Actor = repo.Actor{Kind: repo.ActorEnrichment, Origin: repo.OriginEnrichment, UserID: rc.Caller.UserID, Label: "Enrichment", RunID: rc.RunID}
	e.rc = rc
	var empty repo.EnrichMemory
	// Apply checks both membership and the durable credential under lock.
	err := rc.Repos.Enrich.Apply(ctx, rc.GroupID, rc.RunID, rc.Token, func(*repo.EnrichWrite) error { return nil })
	if err != nil {
		return empty, err
	}
	item, err := rc.Repos.Entities.GetOneByGroup(ctx, rc.GroupID, rc.EntityID)
	if err != nil {
		return empty, err
	}
	vehicle, err := rc.Repos.Garage.GetVehicle(ctx, rc.GroupID, rc.EntityID, item, garage.Definitions(), true)
	if err != nil {
		return empty, err
	}
	var vin, frame string
	if vehicle.Profile != nil && vehicle.Profile.Identifiers != nil {
		vin, frame = vehicle.Profile.Identifiers.VIN, vehicle.Profile.Identifiers.FrameNumber
	}
	rc.Guard = runGuard(item, vin, frame)
	rc.native.stop = r.d.GarageEmergencyStop
	if e.def.Stage == StageGarage {
		if vehicle.Profile != nil {
			vehicle.Profile.Identifiers = nil
			rc.native.vehicle = vehicle.Profile
		}
	}
	mem, err := rc.Repos.Enrich.Memory(ctx, rc.GroupID, rc.EntityID)
	if err != nil {
		return empty, err
	}
	identify, _ := Lookup(StageIdentify)
	if identify.Restore != nil {
		latest, err := rc.Repos.Enrich.Run(ctx, rc.GroupID, rc.RunID)
		if err != nil {
			return empty, err
		}
		for _, data := range [][]byte{mem[string(StageIdentify)].Secrets, latest.Observations} {
			if err := identify.Restore(rc, data); err != nil {
				return empty, err
			}
		}
	}
	if e.def.Run == nil {
		rc.Model = e.model
		rc.Item, err = Project(item, Projection{Stage: e.def.Stage, Model: rc.Model, Caller: rc.Caller, Vehicle: vehicle.Profile != nil, VehicleGuard: NewGuard("", "", vin, frame, nil, nil), Guard: rc.Guard})
		if err != nil {
			return empty, err
		}
		rc.Research, err = r.research(rc, e.def.Stage, vin)
		if err != nil {
			return empty, err
		}
	}
	if e.def.Stage == StageValue {
		if err = r.prepareValue(ctx, rc, item); err != nil {
			return empty, err
		}
	}
	e.in, err = e.def.Inputs(ctx, rc)
	if e.def.Stage == StageIdentify || e.def.Stage == StageRecord {
		e.in.PrivateDigest = rc.researchDigest(e.def.Stage, vin)
	}
	if err == nil && e.def.Stage == StagePurchase && rc.Model != nil && rc.Model.Allows(receiptClass) {
		var currency string
		e.in.ReceiptRevision, currency, err = rc.Repos.Receipts.ReceiptContext(ctx, rc.GroupID)
		e.in.Values = maps.Clone(e.in.Values)
		e.in.Values[purchasePrivate] = purchasePrivateInputs(item, currency, r.d.Writer.registry)
	}
	if err == nil && e.def.Stage == StageWarranty {
		rc.warranty = warrantySnapshot(item)
		if rc.DryRun {
			run, readErr := rc.Repos.Enrich.Run(ctx, rc.GroupID, rc.RunID)
			if readErr != nil {
				return empty, readErr
			}
			rc.warranty, err = rc.warranty.simulated(run)
		}
		e.in.Values[warrantyKey] = writerJSON(inputDigest(writerJSON(rc.warranty)))
	}
	return mem[string(e.def.Stage)], err
}

func (r *Runner) noValueSource(stage Stage, settings repo.EnrichSettings) bool {
	if stage != StageValue || ValueSourceAvailable(settings) {
		return false
	}
	for name := range r.d.Listings {
		if enabled(&RunContext{Settings: settings}, stage, name) {
			return false
		}
	}
	return true
}

func (r *Runner) evaluate(ctx context.Context, c repo.EnrichClaim, e *evaluation, settings repo.EnrichSettings, id *Identity) error {
	d := e.def
	if r.noValueSource(d.Stage, settings) {
		e.rc = &RunContext{}
		e.result = Result{State: StateNotApplicable, Reason: "No value source is enabled"}
		return nil
	}
	var override string
	if c.Batch.DryRun {
		override = c.Batch.Profiles[string(d.Stage)]
	}
	escalated, changed := false, false
	resolve := func(ctx context.Context) (Model, string, error) {
		return r.d.Models.For(ctx, c.Run.GroupID, c.Batch.CreatedBy, d.Feature, override, escalated)
	}
	var last Result
	for {
		var profile string
		var lookupErr error
		if d.Run == nil {
			e.model, profile, lookupErr = resolve(ctx)
		}
		if escalated && errors.Is(lookupErr, ErrNoModel) {
			e.result = last
			return nil
		}
		prev := e.rc
		prev.closeStager()
		mem, err := r.prepare(ctx, c, e, settings, id)
		e.rc.carryDownloads(prev)
		e.rc.carryVIN(prev)
		if err != nil {
			return e.failure(ctx, err)
		}
		rc := e.rc
		if lookupErr != nil {
			switch {
			case errors.Is(lookupErr, errStageOff):
				e.result = Result{State: StateNotApplicable, Reason: "stage_off"}
			case errors.Is(lookupErr, ErrNoModel):
				e.result = Result{State: StateNotApplicable, Reason: "No model is assigned to this stage"}
			default:
				return e.failure(ctx, lookupErr)
			}
			return nil
		}
		if blocker := rc.ProfileBlocker(); blocker != nil {
			e.result = *blocker
			return nil
		}
		if purchaseUnavailable(d.Stage, rc.Model) {
			e.result = Result{State: StateNotApplicable, Reason: "Receipts are not enabled for this stage"}
			return nil
		}
		if !escalated && !changed && !c.Batch.Force && override == "" {
			skip, err := e.recall(mem, id, settings, r.d.Now())
			if err != nil || skip {
				return err
			}
			if len(c.Batch.Profiles) == 0 {
				if err := e.reuseFiles(ctx); err != nil {
					return err
				}
			}
		}
		if rc.FromCache != nil {
			profile = ""
		}
		rc.BindingChanged = changed
		rc.ResolveModel = func(ctx context.Context) (Model, error) { m, _, err := resolve(ctx); return m, err }
		rc.AttemptID, err = rc.Repos.Enrich.StartAttempt(ctx, rc.GroupID, rc.RunID, rc.Token, string(d.Stage), profile, escalated, r.d.Now())
		if err != nil {
			return err
		}
		rc.Actor.AttemptID = rc.AttemptID
		conflict, state, err := r.attempt(ctx, e)
		if err != nil {
			return err
		}
		if conflict && !changed {
			changed = true
			continue
		}
		if state != StateUnresolved || escalated || d.Run != nil || rc.FromCache != nil {
			return nil
		}
		last = e.result
		changed = rc.BindingChanged
		escalated = true
	}
}

func (e *evaluation) failure(ctx context.Context, err error) error {
	if PauseReason(err) != "" || errors.Is(err, repo.ErrLeaseLost) || errors.Is(err, repo.ErrEnrichAccessRevoked) || ctx.Err() != nil {
		return err
	}
	result, other := stageFailure(ctx, err)
	if other != nil || e.rc.Guard.Check(result.Reason) != nil {
		result = retry("The stage could not be completed")
	}
	e.result = result
	return nil
}

func (e *evaluation) recall(mem repo.EnrichMemory, id *Identity, settings repo.EnrichSettings, now time.Time) (bool, error) {
	d := e.def
	if d.Run == nil && len(mem.Output) > 0 {
		var previous Result
		if err := json.Unmarshal(mem.Output, &previous); err != nil {
			return false, err
		}
		key := id
		if d.Stage == StageIdentify {
			key = previous.Identity
		}
		fp := Fingerprint(d.Stage, e.in, key, settings.Conventions)
		skip := SkipByMemory(mem, fp, false)
		if d.Skip != nil {
			skip = d.Skip(e.rc, mem, e.in, fp, false, now)
		}
		if skip {
			e.memory = &mem
			e.result = previous
			return true, nil
		}
	}
	return false, nil
}

func (rc *RunContext) closeStager() {
	if rc != nil && rc.Stager != nil {
		if err := rc.Stager.Close(); err != nil {
			log.Warn().Str("run", rc.RunID.String()).Msg("Could not remove enrichment staging directory")
		}
	}
}

// attempt records the settled verdict while preserving the raw proposal
// for the writer's independent check under the storage lock.
func (r *Runner) attempt(ctx context.Context, e *evaluation) (bool, State, error) {
	d, rc := e.def, e.rc
	var err error
	attemptCtx := repo.WithActor(ctx, rc.Actor)
	usage := Usage{CostKnown: true}
	switch {
	case rc.FromCache != nil:
		e.result = Result{State: rc.FromCache.State, Reason: "Reused this collection's earlier research for the same product"}
	case d.Run != nil:
		e.result, err = d.Run(attemptCtx, rc)
	default:
		e.result, _, usage, err = RunStage(attemptCtx, rc.Model, d, rc, e.in)
	}
	if ctx.Err() != nil {
		return false, StateRetry, ctx.Err()
	}
	conflict := errors.Is(err, ai.ErrConflict)
	if err != nil {
		if conflict {
			e.result = retry("The model assignment changed")
		} else if failure := e.failure(ctx, err); failure != nil {
			return false, StateRetry, failure
		}
	}
	if d.Stage == StageValue {
		rc.researchDay = types.DateFromTime(r.d.Now().UTC())
	}
	state, reason := e.result.State, e.result.Reason
	if fileStage(d) {
		items, err := readFiles(ctx, rc, d)
		if err != nil {
			return false, StateRetry, err
		}
		p := PlanFiles(rc, d, e.result, items)
		state, reason = p.State, p.Reason
		rc.settlement = &fileSettlement{state, reason}
	}
	f := repo.EnrichAttemptFinish{State: string(state), Reason: reason, Turns: usage.Turns, Input: usage.Input, Output: usage.Output, CostMicros: usage.CostMicros, CostKnown: usage.CostKnown}
	if err := rc.Repos.Enrich.FinishAttempt(ctx, rc.GroupID, rc.RunID, rc.Token, rc.AttemptID, f, r.d.Now()); err != nil {
		return false, StateRetry, err
	}
	return conflict, state, nil
}

func purchaseUnavailable(stage Stage, m Model) bool {
	return stage == StagePurchase && (m == nil || !m.Allows(receiptClass))
}

func (r *Runner) nativeStale(w *repo.EnrichWrite, e evaluation, item repo.EntityOut) (bool, error) {
	rc, m := e.rc, e.memory
	stale := false
	if e.def.Stage == StageGarage || e.def.Stage == StageCable {
		settings, err := w.Settings()
		if err != nil {
			return false, err
		}
		rc.Settings = settings
		if rc.profileDigest(e.def.Stage) != e.in.PrivateDigest {
			return true, nil
		}
	}
	if e.def.Stage == StageGarage {
		p, err := w.VehicleSnapshot(r.d.GarageEmergencyStop)
		if err != nil {
			return false, err
		}
		return int64(p.Revision) != rc.native.revision || rc.garageTuple(p) != rc.native.tuple, nil
	}
	if e.def.Stage == StageCable {
		d, err := w.CableSnapshot()
		if err != nil {
			return false, err
		}
		stale = d.Revision != rc.native.revision
	}
	if e.def.Stage == StageValue {
		snap, err := r.d.Writer.lockedSnapshot(w, item, rc.DryRun)
		if err != nil {
			return false, err
		}
		current, err := w.Settings()
		if err != nil {
			return false, err
		}
		rc.value = snap
		rc.Settings = current
		stale = snap.digest(current) != e.in.PrivateDigest || !SkipValue(rc, *m, e.in, m.Fingerprint, false, r.d.Now())
	}
	return stale, nil
}
