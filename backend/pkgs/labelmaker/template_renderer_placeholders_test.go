package labelmaker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReplacePlaceholdersBlanksUnknownFields(t *testing.T) {
	r := &TemplateRenderer{}

	item := &EntityData{Name: "Drill", AssetID: "000-042", CustomFields: map[string]string{"colour": "red"}}
	got, err := r.replaceDataPlaceholders("{{item_name}} #{{asset_id}} {{custom_colour}} [{{location_name}}] {{custom_missing}}", item)
	require.NoError(t, err)
	want := "Drill #000-042 red [] "
	if got != want {
		t.Fatalf("item placeholders: got %q, want %q", got, want)
	}

	// Text without placeholders, and braces that are not placeholders, pass through unchanged.
	for _, text := range []string{"plain text", "{{ spaced }}", "{{}}", "{not-a-placeholder}"} {
		got, err := r.replaceDataPlaceholders(text, item)
		require.NoError(t, err)
		if got != text {
			t.Fatalf("%q changed to %q", text, got)
		}
	}
}

// Items and locations are both entities: every field resolves for either,
// and the generic url follows the entity's kind.
func TestEntityFieldsShared(t *testing.T) {
	r := &TemplateRenderer{}

	loc := &EntityData{
		Name:         "Garage",
		AssetID:      "000-007",
		IsLocation:   true,
		LocationName: "Garage",
		LocationPath: []string{"Home", "Garage"},
		ItemCount:    3,
		ItemURL:      "https://hb.test/item/x",
		LocationURL:  "https://hb.test/location/x",
	}
	got, err := r.replaceDataPlaceholders("{{name}} ({{item_count}}) #{{asset_id}} {{location_path}} {{url}}", loc)
	require.NoError(t, err)
	want := "Garage (3) #000-007 Home > Garage https://hb.test/location/x"
	if got != want {
		t.Fatalf("location placeholders: got %q, want %q", got, want)
	}

	// Legacy location-only names still resolve
	if got := r.getFieldValue("path", loc); got != "Home > Garage" {
		t.Fatalf("path alias: got %q", got)
	}
	if got := r.getBarcodeContent("location_url", loc); got != loc.LocationURL {
		t.Fatalf("location_url barcode: got %q", got)
	}
	// A fixed value is encoded verbatim for locations too
	if got := r.getBarcodeContent("012345678905", loc); got != "012345678905" {
		t.Fatalf("fixed barcode value: got %q", got)
	}

	item := &EntityData{Name: "Drill", ItemURL: "https://hb.test/item/y", LocationURL: "https://hb.test/location/y"}
	if got := r.getFieldValue("url", item); got != item.ItemURL {
		t.Fatalf("item url: got %q", got)
	}
}

func TestCableLabelLiteralValues(t *testing.T) {
	r := &TemplateRenderer{}
	item := &EntityData{Name: "{{asset_id}}", AssetID: "123", CableFields: map[string]string{"name": "override", "cable_power": "Claimed 60 W", "cable_other": "unknown"}, CustomFields: map[string]string{"my field": "{{name}}"}}
	got, err := r.replaceDataPlaceholders("{{name}} / {{cable_power}} / {{cable_verified_power}} / {{custom_my field}} / {{cable_other}}", item)
	require.NoError(t, err)
	if got != "{{asset_id}} / Claimed 60 W /  / {{name}} / " {
		t.Fatalf("unexpected substitution %q", got)
	}
}

func TestPlaceholderValuesAreNotTemplates(t *testing.T) {
	r := &TemplateRenderer{}
	item := &EntityData{Name: "{{custom_colour}}", CustomFields: map[string]string{"colour": "{{asset_id}}"}, AssetID: "001-234"}
	got, err := r.replaceDataPlaceholders("{{name}} {{custom_colour}} {{asset_id}}", item)
	require.NoError(t, err)
	require.Equal(t, "{{custom_colour}} {{asset_id}} 001-234", got)
}

func TestCableLabelExpansionIsBounded(t *testing.T) {
	r := &TemplateRenderer{}
	item := &EntityData{CableFields: map[string]string{"cable_capability_summary": strings.Repeat("x", maxRenderTextBytes/2)}}
	got, err := r.replaceDataPlaceholders("{{cable_capability_summary}}{{cable_capability_summary}}", item)
	require.NoError(t, err)
	require.Len(t, got, maxRenderTextBytes)
	_, err = r.replaceDataPlaceholders("{{cable_capability_summary}}{{cable_capability_summary}}!", item)
	require.ErrorIs(t, err, errRenderLimit)
}

func TestFixedBarcodeValueNeverFallsBackToURL(t *testing.T) {
	r := &TemplateRenderer{}
	entity := &EntityData{ItemURL: "https://hb.test/item/id"}
	require.Empty(t, r.getBarcodeContent("", entity))
	require.Equal(t, "{{literal}}", r.getBarcodeContent("{{literal}}", entity))
	require.Equal(t, "a literal", r.getBarcodeContent("a literal", nil))
	require.Empty(t, r.getBarcodeContent("asset_id", nil))
}

func TestExplicitLabelLineBreaks(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	for _, wrap := range []bool{false, true} {
		elem := parseCanvasElement(canvasObject("Textbox", 0, 0, 100, 60, map[string]interface{}{
			"fontSize": 12.0, "data": map[string]interface{}{"wrap": wrap, "fixedWidth": 100.0},
		}))
		ctx, err := r.prepareTextRender(elem, "First\r\n\nSecond\n", 96)
		require.NoError(t, err)
		require.Equal(t, []string{"First", "", "Second", ""}, ctx.lines)
		require.NoError(t, ctx.face.Close())
	}
}
