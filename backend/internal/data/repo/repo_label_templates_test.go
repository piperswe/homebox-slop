package repo

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/pkgs/labelmaker"
)

// The PT-D610BT prints at 180 dpi and takes one image height per tape, so a
// tape template at any other resolution cannot be printed.
func TestLabelTemplatesTapeResolution(t *testing.T) {
	ctx := context.Background()
	tape, die := "brother_tze_12mm", "brother_dk1201"

	create := func(preset *string) LabelTemplateOut {
		out, err := tRepos.LabelTemplates.Create(ctx, tGroup.ID, tUser.ID, LabelTemplateCreate{
			Name: "label", Width: 25, Height: 10.8, DPI: 300, Preset: preset,
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, tRepos.LabelTemplates.Delete(ctx, tGroup.ID, tUser.ID, out.ID))
		})
		return out
	}
	update := func(id uuid.UUID, preset *string) LabelTemplateOut {
		out, err := tRepos.LabelTemplates.Update(ctx, tGroup.ID, tUser.ID, LabelTemplateUpdate{
			ID: id, Name: "label", Width: 25, Height: 10.8, DPI: 600, Preset: preset,
		})
		require.NoError(t, err)
		return out
	}

	onTape := create(&tape)
	assert.Equal(t, 180, onTape.DPI)
	assert.Equal(t, 180, update(onTape.ID, &tape).DPI)

	other := create(&die)
	assert.Equal(t, 300, other.DPI)
	assert.Equal(t, 180, update(other.ID, &tape).DPI)
	assert.Equal(t, 600, update(other.ID, nil).DPI)
}

func TestLabelTemplateUpdateDistinguishesOmittedAndNullSheetLayout(t *testing.T) {
	ctx := context.Background()
	layout := &labelmaker.SheetLayout{PageWidth: 100, PageHeight: 100, Columns: 2, Rows: 2}
	out, err := tRepos.LabelTemplates.Create(ctx, tGroup.ID, tUser.ID, LabelTemplateCreate{
		Name: "layout regression", Width: 20, Height: 20, DPI: 300, OutputFormat: "png", SheetLayout: layout,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.LabelTemplates.Delete(ctx, tGroup.ID, tUser.ID, out.ID)) })
	for _, c := range []struct {
		raw     string
		present bool
		want    *labelmaker.SheetLayout
	}{
		{`{"name":"omitted","width":20,"height":20,"dpi":300,"outputFormat":"png"}`, false, layout},
		{`{"name":"clear","width":20,"height":20,"dpi":300,"outputFormat":"png","sheetLayout":null}`, true, nil},
		{`{"name":"set","width":20,"height":20,"dpi":300,"outputFormat":"png","sheetLayout":{"pageWidth":100,"pageHeight":100,"rows":2,"columns":2}}`, true, layout},
	} {
		var update LabelTemplateUpdate
		require.NoError(t, json.Unmarshal([]byte(c.raw), &update))
		require.Equal(t, c.present, update.SheetLayoutSet)
		update.ID = out.ID
		got, err := tRepos.LabelTemplates.Update(ctx, tGroup.ID, tUser.ID, update)
		require.NoError(t, err)
		require.Equal(t, c.want, got.SheetLayout)
	}
}
