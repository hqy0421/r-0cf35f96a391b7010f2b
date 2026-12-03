package resolve

import (
	"cmp"
	"slices"

	"clausechronicle/internal/ledger"
	"clausechronicle/internal/model"
)

type SourceDecision struct {
	Version      string    `json:"version"`
	Scope        string    `json:"scope"`
	TakesEffect  model.Day `json:"takes_effect"`
	EndsBefore   model.Day `json:"ends_before,omitempty"`
	Replaces     string    `json:"replaces,omitempty"`
	PublicSource Evidence  `json:"source"`
	Decision     string    `json:"decision"`
}

type CorrectionDecision struct {
	Notice    string    `json:"notice"`
	Version   string    `json:"version"`
	AppliesOn model.Day `json:"applies_on"`
	Published model.Day `json:"published"`
	Sequence  uint64    `json:"sequence"`
	Decision  string    `json:"decision"`
}

type Explanation struct {
	Sequence    uint64               `json:"sequence"`
	Query       model.Query          `json:"query"`
	Lineage     []string             `json:"lineage"`
	Result      Result               `json:"result"`
	Versions    []SourceDecision     `json:"versions"`
	Corrections []CorrectionDecision `json:"corrections"`
	Orders      []OrderDecision      `json:"orders"`
}

func Explain(s ledger.Snapshot, query model.Query) (Explanation, error) {
	chosen, err := Find(s, query)
	if err != nil {
		return Explanation{}, err
	}
	out := Explanation{
		Sequence: s.Sequence, Query: query, Lineage: model.Lineage(query.Scope), Result: chosen,
		Versions: []SourceDecision{}, Corrections: []CorrectionDecision{}, Orders: []OrderDecision{},
	}
	catalog := ledger.Catalog(s)
	orders := buildOrderIndex(s)
	versions := catalog.VersionsFor(query.Clause)
	versionsByID := make(map[string]ledger.VersionLocation, len(versions))
	for _, version := range versions {
		versionsByID[version.Version.ID] = version
	}
	suppressed := suppressedVersions(versions, versionsByID, out.Lineage, query, orders)
	for _, item := range versions {
		// A case viewer may explain only documents that were public by its deadline.
		if item.Published > query.Known {
			continue
		}
		v := item.Version
		reason := explainVersion(item, chosen, out.Lineage, suppressed, query, orders)
		out.Versions = append(out.Versions, SourceDecision{
			Version: v.ID, Scope: v.Scope, TakesEffect: v.TakesEffect, EndsBefore: v.EndsBefore,
			Replaces: v.Replaces, PublicSource: Evidence{item.Notice, item.Published, item.Sequence},
			Decision: reason,
		})
		if !slices.Contains(out.Lineage, v.Scope) {
			continue
		}
		for _, correction := range catalog.Corrections(v.ID) {
			if correction.Published > query.Known {
				continue
			}
			out.Corrections = append(out.Corrections, explainCorrection(correction, chosen, query))
		}
	}
	out.Orders = explainOrders(catalog, chosen, query)
	slices.SortFunc(out.Corrections, func(a, b CorrectionDecision) int {
		return cmp.Or(cmp.Compare(a.Sequence, b.Sequence), cmp.Compare(a.Version, b.Version))
	})
	slices.SortFunc(out.Orders, func(a, b OrderDecision) int {
		return cmp.Or(cmp.Compare(a.Sequence, b.Sequence), cmp.Compare(a.Target, b.Target),
			cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.OrderID, b.OrderID))
	})
	return out, nil
}

func receivedTransition(v model.Version, query model.Query) bool {
	rule := v.Transition
	return rule != nil && query.Filed != "" && query.Filed < rule.FiledBefore && query.On < rule.RetainUntil
}

func suppressedVersions(versions []ledger.VersionLocation, byID map[string]ledger.VersionLocation,
	lineage []string, query model.Query, orders orderIndex) map[string]bool {
	out := make(map[string]bool)
	for _, item := range versions {
		v := item.Version
		if item.Published > query.Known || v.TakesEffect > query.On ||
			!slices.Contains(lineage, v.Scope) || receivedTransition(v, query) {
			continue
		}
		// A gated version with no qualifying order is dormant and cannot
		// suppress its predecessor.
		if v.RequiresOrder && orders.choose(v, query) == nil {
			continue
		}
		for id := v.Replaces; id != "" && !out[id]; id = byID[id].Version.Replaces {
			out[id] = true
		}
	}
	return out
}

func explainVersion(row ledger.VersionLocation, chosen Result, lineage []string,
	suppressed map[string]bool, q model.Query, orders orderIndex) string {
	version := row.Version
	switch {
	case chosen.Version == version.ID:
		return "selected"
	case !slices.Contains(lineage, version.Scope):
		return "outside-case-scope"
	case version.TakesEffect > q.On:
		return "before-effective-date"
	case receivedTransition(version, q):
		return "transition-keeps-predecessor"
	case version.RequiresOrder && orders.gateReason(version, q) != "":
		return orders.gateReason(version, q)
	case suppressed[version.ID]:
		return "replaced"
	case version.EndsBefore != "" && version.EndsBefore <= q.On:
		return "sunset"
	default:
		return "lower-precedence"
	}
}

// explainOrders lists every order targeting a version of the queried clause
// that was public by the knowledge deadline, with its treatment.
func explainOrders(catalog ledger.GazetteCatalog, chosen Result, q model.Query) []OrderDecision {
	out := []OrderDecision{}
	for _, location := range catalog.AllOrders() {
		target, known := catalog.Version(location.Order.Target)
		if !known || target.Version.Clause != q.Clause {
			continue
		}
		if location.PublicDay() > q.Known {
			continue
		}
		reason := "not-selected"
		switch {
		case chosen.Order != nil && chosen.Order.Sequence == location.Sequence &&
			chosen.Order.Notice == location.Notice && chosen.Order.ID == location.Order.ID:
			reason = "selected"
		case !slices.Contains(model.Lineage(q.Scope), location.Order.Scope):
			// The order targets the right clause but designates another
			// jurisdiction (or one of its branches), so it cannot bind here.
			reason = "outside-designated-jurisdiction"
		case location.Order.AppliesOn > q.On:
			reason = "before-ratified-start"
		case chosen.Version != location.Order.Target:
			// The order is geographically and temporally eligible, but its
			// target version lost the ordinary selection ranking.
			reason = "target-version-not-selected"
		}
		out = append(out, OrderDecision{
			OrderID: location.Order.ID, Notice: location.Notice, Target: location.Order.Target,
			Clause: location.Order.Clause, Scope: location.Order.Scope, AppliesOn: location.Order.AppliesOn,
			Published: location.PublicDay(), Sequence: location.Sequence, Decision: reason,
		})
	}
	return out
}

func explainCorrection(row ledger.CorrectionLocation, chosen Result, q model.Query) CorrectionDecision {
	correction := row.Correction
	reason := "not-selected"
	switch {
	case chosen.Version != correction.Target:
		reason = "version-not-selected"
	case correction.AppliesOn > q.On:
		reason = "before-correction-start"
	case chosen.Correction != nil && chosen.Correction.Sequence == row.Sequence:
		reason = "selected"
	}
	return CorrectionDecision{row.Notice, correction.Target, correction.AppliesOn, row.Published, row.Sequence, reason}
}
