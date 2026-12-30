package enrich

import (
	"encoding/json"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
)

const (
	searchTool  = "web_search"
	barcodeTool = "barcode_lookup"
	serialClass = "serials"
	photoTool   = "photo_full"
	itemTool    = "item_read"
	pageTool    = "page_read"
	vinTool     = "vin_decode"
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
		{Spec: toolSpec(itemTool, "Read the projected item.", ""), Run: itemRead},
		{Spec: toolSpec("tags_tree", "List collection tags and parent IDs.", ""), Run: tagsTree},
		{Spec: toolSpec("custom_fields_list", "List available custom field names.", ""), Run: customFields},
		{Spec: toolSpec("attachments_list", "List item photo IDs.", ""), Run: attachmentsList},
		{Spec: toolSpec("duplicates_search", "Find items with a matching name or model.", "query"), Run: duplicatesSearch},
		{Spec: toolSpec(photoTool, "Inspect one original item photo by ID.", "id"), Run: photoFull},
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
		if !ok || !available(t, def.Stage, rc) {
			continue
		}
		t.Spec.Parameters = slices.Clone(t.Spec.Parameters)
		result = append(result, t)
	}
	return result
}

func available(t Tool, stage Stage, rc *RunContext) bool {
	if t.Web {
		return researchAvailable(t.Spec.Name, stage, rc)
	}
	p := Projection{Stage: stage, Model: rc.Model, Caller: rc.Caller}
	switch t.Spec.Name {
	case "tags_tree":
		return rc.Repos != nil && rc.Repos.Tags != nil && p.Allows("tags")
	case "custom_fields_list":
		return rc.Repos != nil && rc.Repos.Entities != nil && p.Allows("customFields")
	case "duplicates_search":
		// Its results are other items of the collection. Never offer it to
		// a conversation that can also send text to the web.
		return rc.Repos != nil && rc.Repos.Entities != nil && !researchAvailable(searchTool, stage, rc) && !researchAvailable(pageTool, stage, rc)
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
