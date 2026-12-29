package cables

import (
	"math"
	"math/bits"
)

// Allocation uses minor units throughout preview and commit. A missing market
// estimate stays unknown, including on rows whose known amounts round to zero.
type Allocation struct {
	Purchase int64  `json:"purchase"`
	Market   *int64 `json:"market"   extensions:"x-nullable"`
	Sold     int64  `json:"sold"`
	// Whether these prices were recorded. A share of a recorded price is recorded
	// too, even when it comes to 0. Any other 0 is an unknown price. They are left
	// out when false, so that a confirmation from before them can be repeated.
	PurchaseKnown bool `json:"purchaseKnown,omitempty" extensions:"x-nullable,x-omitempty"`
	SoldKnown     bool `json:"soldKnown,omitempty"     extensions:"x-nullable,x-omitempty"`
}

func MinorUnits(amount float64, decimals int) (int64, error) {
	if decimals < 0 || decimals > 18 {
		return 0, ErrInvalid
	}
	scale := math.Pow10(decimals)
	cents := math.Round(amount * scale)
	if math.IsNaN(cents) || math.Abs(cents) > 1<<52 || cents/scale != amount {
		return 0, ErrInvalid
	}
	return int64(cents), nil
}

// Allocate rounds cumulative shares so the final boundary is exactly the
// original amount. The intermediate product may exceed a machine word.
func (a Allocation) Allocate(weights []int64) ([]Allocation, error) {
	var total int64
	for _, w := range weights {
		if w < 0 || w > math.MaxInt64-total {
			return nil, ErrInvalid
		}
		total += w
	}
	if total == 0 {
		return nil, ErrInvalid
	}
	out := make([]Allocation, len(weights))
	var start int64
	for i, w := range weights {
		end := start + w
		share := func(n int64) int64 {
			boundary := func(position int64) int64 {
				magnitude := uint64(n)
				if n < 0 {
					magnitude = -magnitude
				}
				hi, lo := bits.Mul64(magnitude, uint64(position))
				q, rem := bits.Div64(hi, lo, uint64(total))
				if rem*2 >= uint64(total) {
					q++
				}
				if n < 0 {
					return -int64(q)
				}
				return int64(q)
			}
			return boundary(end) - boundary(start)
		}
		out[i] = Allocation{Purchase: share(a.Purchase), Sold: share(a.Sold), PurchaseKnown: a.PurchaseKnown, SoldKnown: a.SoldKnown}
		if a.Market != nil {
			out[i].Market = new(share(*a.Market))
		}
		start = end
	}
	return out, nil
}

type CutPlan struct {
	Digest      string     `json:"digest"`
	Currency    string     `json:"currency"`
	Decimals    int        `json:"decimals"`
	RemainingMM *int64     `json:"remainingMm" extensions:"x-nullable"`
	Output      Allocation `json:"output"`
	Spool       Allocation `json:"spool"`
}

// PlanCut charges trimming waste to the output that incurred it.
func (a Allocation) PlanCut(balance *int64, length, waste int64) (CutPlan, error) {
	if balance == nil || length <= 0 || waste < 0 || *balance < length || waste > *balance-length {
		return CutPlan{}, ErrInvalid
	}
	remaining := *balance - length - waste
	rows, err := a.Allocate([]int64{length + waste, remaining})
	if err != nil {
		return CutPlan{}, err
	}
	return CutPlan{RemainingMM: &remaining, Output: rows[0], Spool: rows[1]}, nil
}

// PlanAllocatedCut uses an explicit share of each monetary value, in basis
// points. It never infers stock from a marked length or an unknown balance.
func (a Allocation) PlanAllocatedCut(balance *int64, length, waste, share int64) (CutPlan, error) {
	if length <= 0 || waste < 0 || length > 1_000_000_000-waste || share < 0 || share > 10000 {
		return CutPlan{}, ErrInvalid
	}
	var remaining *int64
	if balance != nil {
		if length+waste > *balance {
			return CutPlan{}, ErrInvalid
		}
		remaining = new(*balance - length - waste)
	}
	values, err := a.Allocate([]int64{share, 10000 - share})
	if err != nil {
		return CutPlan{}, err
	}
	return CutPlan{RemainingMM: remaining, Output: values[0], Spool: values[1]}, nil
}
