#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Unified 6-gate repo consistency suite for ARK Studio (Desktop / Web / Go backend).
# Aligned with D-0238 / D-0239 / T-0328 / T-0455 (and Android T-0454 verify_consistency.sh).
#
# Usage:
#   bash scripts/dev/verify_consistency.sh [--fast]
#
# Gates:
#   1. Copyright/SPDX header coverage (apply_license_headers.py --check)
#   2. Architecture ratchet guard (arch_ratchet.py --check)
#   3. Go backend vet + core race tests + embedded docs check
#   4. Web frontend JS consistency test suite (all non-drifted tests/js/*.test.mjs)
#   5. Desktop Rust check (runs when cargo is installed)
#   6. Public export hygiene audit (when maintainer exporter is present)
set -euo pipefail

FAST=0
if [ "${1:-}" = "--fast" ]; then
  FAST=1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

if [ -d "$HOME/ark-dev/go/bin" ]; then
  export PATH="$HOME/ark-dev/go/bin:$PATH"
fi
if [ -d "$HOME/.cargo/bin" ]; then
  export PATH="$HOME/.cargo/bin:$PATH"
fi

echo "================================================================"
echo "ARK Studio Consistency Suite (Desktop / Web / Go Backend)"
echo "Root: $ROOT"
echo "================================================================"

echo ""
echo "[Gate 1/6] Copyright & SPDX Header Check"
python3 scripts/dev/apply_license_headers.py --check --include-android-check

echo ""
echo "[Gate 2/6] Architecture Ratchet Guard (Line Ceilings & JS Import Cycles)"
python3 scripts/dev/arch_ratchet.py --check

echo ""
echo "[Gate 3/6] Go Backend Vet & Race Tests (incl. Real-App Integration Smoke)"
(
  cd ark_studio/server
  go vet ./...
  go test -race ./internal/chat ./internal/resources ./internal/api/gpu
  go test -race -run "TestTurnInspect|TestWaitingOn|TestRecheck" ./internal/sessions
  go test -race -skip TestLoadConfigAgainstCPython ./internal/gpu
  if [ "$FAST" -eq 0 ]; then
    go test -race -run "TestSessionToken|TestEndedSessionAgentTokensRevokedAtStart|TestTurnInspectEndToEnd|TestParseTurnInspect|TestInspectSessionTurn|TestAssistantAgent|TestScheduleAgentPatrol|TestWorker|TestGPU|TestServiceWorkerIsPublicWhenSignedOut|TestStaticAssetMarksStaleBuildVersion" ./internal/server
  else
    # Pre-deploy fast gate: real-App cross-package integration tests (no mocked core wiring).
    go test -race -run "TestSessionTokenSurvivesTurnFinishInspectAndRestartUntilClosed|TestSessionTokenRevokedOnDeleteEvent|TestTurnInspectEndToEndPreservesTokenAndUpdatesNotices|TestEndedSessionAgentTokensRevokedAtStart|TestAssistantAgentSessionMobileCrossProject|TestWorkerRoutesLoopbackServerAgentInMultiUserMode|TestServiceWorkerIsPublicWhenSignedOut|TestStaticAssetMarksStaleBuildVersion" ./internal/server
  fi
  # Performance ratchet (non-race wall-clock ceilings + Busy/proctree cache guards, T-0540).
  go test -run "TestPerfRatchet" ./internal/sessions ./internal/server
)

echo ""
echo "[Gate 4/6] Web Frontend Consistency Tests (tests/js/*.test.mjs)"
python3 - <<'PY'
import glob, json, os, subprocess, sys
from pathlib import Path

baseline = json.loads(Path("scripts/dev/arch_ratchet_baseline.json").read_text(encoding="utf-8"))
known_drifted = set(baseline.get("known_drifted_js_tests", []))
all_tests = sorted(glob.glob("tests/js/*.test.mjs"))
active_tests = [t for t in all_tests if t not in known_drifted]

env = os.environ.copy()
env["NODE_OPTIONS"] = "--experimental-vm-modules"
res = subprocess.run(["node", "--test", "--test-concurrency=16", "--test-reporter=dot", *active_tests], env=env, text=True)
if res.returncode != 0:
    print(f"FAIL: Web JS consistency suite failed ({len(active_tests)} active files).", file=sys.stderr)
    sys.exit(res.returncode)
print(f"OK: {len(active_tests)}/{len(active_tests)} active JS test files passed "
      f"({len(known_drifted)} pre-existing drifted files tracked in baseline).")
PY

if [ "$FAST" -eq 0 ] && [ -f "scripts/dev/smoke_browser_boot.py" ] && [ -x "$HOME/.local/bin/ark-server" ]; then
  echo ""
  echo "[Gate 4b/6] Real Browser Boot & Hot-Deploy Smoke Gate"
  python3 scripts/dev/smoke_browser_boot.py --binary "$HOME/.local/bin/ark-server"
fi

echo ""
echo "[Gate 5/6] Desktop Rust Check & Unit Tests"
if command -v cargo >/dev/null 2>&1; then
  (
    export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$HOME/.cache/ark-cargo-target}"
    TRIPLE="$(rustc -vV | awk '/^host:/{print $2}')"
    SIDECAR="ark_studio/desktop/src-tauri/binaries/ark-server-${TRIPLE}"
    CREATED_SIDECAR=0
    if [ -n "$TRIPLE" ] && [ ! -e "$SIDECAR" ]; then
      : > "$SIDECAR"
      CREATED_SIDECAR=1
      trap 'if [ "$CREATED_SIDECAR" -eq 1 ]; then rm -f "$SIDECAR"; fi' EXIT
    fi
    cargo check --locked --manifest-path ark_studio/desktop/src-tauri/Cargo.toml
    if [ "$FAST" -eq 0 ]; then
      cargo test --lib --locked --manifest-path ark_studio/desktop/src-tauri/Cargo.toml
    fi
  )
else
  echo "SKIP: cargo not installed on this host (Desktop Rust checked by CI / Rust-equipped hosts)."
fi

echo ""
echo "[Gate 6/6] Public Export Security & Hygiene Audit"
AUDIT_TOOL="scripts/release/publish_""public.py"
if [ "$FAST" -eq 1 ]; then
  echo "SKIP: --fast mode skipped full export hygiene audit."
elif [ -f "$AUDIT_TOOL" ]; then
  TMP_PUB="$(mktemp -d)"
  trap 'rm -rf "$TMP_PUB"' EXIT
  python3 "$AUDIT_TOOL" --output "$TMP_PUB/export" --dry-run
else
  echo "SKIP: maintainer export audit script not present in this checkout."
fi

echo ""
echo "================================================================"
echo "ALL CONSISTENCY GATES PASSED"
echo "================================================================"
