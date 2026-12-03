package httpapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"clausechronicle/internal/ledger"
	"clausechronicle/internal/model"
	"clausechronicle/internal/reports"
	"clausechronicle/internal/resolve"
)

func orderFixture(t *testing.T) []model.Notice {
	t.Helper()
	data, err := os.ReadFile("../../fixtures/implementation-orders.json")
	if err != nil {
		t.Fatal(err)
	}
	var notices []model.Notice
	if err := json.Unmarshal(data, &notices); err != nil {
		t.Fatal(err)
	}
	return notices
}

func orderQuery(scope, on, known string) model.Query {
	return model.Query{Clause: "dock-cargo", Scope: scope, On: model.Day(on), Known: model.Day(known)}
}

func getOrderResult(t *testing.T, h http.Handler, query string) (uint64, resolve.Result) {
	t.Helper()
	var envelope struct {
		Sequence uint64         `json:"sequence"`
		Result   resolve.Result `json:"result"`
	}
	send(t, h, http.MethodGet, "/v1/applicable?clause=dock-cargo&"+query, nil, http.StatusOK, &envelope)
	return envelope.Sequence, envelope.Result
}

func assertDockAnswer(t *testing.T, h http.Handler, query string, sequence uint64, version, textPart, orderNotice, orderID string) {
	t.Helper()
	seq, result := getOrderResult(t, h, query)
	if seq != sequence {
		t.Fatalf("sequence = %d, want %d (query %s)", seq, sequence, query)
	}
	if result.Version != version || !strings.Contains(result.Text, textPart) {
		t.Fatalf("answer = version %q text %q, want %q containing %q (query %s)", result.Version, result.Text, version, textPart, query)
	}
	if orderNotice == "" {
		if result.Order != nil {
			t.Fatalf("expected no implementation order, got %+v", result.Order)
		}
		return
	}
	if result.Order == nil || result.Order.Notice != orderNotice || result.Order.ID != orderID {
		t.Fatalf("order citation = %+v, want notice %s id %s", result.Order, orderNotice, orderID)
	}
	// The dual-source citation is also exposed under the alias keys.
	if result.Activation == nil || result.Activation.Notice != orderNotice {
		t.Fatalf("activation alias missing: %+v", result.Activation)
	}
	if result.ImplementationOrder == nil || result.ImplementationOrder.ID != orderID {
		t.Fatalf("implementation_order alias missing: %+v", result.ImplementationOrder)
	}
	if result.Decree == nil || result.Decree.Scope != result.Order.Scope {
		t.Fatalf("decree alias missing: %+v", result.Decree)
	}
	if result.Source == nil || result.Source.Notice != "dock-gazette-010" {
		t.Fatalf("clause source missing: %+v", result.Source)
	}
}

