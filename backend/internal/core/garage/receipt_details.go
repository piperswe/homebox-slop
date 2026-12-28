package garage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const ReceiptPrefix = "receipt."

type ReceiptDetail struct {
	OperationDefinition
	Treatment    string `json:"treatment"`
	AmountPolicy string `json:"amountPolicy"`
	InvoiceWide  bool   `json:"invoiceWide"`
}

//go:embed receipt_details.json
var receiptDetailsJSON []byte

var receiptDetails = func() []ReceiptDetail {
	var details []ReceiptDetail
	if err := json.Unmarshal(receiptDetailsJSON, &details); err != nil {
		panic(err)
	}
	return details
}()

func ReceiptDetails() []ReceiptDetail {
	out := append([]ReceiptDetail(nil), receiptDetails...)
	for i := range out {
		out[i].OperationDefinition = cloneOperationDefinition(out[i].OperationDefinition)
	}
	return out
}

func IsReceiptDetail(key string) bool { return strings.HasPrefix(key, ReceiptPrefix) }

func ReceiptDetailByKey(key string) (ReceiptDetail, bool) {
	for _, detail := range receiptDetails {
		if detail.Key == key {
			detail.OperationDefinition = cloneOperationDefinition(detail.OperationDefinition)
			return detail, true
		}
	}
	return ReceiptDetail{}, false
}

func (r ReceiptDetail) ValidateReceipt(answers map[string]ServiceAnswer, price ServiceBreakdown) error {
	if err := r.ValidateAnswers(answers); err != nil {
		return err
	}
	if stated, ok := answers["stated_amount"]; ok {
		value, err := strconv.ParseInt(stated.Value, 10, 64)
		if err != nil || value < -MaxMinorUnits || value > MaxMinorUnits {
			return fmt.Errorf("%w: invalid reference amount", ErrServiceInput)
		}
	}
	if price.PartsMinor != nil || price.LaborMinor != nil || price.DiscountMinor != nil {
		return fmt.Errorf("%w: enter a single amount for a receipt detail", ErrServiceInput)
	}
	amount, err := price.Total()
	if err != nil || amount == nil {
		return err
	}
	switch r.AmountPolicy {
	case "nonnegative":
		if *amount >= 0 {
			return nil
		}
	case "nonpositive":
		if *amount <= 0 {
			return nil
		}
	case "signed_review":
		return nil
	}
	return fmt.Errorf("%w: amount does not apply to this receipt detail", ErrServiceInput)
}

type ServiceLineTotals struct {
	Sum               int64
	BeforeAdjustments int64
	Priced            bool
}

func (t *ServiceLineTotals) Add(key string, amount *int64) {
	if amount == nil {
		return
	}
	t.Priced = true
	t.Sum += *amount
	if !IsReceiptDetail(key) || *amount >= 0 {
		t.BeforeAdjustments += *amount
	}
}

func (t ServiceLineTotals) Validate(total *int64) error {
	if t.Priced && (total == nil || t.BeforeAdjustments < 0 || t.Sum > *total) {
		return fmt.Errorf("%w: line prices must reconcile to the recorded total", ErrServiceInput)
	}
	return nil
}
