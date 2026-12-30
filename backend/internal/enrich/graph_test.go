package enrich

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestRegistry(t *testing.T) {
	old := registry
	registry = newRegistry()
	t.Cleanup(func() { registry = old })
	RegisterTool(Tool{Spec: ai.ToolSpec{Name: "web_search"}, Web: true})
	Register(Definition{Stage: StageRecord, Owns: []string{"name"}, Tools: []string{"web_search"}})
	Register(Definition{Stage: StageIdentify})
	require.Equal(t, StageIdentify, Definitions()[0].Stage)
	d, ok := Lookup(StageRecord)
	require.True(t, ok)
	require.Equal(t, ai.FeatureEnrichRecord, d.Feature)
	require.Equal(t, spec.Dependencies(StageRecord), d.DependsOn)
	d.Owns[0] = "changed"
	for _, bad := range []Definition{{Stage: StageRecord}, {Stage: StageValue, Owns: []string{"name"}}, {Stage: StageValue, Tools: []string{"unknown"}}, {Stage: StagePurchase, Tools: []string{"web_search"}}, {Stage: StageGarage, DependsOn: []Stage{StagePurchase}}, {Stage: "unknown"}} {
		require.Panics(t, func() { Register(bad) })
	}
}

type fakeModel map[string]bool

func (m fakeModel) Allows(s string) bool { return m[s] }
func (m fakeModel) Converse(context.Context, []ai.Message, []ai.ToolSpec, string) (ai.Turn, error) {
	return ai.Turn{}, nil
}

func TestProject(t *testing.T) {
	const vin = "1HGCM82633A004352"
	item := repo.EntityOut{SerialNumber: "secret123", ProductBarcode: "036000291452", AIDescription: "generated", Notes: "PRIVATE", PurchaseFrom: "shop"}
	item.Name = "camera"
	item.Description = "vehicle " + vin
	item.Fields = []repo.EntityFieldData{{ID: uuid.New(), Name: "Color", Type: "text", TextValue: "red"}, {ID: uuid.New(), Name: "Color", Type: "text", TextValue: "blue"}, {Name: "License Key", Type: "text", TextValue: "hidden"}}
	model := fakeModel{"name": true, "description": true, "customFields": true, "serials": true, "purchaseSeller": true, "notes": true}
	p := Projection{Stage: StageRecord, Model: model, Vehicle: true, VehicleGuard: NewGuard("", "", vin, "", nil, nil)}
	in, err := Project(item, p)
	require.NoError(t, err)
	require.JSONEq(t, `"camera"`, string(in.Values["name"]))
	require.Contains(t, in.Extra, "generated")
	require.NotContains(t, in.Text, "generated")
	require.Contains(t, in.Text, "036000291452")
	for _, f := range item.Fields[:2] {
		require.Contains(t, in.Text, f.ID.String())
		require.Contains(t, in.Text, f.TextValue)
	}
	for _, s := range []string{"secret123", vin, "hidden", "shop", "PRIVATE"} {
		require.NotContains(t, in.Text, s)
	}
	p.Stage = StageIdentify
	in, err = Project(item, p)
	require.NoError(t, err)
	require.NotContains(t, in.Values, "serialNumber")
	p.Caller.IdentifierAccess = true
	in, err = Project(item, p)
	require.NoError(t, err)
	require.Contains(t, in.Text, "secret123")
	p.Caller.CredentialKind = "workload"
	model["customFields"] = false
	in, err = Project(item, p)
	require.NoError(t, err)
	require.NotContains(t, in.Text, "secret123")
	require.NotContains(t, in.Text, "036000291452")
	p.Stage = StageWarranty
	in, err = Project(item, p)
	require.NoError(t, err)
	require.NotContains(t, in.Text, "shop")
	require.NotContains(t, in.Values, "purchaseFrom")
	require.NotContains(t, in.Text, "PRIVATE")
}

func TestRetrieved(t *testing.T) {
	var r Retrieved
	r.Attempted("https://example.org/#x")
	require.True(t, r.HasAttempted("https://example.org/"))
	require.False(t, r.HasURL("https://example.org/"))
	r.Fetched("https://example.org/#y")
	require.True(t, r.HasURL("https://example.org/#x"))
	id := uuid.New()
	r.AddID(id)
	require.True(t, r.HasID(id))
	require.False(t, r.HasImage(id))
	r.AddImage(id)
	require.True(t, r.HasImage(id))
}

func TestProjectAllStages(t *testing.T) {
	model := fakeModel{}
	for _, row := range ai.Requirements() {
		for _, class := range row.Data {
			model[class] = true
		}
	}
	item := repo.EntityOut{SerialNumber: "SERIAL-22", Notes: "private note", PurchaseFrom: "merchant"}
	item.PurchasePrice = 157.42
	item.Name = "camera"
	item.Description = "license ABC-2123"
	item.Fields = []repo.EntityFieldData{{Name: "Activation Key", Type: "text", TextValue: "ABC-2123"}}
	for _, s := range spec.Stages() {
		t.Run(string(s), func(t *testing.T) {
			p := Projection{Stage: s, Model: model, Caller: repo.EnrichInitiator{CableAccess: true}}
			in, err := Project(item, p)
			require.NoError(t, err)
			require.NotContains(t, in.Text, "ABC-2123")
			require.Equal(t, s == StageIdentify, strings.Contains(in.Text, "SERIAL-22"))
			require.Equal(t, s == StageIdentify, strings.Contains(in.Text, "private note"))
			require.Equal(t, s == StagePurchase, strings.Contains(in.Text, "157.42"))
			require.Equal(t, s == StagePurchase, strings.Contains(in.Text, "merchant"))
			require.Equal(t, s == StagePurchase, strings.Contains(in.Text, "purchaseDate"))
			if s == StageCable {
				p.Caller.CableAccess = false
				in, err = Project(item, p)
				require.NoError(t, err)
				require.Empty(t, in.Values)
			}
		})
	}
}

func TestRegistryFamilyRule(t *testing.T) {
	old := registry
	registry = newRegistry()
	t.Cleanup(func() { registry = old })
	Register(Definition{Stage: StageValue, FamilyRule: func(Identity) (bool, string) { return false, "requires variant" }})
	run, blocked := Next(map[Stage]State{StageIdentify: StateVerified}, &Identity{Level: "family"}, nil, nil)
	require.NotContains(t, run, StageValue)
	require.Equal(t, "requires variant", blocked[StageValue])
	require.Contains(t, run, StageRecord)
}

func TestRetrievedLookupFields(t *testing.T) {
	var r Retrieved
	r.AddLookup("catalog", "manufacturer", "modelNumber")
	require.True(t, r.HasLookup("catalog", "modelNumber"))
	require.False(t, r.HasLookup("catalog", "serialNumber"))
	require.False(t, r.HasLookup("other", "manufacturer"))
}
