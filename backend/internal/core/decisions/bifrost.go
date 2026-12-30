package decisions

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/maximhq/bifrost/core/providers/cloudflare"
	"github.com/maximhq/bifrost/core/providers/openrouter"
	"github.com/maximhq/bifrost/core/providers/typesafe"
	"github.com/maximhq/bifrost/core/schemas"
)

func (c *client) managedScore(ctx context.Context, state string, paths, images []string, workers bool) ([]float64, error) {
	req := &schemas.BifrostDecisionRequest{Model: c.model.Model, Input: schemas.DecisionInput{Text: &state}}
	for i, path := range paths {
		req.Questions = append(req.Questions, schemas.DecisionQuestion{Name: schemas.Ptr(fmt.Sprintf("t%d", i)), Type: schemas.DecisionTypePredicate, Instructions: schemas.NewDecisionText(instructions(path))})
	}
	body, err := decisionBody(req, images, workers)
	if err != nil {
		return nil, ErrProvider
	}
	raw, err := c.dispatch(ctx, body)
	if err != nil {
		return nil, err
	}
	raw, err = answers(raw, workers)
	if err != nil {
		return nil, err
	}
	// Both endpoints speak Typesafe. Its converter orders and validates
	// probabilities, but ignores extra answers and top-level truncation.
	var reply struct {
		Truncated bool
		Answers   map[string]typesafe.TypesafeAnswer
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Truncated || len(reply.Answers) != len(paths) {
		return nil, ErrProvider
	}
	normalized, failure := typesafe.ToBifrostDecisionResponse(&typesafe.TypesafeDecisionResponse{Answers: reply.Answers}, req)
	if failure != nil {
		return nil, ErrProvider
	}
	out := make([]float64, len(paths))
	for i, a := range normalized.Answers {
		if a.Probability == nil {
			return nil, ErrProvider
		}
		out[i] = *a.Probability
	}
	return out, nil
}

func decisionBody(req *schemas.BifrostDecisionRequest, images []string, workers bool) ([]byte, error) {
	if workers {
		// Clef needs the original string state, not a list of text messages.
		native, err := cloudflare.ToCloudflareDecisionRequest(req)
		if err != nil {
			return nil, ErrProvider
		}
		native.Images = images
		return json.Marshal(native)
	}
	if len(images) > 0 {
		parts := []schemas.DecisionInputPart{{Type: schemas.DecisionInputPartTypeText, Text: schemas.NewDecisionText(*req.Input.Text)}}
		for _, url := range images {
			parts = append(parts, schemas.DecisionInputPart{Type: schemas.DecisionInputPartTypeImage, ImageURL: &url})
		}
		req.Input = schemas.DecisionInput{Messages: []schemas.DecisionInputMessage{{Role: "user", Content: schemas.DecisionInputContent{Parts: parts}}}}
	}
	native, err := openrouter.ToOpenRouterDecisionRequest(req)
	if err != nil {
		return nil, ErrProvider
	}
	return json.Marshal(struct {
		*openrouter.OpenRouterDecisionRequest
		Provider map[string]any `json:"provider"`
	}{native, map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}})
}
