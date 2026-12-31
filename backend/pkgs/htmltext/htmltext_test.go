package htmltext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFromHTML(t *testing.T) {
	text, cut := FromHTML(strings.NewReader("<nav>nav</nav><p>hello&nbsp;   world</p><div hidden>private</div><img src='https://example.test'>"), 40)
	require.False(t, cut)
	require.Equal(t, "hello world", text)
	text, cut = FromHTML(strings.NewReader("界界界"), 2)
	require.True(t, cut)
	require.Equal(t, "界界", text)
	_, cut = FromHTML(strings.NewReader(strings.Repeat("<br>", 1000000)), 20000)
	require.True(t, cut)
}
