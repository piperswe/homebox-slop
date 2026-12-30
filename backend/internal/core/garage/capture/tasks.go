package capture

import (
	"encoding/json"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

var invoiceFieldKinds = []string{
	"vehicle", "shop", "date", "odometer", "unit", "invoice", "currency", "total",
	"subtotal", "tax", "fee", "credit", "operation", "component", "historical_event",
}

var odometerFieldKinds = []string{"vehicle", "date", "odometer", "unit"}

const instructions = "Each field must cite its original page number. Mark ambiguous values uncertain. " +
	"Omit missing values and preserve contradictions as separate fields. " +
	"Use ISO dates and currency codes, decimal money with negative credits, and decimal meter values. " +
	"Use mi or km for distance only where shown. Avoid copying contact details or payment identifiers."

// InvoiceTask requests cited vehicle service evidence.
func InvoiceTask() docextract.Task {
	return docextract.FieldsTask("garage_capture", instructions, invoiceFieldKinds)
}

// OdometerTask excludes invoice fields and trip counters.
func OdometerTask() docextract.Task {
	return docextract.FieldsTask("garage_capture", instructions+" Extract the odometer, its unit, date and vehicle if visible. Exclude trip counters, range, and speed.", odometerFieldKinds)
}

// Task selects the schema for a validated Garage capture kind.
func Task(kind string) docextract.Task {
	if kind == config.CaptureOdometer {
		return OdometerTask()
	}
	return InvoiceTask()
}

// Decode checks even injected extractors against the allowed Garage fields.
func Decode(raw json.RawMessage, kind string, pages []docextract.Page) (docextract.Fields, error) {
	kinds := invoiceFieldKinds
	if kind == config.CaptureOdometer {
		kinds = odometerFieldKinds
	}
	return docextract.DecodeFields(raw, kinds, pages)
}
