// Package garageadapter contains owner-run Garage data sources. Provider
// identifiers and credentials stay here, outside the HomeBox server.
package garageadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

const (
	bmwOrigin   = "https://api-cardata.bmwgroup.com"
	BMWOdometer = "vehicle.vehicle.travelledDistance"
)

var (
	ErrConsent       = errors.New("source consent is missing, expired, or revoked")
	ErrSourceConfig  = errors.New("source configuration is invalid")
	ErrSourceReply   = errors.New("source returned an invalid response")
	ErrSourceConnect = errors.New("cannot reach the source")
	bmwVIN           = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)
	bmwContainer     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type BMW struct {
	client *http.Client
	origin string
	budget *BMWBudget
	now    func() time.Time
}

func NewBMW(budget *BMWBudget) BMW {
	client := adapterHTTPClient()
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if defaults, ok := http.DefaultTransport.(*http.Transport); ok && defaults != nil {
		transport = defaults.Clone()
	}
	// Use one HTTP/1 connection per attempt so the transport will not retry an
	// idempotent GET beneath the per-request budget.
	transport.DisableKeepAlives = true
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	client.Transport = transport
	return BMW{client: client, origin: bmwOrigin, budget: budget, now: time.Now}
}

type BMWConsent struct {
	VIN         string `json:"vin"`
	ContainerID string `json:"containerId"`
	AccessToken string `json:"accessToken"`
}

// Tokens are opaque, but must fit in a single printable bearer value.
func validBMWAccessToken(token string) bool {
	if token == "" {
		return false
	}
	for i := range len(token) {
		if token[i] < '!' || token[i] > '~' {
			return false
		}
	}
	return true
}

// Read obtains a single odometer sample from an active, odometer-only customer
// container. The access token must come from BMW's authorized customer flow.
func (b BMW) Read(ctx context.Context, consent BMWConsent) (garage.ConnectorReading, error) {
	if !validBMWAccessToken(consent.AccessToken) {
		return garage.ConnectorReading{}, ErrConsent
	}
	if !bmwVIN.MatchString(consent.VIN) || !bmwContainer.MatchString(consent.ContainerID) {
		return garage.ConnectorReading{}, ErrSourceConfig
	}
	var container struct {
		ID          string   `json:"containerId"`
		State       string   `json:"state"`
		Descriptors []string `json:"technicalDescriptors"`
	}
	if err := b.get(ctx, "/customers/containers/"+consent.ContainerID, consent.AccessToken, &container); err != nil {
		return garage.ConnectorReading{}, err
	}
	if container.ID != consent.ContainerID || container.State != "ACTIVE" ||
		len(container.Descriptors) != 1 || container.Descriptors[0] != BMWOdometer {
		return garage.ConnectorReading{}, ErrConsent
	}
	var response struct {
		Data struct {
			Odometer *struct {
				Value      string    `json:"value"`
				Unit       string    `json:"unit"`
				ObservedAt time.Time `json:"timestamp"`
			} `json:"vehicle.vehicle.travelledDistance"`
		} `json:"telematicData"`
	}
	path := "/customers/vehicles/" + consent.VIN + "/telematicData?" + url.Values{"containerId": {consent.ContainerID}}.Encode()
	if err := b.get(ctx, path, consent.AccessToken, &response); err != nil {
		return garage.ConnectorReading{}, err
	}
	entry := response.Data.Odometer
	if entry == nil {
		return garage.ConnectorReading{}, garage.ErrConnectorSignal
	}
	reading := garage.ConnectorReading{ObservedAt: entry.ObservedAt.UTC(), Value: entry.Value, Unit: entry.Unit}
	if _, err := reading.Normalize(b.now()); err != nil {
		return garage.ConnectorReading{}, err
	}
	return reading, nil
}

func (b BMW) get(ctx context.Context, path, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.origin+path, nil)
	if err != nil {
		return ErrSourceConfig
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("x-version", "v1")
	if b.budget == nil {
		return ErrBMWBudget
	}
	if err := b.budget.reserve(ctx, b.now()); err != nil {
		return err
	}
	res, err := b.client.Do(req)
	if err != nil {
		// A transport error may embed the URL, including the VIN.
		return ErrSourceConnect
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
		return decodeSourceJSON(res.Body, out)
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrConsent
	case http.StatusTooManyRequests:
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return b.budget.throttle(persist, res.Header.Get("Retry-After"), b.now())
	default:
		return fmt.Errorf("source returned HTTP %d", res.StatusCode)
	}
}

func decodeSourceJSON(body io.Reader, out any) error {
	const maxReply = 64 << 10
	data, err := io.ReadAll(io.LimitReader(body, maxReply+1))
	if err != nil || len(data) > maxReply || json.Unmarshal(data, out) != nil {
		return ErrSourceReply
	}
	return nil
}

func adapterHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
