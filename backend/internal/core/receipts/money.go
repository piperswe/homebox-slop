package receipts

import (
	"math/big"
	"sort"
	"strconv"
)

// AllocateDiscount apportions integer minor units, breaking equal remainders by line order.
func AllocateDiscount(totals []int64, d int64) []int64 {
	out := make([]int64, len(totals))
	sum := new(big.Int)
	for _, v := range totals {
		if v < 0 {
			return out
		}
		sum.Add(sum, big.NewInt(v))
	}
	if d <= 0 || sum.Cmp(big.NewInt(d)) < 0 {
		return out
	}
	rem := make([]*big.Int, len(out))
	order := make([]int, len(out))
	left := d
	for i, v := range totals {
		order[i] = i
		n := new(big.Int).Mul(big.NewInt(v), big.NewInt(d))
		rem[i] = new(big.Int)
		n.QuoRem(n, sum, rem[i])
		out[i] = n.Int64()
		left -= out[i]
	}
	sort.SliceStable(order, func(i, j int) bool { return rem[order[i]].Cmp(rem[order[j]]) > 0 })
	for _, i := range order[:left] {
		out[i]++
	}
	return out
}

func decimal(v float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'f', -1, 64))
	return r
}
func minor(v, qty float64, exp int) (int64, error) {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
	n := new(big.Rat).Mul(decimal(v), decimal(qty))
	n.Mul(n, new(big.Rat).SetInt(scale))
	return strconv.ParseInt(n.FloatString(0), 10, 64)
}
