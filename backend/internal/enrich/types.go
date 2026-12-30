package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/types"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// Stage names a step of the enrichment graph.
type Stage = spec.Stage

// State describes a stage’s progress or result.
type State = spec.State

// Basis describes the support for a change.
type Basis = spec.Basis

// Source is the evidence attached to a proposed change.
type Source = spec.Evidence

// Evidence identifies material that supports a proposal.
type Evidence = spec.Evidence

// Change addresses an item field and optionally a specific row.
type Change = spec.Change

// Identity is the product record shared between stages.
type Identity = spec.Identity

// FileProposal describes an archive entry or labeled link.
type FileProposal = spec.FileProposal

// LineClaim assigns a receipt quantity to the item.
type LineClaim = spec.LineClaim

// Claims carries receipt associations between stages.
type Claims = spec.Claims

// Decision records the writer’s classifications.
type Decision = spec.Decision

// QuestionKind identifies a server-defined decision.
type QuestionKind = spec.QuestionKind

// ErrCeiling reports the enrichment limit that refused admission.
type ErrCeiling = repo.ErrCeiling

var (
	// ErrUnpriced refuses an unpriced attempt under a ceiling.
	ErrUnpriced = repo.ErrUnpriced
	// ErrNoModel means Identify could not resolve an assignment.
	ErrNoModel = errors.New("no model assigned")
)

// Choice describes a server-defined answer.
type Choice struct{ ID, Label string }

// Ask is a suggestion. The writer derives keys, wording and choices.
type Ask struct {
	Kind     QuestionKind `json:"kind"`
	Subject  string       `json:"subject"`
	Evidence []Evidence   `json:"evidence,omitempty"`
	Change   *Change      `json:"change,omitempty"`
}

// Result is an attempt's proposal before the writer classifies each change.
type Result struct {
	Recalls *spec.RecallCheck `json:"recalls,omitempty"`
	Facts   []ResearchFact    `json:"facts,omitempty"`

	Value        *ValueProposal        `json:"value,omitempty"`
	Warranty     *WarrantyProposal     `json:"warranty,omitempty"`
	Candidates   []uuid.UUID           `json:"candidates,omitempty"`
	Observations *Observations         `json:"-"`
	State        State                 `json:"state"`
	Reason       string                `json:"reason"`
	Changes      []Change              `json:"changes"`
	Files        []FileProposal        `json:"files"`
	Platforms    []spec.PlatformStatus `json:"platforms"`
	Asks         []Ask                 `json:"asks"`
	Notes        map[string]string     `json:"notes"`
	Claims       Claims                `json:"claims"`
	Identity     *Identity             `json:"identity,omitempty"`
}

// Limits bounds a stage conversation.
type Limits struct {
	MaxTurns int
	Timeout  time.Duration
}

// Inputs captures the evaluated snapshot. Extra contains generated or cached
// material that does not reopen a stage. ImageIDs parallel Images for auditing.
type Inputs struct {
	PrivateDigest string
	Text, Extra   string
	Images        [][]byte
	ImageIDs      []uuid.UUID
	// PhotoIDs lists every photo on the item, including those not sent as
	// Images, so adding or removing any one reopens the stage.
	SkippedReceipt  bool
	PhotoIDs        []uuid.UUID
	Values          map[string]json.RawMessage
	Revision        time.Time
	ReceiptRevision int64
}

// Model is the effective binding for this conversation.
type Model interface {
	Allows(class string) bool
	Converse(ctx context.Context, msgs []ai.Message, tools []ai.ToolSpec, require string) (ai.Turn, error)
}

var _ Model = ai.Binding{}

// Research holds only the adapters enabled for this attempt.
type Research struct {
	Listings []sources.ListingSource
	Archive  sources.Requester
	Search   sources.SearchBackend
	Reader   interface {
		Read(context.Context, string) (sources.Page, error)
	}
	Barcode productlookup.Config
	// decodeVIN captures the guarded client and VIN outside stage inputs.
	decodeVIN func(context.Context, sources.VINAccess) (sources.VINRecord, error)
}

// RunContext is scoped to one stage attempt. Item is already projected.
// Neither the original entity nor the observations belong here.
type RunContext struct {
	native     nativeInputs
	Mode       ConversationMode
	publicData map[string]json.RawMessage
	vinKey     string
	decodedVIN *sources.VINRecord
	lookups    []lookupFact
	photoCode  string

	value       ValueSnapshot
	researchDay types.Date
	warranty    warrantyInputs
	purchase    bool
	Currencies  *currencies.CurrencyRegistry
	FromCache   *ProductFindings
	settlement  *fileSettlement
	// collectionLeft is how many more bytes enrichment may archive in the
	// collection, read before each file plan. Nil means it was not read.
	collectionLeft *int64
	// filePolicy is the download policy the attempt researched under. The
	// writer publishes no file once the stored policy differs.
	filePolicy string
	Runtime    *ai.Runtime // seals and restores private photo observations
	Caller     repo.EnrichInitiator
	PhaseOne   bool
	// ResolveModel repeats the runner's authorized lookup on a revision conflict.
	ResolveModel func(context.Context) (Model, error)
	// Carry BindingChanged across both phases and any reprojected attempt.
	BindingChanged bool
	meter          *AttemptMeter

	GroupID, BatchID, RunID, AttemptID, EntityID, Token uuid.UUID
	Actor                                               repo.Actor
	Item                                                Inputs
	Identity                                            *Identity
	Claims                                              Claims
	Settings                                            repo.EnrichSettings
	Repos                                               *repo.AllRepos
	Research                                            Research
	Guard                                               Guard
	Stager                                              *sources.Stager
	Retrieved                                           *Retrieved
	Model                                               Model
	DryRun                                              bool
}

// ToolOutput pairs model-visible data with any images handed to the model.
type ToolOutput struct {
	Value    any
	Images   [][]byte
	ImageIDs []uuid.UUID
}

// Tool describes a callable stage capability.
type Tool struct {
	Private bool
	Spec    ai.ToolSpec
	Web     bool
	Run     func(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error)
}
