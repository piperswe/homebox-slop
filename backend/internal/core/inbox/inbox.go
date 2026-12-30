// Package inbox describes the actions waiting for a collection member.
package inbox

import (
	"time"

	"github.com/google/uuid"
)

// Action describes a button and the choice ID sent when answering a question.
type Action struct {
	ID    string `json:"id"`
	Label string `json:"label"` // i18n key
	Kind  string `json:"kind"`  // "answer" | "open" | "rerun" | "dismiss"
	Href  string `json:"href,omitempty"`
}

// Evidence links to a source the caller may see.
type Evidence struct {
	Label        string     `json:"label"`
	URL          string     `json:"url,omitempty"`
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
}

// Entry represents one outstanding question or failure.
type Entry struct {
	ID           string     `json:"id"` // "<source>:<uuid>"
	Source       string     `json:"source"`
	ItemID       *uuid.UUID `json:"itemId,omitempty"`
	ItemName     string     `json:"itemName"`
	RequiresNote bool       `json:"requiresNote,omitempty"`
	Statement    string     `json:"statement"`
	Detail       string     `json:"detail,omitempty"`
	Evidence     []Evidence `json:"evidence"`
	Actions      []Action   `json:"actions"` // one to five
	At           time.Time  `json:"at"`
}
