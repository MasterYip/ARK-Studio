#!/usr/bin/env bash
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
#
# Reproducible build helper for App Store releases:
#   - Google Play (signed Android App Bundle: :app:bundleStoreRelease)
#   - China Mainland Android stores (signed Release APK: :app:assembleStoreRelease)
#
# Required environment variables for signed release builds:
#   ARK_ANDROID_RELEASE_KEYSTORE
#   ARK_ANDROID_RELEASE_KEYSTORE_PASSWORD
#   ARK_ANDROID_RELEASE_KEY_ALIAS
#   ARK_ANDROID_RELEASE_KEY_PASSWORD (defaults to keystore password)
#
# Optional overrides:
#   ARK_COMPILE_SDK=35       (Google Play requires targetSdk 35+ for new apps/updates)
#   ARK_TARGET_SDK=35
#   ARK_STORE_MINIFY=true    (enables R8 + resource shrinking)
#   ARK_ICP_FILING="粤ICP备XXXXXXXX号-XA"
#   ARK_PRIVACY_URL="https://masteryip.github.io/ark-studio-site/privacy/"
#   ARK_TERMS_URL="https://masteryip.github.io/ark-studio-site/terms/"

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ANDROID_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

COMPILE_SDK="${ARK_COMPILE_SDK:-35}"
TARGET_SDK="${ARK_TARGET_SDK:-${COMPILE_SDK}}"
MINIFY="${ARK_STORE_MINIFY:-true}"
ICP_FILING="${ARK_ICP_FILING:-}"
PRIVACY_URL="${ARK_PRIVACY_URL:-https://masteryip.github.io/ark-studio-site/privacy/}"
TERMS_URL="${ARK_TERMS_URL:-https://masteryip.github.io/ark-studio-site/terms/}"

if [[ -z "${ARK_ANDROID_RELEASE_KEYSTORE:-}" ]]; then
    echo "[ERROR] ARK_ANDROID_RELEASE_KEYSTORE is not set." >&2
    echo "Generate a dedicated store release keystore first (see docs/mobile-release/STORE_RELEASE_CHECKLIST.md)." >&2
    exit 1
fi

ARGS=(
    --no-daemon
    "-ParkCompileSdk=${COMPILE_SDK}"
    "-ParkTargetSdk=${TARGET_SDK}"
    "-ParkStoreMinify=${MINIFY}"
    "-ParkPrivacyPolicyUrl=${PRIVACY_URL}"
    "-ParkTermsUrl=${TERMS_URL}"
)
if [[ -n "${ICP_FILING}" ]]; then
    ARGS+=("-ParkIcpFiling=${ICP_FILING}")
fi

cd "${ANDROID_DIR}"
gradle "${ARGS[@]}" :app:testStoreReleaseUnitTest :app:bundleStoreRelease :app:assembleStoreRelease

MANIFEST="${ANDROID_DIR}/app/build/intermediates/merged_manifests/storeRelease/AndroidManifest.xml"
if [[ -f "${MANIFEST}" ]] && grep -qE "REQUEST_INSTALL_PACKAGES|InstallReceiver" "${MANIFEST}"; then
    echo "[FAIL] Store release manifest contains forbidden self-update components!" >&2
    exit 1
fi

echo ""
echo "[OK] Store release artifacts built:"
ls -lh "${ANDROID_DIR}/app/build/outputs/bundle/storeRelease/"*.aab 2>/dev/null || true
ls -lh "${ANDROID_DIR}/app/build/outputs/apk/store/release/"*.apk 2>/dev/null || true
