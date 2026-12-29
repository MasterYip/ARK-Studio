#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Gated local production hot-deploy helper for ark-server (T-0471 / T-0718).
# Guards clean tree & main branch, runs preflight --deploy, rebuilds with embedded
# webui + agentdocs, verifies docs-check + real Chromium boot smoke, rotates
# timestamped backups (keeping newest N), and restarts the systemd user service.
#
# Usage:
#   bash scripts/dev/deploy_local.sh [options]
#     --service <systemd-unit>   systemd user unit (default: ark-server.service)
#     --port <port>              health probe port (default: 8890)
#     --bin <path>               target binary path (default: $HOME/.local/bin/ark-server)
#     --keep-backups <N>         number of ark-server.bak-* backups to keep (default: 5)
#     --skip-webgen              skip go generate ./internal/webui
#     --allow-dirty              allow deploying from a dirty working tree
#     --allow-non-main           allow deploying from a branch other than main
set -euo pipefail

SERVICE="${ARK_SERVER_SERVICE:-ark-server.service}"
PORT="${ARK_SERVER_PORT:-8890}"
BIN="${ARK_SERVER_BIN:-$HOME/.local/bin/ark-server}"
KEEP_BACKUPS="${ARK_KEEP_BACKUPS:-5}"
SKIP_WEBGEN=0
ALLOW_DIRTY=0
ALLOW_NON_MAIN=0

while [ $# -gt 0 ]; do
  case "$1" in
    --service) SERVICE="$2"; shift 2 ;;
    --port) PORT="$2"; shift 2 ;;
    --bin) BIN="$2"; shift 2 ;;
    --keep-backups) KEEP_BACKUPS="$2"; shift 2 ;;
    --skip-webgen) SKIP_WEBGEN=1; shift ;;
    --allow-dirty) ALLOW_DIRTY=1; shift ;;
    --allow-non-main) ALLOW_NON_MAIN=1; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

case "$KEEP_BACKUPS" in
  ''|*[!0-9]*)
    echo "FAIL: --keep-backups must be a non-negative integer (got '$KEEP_BACKUPS')" >&2
    exit 2
    ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

if [ -d "$HOME/ark-dev/go/bin" ]; then
  export PATH="$HOME/ark-dev/go/bin:$PATH"
fi
if [ -d "$HOME/.cargo/bin" ]; then
  export PATH="$HOME/.cargo/bin:$PATH"
fi

# Backup the current binary (if present) and rotate old timestamped backups,
# keeping only the newest KEEP_BACKUPS files.
backup_and_rotate_binary() {
  local bin_path="$1"
  local keep="$2"
  local bin_dir bin_name ts bak idx=0
  bin_dir="$(dirname "$bin_path")"
  bin_name="$(basename "$bin_path")"

  if [ -f "$bin_path" ]; then
    ts="$(date +%Y%m%d-%H%M%S)"
    bak="${bin_dir}/${bin_name}.bak-${ts}"
    while [ -e "$bak" ]; do
      idx=$((idx + 1))
      bak="${bin_dir}/${bin_name}.bak-${ts}-${idx}"
    done
    cp -p "$bin_path" "$bak"
    echo "Backup created: $bak"
  fi

  python3 - "$bin_dir" "$bin_name" "$keep" <<'PY'
import os, sys
from pathlib import Path

bin_dir = Path(sys.argv[1])
prefix = f"{sys.argv[2]}.bak-"
keep = int(sys.argv[3])
if not bin_dir.is_dir():
    raise SystemExit(0)
backups = [p for p in bin_dir.iterdir() if p.is_file() and p.name.startswith(prefix)]
backups.sort(key=lambda p: (p.stat().st_mtime_ns, p.name), reverse=True)
removed = 0
for old in backups[keep:]:
    try:
        old.unlink()
        removed += 1
    except OSError as exc:
        print(f"WARN: could not remove old backup {old}: {exc}", file=sys.stderr)
print(f"Backup rotation: kept {min(len(backups), keep)}/{len(backups)} (removed {removed}, limit={keep})")
PY
}

# Allow unit tests to source only the helper function without running deploy.
if [ "${ARK_DEPLOY_SOURCE_ONLY:-0}" = "1" ]; then
  return 0 2>/dev/null || exit 0
fi

# Guard 1: branch check (default: main only unless --allow-non-main).
BRANCH="$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo unknown)"
if [ "$ALLOW_NON_MAIN" -eq 0 ] && [ "$BRANCH" != "main" ]; then
  echo "FAIL: refusing to deploy from branch '$BRANCH' (expected 'main'). Pass --allow-non-main to override." >&2
  exit 1
fi

# Guard 2: clean working tree check (default: clean unless --allow-dirty).
DIRTY_STATUS="$(git status --porcelain --untracked-files=normal 2>/dev/null || true)"
if [ "$ALLOW_DIRTY" -eq 0 ] && [ -n "$DIRTY_STATUS" ]; then
  echo "FAIL: refusing to deploy from a dirty working tree. Commit/stash changes or pass --allow-dirty." >&2
  printf '%s\n' "$DIRTY_STATUS" | head -n 20 >&2
  exit 1
fi

START_TS="$(date +%s)"
echo "================================================================"
echo "ARK Studio Gated Hot-Deploy -> $SERVICE (port $PORT, branch $BRANCH)"
echo "================================================================"

echo "[Step 1/4] Pre-deploy Unified Preflight Gate (preflight.py --deploy)"
python3 -B scripts/dev/preflight.py --deploy

echo ""
echo "[Step 2/4] Build ark-server (embedded webui + agentdocs + docs-check)"
mkdir -p "$(dirname "$BIN")"
(
  cd ark_studio/server
  if [ "$SKIP_WEBGEN" -eq 0 ]; then
    go generate ./internal/webui
  fi
  go generate ./internal/agentdocs
  go build -o "${BIN}.new" ./cmd/ark-server
)
"${BIN}.new" docs-check

echo ""
echo "[Step 3/4] Real Browser Boot & Hot-Deploy Smoke Gate (${BIN}.new)"
SMOKE_ARGS=(--binary "${BIN}.new" --require-browser)
if [ -x "$BIN" ]; then
  SMOKE_ARGS+=(--prev-binary "$BIN")
fi
python3 scripts/dev/smoke_browser_boot.py "${SMOKE_ARGS[@]}"
backup_and_rotate_binary "$BIN" "$KEEP_BACKUPS"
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
EXPECTED_SW_VER="$(grep -m1 '^const CACHE_VERSION' ark_studio/web/sw.js || true)"
SW_VER="$( (curl -sk "https://127.0.0.1:${PORT}/sw.js" 2>/dev/null || curl -sf "http://127.0.0.1:${PORT}/sw.js") | grep -m1 '^const CACHE_VERSION' || true)"
if [ -z "$EXPECTED_SW_VER" ] || [ -z "$SW_VER" ] || [ "$SW_VER" != "$EXPECTED_SW_VER" ]; then
  echo "FAIL: live /sw.js CACHE_VERSION mismatch (live='${SW_VER}', expected='${EXPECTED_SW_VER}')" >&2
  exit 1
fi
ELAPSED="$(( $(date +%s) - START_TS ))"

echo "OK: $SERVICE active (${ELAPSED}s)"
echo "Health: $HEALTH"
echo "SW:     $SW_VER"
