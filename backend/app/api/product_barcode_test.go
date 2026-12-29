package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	testBarcodeA = "036000291452"
	testBarcodeB = "4006381333931"

	keyProductBarcode = "productBarcode"
	keyTextValue      = "textValue"
	kindBarcode       = "barcode"
	keyIdentifier     = "identifier"
	fieldTypeNumber   = "number"
)

// putBody is what a client that reads an item and saves it back sends.
func (o *mcpOwner) putBody(id uuid.UUID, change func(map[string]any)) map[string]any {
	o.t.Helper()
	update, err := o.entity(id).AsUpdate()
	require.NoError(o.t, err)
	raw, err := json.Marshal(update)
	require.NoError(o.t, err)
	var body map[string]any
	require.NoError(o.t, json.Unmarshal(raw, &body))
	if change != nil {
		change(body)
	}
	return body
}

func (o *mcpOwner) byBarcode(values ...string) []uuid.UUID {
	o.t.Helper()
	query := url.Values{keyProductBarcode: values, "includeArchived": {"true"}}
	rec := o.rest(http.MethodGet, "/entities?"+query.Encode(), o.token, nil)
	require.Equal(o.t, http.StatusOK, rec.Code, rec.Body.String())
	var page struct {
		Items []struct {
			ID uuid.UUID `json:"id"`
		} `json:"items"`
	}
	require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), &page))
	ids := make([]uuid.UUID, 0, len(page.Items))
	for _, item := range page.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestProductBarcodeHTTP(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)
	item := o.item("Soup", shelf)
	path := "/entities/" + item.String()

	put := func(change func(map[string]any)) int {
		t.Helper()
		return o.rest(http.MethodPut, path, o.token, o.putBody(item, change)).Code
	}

	require.Equal(t, http.StatusOK, put(func(b map[string]any) { b[keyProductBarcode] = "0360-0029-1452" }))
	assert.Equal(t, testBarcodeA, o.entity(item).ProductBarcode, "stored canonically")
	assert.Equal(t, []uuid.UUID{item}, o.byBarcode("0036000291452", testBarcodeA), "found by any exact variant")

	// A PUT that omits the field leaves it; so does a PATCH of something else.
	require.Equal(t, http.StatusOK, put(func(b map[string]any) {
		delete(b, keyProductBarcode)
		b["notes"] = "a client that predates the field"
	}))
	assert.Equal(t, testBarcodeA, o.entity(item).ProductBarcode)
	require.Equal(t, http.StatusOK, o.rest(http.MethodPatch, path, o.token, map[string]any{testEnergyQuantity: 2}).Code)
	assert.Equal(t, testBarcodeA, o.entity(item).ProductBarcode)

	// Invalid codes are a validation error on the field.
	for _, bad := range []string{"999", "036000291453", strings.Repeat("1", 65)} {
		rec := o.rest(http.MethodPut, path, o.token, o.putBody(item, func(b map[string]any) { b[keyProductBarcode] = bad }))
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%q: %s", bad, rec.Body.String())
		rec = o.rest(http.MethodPatch, path, o.token, map[string]any{keyProductBarcode: bad})
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%q: %s", bad, rec.Body.String())
	}
	rec := o.rest(http.MethodPost, "/entities", o.token, map[string]any{"name": "Bad", "parentId": shelf, keyProductBarcode: "999"})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, testBarcodeA, o.entity(item).ProductBarcode)

	// Replace A with B: A no longer matches anything.
	require.Equal(t, http.StatusOK, put(func(b map[string]any) { b[keyProductBarcode] = testBarcodeB }))
	assert.Empty(t, o.byBarcode("0036000291452", testBarcodeA))
	assert.Equal(t, []uuid.UUID{item}, o.byBarcode(testBarcodeB))

	// An empty string clears it, and a reload shows it empty.
	require.Equal(t, http.StatusOK, put(func(b map[string]any) { b[keyProductBarcode] = "" }))
	assert.Empty(t, o.entity(item).ProductBarcode)
	assert.Empty(t, o.byBarcode(testBarcodeB))
	var resolved map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("entities_resolve", map[string]any{keyIdentifier: testBarcodeB, "kind": kindBarcode})), &resolved))
	assert.Equal(t, "not_found", resolved["status"])

	// A new item can be created with a leading-zero code.
	rec = o.rest(http.MethodPost, "/entities", o.token, map[string]any{"name": "Beans", "parentId": shelf, keyProductBarcode: "012345678905"})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created repo.EntityOut
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.Equal(t, "012345678905", created.ProductBarcode)
	require.NoError(t, json.Unmarshal([]byte(o.ok("entities_resolve", map[string]any{keyIdentifier: "0012345678905", "kind": kindBarcode})), &resolved))
	assert.Equal(t, "exact", resolved["status"])
	assert.Equal(t, created.ID.String(), resolved["match"].(map[string]any)["id"])
}

