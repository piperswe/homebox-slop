// Package catalog provides offline maintenance facts and exact applicability.
package catalog

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

//go:embed release.json
var release []byte

const (
	SchemaVersion    = 1
	BuiltinNamespace = "homebox"
	LocalNamespace   = "local"
	maxBytes         = 12 * 1024 * 1024
	MaxPage          = 100
)

var ErrInput = errors.New("invalid maintenance catalog input")

type RelatedSource struct {
	Publisher string `json:"publisher"`
	Document  string `json:"document"`
	URL       string `json:"url"`
	Locator   string `json:"locator"`
}

type FactSource struct {
	Related     []RelatedSource `json:"related,omitempty"`
	Publisher   string          `json:"publisher"`
	Document    string          `json:"document"`
	URL         string          `json:"url"`
	Edition     string          `json:"edition"`
	Locator     string          `json:"locator"`
	Evidence    string          `json:"evidence,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	ReviewedOn  string          `json:"reviewedOn,omitempty"`
	ReviewedBy  string          `json:"reviewedBy,omitempty"`
}

type Identity struct {
	Kind       string `json:"kind"`
	Make       string `json:"make"`
	Model      string `json:"model"`
	Market     string `json:"market"`
	Year       int    `json:"year,omitempty"`
	Generation string `json:"generation,omitempty"`
	Basis      string `json:"basis"`
	SourceURL  string `json:"sourceUrl"`
}

type Bundle struct {
	Schema     int        `json:"schema"`
	Version    string     `json:"version"`
	Namespace  string     `json:"namespace"`
	Rules      []Rule     `json:"rules"`
	Identities []Identity `json:"identities"`
}

type IdentityPage struct {
	Identities []Identity `json:"identities"`
	NextOffset int        `json:"nextOffset,omitempty"`
}

type Catalog struct {
	digest     string
	versions   map[string]string
	rules      map[string]Rule
	byModel    map[string][]Rule
	identities []catalogIdentity
}

type catalogIdentity struct {
	Identity
	legacyMake string
}

var builtIn = func() *Catalog {
	data, err := DecodeBundle(bytes.NewReader(release), BuiltinNamespace)
	if err != nil {
		panic(err)
	}
	catalog := newCatalog(data)
	catalog.projectBundledIdentities()
	return catalog
}()

func BuiltIn() *Catalog { return builtIn }

// Load opens only the operator's local catalog file. Catalog links are never fetched.
func Load(localPath string) (*Catalog, error) {
	if localPath == "" {
		return BuiltIn(), nil
	}
	file, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: catalog must be a local regular file", ErrInput)
	}
	bundle, err := DecodeBundle(file, LocalNamespace)
	if err != nil {
		return nil, err
	}
	combined := &Catalog{versions: map[string]string{}, rules: map[string]Rule{}, byModel: map[string][]Rule{}}
	combined.versions[BuiltinNamespace] = builtIn.versions[BuiltinNamespace]
	combined.identities = slices.Clone(builtIn.identities)
	for _, rule := range builtIn.rules {
		combined.addRule(rule)
	}
	var rules []Rule
	for _, key := range slices.Sorted(maps.Keys(builtIn.rules)) {
		rules = append(rules, builtIn.rules[key])
	}
	rules = append(rules, bundle.Rules...)
	if err := validateRuleOverlap(rules); err != nil {
		return nil, err
	}
	combined.add(bundle)
	combined.digest = Digest([]string{builtIn.digest, Digest(bundle)})
	return combined, nil
}

func DecodeBundle(reader io.Reader, namespace string) (Bundle, error) {
	var bundle Bundle
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return bundle, err
	}
	if len(data) > maxBytes {
		return bundle, fmt.Errorf("%w: catalog exceeds the size limit", ErrInput)
	}
	if err := Decode(data, &bundle); err != nil {
		return bundle, err
	}
	if err := bundle.validate(namespace); err != nil {
		return bundle, err
	}
	return bundle, nil
}

// Decode rejects unknown fields and trailing content in bundles and snapshots.
func Decode(raw []byte, dest any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return fmt.Errorf("%w: %w", ErrInput, err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return fmt.Errorf("%w: trailing JSON", ErrInput)
	}
	return nil
}

// Digest identifies immutable JSON content from the catalog's typed records.
func Digest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func newCatalog(bundle Bundle) *Catalog {
	index := &Catalog{digest: Digest(bundle), versions: map[string]string{}, rules: map[string]Rule{}, byModel: map[string][]Rule{}}
	index.add(bundle)
	return index
}

func (c *Catalog) add(bundle Bundle) {
	c.versions[bundle.Namespace] = bundle.Version
	for _, identity := range bundle.Identities {
		c.identities = append(c.identities, catalogIdentity{Identity: identity})
	}
	for _, rule := range bundle.Rules {
		c.addRule(rule)
	}
	c.sortIdentities()
}

func (c *Catalog) sortIdentities() {
	slices.SortFunc(c.identities, func(a, b catalogIdentity) int {
		return strings.Compare(a.sortKey(), b.sortKey())
	})
}

func (c *Catalog) addRule(rule Rule) {
	rule = cloneRule(rule)
	c.rules[rule.Key] = rule
	key := rule.Applies.modelKey()
	c.byModel[key] = append(c.byModel[key], rule)
}

func cloneRule(rule Rule) Rule {
	rule.Applies.Years = slices.Clone(rule.Applies.Years)
	rule.Applies.Profile = maps.Clone(rule.Applies.Profile)
	rule.Applies.Confirm = maps.Clone(rule.Applies.Confirm)
	rule.Applies.Powertrains = slices.Clone(rule.Applies.Powertrains)
	if rule.Applies.Component != nil {
		component := *rule.Applies.Component
		component.Positions = slices.Clone(component.Positions)
		rule.Applies.Component = &component
	}
	rule.Limits = slices.Clone(rule.Limits)
	for i := range rule.Limits {
		rule.Limits[i].Calendar = slices.Clone(rule.Limits[i].Calendar)
		rule.Limits[i].Usage = slices.Clone(rule.Limits[i].Usage)
	}
	if rule.Condition != nil {
		condition := *rule.Condition
		if condition.Threshold != nil {
			threshold := *condition.Threshold
			condition.Threshold = &threshold
		}
		rule.Condition = &condition
	}
	rule.Sources = slices.Clone(rule.Sources)
	for i := range rule.Sources {
		rule.Sources[i].Related = slices.Clone(rule.Sources[i].Related)
	}
	rule.Notes = slices.Clone(rule.Notes)
	return rule
}

func (c *Catalog) Digest() string { return c.digest }

func (c *Catalog) Version(namespace string) string { return c.versions[namespace] }

func (c *Catalog) Rule(key string) (Rule, bool) {
	rule, ok := c.rules[key]
	return cloneRule(rule), ok
}

func (c *Catalog) Search(kind, query string, offset, limit int) IdentityPage {
	out := IdentityPage{Identities: []Identity{}}
	if limit < 1 || limit > MaxPage || offset < 0 {
		return out
	}
	query = normalized(query)
	start := offset
	for _, identity := range c.identities {
		if kind != "" && kind != identity.Kind {
			continue
		}
		matchesName := strings.Contains(normalized(identity.Make+" "+identity.Model), query)
		matchesLegacy := identity.legacyMake != "" && strings.Contains(normalized(identity.legacyMake+" "+identity.Model), query)
		if !matchesName && !matchesLegacy {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		if len(out.Identities) == limit {
			out.NextOffset = start + limit
			return out
		}
		out.Identities = append(out.Identities, identity.Identity)
	}
	return out
}
