package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
)

func TestCableRequireTip(t *testing.T) {
	q := CableQuery{RequireTip: true}
	c := cableCandidate{}
	require.False(t, c.matches(q, nil))
	cfg := cables.Configuration{ID: uuid.New(), Label: "Travel"}
	c.profile.Configurations = []cables.Configuration{cfg}
	require.False(t, c.matches(q, nil))
	cfg.Tips = []cables.Tip{{ItemID: new(uuid.New())}}
	c.blocked = []cables.Configuration{cfg}
	require.False(t, c.matches(q, nil))
	c.profile.Configurations = append(c.profile.Configurations, cfg)
	c.blocked = nil
	require.True(t, c.matches(q, nil))
	require.Equal(t, cfg.ID, *c.row.Match.ConfigurationID)
	require.Equal(t, cfg.Label, c.row.ConfigurationLabel)
}
