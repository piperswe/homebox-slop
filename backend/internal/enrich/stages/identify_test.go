package stages

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestMain(m *testing.M) { enrich.RegisterTools(); RegisterAll(); os.Exit(m.Run()) }

type script struct {
	t        *testing.T
	deny     string
	calls    []ai.ToolCall
	messages [][]ai.Message
	tools    [][]ai.ToolSpec
}

func (m *script) Allows(c string) bool { return c != m.deny }

func (m *script) Converse(_ context.Context, msg []ai.Message, tools []ai.ToolSpec, _ string) (ai.Turn, error) {
	m.messages = append(m.messages, msg)
	m.tools = append(m.tools, tools)
	require.NotEmpty(m.t, m.calls)
	call := m.calls[0]
	m.calls = m.calls[1:]
	return ai.Turn{Text: "raw phase text", Opaque: []json.RawMessage{json.RawMessage(`{"opaque":"private replay"}`)}, Calls: []ai.ToolCall{call}, CostKnown: true}, nil
}

func submit(s string) ai.ToolCall {
	return ai.ToolCall{ID: uuid.NewString(), Name: "submit_result", Arguments: json.RawMessage(s)}
}

func identifyDef(t *testing.T) enrich.Definition {
	t.Helper()
	d, ok := enrich.Lookup(spec.StageIdentify)
	require.True(t, ok)
	return d
}

func TestIdentify_DefinitionRegisters(t *testing.T) {
	d := identifyDef(t)
	require.Equal(t, ai.FeatureEnrichIdentify, d.Feature)
	require.Equal(t, 16, d.Limits.MaxTurns)
	require.ElementsMatch(t, []string{"manufacturer", "modelNumber", "serialNumber", "productBarcode"}, d.Owns)
	require.ElementsMatch(t, []string{"item_read", "attachments_list", "photo_full", "barcode_lookup", "hardware_id", "web_search", "page_read"}, d.Tools)
}

// A conversation that can search or read pages is not also given a tool that
// returns other items of the collection: a hostile page could ask for them.
func TestIdentify_NoCollectionLookupBesideWebTools(t *testing.T) {
	names := func(rc *enrich.RunContext) []string {
		var out []string
		for _, tool := range enrich.ToolsFor(identifyDef(t), rc) {
			out = append(out, tool.Spec.Name)
		}
		return out
	}
	rc := &enrich.RunContext{Model: &script{t: t}, Repos: &repo.AllRepos{Entities: &repo.EntityRepository{}}}
	require.NotContains(t, names(rc), "duplicates_search")
	rc.Research.Search = blockedSearch{t}
	rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"fake": {Enabled: true, Stages: []string{"identify"}}}
	require.Contains(t, names(rc), "web_search")
	require.NotContains(t, names(rc), "duplicates_search")
}

func TestIdentify_InputsIncludeThumbnailsPrimaryFirst(t *testing.T) {
	var rows []*ent.Attachment
	for i := range 8 {
		rows = append(rows, &ent.Attachment{ID: uuid.New(), Type: attachment.TypePhoto, Primary: i == 7})
	}
	id := rows[7].ID
	in := enrich.Inputs{}
	err := addPhotos(&in, rows, func(row *ent.Attachment) ([]byte, error) { return row.ID[:], nil })
	require.NoError(t, err)
	require.Len(t, in.Images, 5)
	require.Equal(t, id, in.ImageIDs[0])
	require.Equal(t, id[:], in.Images[0])
	require.Contains(t, in.Extra, id.String())
	// A photo beyond those sent still reopens the stage when it is added.
	require.Len(t, in.PhotoIDs, 8)
	more := enrich.Inputs{}
	rows = append(rows, &ent.Attachment{ID: uuid.Max, Type: attachment.TypePhoto})
	require.NoError(t, addPhotos(&more, rows, func(row *ent.Attachment) ([]byte, error) { return row.ID[:], nil }))
	require.Equal(t, in.Images, more.Images)
	require.NotEqual(t, enrich.Fingerprint(enrich.StageIdentify, in, nil, ""), enrich.Fingerprint(enrich.StageIdentify, more, nil, ""))
}

type fakeSource struct{ calls int }

