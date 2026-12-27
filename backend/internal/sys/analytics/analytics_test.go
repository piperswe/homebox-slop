package analytics

import (
	"testing"

	"github.com/shirou/gopsutil/v4/host"
	"github.com/stretchr/testify/require"
)

func TestPayloadWithUnavailableHostInfo(t *testing.T) {
	data := payload("v1", "build", nil)
	require.Equal(t, "v1/build", data.Props["version"])
	require.Contains(t, data.Props, "uptime_min")
	require.NotContains(t, data.Props, "platform")
	data = payload("v1", "build", &host.InfoStat{OS: "linux", Platform: "test"})
	require.Equal(t, "linux", data.Props["os"])
	require.Equal(t, "test", data.Props["platform"])
}
