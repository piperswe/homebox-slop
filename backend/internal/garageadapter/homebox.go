package garageadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

type HomeBox struct {
	client *http.Client
	origin string
	grant  string
}

func NewHomeBox(base, grant string) (HomeBox, error) {
	if !strings.HasPrefix(grant, "hbg_") || len(grant) != 47 {
		return HomeBox{}, ErrConsent
	}
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return HomeBox{}, ErrSourceConfig
	}
	isLoopback := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback) {
		return HomeBox{}, ErrSourceConfig
	}
	return HomeBox{client: adapterHTTPClient(), origin: strings.TrimRight(u.String(), "/"), grant: grant}, nil
}

func (h HomeBox) SubmitReading(ctx context.Context, reading garage.ConnectorReading) (string, error) {
	return h.post(ctx, "/readings", reading)
}

func (h HomeBox) SubmitStoredCodes(ctx context.Context, codes garage.ConnectorDiagnostics) (string, error) {
	return h.post(ctx, "/diagnostic-drafts", codes)
}

func (h HomeBox) post(ctx context.Context, path string, payload any) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", ErrSourceConfig
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, h.origin+"/api/v1/garage/integration"+path, bytes.NewReader(body))
	if err != nil {
		return "", ErrSourceConfig
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+h.grant)
	response, err := h.client.Do(request)
	if err != nil {
		if err := ctx.Err(); err != nil {
			return "", errors.Join(ErrSourceConnect, err)
		}
		return "", ErrSourceConnect
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return "", ErrConsent
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HomeBox returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Status string `json:"status"`
	}
	if err := decodeSourceJSON(response.Body, &result); err != nil {
		return "", err
	}
	switch result.Status {
	case "accepted", "duplicate", "quarantined", "sampled", "no_codes":
		return result.Status, nil
	default:
		return "", ErrSourceReply
	}
}