func (f *fakeSource) Do(_ string, _ *http.Request) (*http.Response, error) {
	f.calls++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"items":[{"title":"Lamp","brand":"Fictum","model":"Pine"}]}`))}, nil
}

func TestIdentify_PreLookupBarcode(t *testing.T) {
	f := new(fakeSource)
	rc := &enrich.RunContext{Model: &script{t: t}, Retrieved: &enrich.Retrieved{}}
	rc.Research.Barcode.Client = f
	rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"upcitemdb": {Enabled: true, Stages: []string{"identify"}}}
	in := enrich.Inputs{Values: map[string]json.RawMessage{"productBarcode": json.RawMessage(`"012345678905"`)}}
	require.NoError(t, prelookup(t.Context(), rc, &in))
	require.Positive(t, f.calls)
	require.Contains(t, enrich.PublicView(rc).Text, "lookups")
	require.Contains(t, enrich.PublicView(rc).Text, "Fictum")
	require.True(t, rc.Retrieved.HasLookup("upcitemdb", "manufacturer"))
}

func TestIdentify_NoVINDecodeUnlessEnabled(t *testing.T) {
	rc := &enrich.RunContext{Model: &script{t: t}, Caller: repo.EnrichInitiator{IdentifierAccess: true}}
	vin := "TESTTEST123456789"
	rc.Research.BindVIN(sources.NewPublicClient(0, 0, enrich.NewGuard("", "", vin, "", nil, nil), nil, nil), vin)
	for _, tool := range enrich.ToolsFor(identifyDef(t), rc) {
		require.NotEqual(t, "vin_decode", tool.Spec.Name)
	}
	require.NoError(t, prelookup(t.Context(), rc, &rc.Item))
	require.Empty(t, rc.Item.Text)
}

func TestIdentify_SchemaRejectsVerifiedWithoutIdentity(t *testing.T) {
	bad := submit(`{"state":"verified","reason":"done","identity":{"level":"exact","brand":" "}}`)
	m := &script{t: t, calls: []ai.ToolCall{bad, bad, bad}}
	r, _, _, err := enrich.RunStage(t.Context(), m, identifyDef(t), &enrich.RunContext{}, enrich.Inputs{})
	require.NoError(t, err)
	require.Equal(t, spec.StateRetry, r.State)
}

func TestIdentify_InputsOmitNothingNeededButNoLocation(t *testing.T) {
	m := &script{t: t, deny: "notes"}
	in, err := enrich.Project(repo.EntityOut{EntitySummary: repo.EntitySummary{Name: "Pine"}, Location: &repo.EntitySummary{Name: "Hidden workshop"}, Manufacturer: "Fictum", Notes: "Hidden Lane"}, enrich.Projection{Model: m, Stage: spec.StageIdentify})
	require.NoError(t, err)
	in, err = identifyDef(t).Inputs(t.Context(), &enrich.RunContext{Model: m, Item: in})
	require.NoError(t, err)
	require.Contains(t, in.Text, "Pine")
	require.Contains(t, in.Text, "Fictum")
	require.NotContains(t, in.Text, "Hidden")
	require.NotContains(t, in.Text, "location")
}

const photoAnswer = `{"brand":"Fictum","model":"Pine","serial":"SECRET99","barcode":"","labels":["Label ZYXW9876"]}`

func TestIdentify_PhotoGuardReasonAndConflict(t *testing.T) {
	id := uuid.New()
	m := &script{t: t, calls: []ai.ToolCall{submit(photoAnswer), {ID: "search", Name: "web_search", Arguments: json.RawMessage(`{"query":"SECRET99"}`)}, submit(`{"state":"verified","reason":"read SECRET99","identity":{"level":"family","brand":"Fictum","settlingMarking":"underside"},"changes":[{"field":"manufacturer","basis":"observed","value":"Fictum","source":{"kind":"held_item","attachmentId":"` + id.String() + `"}}]}`)}}
	rc := &enrich.RunContext{Guard: enrich.NewGuard("", "", "", "", nil, nil)}
	shared := rc.Guard
	rc.Research.Search = blockedSearch{t}
	rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"fake": {Enabled: true, Stages: []string{"identify"}}}
	in := enrich.Inputs{Text: "item", Images: [][]byte{{1}}, ImageIDs: []uuid.UUID{id}, Values: map[string]json.RawMessage{"manufacturer": json.RawMessage(`"Other"`)}}
	r, tr, use, err := enrich.RunStage(t.Context(), m, identifyDef(t), rc, in)
	require.NoError(t, err)
	require.Equal(t, 3, use.Turns)
	require.Equal(t, "family", r.Identity.Level)
	require.Len(t, r.Asks, 1)
	require.Equal(t, spec.QuestionOverwrite, r.Asks[0].Kind)
	require.Empty(t, r.Changes)
	require.ErrorIs(t, shared.Check("ZYXW9876"), enrich.ErrPrivateOutbound)
	require.Len(t, m.messages[1], 2)
	require.Empty(t, m.messages[1][1].Images)
	require.NotContains(t, m.messages[1][1].Text, "SECRET99")
	require.Contains(t, m.messages[1][1].Text, "Pine")
	require.NotContains(t, m.messages[1][1].Text, "raw phase")
	require.Empty(t, m.messages[1][1].Opaque)
	for _, tool := range m.tools[0] {
		require.NotEqual(t, "web_search", tool.Name)
	}
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "SECRET99")
	found := false
	for _, e := range tr.Events {
		if e.Call != nil && strings.Contains(string(e.Call.Arguments), "read SECRET99") {
			found = true
			require.True(t, e.Restricted)
		}
	}
	require.True(t, found)
}

// The conversation that can search and read pages never holds the item's
// serial or its notes, in its prompt or through item_read, so a hostile page
// cannot ask the model to send them out.
func TestIdentify_ResearchConversationHoldsNoSerialOrNotes(t *testing.T) {
	const serial = "KEEPME12345"
	values := map[string]json.RawMessage{"name": json.RawMessage(`"Pine"`), "serialNumber": json.RawMessage(`"` + serial + `"`), "notes": json.RawMessage(`"Gift from Aunt Example"`)}
	text, err := json.Marshal(values)
	require.NoError(t, err)
	in := enrich.Inputs{Text: string(text), Values: values}
	m := &script{t: t, calls: []ai.ToolCall{
		{ID: "read", Name: "item_read", Arguments: json.RawMessage(`{}`)},
		submit(`{"state":"verified","reason":"done","identity":{"level":"family","brand":"Fictum","settlingMarking":"underside"}}`),
	}}
	rc := &enrich.RunContext{Guard: enrich.NewGuard("", "", "", "", nil, nil), Item: in, Retrieved: &enrich.Retrieved{}}
	r, _, _, err := enrich.RunStage(t.Context(), m, identifyDef(t), rc, in)
	require.NoError(t, err)
	require.Equal(t, spec.StateVerified, r.State)
	raw, err := json.Marshal(m.messages)
	require.NoError(t, err)
	require.NotContains(t, string(raw), serial)
	require.NotContains(t, string(raw), "Aunt Example")
	require.Contains(t, string(raw), "Pine")
	// The evaluated snapshot keeps it for the writer and the fingerprint.
	require.Contains(t, string(rc.Item.Values["serialNumber"]), serial)
}

type blockedSearch struct{ t *testing.T }

func (blockedSearch) Name() string { return "fake" }

func (blockedSearch) CostMicros() int64 { return 0 }

func (s blockedSearch) Search(context.Context, string, int) ([]sources.SearchHit, error) {
	s.t.Fatal("private query sent")
	return nil, nil
}

func TestIdentify_SkipMemoryGuardsPhotoSerial(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		cfg := &config.Config{}
		if sealed {
			cfg.AI.SealKey = base64.StdEncoding.EncodeToString(make([]byte, 32))
		}
		rc := &enrich.RunContext{Runtime: ai.Open(nil, cfg, nil, nil), GroupID: uuid.New(), EntityID: uuid.New()}
		data, err := encodeObservations(rc, enrich.Observations{Serial: "ONLYPHOTO99"})
		require.NoError(t, err)
		require.Equal(t, !sealed, json.Valid(data))
		mem := repo.EnrichMemory{Stage: "identify", Fingerprint: "same", State: "verified", Secrets: data}
		in := enrich.Inputs{Images: [][]byte{{1}}}
		require.True(t, SkipIdentify(nil, mem, in, "same", false, time.Time{}))
		mem.Secrets = nil
		require.False(t, SkipIdentify(nil, mem, in, "same", false, time.Time{}))
		require.NoError(t, RestoreObservations(rc, data))
		require.ErrorIs(t, rc.Guard.Check("manual ONLYPHOTO99"), enrich.ErrPrivateOutbound)
		if sealed {
			rc.EntityID = uuid.New()
			require.ErrorIs(t, RestoreObservations(rc, data), ai.ErrKey)
		}
	}
}
