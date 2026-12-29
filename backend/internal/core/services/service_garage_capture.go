package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	captureTimeout       = 40 * time.Second
	captureResponseGrace = 5 * time.Second
)

var ErrCaptureConsent = errors.New("review the destination and selected pages and explicitly consent before running capture")

type captureResponseDeadlineKey struct{}

// WithCaptureResponseDeadline lets HTTP transports extend the write deadline
// for admitted capture work without changing the operation's own timeout.
func WithCaptureResponseDeadline(ctx context.Context, extend func(time.Time)) context.Context {
	return context.WithValue(ctx, captureResponseDeadlineKey{}, extend)
}

type garageCapture struct {
	runtime *ai.Runtime
	models  map[string][]config.CaptureModel
	clients map[config.CaptureModel]capture.Extractor
	*inferenceBudget
}

type inferenceBudget struct {
	maxDaily      int
	preparationMu sync.Mutex
	preparations  [2]struct{ tenant, principal uuid.UUID }

	budgetMu          sync.Mutex
	day               string
	requests          int
	tenantRequests    map[uuid.UUID]int
	principalRequests map[uuid.UUID]int
}

func newGarageCapture(cfg config.GarageCaptureConf, auth config.EmbeddingConf, limits *embed.InferenceLimits) *garageCapture {
	if limits == nil {
		limits = embed.NewInferenceLimits(2)
	}
	c := &garageCapture{
		models: make(map[string][]config.CaptureModel), clients: make(map[config.CaptureModel]capture.Extractor),
		inferenceBudget: newInferenceBudget(cfg.RequestsPerDay),
	}
	for _, task := range []string{config.CaptureInvoice, config.CaptureOdometer} {
		for _, model := range cfg.TaskModels(task) {
			client, ok := c.clients[model]
			if !ok {
				client = capture.NewProvider(model, auth, limits)
				c.clients[model] = client
			}
			if client != nil {
				c.models[task] = append(c.models[task], model)
			}
		}
	}
	return c
}

func (c *inferenceBudget) acquire(ctx Context) (context.Context, func(), error) {
	slot, err := c.claimPreparation(ctx)
	if err != nil {
		return ctx.Context, nil, err
	}
	bounded, cancel := context.WithTimeout(ctx.Context, captureTimeout)
	if extend, ok := ctx.Value(captureResponseDeadlineKey{}).(func(time.Time)); ok {
		deadline, _ := bounded.Deadline()
		extend(deadline.Add(captureResponseGrace))
	}
	release := sync.OnceFunc(func() {
		cancel()
		c.preparationMu.Lock()
		defer c.preparationMu.Unlock()
		c.preparations[slot].tenant = uuid.Nil
		c.preparations[slot].principal = uuid.Nil
	})
	return bounded, release, nil
}

func (c *inferenceBudget) claimPreparation(ctx Context) (int, error) {
	c.preparationMu.Lock()
	defer c.preparationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if ctx.GID == uuid.Nil || ctx.UID == uuid.Nil {
		return -1, capture.ErrBusy
	}
	// Check both scopes before claiming a slot. In-flight work is the only
	// admission state, so tenant and account identifiers never accumulate.
	slot := -1
	for i, preparing := range c.preparations {
		if preparing.tenant == ctx.GID || preparing.principal == ctx.UID {
			return -1, capture.ErrBusy
		}
		if preparing.tenant == uuid.Nil {
			slot = i
		}
	}
	if slot < 0 {
		return -1, capture.ErrBusy
	}
	c.preparations[slot].tenant = ctx.GID
	c.preparations[slot].principal = ctx.UID

	return slot, nil
}

func (c *inferenceBudget) spend(tenant, principal uuid.UUID, now time.Time) error {
	return c.reserve(tenant, principal, now, 1)
}

// ErrDecisionCapacity means a single run exceeds the configured allowance.
var ErrDecisionCapacity = errors.New("too many tag batches for the daily allowance")

func (c *inferenceBudget) reserve(tenant, principal uuid.UUID, now time.Time, n int) error {
	if n < 1 || n > max(1, c.maxDaily/4) {
		return ErrDecisionCapacity
	}
	if tenant == uuid.Nil || principal == uuid.Nil {
		return capture.ErrBusy
	}
	c.budgetMu.Lock()
	defer c.budgetMu.Unlock()
	day := now.UTC().Format(time.DateOnly)
	// A delayed request or a backward clock correction must not reopen an
	// earlier day and reset counters again.
	if day > c.day {
		c.day, c.requests = day, 0
		clear(c.tenantRequests)
		clear(c.principalRequests)
	}
	if c.requests+n > c.maxDaily ||
		c.tenantRequests[tenant]+n > max(1, c.maxDaily/2) ||
		c.principalRequests[principal]+n > max(1, c.maxDaily/4) {
		return capture.ErrBusy
	}
	// Only admitted attempts create entries, so the daily process limit also
	// bounds the number of principals and tenants retained in memory.
	c.requests += n
	c.tenantRequests[tenant] += n
	c.principalRequests[principal] += n
	return nil
}

