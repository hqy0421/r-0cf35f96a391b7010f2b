package httpapi

import (
	"net/http"

	"clausechronicle/internal/ledger"
	"clausechronicle/internal/model"
)

// orderCatalog lists implementation orders (施行令) in the chosen prefix,
// optionally limited to those public by a knowledge date and to one clause
// or designated jurisdiction. Resolution of which order actually binds a
// case happens in /v1/applicable and /v1/explain.
func (a api) orderCatalog(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	if err := parameters(values, "sequence", "known", "clause", "scope"); err != nil {
		reply(w, 0, nil, err)
		return
	}
	asOf, err := getSequence(values)
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	snapshot, err := selectSequence(a.ledger.Snapshot(), asOf)
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	known := model.Day(values.Get("known"))
	if known != "" && !known.Valid() {
		reply(w, 0, nil, model.Invalid("known must be a valid YYYY-MM-DD date"))
		return
	}
	clause := values.Get("clause")
	scope := values.Get("scope")
	if clause != "" && !model.Key(clause) {
		reply(w, 0, nil, model.Invalid("invalid clause filter"))
		return
	}
	if scope != "" && len(model.Lineage(scope)) == 0 {
		reply(w, 0, nil, model.Invalid("unknown scope filter"))
		return
	}
	catalog := ledger.Catalog(snapshot)
	rows := make([]ledger.OrderLocation, 0)
	for _, location := range catalog.AllOrders() {
		if known != "" && location.PublicDay() > known {
			continue
		}
		if scope != "" && location.Order.Scope != scope {
			continue
		}
		if clause != "" {
			target, ok := catalog.Version(location.Order.Target)
			if (!ok || target.Version.Clause != clause) && location.Order.Clause != clause {
				continue
			}
		}
		rows = append(rows, location)
	}
	write(w, http.StatusOK, struct {
		Sequence uint64                 `json:"sequence"`
		Orders   []ledger.OrderLocation `json:"orders"`
	}{snapshot.Sequence, rows})
}
