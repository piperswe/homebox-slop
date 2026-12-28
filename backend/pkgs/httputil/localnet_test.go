package httputil

import (
	"net"
	"testing"
)

func TestRejectNonLocalNetworkAcceptsScopedIPv6(t *testing.T) {
	check := RejectNonLocalNetwork(func(ip net.IP) bool { return ip.IsLoopback() || ip.IsLinkLocalUnicast() })
	for _, address := range []string{"[fe80::1%en0]:7745", "[::1%lo0]:7745", "127.0.0.1:7745"} {
		if err := check("tcp", address, nil); err != nil {
			t.Errorf("check(%q): %v", address, err)
		}
	}
	if err := check("tcp", "[2001:db8::1%en0]:7745", nil); err == nil {
		t.Error("a zone cannot make a non-local address local")
	}
}
