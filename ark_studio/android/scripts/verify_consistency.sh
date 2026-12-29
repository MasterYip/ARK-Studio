#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
#
# Full Android consistency & QA verification suite (aligned with T-0328 / T-0454 / T-0548).
# Runs 7 gates in sequence:
#   1. Copyright / SPDX header coverage check (owned source files)
#   2. Gradle JVM unit tests + architecture & performance ratchets (direct + store)
#   3. Android Lint (directPreview + directDebug + storeDebug, 0 errors)
#   4. APK builds (assembleDirectPreview + assembleDirectDebug + assembleStoreDebug)
#      + store merged-manifest compliance check (no REQUEST_INSTALL_PACKAGES)
#   5. APK performance ratchet guard (static hazards, layouts, APK/DEX/asset payload)
#   6. Playwright force-renderer, resources & 3D tests (if Node + Playwright available)
#   7. Public-export safety audit (when export audit script is available in private repo)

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
echo "[Gate 1/7] Checking Copyright & SPDX headers..."
python3 "${SCRIPT_DIR}/apply_license_headers.py" --check --root "${ANDROID_DIR}"

echo ""
echo "[Gate 2/7] Running Gradle JVM unit tests + architecture & performance ratchets (direct & store)..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:testDirectPreviewUnitTest :app:testDirectDebugUnitTest :app:testStoreDebugUnitTest)

echo ""
echo "[Gate 3/7] Running Android Lint (direct & store)..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:lintDirectPreview :app:lintDirectDebug :app:lintStoreDebug)

echo ""
echo "[Gate 4/7] Building Direct & Store APKs + checking store manifest compliance..."
(cd "${ANDROID_DIR}" && gradle ${GRADLE_FLAGS} :app:clean :app:assembleDirectPreview :app:assembleDirectDebug :app:assembleStoreDebug)
STORE_MANIFEST="${ANDROID_DIR}/app/build/intermediates/merged_manifests/storeDebug/AndroidManifest.xml"
if [[ -f "${STORE_MANIFEST}" ]]; then
    if grep -qE "REQUEST_INSTALL_PACKAGES|InstallReceiver" "${STORE_MANIFEST}"; then
        echo "[FAIL] Store merged manifest still contains REQUEST_INSTALL_PACKAGES or InstallReceiver!" >&2
        exit 1
    fi
    echo "[PASS] Store merged manifest verified free of REQUEST_INSTALL_PACKAGES and InstallReceiver."
fi

echo ""
echo "[Gate 5/7] Running Android APK performance ratchet guard (static, layouts, APK/DEX/assets)..."
python3 "${SCRIPT_DIR}/perf_ratchet.py" --check

echo ""
echo "[Gate 6/7] Running Playwright force-renderer tests..."
if command -v node >/dev/null 2>&1; then
    (
        cd "${ANDROID_DIR}/force-renderer"
        if [[ -n "${NODE_MODULES_HINT}" ]]; then
            NODE_PATH="${NODE_MODULES_HINT}" node --test test.cjs resources-test.cjs three-test.cjs ../document-renderer/test.cjs
        else
            node --test test.cjs resources-test.cjs three-test.cjs ../document-renderer/test.cjs
        fi
    )
else
    echo "[FAIL] node not found in PATH; cannot run force-renderer Playwright tests." >&2
    exit 1
fi

echo ""
echo "[Gate 7/7] Running public-export safety audit on ark_studio/android/..."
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
skip_root_files = {"local.properties"}

count = 0
for root, dirs, files in os.walk(src_root):
    rel_dir = Path(root).relative_to(src_root).as_posix()
    dirs[:] = [
        d for d in dirs
        if d not in skip_dirs
        and ((d if rel_dir == "." else f"{rel_dir}/{d}") not in skip_rel)
    ]
    for fn in files:
        if rel_dir == "." and fn in skip_root_files:
            continue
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
echo "[PASS] All 7 Android consistency & performance gates succeeded!"
echo "============================================================"
