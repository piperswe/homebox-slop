package receipts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

func TestAllocateDiscount(t *testing.T) {
	require.Equal(t, []int64{667, 333}, AllocateDiscount([]int64{10000, 5000}, 1000))
	require.Equal(t, []int64{334, 333, 333}, AllocateDiscount([]int64{1000, 1000, 1000}, 1000))
	require.Equal(t, []int64{0, 0}, AllocateDiscount([]int64{0, 0}, 500))
}
func TestNormalize(t *testing.T) {
	unit, discount := 19.99, 5.
	p := Parsed{Currency: "USD", Merchant: "Visa ending in 4242", Discount: &discount, Lines: []ParsedLine{{Description: "item", Quantity: 2, UnitPrice: &unit, Discount: &discount}}}
	for _, exp := range []int{2, 3} {
		reg := currencies.NewCurrencyService([]currencies.Currency{{Code: "USD", Decimals: exp}})
		h, l, err := Normalize(p, reg, false)
		require.NoError(t, err)
		require.Equal(t, "Visa [removed]", h.Merchant)
		require.Equal(t, exp, h.CurrencyExponent)
		require.Equal(t, []int64{3498, 34980}[exp-2], *l[0].LineTotal)
		require.Zero(t, l[0].AllocatedDiscount)
		// The line's own discount keeps the order discount from being shared,
		// which Purchase must see as needing review.
		require.Contains(t, h.Notes, "could not be allocated")
		p.Currency = "ZZZ"
		h, l, err = Normalize(p, reg, false)
		require.NoError(t, err)
		require.Nil(t, l[0].LineTotal)
		require.Contains(t, h.Notes, "Unknown currency")
		p.Currency = "USD"
	}
}
func TestTaskValidate(t *testing.T) {
	pages := []docextract.Page{{Number: 1}}
	for _, raw := range []string{`{"kind":"invoice","lines":[],"address":"unknown"}`, `{"kind":"invoice","lines":[]} {}`, `{"kind":"invoice","lines":[{"quantity":1,"description":"item","page":2}]}`} {
		require.Error(t, Task().Validate([]byte(raw), pages))
	}
}

type readMail struct{ t *testing.T }

func (x readMail) Extract(_ context.Context, _ docextract.Task, pages []docextract.Page) (json.RawMessage, error) {
	require.Len(x.t, pages, 6)
	require.NotEmpty(x.t, pages[0].Text)
	require.Contains(x.t, pages[1].Text, "Example order")
	return json.Marshal(Parsed{Kind: "invoice", Currency: "JPY", Lines: []ParsedLine{{Description: "Cable", Quantity: 1, Page: 2}}})
}
func TestParseNext_EMLWithPDFAttachment(t *testing.T) {
	data, err := os.ReadFile("../docextract/testdata/multipart_pdf.eml")
	require.NoError(t, err)
	s := Service{registry: currencies.NewCurrencyService([]currencies.Currency{{Code: "JPY"}})}
	h, l, err := s.extract(t.Context(), data, readMail{t})
	require.NoError(t, err)
	require.Equal(t, TruncatedNote, h.Notes)
	require.Len(t, l, 1)
	worked, err := s.ParseNext(t.Context())
	require.NoError(t, err)
	require.False(t, worked)
}

func TestBlockedParse_BusyConnectionKeepsTheAttempt(t *testing.T) {
	for _, err := range []error{ai.ErrCapacity, ai.ErrBudget, ai.ErrQuota, ai.ErrPolicy, ai.ErrReservation, ai.ErrAccounting, docextract.ErrBusy} {
		require.True(t, blockedParse(fmt.Errorf("admit: %w", err)), err)
	}
	require.False(t, blockedParse(docextract.ErrOutput))
	require.False(t, blockedParse(nil))
}
