package garage

type RestorationPlanningCost struct {
	Estimate, Commitment *CostAmount
	Complete             bool
}

type RestorationCosts struct {
	Budget      *CostAmount     `json:"budget,omitempty" extensions:"x-nullable,x-omitempty"`
	Estimates   []CurrencyTotal `json:"estimates"`
	Commitments []CurrencyTotal `json:"commitments"`
	Actual      CostTotals      `json:"actual"`
	Projected   []CurrencyTotal `json:"projected"`
	Unpriced    int             `json:"unpriced"`
}

// RestorationCostRollup treats budget, estimates, obligations and paid costs
// as separate measures. Projected spend uses the commitment in preference to
// its estimate and includes only work which remains on an active item.
func RestorationCostRollup(budget *CostAmount, tasks []RestorationPlanningCost, actual CostTotals, projectActive bool) RestorationCosts {
	out := RestorationCosts{Budget: budget, Actual: actual}
	estimates, commitments, projected := make(costSum), make(costSum), make(costSum)
	for _, task := range tasks {
		if task.Estimate != nil {
			estimates.add(*task.Estimate, false)
		}
		if task.Commitment != nil {
			commitments.add(*task.Commitment, false)
		}
		if projectActive && !task.Complete {
			amount := task.Commitment
			if amount == nil {
				amount = task.Estimate
			}
			if amount != nil {
				projected.add(*amount, false)
			} else {
				out.Unpriced++
			}
		}
	}
	out.Estimates, out.Commitments, out.Projected = estimates.totals(), commitments.totals(), projected.totals()
	return out
}
