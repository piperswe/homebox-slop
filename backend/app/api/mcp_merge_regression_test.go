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

func TestMCPDefaultMergeCountsPurchaseOnce(t *testing.T) {
	o := newMCPOwner(t)
	const vendor = "Merge fixture store"
	create := func(name string, price float64, archived bool) uuid.UUID {
		t.Helper()
		id := o.create("items_create", map[string]any{
			"name": name, "purchasePrice": price, "purchaseFrom": vendor, "purchaseDate": "2025-01-01",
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
	require.Equal(t, 57.0, spend())
	o.ok("items_merge", map[string]any{testMergeSourceID: source, testMergeTargetID: target})
	require.Equal(t, 57.0, spend())
	saved := o.entity(source)
	require.True(t, saved.Archived)
	require.True(t, saved.MergeValuesTransferred)
	require.Equal(t, 15.0, saved.PurchasePrice, "retain source evidence")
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
}

func TestMCPMergePreservesPrimaryPhotoAndCurrencyPrecision(t *testing.T) {
	o := newMCPOwner(t)
	ctx := context.Background()
	require.NoError(t, o.a.db.Group.UpdateOneID(o.gid).SetCurrency("KWD").Exec(ctx))
	source := o.create("items_create", map[string]any{"name": "Merge source", "purchasePrice": 1.234})
	target := o.create("items_create", map[string]any{"name": "Merge target", "purchasePrice": 2.345})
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
	require.NoError(t, o.a.db.Attachment.UpdateOneID(first).SetPrimary(false).Exec(ctx))
	primary, err := o.a.db.Attachment.UpdateOneID(second).SetPrimary(true).Save(ctx)
	require.NoError(t, err)
	o.ok("items_merge", map[string]any{
		testMergeSourceID: source, testMergeTargetID: target, "attachmentMode": "copy",
	})
	merged := o.entity(target)
	require.InDelta(t, 3.579, merged.PurchasePrice, .0000001)
	require.Len(t, merged.Attachments, 2)
	for _, a := range merged.Attachments {
		require.Equal(t, a.Path == primary.Path, a.Primary)
	}
}