// The MCP resolver's field-name matcher no longer treats the fields that held
// or shadow the product barcode as barcodes.
func TestMCPResolveIgnoresFormerBarcodeFields(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)
	item := o.item("Soup", shelf)
	for _, name := range []string{
		repo.ProductBarcodeFieldName, repo.ProductBarcodeRawFieldName,
		repo.LegacyProductBarcodeFieldName, repo.MergedProductBarcodeFieldName,
	} {
		body := o.putBody(item, func(b map[string]any) {
			b["fields"] = []map[string]any{{"name": name, "type": "text", keyTextValue: testBarcodeA}}
		})
		require.Equal(t, http.StatusOK, o.rest(http.MethodPut, "/entities/"+item.String(), o.token, body).Code)
		var resolved map[string]any
		require.NoError(t, json.Unmarshal([]byte(o.ok("entities_resolve", map[string]any{keyIdentifier: testBarcodeA, "kind": kindBarcode})), &resolved))
		assert.Equal(t, "not_found", resolved["status"], name)
	}
	// An ordinary scannable field still resolves.
	body := o.putBody(item, func(b map[string]any) {
		b["fields"] = []map[string]any{{"name": "UPC", "type": "text", keyTextValue: testBarcodeA}}
	})
	require.Equal(t, http.StatusOK, o.rest(http.MethodPut, "/entities/"+item.String(), o.token, body).Code)
	var resolved map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("entities_resolve", map[string]any{keyIdentifier: testBarcodeA, "kind": kindBarcode})), &resolved))
	assert.Equal(t, "exact", resolved["status"])
}

func TestAIDescriptionClearHTTP(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)
	item := o.item("Dock", shelf)
	require.NoError(t, o.a.repos.Entities.SetAIDescription(t.Context(), o.gid, item, "A docking station"))

	// A person cannot edit it: PUT ignores the field.
	body := o.putBody(item, func(b map[string]any) { b["aiDescription"] = "edited by hand" })
	require.Equal(t, http.StatusOK, o.rest(http.MethodPut, "/entities/"+item.String(), o.token, body).Code)
	assert.Equal(t, "A docking station", o.entity(item).AIDescription)

	assert.Equal(t, http.StatusUnauthorized, o.rest(http.MethodDelete, "/entities/"+item.String()+"/ai-description", "", nil).Code)
	assert.Equal(t, http.StatusNotFound, o.rest(http.MethodDelete, "/entities/"+uuid.NewString()+"/ai-description", o.token, nil).Code)
	assert.Equal(t, "A docking station", o.entity(item).AIDescription)

	assert.Equal(t, http.StatusNoContent, o.rest(http.MethodDelete, "/entities/"+item.String()+"/ai-description", o.token, nil).Code)
	assert.Empty(t, o.entity(item).AIDescription)
}

func fieldsNamed(item repo.EntityOut, name string) []repo.EntityFieldData {
	var out []repo.EntityFieldData
	for _, f := range item.Fields {
		if f.Name == name {
			out = append(out, f)
		}
	}
	return out
}

