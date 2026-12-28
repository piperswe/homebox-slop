package garage

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// An untimed event still constrains the clocks of related events. Keep those
// constraints separate from the recorded times, so an order-only middle
// fitment cannot hide a contradiction between a child and an ancestor.
// Independent sibling slots are not joined merely because they share an order.
type installationClock struct {
	boundaries []installationBoundary
	partEvents map[installationPartDay][]int
	equal      []int
	later      [][]int
}

func newInstallationClock(boundaries []installationBoundary) *installationClock {
	c := &installationClock{
		boundaries: boundaries,
		partEvents: make(map[installationPartDay][]int),
		equal:      make([]int, len(boundaries)),
		later:      make([][]int, len(boundaries)),
	}
	slotEvents := make(map[installationSlot]int)
	for i, b := range boundaries {
		c.equal[i] = i
		key := installationPartDay{b.installation.PartID, b.at.Date}
		events := c.partEvents[key]
		if len(events) > 0 {
			c.connect(events[len(events)-1], i)
		}
		c.partEvents[key] = append(events, i)
		if b.installation.PositionID != uuid.Nil {
			slot := installationSlot{b.installation.HostID, b.installation.PositionID}
			if prior, ok := slotEvents[slot]; ok {
				c.connect(prior, i)
			}
			slotEvents[slot] = i
		}
	}
	return c
}

// The ordered part chains already constrain every same-day event on each
// ancestor. Connecting only the neighboring events (or one equal-order
// representative) preserves that relation without a quadratic list of edges.
func (c *installationClock) connectAssembly(i int, active map[uuid.UUID]Installation) {
	b := c.boundaries[i]
	for host := b.installation.HostID; host != uuid.Nil; host = active[host].HostID {
		events := c.partEvents[installationPartDay{host, b.at.Date}]
		n, found := slices.BinarySearchFunc(events, b.at.Order, func(j, order int) int {
			return cmp.Compare(c.boundaries[j].at.Order, order)
		})
		if found {
			c.connect(events[n], i)
			continue
		}
		if n > 0 {
			c.connect(events[n-1], i)
		}
		if n < len(events) {
			c.connect(i, events[n])
		}
	}
}

func (c *installationClock) root(i int) int {
	for c.equal[i] != i {
		c.equal[i] = c.equal[c.equal[i]]
		i = c.equal[i]
	}
	return i
}

func (c *installationClock) connect(i, j int) {
	a, b := c.boundaries[i].at, c.boundaries[j].at
	if a.Date != b.Date {
		return
	}
	if a.Order == b.Order {
		// Same-order events that share chronology represent the same local time.
		i, j = c.root(i), c.root(j)
		c.equal[max(i, j)] = min(i, j)
		return
	}
	if a.Order > b.Order {
		i, j = j, i
	}
	c.later[i] = append(c.later[i], j)
}

func (c *installationClock) validate() error {
	known := make([]string, len(c.boundaries))
	conflict := func() error {
		return fmt.Errorf("%w: local times disagree with installation event order", ErrInstallationInput)
	}
	for i, b := range c.boundaries {
		if b.at.Time == "" {
			continue
		}
		group := c.root(i)
		if known[group] != "" && known[group] != b.at.Time {
			return conflict()
		}
		known[group] = b.at.Time
	}
	// Equal-order groups are complete before propagation. All other edges point
	// to strictly later orders on the same date, so one chronological pass
	// suffices. A known earlier time is a lower bound, never an inferred stored
	// time; reject only if another recorded time violates that bound.
	lower := slices.Clone(known)
	for i, followers := range c.later {
		bound := lower[c.root(i)]
		for _, j := range followers {
			group := c.root(j)
			if known[group] != "" && known[group] < bound {
				return conflict()
			}
			lower[group] = max(lower[group], bound)
		}
	}
	return nil
}
