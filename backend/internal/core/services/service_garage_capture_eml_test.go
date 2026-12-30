package services

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type mailExtractor struct{ pages []docextract.Page }

func (m *mailExtractor) Extract(_ context.Context, _ docextract.Task, pages []docextract.Page) (json.RawMessage, error) {
	m.pages = pages
	return json.RawMessage(`{"fields":[]}`), nil
}

func TestGarageCapture_ReadsEML(t *testing.T) {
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
}
