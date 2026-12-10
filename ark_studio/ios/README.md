# ARK Studio for iOS (Phase-1)

Native **Swift 5.9 + SwiftUI** iOS client for ARK Studio, built with **zero third-party dependencies** (Apple system frameworks only: `SwiftUI`, `Foundation`, `CryptoKit`, `Security`, `AVFoundation`, `WebKit`).

## Architecture

- **`Sources/ArkCore/`** — Platform-independent Swift protocol core (1:1 wire-protocol parity with `ark_studio/android/` and `ark_studio/server/internal/mobile/`):
  - `ServerUrl.swift` — Canonical URL normalization, deduplication identity, QR payload extraction.
  - `PairingLink.swift` — `#pair=` / `#relink=` QR parsing, Cloudflare Quick Tunnel short codes, Chinese full-width punctuation normalization, private/LAN host detection, same-origin checks.
  - `ServerIdentity.swift` — ECDSA P-256 (`CryptoKit`) verification of `GET /api/mobile/identity?nonce=…` (SPKI DER public key + ASN.1 DER signature, `ark-server-identity/1` domain separation).
  - `KeychainStore.swift` — Hardware-backed `ThisDeviceOnly` iOS Keychain storage for saved servers, `arkm_…` device tokens, pinned P-256 keys, app-scoped random device ID, and `PrivacyConsentState`.
  - `ArkApiClient.swift` — Minimal JSON client for `/api/mobile/login`, `/api/mobile/pair/claim` (including HTTP 202 Cloudflare Tunnel confirmation polling), `/api/mobile/pair/claim/status`, `/api/mobile/identity`, `/api/mobile/session`, `/api/mobile/session/project`, Cloudflare outage detection (`TUNNEL_DOWN`), and `WKHTTPCookieStore` cookie builders (`ark_mobile` HttpOnly + `ark_device`).
- **`Tests/ArkCoreTests/`** — `XCTest` suite covering URL normalization, QR/re-link parsing, live CryptoKit P-256 signing & verification, Keychain/consent lifecycle, and mocked `URLProtocol` wire tests.
- **`App/`** — Phase-1 SwiftUI TestFlight shell:
  - `ArkStudioApp.swift` — App entry and `AppCoordinator` (zero network/ID activity prior to privacy consent).
  - `Views/PrivacyConsentView.swift` — First-launch bilingual Privacy Policy & Terms gate (App Store compliant, never force-exits).
  - `Views/ServerListView.swift` — Saved server list, QR scan, manual sign-in, HTTP 202 Tunnel 6-digit confirm modal, Quick Tunnel P-256 verified re-link sheet.
  - `Views/QrScannerView.swift` — `AVFoundation` QR scanner with on-demand camera permission and manual paste fallback.
  - `Views/WebWorkspaceView.swift` — `WKWebView` with pre-navigation `WKHTTPCookieStore` `ark_mobile` HttpOnly cookie injection and same-origin navigation enforcement.
  - `Views/AboutComplianceView.swift` — Version, App Store channel, MIIT App ICP Filing display, Privacy/Permissions/Zero-SDK summary, and one-tap local data & consent wipe.
  - `Resources/PrivacyInfo.xcprivacy` — Apple Privacy Manifest (`NSPrivacyTracking = false`, `UserDefaults` reason `CA92.1`).
  - `Resources/Info.plist` — `NSAllowsLocalNetworking = true`, `ITSAppUsesNonExemptEncryption = false`, on-demand Camera & Local Network descriptions, configurable legal URLs & MIIT ICP filing number.

## Build & Test on macOS

### 1. Run Pure-Swift Core Unit Tests (`ArkCoreTests`)

```bash
cd ark_studio/ios
swift test
```

### 2. Generate Xcode Project & Archive for TestFlight

```bash
brew install xcodegen
cd ark_studio/ios
xcodegen generate
open ARKStudio.xcodeproj
```

Before archiving for TestFlight / App Store Connect:

1. Add a 1024×1024 PNG app icon into `App/Resources/Assets.xcassets/AppIcon.appiconset/` (matching `ark_studio/android/` brand mark).
2. Set `DEVELOPMENT_TEAM` to your Apple Developer Team ID (or pass `DEVELOPMENT_TEAM=<TEAM_ID>` to `xcodebuild`).
3. For China mainland App Store builds, set `ARK_ICP_FILING_NUMBER` to your MIIT App ICP filing number once approved.
4. Archive and upload via Xcode Organizer or `xcodebuild -scheme ARKStudio -configuration Release archive`.

## Related Release Documentation

- [Privacy Policy (EN/ZH)](../../docs/mobile-release/PRIVACY_POLICY.md)
- [Terms of Service (EN/ZH)](../../docs/mobile-release/TERMS_OF_SERVICE.md)
- [App Store / Google Play / China Mainland Release Checklist](../../docs/mobile-release/STORE_RELEASE_CHECKLIST.md)
