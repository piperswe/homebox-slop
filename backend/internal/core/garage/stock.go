package garage

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrStockInput    = errors.New("invalid stock movement")
	ErrStockConflict = errors.New("stock movement conflicts with the available quantity")
)

// StockQuantity is a fixed-point count of millionths of one inventory unit.
// The integer fits in both supported databases and avoids rounding a reversal.
type StockQuantity int64

const (
	stockUnit      StockQuantity = 1_000_000
	maxStockAmount StockQuantity = 999_999_999_999_999_999
)

func ParseStockQuantity(value string) (StockQuantity, error) {
	if !entryDecimal.MatchString(value) {
		return 0, fmt.Errorf("%w: enter a nonnegative quantity with up to 12 whole and 6 fractional digits", ErrStockInput)
	}
	whole, fraction, _ := strings.Cut(value, ".")
	integer, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", 6-len(fraction)), 10, 64)
	return StockQuantity(integer), err
}

func (quantity StockQuantity) String() string {
	whole := strconv.FormatInt(int64(quantity/stockUnit), 10)
	fraction := quantity % stockUnit
	if fraction == 0 {
		return whole
	}
	if fraction < 0 {
		fraction = -fraction
		if whole == "0" {
			whole = "-0"
		}
	}
	return whole + "." + strings.TrimRight(fmt.Sprintf("%06d", fraction), "0")
}

// InventoryQuantity converts to Homebox's inventory quantity only if the
// original fixed-point value can be recovered from the stored double.
func (quantity StockQuantity) InventoryQuantity() (float64, error) {
	if quantity < 0 || quantity > maxStockAmount {
		return 0, fmt.Errorf("%w: quantity is outside the supported range", ErrStockInput)
	}
	value, err := strconv.ParseFloat(quantity.String(), 64)
	if err != nil {
		return 0, err
	}
	restored, err := StockQuantityFromInventory(value)
	if err != nil || restored != quantity {
		return 0, fmt.Errorf("%w: this quantity cannot be stored at its precision", ErrStockInput)
	}
	return value, nil
}

func StockQuantityFromInventory(quantity float64) (StockQuantity, error) {
	if quantity == 0 {
		return 0, nil
	}
	return ParseStockQuantity(strconv.FormatFloat(quantity, 'f', -1, 64))
}

type StockUse struct {
	LineID       uuid.UUID
	ItemID       uuid.UUID
	PurchaseItem uuid.UUID
	Quantity     StockQuantity
}

// StockMovement has a positive delta only when it reverses a prior debit.
type StockMovement struct {
	ID           uuid.UUID
	ReversalOf   uuid.UUID
	LineID       uuid.UUID
	ItemID       uuid.UUID
	PurchaseItem uuid.UUID
	Delta        StockQuantity
}

type StockPlan struct {
	Movements []StockMovement
	Balances  map[uuid.UUID]StockQuantity
}

type stockUseKey struct {
	line, item uuid.UUID
}

// PlanStockMovements replaces only the specified service lines' active debits.
// Explicitly reversing the original movement before adding a replacement keeps
// corrections auditable. Only the final balance is tested, so exchanging two
// allocations does not require extra stock while the edit is in flight.
func PlanStockMovements(balances map[uuid.UUID]StockQuantity, active []StockMovement, desired []StockUse) (StockPlan, error) {
	previous, err := indexActiveStock(active)
	if err != nil {
		return StockPlan{}, err
	}
	requested, err := indexRequestedStock(desired)
	if err != nil {
		return StockPlan{}, err
	}
	plan := StockPlan{Movements: make([]StockMovement, 0), Balances: make(map[uuid.UUID]StockQuantity)}
	net := make(map[uuid.UUID]*big.Int)
	for key, old := range previous {
		if !sameStockUse(requested[key], old) {
			movement := StockMovement{ReversalOf: old.ID, ItemID: old.ItemID, LineID: old.LineID, PurchaseItem: old.PurchaseItem, Delta: -old.Delta}
			plan.Movements = append(plan.Movements, movement)
			addStockDelta(net, movement)
		}
	}
	for key, use := range requested {
		if !sameStockUse(use, previous[key]) {
			movement := StockMovement{ItemID: key.item, LineID: key.line, PurchaseItem: use.PurchaseItem, Delta: -use.Quantity}
			plan.Movements = append(plan.Movements, movement)
			addStockDelta(net, movement)
		}
	}
	for id, change := range net {
		current, ok := balances[id]
		if !ok || current < 0 || current > maxStockAmount {
			return StockPlan{}, fmt.Errorf("%w: stock item has no valid balance", ErrStockInput)
		}
		result := change.Add(change, big.NewInt(int64(current)))
		if !result.IsInt64() || result.Sign() < 0 || result.Int64() > int64(maxStockAmount) {
			return StockPlan{}, fmt.Errorf("%w: stock item %s would have a balance outside the supported range", ErrStockConflict, id)
		}
		plan.Balances[id] = StockQuantity(result.Int64())
	}
	slices.SortFunc(plan.Movements, compareStockMovements)
	return plan, nil
}

func sameStockUse(use StockUse, movement StockMovement) bool {
	return use.Quantity == -movement.Delta && use.PurchaseItem == movement.PurchaseItem
}

func indexActiveStock(active []StockMovement) (map[stockUseKey]StockMovement, error) {
	previous := make(map[stockUseKey]StockMovement, len(active))
	seenIDs := make(map[uuid.UUID]bool, len(active))
	for _, movement := range active {
		key := stockUseKey{movement.LineID, movement.ItemID}
		if movement.ID == uuid.Nil || movement.ReversalOf != uuid.Nil || movement.LineID == uuid.Nil || movement.ItemID == uuid.Nil ||
			movement.Delta >= 0 || movement.Delta < -maxStockAmount || seenIDs[movement.ID] || previous[key].ID != uuid.Nil {
			return nil, fmt.Errorf("%w: expected one active debit per line and stock item", ErrStockInput)
		}
		seenIDs[movement.ID] = true
		previous[key] = movement
	}
	return previous, nil
}

func indexRequestedStock(desired []StockUse) (map[stockUseKey]StockUse, error) {
	requested := make(map[stockUseKey]StockUse, len(desired))
	for _, use := range desired {
		key := stockUseKey{use.LineID, use.ItemID}
		if use.LineID == uuid.Nil || use.ItemID == uuid.Nil || use.Quantity <= 0 || use.Quantity > maxStockAmount || requested[key].Quantity != 0 ||
			(use.PurchaseItem != uuid.Nil && use.PurchaseItem != use.ItemID) {
			return nil, fmt.Errorf("%w: enter one positive quantity per line and stock item", ErrStockInput)
		}
		requested[key] = use
	}
	return requested, nil
}

func compareStockMovements(a, b StockMovement) int {
	if a.Delta > 0 && b.Delta < 0 {
		return -1
	}
	if a.Delta < 0 && b.Delta > 0 {
		return 1
	}
	if byItem := slices.Compare(a.ItemID[:], b.ItemID[:]); byItem != 0 {
		return byItem
	}
	return slices.Compare(a.LineID[:], b.LineID[:])
}

func addStockDelta(net map[uuid.UUID]*big.Int, movement StockMovement) {
	if net[movement.ItemID] == nil {
		net[movement.ItemID] = new(big.Int)
	}
	net[movement.ItemID].Add(net[movement.ItemID], big.NewInt(int64(movement.Delta)))
}
