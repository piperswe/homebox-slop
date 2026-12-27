package garage

import (
	"fmt"
	"time"
)

type DispositionKind string

const (
	DispositionSale    DispositionKind = "sale"
	DispositionGift    DispositionKind = "gift"
	DispositionOther   DispositionKind = "other"
	DispositionUnknown DispositionKind = "unknown"
)

type DispositionPrecision string

const (
	DispositionDay     DispositionPrecision = "day"
	DispositionMonth   DispositionPrecision = "month"
	DispositionYear    DispositionPrecision = "year"
	DispositionUndated DispositionPrecision = "unknown"
)

type DispositionFields struct {
	Kind      DispositionKind      `json:"kind"`
	Precision DispositionPrecision `json:"precision"`
	Date      string               `json:"date,omitempty"`
	Notes     string               `json:"notes,omitempty"`
}

type Disposition struct {
	DispositionFields
	Proceeds *CostAmount `json:"proceeds,omitempty" extensions:"x-nullable,x-omitempty"`
}

func (d DispositionFields) Validate() error {
	switch d.Kind {
	case DispositionSale, DispositionGift, DispositionOther, DispositionUnknown:
	default:
		return fmt.Errorf("%w: choose a disposition type", ErrOwnershipCost)
	}
	if !ServiceText(d.Notes, 1000, false) {
		return fmt.Errorf("%w: enter up to 1000 bytes of source notes", ErrOwnershipCost)
	}
	_, err := d.Bounds()
	return err
}

// Bounds returns inclusive civil dates for comparisons. Only Date and
// Precision describe the input and should be stored or displayed.
func (d DispositionFields) Bounds() (CostPeriod, error) {
	var layout string
	switch d.Precision {
	case DispositionDay:
		layout = time.DateOnly
	case DispositionMonth:
		layout = "2006-01"
	case DispositionYear:
		layout = "2006"
	case DispositionUndated:
		if d.Date == "" {
			return CostPeriod{}, nil
		}
	}
	if layout != "" {
		first, err := time.Parse(layout, d.Date)
		if err == nil && first.Year() >= 100 && first.Format(layout) == d.Date {
			last := first
			switch d.Precision {
			case DispositionMonth:
				last = first.AddDate(0, 1, -1)
			case DispositionYear:
				last = first.AddDate(1, 0, -1)
			case DispositionDay, DispositionUndated:
			}
			return CostPeriod{From: first.Format(time.DateOnly), To: last.Format(time.DateOnly)}, nil
		}
	}
	return CostPeriod{}, fmt.Errorf("%w: enter a date matching the disposition precision", ErrOwnershipCost)
}