// TestImplementationOrderRolloutIsKnowledgeAndJurisdictionScoped walks the
// exact story: a published clause waits for an implementation order; the
// clause date passes with no order yet so the old clause survives; a
// retroactive order switches only its designated jurisdiction and
// subordinates; sibling branches wait for their own orders; editors replay
// the same case at successive knowledge dates and ledger prefixes.
func TestImplementationOrderRolloutIsKnowledgeAndJurisdictionScoped(t *testing.T) {
	h := server(t, filepath.Join(t.TempDir(), "ledger.json"))
	for _, notice := range orderFixture(t) {
		send(t, h, http.MethodPost, "/v1/notices", notice, http.StatusCreated, nil)
	}

	const caseDate = "on=2025-06-15"
	// The clause's written date (2025-06-01) has arrived, but the harbor
	// order is not public until 2025-07-14: the old union clause stays.
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-06-01", 3,
		"dock-old-1", "without a handling permit", "", "")
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-07-13", 3,
		"dock-old-1", "without a handling permit", "", "")

	// On the order's publication day the retroactive ratification (start
	// 2025-06-01) switches inner-bay (a subordinate of harbor) to the new
	// clause, citing both the clause gazette and the order notice.
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-07-14", 3,
		"dock-new-1", "verified handling permit", "harbor-order-011", "order-harbor-dock-11")
	assertDockAnswer(t, h, "scope=harbor&"+caseDate+"&known=2025-07-14", 3,
		"dock-new-1", "verified handling permit", "harbor-order-011", "order-harbor-dock-11")

	// Before the ratified start the new version's own effective date still
	// bars it, even with the order public.
	assertDockAnswer(t, h, "scope=inner-bay&on=2025-05-31&known=2025-07-14", 3,
		"dock-old-1", "without a handling permit", "", "")

	// The harbor order never binds upland (a side branch under union) or
	// the union root itself: they keep the old answer until their own order.
	assertDockAnswer(t, h, "scope=upland&"+caseDate+"&known=2025-07-14", 3,
		"dock-old-1", "without a handling permit", "", "")
	assertDockAnswer(t, h, "scope=union&"+caseDate+"&known=2025-09-03", 3,
		"dock-old-1", "without a handling permit", "", "")

	// Months later the upland order arrives and switches upland.
	assertDockAnswer(t, h, "scope=upland&"+caseDate+"&known=2025-09-02", 3,
		"dock-new-1", "verified handling permit", "upland-order-012", "order-upland-dock-12")

	// The inner-bay case is unaffected by the upland order: the harbor
	// order remains its binding citation.
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-09-03", 3,
		"dock-new-1", "verified handling permit", "harbor-order-011", "order-harbor-dock-11")

	// Pinning the ledger prefix reconstructs the same case at ingestion
	// stages: before any order, after the harbor order, after both.
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-09-03&sequence=1", 1,
		"dock-old-1", "without a handling permit", "", "")
	assertDockAnswer(t, h, "scope=inner-bay&"+caseDate+"&known=2025-09-03&sequence=2", 2,
		"dock-new-1", "verified handling permit", "harbor-order-011", "order-harbor-dock-11")
	assertDockAnswer(t, h, "scope=upland&"+caseDate+"&known=2025-09-03&sequence=2", 2,
		"dock-old-1", "without a handling permit", "", "")

	// Compare the identical case across the order's knowledge boundary.
	before := orderQuery("inner-bay", "2025-06-15", "2025-07-13")
	after := before
	after.Known = "2025-07-14"
	var diff reports.Comparison
	send(t, h, http.MethodPost, "/v1/compare", map[string]any{"before": before, "after": after},
		http.StatusOK, &diff)
	if !slices.Equal(diff.Changes, []string{"version", "text", "evidence"}) {
		t.Fatalf("order comparison changes = %v", diff.Changes)
	}
	if diff.Before.Version != "dock-old-1" || diff.After.Version != "dock-new-1" ||
		diff.After.Order == nil || diff.After.Order.Notice != "harbor-order-011" {
		t.Fatalf("order comparison = %+v -> %+v", diff.Before, diff.After)
	}

	// The explain view records the order decision and the dormant reason.
	var explained resolve.Explanation
	send(t, h, http.MethodPost, "/v1/explain", map[string]any{"query": after}, http.StatusOK, &explained)
	if len(explained.Orders) != 1 || explained.Orders[0].Decision != "selected" ||
		explained.Orders[0].OrderID != "order-harbor-dock-11" {
		t.Fatalf("explain orders = %+v", explained.Orders)
	}
	decisions := map[string]string{}
	for _, version := range explained.Versions {
		decisions[version.Version] = version.Decision
	}
	if decisions["dock-new-1"] != "selected" || decisions["dock-old-1"] != "replaced" {
		t.Fatalf("explain version decisions = %v", decisions)
	}

	var waiting resolve.Explanation
	send(t, h, http.MethodPost, "/v1/explain", map[string]any{"query": before}, http.StatusOK, &waiting)
	if waiting.Result.Version != "dock-old-1" || len(waiting.Orders) != 0 {
		t.Fatalf("waiting explanation = %+v orders %+v", waiting.Result, waiting.Orders)
	}
	for _, version := range waiting.Versions {
		if version.Version == "dock-new-1" && version.Decision != "awaiting-implementation-order" {
			t.Fatalf("dormant gate reason = %q", version.Decision)
		}
	}

	// From the side branch's viewpoint the Harbor order is visible but
	// designates another jurisdiction: the version gate and the order row
	// both say so, while the old union clause stays selected.
	uplandEarly := orderQuery("upland", "2025-06-15", "2025-07-14")
	var uplandExplain resolve.Explanation
	send(t, h, http.MethodPost, "/v1/explain", map[string]any{"query": uplandEarly},
		http.StatusOK, &uplandExplain)
	if uplandExplain.Result.Version != "dock-old-1" || len(uplandExplain.Orders) != 1 ||
		uplandExplain.Orders[0].OrderID != "order-harbor-dock-11" ||
		uplandExplain.Orders[0].Decision != "outside-designated-jurisdiction" {
		t.Fatalf("upland early explain = result %+v orders %+v", uplandExplain.Result, uplandExplain.Orders)
	}
	for _, version := range uplandExplain.Versions {
		if version.Version == "dock-new-1" && version.Decision != "order-designates-other-jurisdiction" {
			t.Fatalf("upland gate reason = %q", version.Decision)
		}
	}

	// After the Upland order arrives its own order is selected, while the
	// Harbor order is recorded as designating another jurisdiction.
	uplandLate := orderQuery("upland", "2025-06-15", "2025-09-03")
	var uplandLateExplain resolve.Explanation
	send(t, h, http.MethodPost, "/v1/explain", map[string]any{"query": uplandLate},
		http.StatusOK, &uplandLateExplain)
	orderDecisions := map[string]string{}
	for _, order := range uplandLateExplain.Orders {
		orderDecisions[order.OrderID] = order.Decision
	}
	if orderDecisions["order-upland-dock-12"] != "selected" ||
		orderDecisions["order-harbor-dock-11"] != "outside-designated-jurisdiction" ||
		uplandLateExplain.Result.Order == nil ||
		uplandLateExplain.Result.Order.ID != "order-upland-dock-12" {
		t.Fatalf("upland late explain orders = %v result order %+v",
			orderDecisions, uplandLateExplain.Result.Order)
	}
}

