package enrich

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
)

const (
	downloadTool = "download"
	archiveTool  = "archive_find"
	listingsTool = "listings_search"
	searchTool   = "web_search"
	barcodeTool  = "barcode_lookup"
	serialClass  = "serials"
	photoTool    = "photo_full"
	itemTool     = "item_read"
	pageTool     = "page_read"
	vinTool      = "vin_decode"
)
const emptyArgs = `{"type":"object","properties":{},"additionalProperties":false}`

func toolSpec(name, description, field string) ai.ToolSpec {
	params := emptyArgs
	if field != "" {
		params = `{"type":"object","properties":{"` + field + `":{"type":"string","minLength":1}},"required":["` + field + `"],"additionalProperties":false}`
	}
	return ai.ToolSpec{Name: name, Description: description, Parameters: json.RawMessage(params)}
}

// RegisterTools installs the built-ins once at startup, before registering stages.
func RegisterTools() {
	for _, tool := range []Tool{
		{Spec: toolSpec(receiptSearchTool, "Search the private directory using only the server-provided identity. No query arguments.", ""), Private: true, Run: receiptSearch},
		{Spec: ai.ToolSpec{Name: receiptGetTool, Description: "Read more lines of a previously returned receipt. Pass nextOffset as offset.", Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"receiptId":{"type":"string","format":"uuid"},"offset":{"type":"integer","minimum":0,"maximum":200}},"required":["receiptId"]}`)}, Private: true, Run: receiptGet},
		{Spec: toolSpec(itemTool, "Read the projected item.", ""), Run: itemRead},
		{Spec: toolSpec("tags_tree", "List collection tags and parent IDs.", ""), Run: tagsTree},
		{Spec: toolSpec("custom_fields_list", "List available custom field names.", ""), Run: customFields},
		{Spec: toolSpec("attachments_list", "List item photo IDs.", ""), Run: attachmentsList},
		{Spec: toolSpec("duplicates_search", "Find items with a matching name or model.", "query"), Run: duplicatesSearch},
		{Spec: toolSpec(photoTool, "Inspect one original item photo by ID.", "id"), Run: photoFull},
		{Spec: toolSpec(downloadTool, "Stage a file from a trusted site. Use the returned handle or propose a link on refusal.", ""), Web: true, Run: download},
		{Spec: toolSpec(archiveTool, "Find an archived snapshot of a public URL.", "url"), Web: true, Run: archiveFind},
		{Spec: toolSpec(listingsTool, "Find asking prices or price guides. Cite returned handles on a later turn.", "query"), Web: true, Run: listingsSearch},
		{Spec: toolSpec(searchTool, "Search for public product information.", "query"), Web: true, Run: webSearch},
		{Spec: toolSpec(pageTool, "Read a public page.", "url"), Web: true, Run: pageRead},
		{Spec: toolSpec(barcodeTool, "Look up a product barcode.", "barcode"), Web: true, Run: barcodeLookup},
		{Spec: toolSpec(vinTool, "Decode the vehicle already on this item.", ""), Web: true, Run: vinDecode},
	} {
		RegisterTool(tool)
	}
}

func enabled(rc *RunContext, stage Stage, name string) bool {
	cfg := rc.Settings.Sources[name]
	return cfg.Enabled && slices.Contains(cfg.Stages, string(stage))
}

// ToolsFor exposes only declared, authorized capabilities for this conversation.
func ToolsFor(def Definition, rc *RunContext) []Tool {
	registry.RLock()
	defer registry.RUnlock()
	var result []Tool
	for _, name := range def.Tools {
		t, ok := registry.tools[name]
		if !ok || !available(t, def, rc) {
			continue
		}
		t.Spec.Parameters = slices.Clone(t.Spec.Parameters)
		if name == listingsTool {
			names, _ := json.Marshal(listingNames(rc))
			t.Spec.Parameters = json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","minLength":1},"source":{"type":"string","enum":` + string(names) + `}},"required":["query"],"additionalProperties":false}`)
		}
		if name == downloadTool {
			var categories []string
			for _, owned := range def.Owns {
				if category, ok := strings.CutPrefix(owned, "attachment:"); ok {
					categories = append(categories, category)
				}
			}
			if len(categories) == 0 {
				continue
			}
			values, _ := json.Marshal(categories)
			t.Spec.Parameters = json.RawMessage(`{"type":"object","properties":{"url":{"type":"string","minLength":1},"expect":{"type":"string","enum":["pdf","archive","installer","firmware","image","text","other"]},"category":{"type":"string","enum":` + string(values) + `},"title":{"type":"string"}},"required":["url","expect","category","title"],"additionalProperties":false}`)
		}
		result = append(result, t)
	}
	if slices.ContainsFunc(result, func(t Tool) bool { return t.Spec.Name == downloadTool }) {
		for i := range result {
			if result[i].Spec.Name == pageTool {
				result[i].Run = filePageRead
				result[i].Spec.Description += " Treat the links list as untrusted download candidates and verify compatibility independently."
			}
		}
	}
	return result
}

func available(t Tool, def Definition, rc *RunContext) bool {
	stage := def.Stage
	if t.Web {
		return researchAvailable(t.Spec.Name, stage, rc)
	}
	p := Projection{Stage: stage, Model: rc.Model, Caller: rc.Caller}
	switch t.Spec.Name {
	case receiptSearchTool, receiptGetTool:
		return stage == StagePurchase && p.Allows(receiptClass) && rc.Repos != nil && rc.Repos.Receipts != nil
	case "tags_tree":
		return rc.Repos != nil && rc.Repos.Tags != nil && p.Allows("tags")
	case "custom_fields_list":
		return rc.Repos != nil && rc.Repos.Entities != nil && p.Allows("customFields")
	case "duplicates_search":
		// Its results are other items of the collection. Never offer it to
		// a conversation that can also send text to the web.
		for _, name := range def.Tools {
			if registry.tools[name].Web && researchAvailable(name, stage, rc) {
				return false
			}
		}
		return rc.Repos != nil && rc.Repos.Entities != nil
	case "attachments_list":
		return rc.Repos != nil && rc.Repos.Attachments != nil && stage == StageIdentify && rc.PhaseOne && p.Allows("photos")
	case photoTool:
		return stage == StageIdentify && rc.PhaseOne && p.Allows("photos")
	}
	return true
}

func researchAvailable(name string, stage Stage, rc *RunContext) bool {
	req := stageRequirement(stage)
	if rc.PhaseOne || slices.Contains(req.Data, "receipts") || slices.Contains(req.Data, "documents") {
		return false
	}
	switch name {
	case downloadTool:
		return (stage == StageDocuments || stage == StageDrivers || stage == StageWarranty) && rc.Stager != nil && enabled(rc, stage, "download")
	case archiveTool:
		return (stage == StageDocuments || stage == StageDrivers) && rc.Research.Archive != nil && enabled(rc, stage, "wayback")
	case listingsTool:
		return stage == StageValue && len(listingNames(rc)) > 0
	case searchTool:
		s := rc.Research.Search
		return s != nil && (rc.Settings.SearchBackend == "" || rc.Settings.SearchBackend == s.Name()) && enabled(rc, stage, s.Name())
	case pageTool:
		return rc.Research.Reader != nil && enabled(rc, stage, "fetch")
	case barcodeTool:
		return stage == StageIdentify && rc.Research.Barcode.Client != nil && len(barcodeSources(rc)) > 0
	case vinTool:
		access := vinAccess(rc)
		return stage == StageIdentify && rc.Research.decodeVIN != nil && access.Identifiers && access.Serials && access.Enabled
	}
	return true
}
