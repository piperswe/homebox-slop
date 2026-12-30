package enrich

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetrieved_DenialOutlivesEscalation(t *testing.T) {
	var r, next Retrieved
	const u = "https://example.com/file"
	r.Attempted(u)
	require.False(t, r.CanLink(u))
	r.Linkable(u)
	require.True(t, r.CanLink(u))
	r.Deny(u + "#part")
	r.Linkable(u)
	require.False(t, r.CanLink(u))
	next.CarryDenied(&r)
	next.Linkable(u)
	require.False(t, next.CanLink(u))
	r.Mention(u)
	require.True(t, r.Mentions(u))
	require.False(t, next.Mentions(u))
	r.Linked(u, u+"2", true)
	r.Linked(u, u+"2", false)
	require.True(t, r.HasLink(u, u+"2#anchor"))
	require.False(t, next.HasLink(u, u+"2"))
}
