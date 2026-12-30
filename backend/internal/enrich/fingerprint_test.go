package enrich

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestFingerprint_ChangesWithInputsOnly(t *testing.T) {
	in := Inputs{Text: "camera", Images: [][]byte{{1}, {2}}, Values: map[string]json.RawMessage{"name": []byte(`"camera"`), "modelNumber": []byte(`"X"`)}}
	id := &Identity{Model: "X"}
	hash := Fingerprint(StageRecord, in, id, "rules")
	require.Len(t, hash, 64)
	in.Values = map[string]json.RawMessage{"modelNumber": []byte(`"X"`), "name": []byte(`"camera"`)}
	require.Equal(t, hash, Fingerprint(StageRecord, in, id, "rules"))
	require.NotEqual(t, hash, Fingerprint(StageRecord, in, id, "other"))
	require.NotEqual(t, hash, Fingerprint(StageRecord, in, nil, "rules"))
	require.NotEqual(t, hash, Fingerprint(StageIdentify, in, id, "rules"))
	in.Values["modelNumber"] = []byte(`"Y"`)
	require.NotEqual(t, hash, Fingerprint(StageRecord, in, id, "rules"))
	in.Values["modelNumber"] = []byte(`"X"`)
	in.Images = [][]byte{{1, 2}}
	require.NotEqual(t, hash, Fingerprint(StageRecord, in, id, "rules"))
	purchase := Fingerprint(StagePurchase, in, id, "")
	in.ReceiptRevision++
	require.NotEqual(t, purchase, Fingerprint(StagePurchase, in, id, ""))
}

func TestFingerprint_IgnoresExtraAndAIDescription(t *testing.T) {
	in := Inputs{Text: "base"}
	hash := Fingerprint(StageRecord, in, nil, "")
	in.Extra = "cached"
	in.Values = map[string]json.RawMessage{"aiDescription": []byte(`"generated"`)}
	require.Equal(t, hash, Fingerprint(StageRecord, in, nil, ""))
}

func TestSkipByMemory(t *testing.T) {
	for _, s := range []State{StateVerified, StateSearchExhausted, StateNotApplicable, StateRetry, StateWaiting, StateBlocked, StateUnresolved, StateRunning, StateQueued} {
		m := repo.EnrichMemory{State: string(s), Fingerprint: "hash"}
		require.Equal(t, s == StateVerified || s == StateSearchExhausted || s == StateNotApplicable, SkipByMemory(m, "hash", false))
		require.False(t, SkipByMemory(m, "other", false))
		require.False(t, SkipByMemory(m, "hash", true))
	}
}