// TestOrderCatalogSourcebookAndDossierGiveTheBasis checks the editorial
// surfaces where a case handler looks up the clause source and the order.
func TestOrderCatalogSourcebookAndDossierGiveTheBasis(t *testing.T) {
	h := server(t, "")
	for _, notice := range orderFixture(t) {
		send(t, h, http.MethodPost, "/v1/notices", notice, http.StatusCreated, nil)
	}

	var orders struct {
		Sequence uint64                 `json:"sequence"`
		Orders   []ledger.OrderLocation `json:"orders"`
	}
	send(t, h, http.MethodGet, "/v1/orders?clause=dock-cargo", nil, http.StatusOK, &orders)
	if len(orders.Orders) != 2 || orders.Sequence != 3 {
		t.Fatalf("order catalog by clause = %+v", orders)
	}
	var aliasOrders struct {
		Orders []ledger.OrderLocation `json:"orders"`
	}
	send(t, h, http.MethodGet, "/v1/implementation-orders?clause=dock-cargo", nil,
		http.StatusOK, &aliasOrders)
	if len(aliasOrders.Orders) != 2 {
		t.Fatalf("implementation-orders alias returned %d orders", len(aliasOrders.Orders))
	}
	send(t, h, http.MethodGet, "/v1/decrees?scope=harbor", nil, http.StatusOK, &aliasOrders)
	if len(aliasOrders.Orders) != 1 || aliasOrders.Orders[0].Order.ID != "order-harbor-dock-11" {
		t.Fatalf("decrees alias returned %+v", aliasOrders.Orders)
	}
	send(t, h, http.MethodGet, "/v1/orders?scope=harbor", nil, http.StatusOK, &orders)
	if len(orders.Orders) != 1 || orders.Orders[0].Order.ID != "order-harbor-dock-11" {
		t.Fatalf("order catalog by scope = %+v", orders.Orders)
	}
	send(t, h, http.MethodGet, "/v1/orders?known=2025-07-13", nil, http.StatusOK, &orders)
	if len(orders.Orders) != 0 {
		t.Fatalf("order catalog ignored knowledge date: %+v", orders.Orders)
	}
	send(t, h, http.MethodGet, "/v1/orders?known=2025-07-14", nil, http.StatusOK, &orders)
	if len(orders.Orders) != 1 {
		t.Fatalf("order catalog at harbor publication = %d", len(orders.Orders))
	}

	var listing ledger.Listing
	send(t, h, http.MethodGet, "/v1/notices?kind=order", nil, http.StatusOK, &listing)
	if listing.Matched != 2 || len(listing.Rows) != 2 || listing.Rows[0].ID != "upland-order-012" ||
		listing.Rows[0].Orders != 1 {
		t.Fatalf("order notice listing = %+v", listing)
	}
	send(t, h, http.MethodGet, "/v1/notices?kind=order&scope=harbor", nil, http.StatusOK, &listing)
	if listing.Matched != 1 || listing.Rows[0].ID != "harbor-order-011" {
		t.Fatalf("harbor order listing = %+v", listing)
	}

	var sourcebook ledger.SourceBreakdown
	send(t, h, http.MethodGet, "/v1/notices/dock-gazette-010/sourcebook?known=2025-07-13",
		nil, http.StatusOK, &sourcebook)
	if len(sourcebook.Orders) != 0 {
		t.Fatalf("sourcebook leaked future orders: %+v", sourcebook.Orders)
	}
	send(t, h, http.MethodGet, "/v1/notices/dock-gazette-010/sourcebook?known=2025-09-03",
		nil, http.StatusOK, &sourcebook)
	if len(sourcebook.Orders) != 2 {
		t.Fatalf("sourcebook missing rollout orders: %+v", sourcebook.Orders)
	}

	ctx := model.CaseContext{Scope: "inner-bay", On: "2025-06-15", Known: "2025-07-14"}
	dossierRequest := map[string]any{
		"case":    model.NamedCase{ID: "dock-case-1", Label: "Dock permit review", Context: ctx},
		"roots":   []string{"dock-cargo"},
		"trace":   true,
		"extract": true,
	}
	var dossier reports.Dossier
	send(t, h, http.MethodPost, "/v1/dossiers", dossierRequest, http.StatusOK, &dossier)
	orderNoticeFound := false
	for _, notice := range dossier.Notices {
		if notice.ID == "harbor-order-011" {
			orderNoticeFound = true
			if !slices.Contains(notice.Orders, "order-harbor-dock-11") {
				t.Fatalf("dossier notice orders = %v", notice.Orders)
			}
		}
	}
	if !orderNoticeFound {
		t.Fatalf("dossier omitted the implementation order notice: %+v", dossier.Notices)
	}
	var dockReasoning *resolve.Explanation
	for i := range dossier.Reasoning {
		if dossier.Reasoning[i].Query.Clause == "dock-cargo" {
			dockReasoning = &dossier.Reasoning[i]
		}
	}
	if dockReasoning == nil || dockReasoning.Result.Order == nil ||
		dockReasoning.Result.Order.Notice != "harbor-order-011" {
		t.Fatalf("dossier reasoning missing order basis: %+v", dossier.Reasoning)
	}
	markdown := export(t, h, "/v1/dossiers/markdown", dossierRequest)
	body := markdown.Body.String()
	if !strings.Contains(body, "activated by implementation order") ||
		!strings.Contains(body, `order\-harbor\-dock\-11`) ||
		!strings.Contains(body, "notice harbor-order-011") {
		t.Fatalf("markdown dossier missing order basis:\n%s", body)
	}

	var exportView reports.Export
	send(t, h, http.MethodPost, "/v1/snapshots", map[string]any{
		"context": ctx, "roots": []string{"dock-cargo"},
	}, http.StatusOK, &exportView)
	var snapshotNode *resolve.Result
	for i := range exportView.Nodes {
		if exportView.Nodes[i].Clause == "dock-cargo" {
			snapshotNode = &exportView.Nodes[i]
		}
	}
	if snapshotNode == nil || snapshotNode.Order == nil ||
		snapshotNode.Order.Notice != "harbor-order-011" {
		t.Fatalf("snapshot node missing order citation: %+v", exportView.Nodes)
	}

	var integrity ledger.Integrity
	send(t, h, http.MethodGet, "/v1/ledger/integrity", nil, http.StatusOK, &integrity)
	if integrity.OrderCount != 2 || len(integrity.Problems) != 0 {
		t.Fatalf("integrity = %+v problems %+v", integrity.OrderCount, integrity.Problems)
	}
}