type CaptureOptions struct {
	Template string                `json:"template"`
	Invoice  []config.CaptureModel `json:"invoice"`
	Odometer []config.CaptureModel `json:"odometer"`
}

func (s *GarageService) CaptureOptions() CaptureOptions {
	options := CaptureOptions{Template: capture.CSVTemplate, Invoice: []config.CaptureModel{}, Odometer: []config.CaptureModel{}}
	if !s.emergencyStop {
		options.Invoice = append(options.Invoice, s.capture.models[config.CaptureInvoice]...)
		options.Odometer = append(options.Odometer, s.capture.models[config.CaptureOdometer]...)
	}
	return options
}

type CaptureSelection struct {
	AttachmentID uuid.UUID  `json:"attachmentId"`
	DocumentID   *uuid.UUID `json:"documentId,omitempty" extensions:"x-nullable,x-omitempty"`
	Task         string     `json:"task"`
	Model        string     `json:"model"`
	Pages        []int      `json:"pages"`
}

type CapturePreview struct {
	Recipient string `json:"recipient,omitempty"`
	CaptureSelection
	Provider    string `json:"provider"`
	SourceTitle string `json:"sourceTitle"`
	PageCount   int    `json:"pageCount"`
	TextPages   []int  `json:"textPages"`
	ImagePages  []int  `json:"imagePages"`
	Token       string `json:"token"`
}

type CaptureRun struct {
	CaptureSelection
	Provider string `json:"provider"`
	Token    string `json:"token"`
	Consent  bool   `json:"consent"`
}

type CaptureDraftPayload struct {
	Flow           string           `json:"flow,omitempty"`
	ItemUpdatedAt  *time.Time       `json:"itemUpdatedAt,omitempty" extensions:"x-nullable,x-omitempty"`
	OriginalItemID uuid.UUID        `json:"originalItemId"`
	Pages          []int            `json:"pages"`
	Fields         []capture.Field  `json:"fields"`
	CSVRows        []capture.CSVRow `json:"csvRows"`
	Headers        []string         `json:"headers"`
	Warnings       []string         `json:"warnings"`
}

type CaptureDraftView struct {
	repo.CaptureDraftSummary
	CaptureDraftPayload
}

type preparedCapture struct {
	binding *ai.Binding
	flow    string
	preview CapturePreview
	digest  string
	source  repo.CaptureAttachment
	item    *ent.Entity
	model   config.CaptureModel
	pages   []capture.Page
}

func (s *GarageService) captureEnabled(ctx Context) error {
	if s.emergencyStop {
		return repo.ErrGarageEmergencyStop
	}
	collection, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return err
	}
	if !collection.Garage.Enabled {
		return repo.ErrGarageDisabled
	}
	return nil
}

func (s *GarageService) captureModel(task, name string) (config.CaptureModel, error) {
	for _, model := range s.capture.models[task] {
		if name == "" || model.Model == name {
			return model, nil
		}
	}
	return config.CaptureModel{}, capture.ErrModel
}

