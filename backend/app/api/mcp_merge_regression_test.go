package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	testMergeAttachmentMode    = "attachmentMode"
	testMergeSourceDisposition = "sourceDisposition"
	testMergePurchaseDate      = "purchaseDate"
	testMergeFixtureDay        = "2025-01-01"
)

func TestMCPDefaultMergeCountsPurchaseOnce(t *testing.T) {
	o := newMCPOwner(t)
	const vendor = "Merge fixture store"
	create := func(name string, price float64, archived bool) uuid.UUID {
		t.Helper()
		id := o.create("items_create", map[string]any{
			"name": name, testKeyPurchasePrice: price, "purchaseFrom": vendor, testMergePurchaseDate: testMergeFixtureDay,
		})
		if archived {
			update, err := o.entity(id).AsUpdate()
			require.NoError(t, err)
			update.Archived = true
			_, err = o.a.repos.Entities.UpdateByGroup(context.Background(), o.gid, update)
			require.NoError(t, err)
		}
		return id
	}
	source := create("Source", 15, false)
	target := create("Target", 35, false)
	independent := create("Independent archived purchase", 7, true)
	spend := func() float64 {
		t.Helper()
		var out struct {
			TotalSpend float64 `json:"totalSpend"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_spend_summary", nil)), &out))
		return out.TotalSpend
	}
	require.InDelta(t, 57.0, spend(), 0.000001)
	o.ok("items_merge", map[string]any{testMergeSourceID: source, testMergeTargetID: target})
	require.InDelta(t, 57.0, spend(), 0.000001)
	saved := o.entity(source)
	require.True(t, saved.Archived)
	require.True(t, saved.MergeValuesTransferred)
	require.InDelta(t, 15.0, saved.PurchasePrice, 0.000001, "retain source evidence")
	key, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "merge-spend-test"})
	require.NoError(t, err)
	rec := mcpPost(o.r, key.Token, map[string]any{
		mcpJSONRPCKey: "2.0", "id": 200, mcpMethodKey: mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "reporting_spend_items",
			mcpArgumentsKey: map[string]any{testUsageDimension: "vendor", "key": vendor},
		},
	})
	drill := rec.Body.String()
	require.Contains(t, drill, independent.String())
	require.Contains(t, drill, target.String())
	require.NotContains(t, drill, source.String())
	o.fails("items_merge", map[string]any{testMergeSourceID: source, testMergeTargetID: target}, "already transferred")

	// Explicit value transfer with a kept (not archived) source follows the
	// same spend provenance rule.
	keptSource := create("Kept source", 11, false)
	keptTarget := create("Kept target", 13, false)
	before := spend()
	o.ok("items_merge", map[string]any{
		testMergeSourceID: keptSource, testMergeTargetID: keptTarget, testMergeSourceDisposition: "keep", "combineValues": true,
	})
	require.InDelta(t, before, spend(), 0.000001)
	kept := o.entity(keptSource)
	require.False(t, kept.Archived)
	require.True(t, kept.MergeValuesTransferred)
	require.InDelta(t, 11.0, kept.PurchasePrice, 0.000001)
}

// Splitting a kept merge source allocates historical values, not new spend.
func TestMCPMergeKeptSourceSplitPreservesSpend(t *testing.T) {
	o := newMCPOwner(t)
	const vendor = "Split provenance fixture"
	source := o.create("items_create", map[string]any{
		"name": "Source lot", testEnergyQuantity: 4, testKeyPurchasePrice: 100, "purchaseFrom": vendor, testMergePurchaseDate: testMergeFixtureDay,
	})
	target := o.create("items_create", map[string]any{
		"name": "Merge target", testKeyPurchasePrice: 40, "purchaseFrom": vendor, testMergePurchaseDate: testMergeFixtureDay,
	})
	spend := func() float64 {
		t.Helper()
		var out struct {
			TotalSpend float64 `json:"totalSpend"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_spend_summary", nil)), &out))
		return out.TotalSpend
	}
	require.InDelta(t, 140.0, spend(), 0.000001)
	o.ok("items_merge", map[string]any{
		testMergeSourceID: source, testMergeTargetID: target, testMergeSourceDisposition: "keep", "combineValues": true,
	})
	var split struct {
		Created struct {
			ID uuid.UUID `json:"id"`
		} `json:"splitRecord"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_split", map[string]any{"id": source, testMCPSplitQty: 1})), &split))
	require.NotEqual(t, uuid.Nil, split.Created.ID)
	original, allocated := o.entity(source), o.entity(split.Created.ID)
	require.True(t, original.MergeValuesTransferred)
	require.True(t, allocated.MergeValuesTransferred)
	require.False(t, original.Archived)
	require.False(t, allocated.Archived)
	require.InDelta(t, 75.0, original.PurchasePrice, 0.000001)
	require.InDelta(t, 25.0, allocated.PurchasePrice, 0.000001)
	require.InDelta(t, 140.0, spend(), 0.000001)

	key, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "split-spend-test"})
	require.NoError(t, err)
	rec := mcpPost(o.r, key.Token, map[string]any{
		mcpJSONRPCKey: "2.0", "id": 201, mcpMethodKey: mcpToolsCall,
		mcpParamsKey: map[string]any{
			"name":          "reporting_spend_items",
			mcpArgumentsKey: map[string]any{testUsageDimension: "vendor", "key": vendor},
		},
	})
	drill := rec.Body.String()
	require.Contains(t, drill, target.String())
	require.NotContains(t, drill, source.String())
	require.NotContains(t, drill, split.Created.ID.String())

	// Ordinary duplication continues to represent a separate item/purchase,
	// rather than an allocation of the transferred lot.
	duplicate := o.create("items_duplicate", map[string]any{"id": split.Created.ID})
	require.False(t, o.entity(duplicate).MergeValuesTransferred)
	require.InDelta(t, 165.0, spend(), 0.000001)
}

func TestMCPMergePreservesPrimaryPhotoAndCurrencyPrecision(t *testing.T) {
	o := newMCPOwner(t)
	ctx := context.Background()
	require.NoError(t, o.a.db.Group.UpdateOneID(o.gid).SetCurrency("KWD").Exec(ctx))
	source := o.create("items_create", map[string]any{"name": "Merge source", testKeyPurchasePrice: 1.234})
	target := o.create("items_create", map[string]any{"name": "Merge target", testKeyPurchasePrice: 2.345})
	createPhoto := func(name string) uuid.UUID {
		t.Helper()
		file, err := o.a.repos.Attachments.Create(ctx, source, repo.ItemCreateAttachment{
			Title: name, Content: strings.NewReader(name),
		}, attachment.TypePhoto, false)
		require.NoError(t, err)
		return file.ID
	}
	first, second := createPhoto("Photo 1"), createPhoto("Photo 2")
	if first.String() > second.String() {
		first, second = second, first
	}
	require.NoError(t, o.a.db.Attachment.UpdateOneID(first).SetPrimary(false).Exec(repo.FixtureCtx(ctx)))
	primary, err := o.a.db.Attachment.UpdateOneID(second).SetPrimary(true).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	o.ok("items_merge", map[string]any{
		testMergeSourceID: source, testMergeTargetID: target, testMergeAttachmentMode: "copy",
	})
	merged := o.entity(target)
	require.InDelta(t, 3.579, merged.PurchasePrice, .0000001)
	require.Len(t, merged.Attachments, 2)
	for _, a := range merged.Attachments {
		require.Equal(t, a.Path == primary.Path, a.Primary)
	}
}
