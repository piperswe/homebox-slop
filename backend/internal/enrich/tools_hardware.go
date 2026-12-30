package enrich

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

const hardwareTool = "hardware_id"

func hardwareSpec() ai.ToolSpec {
	return ai.ToolSpec{Name: hardwareTool, Description: "Resolve public USB or PCI vendor and product IDs offline. Use exactly four hexadecimal digits per ID.", Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["bus","vendor","product"],"properties":{"bus":{"type":"string","enum":["usb","pci"]},"vendor":{"type":"string","pattern":"^[0-9a-fA-F]{4}$"},"product":{"type":"string","pattern":"^[0-9a-fA-F]{4}$"}}}`)}
}

func hardwareID(_ context.Context, _ *RunContext, raw json.RawMessage) (ToolOutput, error) {
	var input struct{ Bus, Vendor, Product string }
	if err := json.Unmarshal(raw, &input); err != nil {
		return ToolOutput{}, err
	}
	vendor, err := strconv.ParseUint(input.Vendor, 16, 16)
	if err != nil {
		return ToolOutput{}, err
	}
	product, err := strconv.ParseUint(input.Product, 16, 16)
	if err != nil {
		return ToolOutput{}, err
	}
	lookup := sources.LookupUSB
	if input.Bus == "pci" {
		lookup = sources.LookupPCI
	}
	v, p, ok := lookup(uint16(vendor), uint16(product))
	return ToolOutput{Value: map[string]any{"vendor": v, "product": p, "found": ok}}, nil
}
