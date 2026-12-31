package capture

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

const (
	MaxCSVBytes = 256 << 10
	MaxCSVRows  = 100
	maxColumns  = 32
)

var ErrCSV = errors.New("capture CSV must have a unique header and at most 100 rows and 32 columns")

const CSVTemplate = "kind,date,order,value,unit,title,notes,source_id,disposition_type,date_precision,proceeds_minor\n" +
	"reading,2024-08-12,1,4000,mi,,,example-reading-1,,,\n" +
	"history,2024-08-11,,,,Inspect brakes,Previous owner records,example-history-1,,,\n" +
	"disposition,,,,,,Gift receipt did not specify a date,example-gift-1,gift,unknown,0\n"

var csvFields = []string{"kind", "date", "order", "value", "unit", "title", "notes", "source_id", "disposition_type", "date_precision", "proceeds_minor"}

const DispositionRow = "disposition"

type CSVRow struct {
	DispositionKind garage.DispositionKind      `json:"dispositionKind,omitempty"`
	DatePrecision   garage.DispositionPrecision `json:"datePrecision,omitempty"`
	ProceedsMinor   *int64                      `json:"proceedsMinor,omitempty"   extensions:"x-nullable,x-omitempty"`
	Number          int                         `json:"number"`
	Kind            string                      `json:"kind"`
	Date            string                      `json:"date"`
	Order           int                         `json:"order"`
	Value           string                      `json:"value"`
	Unit            string                      `json:"unit"`
	Title           string                      `json:"title"`
	Notes           string                      `json:"notes"`
	SourceID        string                      `json:"sourceId"`
	Problems        []string                    `json:"problems"`
}

type CSVPreview struct {
	Headers []string `json:"headers"`
	Rows    []CSVRow `json:"rows"`
}

func ReadCSV(data []byte, mapping map[string]string, today string) (CSVPreview, error) {
	if len(data) == 0 || len(data) > MaxCSVBytes || !docextract.ValidText(string(data), MaxCSVBytes) || len(mapping) > len(csvFields) {
		return CSVPreview{}, ErrCSV
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\uFEFF"))))
	reader.FieldsPerRecord = -1
	headers, err := reader.Read()
	if err != nil || len(headers) == 0 || len(headers) > maxColumns {
		return CSVPreview{}, ErrCSV
	}
	columns := make(map[string]int, len(headers))
	for i, name := range headers {
		name = strings.TrimSpace(name)
		if _, exists := columns[name]; exists || name == "" || !docextract.ValidText(name, 80) {
			return CSVPreview{}, ErrCSV
		}
		headers[i] = name
		columns[name] = i
	}
	for target, name := range mapping {
		_, exists := columns[name]
		if !slices.Contains(csvFields, target) || !exists {
			return CSVPreview{}, fmt.Errorf("%w: column mapping references an unknown column", ErrCSV)
		}
	}
	preview := CSVPreview{Headers: headers, Rows: []CSVRow{}}
	seen := make(map[string]bool)
	for {
		values, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(values) != len(headers) || len(preview.Rows) == MaxCSVRows {
			return CSVPreview{}, ErrCSV
		}
		line, _ := reader.FieldPos(0)
		row := readCSVRow(values, line, mapping, columns, today)
		if row.SourceID != "" {
			if seen[row.SourceID] {
				row.Problems = append(row.Problems, "Duplicate source ID in this CSV")
			}
			seen[row.SourceID] = true
		}
		preview.Rows = append(preview.Rows, row)
	}
	return preview, nil
}

func readCSVRow(values []string, line int, mapping map[string]string, columns map[string]int, today string) CSVRow {
	rawCell := func(field string) string {
		header := field
		if mapped, ok := mapping[field]; ok {
			header = mapped
		}
		if col, exists := columns[header]; exists {
			return values[col]
		}
		return ""
	}
	read := func(field string) string { return strings.TrimSpace(rawCell(field)) }
	row := CSVRow{
		Number: line, Kind: read("kind"), Date: read("date"), Value: read("value"), Unit: read("unit"),
		Title: read("title"), DispositionKind: garage.DispositionKind(read("disposition_type")), DatePrecision: garage.DispositionPrecision(read("date_precision")),
		Notes: read("notes"), SourceID: read("source_id"), Problems: []string{},
	}
	if row.Kind == DispositionRow {
		row.Notes = rawCell("notes")
	}
	validSourceID := docextract.ValidText(row.SourceID, 100)
	if !validSourceID || !docextract.ValidText(row.Title, 255) || !docextract.ValidText(row.Notes, 1000) ||
		!docextract.ValidText(string(row.DispositionKind), 7) || !docextract.ValidText(string(row.DatePrecision), 7) || !docextract.ValidText(row.Date, 10) || !docextract.ValidText(row.Unit, 16) || !docextract.ValidText(row.Value, 20) || !docextract.ValidText(row.Kind, 20) {
		// Keep a bounded source identifier without retaining oversized cells.
		if !validSourceID {
			row.SourceID = ""
		}
		return CSVRow{Number: line, SourceID: row.SourceID, Problems: []string{"A cell exceeds its allowed length"}}
	}
	row.Order = 1
	if order := read("order"); order != "" {
		row.Order, _ = strconv.Atoi(order)
	}

	switch row.Kind {
	case "reading":
		at := garage.UsagePoint{Date: row.Date, Order: row.Order}
		if at.Validate(today) != nil {
			row.Problems = append(row.Problems, "Use an observed date and a valid same-day order")
		}
		if row.Unit != "mi" && row.Unit != "km" {
			row.Problems = append(row.Problems, "Choose mi or km for an odometer reading")
		} else if _, err := garage.NormalizeQuantity(row.Value, row.Unit, garage.Distance); err != nil {
			row.Problems = append(row.Problems, "Enter a valid nonnegative odometer value")
		}
	case "history":
		if row.Date != "" && (!garage.ValidServiceDay(row.Date) || row.Date > today) {
			row.Problems = append(row.Problems, "Use YYYY-MM-DD or leave an unknown date empty")
		}
		if row.Title == "" {
			row.Problems = append(row.Problems, "Enter a title for the historical event")
		}
	case DispositionRow:
		validateDispositionRow(&row, read("proceeds_minor"), today)
	default:
		row.Problems = append(row.Problems, "Choose reading, history or disposition")
	}
	return row
}

func validateDispositionRow(row *CSVRow, raw, today string) {
	d := garage.DispositionFields{Kind: row.DispositionKind, Precision: row.DatePrecision, Date: row.Date, Notes: row.Notes}
	days, _ := d.Bounds()
	if err := d.Validate(); err != nil || days.From > today {
		row.Problems = append(row.Problems, "Choose a disposition type and a completed date or explicitly unknown precision")
	}
	if raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err != nil || n < 0 || n > garage.MaxMinorUnits {
			row.Problems = append(row.Problems, "Enter proceeds in nonnegative minor units or leave the amount empty")
		} else {
			row.ProceedsMinor = &n
		}
	}
}
