// Package enrich implements item enrichment.
package enrich

import (
	"regexp"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

// Guard is shared with the requester without making sources depend on the runner.
type Guard = sources.Guard

// Reserver admits individual billable requests against the run ledger.
type Reserver = sources.Reserver

// Secrets resolves credentials scoped to the current collection.
type Secrets = sources.Secrets

// ErrPrivateOutbound signals that private data would leave the collection.
var ErrPrivateOutbound = sources.ErrPrivateOutbound

// NewGuard combines stored item and vehicle identifiers with photo observations.
func NewGuard(serial, assetID, vin, frame string, keys, observed []string) Guard {
	return sources.NewGuard(serial, assetID, vin, frame, keys, observed)
}

var privateField = regexp.MustCompile(`(?i)licen[cs]e|product key|activation|serial`)

// LicenseKeys extracts sensitive custom field values for the guard.
func LicenseKeys(fields map[string]string) []string {
	var keys []string
	for name, value := range fields {
		if privateField.MatchString(name) {
			keys = append(keys, value)
		}
	}
	return keys
}

var labelToken = regexp.MustCompile(`[a-zA-Z0-9]+(?:[-_][a-zA-Z0-9]+)*`)

// ObservedSecrets collects private label tokens for reuse on later runs.
func ObservedSecrets(serial, model, barcode string, labels []string) []string {
	var secrets []string
	if serial != "" {
		secrets = append(secrets, serial)
	}
	for _, label := range labels {
		for _, token := range labelToken.FindAllString(label, -1) {
			if len(token) < 8 || strings.EqualFold(token, model) || token == barcode {
				continue
			}
			if strings.ContainsAny(token, "0123456789") && strings.ContainsAny(strings.ToLower(token), "abcdefghijklmnopqrstuvwxyz") {
				secrets = append(secrets, token)
			}
		}
	}
	return secrets
}
