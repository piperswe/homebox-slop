package tools

import (
	"context"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
)

func captureTools(env *Env) []ToolDef {
	selection := func() map[string]any {
		return map[string]any{
			"id":                     propSafeID("Item UUID"),
			garageImportAttachmentID: propSafeID("Original attachment on the same item"),
			"documentId":             propSafeID("Indexed Garage document on this item, with original in the same collection"),
			"task":                   propEnum("Capture task", "invoice", "odometer"),
			"model":                  propStr("Server-allowed model, or omit to preview the task default"),
			"pages": map[string]any{
				"type": "array", keyItems: map[string]any{"type": "integer", "minimum": 1, "maximum": 40}, "maxItems": 6,
			},
		}
	}
	run := selection()
	run["token"] = propStr("Exact, current preview token")
	run["provider"] = propStr("Exact destination from the preview")
	run["consent"] = propBool("True only after the user approves the destination, model and selected pages")
	prepareSchema := schemaObj(run, "id", "task", "model", "pages", "provider", "token", "consent")
	prepareSchema["anyOf"] = []any{
		map[string]any{requiredKey: []string{garageImportAttachmentID}},
		map[string]any{requiredKey: []string{"documentId"}},
	}
	return []ToolDef{
		{
			Name: "vehicles_preview_capture", Write: true,
			Description: "Prepare a local preview for a PDF or photo. Provide an attachmentId or an indexed documentId. Show the exact destination, model and pages to the user before asking for consent.",
			InputSchema: schemaObj(selection(), "id", "task"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, itemID, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := captureToolInput[services.CaptureSelection](args, garageImportAttachmentID, "documentId", "task", "model", "pages")
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.PreviewCapture(auth, itemID, in)
			},
		},
		{
			Name: "vehicles_prepare_capture", Write: true,
			Description: "With explicit user consent to the current preview, send the selected content to the previewed capture model. Repeat the documentId for a document-backed preview. Returns a draft reference for review in Garage. No history is written.",
			InputSchema: prepareSchema,
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, itemID, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := captureToolInput[services.CaptureRun](args, garageImportAttachmentID, "documentId", "task", "model", "pages", "provider", "token", "consent")
				if err != nil {
					return nil, err
				}
				draft, err := env.Services.Garage.RunCapture(auth, itemID, in, time.Now())
				return draft.CaptureDraftSummary, err
			},
		},
		{
			Name: "vehicles_prepare_capture_csv", Write: true,
			Description: "Dry-run a CSV locally and return a Garage review draft reference. Provide an attachmentId or an indexed documentId. Use the Homebox CSV template headers or provide a column mapping.",
			InputSchema: schemaObj(map[string]any{
				"id":                     propSafeID("Item UUID"),
				garageImportAttachmentID: propSafeID("CSV attachment on the same item"),
				"documentId":             propSafeID("Indexed Garage document on this item, with original in the same collection"),
				"mapping":                map[string]any{"type": "object", "maxProperties": 11, schemaKeyAdditionalProperties: map[string]any{"type": "string"}},
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, itemID, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := captureToolInput[services.CaptureCSVInput](args, garageImportAttachmentID, "documentId", "mapping")
				if err != nil {
					return nil, err
				}
				draft, err := env.Services.Garage.PrepareCaptureCSV(auth, itemID, in, time.Now())
				return draft.CaptureDraftSummary, err
			},
		},
	}
}

func captureToolInput[T any](args map[string]any, keys ...string) (T, error) {
	input := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := args[key]; ok {
			input[key] = value
		}
	}
	return decodeUsagePayload[T](map[string]any{"selection": input}, "selection")
}
