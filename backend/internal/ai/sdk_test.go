package ai

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stretchr/testify/require"
)

func TestSDKWire(t *testing.T) {
	for _, tc := range []struct{ op, input, response string }{
		{opList, "", `{"object":"list","data":[{"id":"openai/Private/One","object":"model"}]}`},
		{opEmbed, `"input":["test"],"dimensions":2`, `{"data":[{"index":0,"embedding":[1,0]}],"usage":{"total_tokens":2}}`},
		{opChat, `"messages":[{"role":"user","content":"test"}]`, `{"choices":[{"index":0,"message":{"role":"assistant","content":"test"}}]}`},
		{opResponses, `"input":"test"`, `{"id":"resp_1","object":"response","status":"completed","output":[]}`},
		{opRerank, `"documents":["a",""],"provider":{"allow_fallbacks":false,"data_collection":"deny","zdr":true},"query":"test","top_n":2`, `{"id":"gen-1","model":"rerank","provider":"Cohere","results":[{"index":0,"relevance_score":0.9},{"index":1,"relevance_score":0.1}],"usage":{"cost":0.000025,"search_units":1}}`},
	} {
		t.Run(tc.op, func(t *testing.T) {
			t.Parallel()
			for _, model := range []string{"openai/Private/One", "Customer/CaseSensitive"} {
				var body []byte
				if tc.input != "" {
					body = []byte(`{"model":"` + model + `",` + tc.input + `}`)
				}
				var calls atomic.Int32
				result := sdkRequest(t.Context(), tc.op, model, body, 60*time.Second, func(context.Context) wireResult {
					calls.Add(1)
					return wireResult{status: 200, body: []byte(tc.response)}
				})
				require.Equal(t, int32(1), calls.Load())
				require.NoError(t, result.err)
				require.Equal(t, tc.response, string(result.body))
				require.False(t, schemas.IsKnownProvider("Customer"))
				for _, p := range schemas.StandardProviders {
					require.True(t, schemas.IsKnownProvider(string(p)))
				}
			}
		})
	}
}

func TestSDKSingleAttempt(t *testing.T) {
	var calls atomic.Int32
	result := sdkRequest(t.Context(), opList, "", nil, 60*time.Second, func(context.Context) wireResult {
		calls.Add(1)
		return wireResult{status: 429}
	})
	require.Equal(t, 429, result.status)
	require.Equal(t, int32(1), calls.Load())
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	result = sdkRequest(ctx, opList, "", nil, 60*time.Second, func(c context.Context) wireResult {
		<-c.Done()
		return wireResult{err: c.Err()}
	})
	require.Error(t, result.err)
}

func TestSDKRequest_HonoursLimit(t *testing.T) {
	slow := func(c context.Context) wireResult {
		select {
		case <-c.Done():
			return wireResult{err: c.Err()}
		case <-time.After(150 * time.Millisecond):
			return wireResult{status: 200, body: []byte(`{"object":"list","data":[]}`)}
		}
	}
	result := sdkRequest(t.Context(), opList, "", nil, 50*time.Millisecond, slow)
	require.ErrorIs(t, result.err, context.DeadlineExceeded)
	result = sdkRequest(t.Context(), opList, "", nil, 500*time.Millisecond, slow)
	require.NoError(t, result.err)
	// The SDK's own timeout is whole seconds and is never zero.
	require.Equal(t, 1, sdkSeconds(50*time.Millisecond))
	require.Equal(t, 60, sdkSeconds(60*time.Second))
	require.Equal(t, 300, sdkSeconds(5*time.Minute))
}
