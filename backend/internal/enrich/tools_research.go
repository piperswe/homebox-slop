package enrich

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

func webSearch(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ Query string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if err := rc.Guard.Check(a.Query); err != nil {
		return ToolOutput{}, err
	}
	hits, err := rc.Research.Search.Search(ctx, a.Query, 10)
	return ToolOutput{Value: hits}, err
}

func pageRead(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ URL string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	rc.Retrieved.Attempted(a.URL)
	if err := rc.Guard.Check(a.URL); err != nil {
		return ToolOutput{}, err
	}
	page, err := rc.Research.Reader.Read(ctx, a.URL)
	if err == nil {
		rc.Retrieved.Fetched(page.URL)
	}
	return ToolOutput{Value: page}, err
}

func barcodeSources(rc *RunContext) []string {
	var names []string
	for _, name := range []string{"upcitemdb", "openfacts", "barcodespider", "discogs"} {
		if enabled(rc, StageIdentify, name) {
			names = append(names, name)
		}
	}
	return names
}

func barcodeLookup(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ Barcode string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	code, valid := gtin.Parse(a.Barcode)
	if !valid {
		return ToolOutput{}, errors.New("invalid product barcode")
	}
	if err := rc.Guard.Check(code); err != nil {
		return ToolOutput{}, err
	}
	var matches []map[string]string
	var failures []error
	for _, name := range barcodeSources(rc) {
		products, err := productlookup.LookupChecked(ctx, rc.Research.Barcode, code, []string{name})
		if err != nil {
			if errors.Is(err, sources.ErrReservation) || errors.Is(err, ErrPrivateOutbound) || ctx.Err() != nil {
				return ToolOutput{}, err
			}
			failures = append(failures, err)
		}
		for _, p := range products {
			row := map[string]string{"source": name}
			for field, value := range map[string]string{"name": p.Item.Name, "manufacturer": p.Manufacturer, "modelNumber": p.ModelNumber, "productBarcode": p.Barcode} {
				if value != "" && rc.Guard.Check(value) == nil {
					row[field] = value
					rc.Retrieved.AddLookup(name, field)
				}
			}
			matches = append(matches, row)
		}
	}
	if len(matches) == 0 {
		return ToolOutput{}, errors.Join(failures...)
	}
	return ToolOutput{Value: matches}, nil
}

// BindVIN keeps the vehicle identifier out of tool arguments and results.
// Call with the same guarded client used for this attempt's research.
func (r *Research) BindVIN(client *sources.Client, vin string) {
	r.decodeVIN = nil
	if client != nil && sources.ValidVIN(vin) {
		r.decodeVIN = func(ctx context.Context, access sources.VINAccess) (sources.VINRecord, error) {
			return sources.DecodeVIN(ctx, client, vin, access)
		}
	}
}

func vinAccess(rc *RunContext) sources.VINAccess {
	return sources.VINAccess{Enabled: enabled(rc, StageIdentify, "nhtsa"), Serials: rc.Model != nil && rc.Model.Allows(serialClass), Identifiers: rc.Caller.IdentifierAccess && rc.Caller.CredentialKind != "workload"}
}

func vinDecode(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	access := vinAccess(rc)
	if !access.Enabled || !access.Serials || !access.Identifiers {
		return ToolOutput{}, ErrPrivateOutbound
	}
	record, err := rc.Research.decodeVIN(ctx, access)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.Make != "" {
		rc.Retrieved.AddLookup("nhtsa", "manufacturer")
	}
	if record.Model != "" {
		rc.Retrieved.AddLookup("nhtsa", "modelNumber")
	}
	return ToolOutput{Value: record}, nil
}