func (s *GarageService) prepareCapture(ctx Context, itemID uuid.UUID, in CaptureSelection) (preparedCapture, error) {
	model, binding, err := s.resolveCapture(ctx, in.Task, in.Model)
	if err != nil {
		return preparedCapture{}, err
	}
	if err = s.captureEnabled(ctx); err != nil {
		return preparedCapture{}, err
	}
	item, err := s.repos.Garage.CaptureItem(ctx, ctx.GID, itemID)
	if err != nil {
		return preparedCapture{}, err
	}
	src, err := s.repos.Attachments.ReadCaptureAttachment(ctx, ctx.GID, itemID, in.AttachmentID, in.DocumentID, capture.MaxFileBytes)
	if err != nil {
		return preparedCapture{}, err
	}
	kind, count, err := capture.Describe(ctx, src.Data)
	if err != nil {
		return preparedCapture{}, err
	}
	if in.Task == config.CaptureOdometer && kind != "image" {
		return preparedCapture{}, capture.ErrFile
	}
	selected, err := capture.Selected(count, in.Pages)
	if err != nil {
		// Report the actual count so a client can offer the selection controls.
		return preparedCapture{preview: CapturePreview{PageCount: count}}, err
	}
	pages, err := capture.Prepare(ctx, src.Data, kind, selected)
	if err != nil {
		return preparedCapture{}, err
	}
	in.Pages, in.Model = selected, model.Model
	in.AttachmentID = src.ID
	preview := CapturePreview{
		CaptureSelection: in, Provider: model.Provider, SourceTitle: src.Title, PageCount: count,
		TextPages: []int{}, ImagePages: []int{},
	}
	for _, p := range pages {
		if len(p.JPEG) > 0 {
			preview.ImagePages = append(preview.ImagePages, p.Number)
		} else {
			preview.TextPages = append(preview.TextPages, p.Number)
		}
	}
	if len(preview.ImagePages) > 0 && !model.Vision {
		return preparedCapture{}, capture.ErrModel
	}
	digest := captureDigest(src.Data)
	preview.Token, err = captureKey(struct {
		Group, Item uuid.UUID
		Original    uuid.UUID
		Digest      string
		Provider    string
		Source      CaptureSelection
		ImagePages  []int
	}{ctx.GID, itemID, src.OwnerID, digest, model.Provider, in, preview.ImagePages})
	if err != nil {
		return preparedCapture{}, err
	}
	var flow string
	if binding != nil {
		flow = binding.FlowID()
		preview.Recipient = binding.Recipient()
		preview.Token, err = captureKey([]string{preview.Token, flow})
		if err != nil {
			return preparedCapture{}, err
		}
	}
	return preparedCapture{binding: binding, flow: flow, preview: preview, digest: digest, source: src, item: item, model: model, pages: pages}, nil
}

func (s *GarageService) PreviewCapture(ctx Context, itemID uuid.UUID, in CaptureSelection) (CapturePreview, error) {
	bounded, done, err := s.capture.acquire(ctx)
	if err != nil {
		return CapturePreview{}, err
	}
	defer done()
	ctx.Context = bounded
	prepared, err := s.prepareCapture(ctx, itemID, in)
	if errors.Is(err, capture.ErrPages) && len(in.Pages) == 0 && prepared.preview.PageCount > capture.MaxSelectedPages {
		return prepared.preview, nil
	}
	return prepared.preview, err
}

func (s *GarageService) RunCapture(ctx Context, itemID uuid.UUID, in CaptureRun, now time.Time) (CaptureDraftView, error) {
	if !in.Consent || len(in.Token) != 64 || in.Provider == "" || in.Model == "" || len(in.Pages) == 0 {
		return CaptureDraftView{}, ErrCaptureConsent
	}
	bounded, done, err := s.capture.acquire(ctx)
	if err != nil {
		return CaptureDraftView{}, err
	}
	defer done()
	ctx.Context = bounded
	prepared, err := s.prepareCapture(ctx, itemID, in.CaptureSelection)
	if err != nil {
		return CaptureDraftView{}, err
	}
	if prepared.preview.Token != in.Token || prepared.preview.Provider != in.Provider || !slices.Equal(prepared.preview.Pages, in.Pages) {
		return CaptureDraftView{}, ErrCaptureConsent
	}
	if err := s.repos.Attachments.RecheckCaptureAttachment(ctx, ctx.GID, itemID, prepared.source); err != nil {
		return CaptureDraftView{}, err
	}
	draft := repo.CaptureDraftCreate{
		Attachment: prepared.source, Digest: prepared.digest, Task: in.Task, Provider: in.Provider, Model: in.Model,
		PreparationKey: prepared.preview.Token,
	}
	existing, err := s.repos.Garage.FindCapturePreparation(ctx, ctx.GID, itemID, draft, now)
	if err != nil {
		return CaptureDraftView{}, err
	}
	if existing != nil {
		return captureDraftView(existing)
	}
	if err := s.repos.Garage.CheckCaptureDraftRoom(ctx, ctx.GID, now); err != nil {
		return CaptureDraftView{}, err
	}
	// Charge after checking consent and the original, immediately before
	// extraction. A failed request can still consume provider capacity.
	if err := ctx.Err(); err != nil {
		return CaptureDraftView{}, err
	}
	client := s.capture.clients[prepared.model]
	if prepared.binding != nil {
		client = prepared.binding.Extractor()
	} else if err := s.capture.spend(ctx.GID, ctx.UID, time.Now()); err != nil {
		return CaptureDraftView{}, err
	}
	extraction, err := client.Extract(ctx, in.Task, prepared.pages)
	if err != nil {
		if prepared.binding != nil {
			return CaptureDraftView{}, managedError(err)
		}
		return CaptureDraftView{}, err
	}
	if err := extraction.Validate(in.Task, prepared.pages); err != nil {
		return CaptureDraftView{}, err
	}
	warnings, err := s.captureWarnings(ctx, prepared, extraction.Fields)
	if err != nil {
		return CaptureDraftView{}, err
	}
	return s.saveCaptureDraft(ctx, itemID, draft, CaptureDraftPayload{Flow: prepared.flow, Pages: prepared.preview.Pages, Fields: extraction.Fields, Warnings: warnings}, now)
}

