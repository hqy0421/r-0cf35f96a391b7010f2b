#!/usr/bin/env bash
# Trace the implementation-order (施行令) rollout in
# fixtures/implementation-orders.json across knowledge dates and jurisdictions.
# Starts a temporary server, runs the headline queries, demonstrates the
# wrong-clause rejection, then shuts the server down.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
if [ -x /opt/go/bin/go ]; then export PATH="/opt/go/bin:$PATH"; fi

PORT="${PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"
WORK="$(mktemp -d)"
BIN="$WORK/clausechronicle"
LEDGER="$WORK/orders.json"
trap 'kill "${SERVER_PID:-}" 2>/dev/null || true; rm -rf "$WORK"' EXIT

echo "== building ClauseChronicle =="
(cd "$ROOT" && go build -o "$BIN" ./cmd/clausechronicle)

echo "== seeding fixtures/implementation-orders.json =="
"$BIN" -addr "127.0.0.1:${PORT}" -ledger "$LEDGER" \
  -fixture "$ROOT/fixtures/implementation-orders.json" >"$WORK/server.log" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 50); do
  if curl -s -o /dev/null "$BASE/health" 2>/dev/null; then break; fi
  sleep 0.2
done
curl -s "$BASE/health"; echo

show() {
  local label="$1"; shift
  echo
  echo "--- $label"
  echo "\$ curl $*"
  if command -v python3 >/dev/null 2>&1; then
    curl -s "$@" | python3 -m json.tool
  else
    curl -s "$@"
    echo
  fi
}

Q='clause=dock-cargo&scope=inner-bay&on=2025-06-15'
show 'inner-bay, known 2025-07-13: harbor order unpublished -> old clause' \
  "$BASE/v1/applicable?$Q&known=2025-07-13"
show 'inner-bay, known 2025-07-14: harbor order ratifies 2025-06-01 -> new clause + order' \
  "$BASE/v1/applicable?$Q&known=2025-07-14"
show 'inner-bay, case date 2025-05-31: before the ratified start -> old clause' \
  "$BASE/v1/applicable?clause=dock-cargo&scope=inner-bay&on=2025-05-31&known=2025-07-14"
show 'upland, known 2025-07-14: harbor order is outside this branch -> old clause' \
  "$BASE/v1/applicable?clause=dock-cargo&scope=upland&on=2025-06-15&known=2025-07-14"
show 'upland, known 2025-09-02: upland order arrives -> new clause + upland order' \
  "$BASE/v1/applicable?clause=dock-cargo&scope=upland&on=2025-06-15&known=2025-09-02"
show 'union root, known 2025-09-03: descendant orders do not bind the root -> old clause' \
  "$BASE/v1/applicable?clause=dock-cargo&scope=union&on=2025-06-15&known=2025-09-03"
show 'ledger prefix sequence=1: only the gazette exists -> old clause' \
  "$BASE/v1/applicable?$Q&known=2025-09-03&sequence=1"
show 'order catalog for dock-cargo' "$BASE/v1/orders?clause=dock-cargo"
show 'explain inner-bay at the harbor boundary' \
  -X POST "$BASE/v1/explain" -H 'Content-Type: application/json' \
  -d '{"query":{"clause":"dock-cargo","scope":"inner-bay","on":"2025-06-15","known":"2025-07-14"}}'

echo
echo "--- wrong-clause order submission must be rejected with HTTP 400"
curl -s -w '\nHTTP %{http_code}\n' -X POST "$BASE/v1/notices" \
  -H 'Content-Type: application/json' \
  -d '{"id":"demo-bad-clause","title":"Demo mismatch","published":"2025-08-01","orders":[{"id":"demo-bad-1","target":"dock-new-1","clause":"harvest-rights","scope":"harbor","applies_on":"2025-06-01"}]}'
echo "health after rejection (sequence must stay 3):"
curl -s "$BASE/health"; echo

echo
echo "--- audit-ledger on the seeded file"
"$BIN" audit-ledger -ledger "$LEDGER" | python3 -c 'import sys,json; d=json.load(sys.stdin); print({k:d[k] for k in ("sequence","notices","versions","orders")}); print("problems:", d["problems"])'

echo
echo "Demo complete."
