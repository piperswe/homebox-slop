package ai

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Extension names are exact, operator-approved paths. Even a wildcard-like
// mapping cannot admit provider routing, credentials, data or budget fields.
func reserved(name string) bool {
	key := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(name))
	switch key {
	case "api", "key", "apikey", "auth", "authorization", "authentication", "token", "secret", "credentials",
		"password", "header", "headers", "extraheaders", "endpoint", "url", "baseurl", "uri", "host", "proxy", "path",
		"routing", "route", "provider", "providers", "fallback", "fallbacks", "allowfallbacks", "model", "models",
		"deployment", "messages", "message", "input", "inputs", "instructions", "prompt", "documents", "query",
		"image", "images", "data", "content", "tools", "tool", "toolchoice", "functions", "functioncall",
		"responseformat", "output", "outputs", "schema", "jsonschema", "text", "format", "limits", "policy",
		"timeout", "retries", "maxretries", "maxattempts", "maxtokens", "maxoutputtokens", "maxcompletiontokens",
		"temperature", "dimensions", "truncation", "store", "stream", "user", "n", "budget", "maxcost", "zdr",
		"datacollection", "metadata", "servicetier", "previousresponseid", "conversation":
		return true
	}
	return false
}

func extensions(p Profile, g Grant) (map[string]any, error) {
	if p.Extensions == "" {
		return nil, nil
	}
	spec := g.Extensions[p.Operation]
	if len(p.Extensions) > 4096 || len(spec) == 0 || g.Provider != protocolOpenAI {
		return nil, ErrPolicy
	}
	if p.Operation != opChat && p.Operation != opResponses && p.Operation != opEmbed && p.Operation != opRerank {
		return nil, ErrInvalid
	}
	dec := json.NewDecoder(strings.NewReader(p.Extensions))
	dec.UseNumber()
	result, err := extensionObject(dec, spec, "", 0)
	if err != nil {
		return nil, err
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrInvalid
	}
	if _, exists := result["reasoning"]; exists && p.Reasoning != "" {
		return nil, ErrInvalid
	}
	return result, nil
}

func extensionObject(dec *json.Decoder, spec map[string]string, prefix string, depth int) (map[string]any, error) {
	if token, err := dec.Token(); err != nil || token != json.Delim('{') || depth >= 4 {
		return nil, ErrInvalid
	}
	out := map[string]any{}
	for dec.More() {
		tok, err := dec.Token()
		name, ok := tok.(string)
		if err != nil || !ok || !identifier.MatchString(name) || reserved(name) {
			return nil, ErrInvalid
		}
		if _, exists := out[name]; exists {
			return nil, ErrInvalid
		}
		path := prefix + name
		kind := spec[path]
		if kind == "object" {
			child, err := extensionObject(dec, spec, path+".", depth+1)
			if err != nil {
				return nil, err
			}
			out[name] = child
			continue
		}
		v, err := dec.Token()
		if err != nil || !extensionScalar(v, kind) {
			return nil, ErrInvalid
		}
		out[name] = v
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return nil, ErrInvalid
	}
	return out, nil
}

func extensionScalar(v any, kind string) bool {
	switch value := v.(type) {
	case string:
		return kind == "string" && len(value) <= 512
	case json.Number:
		_, err := value.Float64()
		return kind == "number" && err == nil
	case bool:
		return kind == "boolean"
	}
	return false
}
