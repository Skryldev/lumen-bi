#!/bin/bash
# Lumen BI — self-contained end-to-end smoke test against the running stack.
# Verifies: login, datasource connect (read-only), introspect, semantic draft,
# publish, query run, chart save, dashboard layout (If-Match), share link,
# public viewer and public card query (no auth), bad token rejection.
#
# Usage: BASE=http://localhost:3000 bash deploy/scripts/smoke.sh
# Requires an existing admin account (setup wizard already completed).
set -euo pipefail

BASE="${BASE:-http://localhost:3000}"
EMAIL="${SMOKE_EMAIL:-admin@lumen.local}"
PASSWORD="${SMOKE_PASSWORD:-}"

step() { echo "== $1"; }

# 1. Login (or accept SMOKE_TOKEN for an already-issued access token).
if [ -n "${SMOKE_TOKEN:-}" ]; then
  AUTH="Authorization: Bearer ${SMOKE_TOKEN}"
  step "using provided access token"
else
  if [ -z "$PASSWORD" ]; then
    echo "SMOKE_PASSWORD required (admin password)" >&2
    exit 2
  fi
  step "login as $EMAIL"
  AUTH="Authorization: Bearer $(curl -fsS -m 15 -X POST "$BASE/api/auth/login" \
    -H 'Content-Type: application/json' \
    -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" \
    | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')"
fi

# 2. Pick or create a data source pointing at the demo DB.
step "data source"
DS_LIST=$(curl -fsS -m 15 "$BASE/api/datasources" -H "$AUTH")
DSID=$(echo "$DS_LIST" | python3 -c '
import sys, json
d = json.load(sys.stdin)
items = d.get("items", [])
print(items[0]["id"] if items else "")
')
if [ -z "$DSID" ]; then
  DS=$(curl -fsS -m 15 -X POST "$BASE/api/datasources" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"name":"Smoke Demo","config":{"host":"demo-db","port":5432,"database":"shop","user":"lumen_reader","password":"demo_reader_password","ssl_mode":"disable"}}')
  DSID=$(echo "$DS" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
fi
echo "  datasource: ${DSID:0:8}"

# 3. Introspect.
step "introspect"
CODE=$(curl -sS -m 30 -o /dev/null -w '%{http_code}' -X POST "$BASE/api/datasources/$DSID/introspect" -H "$AUTH")
[ "$CODE" = "200" ] || { echo "FAIL: introspect $CODE"; exit 1; }
echo "  ok"

# 4. Semantic draft + publish.
step "semantic draft"
curl -fsS -m 60 -X POST "$BASE/api/semantic/datasources/$DSID/draft" -H "$AUTH" -o /dev/null
echo "  ok"
step "publish"
PUBV=$(curl -fsS -m 30 -X POST "$BASE/api/semantic/datasources/$DSID/publish" -H "$AUTH" \
  | python3 -c 'import sys,json; print(json.load(sys.stdin)["number"])')
echo "  version: $PUBV"

# 5. Query run.
step "query run"
R=$(curl -fsS -m 30 -X POST "$BASE/api/query/run" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"data_source_id\":\"$DSID\",\"spec\":{\"model\":\"orders\",\"measures\":[\"row_count\",\"total_cents_sum\"],\"dimensions\":[{\"name\":\"status\"}],\"limit\":10}}")
echo "$R" | python3 -c '
import sys, json
d = json.load(sys.stdin)
assert d["ok"] is True, d
print("  ok, rows:", d["row_count"])'

# 6. Save chart.
step "save chart"
CHART=$(curl -fsS -m 15 -X POST "$BASE/api/charts" -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"name":"Smoke Chart '"$(date +%s)"'","data_source_id":"'"$DSID"'","viz_type":"bar","query_spec":{"model":"orders","measures":["row_count"],"dimensions":[{"name":"status"}],"limit":10},"visibility":"workspace"}')
CHARTID=$(echo "$CHART" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
case "$CHARTID" in 00000000*) echo "FAIL: zero chart id"; exit 1;; esac
echo "  chart: ${CHARTID:0:8}"

# 7. Dashboard + layout (If-Match).
step "dashboard + layout"
DASH=$(curl -fsS -m 15 -X POST "$BASE/api/dashboards" -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"name":"Smoke Dashboard '"$(date +%s)"'"}')
DASHID=$(echo "$DASH" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
ETAG=$(echo "$DASH" | python3 -c 'import sys,json; print(json.load(sys.stdin)["etag"])')
L=$(curl -fsS -m 15 -X PUT "$BASE/api/dashboards/$DASHID/layout" -H "$AUTH" -H 'Content-Type: application/json' -H "If-Match: $ETAG" \
  -d '{"layout":[{"i":"c","x":0,"y":0,"w":6,"h":4}],"filters":[],"settings":{},"cards":[{"chart_id":"'"$CHARTID"'","kind":"chart","position":{"i":"c","x":0,"y":0,"w":6,"h":4}}]}')
echo "$L" | python3 -c 'import sys,json; assert json.load(sys.stdin)["ok"] is True'
echo "  ok"

# 8. Share + public viewer + public card query (no auth).
step "share link"
SHARE=$(curl -fsS -m 15 -X POST "$BASE/api/dashboards/$DASHID/share" -H "$AUTH" -H 'Content-Type: application/json' -d '{}')
SHARETOKEN=$(echo "$SHARE" | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')
[ -n "$SHARETOKEN" ] || { echo "FAIL: no share token"; exit 1; }
step "public dashboard (no auth)"
PUBJSON=$(curl -fsS -m 15 "$BASE/api/public/dashboards/$SHARETOKEN")
echo "$PUBJSON" | python3 -c '
import sys, json
d = json.load(sys.stdin)
assert d["cards"], d
print("  ok, name:", d["name"])'
CARDID=$(echo "$PUBJSON" | python3 -c 'import sys,json; print(json.load(sys.stdin)["cards"][0]["id"])')
step "public card query (no auth)"
Q=$(curl -fsS -m 30 -X POST "$BASE/api/public/query" -H 'Content-Type: application/json' \
  -d '{"token":"'"$SHARETOKEN"'","card_id":"'"$CARDID"'"}')
echo "$Q" | python3 -c '
import sys, json
d = json.load(sys.stdin)
assert d["ok"] is True, d
print("  ok, rows:", d["row_count"])'

# 9. Bad token rejected.
step "bad token -> 404"
CODE=$(curl -sS -m 10 -o /dev/null -w '%{http_code}' "$BASE/api/public/dashboards/badtoken")
[ "$CODE" = "404" ] || { echo "FAIL: expected 404, got $CODE"; exit 1; }
echo "  ok"

echo "SMOKE-ALL-PASS"
