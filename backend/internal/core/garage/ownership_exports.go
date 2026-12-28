package garage

import (
	"cmp"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

var ownershipExclusions = []string{"financing", "separate_tax_accounting", "tolls", "parking", "insurance"}

func OwnershipExclusions() []string { return slices.Clone(ownershipExclusions) }

func (a CostAmount) Decimal() string { return a.ratio().FloatString(a.Exponent) }

type DispositionExportRow struct {
	ItemID uuid.UUID
	Disposition
}

func WriteOwnershipCSV(w io.Writer, period CostPeriod, category CostCategory, events []CostEvent, dispositions ...DispositionExportRow) error {
	writer := csv.NewWriter(w)
	header := []string{"item_id", "date_from", "date_to", "source", "source_id", "title", "category", "kind",
		"original_amount", "original_currency", "confirmed_amount", "confirmed_currency", "legacy_omitted", "disposition_type", "date_precision", "disposition_date", "source_notes"}
	if err := writer.Write(header); err != nil {
		return err
	}
	for _, event := range events {
		kind := ExpenseCharge
		if event.Credit {
			kind = ExpenseCredit
		}
		for i, portion := range event.Portions {
			if category != "" && portion.Category != category {
				continue
			}
			original, currency := csvCostAmount(portion.Amount)
			converted, convertedCurrency := "", ""
			if len(event.Converted) == len(event.Portions) {
				converted, convertedCurrency = csvCostAmount(event.Converted[i].Amount)
			}
			if err := writer.Write([]string{event.ItemID.String(), event.Date, event.DateTo, string(event.Source), event.ID.String(),
				csvSafeText(event.Title), string(portion.Category), kind, original, currency, converted, convertedCurrency,
				fmt.Sprint(event.LegacyOmitted), "", "", "", ""}); err != nil {
				return err
			}
		}
	}
	for _, disposition := range dispositions {
		day := ""
		if disposition.Precision == DispositionDay {
			day = disposition.Date
		}
		amount, currency := csvCostAmount(disposition.Proceeds)
		if err := writer.Write([]string{disposition.ItemID.String(), day, day, "disposition", disposition.ItemID.String(),
			"", "", "disposition", amount, currency, "", "", "false", string(disposition.Kind),
			string(disposition.Precision), disposition.Date, csvSafeText(disposition.Notes)}); err != nil {
			return err
		}
	}
	periodRow := make([]string, len(header))
	copy(periodRow, []string{"period", period.From, period.To})
	if err := writer.Write(periodRow); err != nil {
		return err
	}
	excludedRow := make([]string, len(header))
	excludedRow[0] = "excluded"
	copy(excludedRow[1:], ownershipExclusions)
	if err := writer.Write(excludedRow); err != nil {
		return err
	}
	writer.Flush()
	return writer.Error()
}

func csvCostAmount(amount *CostAmount) (string, string) {
	if amount == nil {
		return "", ""
	}
	return amount.Decimal(), csvSafeText(strings.ToUpper(amount.Currency))
}

func csvSafeText(s string) string {
	trimmed := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF' })
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + s
	}
	return s
}

type BuyerHistorySelection struct {
	CostPeriod
	Identity      bool        `json:"identity"`
	Identifiers   bool        `json:"identifiers"`
	Reading       bool        `json:"reading"`
	Titles        bool        `json:"titles"`
	PrivateNotes  bool        `json:"privateNotes"`
	Provider      bool        `json:"provider"`
	Build         bool        `json:"build"`
	Provenance    bool        `json:"provenance"`
	RetainedParts bool        `json:"retainedParts"`
	AttachmentIDs []uuid.UUID `json:"attachmentIds,omitempty" extensions:"x-nullable,x-omitempty"`
}

type BuyerVehicle struct {
	ModelYear *int   `json:"modelYear,omitempty" extensions:"x-nullable,x-omitempty"`
	Make      string `json:"make,omitempty"`
	Model     string `json:"model,omitempty"`
	VIN       string `json:"vin,omitempty"`
	Frame     string `json:"frame,omitempty"`
	Serial    string `json:"serial,omitempty"`
}

type BuyerHistoryEntry struct {
	Date       string   `json:"date,omitempty"`
	DateTo     string   `json:"dateTo,omitempty"`
	Kind       string   `json:"kind"`
	Title      string   `json:"title,omitempty"`
	Operations []string `json:"operations,omitempty"`
	Reading    string   `json:"reading,omitempty"`
	Provider   string   `json:"provider,omitempty"`
	Notes      string   `json:"notes,omitempty"`
	Provenance string   `json:"provenance,omitempty"`
}

type BuyerFile struct {
	Name      string `json:"name"`
	PrintPath string `json:"printPath"`
}

type BuyerHistory struct {
	CostPeriod
	Vehicle      BuyerVehicle        `json:"vehicle"`
	Entries      []BuyerHistoryEntry `json:"entries"`
	Files        []BuyerFile         `json:"files"`
	Redacted     []string            `json:"redacted"`
	PreviewToken string              `json:"previewToken"`
}

// BuyerHistoryInput is private source data. Only fields copied into
// BuyerHistory can be returned by the preview or rendered into the file.
type BuyerHistoryInput struct {
	Vehicle BuyerVehicle
	Entries []BuyerHistoryEntry
	Files   map[uuid.UUID]BuyerFile
}

