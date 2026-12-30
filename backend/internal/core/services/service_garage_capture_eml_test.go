package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type mailExtractor struct{ pages []docextract.Page }

func (m *mailExtractor) Extract(_ context.Context, _ docextract.Task, pages []docextract.Page) (json.RawMessage, error) {
	m.pages = pages
	return json.RawMessage(`{"fields":[]}`), nil
}

func TestGarageCapture_ReadsEML(t *testing.T) { garageMail(t) }

func garageMail(t *testing.T) (garageFixture, Context, []byte, []docextract.Page) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx, item := usageFixture(t, f)
	s := f.svc.Garage
	model := config.CaptureModel{Provider: "openrouter", Model: "openai/gpt-4.1-mini", Vision: true}
	fake := &mailExtractor{}
	s.capture.models[config.CaptureInvoice] = []config.CaptureModel{model}
	s.capture.clients[model] = fake
	owner, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Invoice files", Quantity: 1, EntityTypeID: item.EntityType.ID})
	require.NoError(t, err)
	raw, err := os.ReadFile("../docextract/testdata/invoice.eml")
	require.NoError(t, err)
	id := captureAttachmentFixture(t, f, ctx, owner, "invoice.eml", raw)
	record, err := s.SaveGarageDocument(ctx, item.ID, uuid.Nil, repo.GarageDocumentUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "capture-linked-mail"}, GarageDocumentFields: repo.GarageDocumentFields{AttachmentID: id, Title: "Brake invoice", Category: captureInvoiceCategory}}, usageTestNow)
	require.NoError(t, err)
	docs, err := f.repos.Garage.GarageDocuments(ctx, ctx.GID, item.ID, uuid.Nil, "", "", 10, false)
	require.NoError(t, err)
	require.Len(t, docs.Documents, 1)
	require.Equal(t, "invoice.eml", docs.Documents[0].Filename)
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: id, DocumentID: &record.ID, Task: config.CaptureInvoice, Pages: []int{1}})
	require.NoError(t, err)
	require.NotEmpty(t, preview.Token)
	require.Equal(t, []int{1}, preview.TextPages)
	_, err = s.RunCapture(ctx, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, fake.pages, 1)
	require.Contains(t, fake.pages[0].Text, "Brake pads café")
	original, err := f.repos.Attachments.ReadCaptureAttachment(ctx, ctx.GID, item.ID, id, &record.ID, 8<<20)
	require.NoError(t, err)
	require.Equal(t, raw, original.Data)
	return f, ctx, raw, fake.pages
}

func TestAcceptance_SharedParsing(t *testing.T) {
	f, ctx, raw, pages := garageMail(t)
	parsed, err := json.Marshal(receipts.Parsed{Kind: "invoice", Currency: "USD", Lines: []receipts.ParsedLine{{Description: "Brake pads", Quantity: 1, Page: 1}}})
	require.NoError(t, err)
	provider := &aitest.Provider{Sequence: []aitest.Step{{Text: string(parsed), Input: 40, Output: 40}}}
	server := httptest.NewServer(provider)
	defer server.Close()
	target := ai.Target{ID: "reader", Provider: "openai", Endpoint: server.URL + "/v1", Networks: []string{aiLoopbackNetwork}, Features: []string{ai.FeatureReceipts}, Data: []string{"receipts", "documents"}, Source: "keyless", Version: 1, Attempts: 1, Timeout: 15, Concurrency: 1}
	rt := ai.NewRuntime(ai.NewStore(f.client.Sql(), ai.Options{ManualOnly: true, TestTargets: []ai.Target{target}}), embed.NewInferenceLimits(2))
	scope := scopeFor(ctx)
	draft := ai.Settings{
		Connections: []ai.Connection{{ID: "one", Name: "Local", Provider: target.ID, Enabled: true, Attempts: 1, Timeout: 15, Concurrency: 1}},
		Profiles:    []ai.Profile{{ID: "p", Name: "Read", Connection: "one", Model: "reader", Operation: "chat/completions", OutputLimit: 2000, OutputMode: "json_schema"}},
		Assignments: map[string]ai.Assignment{ai.FeatureReceipts: {Mode: ai.ModeAssigned, Profile: "p", Data: target.Data}},
	}
	v, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, v, ai.FeatureReceipts, "p", true)
	require.NoError(t, err)
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	require.Len(t, plan.Flows, 1)
	_, err = rt.Apply(ctx, scope, ai.Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
	require.NoError(t, err)
	h, _, err := f.repos.Receipts.Upload(ctx, ctx.GID, ctx.UID, "invoice.eml", raw)
	require.NoError(t, err)
	service := receipts.NewService(f.repos, rt, currencies.NewCurrencyService([]currencies.Currency{{Code: "USD", Decimals: 2}}))
	worked, err := service.ParseNext(ctx)
	require.NoError(t, err)
	require.True(t, worked)
	h, err = f.repos.Receipts.Get(ctx, ctx.GID, h.ID)
	require.NoError(t, err)
	require.Equal(t, "parsed", h.State)
	var request struct {
		Messages []struct{ Content json.RawMessage }
	}
	require.NoError(t, json.Unmarshal(provider.Body(provider.Count()-1), &request))
	require.Len(t, request.Messages, 2)
	var parts []struct{ Text string }
	require.NoError(t, json.Unmarshal(request.Messages[1].Content, &parts))
	require.Len(t, parts, len(pages))
	for i, page := range pages {
		require.Equal(t, fmt.Sprintf("Source page %d\n%s", page.Number, page.Text), parts[i].Text)
	}
}