// TestImplementationOrderMismatchIsRejectedAndLeaksNothing verifies the
// rejection rule: an order aimed at a missing or non-corresponding clause
// is a 400 publication, the ledger does not advance and the old answer
// remains; a correct order is then accepted.
func TestImplementationOrderMismatchIsRejectedAndLeaksNothing(t *testing.T) {
	h := server(t, "")
	send(t, h, http.MethodPost, "/v1/notices", orderFixture(t)[0], http.StatusCreated, nil)

	bad := func(notice map[string]any) {
		t.Helper()
		send(t, h, http.MethodPost, "/v1/notices", notice, http.StatusBadRequest, nil)
	}
	bad(map[string]any{
		"id": "bad-order-target", "title": "Bad target", "published": "2025-07-01",
		"orders": []map[string]any{{
			"id": "bad-ord-target", "target": "version-never-published", "scope": "harbor",
			"applies_on": "2025-06-01",
		}},
	})
	bad(map[string]any{
		"id": "bad-order-clause", "title": "Wrong clause correspondence", "published": "2025-07-01",
		"orders": []map[string]any{{
			"id": "bad-ord-clause", "target": "dock-new-1", "clause": "some-other-clause",
			"scope": "harbor", "applies_on": "2025-06-01",
		}},
	})
	bad(map[string]any{
		"id": "bad-order-scope", "title": "Unknown jurisdiction", "published": "2025-07-01",
		"orders": []map[string]any{{
			"id": "bad-ord-scope", "target": "dock-new-1", "scope": "atlantis",
			"applies_on": "2025-06-01",
		}},
	})
	bad(map[string]any{
		"id": "bad-order-date", "title": "Bad date", "published": "2025-07-01",
		"orders": []map[string]any{{
			"id": "bad-ord-date", "target": "dock-new-1", "scope": "harbor",
			"applies_on": "not-a-date",
		}},
	})

	var health struct {
		Sequence uint64 `json:"sequence"`
	}
	send(t, h, http.MethodGet, "/health", nil, http.StatusOK, &health)
	if health.Sequence != 1 {
		t.Fatalf("rejected publications advanced the ledger to %d", health.Sequence)
	}
	_, result := getOrderResult(t, h, "scope=inner-bay&on=2025-06-15&known=2025-09-03")
	if result.Version != "dock-old-1" || result.Order != nil {
		t.Fatalf("rejected orders leaked into the answer: %+v", result)
	}

	// The correctly corresponding harbor order is accepted afterwards.
	send(t, h, http.MethodPost, "/v1/notices", orderFixture(t)[1], http.StatusCreated, nil)
	assertDockAnswer(t, h, "scope=inner-bay&on=2025-06-15&known=2025-07-14", 2,
		"dock-new-1", "verified handling permit", "harbor-order-011", "order-harbor-dock-11")
}

