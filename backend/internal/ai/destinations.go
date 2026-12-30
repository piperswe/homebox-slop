package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Stable errors for callers. Never wrap a provider or credential error.
var (
	ErrPolicy   = errors.New("AI operation is unavailable for these settings")
	ErrConflict = errors.New("AI settings changed, reload and try again")
	ErrInvalid  = errors.New("invalid AI settings")
	ErrMissing  = errors.New("AI resource not found")
	ErrQuota    = errors.New("AI request allowance exhausted")
	ErrBudget   = errors.New("AI spending limit reached or price unknown")
	// errUnpriced is the ErrBudget of a request that has no price to reserve
	// against a monthly limit. Nothing was sent and no limit was reached.
	errUnpriced = fmt.Errorf("%w: no price entered", missingPrice)
)

const (
	sourceSecret = "secret"

	sourceKeyless = "keyless"
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// Options contains instance facts, never user-supplied network permissions.
type Options struct {
	sealKey     []byte
	Local       bool
	ManualOnly  bool
	TestTargets []Target
}

// Target is derived server-side from a connection and its reviewed adapter.
type Target struct {
	ID          string           `json:"id"`
	Provider    string           `json:"provider"`
	Endpoint    string           `json:"endpoint"`
	Account     string           `json:"account"`
	Networks    []string         `json:"networks"`
	Features    []string         `json:"features"`
	Data        []string         `json:"data"`
	Source      string           `json:"source"`
	Version     int              `json:"version"`
	Timeout     int              `json:"timeout"`
	Attempts    int              `json:"attempts"`
	Concurrency int              `json:"concurrency"`
	Prices      map[string]Price `json:"prices"`
}

// Price uses integer micro-USD. A missing price must never mean free.
type Price struct {
	// ImageTokens bounds one image with a long edge of at most 1,568 pixels.
	ImageTokens      *int64 `json:"imageTokens,omitempty"`
	Request          *int64 `json:"request,omitempty"`
	InputPerMillion  *int64 `json:"inputPerMillion,omitempty"`
	OutputPerMillion *int64 `json:"outputPerMillion,omitempty"`
}

func digest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

var accountID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func (g Target) validEndpoint() bool {
	c, ok := contracts[g.Provider]
	if !ok {
		return false
	}
	account := strings.Contains(c.origin, "{account}")
	if account != (g.Account != "") {
		return false
	}
	if c.origin != "" {
		return (!account || accountID.MatchString(g.Account)) && g.Endpoint == strings.ReplaceAll(c.origin, "{account}", g.Account) && g.Source != sourceKeyless && len(g.Networks) == 0
	}
	for _, cidr := range g.Networks {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil || prefix.Bits() == 0 {
			return false
		}
	}
	u, err := url.Parse(g.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(g.Endpoint, "?#%\\") || strings.Contains(u.Path, "..") || strings.HasSuffix(g.Endpoint, "/") {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && len(g.Networks) > 0
}

func (c Connection) sameDestination(other Connection) bool {
	return c.Provider == other.Provider && c.Endpoint == other.Endpoint && c.Source == other.Source && c.Account == other.Account && c.Local == other.Local
}
func (g Target) destination() string {
	return digest([]any{g.Provider, g.Endpoint, g.Account, g.Source, g.Networks})
}

var numericHost = regexp.MustCompile("(?i)^(0x[0-9a-f]+|[0-9]+)([.](0x[0-9a-f]+|[0-9]+))*[.]?$")

func (p Options) target(gid uuid.UUID, c Connection) (Target, error) {
	if gid == uuid.Nil {
		return Target{}, ErrPolicy
	}
	if c.Local && !p.Local {
		return Target{}, problem(ErrPolicy, "connection.local_unavailable", "local")
	}
	for _, g := range p.TestTargets {
		if g.ID == c.Provider {
			return g, nil
		}
	}
	g := template(c.Provider)
	g.ID = c.ID
	g.Endpoint, g.Account, g.Source, g.Prices = c.Endpoint, c.Account, c.Source, c.Prices
	if c.Local {
		g.Networks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", "127.0.0.0/8", "::1/128"}
	}
	if !g.validEndpoint() || (g.Source != sourceSecret && g.Source != sourceKeyless) {
		return Target{}, endpointProblem(g, c.Local)
	}
	invalidPrice := problem(ErrInvalid, "connection.price", "prices")
	if len(c.Prices) > 500 {
		return Target{}, invalidPrice
	}
	for model, price := range c.Prices {
		// Catalog listing has no model. The empty key cannot collide with
		// a profile, which always requires a nonempty model ID.
		if model == "" {
			if price.ImageTokens != nil || price.Request == nil || price.InputPerMillion != nil || price.OutputPerMillion != nil {
				return Target{}, invalidPrice
			}
		} else if !validName(model) {
			return Target{}, invalidPrice
		}
		if price.ImageTokens != nil && (*price.ImageTokens < 1 || *price.ImageTokens > 1<<20) {
			return Target{}, invalidPrice
		}
		for _, n := range []*int64{price.Request, price.InputPerMillion, price.OutputPerMillion} {
			if n != nil && (*n < 0 || *n > 1000000000) {
				return Target{}, invalidPrice
			}
		}
	}
	if !validHost(g.Endpoint, c.Local) {
		return Target{}, endpointProblem(g, c.Local)
	}
	return g, nil
}

// validHost checks literal addresses. The guarded transport checks all DNS
// answers and the actual peer at dial time.
func validHost(endpoint string, local bool) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if endpoint != u.String() || u.Host != strings.ToLower(u.Host) || strings.ContainsAny(u.Path, "; ") {
		return false
	}
	if strings.HasSuffix(u.Host, ":") || strings.Contains(u.Path, "//") || strings.Contains(u.Path+"/", "/./") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
			return false
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if (ip.IsPrivate() || ip.IsLoopback()) != local || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
			return false
		}
	} else if numericHost.MatchString(host) || strings.ContainsAny(host, "[]:") || (!local && strings.EqualFold(strings.TrimSuffix(host, "."), "localhost")) {
		return false
	}
	return true
}

func template(provider string) Target {
	g := Target{ID: provider, Provider: provider, Source: sourceSecret, Timeout: 300, Concurrency: 8, Attempts: 3, Version: 1}
	c := contracts[provider]
	g.Endpoint = c.base
	if !strings.Contains(c.origin, "{account}") && c.origin != "" {
		g.Endpoint = c.origin
	}
	for _, r := range Requirements() {
		if slices.ContainsFunc(r.Operations, func(op string) bool { return slices.Contains(c.operations, op) }) {
			g.Features = append(g.Features, r.Feature)
			for _, d := range r.Data {
				if !slices.Contains(g.Data, d) {
					g.Data = append(g.Data, d)
				}
			}
		}
	}
	return g
}