func TestTemplateProductBarcode(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)

	template := func(fields ...map[string]any) string {
		t.Helper()
		rec := o.rest(http.MethodPost, "/templates", o.token, map[string]any{"name": "Template " + uuid.NewString(), "fields": fields})
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var out struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out.ID
	}
	create := func(templateID string, extra map[string]any) (repo.EntityOut, int) {
		t.Helper()
		body := map[string]any{"name": "From template", "parentId": shelf}
		for k, v := range extra {
			body[k] = v
		}
		rec := o.rest(http.MethodPost, "/templates/"+templateID+"/create-item", o.token, body)
		var out repo.EntityOut
		if rec.Code == http.StatusCreated {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
			out = o.entity(out.ID)
		}
		return out, rec.Code
	}
	text := func(value string) map[string]any {
		return map[string]any{"name": repo.ProductBarcodeFieldName, "type": "text", keyTextValue: value}
	}

	withCode := template(text("0036000291452"), map[string]any{"name": "Colour", "type": "text", keyTextValue: "red"})

	// Omitted: the template's field fills the native column, not a custom field.
	item, code := create(withCode, nil)
	require.Equal(t, http.StatusCreated, code)
	assert.Equal(t, testBarcodeA, item.ProductBarcode)
	assert.Empty(t, fieldsNamed(item, repo.ProductBarcodeFieldName))
	assert.Len(t, fieldsNamed(item, "Colour"), 1)

	// Explicitly empty: no barcode, and the template field is not promoted.
	item, code = create(withCode, map[string]any{keyProductBarcode: ""})
	require.Equal(t, http.StatusCreated, code)
	assert.Empty(t, item.ProductBarcode)
	assert.Empty(t, fieldsNamed(item, repo.ProductBarcodeFieldName), "the template's code is not kept as a custom field either")
	assert.Len(t, fieldsNamed(item, "Colour"), 1)

	// Explicit value wins and is canonical; an invalid one is refused.
	item, code = create(withCode, map[string]any{keyProductBarcode: testBarcodeB})
	require.Equal(t, http.StatusCreated, code)
	assert.Equal(t, testBarcodeB, item.ProductBarcode)
	assert.Empty(t, fieldsNamed(item, repo.ProductBarcodeFieldName))
	_, code = create(withCode, map[string]any{keyProductBarcode: "999"})
	assert.Equal(t, http.StatusUnprocessableEntity, code)

	// A value that does not parse, a typed field, or two fields stay ordinary fields.
	item, code = create(template(text("not a code")), nil)
	require.Equal(t, http.StatusCreated, code)
	assert.Empty(t, item.ProductBarcode)
	require.Len(t, fieldsNamed(item, repo.ProductBarcodeFieldName), 1)
	assert.Equal(t, "not a code", fieldsNamed(item, repo.ProductBarcodeFieldName)[0].TextValue)

	item, code = create(template(map[string]any{"name": repo.ProductBarcodeFieldName, "type": fieldTypeNumber, testMCPNumberValue: 96385074}), nil)
	require.Equal(t, http.StatusCreated, code)
	assert.Empty(t, item.ProductBarcode)
	require.Len(t, fieldsNamed(item, repo.ProductBarcodeFieldName), 1)
	assert.Equal(t, 96385074, fieldsNamed(item, repo.ProductBarcodeFieldName)[0].NumberValue)

	item, code = create(template(text(testBarcodeA), text(testBarcodeB)), nil)
	require.Equal(t, http.StatusCreated, code)
	assert.Empty(t, item.ProductBarcode)
	assert.Len(t, fieldsNamed(item, repo.ProductBarcodeFieldName), 2)
}

