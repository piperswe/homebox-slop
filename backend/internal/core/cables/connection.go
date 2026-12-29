package cables

import (
	"regexp"
	"strings"
)

const connectionArrow = " ↔ "

var connectorToken = regexp.MustCompile(`\((unknown|[a-z0-9_-]+\.[a-z0-9._-]+)\)`)

// DescribeConnection shows connector names in the text stored with a
// connection, "Lead · A (usb.c) ↔ Dock · Rear (usb.a) notes".
//
// Names, labels and notes in that text are not escaped, so it is changed only
// when exactly one word on each side can be the connector. Unlisted keys count
// too: otherwise a key in the notes could be taken for a removed connector.
func (c Catalog) DescribeConnection(text string) string {
	lead, device, ok := strings.Cut(text, connectionArrow)
	if !ok || strings.Contains(device, connectionArrow) {
		return text
	}
	sides := []string{lead, device}
	for i, side := range sides {
		found := connectorToken.FindAllStringSubmatchIndex(side, 2)
		if len(found) != 1 || (i == 0 && found[0][1] != len(side)) {
			return text
		}
		start, end := found[0][2], found[0][3]
		sides[i] = side[:start] + c.connectorLabel(side[start:end]) + side[end:]
	}
	return strings.Join(sides, connectionArrow)
}

func (c Catalog) connectorLabel(key string) string {
	for _, connector := range c.Connectors {
		if connector.Key == key {
			return connector.Label
		}
	}
	return key
}