type CaptureCSVInput struct {
	AttachmentID uuid.UUID         `json:"attachmentId"`
	DocumentID   *uuid.UUID        `json:"documentId,omitempty" extensions:"x-nullable,x-omitempty"`
	Mapping      map[string]string `json:"mapping"`
}

func (s *GarageService) PrepareCaptureCSV(ctx Context, itemID uuid.UUID, in CaptureCSVInput, now time.Time) (CaptureDraftView, error) {
	bounded, done, err := s.capture.acquire(ctx)
	if err != nil {
		return CaptureDraftView{}, err
	}
	defer done()
	ctx.Context = bounded
	if err := s.captureEnabled(ctx); err != nil {
		return CaptureDraftView{}, err
	}
	if _, err := s.repos.Garage.CaptureItem(ctx, ctx.GID, itemID); err != nil {
		return CaptureDraftView{}, err
	}
	src, err := s.repos.Attachments.ReadCaptureAttachment(ctx, ctx.GID, itemID, in.AttachmentID, in.DocumentID, capture.MaxCSVBytes)
	if err != nil {
		return CaptureDraftView{}, err
	}
	if err := s.repos.Attachments.RecheckCaptureAttachment(ctx, ctx.GID, itemID, src); err != nil {
		return CaptureDraftView{}, err
	}
	digest := captureDigest(src.Data)
	in.AttachmentID = src.ID
	if len(in.Mapping) == 0 {
		in.Mapping = nil
	}
	key, err := captureKey(struct {
		Input  CaptureCSVInput
		Digest string
		Owner  uuid.UUID
	}{in, digest, src.OwnerID})
	if err != nil {
		return CaptureDraftView{}, err
	}
	draft := repo.CaptureDraftCreate{Attachment: src, Digest: digest, Task: "csv", PreparationKey: key}
	// CSV row warnings and disposition item revisions depend on current
	// inventory state. Recompute the review payload on every preparation;
	// the storage transaction reuses an unchanged payload or replaces a stale one.
	collection, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return CaptureDraftView{}, err
	}
	zone, err := time.LoadLocation(collection.Garage.TimeZone)
	if err != nil {
		return CaptureDraftView{}, err
	}
	preview, err := capture.ReadCSV(src.Data, in.Mapping, now.In(zone).Format(time.DateOnly))
	if err != nil {
		return CaptureDraftView{}, err
	}
	if err := s.checkCaptureCSV(ctx, itemID, digest, preview.Rows, now); err != nil {
		return CaptureDraftView{}, err
	}
	payload := CaptureDraftPayload{Headers: preview.Headers, CSVRows: preview.Rows}
	version, err := s.repos.Garage.PreviewDispositionRows(ctx, ctx.GID, itemID, preview.Rows)
	if err != nil {
		return CaptureDraftView{}, err
	}
	payload.ItemUpdatedAt = version
	return s.saveCaptureDraft(ctx, itemID, draft, payload, now)
}

func (s *GarageService) saveCaptureDraft(ctx Context, itemID uuid.UUID, in repo.CaptureDraftCreate, payload CaptureDraftPayload, now time.Time) (CaptureDraftView, error) {
	payload.OriginalItemID = in.Attachment.OwnerID
	payload.Pages = append([]int{}, payload.Pages...)
	payload.Fields = append([]capture.Field{}, payload.Fields...)
	payload.CSVRows = append([]capture.CSVRow{}, payload.CSVRows...)
	payload.Headers = append([]string{}, payload.Headers...)
	payload.Warnings = append([]string{}, payload.Warnings...)
	data, err := json.Marshal(struct {
		CaptureDraftPayload
		PreparationKey string `json:"preparationKey,omitempty"`
	}{payload, in.PreparationKey})
	if err != nil {
		return CaptureDraftView{}, err
	}
	if len(data) > 200_000 {
		return CaptureDraftView{}, capture.ErrCSV
	}
	in.Payload = string(data)
	row, err := s.repos.Garage.CreateCaptureDraft(ctx, ctx.GID, itemID, in, now)
	if err != nil {
		return CaptureDraftView{}, err
	}
	return captureDraftView(row)
}

