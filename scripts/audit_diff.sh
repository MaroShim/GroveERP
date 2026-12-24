#!/usr/bin/env bash
# ==============================================================================
# GroveERP Dual-AI Release Audit Diff Extractor (scripts/audit_diff.sh)
#
# Extracts modified production Go files between git revisions and formats
# a structured prompt for Antigravity & Claude adversarial pre-release audit.
#
# Usage:
#   ./scripts/audit_diff.sh [base_tag_or_commit] [target_commit]
# ==============================================================================

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

BASE="${1:-$(git describe --tags --abbrev=0 2>/dev/null || echo "HEAD~10")}"
TARGET="${2:-HEAD}"

OUT_DIR="${ROOT_DIR}/notes/reports"
mkdir -p "${OUT_DIR}"
OUT_FILE="${OUT_DIR}/AUDIT_DIFF_PROMPT.md"

DIFF_FILES=$(git diff --name-only "${BASE}" "${TARGET}" -- 'cmd/**/*.go' 'gateway/**/*.go' 'internal/**/*.go' 'services/**/*.go' \
    | grep -v '_test\.go$' \
    | grep -v '^internal/db/postgres/' \
    | grep -v '^internal/db/mariadb/' || true)

TOTAL_FILES=$(echo "${DIFF_FILES}" | grep -c . || true)

echo "=============================================================================="
echo " GroveERP Dual-AI Adversarial Audit Diff Extractor"
echo " Range : ${BASE} -> ${TARGET}"
echo " Files : ${TOTAL_FILES}"
echo "=============================================================================="

if [ "${TOTAL_FILES}" -eq 0 ]; then
    echo "No production Go files modified between ${BASE} and ${TARGET}."
    exit 0
fi

{
    echo "# GroveERP Dual-AI Audit Prompt (${BASE}..${TARGET})"
    echo ""
    echo "## Modified Production Files (${TOTAL_FILES})"
    echo '```'
    echo "${DIFF_FILES}"
    echo '```'
    echo ""
    echo "## Audit Checklist (GEMINI.md)"
    echo "1. Double-Entry Ledger Balancing: sum(dr) == sum(cr), WORM immutability, zero rounding leakage."
    echo "2. Transactional Integrity & Saga: Outbox + compensation idempotency, zero silent error swallowing."
    echo "3. High-Throughput Invariance: 1-Roundtrip CTEs, Write-Through Cache.Set, optimistic uniqueness."
    echo "4. Boundary Decoupling: Zero cross-domain direct imports and zero cross-domain physical FKs."
    echo ""
    echo "## Diff Stat"
    echo '```'
    git diff --stat "${BASE}" "${TARGET}" -- ${DIFF_FILES}
    echo '```'
} > "${OUT_FILE}"

echo "Audit prompt generated: ${OUT_FILE}"