// TestImplementationOrderAliasSchemaAndIngestHistory checks that editorial
// fixtures using alternate JSON vocabulary are accepted and that case-history
// traces the order wave for both the covered and the side jurisdiction.
func TestImplementationOrderAliasSchemaAndIngestHistory(t *testing.T) {
	h := server(t, "")
	aliasNotice := map[string]any{
		"id":        "alias-gazette-020",
		"title":     "Alias vocabulary gazette",
		"published": "2025-01-10",
		"versions": []map[string]any{
			{"id": "alias-old", "clause": "alias-clause", "scope": "union", "takes_effect": "2024-01-01",
				"text": "Old alias rule text."},
			{"id": "alias-new", "clause": "alias-clause", "scope": "union", "takes_effect": "2025-03-01",
				"replaces": "alias-old", "order_required": true, "text": "New alias rule text."},
		},
		"implementation_orders": []map[string]any{{
			"order_id": "alias-order-021", "target_version": "alias-new", "clause_key": "alias-clause",
			"designated_scope": "inner-bay", "effective_on": "2025-03-01",
		}},
	}
	send(t, h, http.MethodPost, "/v1/notices", aliasNotice, http.StatusCreated, nil)

	var envelope struct {
		Sequence uint64         `json:"sequence"`
		Result   resolve.Result `json:"result"`
	}
	send(t, h, http.MethodGet,
		"/v1/applicable?clause=alias-clause&scope=inner-bay&on=2025-03-15&known=2025-04-01",
		nil, http.StatusOK, &envelope)
	if envelope.Result.Version != "alias-new" || envelope.Result.Order == nil ||
		envelope.Result.Order.ID != "alias-order-021" || envelope.Result.Order.Scope != "inner-bay" {
		t.Fatalf("alias schema not honored: %+v", envelope.Result)
	}
	var uplandEnvelope struct {
		Sequence uint64         `json:"sequence"`
		Result   resolve.Result `json:"result"`
	}
	send(t, h, http.MethodGet,
		"/v1/applicable?clause=alias-clause&scope=upland&on=2025-03-15&known=2025-04-01",
		nil, http.StatusOK, &uplandEnvelope)
	if uplandEnvelope.Result.Version != "alias-old" || uplandEnvelope.Result.Order != nil {
		t.Fatalf("alias order must not bind a side branch: %+v", uplandEnvelope.Result)
	}

	// A clause that references the gated clause exposes the order basis in
	// the reference register, both as JSON and as the appended CSV columns.
	send(t, h, http.MethodPost, "/v1/notices", map[string]any{
		"id": "alias-user-gazette-022", "title": "Alias referencing clause", "published": "2025-02-01",
		"versions": []map[string]any{{
			"id": "alias-user-rule", "clause": "alias-user", "scope": "union",
			"takes_effect": "2025-01-01", "text": "A clause that points at alias-clause.",
			"references": []string{"alias-clause"},
		}},
	}, http.StatusCreated, nil)
	registerContext := model.CaseContext{Scope: "inner-bay", On: "2025-03-15", Known: "2025-04-01"}
	var register reports.ReferenceRegister
	send(t, h, http.MethodPost, "/v1/reference-register",
		map[string]any{"context": registerContext, "target": "alias-clause"}, http.StatusOK, &register)
	if len(register.Rows) != 1 || register.Rows[0].From != "alias-user" ||
		register.Rows[0].Target != "alias-clause" || register.Rows[0].Order == nil ||
		register.Rows[0].Order.ID != "alias-order-021" || register.Rows[0].Order.Notice != "alias-gazette-020" {
		t.Fatalf("reference register order row = %+v", register.Rows)
	}
	registerCSV := export(t, h, "/v1/reference-register/csv",
		map[string]any{"context": registerContext, "target": "alias-clause"})
	csvBody := registerCSV.Body.String()
	if !strings.Contains(csvBody, "target_activation_order,target_order_id") ||
		!strings.Contains(csvBody, "alias-gazette-020,alias-order-021") {
		t.Fatalf("reference CSV missing order columns/values:\n%s", csvBody)
	}

	// Ingest history over the narrative fixture: inner-bay changes at the
	// harbor order only; upland changes at its own later order.
	hh := server(t, "")
	for _, notice := range orderFixture(t) {
		send(t, hh, http.MethodPost, "/v1/notices", notice, http.StatusCreated, nil)
	}
	inner := orderQuery("inner-bay", "2025-06-15", "2025-09-03")
	var history reports.CaseHistory
	send(t, hh, http.MethodPost, "/v1/case-history", map[string]any{"query": inner, "from": 1},
		http.StatusOK, &history)
	if len(history.Changes) != 1 || history.Changes[0].Sequence != 2 ||
		history.End.Version != "dock-new-1" {
		t.Fatalf("inner-bay history = %+v", history.Changes)
	}
	upland := orderQuery("upland", "2025-06-15", "2025-09-03")
	var uplandHistory reports.CaseHistory
	send(t, hh, http.MethodPost, "/v1/case-history", map[string]any{"query": upland, "from": 1},
		http.StatusOK, &uplandHistory)
	if len(uplandHistory.Changes) != 1 || uplandHistory.Changes[0].Sequence != 3 ||
		uplandHistory.End.Order == nil || uplandHistory.End.Order.Notice != "upland-order-012" {
		t.Fatalf("upland history = %+v", uplandHistory.Changes)
	}
}
