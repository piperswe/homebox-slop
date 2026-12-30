package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SearchHit is a result preview. The URL still needs a successful read for evidence.
type SearchHit struct{ Title, URL, Snippet string }

// SearchBackend queries a configured provider with a bounded result count.
type SearchBackend interface {
	Name() string
	CostMicros() int64
	Search(ctx context.Context, query string, limit int) ([]SearchHit, error)
}

type search struct {
	name, endpoint string
	client         Requester
	secrets        Secrets
	request        func(string, int) any
	decode         func([]byte) ([]SearchHit, error)
}

func (s search) Name() string { return s.name }
func (s search) CostMicros() int64 {
	for _, info := range Catalog() {
		if info.Name == s.name {
			return info.PriceMicros
		}
	}
	return 0
}

func post(ctx context.Context, client Requester, secrets Secrets, name, endpoint string, payload any) ([]byte, error) {
	if secrets == nil {
		return nil, fmt.Errorf("%s needs a key", name)
	}
	key, err := secrets.Secret(ctx, name)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(key) == "" {
		return nil, fmt.Errorf("%s needs a key", name)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(name, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%s key was refused", name)
	case http.StatusTooManyRequests:
		return nil, ErrBusy
	case http.StatusOK:
		return io.ReadAll(resp.Body)
	default:
		return nil, fmt.Errorf("%s returned HTTP %d", name, resp.StatusCode)
	}
}

func (s search) Search(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	limit = max(1, min(limit, 10))
	data, err := post(ctx, s.client, s.secrets, s.name, s.endpoint, s.request(query, limit))
	if err != nil {
		return nil, err
	}
	hits, err := s.decode(data)
	if err != nil {
		return nil, fmt.Errorf("invalid %s search results", s.name)
	}
	return hits[:min(limit, len(hits))], nil
}
