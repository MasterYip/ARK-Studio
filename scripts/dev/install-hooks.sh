#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Configure Git to use the repository-tracked zero-dependency hooks in .githooks/.
#
# Usage:
#   bash scripts/dev/install-hooks.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

HOOKS_DIR="$ROOT/.githooks"
if [ ! -d "$HOOKS_DIR" ]; then
  echo "FAIL: missing $HOOKS_DIR directory." >&2
  exit 1
fi

REQUIRED_HOOKS="pre-commit pre-push commit-msg"
for hook in $REQUIRED_HOOKS; do
  path="$HOOKS_DIR/$hook"
  if [ ! -f "$path" ]; then
    echo "FAIL: missing hook script $path" >&2
    exit 1
  fi
  if [ ! -x "$path" ]; then
    chmod +x "$path"
  fi
done

git config core.hooksPath .githooks
CURRENT="$(git config --get core.hooksPath || true)"

echo "OK: configured core.hooksPath=${CURRENT}"
for hook in $REQUIRED_HOOKS; do
  mode="executable"
  if [ ! -x "$HOOKS_DIR/$hook" ]; then
    mode="NOT executable"
  fi
  echo "  - .githooks/$hook ($mode)"
done
