// Package ai implements collection-scoped inference administration.
package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/providers/openai"
	"github.com/maximhq/bifrost/core/schemas"
)

var errProtocol = errors.New("invalid provider response")

// sdkAccount is single-use. Only the loopback capability goes to the SDK.
// The real credential, destination and admission decision stay in Homebox.
type sdkAccount struct {
	base, token string
	seconds     int
}

// sdkSeconds rounds up, because the SDK treats zero as its own default.
func sdkSeconds(limit time.Duration) int {
	return max(1, int((limit+time.Second-1)/time.Second))
}

var _ schemas.Account = sdkAccount{}

func (a sdkAccount) GetConfiguredProviders() ([]schemas.ModelProvider, error) {
	return []schemas.ModelProvider{schemas.OpenAI}, nil
}
func (a sdkAccount) GetKeysForProvider(_ context.Context, provider schemas.ModelProvider) ([]schemas.Key, error) {
	if provider != schemas.OpenAI {
		return nil, errProtocol
	}
	return []schemas.Key{{ID: "relay", Name: "relay", Value: *schemas.NewSecretVar(a.token), Models: schemas.WhiteList{"*"}, Weight: 1}}, nil
}
func (a sdkAccount) GetConfigForProvider(provider schemas.ModelProvider) (*schemas.ProviderConfig, error) {
	if provider != schemas.OpenAI {
		return nil, errProtocol
	}
	return &schemas.ProviderConfig{
		NetworkConfig:            schemas.NetworkConfig{BaseURL: a.base, DefaultRequestTimeoutInSeconds: max(1, a.seconds), MaxRetries: 0, MaxConnsPerHost: 1},
		ConcurrencyAndBufferSize: schemas.ConcurrencyAndBufferSize{Concurrency: 1, BufferSize: 1},
		CustomProviderConfig:     &schemas.CustomProviderConfig{BaseProviderType: schemas.OpenAI},
		Logger:                   bifrost.NewNoOpLogger(),
	}, nil
}

const (
	opList      = "models"
	opEmbed     = "embeddings"
	opChat      = "chat/completions"
	opResponses = "responses"
	opRerank    = "rerank"
)

type wireResult struct {
	status int
	body   []byte
	err    error
	// detail says why the provider refused, in the words of diagnose.
	detail string
}

// sdkRequest accepts only requests built by our adapters. The relay verifies
// the complete wire request, then invokes a closed-over, destination-bound send.
// No client-controlled URL, headers or bytes are forwarded from the listener.
// Retain the original response so validation can detect missing fields and
// private model IDs are never rewritten by Bifrost's provider-prefix parser.
// limit bounds the whole exchange, including the SDK's own client timeout.
func sdkRequest(ctx context.Context, op, model string, payload []byte, limit time.Duration, send func(context.Context) wireResult) wireResult {
	failed := wireResult{err: errProtocol}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return failed
	}
	account := sdkAccount{base: "http://" + listener.Addr().String(), token: rand.Text(), seconds: sdkSeconds(limit)}
	method := http.MethodPost
	if op == opList {
		method = http.MethodGet
	}
	results := make(chan wireResult, 1)
	var used atomic.Bool
	server := http.Server{ReadTimeout: 5 * time.Second, ReadHeaderTimeout: 2 * time.Second, MaxHeaderBytes: 8192,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method || r.RequestURI != "/v1/"+op || r.Header.Get("Authorization") != "Bearer "+account.token {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, int64(len(payload))+1))
			if err != nil || !bytes.Equal(raw, payload) || !used.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			res := send(ctx)
			results <- res
			w.Header().Set("Content-Type", "application/json")
			if res.err != nil || res.status != http.StatusOK {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write(res.body)
		})}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close(); _ = listener.Close() }()
	client, err := bifrost.Init(ctx, schemas.BifrostConfig{Account: account, Logger: bifrost.NewNoOpLogger(), InitialPoolSize: 1})
	if err != nil {
		return failed
	}
	defer client.Shutdown()
	bc, stop := schemas.NewBifrostContextWithCancel(ctx)
	defer stop()
	valid := invokeSDK(bc, client, op, model, payload)
	accept := func(res wireResult) wireResult {
		if !valid && res.status == http.StatusOK && res.err == nil {
			return failed
		}
		return res
	}
	select {
	case res := <-results:
		return accept(res)
	default:
	}
	if used.Load() {
		// The SDK can give up a moment before the deadline it was handed.
		// The relay's send is still bound to ctx and reports the real cause.
		select {
		case res := <-results:
			return accept(res)
		case <-ctx.Done():
		}
		// The send stops with ctx and then settles what it was charged. Its
		// caller reads that bill, so it waits for the settlement to end.
		select {
		case res := <-results:
			return accept(res)
		case <-time.After(settleWindow + time.Second):
		}
	}
	if ctx.Err() != nil {
		return wireResult{err: ctx.Err()}
	}
	return failed
}

func invokeSDK(ctx *schemas.BifrostContext, client *bifrost.Bifrost, op, model string, body []byte) bool {
	if op == opList {
		_, err := client.ListModelsRequest(ctx, &schemas.BifrostListModelsRequest{Provider: schemas.OpenAI, Unfiltered: true})
		return err == nil
	}
	var header struct{ Model string }
	if model == "" || json.Unmarshal(body, &header) != nil || header.Model != model {
		return false
	}
	// Preserve provider-specific options and the exact, approved model ID.
	ctx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)
	switch op {
	case opEmbed:
		var in openai.OpenAIEmbeddingRequest
		if json.Unmarshal(body, &in) != nil {
			return false
		}
		req := in.ToBifrostEmbeddingRequest(ctx)
		req.Provider, req.Model, req.RawRequestBody, req.Fallbacks = schemas.OpenAI, model, body, nil
		_, err := client.EmbeddingRequest(ctx, req)
		return err == nil
	case opChat:
		var in openai.OpenAIChatRequest
		if json.Unmarshal(body, &in) != nil {
			return false
		}
		req := in.ToBifrostChatRequest(ctx)
		req.Provider, req.Model, req.RawRequestBody, req.Fallbacks = schemas.OpenAI, model, body, nil
		_, err := client.ChatCompletionRequest(ctx, req)
		return err == nil
	case opResponses:
		var in openai.OpenAIResponsesRequest
		if json.Unmarshal(body, &in) != nil {
			return false
		}
		req := in.ToBifrostResponsesRequest(ctx)
		req.Provider, req.Model, req.RawRequestBody, req.Fallbacks = schemas.OpenAI, model, body, nil
		_, err := client.ResponsesRequest(ctx, req)
		return err == nil
	case opRerank:
		// Decode only what the SDK validates. Its own request type reads
		// "provider" as a provider name, which rejects a routing object.
		var in struct {
			Query     string
			Documents []schemas.RerankDocument
		}
		if json.Unmarshal(body, &in) != nil {
			return false
		}
		for i, doc := range in.Documents {
			// The SDK refuses blank documents. The relay still requires the
			// original bytes, so this placeholder never reaches the provider.
			if strings.TrimSpace(doc.Text) == "" && len(doc.Data) == 0 {
				in.Documents[i].Text = "-"
			}
		}
		req := &schemas.BifrostRerankRequest{Provider: schemas.OpenAI, Model: model, Query: in.Query, Documents: in.Documents, RawRequestBody: body}
		_, err := client.RerankRequest(ctx, req)
		return err == nil
	}
	return false
}