func TestMergeProductBarcode(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)
	item := func(name, barcode string) uuid.UUID {
		t.Helper()
		id := o.item(name, shelf)
		if barcode != "" {
			require.Equal(t, http.StatusOK, o.rest(http.MethodPatch, "/entities/"+id.String(), o.token, map[string]any{keyProductBarcode: barcode}).Code)
		}
		return id
	}
	merge := func(source, target uuid.UUID, extra map[string]any) {
		t.Helper()
		args := map[string]any{testMergeSourceID: source, testMergeTargetID: target}
		for k, v := range extra {
			args[k] = v
		}
		o.ok("items_merge", args)
	}

	// The target's barcode is kept.
	source, target := item("Source", ""), item("Target", testBarcodeA)
	merge(source, target, nil)
	assert.Equal(t, testBarcodeA, o.entity(target).ProductBarcode)
	assert.Empty(t, fieldsNamed(o.entity(target), repo.MergedProductBarcodeFieldName))

	// An empty target takes the source's.
	source, target = item("Source", testBarcodeB), item("Target", "")
	merge(source, target, nil)
	assert.Equal(t, testBarcodeB, o.entity(target).ProductBarcode)
	assert.Empty(t, fieldsNamed(o.entity(target), repo.MergedProductBarcodeFieldName))

	// Both set and different: the target's stays and the source's becomes a field.
	source, target = item("Source", testBarcodeB), item("Target", testBarcodeA)
	merge(source, target, nil)
	merged := o.entity(target)
	assert.Equal(t, testBarcodeA, merged.ProductBarcode)
	require.Len(t, fieldsNamed(merged, repo.MergedProductBarcodeFieldName), 1)
	assert.Equal(t, testBarcodeB, fieldsNamed(merged, repo.MergedProductBarcodeFieldName)[0].TextValue)

	// The same code on both sides adds nothing.
	source, target = item("Source", testBarcodeA), item("Target", testBarcodeA)
	merge(source, target, nil)
	assert.Empty(t, fieldsNamed(o.entity(target), repo.MergedProductBarcodeFieldName))

	// Custom fields skipped: the barcode, formerly one of them, is left alone too.
	source, target = item("Source", testBarcodeB), item("Target", "")
	merge(source, target, map[string]any{"mergeCustomFields": "skip"})
	assert.Empty(t, o.entity(target).ProductBarcode)
}

func TestDuplicateAndSplitProductBarcode(t *testing.T) {
	o := newMCPOwner(t)
	shelf := o.location("Shelf", uuid.Nil)
	item := o.item("Batteries", shelf)
	require.Equal(t, http.StatusOK, o.rest(http.MethodPatch, "/entities/"+item.String(), o.token, map[string]any{keyProductBarcode: testBarcodeA, testEnergyQuantity: 10}).Code)

	duplicate := func(copyFields bool) repo.EntityOut {
		t.Helper()
		rec := o.rest(http.MethodPost, "/entities/"+item.String()+"/duplicate", o.token, map[string]any{"copyCustomFields": copyFields})
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var out repo.EntityOut
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out
	}
	assert.Equal(t, testBarcodeA, duplicate(true).ProductBarcode)
	assert.Empty(t, duplicate(false).ProductBarcode)

	// MCP split copies it by default and leaves it off when fields are not copied.
	split := func(args map[string]any) repo.EntityOut {
		t.Helper()
		args["id"] = item
		args["splitQuantity"] = 2
		var out struct {
			SplitRecord struct {
				ID uuid.UUID `json:"id"`
			} `json:"splitRecord"`
		}
		raw := o.ok("items_split", args)
		require.NoError(t, json.Unmarshal([]byte(raw), &out), raw)
		id := out.SplitRecord.ID
		require.NotEqual(t, uuid.Nil, id, raw)
		return o.entity(id)
	}
	assert.Equal(t, testBarcodeA, split(map[string]any{}).ProductBarcode)
	assert.Empty(t, split(map[string]any{"copyCustomFields": false}).ProductBarcode)
	assert.Equal(t, testBarcodeA, o.entity(item).ProductBarcode, "the source keeps its barcode")
}
