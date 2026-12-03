package resolve

import (
	"slices"

	"clausechronicle/internal/ledger"
	"clausechronicle/internal/model"
)

// OrderEvidence cites the implementation order (施行令) that activated the
// chosen version, alongside the gazette entry that published the order.
type OrderEvidence struct {
	Evidence
	ID        string    `json:"id,omitempty"`
	Target    string    `json:"target,omitempty"`
	Clause    string    `json:"clause,omitempty"`
	Scope     string    `json:"scope,omitempty"`
	AppliesOn model.Day `json:"applies_on,omitempty"`
}

// OrderDecision explains how one implementation order was treated while
// reconstructing a case at its knowledge date.
type OrderDecision struct {
	OrderID   string    `json:"order_id,omitempty"`
	Notice    string    `json:"notice"`
	Target    string    `json:"target"`
	Clause    string    `json:"clause,omitempty"`
	Scope     string    `json:"scope"`
	AppliesOn model.Day `json:"applies_on"`
	Published model.Day `json:"published"`
	Sequence  uint64    `json:"sequence"`
	Decision  string    `json:"decision"`
}

type orderIndex struct {
	byTarget map[string][]ledger.OrderLocation
}

func buildOrderIndex(snapshot ledger.Snapshot) orderIndex {
	idx := orderIndex{byTarget: make(map[string][]ledger.OrderLocation)}
	for _, entry := range snapshot.Entries {
		for _, order := range entry.Notice.Orders {
			idx.byTarget[order.Target] = append(idx.byTarget[order.Target], ledger.OrderLocation{
				Order: order, Notice: entry.Notice.ID, Published: entry.Notice.Published, Sequence: entry.Sequence,
			})
		}
	}
	return idx
}

// choose returns the best order that is public by the knowledge date,
// designates the case jurisdiction or one of its subordinate locations
// (the order scope lies on the case lineage), and has ratified a start on
// or before the case date.
func (idx orderIndex) choose(v model.Version, q model.Query) *ledger.OrderLocation {
	var best *ledger.OrderLocation
	for i := range idx.byTarget[v.ID] {
		loc := &idx.byTarget[v.ID][i]
		if !orderApplies(loc, q) {
			continue
		}
		if best == nil || orderPreferred(*loc, *best, q) {
			best = loc
		}
	}
	return best
}

func orderApplies(loc *ledger.OrderLocation, q model.Query) bool {
	if loc.PublicDay() > q.Known {
		return false
	}
	if !slices.Contains(model.Lineage(q.Scope), loc.Order.Scope) {
		return false
	}
	return loc.Order.AppliesOn <= q.On
}

// gateReason explains why a RequiresOrder version has no activating order.
// It returns "" when a qualifying order exists.
func (idx orderIndex) gateReason(v model.Version, q model.Query) string {
	if idx.choose(v, q) != nil {
		return ""
	}
	sawVisible, sawCovering := false, false
	for i := range idx.byTarget[v.ID] {
		loc := &idx.byTarget[v.ID][i]
		if loc.PublicDay() > q.Known {
			continue
		}
		sawVisible = true
		if slices.Contains(model.Lineage(q.Scope), loc.Order.Scope) {
			sawCovering = true
		}
	}
	switch {
	case !sawVisible:
		return "awaiting-implementation-order"
	case !sawCovering:
		return "order-designates-other-jurisdiction"
	default:
		return "order-before-ratified-start"
	}
}

func orderPreferred(a, b ledger.OrderLocation, q model.Query) bool {
	lineage := model.Lineage(q.Scope)
	la := slices.Index(lineage, a.Order.Scope)
	lb := slices.Index(lineage, b.Order.Scope)
	if la != lb {
		return la < lb // narrower designated jurisdiction is more specific
	}
	if a.PublicDay() != b.PublicDay() {
		return a.PublicDay() > b.PublicDay()
	}
	if a.Sequence != b.Sequence {
		return a.Sequence > b.Sequence
	}
	if a.Order.ID != b.Order.ID {
		return a.Order.ID < b.Order.ID
	}
	return a.Notice < b.Notice
}

func orderEvidence(loc ledger.OrderLocation) *OrderEvidence {
	return &OrderEvidence{
		Evidence:  Evidence{Notice: loc.Notice, Published: loc.PublicDay(), Sequence: loc.Sequence},
		ID:        loc.Order.ID,
		Target:    loc.Order.Target,
		Clause:    loc.Order.Clause,
		Scope:     loc.Order.Scope,
		AppliesOn: loc.Order.AppliesOn,
	}
}
