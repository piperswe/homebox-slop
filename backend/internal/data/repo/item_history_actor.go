package repo

import (
	"context"

	"github.com/google/uuid"
)

// Actor kinds: who made a change.
const (
	ActorUser       = "user"
	ActorAPIKey     = "api_key"
	ActorEnrichment = "enrichment"
	ActorSystem     = "system"
)

// Actor origins: where a change came from.
const (
	OriginWeb        = "web"
	OriginAPI        = "api"
	OriginMCP        = "mcp"
	OriginEnrichment = "enrichment"
	OriginSystem     = "system"
)

// Actor is the principal recorded on every history row. Kind and Origin are
// separate: an API key used over MCP is kind api_key with origin mcp.
type Actor struct {
	Kind   string `json:"kind"`   // "user" | "api_key" | "enrichment" | "system"
	Origin string `json:"origin"` // "web" | "api" | "mcp" | "enrichment" | "system"
	// UserID is zero for system.
	UserID uuid.UUID `json:"userId,omitzero" extensions:"x-omitempty"`
	// Label is the display name captured when the change is written: the
	// user's name, or the API key's name.
	Label     string    `json:"label"`
	RunID     uuid.UUID `json:"runId,omitzero"     extensions:"x-omitempty"` // enrichment only
	AttemptID uuid.UUID `json:"attemptId,omitzero" extensions:"x-omitempty"` // enrichment only
}

type (
	actorCtxKey     struct{}
	noHistoryCtxKey struct{}
)

func defaultOrigin(kind string) string {
	switch kind {
	case ActorUser:
		return OriginWeb
	case ActorAPIKey:
		return OriginAPI
	case ActorEnrichment:
		return OriginEnrichment
	default:
		return OriginSystem
	}
}

// WithActor records who is making the changes done with ctx. An empty kind is
// system, and an empty origin is the usual one for the kind.
func WithActor(ctx context.Context, a Actor) context.Context {
	if a.Kind == "" {
		a.Kind = ActorSystem
	}
	if a.Origin == "" {
		a.Origin = defaultOrigin(a.Kind)
	}
	return context.WithValue(ctx, actorCtxKey{}, a)
}

// WithActorOrigin keeps the actor in ctx and changes where it came from.
func WithActorOrigin(ctx context.Context, origin string) context.Context {
	a := ActorFrom(ctx)
	a.Origin = origin
	return context.WithValue(ctx, actorCtxKey{}, a)
}

// ActorFrom returns the actor in ctx, or the system actor when there is none.
func ActorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorCtxKey{}).(Actor); ok {
		return a
	}
	return Actor{Kind: ActorSystem, Origin: OriginSystem}
}

// WithoutHistory makes writes done with ctx record no history. It is for
// backup restore, the demo seed and collection bootstrap, and nowhere else.
func WithoutHistory(ctx context.Context) context.Context {
	return context.WithValue(ctx, noHistoryCtxKey{}, true)
}

func historyDisabled(ctx context.Context) bool {
	off, _ := ctx.Value(noHistoryCtxKey{}).(bool)
	return off
}

// FixtureCtx is for tests that write fixtures straight through the ent
// client, outside a transaction. Such a write records no history; production
// code gets ErrHistoryNoTx instead.
func FixtureCtx(ctx context.Context) context.Context {
	return WithoutHistory(ctx)
}
