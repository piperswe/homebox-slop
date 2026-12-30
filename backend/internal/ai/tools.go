package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // Register GIF originals.
	"image/jpeg"
	_ "image/png" // Register PNG originals.
	"regexp"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Register stored thumbnails.
)

// ToolSpec is built by Homebox code. Owners and operators cannot define tools.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema object
}

// ToolCall is one function call the model asked for.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// Message is one entry of a conversation in a provider-neutral form.
type Message struct {
	Role   string // "system" | "user" | "assistant" | "tool"
	Text   string
	Images [][]byte          // user role only; any stored format, sent as JPEG
	Calls  []ToolCall        // assistant role
	CallID string            // tool role
	Opaque []json.RawMessage // provider items to replay verbatim (Responses only)
}

// Turn is one model reply with its measured usage.
type Turn struct {
	Text       string
	Calls      []ToolCall
	Opaque     []json.RawMessage
	Input      int64
	Output     int64
	CostMicros int64
	CostKnown  bool
}

const (
	// ToolTurnTimeout bounds one turn. The connection timeout bounds it further.
	ToolTurnTimeout = 5 * time.Minute
	// MaxTurnImages counts every image in the request, because earlier
	// messages are sent, and charged, again on each turn.
	MaxTurnImages = 6
	// ImageEdge is the longest side an image is sent with, in pixels.
	ImageEdge = 1568

	maxTools       = 32
	maxImageBytes  = 32 << 20
	maxImagePixels = 64 << 20
	framingTokens  = 4096

	keyModel       = "model"
	keyImageURL    = "image_url"
	keyContent     = "content"
	keyFunction    = "function"
	keyDescription = "description"

	roleSystem    = "system"
	roleUser      = "user"
	roleAssistant = "assistant"
	roleTool      = "tool"
)

// ErrUsage reports a provider that charged more than the reservation, which
// is an upper bound for any provider that honours the request's limits.
var ErrUsage = errors.New("provider reported more usage than the request allowed")

var toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type ceilingKey struct{}

// WithCeiling tells the AI layer that the caller enforces a monetary ceiling
// of its own. An unpriced profile and an unbounded photo are then refused
// even when no AI spending limit is set.
func WithCeiling(ctx context.Context) context.Context {
	return context.WithValue(ctx, ceilingKey{}, true)
}

func underCeiling(ctx context.Context) bool {
	on, _ := ctx.Value(ceilingKey{}).(bool)
	return on
}

func jsonObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 1 && trimmed[0] == '{' && json.Valid(trimmed)
}

func validTools(tools []ToolSpec, require string) bool {
	if len(tools) > maxTools {
		return false
	}
	seen := map[string]bool{}
	for _, tool := range tools {
		if !toolName.MatchString(tool.Name) || seen[tool.Name] || !jsonObject(tool.Parameters) {
			return false
		}
		seen[tool.Name] = true
	}
	return require == "" || seen[require]
}

func validMessages(msgs []Message) (images int, ok bool) {
	if len(msgs) == 0 {
		return 0, false
	}
	for _, m := range msgs {
		user, assistant, tool := m.Role == roleUser, m.Role == roleAssistant, m.Role == roleTool
		if !user && !assistant && !tool && m.Role != roleSystem {
			return 0, false
		}
		if len(m.Images) > 0 && !user || len(m.Calls) > 0 && !assistant || len(m.Opaque) > 0 && !assistant || (m.CallID != "") != tool {
			return 0, false
		}
		for _, call := range m.Calls {
			if call.ID == "" || !toolName.MatchString(call.Name) || !jsonObject(call.Arguments) {
				return 0, false
			}
		}
		images += len(m.Images)
	}
	return images, true
}

// turnImage decodes any stored photo and renders it again as a JPEG no
// longer than ImageEdge, upright, with no metadata.
func turnImage(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxImageBytes {
		return nil, ErrInvalid
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxImagePixels/int64(cfg.Height) {
		return nil, ErrInvalid
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalid
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if edge := max(w, h); edge > ImageEdge {
		w, h = max(1, w*ImageEdge/edge), max(1, h*ImageEdge/edge)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var out image.Image = dst
	if meta, err := imagemeta.Decode(bytes.NewReader(data)); err == nil {
		out = utils.ApplyOrientation(dst, uint16(meta.IFD0.Orientation))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}); err != nil {
		return nil, ErrInvalid
	}
	return buf.Bytes(), nil
}

func imageURL(jpeg []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
}

// Converse sends one model turn. require names a tool the model must call, or "".
// With an error the turn holds no reply, only what the attempts cost.
// The caller owns the loop, the tools and what the messages contain.
func (b Binding) Converse(ctx context.Context, msgs []Message, tools []ToolSpec, require string) (Turn, error) {
	op := b.profile.Operation
	codec, ok := turnCodecs[op]
	if !enrichFeature(b.feature) || !ok {
		return Turn{}, ErrPolicy
	}
	images, ok := validMessages(msgs)
	if !ok || !validTools(tools, require) || images > MaxTurnImages || b.profile.OutputLimit < 1 {
		return Turn{}, ErrInvalid
	}
	if images > 0 && (!b.Allows(FeaturePhotos) || !b.profile.Vision) {
		return Turn{}, ErrInvalid
	}
	prepared := make([]Message, len(msgs))
	var inline int64
	for i, m := range msgs {
		prepared[i] = m
		prepared[i].Images = make([][]byte, len(m.Images))
		for j, data := range m.Images {
			jpeg, err := turnImage(data)
			if err != nil {
				return Turn{}, fmt.Errorf("messages[%d].images[%d]: %w", i, j, err)
			}
			prepared[i].Images[j] = jpeg
			inline += int64(base64.StdEncoding.EncodedLen(len(jpeg)))
		}
	}
	raw, err := b.body(codec.request(b.profile, prepared, tools, require))
	if err != nil {
		return Turn{}, err
	}
	endpoint, err := b.endpoint()
	if err != nil {
		return Turn{}, err
	}
	var paid tally
	reply, err := b.request(ctx, outbound{operation: op, endpoint: endpoint, sdk: b.viaSDK(), payload: raw, paid: &paid, limit: 16 << 20,
		timeout: ToolTurnTimeout, converse: true, textBytes: int64(len(raw)) - inline, images: images}, nil)
	// What was charged is reported with a failure too, so a caller keeping
	// its own ceiling can count a turn it cannot use.
	spent := Turn{CostMicros: paid.cost, CostKnown: paid.known}
	if err != nil {
		return spent, err
	}
	m := measure(reply, false)
	spent.Input, spent.Output = max(0, m.input), max(0, m.output)
	turn, err := codec.reply(reply)
	if err != nil {
		return spent, err
	}
	turn.CostMicros, turn.CostKnown = spent.CostMicros, spent.CostKnown
	turn.Input, turn.Output = spent.Input, spent.Output
	return turn, nil
}

// turnCodec is one wire format: how a turn is asked for and how it is read.
type turnCodec struct {
	request func(Profile, []Message, []ToolSpec, string) map[string]any
	reply   func([]byte) (Turn, error)
}

var turnCodecs = map[string]turnCodec{
	opChat:      {chatTurn, chatReply},
	opResponses: {responsesTurn, responsesReply},
}

// toolArguments accepts the JSON text a provider returns for a call. An
// empty string is how some providers spell a call with no arguments.
func toolArguments(text string) (json.RawMessage, bool) {
	if strings.TrimSpace(text) == "" {
		return json.RawMessage(`{}`), true
	}
	raw := json.RawMessage(text)
	return raw, jsonObject(raw)
}
