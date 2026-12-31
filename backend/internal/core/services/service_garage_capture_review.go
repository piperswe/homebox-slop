package services

import (
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	warnDuplicateFile    = "This original was already used in a confirmed capture in this collection."
	warnDuplicateInvoice = "This vehicle already has a visit with the same invoice number and shop."
)

func (s *GarageService) captureWarnings(ctx Context, prepared preparedCapture, fields []docextract.Field) ([]string, error) {
	warnings := []string{}
	seen, err := s.repos.Garage.CaptureDigestSeen(ctx, ctx.GID, prepared.digest)
	if err != nil {
		return nil, err
	}
	if seen {
		warnings = append(warnings, warnDuplicateFile)
	}
	values := make(map[string]string, len(fields))
	conflicts := make(map[string]bool)
	hasUncertainty := false
	for _, f := range fields {
		v := strings.TrimSpace(f.Value)
		last, ok := values[f.Kind]
		if ok && !strings.EqualFold(last, v) && f.Kind != "operation" && f.Kind != "component" && f.Kind != "historical_event" {
			conflicts[f.Kind] = true
		}
		values[f.Kind] = v
		hasUncertainty = hasUncertainty || f.Uncertain
	}
	if len(fields) == 0 {
		warnings = append(warnings, "The capture did not find any fields. You can enter the details manually.")
	}
	if hasUncertainty {
		warnings = append(warnings, "Review the fields marked uncertain against the original.")
	}
	if len(conflicts) > 0 {
		warnings = append(warnings, "The original contains conflicting values. Choose the correct value before confirming.")
	}
	if vehicle := values["vehicle"]; vehicle != "" {
		identity := strings.ToLower(strings.Join([]string{prepared.item.Name, prepared.item.Manufacturer + " " + prepared.item.ModelNumber, prepared.item.SerialNumber}, " "))
		if !strings.Contains(identity, strings.ToLower(vehicle)) {
			warnings = append(warnings, "The vehicle on the original differs from the selected item's description. Check that it belongs here.")
		}
	}
	if values["odometer"] != "" {
		unit := strings.ToLower(values["unit"])
		if !slices.Contains([]string{"mi", "km"}, unit) {
			warnings = append(warnings, "The original does not identify a supported distance unit. Verify the display before recording mileage.")
		} else if _, err := garage.NormalizeQuantity(values["odometer"], unit, garage.Distance); err != nil {
			warnings = append(warnings, "The extracted odometer value needs correction.")
		}
	}
	if date := values["date"]; date != "" && !garage.ValidServiceDay(date) {
		warnings = append(warnings, "The exact date is uncertain. Historical events can use a partial or unknown date.")
	}
	if code := values["currency"]; code != "" {
		collection, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(code, collection.Currency) {
			warnings = append(warnings, "The source currency differs from the collection currency. Check the original before recording a cost.")
		}
	}
	if values["total"] != "" && values["subtotal"] != "" && !captureMoneyConflicts(conflicts) && !captureTotalMatches(values) {
		warnings = append(warnings, "The subtotal, tax, fees and credits do not reconcile with the extracted total.")
	}
	if invoice := values["invoice"]; invoice != "" {
		duplicate, err := s.repos.Garage.CaptureInvoiceSeen(ctx, ctx.GID, prepared.item.ID, invoice, values["shop"])
		if err != nil {
			return nil, err
		}
		if duplicate {
			warnings = append(warnings, warnDuplicateInvoice)
		}
	}
	return warnings, nil
}

var captureMoneyFields = []string{"subtotal", "tax", "fee", "credit"}

func captureMoneyConflicts(conflicts map[string]bool) bool {
	if conflicts["total"] {
		return true
	}
	return slices.ContainsFunc(captureMoneyFields, func(kind string) bool { return conflicts[kind] })
}

