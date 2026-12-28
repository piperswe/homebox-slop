package garage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	connectorSecretPrefix = "hbg_"
	connectorSecretSize   = 32
)

// NewConnectorSecret generates a HomeBox connector grant credential.
func NewConnectorSecret() (string, error) {
	var random [connectorSecretSize]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return connectorSecretPrefix + base64.RawURLEncoding.EncodeToString(random[:]), nil
}

// ValidConnectorSecret accepts the exact wire format of an issued HomeBox grant.
func ValidConnectorSecret(secret string) bool {
	payload, ok := strings.CutPrefix(secret, connectorSecretPrefix)
	if !ok || len(payload) != base64.RawURLEncoding.EncodedLen(connectorSecretSize) || strings.ContainsAny(payload, "\r\n") {
		return false
	}
	var decoded [connectorSecretSize]byte
	n, err := base64.RawURLEncoding.Strict().Decode(decoded[:], []byte(payload))
	return err == nil && n == len(decoded)
}

type ConnectorSource string

const (
	ConnectorBMW                ConnectorSource = "bmw-cardata"
	ConnectorOBD                ConnectorSource = "elm327-obd2"
	MaxConnectorDiagnosticCodes                 = 30
)

func (s ConnectorSource) Label() string {
	switch s {
	case ConnectorBMW:
		return "BMW CarData"
	case ConnectorOBD:
		return "OBD-II (ELM327)"
	default:
		return ""
	}
}

var (
	ErrConnectorInput  = errors.New("invalid connector observation")
	ErrConnectorSignal = errors.New("the selected source did not provide the requested signal")
	connectorDTC       = regexp.MustCompile(`^[PCBU][0-3][0-9A-F]{3}$`)
)

// ConnectorReading carries the observed counter value and provider timestamp.
// Collection, vehicle, meter, and source come exclusively from the grant.
type ConnectorReading struct {
	ObservedAt time.Time `json:"observedAt"`
	Value      string    `json:"value"`
	Unit       string    `json:"unit"`
}

func (r ConnectorReading) Normalize(now time.Time) (string, error) {
	if !validConnectorTime(r.ObservedAt, now) || (r.Unit != "km" && r.Unit != "mi") {
		return "", ErrConnectorInput
	}
	value, err := NormalizeQuantity(r.Value, r.Unit, Distance)
	if err != nil {
		return "", ErrConnectorInput
	}
	return value, nil
}

// SourceKey is stable across grants and reconnects. It contains only a digest
// of the provider timestamp. A changed value at the same instant is a conflict.
func (r ConnectorReading) SourceKey() string {
	return ConnectorFingerprint(r.ObservedAt.UTC().Format(time.RFC3339Nano))
}

type ConnectorDiagnostics struct {
	ObservedAt time.Time `json:"observedAt"`
	Codes      []string  `json:"codes"`
}

func (d ConnectorDiagnostics) Normalize(now time.Time) (ConnectorDiagnostics, error) {
	if !validConnectorTime(d.ObservedAt, now) || d.Codes == nil || len(d.Codes) > MaxConnectorDiagnosticCodes {
		return ConnectorDiagnostics{}, ErrConnectorInput
	}
	d.Codes = slices.Clone(d.Codes)
	for _, code := range d.Codes {
		if code == "P0000" || !connectorDTC.MatchString(code) {
			return ConnectorDiagnostics{}, ErrConnectorInput
		}
	}
	slices.Sort(d.Codes)
	d.Codes = slices.Compact(d.Codes)
	d.ObservedAt = d.ObservedAt.UTC()
	return d, nil
}

func validConnectorTime(observed, now time.Time) bool {
	return observed.Year() >= 1900 && observed.Year() <= 9999 && !observed.After(now)
}

func ConnectorFingerprint(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
