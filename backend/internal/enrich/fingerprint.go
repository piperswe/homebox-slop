package enrich

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// Fingerprint uses the evaluated inputs with committed changes folded in by
// the writer. JSON frames the image boundaries and sorts the field keys.
func Fingerprint(stage Stage, in Inputs, id *Identity, conventions string) string {
	values := make(map[string]json.RawMessage, len(in.Values))
	for key, v := range in.Values {
		if key != "aiDescription" {
			values[key] = v
		}
	}
	var receipts int64
	if stage == StagePurchase {
		receipts = in.ReceiptRevision
	}
	h := sha256.New()
	h.Write([]byte("public-view-v1"))
	err := json.NewEncoder(h).Encode(struct {
		Stage       Stage
		Text        string
		Images      [][]byte
		ImageIDs    []uuid.UUID
		PhotoIDs    []uuid.UUID
		Values      map[string]json.RawMessage
		Identity    *Identity
		Conventions string
		Receipts    int64
		Private     string `json:",omitempty"`
	}{stage, in.Text, in.Images, in.ImageIDs, in.PhotoIDs, values, id, conventions, receipts, in.PrivateDigest})
	if err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SkipByMemory only considers persisted attempts. Remember enforces that
// provenance before saving a row, including for not_applicable.
func SkipByMemory(m repo.EnrichMemory, fingerprint string, force bool) bool {
	if force || fingerprint == "" || m.Fingerprint != fingerprint {
		return false
	}
	state := State(m.State)
	return state == StateVerified || state == StateSearchExhausted || state == StateNotApplicable
}