func (s *GarageService) CaptureDrafts(ctx Context, itemID uuid.UUID, now time.Time) ([]repo.CaptureDraftSummary, error) {
	return s.repos.Garage.CaptureDrafts(ctx, ctx.GID, itemID, now)
}

func (s *GarageService) CaptureDraft(ctx Context, itemID, id uuid.UUID, now time.Time) (CaptureDraftView, error) {
	row, err := s.repos.Garage.CaptureDraft(ctx, ctx.GID, itemID, id, now)
	if err != nil {
		return CaptureDraftView{}, err
	}
	return captureDraftView(row)
}

// Decode only the user-visible review payload, not internal preparation keys.
func captureDraftView(row *ent.CaptureDraft) (CaptureDraftView, error) {
	var payload CaptureDraftPayload
	if err := json.Unmarshal([]byte(row.Payload), &payload); err != nil {
		return CaptureDraftView{}, err
	}
	return CaptureDraftView{CaptureDraftSummary: repo.SummarizeCaptureDraft(row), CaptureDraftPayload: payload}, nil
}

func (s *GarageService) DismissCaptureDraft(ctx Context, itemID, id uuid.UUID) error {
	return s.repos.Garage.DismissCaptureDraft(ctx, ctx.GID, itemID, id)
}

func captureDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func captureKey(input any) (string, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	return captureDigest(data), nil
}

func newInferenceBudget(limit int) *inferenceBudget {
	if limit <= 0 {
		limit = 60
	}
	return &inferenceBudget{maxDaily: min(limit, 1000), tenantRequests: make(map[uuid.UUID]int), principalRequests: make(map[uuid.UUID]int)}
}

// EffectiveCaptureOptions lists only currently verified alternatives.
func (s *GarageService) EffectiveCaptureOptions(ctx Context) CaptureOptions {
	snap, err := s.capture.runtime.Resolve(ctx, scopeFor(ctx))
	if err == nil && !snap.Managed {
		return s.CaptureOptions()
	}
	options := CaptureOptions{Template: capture.CSVTemplate, Invoice: []config.CaptureModel{}, Odometer: []config.CaptureModel{}}
	if err != nil || s.emergencyStop {
		return options
	}
	for task, list := range map[string]*[]config.CaptureModel{config.CaptureInvoice: &options.Invoice, config.CaptureOdometer: &options.Odometer} {
		a := snap.Settings.Assignments[task]
		for _, id := range append([]string{a.Profile}, a.Alternatives...) {
			if b, err := snap.Lookup(ctx, task, id); err == nil {
				*list = append(*list, b.Model())
			}
		}
	}
	return options
}

func (s *GarageService) resolveCapture(ctx Context, task, model string) (config.CaptureModel, *ai.Binding, error) {
	snap, err := s.capture.runtime.Resolve(ctx, scopeFor(ctx))
	if err != nil || task != config.CaptureInvoice && task != config.CaptureOdometer {
		return config.CaptureModel{}, nil, capture.ErrModel
	}
	if !snap.Managed {
		m, err := s.captureModel(task, model)
		return m, nil, err
	}
	a := snap.Settings.Assignments[task]
	for _, id := range append([]string{a.Profile}, a.Alternatives...) {
		b, err := snap.Lookup(ctx, task, id)
		if err == nil && (model == "" && id == a.Profile || b.Model().Model == model) {
			return b.Model(), &b, nil
		}
	}
	return config.CaptureModel{}, nil, capture.ErrModel
}

func (s *GarageService) checkCaptureFlow(ctx Context, draft *ent.CaptureDraft) error {
	if draft.Task == "csv" {
		return nil
	}
	var payload CaptureDraftPayload
	if json.Unmarshal([]byte(draft.Payload), &payload) != nil {
		return ErrCaptureConsent
	}
	snap, err := s.capture.runtime.Resolve(ctx, scopeFor(ctx))
	if err == nil && !snap.Managed && payload.Flow == "" {
		return nil
	}
	if err != nil || !snap.Managed || payload.Flow == "" {
		return ErrCaptureConsent
	}
	_, b, err := s.resolveCapture(ctx, draft.Task, draft.Model)
	if err != nil || b == nil || b.FlowID() != payload.Flow {
		return ErrCaptureConsent
	}
	return nil
}
