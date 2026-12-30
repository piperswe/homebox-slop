package sources

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/usb.ids
var usbIDs string

//go:embed data/pci.ids
var pciIDs string

type deviceID struct{ vendor, product uint16 }
type deviceName struct{ vendor, product string }
type idTable map[deviceID]deviceName

func parseIDs(data string) idTable {
	out := idTable{}
	var vendor string
	var id uint16
	for line := range strings.SplitSeq(data, "\n") {
		if line == "" || line[0] == '#' || strings.HasPrefix(line, "\t\t") {
			continue
		}
		device := line[0] == '\t'
		if device {
			line = line[1:]
		} else {
			vendor = ""
		}
		if len(line) < 7 || line[4:6] != "  " {
			continue
		}
		key, err := strconv.ParseUint(line[:4], 16, 16)
		if err != nil {
			continue
		}
		if !device {
			vendor = line[6:]
			id = uint16(key)
			continue
		}
		if vendor != "" {
			out[deviceID{id, uint16(key)}] = deviceName{vendor, line[6:]}
		}
	}
	return out
}

var usbTable = sync.OnceValue(func() idTable { return parseIDs(usbIDs) })
var pciTable = sync.OnceValue(func() idTable { return parseIDs(pciIDs) })

// LookupUSB matches a vendor and product in the bundled USB ID list.
func LookupUSB(vendor, product uint16) (string, string, bool) {
	row, ok := usbTable()[deviceID{vendor, product}]
	return row.vendor, row.product, ok
}

// LookupPCI matches a vendor and device in the bundled PCI ID list.
func LookupPCI(vendor, device uint16) (string, string, bool) {
	row, ok := pciTable()[deviceID{vendor, device}]
	return row.vendor, row.product, ok
}
