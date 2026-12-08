#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Gated local production hot-deploy helper for ark-server (T-0471).
# Runs the fast 5-gate consistency + real-App integration suite first and
# aborts before building or restarting the service if any gate fails.
#
# Usage:
#   bash scripts/dev/deploy_local.sh [--service <systemd-unit>] [--port 8890] [--skip-webgen]
set -euo pipefail

SERVICE="${ARK_SERVER_SERVICE:-ark-server.service}"
PORT="${ARK_SERVER_PORT:-8890}"
SKIP_WEBGEN=0

while [ $# -gt 0 ]; do
  case "$1" in
    --service) SERVICE="$2"; shift 2 ;;
    --port) PORT="$2"; shift 2 ;;
    --skip-webgen) SKIP_WEBGEN=1; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

if [ -d "$HOME/ark-dev/go/bin" ]; then
  export PATH="$HOME/ark-dev/go/bin:$PATH"
fi
if [ -d "$HOME/.cargo/bin" ]; then
  export PATH="$HOME/.cargo/bin:$PATH"
fi

START_TS="$(date +%s)"
echo "================================================================"
echo "ARK Studio Gated Hot-Deploy -> $SERVICE (port $PORT)"
echo "================================================================"

echo "[Step 1/4] Pre-deploy Fast Consistency & Cross-Package Integration Gate"
bash scripts/dev/verify_consistency.sh --fast

echo ""
echo "[Step 2/4] Build ark-server (with embedded webui)"
BIN="$HOME/.local/bin/ark-server"
mkdir -p "$(dirname "$BIN")"
(
  cd ark_studio/server
  if [ "$SKIP_WEBGEN" -eq 0 ]; then
    go generate ./internal/webui
  fi
  go build -o "${BIN}.new" ./cmd/ark-server
)

echo ""
echo "[Step 3/4] Real Browser Boot & Hot-Deploy Smoke Gate (${BIN}.new)"
python3 scripts/dev/smoke_browser_boot.py --binary "${BIN}.new"
mv -f "${BIN}.new" "$BIN"

echo ""
echo "[Step 4/4] Restart $SERVICE & Health Probe"
systemctl --user restart "$SERVICE"
sleep 2
STATUS="$(systemctl --user is-active "$SERVICE")"
if [ "$STATUS" != "active" ]; then
  echo "FAIL: $SERVICE status is $STATUS" >&2
  exit 1
fi

HEALTH="$(curl -sk "https://127.0.0.1:${PORT}/api/health" 2>/dev/null || curl -sf "http://127.0.0.1:${PORT}/api/health")"
SW_VER="$( (curl -sk "https://127.0.0.1:${PORT}/sw.js" 2>/dev/null || curl -sf "http://127.0.0.1:${PORT}/sw.js") | grep -m1 '^const CACHE_VERSION' || true)"
ELAPSED="$(( $(date +%s) - START_TS ))"

echo "OK: $SERVICE active (${ELAPSED}s)"
echo "Health: $HEALTH"
echo "SW:     $SW_VER"
