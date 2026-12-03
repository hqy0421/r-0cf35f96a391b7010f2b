# ClauseChronicle

ClauseChronicle is an offline JSON service for synthetic regulations. A gazette publishes clause versions and corrections in one operation. Investigators can query a case under the record known on a given date, then reconstruct that date with later sources.

## Start

```sh
go test ./...
go run ./cmd/clausechronicle -fixture fixtures/gazettes.json -ledger ledger.json
```

Go 1.23 or later. The service defaults to `127.0.0.1:8080`. Omit `-ledger` for an in-memory run. One process owns the ledger file. The optional fixture submits notices through the same publication service as HTTP and can be replayed on restart. Inputs are synthetic. The service has no external calls.

## HTTP operations

| Method and endpoint | Input | Response |
| --- | --- | --- |
| `GET /health` | None | Current ledger sequence |
| `POST /v1/notices` | One notice shaped like an item in `fixtures/gazettes.json` | 201 with receipt for a new notice, 200 with the original receipt and `replay: true` for the same content, 409 for conflicting identity |
| `GET /v1/applicable` | `clause`, `scope`, `on`, `known`, optionally `filed` and `sequence` | Effective result and ledger sequence. `found: false` means no applicable text. A version activated by an implementation order returns both `source` (clause gazette) and `order` (施行令) |
| `POST /v1/compare` | `before` and `after` case objects for the same clause | Both decisions and changes by category |
| `POST /v1/corrections/{notice}/impact` | `cases`, an array of case objects | The effect of the selected gazette on each case using the same case facts and knowledge date immediately before and after the gazette was entered |
| `POST /v1/snapshots` | `context` with case facts, `roots` with clause keys, optional ledger `sequence` | Fixed prefix, all reachable applicable nodes, unavailable links and edges that close cycles |

Case objects use the same five fields as the applicable query without the ledger sequence. Supply clause keys through `roots` for export. Dates use YYYY-MM-DD. JSON requests are limited to 1 MiB.

```sh
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=waterway-notice&scope=inner-bay&on=2025-04-12&known=2025-04-12'
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=waterway-notice&scope=inner-bay&on=2025-04-12&known=2025-05-12'
curl -s -H 'Content-Type: application/json' -d '{"context":{"scope":"inner-bay","on":"2025-04-12","known":"2025-05-12"},"roots":["waterway-notice"]}' http://127.0.0.1:8080/v1/snapshots
```

The first request returns three days of notice. The second returns five and identifies the correction. With `filed=2025-03-30`, the original seven-day text remains applicable before June 1. Upland cases use the Union text.

## Interpretation

- A notice is visible from its publication date inclusive. A clause applies from its effective date inclusive and expires on its sunset date if supplied. Jurisdiction search follows inner-bay → harbor → union, or upland → union.
- A version names its predecessor by version ID, within the same clause and either the same or a broader scope. A triggered replacement suppresses that predecessor and its ancestry in the applicable scope. Sunset does not revive a replaced predecessor.
- A transition retains the predecessor only if a filing date was supplied, it precedes the filing cutoff, and the case date is before the retention end. Missing filing facts use the ordinary rule. Remaining candidates rank by narrower scope, newer effective date, newer publication date, later ledger sequence and finally ascending version ID.
- A correction changes text only for its target version, with the stated retroactive start. The latest visible correction by publication date and ledger order wins. The original version and both sources remain queryable. A delayed ingestion changes the current reconstruction and can be excluded by pinning the ledger sequence.
- References name clause keys and resolve using the case context. The export visits each clause once and records cyclic or missing links in traversal order.

## Implementation orders (施行令)

A published clause version may carry `"requires_order": true`. The version is then gazette-published with its own `takes_effect`, but it stays dormant until a visible implementation order actually activates it. The fixture `fixtures/implementation-orders.json` tells the rollout story: the Union dock-cargo standard `dock-new-1` (effective 2025-06-01, gated) is gazetted on 2025-02-10; Harbor's order `order-harbor-dock-11` is published 2025-07-14 and ratifies the start from 2025-06-01 for `harbor` and its subordinate `inner-bay`; Upland's own order `order-upland-dock-12` follows on 2025-09-02 for `upland`.

An order is an action inside a notice's `orders` array (a notice may mix `versions`, `corrections` and `orders`):

```json
{
  "id": "harbor-order-011",
  "title": "Harbor implementation order No. 11 for dock cargo permits",
  "published": "2025-07-14",
  "orders": [
    {
      "id": "order-harbor-dock-11",
      "target": "dock-new-1",
      "clause": "dock-cargo",
      "scope": "harbor",
      "applies_on": "2025-06-01"
    }
  ]
}
```

Order fields: `id` (the order key), `target` (the version ID it activates, present in the same or an earlier notice), `clause` (optional; when supplied it must equal the target version's clause — an order sent to the wrong clause is rejected), `scope` (a known jurisdiction), `applies_on` (operative start; it may predate publication to ratify the past, but not predate the target version's `takes_effect`), optional per-order `published` (defaults to the containing notice date) and `title`. Editorial aliases are accepted (`order_id`/`decree_id`/`number`, `target_version`/`version_id`, `clause_key`, `designated_scope`/`jurisdiction`, `effective_on`/`ratified_on`/`retroactive_from`, `published_on`/`issued_on`, and notice-level `implementation_orders`/`activation_orders`/`decrees`/singular `order`/`activation`/`decree`, plus gate aliases such as `order_required` or `activation: {"required": true}`). Unknown JSON keys are still rejected.

The rules hold on every read path (`/v1/applicable`, `/v1/explain`, dossiers, snapshots, reference register and case history):

