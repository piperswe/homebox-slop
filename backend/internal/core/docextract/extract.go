// Package docextract prepares bounded document pages and validates structured model replies.
package docextract

import (
	"context"
	"encoding/json"
)

// Task defines the wire schema, instructions and validator for a single extraction.
type Task struct {
	Name         string
	Instructions string
	Schema       any
	Validate     func(json.RawMessage, []Page) error
}

// Extractor returns the validated content without its transport envelope.
type Extractor interface {
	Extract(context.Context, Task, []Page) (json.RawMessage, error)
}
