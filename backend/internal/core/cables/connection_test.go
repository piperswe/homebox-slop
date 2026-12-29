package cables

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDescribeConnection(t *testing.T) {
	catalog := Registry()
	catalog.Connectors = append(catalog.Connectors, Connector{Key: "custom.dock", Label: "Dock plug"})
	for name, tc := range map[string]struct{ stored, shown string }{
		"built-in":                 {"Lead · A (usb.c) ↔ Dock · Rear (usb.a) ", "Lead · A (USB Type-C) ↔ Dock · Rear (USB Type-A) "},
		"custom and unknown":       {"Lead · A (custom.dock) ↔ Dock · Rear (unknown) ", "Lead · A (Dock plug) ↔ Dock · Rear (Unknown) "},
		"other parentheses":        {"Lead (2 m) · A (usb.c) ↔ Dock (desk) · Rear (usb.c) taped (blue)", "Lead (2 m) · A (USB Type-C) ↔ Dock (desk) · Rear (USB Type-C) taped (blue)"},
		"removed connector":        {"Lead · A (usb.c) ↔ Dock · Rear (custom.old) ", "Lead · A (USB Type-C) ↔ Dock · Rear (custom.old) "},
		"known key in notes":       {"Lead · A (usb.c) ↔ Dock · Rear (custom.old) next to (usb.a)", ""},
		"key in label and notes":   {"Lead · A (usb.c) ↔ Dock · Rear (usb.a) spare (usb.c) ok", ""},
		"key in lead name":         {"Lead (usb.a) · A (usb.c) ↔ Dock · Rear (usb.c) ", ""},
		"arrow in name":            {"USB-A ↔ USB-C · A (usb.c) ↔ Dock · Rear (usb.c) ", ""},
		"arrow in notes":           {"Lead · A (usb.c) ↔ Dock · Rear (usb.c) was A ↔ B", ""},
		"connector not at the end": {"Lead (usb.c) · A ↔ Dock · Rear (usb.c) ", ""},
		"no connectors":            {"Lead ↔ Dock", ""},
		"other text":               {"written by hand", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.shown == "" {
				tc.shown = tc.stored
			}
			require.Equal(t, tc.shown, catalog.DescribeConnection(tc.stored))
		})
	}
}