- **Gate and old-clause persistence.** A gated version with no order public by `known` is ineligible. Once its written `takes_effect` date has arrived for `on` but the order is still unpublished, the dormant new version neither wins nor suppresses the predecessor it replaces — the original clause remains the answer. Explain marks the dormant version `awaiting-implementation-order`.
- **Retroactive ratification.** An order whose `applies_on` is on or before the case date activates the version even though the order is published after `on`; visibility stays bounded by `known` and by the pinned ledger `sequence`.
- **Jurisdiction-scoped rollout.** The order's `scope` must lie on the case lineage `[scope, parent, …, union]`. An order designating `harbor` switches `harbor` and `inner-bay`; the side branch `upland` and the `union` root keep the old answer until their own orders arrive months later. A visible but non-covering order yields the explain reason `order-designates-other-jurisdiction`; a covering order whose start is after the case date yields `order-before-ratified-start`.
- **Dual citation.** Every activated answer carries `result.source` (the clause gazette) and `result.order` (the implementation order: its publication notice, order ID, target, clause, scope and operative date). The same order object is also returned under the alias keys `activation`, `implementation_order` and `decree`. `POST /v1/explain` additionally returns an `orders` decision list (`selected`, `target-version-not-selected`, `outside-designated-jurisdiction`, `before-ratified-start`, `not-selected`) so editors can trace why each decree did or did not bind.
- **Rejection leaves no state.** Unknown target, clause/target mismatch ("sent to clause X but targets version … of clause Y"), unknown scope, invalid dates, duplicate order IDs and orders issued before their target gazette all return HTTP 400 (`model.ErrInvalid`); a repeated notice ID with different content returns 409. A rejected notice is never appended, so `/health` sequence and every reconstruction are unchanged.

Trace the same case at successive knowledge dates and ledger prefixes:

```sh
go run ./cmd/clausechronicle -fixture fixtures/implementation-orders.json -ledger orders.json
# inner-bay, facts on 2025-06-15: the old clause wins until the Harbor order is public
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=dock-cargo&scope=inner-bay&on=2025-06-15&known=2025-07-13'
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=dock-cargo&scope=inner-bay&on=2025-06-15&known=2025-07-14'
# the side branch and the root stay on the old clause; Upland switches on its own order date
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=dock-cargo&scope=upland&on=2025-06-15&known=2025-07-14'
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=dock-cargo&scope=upland&on=2025-06-15&known=2025-09-02'
curl -s 'http://127.0.0.1:8080/v1/applicable?clause=dock-cargo&scope=union&on=2025-06-15&known=2025-09-03'
# order catalog and editorial listing
curl -s 'http://127.0.0.1:8080/v1/orders?clause=dock-cargo'
curl -s 'http://127.0.0.1:8080/v1/notices?kind=order&scope=harbor'
```

`GET /v1/orders` accepts `sequence`, `known`, `clause` and exact `scope` filters and returns `{"sequence": N, "orders": [{"order": {…}, "notice": …, "published": …, "sequence": …}, …]}` sorted by public day, sequence and ID. Order arrivals also appear as `version`/`text`/`evidence` changes in `/v1/compare`, as `case-history` samples at the introducing sequence, as `orders` labels in dossier notice evidence and the Markdown source line ("activated by implementation order …"), and as the `target_activation_order` / `target_order_id` columns of the reference-register CSV. `audit-ledger` reports an `orders` count and validates order identity, target correspondence and operative dates. The narrative scenario is locked by `internal/httpapi/orders_test.go`.

## Research and editorial operations

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/scopes` | Display the known jurisdictions and their parent chain. |
| `GET /v1/notices` | Examine gazettes by publication date, jurisdiction, clause, action type (`version`, `correction`, `order`) or title. Use the returned sequence and before cursor to continue within the same prefix. |
| `GET /v1/orders` | List implementation orders (施行令) with their publication notice; filter by `sequence`, `known`, `clause` or exact `scope`. Whether an order binds a case is decided by `/v1/applicable` and `/v1/explain`. |
| `GET /v1/notices/{notice}/sourcebook` | Find the official source, predecessor, successor, errata and the implementation orders touching the notice's versions for a known date. The optional known date limits public sources. |
| `POST /v1/search` | Search effective clause text within a supplied case context. |
| `POST /v1/explain`, `POST /v1/scope-comparison` | See the reasons a known version was selected or compare jurisdictions on the same case date. |
| `POST /v1/register-review`, `POST /v1/register-review/csv` | Review a named set of cases against the same set of requested clauses, with optional chronological order. |
| `POST /v1/register-comparison`, `POST /v1/case-history` | Locate material differences as gazettes were added, with case facts and the public deadline fixed. |
| `POST /v1/notices/preview` | Preview validity and effects without committing the notice. |
| `POST /v1/dossiers`, `POST /v1/dossiers/markdown` | Gather a case's applicable rules, reference graph and original sources for review. |
| `POST /v1/reference-register`, `POST /v1/reference-register/csv` | List direct effective referrals, including unresolved targets. Group pagination by source clause. |
| `GET /v1/ledger/integrity` | Inspect publication identity, predecessors, corrections and as-yet unpublished targets within a chosen prefix. |

The same reports can be used on a saved ledger without starting a server. Run `go run ./cmd/clausechronicle audit-ledger -ledger ledger.json` for the ledger check. The `explain-case`, `review-register` and `build-dossier` commands accept a JSON request via `-input`. Use `-sequence` to limit the evidence, `-out` to write a separate report, and `-format csv` or `-format md` for register and dossier exports.
