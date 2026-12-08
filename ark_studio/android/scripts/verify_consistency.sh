#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
#
# Full Android consistency & QA verification suite (aligned with T-0328 / T-0454).
# Runs 6 gates in sequence:
#   1. Copyright / SPDX header coverage check (owned source files)
#   2. Gradle JVM unit tests + architecture guard ratchets (preview + debug)
#   3. Android Lint (preview + debug, 0 errors)
#   4. APK builds (assemblePreview + assembleDebug)
#   5. Playwright force-renderer & resources tests (if Node + Playwright available)
#   6. Public-export safety audit (when export audit script is available in private repo)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ANDROID_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${ANDROID_DIR}/../.." && pwd)"

if [[ -n "${ARK_ANDROID_ENV_SCRIPT:-}" ]] && [[ -f "${ARK_ANDROID_ENV_SCRIPT}" ]]; then
    # shellcheck disable=SC1090
    source "${ARK_ANDROID_ENV_SCRIPT}"
fi

GRADLE_FLAGS="${ARK_GRADLE_FLAGS:---no-daemon --offline}"
NODE_MODULES_HINT="${NODE_PATH:-}"

echo "============================================================"
echo "[ARK Android Consistency Suite] Root: ${ANDROID_DIR}"
echo "============================================================"

echo ""
echo "[Gate 1/6] Checking Copyright & SPDX headers..."
python3 "${SCRIPT_DIR}/apply_license_headers.py" --check --root "${ANDROID_DIR}"

echo ""
echo "[Gate 2/6] Running Gradle JVM unit tests + architecture guards (preview & debug)..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:testPreviewUnitTest :app:testDebugUnitTest)

echo ""
echo "[Gate 3/6] Running Android Lint (preview & debug)..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:lintPreview :app:lintDebug)

echo ""
echo "[Gate 4/6] Building Preview & Debug APKs..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:assemblePreview :app:assembleDebug)

echo ""
echo "[Gate 5/6] Running Playwright force-renderer tests..."
if command -v node >/dev/null 2>&1; then
    (
        cd "${ANDROID_DIR}/force-renderer"
        if [[ -n "${NODE_MODULES_HINT}" ]]; then
            NODE_PATH="${NODE_MODULES_HINT}" node --test test.cjs resources-test.cjs
        else
            node --test test.cjs resources-test.cjs
        fi
    )
else
    echo "[FAIL] node not found in PATH; cannot run force-renderer Playwright tests." >&2
    exit 1
fi

echo ""
echo "[Gate 6/6] Running public-export safety audit on ark_studio/android/..."
PUBLISH_SCRIPT="${ARK_PUBLIC_EXPORT_AUDIT_SCRIPT:-}"
if [[ ! -f "${PUBLISH_SCRIPT}" ]]; then
    echo "[SKIP] Export audit script not present in this checkout."
else
    AUDIT_TMP="$(mktemp -d)"
    trap 'rm -rf "${AUDIT_TMP}"' EXIT
    python3 - "${ANDROID_DIR}" "${AUDIT_TMP}/ark_studio/android" <<'PY'
import os, shutil, sys
from pathlib import Path

src_root = Path(sys.argv[1])
dst_root = Path(sys.argv[2])
skip_dirs = {".gradle", "build", "node_modules", "__pycache__", ".git"}
skip_rel = {"app/build"}

count = 0
for root, dirs, files in os.walk(src_root):
    rel_dir = Path(root).relative_to(src_root).as_posix()
    dirs[:] = [
        d for d in dirs
        if d not in skip_dirs
        and ((d if rel_dir == "." else f"{rel_dir}/{d}") not in skip_rel)
    ]
    for fn in files:
        src = Path(root) / fn
        rel = src.relative_to(src_root)
        dst = dst_root / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)
        count += 1
print(f"Staged {count} Android files for export audit.")
PY
    python3 "${PUBLISH_SCRIPT}" --audit "${AUDIT_TMP}"
fi

echo ""
echo "============================================================"
echo "[PASS] All 6 Android consistency gates succeeded!"
echo "============================================================"
