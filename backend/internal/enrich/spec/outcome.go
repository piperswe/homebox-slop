package spec

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

// Basis describes why a proposed change is supported.
type Basis string

// QuestionKind identifies the decision requested from a member.
type QuestionKind string

// The server chooses the question kind and derives its actions.
const (
	QuestionOverwrite        QuestionKind = "overwrite"
	QuestionRename           QuestionKind = "rename"
	QuestionMoveAIResearched QuestionKind = "move_ai_researched"
	QuestionNewTag           QuestionKind = "new_tag"
	QuestionDuplicate        QuestionKind = "duplicate"
	QuestionPackaging        QuestionKind = "packaging"
	QuestionReceiptChoice    QuestionKind = "receipt_choice"
	QuestionProfile          QuestionKind = "profile"
	QuestionValueNote        QuestionKind = "value_note"
)

// Valid reports whether the kind has server-defined semantics.
func (k QuestionKind) Valid() bool {
	switch k {
	case QuestionOverwrite, QuestionRename, QuestionMoveAIResearched, QuestionNewTag, QuestionDuplicate, QuestionPackaging, QuestionReceiptChoice, QuestionValueNote, QuestionProfile:
		return true
	}
	return false
}

// Evidence identifies a retrieved source, held item field or attachment, or limitation.
type Evidence struct {
	Kind         string     `json:"kind"`
	Field        string     `json:"field,omitempty"`
	URL          string     `json:"url,omitempty"`
	Title        string     `json:"title,omitempty"`
	FetchedAt    *time.Time `json:"fetchedAt,omitempty"`
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
	ReceiptID    *uuid.UUID `json:"receiptId,omitempty"`
	Note         string     `json:"note,omitempty"`
}

// Change addresses a field and optionally a particular custom field row.
type Change struct {
	Field  string          `json:"field"`
	Ref    uuid.UUID       `json:"ref,omitzero"`
	Value  json.RawMessage `json:"value"`
	Basis  Basis           `json:"basis"`
	Source Evidence        `json:"source"`
	Note   string          `json:"note,omitempty"`
}

// DecisionChange includes the reason for the writer's classification.
type DecisionChange struct {
	Change
	Reason string `json:"reason,omitempty"`
}

// FileProposal describes a proposed archive entry or a link with a blocker.
type FileProposal struct {
	Handle   string   `json:"handle,omitempty"`
	Category string   `json:"category,omitempty"`
	Title    string   `json:"title,omitempty"`
	Version  string   `json:"version,omitempty"`
	Platform string   `json:"platform,omitempty"`
	Blocker  string   `json:"blocker,omitempty"`
	Page     string   `json:"page,omitempty"`
	Source   Evidence `json:"source"`
}

// PurchaseAllocation records a whole-unit claim, including simulated decisions.
type PurchaseAllocation struct {
	LineID      uuid.UUID `json:"lineId"`
	Quantity    int64     `json:"quantity"`
	AmountMinor int64     `json:"amountMinor"`
	Extra       int64     `json:"extra"`
}

// VehicleTuple names a model year without identifying a particular vehicle.
type VehicleTuple struct {
	Make  string `json:"make"`
	Model string `json:"model"`
	Year  int    `json:"year"`
}

// RecallCheck binds possible campaigns to the vehicle tuple used for the request.
type RecallCheck struct {
	Vehicle VehicleTuple     `json:"vehicle"`
	Rows    []sources.Recall `json:"rows"`
}

// Decision records the same classifications for simulated and real writes.
type Decision struct {
	Recalls   *RecallCheck        `json:"recalls,omitempty"`
	Purchase  *PurchaseAllocation `json:"purchase,omitempty"`
	Applied   []DecisionChange    `json:"applied"`
	Agreed    []DecisionChange    `json:"agreed"`
	Asked     []DecisionChange    `json:"asked"`
	Rejected  []DecisionChange    `json:"rejected"`
	Files     []FileOutcome       `json:"files"`
	Platforms []PlatformStatus    `json:"platforms"`
	Simulated bool                `json:"simulated"`
}

// Conflict limits identity disagreements to the field and its two values.
type Conflict struct{ Field, Current, Proposed string }

// Identity carries product details across stages without serial numbers or VINs.
type Identity struct {
	Brand, Model, Variant, PartNumber, ProductCode, Category string
	Level                                                    string
	FamilySharesDrivers                                      bool
	SettlingMarking                                          string
	Confidence                                               float64
	Conflicts                                                []Conflict
	ManufacturerDomain                                       string
	// Basis is set by the writer, never by a model: a digest of the item's
	// manufacturer and model as they stood when the identity settled.
	Basis string `json:"Basis,omitempty"`
}

// LineClaim assigns a quantity of one receipt line to the item.
type LineClaim struct {
	LineID   uuid.UUID `json:"lineId"`
	Quantity float64   `json:"quantity"`
}

// Claims carries typed receipt associations between stages.
type Claims []LineClaim

// StageResult supplies the persisted decision and state to BuildOutcome.
type StageResult struct {
	Stage         Stage
	State         State
	Reason, Level string
	Decision      Decision
}

// StageOutcome is the member-facing result for one stage.
type StageOutcome struct {
	Recalls *RecallCheck `json:"recalls,omitempty"`
	Stage   Stage        `json:"stage"`
	State   State        `json:"state"`
	Reason  string       `json:"reason"`
	Level   string       `json:"level,omitempty"`
}

// Outcome summarizes the run without duplicating ledger amounts.
type Outcome struct {
	Agreed    int            `json:"agreed,omitempty"`
	Different int            `json:"different,omitempty"`
	Rejected  int            `json:"rejected,omitempty"`
	Stages    []StageOutcome `json:"stages"`
	Applied   int            `json:"applied"`
	Questions int            `json:"questions"`
	Files     int            `json:"files"`
	Links     int            `json:"links"`
	Summary   string         `json:"summary"`
}

// BuildOutcome projects counts, never the underlying proposed values.
func BuildOutcome(stages []StageResult) Outcome {
	var o Outcome
	byStage := map[Stage]StageResult{}
	for _, s := range stages {
		byStage[s.Stage] = s
	}
	for _, name := range Stages() {
		s := byStage[name]
		if s.State == "" {
			s.State = StateBlocked
		}
		if s.Reason == "" && s.State != StateVerified {
			s.Reason = string(s.State)
		}
		o.Stages = append(o.Stages, StageOutcome{s.Decision.Recalls, name, s.State, s.Reason, s.Level})
		if s.Decision.Simulated {
			o.Agreed += len(s.Decision.Agreed)
			o.Different += len(s.Decision.Applied) + len(s.Decision.Asked)
			o.Rejected += len(s.Decision.Rejected)
		}
		o.Applied += len(s.Decision.Applied)
		o.Questions += len(s.Decision.Asked)
		for _, f := range s.Decision.Files {
			if f.Skipped != "" {
				continue
			}
			if f.Link {
				o.Links++
			} else {
				o.Files++
			}
		}
	}
	o.Summary = fmt.Sprintf("%d applied, %d questions, %d files", o.Applied, o.Questions, o.Files)
	if o.Links > 0 {
		o.Summary += fmt.Sprintf(", %d links", o.Links)
	}
	return o
}
