package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPolicyRestrictions(t *testing.T) {
	disabled, err := LoadPolicy("")
	require.NoError(t, err)
	require.False(t, disabled.Enabled)
	gid := uuid.New()
	g := testGrant()
	g.Groups = []string{gid.String()}
	p := Policy{Enabled: true, Grants: []Grant{g}}
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "policy.json")
	require.NoError(t, os.WriteFile(file, raw, 0600))
	p, err = LoadPolicy(file)
	require.NoError(t, err)
	require.Equal(t, 360, p.RefreshMinutes)
	_, err = p.grant(uuid.New(), g.ID)
	require.ErrorIs(t, err, ErrPolicy)
	require.NoError(t, p.validateConnections(gid, testDraft(), Settings{}))
	d := testDraft()
	d.Connections[0].Timeout = 26
	require.ErrorIs(t, p.validateConnections(gid, d, Settings{}), ErrPolicy)
	d = testDraft()
	d.Profiles[0].Vision = true
	require.ErrorIs(t, p.validateProfiles(gid, d), ErrInvalid)
	d = testDraft()
	d.Assignments[FeatureSearch] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{"notes"}}
	require.ErrorIs(t, p.validateProfiles(gid, d), ErrPolicy)
	d = testDraft()
	d.Profiles[0].Operation = opChat
	d.Profiles[0].Dimensions, d.Profiles[0].BatchSize = 0, 0
	d.Profiles[0].OutputLimit, d.Profiles[0].OutputMode = 512, "json_object"
	d.Assignments = map[string]Assignment{FeatureTags: {Mode: ModeAssigned, Profile: "p1"}}
	require.ErrorIs(t, p.validateProfiles(gid, d), ErrInvalid)
	for _, bad := range []string{"https://user:pw@host/v1", "https://host/v1?api_key=bad", "http://host/v1", "file:///tmp/a"} {
		g.Endpoint = bad
		require.False(t, g.valid())
	}
	g = testGrant()
	g.Source = sourceHandle
	g.Keys = []KeyRef{{File: "key", Weight: 1}}
	require.False(t, g.valid())
	g.Models = []string{"one"}
	require.True(t, g.valid())
	g.Provider = providerRouter
	require.False(t, g.valid())
}
