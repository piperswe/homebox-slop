package ai

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/sysadminsmedia/homebox/backend/internal/ai/probeimage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

// A schema-only response cannot demonstrate that the endpoint read an image.
func (b Binding) testReceipt(ctx context.Context) error {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n)
	task := docextract.Task{Name: "receipt_probe", Instructions: "Read the six digits in the image as a string, including any leading zeros.",
		Schema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"code"}, "properties": map[string]any{"code": map[string]string{"type": "string"}}},
		Validate: func(raw json.RawMessage, _ []docextract.Page) error {
			var reply map[string]string
			if json.Unmarshal(raw, &reply) != nil || len(reply) != 1 || reply["code"] != code {
				return docextract.ErrOutput
			}
			return nil
		}}
	_, err = b.Extractor().Extract(ctx, task, []docextract.Page{{Number: 1, JPEG: probeimage.Draw(code)}})
	return err
}