func RedactBuyerHistory(in BuyerHistoryInput, fields BuyerHistorySelection) (BuyerHistory, error) {
	out := BuyerHistory{CostPeriod: fields.CostPeriod, Entries: []BuyerHistoryEntry{}, Files: []BuyerFile{},
		Redacted: []string{"owner_contacts", "purchase_and_sale_prices", "invoice_numbers", "provider_contacts", "storage_locations"}}
	if err := fields.Validate(); err != nil {
		return out, err
	}
	if len(fields.AttachmentIDs) > 25 {
		return out, fmt.Errorf("%w: choose up to 25 attachments", ErrOwnershipCost)
	}
	if fields.Identity {
		out.Vehicle.Make, out.Vehicle.Model, out.Vehicle.ModelYear = in.Vehicle.Make, in.Vehicle.Model, in.Vehicle.ModelYear
	} else {
		out.Redacted = append(out.Redacted, "vehicle_identity")
	}
	if fields.Identifiers {
		out.Vehicle.VIN, out.Vehicle.Frame, out.Vehicle.Serial = in.Vehicle.VIN, in.Vehicle.Frame, in.Vehicle.Serial
	} else {
		out.Redacted = append(out.Redacted, "full_identifiers")
	}
	for _, option := range []struct {
		chosen bool
		label  string
	}{
		{fields.Reading, "readings"}, {fields.Titles, "record_titles"}, {fields.PrivateNotes, "private_notes"},
		{fields.Provider, "provider_names"}, {fields.Build, "build_history"}, {fields.Provenance, "provenance"},
		{fields.RetainedParts, "retained_parts"},
	} {
		if !option.chosen {
			out.Redacted = append(out.Redacted, option.label)
		}
	}
	out.Redacted = append(out.Redacted, "unselected_attachments")
	for _, entry := range in.Entries {
		if (entry.Kind != "retained_part" && !fields.Includes(entry.Date, entry.DateTo)) || (entry.Kind == "build" && !fields.Build) ||
			(entry.Kind == "retained_part" && !fields.RetainedParts) || (entry.Kind == "provenance" && !fields.Provenance) {
			continue
		}
		out.Entries = append(out.Entries, redactBuyerEntry(entry, fields))
	}
	slices.SortStableFunc(out.Entries, func(a, b BuyerHistoryEntry) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.DateTo, b.DateTo), cmp.Compare(a.Kind, b.Kind))
	})
	seen := make(map[uuid.UUID]bool, len(fields.AttachmentIDs))
	for _, id := range fields.AttachmentIDs {
		file, ok := in.Files[id]
		if !ok || seen[id] {
			return out, fmt.Errorf("%w: attachment selection is invalid", ErrOwnershipCost)
		}
		out.Files = append(out.Files, file)
		seen[id] = true
	}
	return out, nil
}

func redactBuyerEntry(entry BuyerHistoryEntry, fields BuyerHistorySelection) BuyerHistoryEntry {
	if !fields.Titles {
		entry.Title = ""
	}
	if !fields.Reading {
		entry.Reading = ""
	}
	if !fields.Provider {
		entry.Provider = ""
	}
	if !fields.PrivateNotes {
		entry.Notes = ""
	}
	if !fields.Provenance {
		entry.Provenance = ""
	}
	return entry
}

// BuyerPreviewToken also binds the selected private originals' immutable
// versions. A changed preview requires review again before export.
func BuyerPreviewToken(report BuyerHistory, originals []string) (string, error) {
	report.PreviewToken = ""
	payload, err := json.Marshal(struct {
		Report    BuyerHistory
		Originals []string
	}{report, originals})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

var buyerHistoryHTML = template.Must(template.New("buyer history").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<title>Service history</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;max-width:52rem;margin:2rem auto;padding:0 1rem;color:#161616}
h1,h2,h3{line-height:1.2} article{border-top:1px solid #ccc;padding:.7rem 0;break-inside:avoid}
p,ul,h3{margin:.35rem 0} .notes{white-space:pre-wrap} @media print{body{margin:0;padding:0;color:#000}}
</style>
</head>
<body>
<h1>Service history</h1>
{{with .Vehicle}}
{{if or .ModelYear .Make .Model}}<p>{{if .ModelYear}}{{.ModelYear}} {{end}}{{.Make}} {{.Model}}</p>{{end}}
{{if .VIN}}<p>VIN: {{.VIN}}</p>{{end}}{{if .Frame}}<p>Frame: {{.Frame}}</p>{{end}}{{if .Serial}}<p>Serial: {{.Serial}}</p>{{end}}
{{end}}
{{if .From}}<p>From {{.From}}</p>{{end}}{{if .To}}<p>Through {{.To}}</p>{{end}}
{{range .Entries}}<article>
<h3>{{if .Date}}{{.Date}}{{if and .DateTo (ne .Date .DateTo)}} – {{.DateTo}}{{end}}{{else}}Date unknown{{end}}</h3>
<p>{{if eq .Kind "build"}}Build history{{else if eq .Kind "retained_part"}}Retained part{{else if eq .Kind "provenance"}}Provenance{{else if eq .Kind "historical"}}Historical service{{else}}Service{{end}}{{if .Title}} · {{.Title}}{{end}}</p>
{{if .Operations}}<ul>{{range .Operations}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if .Reading}}<p>{{.Reading}}</p>{{end}}{{if .Provider}}<p>{{.Provider}}</p>{{end}}
{{if .Provenance}}<p>{{.Provenance}}</p>{{end}}{{if .Notes}}<p class="notes">{{.Notes}}</p>{{end}}
</article>{{else}}<p>No history in this period.</p>{{end}}
{{if .Files}}<h2>Selected attachments</h2><ul>{{range .Files}}<li><a href="{{.PrintPath}}">{{.Name}}</a></li>{{end}}</ul>{{end}}
</body>
</html>
`))

func WriteBuyerHistoryHTML(w io.Writer, report BuyerHistory) error {
	return buyerHistoryHTML.Execute(w, report)
}
