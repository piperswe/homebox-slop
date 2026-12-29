package ai

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Stable errors for callers. Never wrap a provider or credential error.
var (
	ErrPolicy   = errors.New("AI policy does not permit this operation")
	ErrKey      = errors.New("AI encryption key unavailable or incorrect")
	ErrConflict = errors.New("AI settings changed, reload and try again")
	ErrInvalid  = errors.New("invalid AI settings")
	ErrMissing  = errors.New("AI resource not found")
	ErrQuota    = errors.New("AI request allowance exhausted")
	ErrBudget   = errors.New("AI spending limit reached or price unknown")
)

const (
	sourceSecret  = "secret"
	sourceHandle  = "handle"
	sourceKeyless = "keyless"
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// Policy is an operator-only input. Never return it as an API response.
type Policy struct {
	Enabled        bool    `json:"enabled"`
	Offline        bool    `json:"offline"`
	ManagedOnly    bool    `json:"managedOnly"`
	KeyFile        string  `json:"keyFile"`
	RefreshMinutes int     `json:"refreshMinutes"`
	ManualOnly     bool    `json:"manualOnly"`
	MetadataURL    string  `json:"metadataUrl"`
	MetadataFile   string  `json:"metadataFile"`
	RequestsPerDay int     `json:"requestsPerDay"`
	MonthlyMicros  int64   `json:"monthlyMicros"`
	Grants         []Grant `json:"grants"`
	key            []byte
}

// Grant locks a complete destination and credential source to a set of
// collections, operations, models and data classes. No ambient secret lookup.
type Grant struct {
	ID          string                       `json:"id"`
	Groups      []string                     `json:"groups"`
	Provider    string                       `json:"provider"`
	Endpoint    string                       `json:"endpoint"`
	Account     string                       `json:"account"`
	Networks    []string                     `json:"networks"`
	Features    []string                     `json:"features"`
	Data        []string                     `json:"data"`
	Models      []string                     `json:"models"`
	Deny        []string                     `json:"deny"`
	Source      string                       `json:"source"`
	Keys        []KeyRef                     `json:"keys"`
	Version     int                          `json:"version"`
	Timeout     int                          `json:"timeout"`
	Attempts    int                          `json:"attempts"`
	Concurrency int                          `json:"concurrency"`
	Daily       int                          `json:"daily"`
	Extensions  map[string]map[string]string `json:"extensions"`
	Prices      map[string]Price             `json:"prices"`
}

// KeyRef is a member of an operator-managed pool. Changing key material
// requires a new public version to fence catalog and capability evidence.
type KeyRef struct {
	File   string `json:"file"`
	Weight int    `json:"weight"`
}

// Price uses integer micro-USD. A missing price must never mean free.
type Price struct {
	Request          *int64 `json:"request,omitempty"`
	InputPerMillion  *int64 `json:"inputPerMillion,omitempty"`
	OutputPerMillion *int64 `json:"outputPerMillion,omitempty"`
	// ImageTokens is the operator's stated maximum input tokens for one
	// image whose longest side is 1,568 pixels. Without it, or a fixed
	// request price, a photo cannot be sent under a spending ceiling.
	ImageTokens *int64 `json:"imageTokens,omitempty"`
}

func digest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func boundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrKey
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, ErrKey
	}
	return bytes.TrimSpace(raw), nil
}

// LoadPolicy reads the operator file once at startup. A missing key leaves
// settings visible so an operator can diagnose recovery, but cannot decrypt.
func LoadPolicy(path string) (Policy, error) {
	var p Policy
	if path == "" {
		return p, nil
	}
	raw, err := boundedFile(path, 1<<20)
	if err != nil {
		return Policy{}, ErrPolicy
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF {
		return Policy{}, ErrPolicy
	}
	if p.RefreshMinutes == 0 {
		p.RefreshMinutes = 360
	}
	if p.RequestsPerDay == 0 {
		p.RequestsPerDay = 1000
	}
	if p.RefreshMinutes < 1 || p.RefreshMinutes > 43200 || p.RequestsPerDay < 1 || p.RequestsPerDay > 10000000 || p.MonthlyMicros < 0 {
		return Policy{}, ErrPolicy
	}
	seen := map[string]bool{}
	for i := range p.Grants {
		g := &p.Grants[i]
		if seen[g.ID] || !g.valid() {
			return Policy{}, ErrPolicy
		}
		seen[g.ID] = true
	}
	if key, err := boundedFile(p.KeyFile, 128); err == nil {
		decoded, err := base64.StdEncoding.DecodeString(string(key))
		if err == nil && len(decoded) == 32 {
			p.key = decoded
		}
	}
	return p, nil
}

func (g *Grant) valid() bool {
	if !identifier.MatchString(g.ID) || len(g.Groups) == 0 || len(g.Features) == 0 || g.Version <= 0 {
		return false
	}
	for _, group := range g.Groups {
		if _, err := uuid.Parse(group); err != nil && group != "*" {
			return false
		}
	}
	if !g.validEndpoint() || !g.validSource() {
		return false
	}
	for _, price := range g.Prices {
		if price.ImageTokens != nil && (*price.ImageTokens < 1 || *price.ImageTokens > 1<<20) {
			return false
		}
	}
	if g.Timeout == 0 {
		g.Timeout = 25
	}
	if g.Concurrency == 0 {
		g.Concurrency = 1
	}
	if g.Attempts == 0 {
		g.Attempts = 1
	}
	return g.Timeout > 0 && g.Timeout <= 300 && g.Attempts > 0 && g.Attempts <= 3 && g.Concurrency > 0 && g.Concurrency <= 8 && g.Daily >= 0
}

func (g Grant) validSource() bool {
	switch g.Source {
	case sourceSecret, sourceKeyless:
		return len(g.Keys) == 0
	case sourceHandle:
		if len(g.Keys) < 1 || len(g.Keys) > 16 || len(g.Models) == 0 || slices.Contains(g.Models, "*") {
			return false
		}
		for _, k := range g.Keys {
			if k.File == "" || k.Weight < 1 || k.Weight > 1000 {
				return false
			}
		}
		return true
	default:
		return false
	}
}

var accountID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func (g Grant) validEndpoint() bool {
	if _, ok := reviewedContracts()[g.Provider]; !ok {
		return false
	}
	if g.Provider != providerWorkers && g.Account != "" {
		return false
	}
	switch g.Provider {
	case providerRouter, providerGemini:
		return g.Endpoint == "https://openrouter.ai/api/v1" && g.Source != sourceKeyless && len(g.Networks) == 0
	case providerWorkers:
		return accountID.MatchString(g.Account) && g.Endpoint == "https://api.cloudflare.com/client/v4/accounts/"+g.Account+"/ai" && g.Source != sourceKeyless && len(g.Networks) == 0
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

func (p Policy) grant(gid uuid.UUID, id string) (Grant, error) {
	if !p.Enabled || gid == uuid.Nil {
		return Grant{}, ErrPolicy
	}
	for _, g := range p.Grants {
		if g.ID == id && (slices.Contains(g.Groups, "*") || slices.Contains(g.Groups, gid.String())) {
			return g, nil
		}
	}
	return Grant{}, ErrPolicy
}

func (g Grant) destination() string {
	return digest([]string{g.Provider, g.Endpoint, g.Account, g.Source})
}
