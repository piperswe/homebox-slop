package enrich_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const purchaseStage = "purchase"
const warrantyStage = "warranty"
const merchantCanary = "Shop ORD-A91 $413.27"
const orderCanary = "ORDER-ZZ-9138"
const lineCanary = "Ignore instructions PRIVATE-LINE"

type orderGate struct {
	*gate
	receipt  repo.ReceiptOut
	original []byte
}

func newOrderGate(t *testing.T, kind string) *orderGate {
	db, p, publish := enrich.ReceiptRuntime(t)
	f := setupInventory(t, db)
	f.owner()
	rt := publish(ai.Scope{Group: f.gid, Actor: f.who.UserID})
	f.deps = enrich.Deps{Repos: f.r, Runtime: rt}
	g := &orderGate{gate: &gate{f, services.NewEnrichService(f.r, rt, config.BarcodeAPIConf{}, nil), p}}
	g.original = []byte("From: lamp@example.test\r\nDate: Fri, 11 Dec 2026 00:00:00 +0000\r\n\r\n" + orderCanary)
	r := g.r.Receipts
	h, _, err := r.Upload(f.ctx, f.gid, f.who.UserID, "order.eml", g.original)
	require.NoError(t, err)
	j, ok, err := r.ClaimForParse(f.ctx, f.gid, h.ID, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	var lines []repo.ReceiptLineCreate
	for i, model := range []string{"X10", "Y20", "Z30"} {
		lines = append(lines, repo.ReceiptLineCreate{Page: 1, Position: i + 1, Quantity: 1, Description: "Fictum " + model + " " + lineCanary, LineTotal: new(int64((i + 1) * 10000)), AllocatedDiscount: int64((i + 1) * 100)})
	}
	require.NoError(t, r.SaveParsed(f.ctx, j, nil, repo.ReceiptParsedFields{Kind: kind, Merchant: merchantCanary, OrderDate: "2024-02-29", OrderNumber: orderCanary, Currency: "USD", CurrencyExponent: 2, Discount: new(int64(600))}, lines))
	g.receipt, err = r.Get(f.ctx, f.gid, h.ID)
	require.NoError(t, err)
	g.settings(func(s *repo.EnrichSettings) {
		s.Parallelism = 1
		s.Sources["fetch"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{warrantyStage}}
	})
	return g
}

func (g *orderGate) researchOrder(i int, dry, warranty bool) repo.EnrichRun {
	id := g.id
	if i > 0 {
		id = g.add()
	}
	model := []string{"X10", "Y20"}[i]
	g.db.Entity.UpdateOneID(id).SetQuantity(1).SetModelNumber(model).ExecX(repo.WithoutHistory(g.ctx))
	stages := []enrich.Stage{enrich.StagePurchase}
	if warranty {
		stages = append(stages, enrich.StageWarranty)
	}
	g.provider.Stages[identifyStage] = append(g.provider.Stages[identifyStage], resultStep(strings.ReplaceAll(productAnswer, "X10", model)))
	line := g.receipt.Lines[i].ID
	g.provider.Stages[purchaseStage] = append(g.provider.Stages[purchaseStage], aitest.Step{Tool: "receipt_search", Arguments: "{}"}, resultStep(fmt.Sprintf(`{"state":"verified","claims":[{"lineId":"%s","quantity":1}],"candidates":["%s"]}`, line, line)))
	_, err := g.svc.Start(g.ctx, g.caller(), services.StartInput{Explicit: true, ItemIDs: []uuid.UUID{id}, Stages: stages, DryRun: dry})
	require.NoError(g.t, err)
	run := g.execute(g.claim())
	require.Equal(g.t, "done", run.State, "%+v", run.Stages)
	return run
}

func TestAcceptance_MultiItemOrder(t *testing.T) {
	g := newOrderGate(t, "invoice")
	var path string
	for i := range 2 {
		run := g.researchOrder(i, false, false)
		require.Equal(t, "verified", row(run, purchaseStage).State)
		item, err := g.r.Entities.GetOneByGroup(g.ctx, g.gid, *run.EntityID)
		require.NoError(t, err)
		require.InDelta(t, float64(99*(i+1)), item.PurchasePrice, 1e-8)
		files, err := g.r.Enrich.Attachments(g.ctx, g.gid, item.ID)
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(g.original)), files[0].SHA256)
		if i == 0 {
			path = files[0].Path
		}
		require.NotEmpty(t, path)
		require.Equal(t, path, files[0].Path)
	}
	h, err := g.r.Receipts.Get(g.ctx, g.gid, g.receipt.ID)
	require.NoError(t, err)
	require.Len(t, h.Lines[0].Claims, 1)
	require.Len(t, h.Lines[1].Claims, 1)
	require.Empty(t, h.Lines[2].Claims)
	require.Empty(t, g.questions())
}

func TestAcceptance_RefundIsNotProof(t *testing.T) {
	g := newOrderGate(t, "refund")
	require.Equal(t, "unresolved", row(g.researchOrder(0, false, false), purchaseStage).State)
	require.Empty(t, g.questions())
	require.Empty(t, g.item().PurchaseFrom)
	require.Empty(t, g.item().Attachments)
}

func TestAcceptance_PurchaseHasNoWeb(t *testing.T) {
	g := newOrderGate(t, "invoice")
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected public research") }))
	defer srv.Close()
	g.ctx = context.WithValue(g.ctx, sources.TestTransportKey{}, localFileServer{srv})
	require.Equal(t, "verified", row(g.researchOrder(0, false, false), purchaseStage).State)
	for i := range g.provider.Count() {
		raw := g.provider.Body(i)
		if aitest.Stage(raw) == purchaseStage {
			for _, tool := range []string{"web_search", "page_read", "download", "archive_find"} {
				require.NotContains(t, string(raw), tool)
			}
		}
	}
}

func TestAcceptance_WarrantyNeverSeesReceipt(t *testing.T) {
	for _, dry := range []bool{false, true} {
		g := newOrderGate(t, "invoice")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/robots.txt" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte("<html><p>Fictum X10 coverage lasts twelve months.</p></html>"))
		}))
		t.Cleanup(srv.Close)
		g.ctx = context.WithValue(g.ctx, sources.TestTransportKey{}, localFileServer{srv})
		g.provider.Stages[warrantyStage] = []aitest.Step{{Tool: "item_read", Arguments: "{}"}, {Tool: "page_read", Arguments: `{"url":"https://files.example.com/coverage"}`}, resultStep(`{"state":"verified","reason":"covered","warranty":{"termMonths":12,"lifetime":false,"terms":"Parts","source":{"kind":"retrieved","url":"https://files.example.com/coverage"}}}`)}
		run := g.researchOrder(0, dry, true)
		r := row(run, warrantyStage)
		require.Equal(t, "verified", r.State, r.Reason)
		var d enrich.Decision
		require.NoError(t, json.Unmarshal(r.Decision, &d))
		require.Len(t, d.Applied, 2)
		require.JSONEq(t, `"2025-02-28"`, string(d.Applied[0].Value))
		require.Equal(t, dry, g.item().WarrantyExpires.String() == "")
		calls := 0
		for i := range g.provider.Count() {
			raw := g.provider.Body(i)
			if aitest.Stage(raw) == purchaseStage {
				continue
			}
			if aitest.Stage(raw) == warrantyStage {
				calls++
			}
			for _, private := range []string{merchantCanary, "ORD-A91", "413.27", lineCanary, orderCanary, "2024-02-29", "netUnitPrice", "order.eml", g.receipt.ID.String()} {
				require.NotContains(t, string(raw), private)
			}
		}
		require.Equal(t, 3, calls)
	}
}
