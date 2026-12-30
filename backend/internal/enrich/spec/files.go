package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// File stage bounds and schema constraints.
const (
	MaxFiles         = 12
	MaxLinks         = 24
	MaxPlatforms     = 32
	MaxManifestBytes = 64 << 10
	VersionPattern   = "^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$"
)

// Platforms returns the supported operating systems.
func Platforms() []string { return []string{"windows", "macos", "linux", "android", "ios", "other"} }

// Architectures returns the supported processor targets.
func Architectures() []string { return []string{"x86_64", "arm64", "x86", "universal", "any"} }

// PlatformStatuses returns the possible driver findings.
func PlatformStatuses() []string {
	return []string{"archived", "built_in", "unavailable", "revision_needed", "retry"}
}

// FileOutcome records an addition or the reason a proposal was skipped.
type FileOutcome struct {
	FileProposal
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
	Link         bool       `json:"link"`
	Skipped      string     `json:"skipped,omitempty"`
	URL          string     `json:"url,omitempty"`
	SHA256       string     `json:"sha256,omitempty"`
	Size         int64      `json:"size,omitempty"`
	Filename     string     `json:"filename,omitempty"`
}

// PlatformStatus describes one driver target. Handles are transient.
type PlatformStatus struct {
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	Version      string `json:"version,omitempty"`
	Status       string `json:"status"`
	Handle       string `json:"handle,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	URL          string `json:"url,omitempty"`
}

// IdentityKey identifies a product independently of the individual unit.
func IdentityKey(id Identity) (string, bool) {
	if !fileIdentity(StageDocuments, &id) {
		return "", false
	}
	fields := []string{id.Brand, id.Model, id.Variant, id.PartNumber}
	for i, s := range fields {
		fields[i] = strings.ToLower(strings.TrimSpace(s))
	}
	data, _ := json.Marshal(fields)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), true
}

// CachedFile holds only reusable file information.
type CachedFile struct {
	SHA256   string `json:"sha256"`
	Category string `json:"category"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
}

// ProductFindings contains collection-local research under a particular policy.
type ProductFindings struct {
	Files     []CachedFile     `json:"files"`
	Platforms []PlatformStatus `json:"platforms"`
	State     State            `json:"state"`
	Policy    string           `json:"policy"`
}
