// Package cables defines the offline, versioned vocabulary shared by inventory,
// test entry and compatibility checks. A connector never implies a rating.
package cables

import "slices"

const Version = 1
const Supported = "supported"
const RangeKind = "range"
const Number = "number"

const voltageProperty = "power.voltage"
const currentProperty = "power.current"

type Connector struct {
	Revision     int64    `json:"revision,omitempty"`
	Requirements string   `json:"requirements,omitempty"`
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Aliases      []string `json:"aliases,omitempty"`
	Mate         string   `json:"mate,omitempty"`
}

type Property struct {
	Revision int64  `json:"revision,omitempty"`
	Key      string `json:"key"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Unit     string `json:"unit,omitempty"`
}

type Catalog struct {
	Presets      map[string][]string `json:"presets"`
	Methods      map[string][]string `json:"methods"`
	Version      int                 `json:"version"`
	Connectors   []Connector         `json:"connectors"`
	Properties   []Property          `json:"properties"`
	Kinds        []string            `json:"kinds"`
	Terminations []string            `json:"terminations"`
	Roles        []string            `json:"roles"`
}

func cloneRegistryMap(source map[string][]string) map[string][]string {
	result := make(map[string][]string, len(source))
	for key, values := range source {
		result[key] = slices.Clone(values)
	}
	return result
}

func Registry() Catalog {
	return Catalog{
		Presets:      cloneRegistryMap(TestPresets),
		Methods:      cloneRegistryMap(MethodProperties),
		Version:      Version,
		Kinds:        []string{"cable", "extension", "adapter", "dongle", "splitter", "breakout", "harness", "patch_lead", "test_lead", "modular_cable", "contactless_charging_lead", "integrated_power_harness", "bulk_wire_spool", "other"},
		Terminations: []string{"plug", "receptacle", "wire", "lug", "probe", "captive", "tip_interface", Contactless, "other", "unknown"},
		Roles:        []string{"source", "sink", "host", "device", "input", "output", "power_input", "power_output", "battery", "sense", "ground", "signal", "bidirectional", "neutral", "unknown"},
		Connectors: []Connector{
			{Key: "unknown", Label: "Unknown"},
			{Key: "usb.c", Label: "USB Type-C", Aliases: []string{"USB-C", "Type C", "USBC"}, Mate: "usb.c"},
			{Key: "usb.a", Label: "USB Type-A", Aliases: []string{"USB-A", "Type A"}, Mate: "usb.a"},
			{Key: "usb.b", Label: "USB Type-B", Aliases: []string{"USB-B"}, Mate: "usb.b"},
			{Key: "usb.mini_b", Label: "Mini-USB B", Mate: "usb.mini_b"},
			{Key: "usb.micro_b", Label: "Micro-USB B", Mate: "usb.micro_b"},
			{Key: "usb.micro_b_ss", Label: "SuperSpeed Micro-B", Mate: "usb.micro_b_ss"},
			{Key: "usb.micro_b_recessed", Label: "Recessed Micro-B"},
			{Key: "usb.b_ss", Label: "SuperSpeed USB-B"},
			{Key: "apple.lightning", Label: "Lightning", Mate: "apple.lightning"},
			{Key: "apple.30pin", Label: "Apple 30-pin", Mate: "apple.30pin"},
			{Key: "apple.magsafe1", Label: "MagSafe 1"},
			{Key: "apple.magsafe2", Label: "MagSafe 2"},
			{Key: "apple.magsafe3", Label: "MagSafe 3"},
			{Key: "apple.duckhead", Label: "Apple AC duckhead"},
			{Key: "apple.watch", Label: "Apple Watch inductive face"},
			{Key: "wireless.qi", Label: "Qi charging face"},
			{Key: "magnetic.2pin", Label: "Two-contact magnetic"},
			{Key: "modular.tip", Label: "Detachable tip"},
			{Key: "hdmi.a", Label: "HDMI Type A", Aliases: []string{"HDMI"}, Mate: "hdmi.a"},
			{Key: "hdmi.c", Label: "Mini HDMI", Mate: "hdmi.c"},
			{Key: "hdmi.d", Label: "Micro HDMI", Mate: "hdmi.d"},
			{Key: "displayport.full", Label: "DisplayPort", Aliases: []string{"DP"}, Mate: "displayport.full"},
			{Key: "displayport.mini", Label: "Mini DisplayPort", Mate: "displayport.mini"},
			{Key: "video.vga", Label: "VGA"},
			{Key: "video.dvi_d", Label: "DVI-D"},
			{Key: "serial.de9", Label: "DE-9", Aliases: []string{"DB9"}},
			{Key: "ethernet.8p8c", Label: "8P8C", Aliases: []string{"RJ45", "RJ-45"}, Mate: "ethernet.8p8c"},
			{Key: "sas.8087", Label: "Internal Mini-SAS SFF-8087"},
			{Key: "sas.8088", Label: "External Mini-SAS SFF-8088"},
			{Key: "sas.8643", Label: "Internal Mini-SAS HD SFF-8643"},
			{Key: "sas.8644", Label: "External Mini-SAS HD SFF-8644"},
			{Key: "network.sfp", Label: "SFP"},
			{Key: "network.sfp_plus", Label: "SFP+"},
			{Key: "network.sfp28", Label: "SFP28"},
			{Key: "network.qsfp", Label: "QSFP"},
			{Key: "network.qsfp_plus", Label: "QSFP+"},
			{Key: "network.qsfp28", Label: "QSFP28"},
			{Key: "fiber.lc", Label: "LC"},
			{Key: "fiber.sc", Label: "SC"},
			{Key: "fiber.mpo", Label: "MPO"},
			{Key: "rf.sma", Label: "SMA"},
			{Key: "rf.rp_sma", Label: "RP-SMA"},
			{Key: "rf.bnc", Label: "BNC"},
			{Key: "audio.rca", Label: "RCA", Aliases: []string{"Phono"}, Mate: "audio.rca"},
			{Key: "audio.2_5", Label: "2.5 mm jack"},
			{Key: "audio.3_5", Label: "3.5 mm jack"},
			{Key: "audio.6_35", Label: "6.35 mm jack"},
			{Key: "audio.xlr3", Label: "3-pin XLR"},
			{Key: "audio.toslink", Label: "TOSLINK"},
			{Key: "dc.barrel", Label: "DC barrel"},
			{Key: "power.jst_ph", Label: "JST PH"},
			{Key: "power.jst_xh", Label: "JST XH"},
			{Key: "power.nema_1_15", Label: "NEMA 1-15"},
			{Key: "power.nema_5_15", Label: "NEMA 5-15"},
			{Key: "test.banana", Label: "Banana"},
			{Key: "test.probe", Label: "Test probe"},
			{Key: "wire.bare", Label: "Bare wire"},
			{Key: "auto.ring", Label: "Ring terminal"},
			{Key: "auto.spade", Label: "Spade terminal"},
			{Key: "auto.fuse_tap", Label: "Fuse tap"},
			{Key: "auto.socket_12v", Label: "Automotive 12 V"},
			{Key: "auto.bat", Label: "Battery feed"},
			{Key: "auto.acc", Label: "Accessory sense"},
			{Key: "auto.ground", Label: "Chassis ground"},
			{Key: "iec.c5", Label: "IEC C5", Mate: "iec.c6"},
			{Key: "iec.c6", Label: "IEC C6", Mate: "iec.c5"},
			{Key: "iec.c7", Label: "IEC C7", Mate: "iec.c8"},
			{Key: "iec.c8", Label: "IEC C8", Mate: "iec.c7"},
			{Key: "iec.c13", Label: "IEC C13", Mate: "iec.c14"},
			{Key: "iec.c14", Label: "IEC C14", Mate: "iec.c13"},
			{Key: "iec.c15", Label: "IEC C15", Mate: "iec.c16"},
			{Key: "iec.c16", Label: "IEC C16", Mate: "iec.c15"},
			{Key: "iec.c19", Label: "IEC C19", Mate: "iec.c20"},
			{Key: "iec.c20", Label: "IEC C20", Mate: "iec.c19"},
		}, Properties: []Property{
			{Key: "usb.rate", Label: "USB data rate", Kind: Number, Unit: BitsPerSecond},
			{Key: "usb.version", Label: "USB revision", Kind: "key"},
			{Key: "usb.pd", Label: "USB Power Delivery", Kind: "boolean"},
			{Key: "thunderbolt.version", Label: "Thunderbolt generation", Kind: "key"},
			{Key: "data.negotiated", Label: "Negotiated link rate", Kind: Number, Unit: BitsPerSecond},
			{Key: "data.payload", Label: "Measured payload rate", Kind: Number, Unit: BitsPerSecond},
			{Key: "power.rating", Label: "Rated power", Kind: Number, Unit: "mW"},
			{Key: "power.sustained", Label: "Sustained power", Kind: Number, Unit: "mW"},
			{Key: voltageProperty, Label: "Voltage", Kind: Number, Unit: "mV"},
			{Key: currentProperty, Label: "Current", Kind: Number, Unit: "mA"},
			{Key: "power.polarity", Label: "Polarity", Kind: "key"},
			{Key: "power.cutoff", Label: "Cutoff voltage", Kind: Number, Unit: "mV"},
			{Key: "power.fuse", Label: "Fuse rating", Kind: Number, Unit: "mA"},
			{Key: "power.input", Label: "Input voltage range", Kind: RangeKind, Unit: "mV"},
			{Key: "display.mode", Label: "Video mode", Kind: "mode"},
			{Key: "display.alt_mode", Label: "DisplayPort Alt Mode", Kind: "boolean"},
			{Key: "ethernet.category", Label: "Cable category", Kind: "key"},
			{Key: "ethernet.link", Label: "Ethernet link rate", Kind: Number, Unit: BitsPerSecond},
			{Key: "ethernet.poe", Label: "PoE class", Kind: "key"},
			{Key: "electrical.continuity", Label: "Continuity", Kind: "boolean"},
			{Key: "electrical.resistance", Label: "Resistance", Kind: Number, Unit: "mΩ"},
			{Key: "electrical.wiremap", Label: "Wire map", Kind: "key"},
			{Key: "audio.channels", Label: "Audio channels", Kind: "set"},
			{Key: "fiber.type", Label: "Fiber type", Kind: "key"},
			{Key: "rf.impedance", Label: "Impedance", Kind: Number, Unit: "Ω"},
			{Key: "wire.gauge", Label: "Wire gauge", Kind: Number, Unit: "AWG"},
			{Key: "wire.area", Label: "Conductor area", Kind: Number, Unit: "µm²"},
			{Key: "wire.conductors", Label: "Conductors", Kind: Number, Unit: "count"},
			{Key: "host.acceptance", Label: "Host acceptance", Kind: "key"},
			{Key: "protocol.support", Label: "Supported protocols", Kind: "set"},
			{Key: "certification.id", Label: "Certification", Kind: "key"},
			{Key: "marker.state", Label: "Marker read", Kind: "key"},
		}}
}

func (c Catalog) HasConnector(key string) bool {
	return slices.ContainsFunc(c.Connectors, func(v Connector) bool { return v.Key == key })
}
