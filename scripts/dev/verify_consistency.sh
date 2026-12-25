#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Thin wrapper delegating ARK Studio consistency checks to scripts/dev/preflight.py.
# Aligned with T-0982 / F-0302 5-tier gates (G0 ⊂ G1 ⊂ G2 ⊂ G3 ⊂ G4).
#
# Usage:
#   bash scripts/dev/verify_consistency.sh [--fast | --release] [preflight flags...]
#
# Mode mapping:
#   (default)   -> preflight.py --pr       (G3: full PR verification suite)
#   --fast      -> preflight.py --deploy   (G2: fast pre-deploy gate)
#   --release   -> preflight.py --release  (G4: full offline release verification suite)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

MODE="--pr"
EXTRA_ARGS=()

for arg in "$@"; do
  case "$arg" in
    --fast)
      MODE="--deploy"
      ;;
    --release|--pr|--deploy|--push|--staged|--list-gates)
      MODE="$arg"
      ;;
    *)
      EXTRA_ARGS+=("$arg")
      ;;
  esac
done

if [ "${#EXTRA_ARGS[@]}" -gt 0 ]; then
  exec python3 -B "${ROOT}/scripts/dev/preflight.py" "$MODE" "${EXTRA_ARGS[@]}"
fi
exec python3 -B "${ROOT}/scripts/dev/preflight.py" "$MODE"
