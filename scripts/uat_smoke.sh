#!/usr/bin/env bash
# ==============================================================================
# GroveERP Black-Box UAT Smoke Script (scripts/uat_smoke.sh)
#
# Verifies live HTTP endpoints, JWT auth, REST APIs, Dashboard views,
# and PDF/CSV exports against a running GroveERP gateway.
#
# Usage:
#   BASE_URL=http://localhost:8080 ./scripts/uat_smoke.sh
# ==============================================================================

set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"

echo "[UAT] Checking health probes at ${BASE_URL}..."
curl -fsS "${BASE_URL}/livez" >/dev/null
curl -fsS "${BASE_URL}/readyz" >/dev/null
curl -fsS "${BASE_URL}/swagger/doc.json" >/dev/null

echo "[UAT] Checking all 8 dashboard LNB views..."
for tab in overview crm logistics finance hrm events procurement payroll; do
    code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE_URL}/dashboard/views/${tab}")
    if [ "${code}" != "200" ]; then
        echo "[UAT] FAIL: /dashboard/views/${tab} returned HTTP ${code}"
        exit 1
    fi
done

echo "[UAT] Checking CSV export and Financial Statements PDF..."
curl -fsS "${BASE_URL}/dashboard/orders/export.csv" >/dev/null
curl -fsS "${BASE_URL}/dashboard/finance/statements/pdf" | head -c 4 | grep -q "%PDF"

echo "[UAT] Checking JWT auth token issuance..."
TOKEN=$(curl -fsS -X POST "${BASE_URL}/api/auth/token" \
    -H "Content-Type: application/json" \
    -d '{"user_id":"usr_uat","email":"uat@grove.io","role":"admin"}' \
    | python3 -c "import sys,json; print(json.load(sys.stdin).get('token',''))")

if [ -z "${TOKEN}" ]; then
    echo "[UAT] FAIL: empty JWT token"
    exit 1
fi

echo "[UAT] Checking authenticated /api/products & /api/customers..."
curl -fsS -H "Authorization: Bearer ${TOKEN}" "${BASE_URL}/api/products" >/dev/null
curl -fsS -H "Authorization: Bearer ${TOKEN}" "${BASE_URL}/api/customers" >/dev/null

echo "[UAT] PASS: All black-box UAT checks succeeded."