func captureTotalMatches(values map[string]string) bool {
	total, err := captureAmount(values["total"])
	if err != nil {
		return false
	}
	var sum big.Rat
	for _, kind := range captureMoneyFields {
		value := values[kind]
		if value == "" {
			continue
		}
		amount, err := captureAmount(value)
		if err != nil {
			return false
		}
		if kind == "credit" && amount.Sign() > 0 {
			return false
		}
		sum.Add(&sum, amount)
	}
	return total.Cmp(&sum) == 0
}

var captureMoneyPattern = regexp.MustCompile("^[+-]?([0-9]+([.][0-9]*)?|[.][0-9]+)$")

func captureAmount(value string) (*big.Rat, error) {
	if len(value) > 24 || !captureMoneyPattern.MatchString(value) {
		return nil, errors.New("invalid extracted money amount")
	}
	// A decimal point makes Rat interpret leading zeroes as decimal,
	// including when the extracted value contains no fractional digits.
	if !strings.ContainsRune(value, '.') {
		value += ".0"
	}
	amount, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, errors.New("invalid extracted money amount")
	}
	return amount, nil
}

func (s *GarageService) checkCaptureCSV(ctx Context, itemID uuid.UUID, digest string, rows []capture.CSVRow, now time.Time) error {
	if len(rows) == 0 {
		return nil
	}
	keys := make([]string, len(rows))
	for i, row := range rows {
		keys[i] = captureCSVKey(row, digest)
	}
	existing, err := s.repos.Garage.ExistingCaptureSourceKeys(ctx, ctx.GID, itemID, keys)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing)+len(keys))
	for _, key := range existing {
		seen[key] = true
	}
	readingByDay := make(map[garage.UsagePoint]bool)
	var previous *garage.UsagePoint
	var candidates []int
	for i := range rows {
		row := &rows[i]
		if seen[keys[i]] {
			row.Problems = append(row.Problems, "This source matches another imported or selected row")
		}
		seen[keys[i]] = true
		if row.Kind != "reading" {
			continue
		}
		point := garage.UsagePoint{Date: row.Date, Order: row.Order}
		if readingByDay[point] {
			row.Problems = append(row.Problems, "Another reading uses this date and same-day order")
		}
		readingByDay[point] = true
		if len(row.Problems) == 0 {
			candidates = append(candidates, i)
		}
		if previous != nil && garage.CompareUsagePoints(*previous, point) > 0 {
			row.Problems = append(row.Problems, "This reading precedes an earlier CSV line and will be checked in observed order")
		}
		previous = &point
	}
	return s.previewCaptureCSVReadings(ctx, itemID, rows, keys, candidates, now)
}

func (s *GarageService) previewCaptureCSVReadings(ctx Context, itemID uuid.UUID, rows []capture.CSVRow, keys []string, candidates []int, now time.Time) error {
	if len(candidates) == 0 {
		return nil
	}
	point := func(i int) garage.UsagePoint {
		return garage.UsagePoint{Date: rows[i].Date, Order: rows[i].Order}
	}
	slices.SortStableFunc(candidates, func(a, b int) int { return garage.CompareUsagePoints(point(a), point(b)) })
	changes := make([]repo.UsageReadingChange, len(candidates))
	for i, rowIndex := range candidates {
		row := rows[rowIndex]
		changes[i] = repo.UsageReadingChange{ItemID: itemID, Odometer: true, Source: "capture", ReviewedCapture: true,
			Update: repo.ReadingUpdate{SourceKey: keys[rowIndex], UsageObservation: garage.UsageObservation{
				At: point(rowIndex), RawValue: row.Value, Unit: row.Unit,
			}}}
	}
	problems, err := s.repos.Garage.PreviewCaptureReadings(ctx, ctx.GID, changes, now)
	if err != nil {
		return err
	}
	for i, problem := range problems {
		if problem != nil {
			row := &rows[candidates[i]]
			if ent.IsNotFound(problem) {
				row.Problems = append(row.Problems, "This item needs a primary distance counter")
			} else {
				row.Problems = append(row.Problems, "This reading does not fit the existing meter history or selected batch")
			}
		}
	}
	return nil
}
