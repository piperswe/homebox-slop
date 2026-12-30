package ai

import (
	"context"
	"errors"
)

// Meter admits each Converse wire attempt, including retries, before the
// AI allowance is reserved. An unbounded attempt has bound 0 and priced false.
type Meter interface {
	Begin(ctx context.Context, bound int64, priced bool) (Settle, error)
}

// Settle receives one bill in micro-USD per successful Begin. An unsent
// attempt costs zero. When known is false, the meter should retain the bound.
type Settle func(ctx context.Context, cost int64, known bool)

type meterKey struct{}

// WithMeter adds a caller's spending ledger to the AI layer's own accounting.
func WithMeter(ctx context.Context, m Meter) context.Context {
	return context.WithValue(ctx, meterKey{}, m)
}

type budgetError string

func (budgetError) Error() string { return ErrBudget.Error() }
func (budgetError) Unwrap() error { return ErrBudget }

const (
	monthlyCap        budgetError = "monthly_cap"
	missingPrice      budgetError = "missing_price"
	missingImageBound budgetError = "missing_image_bound"
)

// BudgetReason returns monthly_cap, missing_price or missing_image_bound
// for a classified ErrBudget, and the empty string otherwise.
func BudgetReason(err error) string {
	var reason budgetError
	if errors.As(err, &reason) {
		return string(reason)
	}
	return ""
}
