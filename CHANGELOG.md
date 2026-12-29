# Changelog

Notable changes to ARK Studio are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [2.5.3] - 2026-12-29


### Added

- **Official Built-In Auto-Research (RRSI) Cordis Plugin & Session Controls (`T-1071`, `T-1109`, `T-1112`, `T-1116`, `T-1125`, `T-1127`, `T-1128`, `D-0947`, `D-0962`, `D-0963`)**:
  - Enforced RRSI history constraints, added server-side evaluation verification (`eval.go`) and a Critic hook (`critic.go`), and regenerated `config-parity.md` (`T-1071`, `e9e82ec2`, `c82cd93e`).
  - Added a session-level RRSI mode toggle and conditional RSI details strip inside the session composer/sidebar (`T-1109`, `4c02e93a`), hid discarded outliers by default and sorted chart rounds in convergence charts (`T-1112`, `76471622`).
  - Upgraded Auto-Research with authoritative per-round metrics, idempotent round advancement, richer writeback, eval-job integration, safe config hot-update (`T-1116`, `818c70b6`), `agent_permissions` and `stall_window=0` support with a setup/hot-update modal (`T-1125`, `0c02ccec`), and unlimited default `max_tokens` (`0`) displayed in `M` (millions) units (`T-1128`, `6e564838`).
  - Packaged Auto-Research (RRSI) as an official built-in Cordis plugin (`plugin-auto-research.js`) with global default presets in Settings › Plugins (`T-1127`, `b3ca60cc`, accepted via `RG-413`).
- **Unified Plugin Settings Sub-View & Account-Synced Overrides (`T-1066`, `T-1098`, `T-1136`)**:
  - Added a unified plugin settings sub-view (`plugin-settings-ui.js`, `plugin-settings.css`) with account-synced overrides via `plugin-configs.js` and `internal/settings/syncprefs.go` (`T-1066`, `1b887010`, `df6251f5`).
  - Synced pinned Sticky Notes items and card layout across devices via `prefs.sticky_notes` (`internal/settings/sticky_notes_prefs.go`) and stripped `{#anchor}` heading IDs from rendered excerpts (`T-1098`, `63d476fb`).
- **Live Multi-Root Remote Computer Hot-Update & Unified Device Grouping (`T-1068`, `T-1069`, `T-1099`, `T-1142`, `T-1147`, `D-0977`, `D-0979`)**:
  - Added live multi-root configuration hot-updates, `legacy_ids` redirects, and default-off unrestricted filesystem mode across server, `ark-worker`, desktop `worker_bridge_ipc.rs`, and web (`T-1068`, `T-1069`, `d4f2caf6`).
  - Unified multi-root worker grouping with sibling `/fs` and `/exec` routing (`routes_devices_group.go`, `T-1099`, `0ace5e2b`, `07c71ddd`).
  - Standardized the device connection menu term to **Seamless device link** / **无缝设备接入** (distinguished from connected **remote computer** / **远程电脑** entities) and simplified the device link drawer around preferred chips and a local checkbox (`T-1142`, `3184811b`; `T-1147`, `fa58ef68`).
  - Added a collapsible device-access section in the active sidebar drawer with preferred device chips (clamped on overflow), narrow local-card row stacking, and a disclosure chevron (`T-1158`, `4387b676`, `f5cdfe93`, accepted via `RG-438`).
- **Categorized Agent Preference Library, Default-On External Queue Rule & Two-Column Modal (`T-1143`, `T-1144`, `T-1148`, `T-1150`, `T-1151`, `RG-429`)**:
  - Added default-on external-queue preference rule `P9` (`r-80b8fea5`) guiding agents to route third-party jobs through ARK external queues (`T-1143`, `925b6669`).
  - Split active agent preferences from categorized library cards with search and parameter disclosure (`T-1144`, `db48600f`), moved the preference library and editors into a wide two-column independent-scroll modal (`T-1148`, `T-1150`, `b3e4089a`, `4c5437d5`).
  - Polished the two-column Edit Preferences modal: enlarged column headings, removed redundant checkboxes, labeled inherited project rules, supported adding custom preference titles in Go/Web (`agentrules.go`, `agent-rules-modal.js`), and eliminated outer scrollbars (`T-1151`, `0d045421`).
- **Wave 1+2 Compliance UI & Assistant Task Budget Tiers (`T-1141`, `D-0976`)**:
  - Added `compliance_rules.go` and `session-compliance-ui.js` for Wave 1+2 turn-compliance detection and auto-correction visibility, plus account-synced Assistant task budget tiers (`assistant_budget_prefs.go`, `assistant-budget-ui.js`) (`ca7322d9`, `e5671b69`).
- **Resources 2D Compact Hub-Grid Layout & Simple-Mode Resources Tab (`T-1070`, `T-1078`)**:
  - Added compact 2D hub-grid layout with smooth fold transitions and a Simple-mode desktop Resources tab (`T-1070`, `11294886`).
  - Raised `GRID_LAYOUT_THRESHOLD` from `6` to `12` so small clusters stay layered, consolidated to a single grid toggle button, and reset layout mode to `auto` on leave (`T-1078`, `b961b818`, `527643b7`).
- **Fold Long Queued Steer Messages (`T-1113`)**:
  - Folded long queued steer messages in the session workspace with an expand/collapse toggle (`9bbb8429`, `f44f9332`).
- **Android Sub-Session Root-Family Folding (`T-1119`, `D-0960`, `D-0961`, `vc151`)**:
  - Added pure-Java `SessionFamilyModel` and `SessionFamilyUi` to group child sessions (`parent_id`, `side_chat_of`, `forked_from`) under root families with cycle protection, aggregated alert badges, collapsible strips, and family-based pagination across `SimpleMessagesPage`, `RunsPage`, and `SessionRail` (`ff0a0bec`).
- **Android Recent-Image Auto-Preview, Desktop-Parity Vertical Roadmap & Landscape Wide Mode (`T-1180`, `T-1181`, `D-1007`, `RG-453`, `vc153`–`vc165`)**:
  - Added WeChat-style recent-image auto-preview with one-tap attach in the Android composer, stabilized tablet preload width and keyboard send, and preserved project scope when opening sessions from the Global Board (`99c9dee9`, `3c2f8079`, `197064a1`, `33e68418`, `deae7c4a`, `2fd77f1b`).
  - Rebuilt the Android portrait roadmap bottom-up with latest nodes at the top, chronological left-to-right wide layout (jumping to `NOW`), zero-gap sticky push-scroll lane cards, automatic horizontal layout on landscape phones and tablets (`onConfigurationChanged`), Desktop Web–matched `28dp` branch spacing, thick/thin rails, kinship colors (`RoadmapBranchPalette`), early-fork / late-merge curves, and unified top-bar lane headers (`774f6a6c`, `21283c66`, `c8667e20`, `f7b10f4a`, `b6c75ce2`, `2fd77f1b`, `2b9bfd29`, `40982bc3`, `1ba1f92a`, `201b79be`; merged via `ffc58ee1` aligning Android/iOS build numbers to `165`).
- **Cross-Harness Child-Session API v1, MCP Tools & Prompt Picker (`T-1163`, `T-1165`, `D-1008`, `RG-456`)**:
  - Exposed cross-harness child-session API v1 endpoints, MCP tools, and agent prompt guidance (`95ecabd8`).
  - Added a `/` prompt candidate picker across Web session composers with Go backend support (`816d355b`, merge `59df125c`).
- **XMind Read-Only Preview & Phase 2 Safe Patch Write-Back (`T-1177`, `T-1184`, `T-1187`, `D-0998`, `D-1003`, `D-1008`, `D-1010`)**:
  - Added Phase 1 read-only `.xmind` preview and agent projection (`e5f6ef9c`, `664f4987`, `f4f8290b`).
  - Added Phase 2 Mind-like editing with safe patch write-back, no-follow pre-commit CAS verification, `O_EXCL` backups, and Windows `LockFileEx` + POSIX rename CAS (`9bcf9087`, `4e91d388`, `56dc2bf7`, `a81589aa`, merge `73e29e5e`).
- **Default-Off Fallback Chain Plugin & Visual Priority Editor (`T-0937`, `T-1186`, `D-1000`, `D-1008`, `D-1010`)**:
  - Added the default-off `fallback-chain` plugin and guarded `ContinueSession` against concurrent manual `RequestStop` via atomic `ExpectedStopGen` checks and deferred `pending_notes` drain (`a9e83f7f`, `8d7ddcf6`, `934ab67e`, `511c20ab`, `fd35bf58`, `1eb5af7a`).
  - Added a visual floating modal editor for fallback-chain priority sequence configuration (`a1d8d548`, merge `e0d39e3c`).
- **iOS Entry Layer & Native 4-Tab Workspace Parity with Android APK (`T-1073`, `T-1100`, `T-1106`, `F-0399`, `RG-403`)**:
  - Implemented Wave 1–2 security/UX parity (`LinkPolicy`, `AutoApprovalGuard`, `KeychainStore`, macOS-15 simulator verify workflow), aligned the iOS entry layer (`NodeSeaSplashView`, `ServerListView`, `OfflineDemoView`, `AppSettingsView`) and native 4-Tab workspace (`FeedTabView`, `MapTabView`, `MessagesTabView`, `MeTabView`, `UnitDetailView`, `WorkspaceSettingsView`) 1:1 with the Android APK, and aligned `MARKETING_VERSION` to `2.5.3` and `CURRENT_PROJECT_VERSION` / `ArkStudioApp.swift` fallback to `165` (`a34a8ccc`, `a3efb8e2`, `e40be88f`, `c994fcd3`, `d1113cc3`, `8ca3d4ba`, `ffc58ee1`).
- **Canonical Glossary & `--glossary` Audit Guard (`T-1117`, `RG-409`)**:
  - Landed `docs/GLOSSARY.md` as the single authoritative ZH/EN terminology reference, applied Wave 1 terminology updates across Web (`i18n-zh.js`, `i18n-en.js`, `i18n_server_zh.js`) and Go (`docs_tools.go`, `ui_targets.go`), and added `i18n_audit.py --glossary` (`70662e6a`).

### Changed

- **Composer Configuration Panel & Device Drawer Streamlining (`T-1149`, `T-1153`, `RG-428`, `RG-430`)**:
  - Streamlined the next-turn composer configuration panel and device drawers across the workbench and sidebar (`T-1149`, `1e6fb85a`).
  - Moved Advanced to the bottom, folded Access inside, aligned Model/Mode controls, tightened typography scale, and added real-time draft and settings sync between the sidebar and main workspace (`T-1153`, `d16221f8`).
- **Session Schedule Whitelist & Opt-In `project_manage` Permissions (`T-1107`, `D-0948`, `D-0949`)**:
  - Enforced the v2.1 session schedules whitelist and introduced opt-in A-class `project_manage` capability controls (`session_manage_caps.go`, `routes_session_permission_matrix_test.go`, `1abbd206`).
- **Flattened Phone Pairing Layout & Multi-Path Tunnel Grouping (`T-1083`, `RG-385`)**:
  - Flattened phone pairing UI, grouped multi-path tunnel devices, removed dead vertical gaps, simplified QR copy, and aligned Step 2 typography tokens (`a7fda37a`, `cd8fa125`).
- **Plugins Page Layout & Built-In View Titles (`T-1081`, `T-1087`)**:
  - Restored localized titles and right-aligned badges for built-in views, merged the Official plugins section (`T-1081`, `598eab3d`), and removed the duplicate inner Plugins heading while placing the scope pill beside the lead copy (`T-1087`, `cd2a39b3`).
- **Sticky Notes Board Header Alignment (`T-1085`)**:
  - Aligned Sticky Notes panel header typography, padding, and 24 px button height with native Home panels (`4cb9b3a7`, `0a41cc34`).

### Fixed

- **External Jobs Stuck in "Running" After Large Output (`T-1089`, `X-0112`, `D-0929`, `D-0930`)**:
  - `external_script` adapter replies were previously truncated at 64 KiB like display text, breaking JSON parsing when final log lines exceeded that limit. Replies are now read whole up to 4 MiB with explicit errors beyond the cap, and `status_detail` records the reason after 3 consecutive failed polls until recovery (new `gpu_jobs.poll_error` column) (`5c545049`).
- **Graph Sync & Client Cache Hardening (`T-1090`)**:
  - Rejected malformed cached payloads, added timeouts for IndexedDB/gzip operations, and scoped `cache-updated` events to prevent blank graph states and stuck sync indicators (`0723cc28` (`RG-390`)).
- **Sticky Notes Project Isolation & Account Sync (`T-1136`, `D-0971`)**:
  - Isolated per-project fetches and timers so sticky notes cannot leak across projects, completed account-level official plugin and sticky-note preference merging (`official_plugins_prefs.go`), and stabilized profile VM harnesses (`d75a3c2d`, `9b00474d`, `eb2dad02`).
- **Composer Next-Turn Preservation, Effort Suffixes & Access Border (`T-1135`, `D-0969`)**:
  - Preserved next-turn composer choices across project switches, fixed Antigravity reasoning-effort suffixes, and restored the Access dropdown border (`bf783ff2`).
- **Turn-Inspect JSON Truncation (`T-1141`, `D-0976`)**:
  - Fixed JSON truncation during `turn_inspect` completion handling (`complete.go`, `deepseek.go`, `turn_inspect.go`, `ca7322d9`).
- **Subagent Wake & Discovery Gaps (`T-1110`, `D-0951`)**:
  - Closed subagent wake/discovery gaps across Antigravity, Codex, Claude, and DSH bridges, backed by a new `-race` subagent matrix test (`subagent_matrix_test.go`) (`4e7cc0f4`, `142b73d9`).
- **Scheduled Assistant Session Access & Private Run Isolation (`T-1088`)**:
  - Aligned scheduled assistant session access with interactive assistant behavior while isolating private runs, and extracted `scheduleSessionTools` into `assistant_sessions_schedule.go` (`a4403eea`, `4be366ff`).
- **Remote Worker Initial Scan & Capability Probe (`T-1069`, `T-1084`)**:
  - Probed worker capabilities before WebSocket dial to avoid hello read-timeouts (`T-1069`, `aea70153`), and moved initial mirror scans off the blocking startup path so large roots never starve ping/RPC (`T-1084`, `1be4a2ba`).
- **Home Devices Widget Grouping & Heartbeat (`T-1097`)**:
  - Grouped multi-root workers in the Home Devices widget and used `LastSeenAt` heartbeat timestamps (`4632c557`).
- **Simple Home Card Controls Always Visible (`T-1077`, `T-1086`)**:
  - Kept star and comment controls visible on 0-comment, review-group, and Hot cards (`c146ff91`, `ecb7be66`).
- **Android Token Curve Settings Entry, ReadCache Race & Feed Card Cleanup (`T-1072`, `D-0925`, `vc150`)**:
  - Moved Token curve settings from "Me" to Workspace Settings › Display, fixed the save/reset `ReadCache` race in `PulseWindowStore.saveCurvePrefsToServer()`, removed the redundant "New" tag from reading feed cards, prevented `authorRow` right-pill clipping, and bumped Android `versionCode` to `150` (`6fa97f60`, `2b5b1bbc`, `27c716b9`).
- **Android Rich-Document Wide Markdown Table Rendering (`T-1137`, `T-1138`, `T-1139`, `RG-431`, `vc152`)**:
  - Shared `web/js/markdown-tables.js` table-wrapping logic between Web and Android (`document-renderer` rebuilt `renderer.js.gz`), added horizontal-scroll wrapping with minimum column widths, locked gesture axis directions, isolated native table text sizing, added DOM/JVM guard tests, registered `markdown-tables.js` in `sw.js` (`ark-shell-v877`), and bumped Android `versionCode` to `152` (`bb8aee8c`).
- **Canonical Clock Icon for Changes View (`T-1152`)**:
  - Unified the Changes activity bar icon to the canonical `clock` glyph to deduplicate it from the Git Graph `git` icon (`9e661a36`).
- **Compliance Detection Wave 3 False Positives & Duplicate Approvals (`T-1161`, `D-0992`)**:
  - Fixed 5 session compliance false-positive and duplicate-approval defects across `session_needs_dedup.go`, `turn_inspect.go`, `compliance_corrector.go`, and `needscards.go`, with new regression coverage in `session_turn_inspect_test.go`, `harness_context_matrix_test.go`, and `needsopen_test.go` (`26a031ad`, merge `2a5958d8`, accepted via `RG-440`).
- **Providers Cold Probe Latency & Server 60% CPU Hotspot (`T-1156`, `T-1159`, `T-1162`, `X-0118`)**:
  - Migrated `secretredact` regexes to RE2, added `(size, mtime)` caching to `outputTail`, and throttled Antigravity `reconcile` loops (`T-1156`, `1e4fbbfb`, merge `86b1b108` (`RG-436`)).
  - Included parent/child transcript `(size, mtime)` stamps in the Antigravity reconcile throttle so finished subagents promptly clear busy status (`T-1159`, `ac680446`, merge `f601592c`, accepted via `RG-439`).
  - Parallelized `Catalog.snapshotUncached()` CLI probes via `catalog_parallel.go` (`stateMu`-guarded, deterministic `sort.SliceStable` output), cutting cold `GET /api/providers` from `13.09s` to `9.535s` (warm `0.001s`) and cold `GET /api/settings/effective` from `13.34s` to `9.580s` (`T-1162`, `535ec0a6`, merge `c0ef95e0`, accepted via `RG-441`).
- **Sticky Notes Account Prefs Sync & Dynamic Menu Labels (`T-1185`, `D-1006`, `D-1008`)**:
  - Hardened account-level preference sync and dynamic context-menu labels (`33cf81f1`, merge `19ac6d80`).
- **Windows Silent Subprocess Execution (`T-1188`, `D-1008`)**:
  - Suppressed console window popups across `remoteworker` and helper subprocesses on Windows (`c0afad8d`, merge `638a90ff`).
- **Stream `stopRequested` Reset & `SendInput` Rejection Guard (`T-1154`, `F-0482`, `F-0483`)**:
  - Added `clearStopOnFreshTurnLocked` in `ops_steer.go` to reset stale `stopRequested` flags only on waiting fresh manual turns without touching `stopGen`, fixing a `8d7ddcf6` regression in `TestStreamTurnEnds` while preserving stale-fallback protection (`ae9f40b0`).
  - Deferred `clearStopOnFreshTurnLocked` in `SendInput` past `ConsumePendingNotes` and `maxPrompt` validation so rejected oversized inputs keep `stopRequested` and `stopGen` intact (`TestSendInputTooLongPreservesStopRequested`), and stabilized `matrixLimitFlow` wait synchronization (`907cbcb9`).

### Security

- **Default-Off Unrestricted Worker Filesystem Mode (`T-1068`, `T-1069`)**: kept unrestricted remote-worker filesystem access disabled by default during live multi-root hot-update (`d4f2caf6`).
- **Private Scheduled Run Isolation (`T-1088`)**: isolated private scheduled assistant runs from unintended cross-session visibility (`a4403eea`).
- **Session Permission Matrix v2.1 (`T-1107`, `D-0948`, `D-0949`)**: restricted session schedule operations to an explicit whitelist and made A-class `project_manage` capabilities opt-in (`1abbd206`).
- **Sticky Notes Cross-Project Data Isolation (`T-1136`, `D-0971`)**: prevented sticky-note fetches and timers from leaking state across switched projects (`d75a3c2d`).

### Engineering / Gates

- **Mandatory Deploy Module/SW Boot Gate & Boot Preload Cap (`T-1145`)**: enforced module loading, Service Worker cache consistency, and authenticated boot checks inside G2 (`deploy_local.sh` / `preflight.py` / `smoke_browser_boot.py`), and capped eager boot preloads (`6d96c9af`).
- **Subagent `-race` Matrix & Harness Test Stability**: added `subagent_matrix_test.go` (`T-1110`, `4e7cc0f4`), updated composer eval stubs (`c8ade973`, `6e53f4f4`), and fixed VM `SIGSEGV` risk in profile test harnesses (`9b00474d`, `eb2dad02`).
- **G4 Release Gate Blockers & Public-Export Hygiene (`T-1155`, `F-0436`, `T-1162`, `F-0450`)**:
  - Resolved all 6 initial G4 blockers (`go-test-race-all`, `public-export` sanitization + external `TMPDIR`, `biome`, `ruff`, `actionlint`, and device-ID / `.online` tightening) (`fcb021d0`, `5ec0c695`).
  - Stabilized remaining Playwright G4 specs (`launch_dialog.test.cjs` protocol guard, `session_sidebar.test.cjs` menu reopen race), reaching strict G4 **`38 PASS / 0 FAIL / 0 WARN / 0 SKIP`** on `c0ef95e0` (`1266.67s`, plus Android Gate 6 `6/6 PASS`) (`535ec0a6`, merge `c0ef95e0`).
- **Orphaned `session-relay` Test/Preflight Exit Reaper (`T-1157`, `D-0989`)**:
  - Added `scripts/dev/preflight_reap.py` and test/browser-smoke cleanup hooks so orphaned `session-relay` process trees are reclaimed on exit (`c979653d`, merge `c4e2ecb9` (`RG-437`)).
- **Mobile Build-Number Parity Gate (`T-1106`, `F-0399`)**:
  - Added `scripts/release/version.mjs --check-build-numbers` and wired `release-build-number-parity` into G4 (`scripts/dev/preflight.py`), verifying Android `versionCode`, iOS `CURRENT_PROJECT_VERSION`, and `ArkStudioApp.swift` fallback all match (`165`).
- **Release Branch Gate Verification (`T-1154`, `F-0482`, `F-0483`)**:
  - Kept `dom.js` within the `arch-ratchet` ceiling (`9b95b85e`), aligned `Cargo.lock` to `2.5.3`, added the `./markdown-tables.js` stub in `mermaid_render.test.mjs`, sanitized test fixtures for `public-export` (`ae9f40b0`), and passed full `go test -race -count=1 ./...` (`83/83` packages, `0` failures, `0` data races) and `playwright-browser-e2e` (`50/50` files, `53` pass / `0` fail / `2` env-optional skips) on `907cbcb9` (`F-0483` P12 `GO`).
- **Service Worker Cache Progression**: advanced `ark-shell-v846` (`v2.5.2`) → `ark-shell-v875` (`d6b2424a`) → `ark-shell-v876` (`c0ef95e0`) → `ark-shell-v877` (precaching `js/markdown-tables.js`) → `ark-shell-v878` (`T-0937`) → `ark-shell-v879` (`T-1187`).
- **Private Promo Video Assets (not exported)**: 18 internal `misc/promo-video/` commits (`T-1076`, `T-1079`, `T-1126`, `T-1130`) are excluded from the public export by `publish_public.py`.

## [2.5.2] - 2026-12-27

### Added

- **Settings › Personal › My Devices & Flattened Phone Pairing (`T-1067`, `D-0912`)**: upgraded Settings › Personal › Phone into **My devices** (keeping `#/settings/mobile` and `settings.personal.mobile` compatible, zero `app.css` diff via `css/my-devices.css`), mounting `tunnelDevicesListPanel` (`compact: true`) above the phone section with OS/version/synced-file/last-seen metadata, one-click Forget for offline records (`DELETE /api/devices/{id}`), and a collapsed connect-command disclosure; flattened nested mobile pairing boxes, defaulted `mobile-apps` collapsed, moved pairing permission/session/expiry selects into a collapsed disclosure with live summary text, and added `visibleWorkerOptions` (`deploy-command-model.js`) so stale offline computers stay hidden from remote-computer dropdowns unless currently bound.
- **Default-Off Official Sticky Notes Board Plugin (`T-1061`, `D-0909`)**: added the built-in official `sticky-notes` plugin (`ark_studio/web/plugins/sticky-notes/`, `sticky-notes-model.js`, `plugin-sticky-notes.js`, `sticky-notes.css`, zero `app.css` diff), disabled by default in Settings › Plugins; when enabled, adds `node/context` and `resource/context` pin/unpin entries and registers a project-scoped Home bento panel (`plugin:sticky-notes:board`) with smart dense gap-filling packing (`packStickyBento` 1×1 / 2×1 / 1×2 / 2×2), living-doc auto-refresh, debounced single-click details / double-click Editor open, drag-and-drop WYSIWYG reorder, right-click size/color/refresh/unpin menu, and theme-matched light/dark/mobile styling; also switched `home-layout-ui.js` to `homeWidgetDisplayTitle` for custom widgets.
- **Account-Synced Token Throughput Curve Preferences (`T-1059`, `D-0906`, `vc149`)**: added `prefs.token_curve` (`smoothing` 0.0–0.95 causal EMA, `y_scale` `linear|sqrt|log`, `curve_style` `monotone|linear`, `show_total`, `max_lines` 3–12, `default_window` `6h|24h|3d|7d`) across Go (`internal/settings/syncprefs.go`, `internal/org/{profileprefs,reads}.go`), Web (`token-curve-prefs.js`, `token-curve-settings-ui.js` live spiky-series SVG preview, `home-widgets-model.js`, `widget-curves.js`, `widget-agents.js`, `profile.js`, `views/settings.js`), and Android (`TokenCurveScale.java`, `TokenCurveView.java`, `PulseWindowStore.java`, `SimpleMePage.java`, `SettingsAppearanceSection.java`, synced via `GET/PATCH /api/me` with zero new XML strings).
- **Per-Session Sealed Token Reuse & Safe Duplicate Cleanup CLI (`T-1056`, `F-0352`, `D-0904`)**: eliminated duplicate `ARK session` token proliferation across turns, wakes, and server restarts by caching sealed per-`(user_id, session_id, scope)` tokens in `session_token_secrets` (reusing `SecretBox` `SealSecret`/`OpenSecret` with AAD binding via `EnsureSessionToken`), deduplicating `meta.json` `agent_token_ids` appends in `sessions/launch.go`, clearing sealed rows on revoke/close/delete, and adding `ark-server session-tokens cleanup` (dry-run by default, `--apply` to revoke redundant active duplicates while preserving the most-recently-used/newest token per group, pinned `--keep-id` tokens, and active sealed rows, plus atomic `meta.json` pruning).
- **Cleaner Simple Home Card & Waterfall Action Bars (`T-1054`, `D-0902`)**: removed the redundant top hairline (`border-top: 0`) above action buttons on collapsed Reading Feed / Hot Tab cards (`.sf-card-foot`) and Waterfall cards (`.sf-wf-actions`) while preserving the divider and upward shadow on expanded sticky footers (`.sf-card-foot.is-sticky`).
- **Collapsible Grouped Agent Access Tokens & Stale Token Cleanup (`T-1053`, `D-0901`)**: redesigned Settings › Personal › Agent access (`agent-tokens.js`, `agent-tokens-model.js`, `agent-tokens.css`) into 3 collapsible groups (manual personal PAT expanded by default, starter-prompt and `ARK session` tokens collapsed), folded duplicate `session_id` entries (`×N`), aligned desktop rows onto single-line metadata with compact mobile two-row layout, added search + hide-expired filtering, and introduced a stale/expired token bulk cleanup preview modal (defaulting to session tokens only while protecting personal PATs and current starter tokens; zero `app.css` diff).
- **Dual-Column Home Layout Settings with Live 12-Column Preview (`T-1052`, `D-0899`)**: redesigned Settings › Appearance › Home layout (and the Simple Mode dialog) into a responsive dual-column editor (`home-layout-ui.js`, `home-layout.css`) featuring an interactive 12-column wireframe preview on the left (click any block to toggle visibility, synced with presets) and compact spatial chip toggles on the right grouped by Above feed / Below feed / System full-width, readable width labels (`Full`, `Half`, `1/3`, `1/4`, `w/12`), enabled count, and a one-click "Customize on Home" jump into free-form drag/resize mode (zero `app.css` diff).
- **Dismiss / Abandon Obsolete Decisions Across Web & Android (`T-1051`, `D-0898`)**: added a "Dismiss" (`弃用`) action alongside "Mark decided" across Web (`needs-ui.js`, `simple-home.js`, `board-ui.js`, `comments.js`) and Android (`SimpleDetailReviewActions`, `SimpleFeedDetailActivity`, `ZhihuReviewCardView`, `InlineReview`, `ReviewUi`, including optional empty reason and hiding actions once `abandoned`), recording an optional reason as a `sent_back` comment and transitioning the decision to `status: "abandoned"` (`needs:dismissed`) with zero schema changes; compacted combined `T-1042` + `T-1043` + `T-1051` Android DEX footprint (`562c8157`) to pass all 7/7 Android gates with zero relaxed baselines.
- **Map Tab Full-Viewport Zero-Scroll & Compact Single-Row Toolbar (`T-1044`, `RG-365`)**: removed main-page scroll on the Map tab (`body[data-tab="map"]`) so the canvas/roadmap fills the remaining viewport automatically across desktop and mobile (`ark-shell-v834`), condensed the 3-row header into a single compact toolbar row (`.map-toolbar-compact`, 40 px desktop / 79 px mobile) while preserving the desktop `[i]` views-guidance capsule and unifying the "Graph check" button (`btn sm`) with "Update roadmap".
- **Anchored Floating Inspector Tag Picker Popover (`T-1021`, `RG-358`)**: replaced the inline tag input box in the node inspector sidebar with an anchored floating popover triggered by `+ Add tag`, reusing existing project tag suggestions.
- **Anchored Floating Roadmap Point Detail Popover (`T-1022`, `RG-360`)**: converted the roadmap node detail panel from a bottom strip into an anchored floating popover matching the node capsule style, added auto-dismiss on focusout/window-blur/source-click, and fixed relation chip clipping.
- **Bookmarks Right-Click Context Menu & Double-Click Editor Open (`T-1024`, `RG-362`)**: added context-menu support and double-click opening directly in the Editor across Simple and Full modes.

### Changed

- **Unified Official Plugins & Removal of Multi-Pane Review Studio (`T-1063`)**: removed the unused `multi-pane-review` showcase plugin (`plugin-showcase-review.js`, `plugins/multi-pane-review/`, `sw.js` precache, and `plugins.showcase.review.*` i18n keys while preserving the underlying `split-layout-*` / `ui:split` plugin API), separated **Optional official plugins** (`Git Graph`, `Sticky Notes Board`) from **Built-in official views** (core non-toggleable views, deduplicated) using one unified `.plugin-item` row layout, and fixed `sticky-notes/manifest.json` permission name (`units:read` → `graph:read`).

### Fixed

- **Sticky Notes Two-Card Auto Grid Stacking & ARK Native Styling (`T-1061`)**: prevented `auto` living/long sticky cards from claiming `w=2` on 2–3 column viewports and narrowed `effectiveCols` to item count when `items.length < cols` (unless explicit `2x1`/`2x2` overrides are set) so two long cards sit side-by-side on desktop; aligned panel header, `.ghost-btn.sm` actions, calm left-accent cards, bordered monospace UID pills, localized `statusLabel()`/`typeLabel()` badges, and safe structured Markdown excerpts (stripping duplicate leading titles into metadata chips, headings, and labeled bullets).
- **Token Curve Y-Axis Height Fill After EMA Smoothing & Tighter Scale Steps (`T-1065`)**: scaled `buildCurveCanvas` (`widget-curves.js`) and the Settings live preview (`token-curve-settings-ui.js`) using the smoothed `plottedPeak` (while keeping header readout at `rawPeak`), widened the preview SVG (`viewBox="0 0 560 112"`, `maxWidth: "100%"`), and added `1.05`, `1.1`, `1.3`, `1.75` steps to `niceTightScaleMax` (`home-widgets-model.js`, e.g. `100.2M` → `105M` instead of `120M`, `smoothing=0.4` → `70M`).
- **Home Layout Live Preview Row Collision Push-Down (`T-1064`)**: exported `packPreviewRows(rects)` in `home-layout-ui.js` to track per-band `[x, x + w)` occupancy and push colliding hidden widgets (such as `USD cost & budget` or `Sticky Notes`) onto their own row instead of overlapping `Agents` / `Job queue` / `Devices` in the 12-column preview grid.
- **Agent Access Token Rows Overlap & Clipped Revoke Button in Narrow Workbench Panes (`T-1062`)**: defaulted `.agent-token-row` in `agent-tokens.css` to a safe two-row grid (`minmax(0, 1fr) auto`, `overflow: hidden`) and replaced the viewport `@media (max-width: 860px)` breakpoint with a container query (`@container agent-tokens (min-width: 780px)`) so narrow desktop workbench panes never crush titles into metadata or clip the `Revoke` button.
- **Stale Prior-Stage Auto-Approval Shadow Cleanup & Filtering (`T-1060`, `D-0907`, `vc149`)**: cleared obsolete `shadow` / `pending_cooldown` records via `ClearStaleActiveRecords` when units leave `review` or transition `review_kind` (preserving `executed`/`undone`/`cancelled` audit history), cross-checked live unit stage in `GET /api/auto-approval/records` (`shadowRecordMatchesLiveTarget`), added Web stage + `isRecordKindAllowed` guards in `auto-approval-model.js` / `auto-approval-ui.js`, and enforced review-stage matching across Android (`AutoApprovalModel.isRecordVisible`, `AutoApprovalUi`, `SimpleFeedCache`, `SimpleFeedDetailActivity`) while preserving History audit visibility; compacted repetitive menu/dialog lambdas to bump Android to `vc149` (`versionName=2.5.2`) with 7/7 gates green (`1,917/1,917` JUnit, `storeDebug dex_compressed` `+1,413 B` headroom) and `9/9` API 30 emulator checks passing with zero ANR.
- **Review-Group Send-Back Comment Deduplication & `review_group_id` Persistence (`T-1049`)**: stopped `DecideReviewGroup()` / `decideMember()` from fanning out identical `sent_back` comments with `review_group_id = NULL` to every sent-back member; the note now persists once on the first sent-back member in `position` order (`members[0]` for full-group send-back) with `review_group_id = RG-<id>`, while every sent-back member still updates its status, closed review round, `needs:sent-back` tag, and activity log.
- **Review-Group Reply Visibility & Thread Inheritance (`T-1023`, `RG-361`)**: inherited `review_group_id` on replies created via `AddComment(..., reply_to=...)` and loaded legacy `NULL`-`review_group_id` reply descendants when rendering review-group comment popups.
- **Simple Home Comments Modal Cache Revalidation (`T-1045`, `RG-366`)**: forced stale-while-revalidate background fetches when opening the Simple Home comments modal (`fetchFullUnit(item, { force: true })`) while protecting focused inputs so newly posted agent replies and resolved states always appear immediately (`ark-shell-v835`).
- **Home & Global Board Bottom Scroll Panels & Activity Agent Ellipsis (`T-1047`)**: wrapped body content below `.panel-head` in `.ov-panel-body` for `due`, `research`, and `support` widgets (fixing `position: sticky` scroll bleed introduced in `dcf6824b` / `d476a1c1` so headers stay fixed and scrollbars begin beneath them on both Home and Global Board), and switched `.ov-feed-txt .agent-name` to `display: inline` so long agent labels truncate cleanly with `…` (`ark-shell-v836`).
- **Cross-Project GPU / `external_watch` Wake Routing & Session Token Default Project (`T-1040`, `RG-364`)**: defaulted session tokens (`ARK session <sid>`) to the session's home project instead of `users.last_project_id`, registered cross-project `nudge_projects` wake records via `store.WithActivityObserver` for both `gpuJobFinished` and `gpuJobEvent`, and routed `KindQueueJobEvent` to `AudienceSession` (`for_you: true`).
- **macOS WKWebView `OffscreenCanvas` 2D Context Fallback (`T-1039`, `D-0895`, `D-0897`)**: guarded `OffscreenCanvas.getContext("2d")` returning `null` in `graph-sprites.js` (`SpriteCache`) and `graph.js` (`_renderSceneTile`) with automatic DOM `<canvas>` fallback and safe no-op exit if no 2D context is available.
- **Android Delivery Package Media in Reading Feed, Hot Tab & Waterfall (`T-1043`, `vc148`)**: aggregated visual media from `review_group` / `auto_group` top-level `media[]`, `anchors[].media_item` / `review_anchors[].media_item`, and `members[]` (filtering non-visual `.apk`/`.pdf` attachments), extended `FeedItem.enrichFrom()` to merge `REVIEW_GROUP` fields without overwriting unread state, and added `FeedMediaHydrator` for off-main-thread cross-project `/api/project` stale-while-revalidate hydration.
- **Android Message Action Verbs Without Resource Bloat (`T-1042`, `vc148`)**: added `MessageActionLabels` and inlined UI mapping into `SimpleMessageCategoryActivity` (`PREFIX_RES[]` table, eliminating `$SwitchMap` synthetic classes) to display distinct action verbs and view-only actions for `owner_notice` (`decided`, `accepted`, `approved`, auto variants, `sent_back`) and `agent_reply` cards, reusing existing EN/ZH string resources (0 net new XML entries) to stay within the `resources_arsc_bytes` and `dex_compressed_bytes` ratchets.

## [2.5.1] - 2026-12-26

### Added

- **Unified Dynamic Home Widget Registry & Third-Party Plugin Home Widgets (`T-1008`)**: unified the Home and Global Board widget registration pipeline (`home-widget-registry.js`, `home-layout-model.js`, `home-board-packer.js`, `home-board-dnd.js`, `home-widget-board-chrome.js`) across `project` and `global` scopes with dormant layout persistence, and enabled third-party plugins to declare `contributes.homeWidgets` (validated in Go `manifest_home_widgets.go` and Web `view-plugins.js`, bundled with secondary entries in `plugin-bundle.js`, registered reversibly via `scope.registerHomeWidget()`, rendered inside sandboxed iframe bridges, and persisted safely under `plugin:<pid>:<wid>` with an 8192 B per-user layout cap).
- **Site-Wide Plugin Context Menu Extension Points & Resources "Open in Git Graph" (`T-1017`, `RG-353`)**: unified plugin context-menu registration across 9 locations (`resource/context`, `session/context`, `explorer/context`, `topic/context`, `home/widget/context`, `node/context`, `inspector/title`, `editor/title`, `statusBar/menu`) via `plugin-menus.js` with `when`-clause evaluation, group separators, and reversible unload cleanup; enabled the official Git Graph plugin to contribute "Open in Git Graph" on repository/task-space right-click in the Resources view and focus the target repository/device automatically (`focusRepo` / `resolveGitGraphTarget`).
- **VS Code–Style Inline Git Graph Commit Details, File Diff Viewer, Multi-Device Repo Switcher & Remote Branches (`T-1010`, `T-1018`, `F-0322`, `RG-350`, `RG-354`)**: added read-only `GET /api/project/git-graph/commit` and `GET /api/project/git-graph/diff` (with 512 KiB / 4000-line bounds, binary/rename/root-commit/merge support, and strict path/hash validation); upgraded the Git Graph UI so clicking a commit expands a two-pane detail card inline beneath the commit row with bounded independent scrollbars, clickable parent jump, tree/flat changed-files view, clickable Unified / 50-50 Split file diff modal (`git-graph-diff.js` / `git-graph-diff.css` with Prev/Next file navigation and light/dark/mobile themes), and seamless full-height CSS continuation rails (fixing WKWebView/Safari 10 px SVG collapse and inter-row 1 px border slits); unified cross-layer multi-device checkouts of the same repository under a single card with an inline device switcher (preferring explicit `hosts[]` labels over `host-*` fallbacks), sorted completely unreachable repositories strictly to the bottom without probing remote paths on the server filesystem, added read-only `refs/remotes/*` toggle & search filter, and replaced the hardcoded 760 px minimum table width with `ResizeObserver`-driven responsive auto columns.
- **Privacy-Preserving Cross-Platform Usage Analytics (`T-1019`, `D-0878`, `D-0879`, `RG-356`)**: added optional anonymous launch statistics across Desktop (Windows / Ubuntu Linux / macOS in `analytics.rs`) and Android APK (`AppAnalytics.java`) using pure HTTPS GA4 Measurement Protocol with zero third-party SDKs, zero extra permissions, 24-hour throttling, build-time environment / GitHub Actions Secret injection (no credentials committed to source), Settings opt-out toggles on all platforms, `PrivacyConsent` gating & reset on Android `store` builds, and updated bilingual `docs/mobile-release/PRIVACY_POLICY.md`.
- **Persistent Review-Group Comments & Acceptance Notes on `members[0]` (`T-0997`, `F-0308`)**: persisted review-group comments and acceptance notes onto the group's first member unit (`members[0]`) so review discussions remain permanently visible and searchable after a review group is closed.
- **Android Multi-Entry Sandboxed HTML Preview, Decision Research-Line Pills & `vc147` Parity (`T-0998`, `T-0999`, `T-1007`, `vc146`–`vc147`)**: added sandboxed HTML attachment rendering (`HtmlPreviewStage` / `HtmlPreview`, default rendered view with preview/source toggle and cookie-stripped `/api/workspace/preview/*` proxy isolation) across Android workspace/media/detail entries, surfaced decision unit research-line pills across Home feed, Global Board, Bookmarks, and Review History (`FeedResearchLines` / `FeedLinePill` / `ZhihuReviewCardView`), aligned Android's default Force/3D graph node-size preset with Web's `T-1006` "High-contrast hubs" (`degree / linear / 4.0–34.0 / 0.90`) with rebuilt offline Force bundles (`assets/force/*.gz`), and bumped Android `versionCode` to `147`.

### Changed

- **Piecewise Linear → Sqrt Roadmap Soft Node Budget (`T-1005`)**: replaced the purely sublinear roadmap soft node cap with a piecewise linear-to-sqrt curve so roadmap size scales naturally with project size before smoothly tapering on large graphs, and updated the roadmap maintenance prompt to prefer condensing minor nodes instead of deleting them.
- **High-Contrast Hubs Default Graph Node Sizing (`T-1006`, `T-1007`)**: switched the built-in Force/3D graph node-size default from flat sizing to the "High-contrast hubs" preset (`4–34 px / linear / 0.90×`) across both Web and Android while preserving explicit user overrides.

### Fixed

- **WebView2 PDF Lightbox Preview, Subframe Desktop Controls Guard & Fullscreen Overlay Clearance (`T-1020`, `RG-357`)**: stopped `pdf-preview.js` from blocking inline PDF lightbox rendering on Windows Tauri WebView2 (which reports `navigator.pdfViewerEnabled === false` despite native Edge PDF support), guarded Desktop `shell.js` with `window.self !== window.top` so embedded PDF/HTML `<iframe>`s never receive duplicate `#ark-desktop-controls`, and reserved custom titlebar clearance on `.gg-fs-overlay`, `.gg-diff-overlay`, `.iv-overlay`, and `body.ed-fullscreen` toolbars/tabbars (verified in `desktop_controls_gap.test.cjs`).
- **Android Startup `ShellActivity.onResume` Main-Thread ANR & Preview-Token Cookie Isolation (`T-0998`, `F-0318`, `vc146`–`vc147`)**: decoupled heavy startup work from `ShellActivity.onResume` on the main thread (reducing cold-start `shell_resume_ms` mean from `12,274 ms` to `772 ms`, a 15.9× speedup with `0/4` ANR on API 30 A/B emulator runs) and stripped `Cookie` / `Authorization` / `X-ARK-Token` / `X-ARK-Mobile-Token` headers on same-origin `/api/workspace/preview/*` reverse-proxied HTML assets.

- **Cross-Process Approval Request ID Deadlock Across Codex, Antigravity ACP, Generic ACP & Demo (`T-1013`, `T-1014`, `F-0323`)**: scoped server-initiated JSON-RPC approval `request_id` values with a persisted per-process `epoch` (`cx-<epoch>-<id>` in `codex_app.go`, `ag-<epoch>-<id>` in `antigravity_acp.go` covering all 12 built-in and custom Generic ACP `acp:*` engines) so restarting a session via `ContinueSession` never collides with historical terminal `cx-0`/`ag-1` records in `meta.json`; hardened `registerPermissionRequest` (`ops_steer.go`) with `run_turn`-aware terminal collision disambiguation so demo/custom `ark-permission-v1` and legacy pre-epoch records can never be silently dropped; preserved `acp_options` on approval records so ACP `always` grants resolve the provider's option ID; cleared stale `steer_request` markers on Codex process restart (`clearStaleSteerRequestsLocked`); tracked `thread/status/changed` `waitingOnApproval` state for observability; and promoted 4 cross-restart `-race` regression suites (`approvals_epoch_test.go`) into `GO_CORE_FAST_SESSIONS_TEST_RE` for every G1 (`--push`) and G2 (`--deploy`) gate.
- **Model Account Quota Bar Alignment & Light-Theme Contrast (`T-1009`)**: aligned the 4-column model account quota meters using a shared CSS subgrid/grid layout (`quota-bar.css`) with right-aligned `tabular-nums` values and improved light-theme track contrast.
- **Review-Group SQL Error Propagation & In-Repo `TMPDIR` Isolation (`T-1004`, `F-0313`)**: stopped silently swallowing SQL errors as zero comments in `reviewgroup_comments.go`, `reviewgroups_query.go`, and `needscards.go`, and relocated in-repo `TMPDIR` outside the repository root in `preflight_steps.py` so `git check-ignore` no longer hides temporary fixtures in `test_search_equivalence.py`.

## [2.5.0] - 2026-12-25

### Added

- **Customizable Home & Global Board (`T-0865`, `T-0872`, `T-0873`, `T-0890`, `T-0980`, `T-0986`)**: added a drag-and-drop customizable Home widget board with per-widget visibility, width/height adaptive fill toggles, WYSIWYG live drag-and-drop reflow with FLIP animations, and shared per-user layout support on Global Board ("All unified" view) alongside the original three-column monitor preset.
- **Unified ARK Queue & External Compute Watch (`T-0936`, `D-0784`)**: unified GPU, CPU, DAG, and third-party hosted job monitoring under ARK Queue with `external_watch` registration, webhook callbacks, and automatic session phase wakeups across Web and Android.
- **External Tunnel Devices & Soft Session Affinity (`T-0929`, `T-0977`)**: promoted linked tunnel computers to a general SSH-equivalent external device list with automatic discovery, MCP/CLI tooling (`ark-server device`), soft session affinity chips, and a hover info tooltip comparing Standard Server Sessions vs. Remote Computer Sessions.
- **Unified 9-Harness Context, Rules & Compliance Layer (`T-0941`, `T-0942`)**: unified context injection, rules re-anchoring after compaction, 30 MCP tools, review-note guardrails, and automated compliance correction across all supported harnesses, paired with expanded `harness-tck` and `context-resilience` offline benchmark suites.
- **Single-Unit Read-Only Public Share Links (`T-0958`, `D-0798`)**: added revocable read-only public share links for individual units with clean preview rendering and right-click sharing directly from the 2D graph (`T-0974`).
- **Roadmap Branching, Stalled Markers, Proposal Diff & One-Click Update (`T-0857`, `T-0866`, `T-0881`, `T-0886`, `T-0897`, `T-0915`, `T-0964`, `T-0975`)**: added research-line branching with spatial swimlane reuse, sticky date/lane headers, stalled-lane and side-branch indicators, added/removed diff highlights on roadmap proposal previews, Web Map defaulting to Roadmap with scoped subgraphs, a one-click "Update roadmap" trigger button on Map › Roadmap, and lightweight dispatch for empty-roadmap generation.
- **Configurable Force/3D Graph Node Sizing & 2D/3D Collision Separation (`T-0926`, `T-0960`, `T-0966`)**: added configurable node-size metrics, scales, bounds, contrast presets (tuning "High-contrast hubs" to `4–34 px / linear / 0.90×`), and radius-aware 2D/3D force collision separation with anti-occlusion layering.
- **Project Model Accounts Quick-Import (`T-0984`)**: allowed project admins to copy personal model/agent accounts into a project's shared account pool with one click.
- **Onboarding Quick-Start & Home Setup Highlights (`T-0934`, `T-0979`)**: added an onboarding quick-start bypass with Step 1 global Assistant API configuration, and highlighted the Home "ARK Server & Dependencies" and "Configure this project" starter cards whenever the server or a new project has not yet been configured.
- **Isolated HTML Attachment Preview, PDF Lightbox & Quick Dispatch (`T-0900`, `T-0912`, `T-0957`, `T-0993`)**: added sandboxed iframe previews for HTML attachments, full-bleed PDF preview support in the floating media lightbox and Session Workspace (with unified PDF classification across all callers, `HEAD` pre-check & `>= 20 MiB` size notices, graceful fallback for cross-origin / `attachment` / non-inline engines + Android WebView native bridge hook, `HEAD Content-Type` sniffing for extensionless `media:N` links, and `?inline=1` PDF headers on `/api/agent-sessions/{id}/artifacts/download`), unified quick dispatch of ideas/tasks to active or dormant sessions, and smooth mouse-wheel zoom + coupled trackpad pinch/pan (including Windows WebView2 pinch zoom) in the media viewer.
- **Five-Tier Quality Gate Architecture & Incremental Security Regression Guards (`T-0982`, `T-0995`)**: unified repository verification into nested G0–G4 gates (`--staged`, `--push`, `--deploy`, `--pr`, `--release`) with full release coverage across Go `-race`, Web JS, Python guards, contracts, 49 Playwright browser E2E suites, offline benchmarks, Desktop Rust, Android 7-gate checks, and public-export audits; promoted `internal/modelaccounts` allowlist tests, `T-0985` permission/tunnel hardening tests, and `T-0993` session-artifact inline PDF tests into the standing G1/G2 deploy gates, and added isolated single-file retry exclusively for Node 20 VM teardown `SIGSEGV` crashes.
- **Android Default UI Parity & `vc139`–`vc145` Sync (`T-0949`, `T-0955`, `T-0969`, `T-0989`, `T-0994`, `D-0814`, `vc139`–`vc145`)**: added a lightweight Unified Queue shortcut (`SimpleMePage` `History | Bookmarks | Queue` → standalone `SimpleQueueActivity`) with collapsible GPU/Queue sections and folded completed jobs across Default UI and Full Mode (`GpuPage`); added the one-click "Update roadmap" trigger (`RoadmapScheduleModel` / `RoadmapScheduleRunUi`, gated on `can_edit` / `D-0814`); synced Force/3D node-size presets (`4–34 px / linear / 0.90×`), offline Force/3D bundles, tunnel device affinity chips, and compact viewport-preserving roadmap proposal diff comparison; bumped Android release to `vc145` with `T-0981`, `T-0987`, and `T-0994` multi-entry PDF preview fixes verified on API 30 emulator.

### Changed

- **Simple Mode UI Declutter & Navigation Guardrails (`T-0965`, `T-0967`, `T-0968`, `T-0974`, `T-0978`, `D-0827`)**: streamlined Simple Mode creation dialogs and Home feed cards (hiding zero-touch clutter while keeping the AI search toggle), preserved the Topics sidebar as a Map scope switcher without leaking to Full Mode, removed duplicate "Dispatch idea" buttons, streamlined the inspector topbar, and hid "Customize Home" in Simple Mode.
- **Unlimited Session Auto-Nudge Window (`T-0894`)**: removed the idle time cutoff for resumable session auto-nudges with bounded cursor catch-up so long-dormant sessions still receive review send-backs and comments.
- **Dispatch Button Visibility & Android Top-Bar Placement (`T-0939`, `D-0786`, `vc138`)**: tightened Web and Android dispatch eligibility so the primary dispatch button appears only on unclaimed waiting units (`inbox`/`open`/`blocked` with no live owning agent), moved Android's detail dispatch button to the top bar, demoted `active`/`review` and agent-owned units to overflow "Reassign to another agent", and hid dispatch on terminal statuses.
- **Assistant API Pagination & Narrow-Pane Layout (`T-0851`, `T-0956`)**: added container-query narrow-pane responsiveness for Global Board and structured 64 KB pagination with slim/filtered review listings for Assistant API tools.

### Security

- **Per-Harness Allowlist & Settings Sanitization for Project Subscription Account Import (`T-0991`, `T-0992`, `F-0305`, `F-0306`)**: replaced recursive directory cloning in personal-to-project subscription account import with a strict per-harness credential allowlist and `O_NOFOLLOW` FD-safe bounded copy (`codex`, `claude`, `gemini`, `antigravity`, `opencode`), enforcing 8 MiB caps, symlink rejection, and `0700`/`0600` modes; dropped raw `settings.json` / `config.toml` / `*.config.toml` copying on Claude, Codex, and Antigravity, sanitized `.claude.json` (stripping `projects` history, `primaryApiKey`, `customApiKeyResponses`, `tipsHistory`) and `.gemini/settings.json` (retaining only `security.auth.selectedType` / `selectedAuthType`, stripping `mcpServers`, `hooks`, `env`), and explicitly rejected Claude `settings.json` env key-folders, Gemini `.env` key-folders, Codex custom-relay `config.toml` folders, and `opencode.db`-only imports with `409` (while still permitting official-API Codex `auth.json` without `config.toml`), so neither private conversation histories nor executable hooks/MCP/env tokens can leak into shared project accounts.
- **Multi-Member Permission Boundary & Tunnel Device Hardening (`T-0983`, `T-0985`, `F-0303`)**: enforced strict read-only member boundaries across session/agent endpoints, restricted the `"shell"` session preset to server admins, blocked non-admin personal `providers.<id>.command` and dangerous environment overrides, hardened `/api/devices/*` and loopback worker authentication, and scrubbed sensitive server environment variables from spawned subprocesses.

### Fixed

- **Android Multi-Entry PDF Preview & WebView Bridge (`T-0994`, `vc145`)**: fixed Android PDF viewing across native and WebView paths — added cross-origin redirect following (stripping ARK auth headers on cross-origin hops) and `X-ARK-Device`/`User-Agent` headers in `AttachmentHttpLoader`, restored `pdfContainer` visibility on retry, added external-app open fallback on corrupt/password-protected PDFs and 1024-byte `%PDF-` magic header scanning in `MediaFormat`; fixed PDF routing in `WorkspaceFilesActivity`, `SimpleDetailLinkNavigator`, `AssistantMessageViews`, `MediaActivity`, `NodeActivity`, `ResearchDetail`, `ReviewUi`, `GraphActivity`, `SimpleMapPage`, and `MediaMenu`; and bridged `WebActivity` WebView PDF URLs and `window.ARKAndroidPdf.open` directly into native `AttachmentActivity` with 15 new JUnit/gate tests and 6/6 API 30 emulator verification.
- **Roadmap Update Review Card Visibility on Mobile Home (`T-0987`, `vc144`)**: refreshed `review_rounds.opened_at` and schedule owner assignment when a roadmap update overwrites an existing open proposal in place, invalidated Android `ArkClient` / `SimpleFeedCache` / `BadgeStore` caches and bumped `SimpleFeedDetailActivity.mutationVersion`, picked the newest timestamp in `SimpleFeedModel.enrichFrom`, and dispatched `ark:revision` + `ark:needs-changed` on Web so completed roadmap review cards surface immediately on Home.
- **Native DOM `Element.append(..., null)` Text Leaks (`T-0990`, `T-0991`)**: fixed literal `"null"` text nodes appearing on the Map › Roadmap "Updating…" button, Home waterfall cards without inline composers, Hot list cards without covers, `deploy-command-panel.js`, and 5 additional panels (`session-workspace.js`, `about.js`, `components.js`, `server-settings.js`, `setup-resources.js`), and added a repository-wide static regression test (`dom_append_no_null.test.mjs`) catching direct `null`/`undefined`/`false` and both ternary branches.
- **Release Pipeline Checksums, Home Drag Relayout & TAP E2E Counting (`T-0991`, `T-0992`)**: wrote `SHA256SUMS.txt` to `$RUNNER_TEMP` before moving into `artifacts/` in `.github/workflows/release.yml` to avoid self-hashing; flushed deferred widget refreshes on Home board drag commit/cancel (`home-widget-board.js`) with a dual-path race regression test (`myboard_custom_layout.test.mjs`); and switched `preflight.py` JS and Playwright browser E2E checks to TAP parsing so `--release` records exact `tests/pass/fail/skipped` counts and skipped test names, allowing only the two documented environment-optional skips (`webkit` when WebKit is not installed and `permission_matrix_e2e` when `ARK_E2E_URL` is unset) while failing on any unexpected browser E2E skip.
- **Pre-Release Cross-Stack Audit Fixes (`T-0981`, `T-0982`, `F-0298`)**: fixed 7 Web & Android bugs (Simple Mode next-turn permission dropdown detachment, mobile narrow-screen Settings/Assistant entry loss, session-type tooltip z-index layering, Android `SimpleMapPage` 4s roadmap polling leak, Android missing-key raw enum notice, Map button refresh after schedule edit, touch-device unstarred action visibility) plus 8 production/clock edge cases uncovered during full G4 Playwright E2E and `-race` testing (including session fork-tab re-mount handoff and replay-clock staleness in `sessions.Busy`).
- **Task-Space Media Playback, Settings Dirty Guard & UI Polish (`T-0959`, `T-0961`, `T-0962`, `T-0963`, `T-0864`, `T-0878`, `T-0884`, `T-0888`)**: fixed local task-space video playback (`resolveMediaURL` 403/404 diagnostics), prevented hidden/autofill input events from triggering unsaved-changes prompts when exiting onboarding tours, aligned Map header and Home height-fill layout, fixed roadmap zoomed-out label scaling and viewport preservation across proposal refreshes.
- **Android Message Header Copy Icon (`T-0938`, `vc137`)**: a long model name in an assistant message header now ellipsizes so the timestamp and copy icon stay fully visible on narrow screens.

## [2.4.2] - 2026-12-19

### Added

- **Android map default scoped roadmap & unified quick dispatch (`T-0918`, `D-0769`, `D-0770`, `vc135`–`vc136`)**: defaulted Android Map (`SimpleMapPage` & `GraphActivity`) to Roadmap with per-project persisted view preference, reordered view tabs to Roadmap | Graph | Timeline, kept the top scope chip visible in Roadmap mode for research-line/topic scoped roadmaps, and added empty-roadmap guidance with line/topic shortcuts plus a dismissible >120-node dense-graph banner (`MapViewPrefs`, `MapGuidanceUi`); upgraded the bottom `+` button into a single keyboard-resizing `QuickDispatchSheet` with auto-matched active/dormant session selection (`HandoffTargetRail`, queued vs steer-now for running sessions, legacy-server fallback), expanded node-menu and detail-page dispatch via `TaskHandoffSheet`, and wired `ShareActivity` to upload shared images before dispatching.
- **Android cross-project & history long-press session rename (`T-0907`, `vc134`–`vc136`)**: added "Rename session" to Android cross-project session long-press menus (`SessionMenu.showCrossProject` across All-Projects Messages, Home feed, message categories, and Global Board via `X-ARK-Project`) and session-context history lists (`SessionMenu.showForHistory` & `SessionDialogs.historyActions` via `PATCH /api/session-contexts/<id>`), with immediate `SimpleFeedCache` invalidation and render-signature refresh.
- **Android roadmap stalled markers (`T-0899`, `vc132`–`vc133`)**: synchronized Web stalled-lane and side-branch detection (`RoadmapStalled`, 14-day UTC threshold, `max(updated_at, latestPointDate)` reference date, zero false positives on merged/stopped/dropped routes) to Android portrait (`RoadmapTrackCanvas`), wide tablet (`RoadmapWideCanvas`), and `RoadmapPanel`, adding red-tinted headers, compact stalled capsule badges, red dashed tails with `||` pause bars, branch status chips, node-detail stalled day hints, and on-demand legend rows hidden when no route is stalled.
- **Android research-line tree hierarchy & scoped map filtering (`T-0859`, `vc129`–`vc131`)**: fixed inverted parent/child indentation in the Map "Topics & Research Lines" sheet and Full Mode research-line/topic explorer by reserving a fixed disclosure/marker slot with monotonic 20dp depth steps, adding crisp vertical and rounded elbow tree guide lines (`│`/`├`/`╰`), depth-graduated typography, sub-line counts, and family-level dividers; fixed tapping a research line showing wrong/0 nodes by clearing stale topic scope & reloading the full project snapshot, isolating scoped map views from persisted Full Map filter-rail state, unifying custom-prefix subtree matching (`ResearchLineScope`, parent always includes all descendant sub-lines), and deduplicating implicit-parent member counts.
- **Roadmap & scoped roadmaps (`T-0754`, `T-0768`, `T-0772`, `T-0794`)**: the Map page has a Roadmap view across Web, desktop and Android, plus scoped roadmaps for individual topics and research lines (either their own roadmap or a filtered slice of the project roadmap). Scale limits scale smoothly with project size as soft guidance, empty roadmaps link directly to scheduled-task setup, and tag input uses a single input with an add button.
- **One-click roadmap suggestions & unlimited schedule defaults (`T-0790`, `T-0791`, `T-0792`, `T-0797`)**: kept a single built-in "Maintain the roadmap" scheduled task, made default step/write/token limits unlimited (`0`) with compact `K/M/G` token units, added a wrap-up write round so suggest-only roadmap runs reliably emit readable proposals, and added one-click "Apply to roadmap" in Settings › Scheduled tasks.
- **Plain-language acceptance summary preference (`T-0798`)**: added a default-on agent preference (shared by personal and project settings) asking agents to include a plain-language summary and avoid obscure abbreviations in acceptance titles and descriptions.
- **DeepSeek Harness model auto-discovery (`T-0802`, `T-0803`)**: `dsh` now lists every model from the configured OpenAI-compatible `/models` endpoint (merging the configured default and candidate models, with safe offline fallback and key redaction) and re-probes automatically after the catalog TTL, so newly added models appear without code changes or manual refresh.
- **Android detail chips open scoped maps (`T-0793`, `T-0799`, `vc113`–`vc114`)**: tapping research-line or topic chips on the Android detail screen jumps directly to that line's or topic's local map and locates the current node; map locate state and Back-to-detail now survive relaunch.
- **Plain-language preference wording refined (`T-0814`)**: the default acceptance-summary preference now explicitly allows proper nouns and common domain terms, asks to reduce self-invented abbreviations, and requires spelling out an abbreviation on first use (rule version `r-3a8abe2a`).
- **Roadmap suggestion acceptance on Map › Roadmap (`T-0818`)**: roadmap suggestions from suggest-mode scheduled runs now appear as a single notification card on Home/Needs; clicking jumps to Map › Roadmap, where an on/off current-vs-proposed preview shows the changes and 「Accept & update roadmap」 atomically writes the roadmap and completes the review (stale proposals are blocked with a clear conflict warning).
- **Preview window trackpad gestures (`T-0815`, `T-0817`)**: the shared image/file preview viewer now pans on two-finger trackpad scrolling and zooms smoothly on trackpad pinch (Ctrl/Cmd + wheel) around the pointer with a dedicated pinch rate and per-event limit; a single pinch gesture can also pan while zooming (WebKit GestureEvents plus horizontal wheel / moving-pointer components), and mouse wheel/Ctrl+wheel and drag panning keep working.
- **Android phone Roadmap clarity (`T-0844`, `vc125`–`vc128`)**: phone uses a vertical Web-style canvas with parallel band-slot packing, sticky lane headers and date axis, 0.5x–2.6x zoom, and a compact bottom-right zoom bar so dense roadmaps can be panned in both directions with one finger (and pinch-zoomed/panned with two fingers), while wide tablets use the Web desktop horizontal swimlane layout; both have fixed-viewport pan/zoom, double-tap focus, +/-/fit controls and tap-for-full-detail drawer.
- **Android tablet master-detail layout (`T-0835`, `vc118`)**: on tablet-width screens (≥720dp) Home and Sessions keep their single-column list on the left while a tapped post or session opens in the right pane instead of covering the list; phones keep the existing full-screen navigation, and Back first clears the right pane.
- **Android roadmap suggestion acceptance (`T-0822`, `vc117`)**: the Android Map › Roadmap page now shows pending scheduled roadmap suggestions with a current/proposed toggle, change summary, stale warning, one-tap accept-and-update roadmap (stale conflicts are not written), and a link to the review unit; Home and Needs roadmap-suggestion cards jump straight to that map preview.
- **Android text file previews (`T-0808`, `vc116`)**: Android attachment and workspace file previews now render common text/code/config files and Markdown by file hints without leaving the app.
- **Android scoped roadmaps on topic and research-line pages (`T-0772` step 5, `vc115`)**: the Android topic and research-line pages now offer a Roadmap view using the same `topic:` / `line:` scopes as Web, showing either their own roadmap, the matching slice of the project roadmap (marked as derived), or a dedicated empty state.
- **Auto-Research loop (`T-0708`)**: added an opt-in, server-managed research loop per project with hard safety limits, run history and a convergence chart on Web, and pause / resume / stop controls on Android.
- **Style Design (`T-0723`, `T-0742`)**: merged colour and style settings into one Style Design panel with six styles, saved custom styles, an agent prompt, style pack download, and preset colour schemes that fill in colours only.
- **Multiple Assistant models (`T-0727`)**: added model lists at global, project and personal level, model detection, and model switching in the composer.
- **Session throughput (`T-0720`)**: show live and settled tokens per second for all seven harnesses.
- **Approval group history (`T-0703`)**: show decided review groups in approval history, ordered by decision time, on Web and Android.
- **Ask AI and task-space guide (`T-0684`)**: added compact Ask AI buttons next to key concepts and a task-space guide.
- **Repository maintenance skill (`T-0718`)**: added a built-in `repo-maintenance` skill with a validation tool.

### Changed

- **Items handled by your Assistant (`T-0717`)**: an approval, acceptance or decision your Assistant made for you now stays in Needs you as unread, with what it chose and an undo button, on Web and Android. Once marked read, it leaves at the next page switch or reload.
- **Mid-turn messages are confirmed (`T-0733`, `T-0741`, `T-0783`, `T-0785`, `T-0800`)**: ARK tags each message sent to a working Claude Code agent, checks that the agent confirmed it (including partial stream-JSON deltas and marker echoes), and resends only unconfirmed ones, at most twice; stop/fail, resend write failures, restart and process-exit paths now settle explicitly instead of staying pending. The sidebar queue card refreshes on confirmation/uptake changes, lets delivered records be removed, and no longer shows delivered confirmation records for harnesses other than Claude Code.
- **Unified personal and project agent preferences (`T-0801`, `D-0683`)**: all 16 built-in preference rules are shared by personal and project settings in the order system default → project baseline → personal override, with source labels (project / personal / default) and one-click restore inheritance.
- **Process and disk reclaim (`T-0722`)**: on Linux with cgroup v2, sessions, terminals and GPU jobs run in their own scopes, so sessions can survive a server restart. Background commands an agent starts with `nohup`, `setsid` or `&` keep running after the agent exits; ARK stops them only when a person stops, closes or deletes the session. Large uploads are refused with a clear message when disk space is low.
- **Scheduled task keys & model attribution (`T-0774`, `T-0787`, `T-0788`, `T-0789`)**: scheduled tasks fall back cleanly to the server Assistant key when no project key is set, and dashboard, runtime pulse, board and per-model token curves preserve per-model attribution when a session switches models mid-run; legacy samples without a model show as unknown instead of taking the current model, and totals stay unchanged.
- **Mobile installation layout (`T-0780`)**: simplified mobile installation layout while retaining the PWA status row.
- **Remaining quota (`T-0740`)**: remaining quota for API accounts is shown only when ARK knows it.

### Security

- **Pre-release security hardening (`T-0795`, `T-0796`, `F-0266`)**:
  - Fixed a UTF-8 case-expansion slice panic in `confirmTags` combined with non-deferred `tr.mu.Lock()` in `observeSteerConfirm` that could deadlock `sessions.Manager.mu`.
  - Made scheduled-task step, write and token limit parsing fail closed on negative, malformed, fractional-to-zero or over-cap values and aligned the 5M explicit ceiling across client and server.
  - Sanitized `tokenEventModel` strings (stripping control characters including NUL, max 128 runes), capped distinct models per session (32 + `"other"` overflow), preserved model separation during coarse compaction, and bumped the token bucket disk index to v2.

### Fixed

- **Android tablet on-demand 50/50 split & embedded image picking (`T-0852`, `vc127`)**: on tablet-width screens (≥720dp), Home and Messages now stay full-width single pane when no detail or session is open instead of showing an empty right pane; once opened, the split defaults to 50/50 with a draggable divider handle (clamped to 30%–70% and ≥280dp per pane, persisted locally, double-tap to reset to 50/50), tapping the right pane's top-bar Back arrow collapses cleanly back to single pane, and `ShellActivity` now forwards `startActivityFromChild` / `onActivityResult` so adding images in tablet comment dialogs, agent sessions and Assistant chats works reliably.
- **Attachment filename in Editor (`T-0830`)**: opening a media attachment from preview into the Editor now keeps its original filename and extension (for example `.md` or `.png`) instead of the `/api/media/<id>/raw` path, so Markdown/text/image/PDF previews and download / save-as names no longer show `raw`.
- **Attachment previewer (`T-0819`)**: media lightbox now renders Markdown documents (and plain text/code files) directly instead of showing only an MD file card, and the “Open” action opens the in-app Editor instead of a browser tab.
- **DSH running sub-agent count (`T-0820`)**: DSH sessions now track running sub-agents from `subagent`/`list_agents` events (showing real running counts instead of only historical entries); background job count for DSH still needs job lifecycle events from the bridge and is tracked as a known limitation.
- **DSH background jobs (`T-0821`)**: the DSH bridge now forwards background job registered/settled events, ARK tracks real background tasks until they finish and no longer counts internal sub-agent foreground processes as background tasks; DSH sub-agent running counts and background counts now follow the live process state.
- **DSH subagent session content (`T-0826`)**: tapping a DSH subagent on Android now resolves its own DSH session log via the parent session catalog and returns real transcript items (with a clear prompt/notice fallback when logs are unavailable), instead of showing an empty conversation.
- **DSH subagent lifecycle (`T-0831`)**: the DSH bridge now forwards subagent registered/started/settled events and the parser settles finished subagents (completed/failed/stopped/inactive) without waiting for a later `list_agents` call, so finished DSH subagents no longer stay running in session/activity counts.
- **Compact claim-check pills on research-line review cards (`T-0829`)**: review group and unit review cards now show claim-verification results as a small status pill; clicking it expands the issue list (up to five rows plus a more-count), instead of expanding every warning by default.
- **Roadmap fullscreen, zoom and pan (`T-0833`)**: the roadmap view now supports fullscreen, wheel/pinch zoom around the cursor, right-click drag panning, trackpad two-finger zoom/pan and touch gestures, matching the map view.
- **Roadmap pinch zoom-out (`T-0849`)**: WebKit/Safari gesture pinch-out now scales below 1 instead of being clamped at the starting zoom, so trackpad zooming out works continuously.
- **Boot stylesheet loading (`T-0816`)**: precached the missing `concept-help.css` in the service worker shell, extended boot auto-retries to three steps (500/1500/3000ms) so a hot-deploy restart no longer leaves the page on “Stylesheet unavailable”, and added JS/Go/browser load tests that every stylesheet and local script referenced by `index.html` exists, is precached and is served with the versioned URL.
- **Settings › Mobile PWA status row (`T-0805`)**: the status row with the info icon beside the install/offline-cache message now stays on one line on desktop widths instead of wrapping the text under the icon.
- **DSH session history folding (`T-0804`)**: consecutive thinking notes and tool calls in a DSH turn now fold into one collapsed activity group with a summary (thought count + tool summary and running/failed state) instead of an alternating list of thought and single-command rows; expanding shows the steps in chronological order, and other harnesses keep their existing folding.
- **Queued turns card in non-Claude sessions (`T-0806`)**: delivered steer history from before a harness switch or restart no longer stays in the sidebar's Queued turns card for DSH and other non-Claude harnesses; only truly queued or failed messages show, with Resend still available for Claude Code unconfirmed steers.
- **Desktop remote server links (`T-0770`)**: remote server links open in-app cleanly instead of losing context.
- **Codex code-mode helper (`T-0775`)**: fixed Codex busy detection with the code-mode helper.
- **Android Home feed (`T-0757`)**: the Home feed no longer jumps back to the top while you browse.
- **Unsaved Settings edits (`T-0748`)**: resizing the window, rotating a tablet, or switching UI mode or language no longer discards unsaved edits.
- **Session relay (`T-0736`)**: the relay now reaps adopted orphan processes, and GPU liveness checks recognise zombie processes.
- **Key-based model accounts (`T-0732`, `T-0735`)**: Codex folders that use an API key list relay models and probe relay quota, and Claude Code folders with a key in `settings.json` are recognised as key accounts.
- **External-script GPU jobs (`T-0690`)**: fixed job ownership and GPU index sync, and jobs that outlast the submit timeout are adopted instead of lost.
- **Comments filter (`T-0730`)**: filtering Comments by assignee keeps replies to that assignee.
- **Onboarding (`T-0726`, `T-0728`)**: choosing an existing project moves on to step 3, and pending tours start again.

## [2.4.1] - 2026-12-14

### Added

- **Personal auto-approval settings & pre-selection highlights (`T-0663`, `T-0658`, `T-0666`)**: moved assistant auto-approval settings from project settings to each user's personal AI settings (with `assigned_or_owned` / `assigned_only` scope selection), kept a project-level admin kill switch, triggered evaluation immediately when review/decision state changes, and added pre-selection highlights and redline notices in Full-mode Home and detail views across Web and Android.
- **Model account quota visibility & low-quota avoidance (`T-0634`)**: added OpenCode subscription quota probing (`auth.json` only, without opening session DBs), passive rate-limit/header capture during API calls and streams, `GET /api/model-accounts/quota-summary`, a compact quota health strip on Project Home and Global Board, and an optional "avoid low-quota accounts" switching toggle with configurable threshold (default 10%, with automatic fallback when all candidates are low).
- **Desktop local settings layout (`T-0664`)**: updated the standalone Desktop local settings window to use the same sidebar + single-page layout as Web Settings.
- **Hide empty Project Model Accounts sections (`T-0667`)**: automatically hides the "Project Defaults" and "Bound Server Accounts" sections when no accounts or server candidates exist.

### Fixed

- **DeepSeek assistant repetition guard & 3-layer history size limits (`T-0672`, `T-0673`, `T-0674`, `T-0671`, `D-0511`)**: added real-time prose repetition detection with early SSE abort and trailing collapse, capped single-turn answers (64K chars) and consecutive `length` continuations (12), added size guardrails on storage (120K), prompt history injection (16K/msg, 180K total), and `GET /api/chat` delivery (64K read-only), and added O(N) collapse/truncation before Markdown rendering on Android so giant repetition loops cannot freeze the app.
- **Skip & hide unchecked auto-approval review kinds (`T-0668`, `T-0669`, `T-0670`, `T-0671`)**: when auto-approval is disabled at personal/project level or a review kind (such as delivery acceptance) is unchecked, the backend skips evaluation and Web/Android filter out inactive shadow suggestions, redline banners, and pre-selection highlights while preserving executed history and undo.
- **Android fixes (`T-0666`, `T-0671`, `vc101`)**: fixed Home unread counts being cleared during list rendering, tightened Recommend tab pull-to-refresh gesture handling, improved single-pull load-older reliability in sessions and assistant chats, and invalidated all project auto-approval caches immediately after personal config changes.
- **Circular send button alignment (`T-0665`)**: centered spinner and icons cleanly inside circular composer send buttons.

## [2.4.0] - 2026-12-14

### Added

- **Server agent sign-ins become accounts; personal before project, no server fallback (`T-0586`, `T-0590`, `T-0626`)**: unified 3-pool model & agent account architecture (Server / Personal / Project) with explicit scope boundaries, `Personal ∪ Project` harness availability when launching sessions, and strict personal-only account isolation when a project disables a harness.
- **Assistant Auto-Approval & Low-Risk Autonomous Decisions (`T-0598`, `T-0602`, `T-0641`)**: configurable `off / shadow / auto` modes, confidence thresholds & presets, 6 immutable hard safety redlines, 60s cooldown buffer with instant Cancel & one-click Undo, bidirectional `"Reduce similar pushes"` preference learning, Full-mode compact settings card with View Details modal, and full Android APK parity (`vc98`, `D-0431`).
- **Assistant Research-Line Branch API, 3-Tier Permission Modes & Controlled Shell+PTY (`T-0597`, `T-0648`)**: added `POST /api/project/branches/assign`, Assistant `read_only / read_write / full_access` permission tiers, and controlled shell execution with direct non-shell argv execution for `Tier0Read` commands and Linux `terminal_account` isolation enforcement.
- **Unified Provider Quota & Local Budget Monitoring (`T-0631`, `T-0651`)**: 5 upstream provider quota probes with `0600` redacted cache, link-local/cloud-metadata SSRF blocking, local monthly budget caps, Quota Bar visualization across 3 account pools, composer low-quota hints, independent per-window bar coloring for multi-group providers (Antigravity Gemini vs. Claude/GPT), and whole-account cooldown only when all groups are exhausted.
- **8-Step Spotlight Micro-Tour Checklist, Idea-to-Session & Forced Onboarding Showcase (`T-0613`, `T-0655`, `T-0656`, `T-0657`)**: upgraded onboarding checklist to 8 multi-click guided spotlight micro-tours, added one-click "Create & Start Session" in the Create Idea modal, integrated the 4-act dynamic showcase with persistent zero-reload mounting across left-side interactions, locked split-shell geometry (`0px` step shift / zero WebGL flicker), aligned Light/Dark `color-scheme` parity without white backdrop, added guarded Demo Preview return flow, and fixed stale `ark.workbench.presets.v1` sidebar reopening on fresh accounts.
- **Dual-Platform Approval History Action-Time Sorting & Reply Deep-Jump (`T-0653`)**: added canonical server `outcome_at` / `action_at` (`MAX(created_at)` for latest replies), aligned Web (Full/Simple/Home Center) and Android approval history sorting by user action time descending, and wired reply clicks to open the unit, auto-expand resolved comment sections, and scroll/highlight the target comment.
- **Settings Unified Typography Scale & Hierarchical Indentation (`T-0652`)**: enforced a strictly monotonic semantic typography scale (`20 → 16 → 14 → 13 → 12 → 11 → 10px`) across Settings, added L2/L3 hierarchical indentation with subtle left vertical guide lines, and removed redundant L2 bottom borders.
- **OpenCode Structured JSON Stream, Native Resume, Comment Waking & 6×5 Switch Matrix (`T-0629`, `T-0646`, `T-0648`)**: enabled `opencode run --format json` NDJSON parsing with legacy stderr fallback, fixed false-positive error detection on turn boundaries, wired native `--session` resume & `--fork`, enabled comment/approval/peer nudge waking for stopped OpenCode sessions, and expanded the harness switch test matrix to all `6×5 = 30` pairs.
- **Timeline Swimlane Folding & Research-Line Scroll Anchoring (`T-0610`, `T-0619`, `T-0639`)**: added toolbar depth folding and interactive canvas swimlane tree headers with family-level tinting, and anchored scroll positions when folding/expanding research lines in Simple & Full modes without affecting Reading Feed or Waterfall scrolling.
- **Session Jump-to-Bottom Pill & Project Picker Unread Parity (`T-0624`, `T-0637`)**: added floating jump-to-bottom pill above session composer across all 3 session views, and folded waiting/errored sessions into project-picker unread indicators with live seen sync (and deduplicated Android `NeedsBadge` counts).
- **Android Native UX Overhaul (`T-0583`, `T-0584`, `T-0588`, `T-0593`, `T-0594`, `T-0601`, `vc98`)**: research-line pills on feed cards, tap-center `6h/24h/3d/7d` token curve cycling with desktop-style axis ticks/grid, offline Demo entry, undo snackbars, and full native auto-approval & settings parity.

### Security

- **v2.4.0 Pre-Release Security & Reliability Hardening (`T-0648`, `F-0181`)**:
  - Eliminated shell-expansion bypass in `isReadOnlyShellCommand` by blocking `$`, `tree -o/--output`, and `date` bundled `-s` flags and executing `Tier0Read` commands via direct argv (`exec.CommandContext`) without `/bin/sh -c`.
  - Enforced `oneCommandTerminalAccount` (D-0044 Linux isolation) on Assistant shell access.
  - Prevented Service Worker `INDEX` cache poisoning and recursive SPA-in-iframe boot by bypassing `networkFirstNavigation` for iframes/sub-frame HTML and requiring `id="app"` before caching `INDEX`.
  - Blocked cloud-metadata/link-local SSRF targets in provider quota probes and prevented `http.Transport` connection leaks.
  - Hardened `/api/media/{id}/thumb` against tall-image memory DoS with max dimension/height caps, per-key singleflight deduplication, and bounded `videoPoster` stdout.
  - Hardened auto-approval cooldown Cancel-vs-Execute locking, kill-switch cancellation on mode change, review-group member body redline checks, and LLM recommended-option verification.

### Fixed

- **Connectivity & Media/Mirror Stability (`T-0643`, `T-0595`)**: added bucketed `/thumb?w=160|320|480|640` thumbnails with 256MB/800-entry SW media cache, single-blip `/api/health` offline confirmation, adaptive mirror scan backoff, and GPU queue single-leader lease/idempotency/PGID cleanup.
- **Unlimited Graph & Research-Line Queries (`T-0603`, `T-0606`)**: lifted 400/700 node caps with SQLite batching (`json_each` / 400-ID chunks), newest-first ordering on explicit limits, and excluded non-substantive classification tag edits (`branch`) from node activity.
- **UI & Session Fixes (`T-0609`, `T-0617`, `T-0622`, `T-0635`, `T-0648`)**: fixed active child sessions hidden in desktop sidebar, stopped-session tool shimmer lingering after manual stop (`taskRunning` + `failed`/`archived` settlement), floating external-agent topbar on 0-session projects, Win11 high-DPI settings scrollbar jitter, Canvas `arcTo` negative-radius exception across graph/timeline/showcase renderers, and Android settings background-thread View reads & `HomeMonitorDeck` loading lock.

## [2.3.10] - 2026-12-11

### Added

- **Official read-only Git Graph view (`T-0559`)**: added a default-off project Git graph endpoint and VS Code-style SVG swimlane view with stable branch colors, resizable columns, and full-screen toolbar.
- **Unified 3-axis RBAC permission matrix & frontend gates (`T-0571`)**: aligned project, capability, and role permissions across server endpoints and Web UI gates with a multi-role test suite.
- **Invited account onboarding auto-trigger & profile sync (`T-0565`)**: automatically triggers Phase 1 onboarding for newly invited accounts (`<= 7d`), syncs completion across devices via user profile, retires the legacy welcome modal, and fixes the command-palette onboarding trigger.
- **Android default native Simple UI (`T-0570`)**: defaults direct-channel Android launches to the native Simple Mode experience (`versionCode 91` · `2.3.10`).
- **Promo video 3D node-sea backdrop (`T-0566`)**: replaced text-insert promo footage with an APK 3D node-sea backdrop.

### Performance

- **Bounded live transcript & Busy scans for oversized sessions (`T-0541`)**: capped live transcript tail reads and Busy scanning for oversized agent sessions while preserving native agent context intact.
- **Android ARK Assistant instant-open & smooth scrolling (`T-0575`, `vc91`)**: added instant-open Assistant loading state, windowed jank-free message scrolling, fixed Assistant new-message fetching, OverScroller snap-back, and badge pool starvation.

### Fixed

- **Raised default Claude stream concurrency limits (`T-0580`)**: increased default stream concurrency ceilings to `StreamMax=64` and `StreamMaxPerUser=32`.
- **Bookmark picker popover position lock (`T-0578`)**: kept the bookmark picker popover anchored in place when toggling markers.
- **Mobile modal z-index above task drawers (`T-0553`)**: raised `.modal-backdrop` and `.toast-wrap` z-index above mobile task drawers so modals and toasts are never obscured.
- **Android 3-button / gesture nav back & double-back to server list (`T-0557`)**: detected system back navigation mode and unified double-back-to-server-list behavior across workspace activities with a clean text-only hint pill.
- **Review group reopen & mobile/Web immediate feed refresh (`T-0573`)**: single-unit resubmission on sent-back review groups now inherits original `review_kind` and automatically reopens the group into the next round once all sent-back members return to review, invalidates `/api/me/board` cache immediately, and surfaces live badge updates / top-of-feed auto-apply / scrolled refresh pill across Web and Android Home feeds.
- **Decision composer placeholder copy (`73225d2d`)**: refined decision composer placeholder wording.

## [2.3.9] - 2026-12-10

### Changed

- **Agent sessions no longer use member Linux accounts (`T-0558`)**: the `LinuxAccount` launch hook is empty, launch/feed/launch-state no longer check Linux accounts, the Admin assignment UI is removed, and an upgraded `session_linux_isolation=1` is reset to off. Members configure their own coding-agent accounts instead; terminal shells keep their separate Linux-account link.

### Fixed

- Cards no longer show the literal word `null` when a media/date/assignee field arrives as the string `null`/`None`/`undefined`; those values are treated as empty (`T-0560`).

## [2.3.8] - 2026-12-10

### Security

- **Release-blocking audit fixes (`T-0542`, `F-0115`)**:
  - Public export now passes: `ACKNOWLEDGEMENTS.md` hosts are allowlisted; the approval-backfill script no longer embeds a maintainer path and uses WAL-safe SQLite backups with `BEGIN IMMEDIATE` re-verification.
  - Personal model accounts are pinned to personal scope/owner; `key_env` is rejected so a member cannot exfiltrate server environment variables through a custom `base_url`.
  - Existing organizations migrate to explicit Linux session isolation; an assigned Linux account is enforced even when the org-wide default is off.
  - `settings:write` no longer grants project writes; `admin`-scoped personal tokens can only be minted by an organization admin.
  - Review groups now make their kind authoritative for the open round, so an acceptance send-back on an approval round is no longer recorded as accepted.
  - Queue-mode steer and `interrupting` turns no longer write into stdin; Token Curve legend menus and inline comment buttons are fixed.

### Performance

- **Board / Busy / transcript caching (`T-0540`, `X-0033`)**:
  - 14-project My Board p50 dropped from 2,250.9 ms to 24.1 ms; 8-way burst from 3,381.1 ms to 79.1 ms.
  - `/api/agent/v1/updates` 147.2 ms → ~1–2 ms; `/api/agent/v1/context` 287.8 ms → ~2 ms in the isolated benchmark (production cold-cache ~40–50 ms).
  - Added `TestPerfRatchet` ceilings and wired them into `verify_consistency.sh` so regressions fail the gate.

### Added

- **DS-Bot high-value adoptions (`T-0518`)**: delivery claim verification, read-only Side Ask for running sessions, generic ACP engine registry with passive quota refresh, native `ark-server mcp` tools with `expected_hash`/offset pagination, and zero-wakeup notes with idempotency keys.
- **Android vc86 (`T-0537`)**: streaming performance, session-style Assistant timeline, multi-term fuzzy search, 3D map exit, newest-first media galleries and the store/direct distribution flavors with privacy/ICP metadata (`T-0523`).
- **Android post-2.3.7 audit fixes (`T-0548`)**: P1/P2 mobile defects (streaming, search, media, board, scroll) plus a 4-layer monotonic APK performance ratchet and anti-jank/loop gate guards (`vc87`).
- **Promo video v16 sources and tools** under `misc/promo-video` (`T-0278`).

### Fixed

- GPU panel no longer accumulates failed jobs; failed tasks only count in `gpu.failed`/health, while running and queued jobs stay visible (`T-0551`).
- Image preview right-click menu now paints above the lightbox overlay, restoring Copy image / Copy link / Download / Save as (`T-0555`).
- An explicitly chosen stopped session can be continued by task handoff again; the suggestion list still offers only open/recent sessions (`T-0552`).
- Session-token tests now match the non-expiring `sessionTokenTTL=0` behavior.

## [2.3.7] - 2026-12-08

### Changed

- **Refined 6-Item 3×2 Getting Started Checklist (`T-0507`)**:
  - Merged "Approve your 1st plan" and "Accept your 1st result" into a single unified milestone (`批准第 1 个计划或验收第 1 个结果` / `Approve 1st plan or accept 1st result`), and added **Connect ARK Mobile to review & chat** (`连接 ARK 手机版并在手机审批和对话`) as Step 6 with direct jump to Mobile QR pairing.
- **Android Native App (`versionCode 80` · `2.3.7`)**:
  - Synced Android release and preview version metadata to `2.3.7` (`versionCode 80`) for unified `v2.3.7` distribution.

## [2.3.6] - 2026-12-08

### Added

- **Fine-Grained Project Capabilities RBAC & 5-Scope Personal/Shared GPU Isolation (`T-0495`, `F-0092`)**:
  - Added hard GPU access policy scopes (`owner`, `users`, `projects`, `project`, `all`) enforced as an upper bound across `/api/gpu/*`, Setup discovery, and `ARK-TASK.md` session briefs (scoped per invoking actor), closing Setup user-layer bypasses and guarding GPU job cancellation & log ownership.
  - Added fine-grained project member capabilities RBAC alongside legacy `read`/`write`/`admin` presets, closed organization visibility/escalation boundary leaks, added Web management UI, and published the living policy doc `docs/operations/permissions-and-gpu-access.md`.
- **Multi-Term Fuzzy Search & 0-Round Fast AI Search Streaming (`T-0497`)**:
  - Upgraded Rule-Based search with exact-first LIKE patterns, CJK/ASCII multi-term fuzzy scoring, and adaptive highlight budgets.
  - Added a true 0-round single-pass AI Search streaming fast path with query-centered pre-retrieval snippets (avg TTFT ~1.35s, total ~4.65s).
- **Web Bookmarks Folders, History View & Dedicated Marker Filter (`T-0502`)**:
  - Aligned Web with Android APK custom bookmark folders (`marker:<name>`), unified dual-layer Bookmarks & Markers hover submenu/popover across Graph right-click, Inspector, and Feed cards, added cross-project Bookmarks (`★`) and History (`⏱`) views with full `/api/units` pagination, and added a dedicated Marker group in Full Mode Filter Rail.
- **Unified `24×24` SVG Marker & UI Icon System (`T-0505`, `F-0096`) & Living Metadata Spec (`F-0094`)**:
  - Replaced mismatched Unicode marker characters (`○◔◑◕●`, `①②③`, `★⚑`, `📁`) with a uniform `24×24` geometric SVG marker set (`markerStar`, `markerFlag` classic waving silhouette, `markerP1..3`, `markerProgress0..100`, bold `markerCheck`/`markerQuestion`/`markerExclaim`) with unit tests (`tests/js/marker_icons.test.mjs`) and published `docs/design/icon-system.md` & `docs/operations/unit-metadata-and-lifecycle.md`.
- **Rich Text & Onboarding Enhancements (`T-0499`, `T-0501`, `T-0503`)**:
  - Split **Settings › Project › Resources** into **Project / Just me** views with scope-partitioned GPU compute cards.
  - Rendered inline Markdown inside clickable Decision Options controls and rendered backtick-quoted standalone unit references (e.g. `` `T-0497` ``) as clickable hover capsules.
  - Simplified Onboarding Step 1 to two clear actions with optional zero-cost skip framing and inline recheck link.
- **Patch-Tag Release CI Auto-Trigger (`D-0306`)**:
  - Updated `.github/workflows/release.yml` so semantic patch tags (`v*.*.*`) automatically trigger full Desktop, Go Server, and Android APK release builds.
- **Android Native App (`versionCode 79` · `2.3.6`)**:
  - Synced Android release and preview version metadata to `2.3.6` (`versionCode 79`) for unified `v2.3.6` distribution.

### Fixed

- **Onboarding Walkthrough, Home Immersion & Interactive Tour Flow (`T-0510`, `T-0512`, `T-0514`)**:
  - Unified button sizing and styling across all 5 Phase 1 onboarding walkthrough steps, simplified Step 4 actions onto a single row, and fixed the missing `sparkles` icon fallback.
  - Defaulted left and right sidebars to collapsed on Home entry for a clean immersive landing experience, while restoring the 6-item 3×2 Getting Started checklist (`上手清单`) with collapse, inline progress bar, close/restore, and milestone persistence.
  - Automatically returned users to **Home** (`#/home`) upon completing the final step of the Phase 2 interactive guide.
- **Agent CLI Session Availability Under Systemd `PATH` (`T-0514`)**:
  - Updated `providers.Available()` and `sessions.lookProgram()` to resolve user-installed CLIs (such as `~/.local/bin/codex` and `~/.npm-global/bin/*`) via `providers.ResolveProgram` even under minimal `systemd --user` `PATH` environments.
- **Complete Bookmark Folder Discovery, Accurate Feed Card Counts & Wide Table Scroll (`T-0514`)**:
  - Added cached server-side custom bookmark folder discovery to `bookmark-picker.js` so clicking Star on an unmarked node always shows previously created custom folders across projects/devices.
  - Added bounded background full-unit hydration (`feed-hydrator.js`) for Reading, Hot, and Waterfall cards so Star/Bookmark, Comment, and Attachment counts accurately match unit detail state immediately after render.
  - Wrapped rendered Markdown tables in `.md-table-wrap` with smooth horizontal scrolling (`overflow-x: auto`) so wide tables stay readable inside narrow unit detail drawers.
- **Web `@` Mention Picker, Channel Bar & Visual Polish (`T-0505`, `T-0506`)**:
  - Restored `@` mention autocomplete in quick-comment inputs and raised `.mention-pop` z-index above drawers/modals, aligning CJK trigger boundaries with server `store/mentions.go`.
  - Unified My Board hero buttons to rounded-square controls, kept the channel tab bar single-row with hidden-scrollbar horizontal mouse-wheel scroll and `ResizeObserver`-driven 52px eased edge text fade-out, unified the Graph hover Bookmarks submenu surface with `.graph-menu`, and kept filter/folder chrome icons monochrome ARK gray.
  - Added `./js/inline-md.js` and `./js/feed/feed-hydrator.js` to the Service Worker precache manifest.

## [2.3.5] - 2026-12-08

### Added

- **DSH Long-Lived Stream Bridge & Native Mid-Turn Steering (`T-0493`)**:
  - Replaced one-shot `dsh headless` spawns with a persistent Node stream bridge (`dsh headless --patch`) that inherits the host `~/.dsh/profiles/headless/cordis.patch.yml`, keeps workspace `--add-dir` and `--session-id` continuity, and enables native `agent.steer()`, `agent.followup()`, and `agent.cancel()` (`capabilities.live_steer = true`) with automatic fallback to one-shot mode.
- **Parallel Subagent Dispatch Rule (`T-0492`)**:
  - Added default-on preference rule `P6` (`parallel-subagents`) across `agentrules/catalog.json`, starter prompts, and provider prompts so multi-item research/coding tasks fan out to parallel subagents cleanly.
- **Large File Streaming Uploads with Soft-Limit Confirmation (`T-0482`) & Task-Space Guide (`T-0459`, `T-0465`)**:
  - Added `/api/media/upload/stream` and `/api/agent/v1/media/upload/stream` with 24 MB soft-limit confirmation (`413 UPLOAD_CONFIRM_REQUIRED` / `X-ARK-Confirm-Large`), 2 GB hard cap, and Web inspector confirmation dialog, plus task-space documentation.
- **Settings Project Info, Agents & AI Hierarchy, Simple Mode Simplification & About Open-Source Link (`T-0487`, `T-0488`, `T-0489`, `T-0494`)**:
  - Added a unified **Project Info** settings page (name/description editing + archive/delete) available in both Simple and Full modes.
  - Aligned **Agents & AI** section ordering between Project and Personal ("Just me") views, unified typography, tightened personal API Key rows, added an Open Source repository link in **About**, and hid advanced sections (`agentRules`, `skills`, `worktrees`, `homeFilter`, topbar/menu Inbox, default-collapsed Home Pulse) in Simple Mode.
  - Moved the Session sidebar `+` context-attach button to the bottom-left composer toolbar while keeping context chips above the input.
- **Cross-Project Review/Comment Wake, Agent Session Lifecycle & Consistency Gates (`T-0453`, `T-0455`, `T-0466`–`T-0481`, `T-0486`)**:
  - Added cross-project review/comment/decision wake cursors, Assistant turn-completion detection, automatic GPU queue brief injection, full-lifecycle session token keepalive, distinct `done`/`standby`/`waiting` vs manual `stopped` session status semantics, submitter click-to-session navigation, architecture ratchet checks, and a 6-gate consistency & headless Chromium boot/hot-deploy smoke suite (`scripts/dev/smoke_browser_boot.py`).
- **Android Native App (`versionCode 78` · `2.3.5` · Cross-Project Isolation, Reply Scroll/Highlight & Status Parity)**:
  - Isolated cross-project media previews, WebView caches, and `X-ARK-Project-Id` checks (`T-0451`), fixed history notice timestamps and cross-project review history limits (`T-0452`), added exact scroll/expand/highlight for reply & `@mention` jumps (`T-0476`), added cross-project capsule 404 auto-resolution (`T-0478`), aligned session status semantics with Web `shownStatus` (`T-0480`), and completed Android modular architecture refactors & QA guards (`T-0454`).

### Fixed

- **Hot-Deploy ESM Module Recovery & Stale Cache Eviction (`T-0491`)**:
  - Hardened static asset version mismatch headers (`Cache-Control: no-store`, `X-ARK-Stale-Build: 1`), added Service Worker transient fetch retries and cross-cache stale index eviction, and fixed the `boot.js` recovery race so refreshing right after a hot deploy no longer fails with `Importing a module script failed`.
- **Settings Project-Switch Freshness & Layout Polish**:
  - Changed `/api/settings/effective` client cache scope from `account` to `project`, cached per-project `session` permissions in `projectLRU`, and ensured mounted Settings repaints promptly on project switches.
  - Fixed literal `"null"` rendering in `settingsScopeLine`, left-aligned Skills catalog cards, filtered benign Claude Code `[claude-code:unrecognized_model]` stderr telemetry, and aligned Full Mode onboarding starter cards.

## [2.3.4] - 2026-12-07

### Added

- **Unified Compute Resource Setup & Admin GPU Manager (`T-0444`)**:
  - Enabled servers in `gpu_servers.yaml` now default to auto-visible (`scope: "all"`) across **Execute › GPU**, the **Resources** graph (deduplicating with Setup compute items by server binding/name), and **Home / Me › Board** GPU cards while preserving `scope: "project"`, `projects: [...]`, `default_scope: "project"`, and non-admin credential redaction.
  - Added single-flight background warmup probes on server startup, config changes, and Resources graph loads, cache eviction on disable, loopback `ARK_URL` / `ARK_SERVER_AGENT_TOKEN` injection for `external_script` backends (opt-out via `backend_config.inject_ark_env: false`), and an admin-only **Settings › Admin › GPU** UI backed by atomic YAML round-trip config persistence.
- **Session-Style Web Assistant Streaming UI (`T-0442`)**:
  - Upgraded the Web Assistant live response row with Session-style status shimmer, live tool activity indicators, and an elapsed duration timer.
- **Android Native App (`versionCode 71` · Real-Time Streaming Markdown, Inline API Error Cards & Unread Watermark Fixes)**:
  - Added real-time native streaming Markdown rendering for Assistant and AI Search (`T-0425`).
  - Added inline Assistant API error cards and unread/error status indicator dots across Messages and Workspace bar (`T-0441`).
  - Kept the Assistant unread watermark monotonic and refreshed immediately on view (`T-0447`).

### Fixed

- **Zoomed Horizontal Scrollbars on Wrapping Textareas & Session Sidebar (`T-0449`)**:
  - Added `overflow-x: hidden; overflow-wrap: break-word` across wrapping `<textarea>` elements (preserving `wrap="off"` code editors `.ed-textarea`) and hardened `.ssb-input`, `.sw-composer-input`, `.ai-composer-input`, `.ssb`, and `.wb-view:has(> .ssb)`, eliminating spurious horizontal scrollbars caused by fractional zoom rounding across desktop browsers and WebViews.
- **First-Run Onboarding Lock, Scrollbar, Back Navigation & Vertical Centering (`T-0446`, `T-0448`)**:
  - Fixed `html[data-onboarding-lock="1"]` to hide workbench sidebars/docks cleanly, switched the locked walkthrough layout to an exact `100dvh` flex chain so zero outer scrollbar appears and the walkthrough card stays strictly vertically and horizontally centered, and added step-back / revisit navigation across reached steps.
- **Assistant API Error Persistence & Display (`T-0439`)**:
  - Persisted Assistant provider/API errors cleanly in session history and rendered them as structured inline error cards in the Web Assistant window.

## [2.3.3] - 2026-12-07

### Added

- **Unified Two-Phase Simple Mode Onboarding & Upgraded Interactive Tour (`T-0427`)**:
  - Defaulted first-time workspaces to Simple Mode with a single zero-fork Phase 1 setup walkthrough (**Language → Configure ARK → Create Project → Setup Project → Start Research Team**) backed by one shared onboarding token across steps, zero-project fresh-install support, and an upgraded Phase 2 interactive tour with pulse spotlight, floating target badge, step dots, and a Settings re-run entry.
- **Clickable Decision Options in Simple Home Feed (`T-0431`)**:
  - Parsed English (`## Options`) and Chinese (`## 选项` / `## 可选方案`) decision option lists into one-click buttons on Reading (expanded & collapsed) and Waterfall decision cards that fill the inline decision composer directly.
- **Connect Local Computer in Settings (`T-0434`)**:
  - Exposed the local computer worker bridge panel (Desktop "Allow agents to connect to this device" toggle + multi-directory management, online devices list, and browser CLI `ark-server worker` token/command generator) directly inside **Settings › Common**, **Settings › Project › Agents › Just me**, and **Settings › This device › Browser**.

### Fixed

- **Assistant Detached-Run Interruption (`已停止输出`), `tools_json` Persistence & Artificial Caps (`T-0432`)**:
  - Isolated detached `/api/chat/stream` runs (`assistantScope`, `assistantSessionBridge`, `who`) from the HTTP request's `c.ctx` / `*http.Request` and detached request limits before launching the background goroutine, preventing HTTP disconnects, tab switches, or proxy resets from canceling `org.sqlite3` tool queries and falsely saving `meta.interrupted: true` (`已停止输出`).
  - Removed artificial prose length-continuation (`maxLengthContinuations`) and 30-minute detached-run wall-clock caps, and tightened identical-tool loop detection to require identical outputs as well as identical calls.
  - Fixed `org/assistant_chat.go:encodeChatJSON` to serialize `tools_json` with `pyjson.Dumps` instead of `encoding/json.Marshal`, preserving full tool call records instead of empty `{}` objects.
  - Added automatic `GET /api/chat/stream` reattach recovery in `assistant-store.js` when a transient network or proxy drop interrupts an active detached stream.
- **Session Sidebar Gear Launch Redirect (`T-0429`)**:
  - Redirected the Sessions sidebar directly to the newly launched session (supporting cross-project prefills) after launching from the composer gear / more-options dialog instead of staying on the New Session form.

## [2.3.2] - 2026-12-07

### Added

- **Unified Detached Assistant Session, Mid-Turn Steer & Multimodal Attachments**:
  - Unified each user's interactive Assistant history across the full Assistant page (`#/chat`) and the sidebar/bottom dock into one shared server-backed session (while keeping AI Search, Inbox triage, and scheduled assistant runs ephemeral and isolated).
  - Detached Assistant runs on the server (`GET /api/chat/stream` reattach, unlimited turn duration) so switching panels or reloading never interrupts an in-flight turn; added a single morphed Send / Stop / Steer composer button (matching Sessions' solid dark stop button) plus image paste, drag-and-drop, and file attachments in both initial prompts and mid-turn Steer (`POST /api/chat/steer`, `POST /api/chat/stop`).
  - Added direct navigation from the Assistant header Settings button, composer model pill, and a prominent first-run **Configure API key** banner (on both the full Assistant page and sidebar dock) straight to **Settings → Assistant API** with auto-focus on the API Key field.
  - Upgraded the Assistant backend & settings UI for universal OpenAI-compatible APIs (OpenAI, DeepSeek, OpenRouter, Qwen/DashScope, Ollama, vLLM, etc.): added one-click provider preset chips, dynamic provider/model labels, base URL trailing-slash normalization, and automatic HTTP 400/422 fallback when a provider/model rejects optional `reasoning_effort` or `temperature` parameters.
- **ARK Worker Compute Tunnel (Phase 1)**:
  - Added an opt-in outbound WebSocket compute tunnel (`ark-worker`) allowing remote GPU/CPU compute hosts behind NAT to register and execute compute jobs cleanly without inbound SSH exposure.
- **Android Native App (`versionCode 68` · Detached Assistant Reattach/Steer/Multimodal, Compute Widget Parity, Wikilinks & Warm Orange Unread Tokens)**:
  - Upgraded the Android Assistant with detached stream reattach, morphed Stop/Steer button, image/file attachments, and ephemeral AI Search isolation.
  - Aligned Compute Load widgets with Me › Board blue owned-job highlights and occupied-only filtering, unified unread row highlights and non-clipping badges across Messages and Home feed, redesigned the sub-agent sheet and pickers, aligned `[[UID]]` / cross-project / media / session / task pills with Desktop, and synced the updated warm orange unread semantic palette (`ark_sem_unread*`).

### Fixed

- **Assistant Streaming Stability, Borderless Full-Width Layout & CJK Markdown**:
  - Fixed a shared mutable `livePending` reference that caused doubled streaming tokens and broken Markdown tables/bold whenever both the Assistant page and sidebar dock were mounted; added `arkCjkStrong` in `markdown.js` so bold phrases bordering CJK punctuation (e.g. `**结论：**正文`) render cleanly instead of raw `**`.
  - Fixed missing `clear` import in `assistant-composer.js` (`ReferenceError: Can't find variable: clear`), restored sidebar user bubble tokens (`--chat-bubble` / `--chat-surface`), removed the main Assistant page border and `760px` column cap in favor of a stable full-width layout with fixed `320px` right rail, and aligned the sidebar composer without a top divider.
- **Warm Orange Unread Semantic Color System & Badge Accuracy**:
  - Shifted the global `unread` semantic role in `design/color-tokens.json` from brick-red (`#c2410c`) to pure warm orange (`#c25400` solid / `#bc5100` base across Light, Dark, Dark-Soft, and High-Contrast while preserving WCAG AA/AAA contrast).
  - Hydrated `refreshNeedsNew` in `app.js` and `simple-home.js` so the Home tab counter switches to grey (`seen`) once all pending items are read, and excluded archived, demo (`ark-demo`), hidden, and `only_mine`-filtered projects from the topbar project picker unread dot while dispatching `REVIEW_SEEN` on cross-project read actions.
- **Sub-Agent Lifecycle, GPU Compute Occupancy, Inbox Triage & Workbench Polish**:
  - Fixed parallel Antigravity sub-agents stuck in `running` via `CompletedAt` resolution, authoritative `manage_subagents(list)` settlement, and stripping uppercase `</SYSTEM_MESSAGE>` tags; folded settled sub-agents/background tasks by default in a compact popover.
  - Aligned the Project GPU Compute panel's occupancy detection with the Home GPU card for allocated project jobs, removed the artificial token cap on Inbox triage with an inline compact project catalog and wrap-up turn to prevent `no_answer` fallbacks, tightened the narrow Agent Activity widget header/scale, fixed the docked comments pane resize handle to use a top-edge grip, and removed the redundant inner vertical scrollbar in Editor unit preview mode (`.nd-preview`) so only the outer page scrollbar scrolls.

## [2.3.1] - 2026-12-07

### Added

- **Cross-Owner Human Action Notifications**:
  - When a collaborator with permission accepts, sends back, or records a decision on another assignee's unit (whether with a comment or status-only, including single-member review group actions), ARK now notifies the effective owner via the existing reply channel with an `op:<id>` seen key and dedicated Accepted / Sent back / Decided action badges—delivering immediately to Web and Android without requiring client protocol changes.
- **Desktop Tray Recovery**:
  - Added a **Switch to local server** item in the Desktop system tray menu so users can always fall back cleanly to the local ARK server even when a remote server is unreachable or cannot be signed into.
- **Assistant Page Redesign & Windowed Lazy History**:
  - Redesigned the standalone Assistant page (`#/chat`) to match the Sessions workspace aesthetic (borderless elevated 24px composer card, centered 760px prose column, 18px user bubbles, zero outer page scrollbar) with three independent right-hand panels (**Try asking** with categorized practical prompts, **Harness**, and **Tools**).
  - Updated both the Assistant sidebar dock and full Assistant page to snap to the bottom on open/re-show and render the latest 12 messages initially, loading 16 older messages on demand when scrolling to the top with scroll-position anchoring.
- **Android Native App (`versionCode 56` · In-App Auto-Update, ARK About Page, Remote PC Session Launch & Simple Mode AutoGroup)**:
  - Added background auto-update checks, an in-app update prompt sheet, and an ARK-styled About & Updates screen with version diagnostics, affiliations, and project links.
  - Added bounded secondary scrolling for full lists on **Me › Board** and hid unoccupied GPU servers from the compact card.
  - Rebuilt **New Session (`SessionLaunch`)** in native ARK style with remote PC session launch support.
  - Implemented Simple Mode **AutoGroup** batch-submission cards and batch review aligned with Desktop.

### Fixed

- **Comment `@`-Mention & Multi-User Message Routing Hardening**:
  - Eliminated cross-user and review-group mis-wakeups on agent comments, closed the review-group human `@`-mention blind spot, and enforced strict `@s_<session>` ownership/privacy boundaries.
- **Sub-Agent Token Telemetry & Swimlane Visual Scaling**:
  - Included Antigravity `CacheReadTokens` and Claude `cache_read_input_tokens` / `cache_creation_input_tokens` / `task_notification` usage in sub-agent accounting, deduplicated Claude streaming chunks by `message.id`, and switched Runtime Pulse swimlanes to square-root sub-linear intensity scaling so active cells remain readable beside spikes.
- **GPU SSH ControlPath Unix Socket Length Limit**:
  - Selected a short private mux directory (`$XDG_RUNTIME_DIR/ark-gpu` or `/tmp/ark-gpu-<uid>`) whenever `TMPDIR` is too deep so OpenSSH ControlMaster paths stay within the POSIX Unix domain socket byte limit.
- **Settings Panel Horizontal Overflow & Clipping Across All 26 Views**:
  - Added CSS container queries (`settings-page` / `settings-content`) with `ResizeObserver`-driven shell switching, moved mobile pairing code/URL wrapping rules to desktop global CSS, and locked `.settings-content` `overflow-x: hidden`, eliminating all left/right clipping across 3-column narrow workbench and wide desktop layouts.
- **Home & Simple Feed Polish**:
  - Fixed the Home Assistant button (`navigate`/`navigatePluginTab` missing `replace` declaration and sidebar mount/focus), restored AutoGroup member hydration and decision submitter labels, switched non-human submitters to deterministic Agent letter avatars (and fixed submitter/avatar reverting on project switches before refresh), removed duplicate search clear icons, and stabilized search scroll position.

## [2.3.0] - 2026-12-06

### Added

- **Unified Compute Queue (CPU Jobs, Multi-Step DAG Workflows, Direct Execution, Slurm & External Schedulers)**:
  - Extended the compute queue with pluggable execution backends (`ssh_gpu`, `ssh_exec`, opt-in `local_exec`, native `slurm` via `sbatch`/`squeue`/`sacct`/`scancel`/`sinfo`, and admin-configured `external_script` JSON adapters) alongside `gpu_count: 0..8`, CPU/RAM mixed constraints, and `execution_mode: "direct"` (which runs cleanly even when NVML/GPU probing is unavailable).
  - Added atomic multi-step DAG workflow submission (`POST /api/gpu/workflows` and `/api/agent/v1/gpu/workflows`) with `group_id`, `depends_on`, `depend_policy` (`all_ok` / `all_done`), Kahn cycle detection, cross-project isolation, and cascading downstream cancellation on failure.
  - Decoupled GPU Server Probe (`gpu: false` skips `nvidia-smi`) and surfaced honest `telemetry_level` (`rich` / `process` / `external` / `none`) badges in the UI and Runtime Pulse.
- **Plugin Platform v2 (Top-Bar Custom Tabs, Center Reconfigurable Stage & Sandbox Hardening)**:
  - Added `contributes.navTabs` (`location: "main" | "top"`, route `#/plugin/<id>[/<tab>]`) and full-width center `.plugin-main-stage` workspaces so plugins can build multi-pane, tri-split, quadrant, or Bento reconfigurable layouts directly in the main workspace.
  - Enabled main/header slot rendering (`main.top`, `home.top`, `inspector.header`), lazy background command auto-activation with timeout and queue bounds, live `config:changed` updates, `config.get` without `config:write`, and dynamic workbench `viewsContainers`/`views` lifecycle cleanup.
  - Hardened sandbox boundaries: trusted/focused `Escape` handling, per-plugin `ui.split.close` isolation, cumulative multi-entry ZIP size caps with traversal/symlink rejection, permission-scoped command argument redaction, and `history.replaceState` teardown when disabling active plugin routes.
- **Assistant Agent Patrol & Controlled Session Messaging (`SessionBridge`)**:
  - Added `list_agent_sessions`, `get_agent_session_status`, and `message_agent_session` tools to both the interactive Assistant and Scheduled Assistant tasks, plus a built-in **Agent session patrol** (`agent-patrol`) schedule template (default `suggest` dry-run mode).
  - Enforced strict ownership isolation (project admins may also patrol/message teammates' `shared=true` sessions while private sessions remain strictly inaccessible and excluded from project-wide schedule transcripts), caller-identity preservation on resume, secret redaction, atomic per-turn & per-target cooldown limits with rollback on failed delivery, activity auditing, and clickable session delivery badges in Assistant replies.
- **Android Native App (`versionCode 54` · Custom Bookmark Folders, Compact Me Board, Map Activity Badges & HarmonyOS Launcher Badges)**:
  - Added custom bookmark folders (`marker:<folder>`) with upgraded bookmark picker sheets and list UI.
  - Redesigned **Me › Board** with compact 3×2 KPI tiles, an embedded live monitor deck, and a 2×2 token legend grid to eliminate whitespace and truncation.
  - Aligned **Map › Topics & Research Lines** with Desktop by displaying last activity timestamps and semantic `stalled` / `done` / `quiet` status badges, plus persistent topic/line fold memory and Zhihu-style directional Home top bar collapse.
  - Unified Home + Messages unread badges with instant mark-unread sync and fixed HarmonyOS/Huawei launcher icon badge sync ordering, active-alert floors, and diagnostics.

### Fixed

- **Sub-Agent & Background Task Tracking, Parent Token Rollup & Telemetry Benchmarks**:
  - Fixed Antigravity ACP historical sub-agent hijacking, multi-turn step-index collisions, premature sub-agent/watcher cleanup on turn end, and busy-state alignment across Go (`busyFromItems`/`activityItems`) and JS (`session-activity-model.js`).
  - Rolled native sub-agent and child-session token usage into parent sessions across Home Runtime Pulse token swimlanes, session headers/sidebars, and model account usage rollups.
  - Added a 3-layer regression & benchmark suite (Go + JS + offline `subagent-telemetry` and Go↔JS contract parity benchmarks across Antigravity, Claude, Codex, and Gemini).
- **Editor Dual-Sidebar Responsive Layout**:
  - Added CSS container queries (`@container ndscroll` / `@container edview`), `minmax(0, 1fr)` link grids that stack cleanly on narrow center panes, and `overflow-wrap: anywhere` for long paths and inline code so comments, media forms, and links never clip horizontally when both sidebars are open.
- **Split-Layout Media Resolution & Slot Cleanup**:
  - Fixed local attachment URL resolution in `ui.split.open`, Inspector `.uid` badge wrapping, and slot iframe listener cleanup across Inspector, Multi-Inspector, Overview, and aborted route renders.

## [2.2.2] - 2026-12-06

### Added

- **All-Nodes Search, Composite Ranking & AI Search Toggle (Home & My Board)**:
  - Upgraded Home and My Board search to query all project nodes (up to 16 active projects in parallel on My Board) including full body matches, ranked by composite relevance, recency, and activity signals with safe match highlighting.
  - Added a right-side **AI Search** capsule toggle in the search bar to stream AI-synthesized answers directly above matching nodes on demand.
- **Sticky Search & Channel Header, Right-Click Mark All Read, & Unified My Board Sessions**:
  - Kept the Home and My Board search bar and channel tabs sticky across Reading and Waterfall views.
  - Added right-click **Mark all as read** context menus on all channel tabs and comment sub-tabs with batched server sync.
  - Enabled opening the Sessions sidebar directly from **My Board** with an **All Projects / Current Project** scope switcher merged into a compact single-row header.
- **Unified Direct Download & Save As (Choose Path) Across Desktop & Web**:
  - Added **Direct download** and **Save as…** (native path picker on Desktop and `showSaveFilePicker` on supporting browsers) across the media lightbox (including a custom video right-click menu), image right-click menu, feed & inspector attachments, export menus, editor exports, settings backups, and session downloads.
- **High-Resolution Agent Activity Curves, Embedded Product Docs Locator, & `@` Mentions**:
  - Upgraded Agent Activity monitoring with high-resolution 60–120 bucket curves, monotone smoothing with context-menu toggle, hover tooltips, and segmented swimlanes.
  - Added embedded product documentation tools and one-click UI spotlight locating to the Assistant.
  - Unified `@`-mentioning for both people and active agent sessions across Server, Web, and Android, and made local phone pairing self-contained in `Personal › Mobile`.
  - Added the `dsh` headless agent adapter with `--json` streaming, `--session-id` resume, and automatic wakeup.
- **Research Line Graph Position Memory Setting & Hardening**:
  - Added a configurable **Remember graph node positions** setting with one-click saved layout memory clearing, plus full-chain coordinate bounds and layout guardrails preventing graph freezes/OOM.
- **Android Native App (`versionCode 49` · Board Widgets, Launcher Badges, Portrait QR & Multi-Project Parity)**:
  - Added responsive **ARK Board** home-screen widgets (frosted glass & light themes, adaptive zero-stretch spline curves, scrollable multi-node GPU/Agent/Swimlane/Device/Action lists, 7-row ultra-dense telemetry view, unread badge pills, and direct deep-linking into units, reviews, comments, and sessions).
  - Added launcher app icon unread badges (including HarmonyOS/Android 13+ notification channel compatibility), default portrait QR server pairing with long-press launcher shortcut, and desktop-parity long-press menus & multi-account switching.
  - Added **All Projects** aggregation and cross-project navigation in Review History and Bookmarks, fast SWR caching with dynamic paging, People-first / Agents-second `@` mention picker, high-resolution swimlane downsampling, and single-step pull-to-refresh reordering.

### Fixed

- **Desktop Native Save As Path Preservation**: Fixed Tauri's `on_download` handler unconditionally overwriting the user-chosen Save As parent directory with the default download manager directory.
- **Feed Scroll Stability & Card Counts**: Eliminated scroll jumping when switching Recommended/Trending/channel tabs, preserved open cards and scroll position during background live updates, prefixed My Board Needs-You read/unread keys, and synchronized full attachment (`media_count`) and comment counts across cards and modals.
- **Agent Reliability & Session Queuing**: Preserved pasted images on queued session messages, re-injected core rules across Antigravity/Gemini turns after compaction, and added multi-session task coordination safeguards.
- **Android Stability & Performance**: Fixed All-Projects thread-pool starvation deadlocks in History & Bookmarks, non-truncating article author metadata, and P0/P1 lifecycle/i18n issues.

## [2.2.1] - 2026-12-05

### Added

- **Mode-Adaptive Interactive Onboarding Guide (`Simple` & `Full` Modes + Connect Phone)**:
  - Redesigned the interactive guide (`guidance-model.js`, `guidance.js`) to
    automatically tailor its steps, spotlight targets, and copy to the active
    UI mode:
    - **Simple Mode (5 steps)**: Connect agent → Home feed → Map → Sessions →
      Connect phone (`Settings › Mobile`).
    - **Full / Advanced Mode (6 steps)**: Capture & connect → Plan & topics →
      Evidence & map → Execute & resources → Review & accept → Connect phone.
  - On local computers (`local` / loopback), the **Connect phone** step guides
    users to activate the one-click **Cloudflare Tunnel** right from Simple or
    Full mode (`Settings › Mobile` callout or `Server › Cloudflare Tunnel`),
    and smoothly tracks the spotlight onto the tunnel panel when enabled.
  - Added a mode badge to the guide coach & invite card, live re-adaptation on
    `UI_MODE_CHANGED`, automatic temporary reveal of collapsed/hidden starter
    panels, and direct **Interactive guide** relaunch access inside Simple Mode
    `Settings › Common`.
- **Global Persistence for My Board Research Line & Assignee Filters**:
  - Persisted the **Research Line** (`研究线`) and **Assignee** (`负责人`)
    dropdown filters on My Board (`scope: "all"`) and per-project Home feeds
    (`ark.simpleFeed.filters.v1`), keeping remembered selections intact across
    reloads and tab switches without wiping them during initial loading.

### Fixed

- Fixed the legacy onboarding tour dead-ending in Simple Mode on the hidden
  `research` workspace and missing `.needs-panel` selector.

## [2.2.0] - 2026-12-05

### Added

- **Cross-Platform Unified Semantic Color System (Web & Android)**:
  - Introduced a single source of truth (`design/color-tokens.json`) covering
    9 semantic roles (`unread`, `seen`, `warn`, `error`, `ok`, `running`,
    `info`, `comment`, `assigned`) across Light, Dark, Dark-Soft, and
    High-Contrast modes with automatic WCAG AA contrast derivation.
  - Unified all desktop and mobile unread bubbles, unseen dots, and status
    indicators onto `--sem-unread*` / `--sem-error*` tokens, eliminating legacy
    ghost color values, and added collapsible semantic color customization with
    a live preview bar in Appearance settings.
- **Android Native App (`R31–R47`, Semantic Palette, & Multi-Project Sync)**:
  - Runtime semantic palette engine (`ArkTheme`) with WCAG AA contrast
    guardrails, aligned node status and 21-type colors, and Appearance settings
    semantic slots with live preview.
  - Global **All Projects** scope with cross-project Messages sessions,
    standalone Zhihu Search + AI Search + Assistant suggestions, sticky
    collapsing Home header, swipeable sub-tabs, and Default/Latest attachment
    sorting.
  - Unified multi-project / assignee & `done_unread` session counts aligned
    with desktop, Markdown bare URL autolinking, relative last-updated
    timestamps across all Android content views, synced Advanced Mode upgrades,
    and `X-ARK-Project` header propagation on cross-project media/APK downloads
    (eliminating HTTP 409 conflicts).
  - Major navigation and cache performance overhaul: RAM session cache,
    lock-free SWR cache, off-main parsing, 0ms instant back/nav transitions,
    and foreground auto-sync with in-place badge/status updates.
  - Collapsed duplicate Review Group batch replies, rich Markdown comment
    previews, and unified Messages/Home unread badges aligned with desktop
    `/api/needs/new`.
- **Plugin Platform P0 + P1 (Reversible Microkernel & Split-Pane Engine)**:
  - Added Cordis-inspired reversible microkernel (`PluginScope` zero-residue
    disposal), VS Code-style Manifest v2 extension points (`commands`, `menus`,
    `keybindings`, `statusBar`, `configuration`, `slots`, `views`, `when`
    expression engine), arbitrary nested horizontal/vertical split-pane layout
    engine, Split Inspector support, and an opt-in official Multi-Pane Review
    showcase plugin.
- **Performance-Adaptive Video Previews & File Extension Preview Tiles**:
  - Added muted looping video preview autoplay across Reading Feed, Waterfall,
    Needs You, Inspector carousel, Markdown rich videos, and Editor viewers
    with a hardware & transport-aware ceiling (up to 4 concurrent streams over
    HTTP/2+3 or loopback; hard cap 2 over HTTP/1.1) and a closed-loop AIMD
    governor monitoring main-thread frame delta, decoder drop rate, buffer
    stalls, and live API latency, plus instant stream abort on reload/navigation.
  - Replaced broken `?` image placeholders for non-media attachments (`.apk`,
    `.txt`, `.json`, `.log`, `.py`, etc.) with clean uppercase file-extension
    preview tiles (`APK`, `TXT`, `JSON`, `LOG`, `PY`) across all feed, modal,
    Inspector, Needs You, and Lightbox surfaces.
- **Session Unread & Notification Controls**:
  - Added two server-persisted switches in Personal › Notifications:
    **Count finished sessions as unread** (`done_unread`, default off) and
    **Show & alert unread finished sessions** (`show_done_unread`, default off),
    synchronized across Execute badges, My Board, Project Picker, Home feed,
    and the Home top action strip ("Pending sessions").
- **Markdown Bare URL Recognition & Hyperlink Jumping**:
  - Automatically recognizes and linkifies bare web URLs (`https://`,
    `http://`, `www.`, `localhost:port`, IPv4 `host:port`, and public bare
    domains), backtick-quoted URLs, and URLs inside raw HTML blocks while
    stopping cleanly at CJK characters, full-width punctuation, and unmatched
    brackets without falsely matching code filenames or email addresses.

### Fixed

- **ARK Assistant**: Removed artificial context, `max_tokens`, and round caps
  and fixed stream interruption handling.
- **Simple Feed, Comments & Research Lines**:
  - Added full right-click context menus to Reading Feed, Waterfall, Hot List,
    and Review Group member rows.
  - Clicking any item in the **Comments** channel immediately clears its unread
    state and prunes it on the next channel/layout/project switch or refresh.
  - Fixed comment/section reveal settling in Node Inspector (eliminating
    snap-back-to-top and `ReferenceError` on `focusSection`/`focusCommentId`).
  - Kept the full-width search bar across Research Lines and top-aligned
    **Needs you** with **Research pipeline**; preserved scroll position on
    My Board clicks, layout switches, and masonry reflows.
  - Fixed Go backend `review_group` Assignee / Lines / Excerpt inheritance from
    member units (`store/needscards.go`, `store/reviewgroups.go`) and enriched
    cross-referenced `media:N` links across sibling acceptance cards.
  - Enabled the built-in **Search** sidebar plugin (`Ctrl+Shift+F`) in Simple
    Mode, aligned inline composer visual primary highlight with `Enter`
    (Comment) vs `Ctrl/Cmd+Enter` (Accept), and fixed the Simple feed channel
    bar so hovering/scrolling never jiggles vertically.
  - Extended session login token TTL to 6 months and locked mid-reading feed
    order to prevent card jumping while reading.

## [2.1.18] - 2026-12-04

### Added

- **Android Native App (`T-0273 R26–R30`)**:
  - Rich Markdown rendering with clickable links and anchors inside callouts
    and comments, plus full native **Review Group** (`RG`) detail, member
    navigation, and decision support.
  - **Me** page stability fixes (legacy UI fallback & single-project collapse),
    4-level font size setting, and 1.25× Markdown line spacing.
  - Concise push notifications with preview thumbnails and direct Review Group
    deep-links.
  - Aligned primary blue buttons & active capsules with the ARK Logo palette
    (`#2563EB` / `#1D4ED8`), enlarged sticky bottom icon buttons (125%), and
    added channel sub-tab unread/read bubbles.
- **Simple Mode & My Board UX Overhaul**:
  - Unified topbar across **Reading / Waterfall / Research Lines** with live
    search and branch filter; pinned My Board Hero & Summary consistently above
    the Simple Feed without redundant outer titles.
  - Replaced inline comments & disclosure lists with a **Zhihu-style centered
    Comments & Attachments dual-tab modal** and added a persistent **quick
    comment box** right in card footers (while removing the redundant Open
    button).
  - Moved submitter avatar, name & last-updated timestamp to the card header
    with the **assignee avatar** pinned top-right, and added full **Review
    Group** hydration (summary, review note, media, and clickable members).
- **2D & 3D Force Graph Layout Persistence & Sub-tab Memory**:
  - Local `localStorage` persistence for 2D and 3D Force graph coordinates
    (with LRU eviction, neighbor-centroid placement for incremental new nodes,
    and clean reset on **Re-layout**).
  - Remember the last visited sub-tab independently for **Research**,
    **Execute**, and **Output** primary workspace tabs.
- **Settings Enhancements**:
  - Made the **Global Assistant layer** in Settings › Server editable and
    testable directly from the UI (atomic `0600` write to `assistant.json`
    with immediate hot-reload, no restart required).
  - Fixed **My Projects** column alignment, removed redundant Open buttons,
    and added per-project **Database & Attachments storage size** reporting.

### Fixed

- **Feed & My Board Stability**: pinned list order during live unread→read
  clicks (re-sorting only on re-entry, channel switch, or explicit refresh),
  eliminated My Board multi-project repaint cascades & 30s token-tick redraws,
  switched Waterfall to a fixed-aspect-ratio CSS Grid to prevent image-load
  reflows, fixed expanded Reading Card blank/jump on cached re-renders, lifted
  sticky expanded footers above the workbench status bar, fixed cross-project
  media `?ark_project=` URLs, and restored **Read full** buttons on multi-line
  approval/acceptance excerpts.

## [2.1.17] - 2026-12-04

### Added

- **Android Native App major upgrade (`T-0273 R7–R25`)**:
  - Unified **Default / Advanced / Web** mode switcher, official SVG lockup +
    3D node-sea splash screen, server switcher, and compact gear App Settings.
  - **Home / Messages / Map / Me** architecture: Home pending badges & items
    strictly aligned with desktop Needs You (with unread pinning, immediate
    `/api/needs/seen` read sync, and scope select/clear toggle), dedicated
    Messages page with assistant + broom clear actions, read-only Map parity
    (Topics, Full Map, Graph Modes & Research Lines), and Me Board monitor with
    Review History & Bookmarks.
  - **Zhihu-style Reader & Smooth Performance**: disk SWR cache + tab preload,
    Zhihu shimmer skeletons, zero-jank tab/tap switching, draggable 90%–96%
    Comments & Attachments bottom sheet with photo composer, node markers star
    picker, swipe galleries, and live-switchable RunActivity Model & Reasoning
    panel matching desktop next-turn parity.
- **Activity Bar Account Menu**: added a prominent **Connect my phone**
  (`连接我的手机`) shortcut directly inside the avatar menu and highlighted the
  currently signed-in account with an active badge and tinted card.

## [2.1.16] - 2026-12-04

### Added

- **Simple Mode & Full Mode (Desktop Web & Android APK)**: choose between
  **Simple Mode** (focused Home, Research Map, Research Lines, Sessions, and
  cross-project My Board with Zhihu-style Reading Feed, Hot List, Xiaohongshu
  multi-column Waterfall, and one-click Research Lines / Needs You switcher) and
  **Full Mode** in Settings. Reading cards support full-resolution media strips,
  inline **Read full / Collapse**, and inline expandable comments.
- **Unified My Board & Monitor Deck**: 3-mode view switcher with unified
  Needs-You layout, cross-project multi-select filters, 1h–30d Token Curve time
  windows with pixel-crisp grid/ticks, right-click menus, and narrow-column
  responsive cards.
- **One-command remote server & worker deploy**: interactive **Deploy Command**
  modal in Settings generating copy-paste `install.sh` commands for `ark-server`
  and `ark-worker` (systemd or container `nohup` fallback), with self-hosted
  `/install.sh` and gzip + 8 MiB Range-chunked `/downloads/ark-server` mirrors
  plus GitHub Releases toggle.
- **Multi-image & general file session attachments**: attach multiple pasted,
  dragged, or picked images and non-executable files (up to 12 files, 20 MiB
  each) in a single agent turn without same-second filename collisions.
- **Node Details & Graph UX**: borderless top image/video preview carousel above
  Markdown body, long Markdown & comment thread folding with automatic expand on
  anchor jumps, streamlined `⋯` / right-click inspector menu, `Alt+Enter` from
  focused Details sidebar, and a one-click **Re-layout** button on all 2D/3D
  force-directed graphs.
- **Opt-in Debug Usage Telemetry**: optional local trajectory recording with REC
  indicator and analytics panel in Settings.

### Fixed

- **Review send-back routing & shared composer state**: send-backs now route
  strictly to the single active owner (`Review` → `Edited` → `Created`), and
  Session Sidebar / Runs share one reactive composer store.
- **Service Worker & offline shell self-healing**: `/sw.js` cleanly completes
  `skipWaiting` across rollouts, unregisters stale workers on `/login`, and
  avoids caching redirected auth HTML.
- **WebKit / Safari compatibility & multi-dir remote workers**: eliminated
  regex lookbehind for older Safari/WebKit engines, improved Antigravity
  subagent/task counting, and stabilized multi-directory worker bridging.

## [2.1.15] - 2026-12-03

### Added

- **Configurable default session access permission**: new coding-agent sessions
  (from the Sessions sidebar, Launch dialog, or one-click Run with agent) now
  default to **Full access** (`full_access`) and can be switched between
  **Full access** and **Read only** in **Settings › Agents & AI › Just me**
  (with a shortcut on **Common**), synced across your devices via your account.

### Fixed

- **Paired phone stability & remote computers**: stopped the sidebar worker-list
  read loop that could freeze paired phones, stopped `/api/events?presence=1`
  from busy-looping on idle projects, and enabled paired phones to list and use
  the account's remote computers for sessions.
- **Antigravity subagents & background tasks**: fixed ACP `step_index` reset
  collisions across restarts, full parent `transcript_full.jsonl` parsing
  (including trailing prose after subagent JSON), `native_session_id` lookup,
  `send_message` completion upgrades, and background-task reconciliation so
  finished or prior-turn subagents and background commands never linger as
  running.
- **Mobile & desktop UI polish**: replaced the mobile bottom-right syncing
  banner with top-right refresh-icon spinning during background sync, removed
  the unnecessary scrollbar on the single-row local home button in the desktop
  Projects dialog, and clarified Home's session pill label (`Pending sessions` /
  `待处理会话`).

## [2.1.14] - 2026-12-02

### Added

- **Remote computer sessions (`ark-server worker` / `ark-worker`)**: run
  server-hosted AI agents directly against a folder on your local computer over
  outbound HTTPS/WSS without installing or signing into any AI CLI locally.
  Includes bidirectional delta file sync, non-blocking local command/job
  execution, one-click desktop auto-attach (**Connect this computer**),
  persistent **Allow agent access to this computer** toggle for cross-device
  remote sessions, and `POST /api/workers/token` short-lived token minting.
- **Home runtime monitor deck & My Board upgrades**: Home now shows three
  equal-height live monitor cards below the hero (**Agents & Tokens**,
  **Project GPU Queue** showing only GPUs occupied by the current project with
  per-GPU utilization bars, and **Devices** for host online/worker status),
  plus live-synced hero counters, compact 14-day trend bars, and a dense
  2-column waterfall masonry layout on **My Board** with seamless LRU project
  switching and hover prefetch.
- **Antigravity ACP subagents, background tasks & live steering**: Antigravity
  CLI sessions now surface subagent trees, background tasks, live ACP steering,
  and resolved parent-log transcripts, alongside Google AI Studio / Gemini API
  quota pools and Antigravity `base_url` configuration in Model Accounts.
- **Approval vs Acceptance review stages**: distinct `approval` (`-> active`)
  and `acceptance` (`-> done`) review stages across Needs You, Node details,
  API, and agent rules.
- **Android Native parity**: full native parity for GPU dashboard, Resources
  graph, instant Map tab switching, graph plugins, inline LaTeX + Mermaid
  Markdown rendering, threaded comment replies/resolve, fullscreen media/video
  viewer with long-press action sheet and one-tap device download, in-app
  language picker, HarmonyOS Sans typography, and separately installable
  preview builds.

### Changed

- **Session composer & controls**: simplified session composer with
  policy-default account picker, folded subagents/forks panel, mid-turn
  next-turn model/account switching, and unified remote-computer selector
  directly inside the session sidebar and new-session launcher.
- **Global typography system**: unified 7+1 semantic typography token scale
  (`--fs-2xs` .. `--fs-xl`) across Web CSS/JS, fixing Inspector and inline
  agent-name sizing mismatches with an automated lint test gate.
- **Session history & continuation**: support up to 200 MiB imported session
  histories with windowed rendering, full-history continuations across provider
  changes, and message-level session forking.
- **Server `.deb` packaging**: build with `-Zxz` compression so `ark-server`
  `.deb` packages install cleanly on Ubuntu 20.04 (`dpkg < 1.21`) as well as
  Ubuntu 22.04+.

### Fixed

- Fixed Home dashboard counters (Needs You, Assigned, Unread Replies, `@ Agent`)
  to match the Needs You view accurately and stay in sync live without reload.
- Fixed Antigravity session recovery after model errors, Codex subagent status
  updates on resumed turns, and Android light/dark theme consistency.

## [2.1.13] - 2026-12-01

### Added

- Android: Native mode is a full workspace laid out like the phone web
  pages. Home shows deliveries to review, assignments, comments and waiting
  sessions; Tasks has a searchable board with status filters; node titles
  and Markdown can be edited, comments can carry an image, and status and
  relations can be changed. The Map, Ideas and Plan follow a node's incoming
  and outgoing relations, a task opens its linked session with transcript,
  files and a reply box, the project Assistant has its own conversation, and
  GPU queue entries expand to their recent output and exit code. Web mode
  stays the default; the server list offers both under App mode.
- Inbox read state: an item counts as read once it was on screen. The
  top-bar count stays as a grey bubble while read items are not filed or
  rejected yet, each card shows a coloured (unread) or grey (read) dot, and
  **Mark unread** / **Mark read** switch it.
- Inbox: Propose again can suggest a research line that does not exist yet;
  accepting the suggestion creates the line. Such suggestions are never
  filed automatically.

### Changed

- Pages follow changes from other devices and agents without a reload, also
  while Node details are open: Home, Needs you, the Review page, Topics, the
  Map and session lists repaint in place within about two seconds, keep the
  rows you are looking at in place, and wait while you type. A hidden tab
  catches up when it is shown again.
- The Inbox updates live: new, filed and re-proposed items appear in the
  open Inbox and in the top-bar count at once.
- Agents are named by person and session everywhere: in replies to messages,
  notifications, Needs you, My Board, Home activity, node activity and
  "updated by". An agent without a session is named after its device.
- Inbox: Propose again recognises projects by name or folder name in any
  case, research lines by tag, name or last part, and parents by id or
  title. The word match also reads your notes and no longer replaces a
  suggestion from the Assistant.
- Android: updates are looked up in the GitHub releases first; the connected
  server's download list is used only when GitHub cannot be reached.
- Desktop and Android see a new release within 10 minutes instead of an
  hour.
- Android editor: a text edit made on an outdated copy of a node is refused
  instead of overwriting newer text, and the draft stays open.

### Fixed

- macOS app, Safari and the Linux desktop: videos embedded in a node's text
  (Node details, the Editor's Markdown view, comments) load and play; they
  stayed black before.
- The web app starts in Safari before 16.4, including macOS 10.15.
- Inbox: Propose again with a note no longer keeps the old suggestion
  without a word. It is no longer cut off after 30 seconds, the result
  appears in the Inbox when it is ready, and the card says why when the
  Assistant could not make a suggestion.

## [2.1.12] - 2026-12-01

### Added

- Desktop: a download manager. Downloads run in the app, continue when the
  page changes or the window is closed to the tray, and can be paused,
  resumed, cancelled and retried. The tray shows their progress, a
  notification reports each finished file, and the Downloads window opens,
  reveals and removes entries. Settings › Downloads sets the folder or asks
  each time.
- Remote access (Settings › Admin): a personal ARK can become a small
  server. Server mode creates an owner account, so you can add members and
  send invite links; the ARK window on this computer stays signed in. Remote
  access then opens it to the internet through a Cloudflare tunnel, either a
  temporary link or your own named tunnel, and every remote visitor signs
  in. Turning server mode off returns to local mode and keeps the accounts
  for next time. The desktop tray shows when remote access is on.
- Model accounts: more than one Codex or Claude Code account on one server.
  Admins add subscription accounts (signed in once in a terminal in the
  browser, or an existing signed-in folder) and API-key accounts (a server
  variable name and an optional relay base URL), with an optional proxy, and
  decide which members and projects may use each. The Run dialog has an
  Account field, projects can set a default, and a session that runs out of
  usage offers a fork with another account.
- Model accounts for every agent with credentials: Gemini CLI, Antigravity
  CLI, OpenCode, Cursor Agent and DeepSeek Harness join Codex and Claude
  Code. API-key accounts read their relay's model list, every account can
  name extra models, and the Run dialog's model list follows the chosen
  account. An account that the provider or a relay refuses says so on its
  row.
- Agent providers lists the login methods and accounts of each agent under
  its card, with the server's own setup first, who each one is signed in as,
  token use and the usage limits the CLIs report. Admins can make one of
  them the server-wide default for new sessions.
- Antigravity CLI (`agy`), Google's successor of Gemini CLI for personal
  accounts, as an agent: headless turns that continue the same conversation,
  read-only, plan and full-access modes, and its tools and token use in the
  thread.
- Terminal: the Editor's Terminal panel runs interactive shells, with tabs,
  colours, full-screen programs, tab completion, Ctrl+C, find and reconnect
  after a page reload. Terminals are off until an admin turns them on in
  Settings › Admin › Terminals; members can sign in to their own Linux
  account of the server, and no terminal runs as root.
- Codex sessions use the Codex app server (Codex 0.172 or newer): a message
  sent while a turn runs joins that turn, and Stop interrupts the turn
  without ending the session. Codex sub-agents and background commands
  appear in the session panel with their own conversations.
- Conversations with agents: Message agent opens the conversation in the
  Sessions sidebar, both for ARK sessions and for agents that work through
  the agent API, with sent, delivered, seen and replied marks. Agents'
  replies arrive in Needs you, and Execute › Runs lists the external agent
  conversations with the sessions. External agents appear from their first
  agent API call.
- Agents can start child sessions with their personal agent token; a child
  stays in the parent's project with at most the parent's access.
- Images: paste or drop images into comments, replies, review notes, Needs
  you answers and agent messages.
- Projects can be archived: read-only, hidden from the project picker by
  default, with sessions and schedules stopped and all data kept. Personal ›
  My projects lists your projects; Admin › Project storage lists every
  project with its folder.
- Links to this ARK server open inside the app: units at their heading,
  attachments in the viewer, project files in the Editor.
- Inbox: Propose again takes an optional note, and later suggestions follow
  it.
- Graph node menu: Open topic shows the node's topic, the topics that
  contain it and its research lines.
- Home: the prompt cards can run their prompt in an ARK session and say when
  each prompt is meant to run.
- Devices and sessions can be renamed from their right-click menu.
- Agents are named by person and session, with the session id beside the
  name, and node details show which agent sessions work on a node.
- Unit ids in text and Markdown links labelled with a unit id show as unit
  capsules.
- Linux desktop: Settings › Window › Copy diagnostics copies how the app
  renders (WebKitGTK release, acceleration mode, GPU, driver, frame times),
  without paths or tokens.

### Changed

- Linux desktop: Automatic acceleration uses the compatible mode only with
  NVIDIA drivers older than 555, and the compatible mode keeps graphs on the
  GPU. Graphs that ran several times slower than in Firefox in 2.1.11 are
  fast again, and a slow first measurement on a real GPU no longer switches
  the app to CPU rendering.
- Faster drawing in all browsers: the top bar, graph overlays, dialogs and
  menus no longer blur what is under them. The Map draws about four times
  faster while its layout runs.
- Editor: HTML pages and HTML attachments render in full; pages larger than
  1 MiB were cut off before.
- Codex sessions continue their own conversation, and messages queued during
  a turn start the next turn when it ends.
- Phones (web, Android Web mode, installed web app): the full Needs you, My
  Board, agent messages, review groups, search and the Inbox.
- Settings: the navigation and the content scroll separately, and scrollbars
  never cover rows or controls.
- Filters hide node types that have no nodes and list the most common types
  first.
- New units that agents create carry their research line, and agents finish
  within a turn what they start in it.
- The server's own device is labelled with its host name.
- Execute no longer has an InfoHub import button; Ideas › Import offers
  InfoHub.

### Fixed

- Starting a session with a double click starts one session, not two.
- Execute › Runs no longer keeps memory after you leave it.
- Videos in node details keep playing when the details refresh.
- Codex sessions no longer fail every command when a registered folder of
  the device is not writable.
- The Sessions composer lists the same agents as the Run dialog.
- Scrollbars no longer show above menus, popovers and dialogs on Windows and
  macOS.
- Ideas › Import: the source node card closes when it loses focus.
- A decision asked by an agent without context no longer shows "None".
- Agent providers: the Codex model list loads on first view.

## [2.1.11] - 2026-11-30

### Added

- Settings, redesigned: Personal, Project, Admin and This device, each with
  its categories, plus search across everything and a Common page. Every
  setting has one place, each page says where it applies, and only settings
  you may change are shown. Old links and remembered tabs open the new
  places.
- Account switching: the avatar menu lists the accounts signed in on this
  browser and switches with one click. Add account signs in another without
  signing out (up to five); Sign out of all accounts is there too.
- Run with agent: hand a task to one of your open sessions in the project
  (best match first), or start a new session, with or without choosing its
  settings.
- Inbox: cards show the confidence as a percent and what automatic filing
  will do with it; the threshold is a 40 to 100 % slider. The Assistant can
  also propose one of your sessions, or a new one, and accepting an item
  sends the filed node into that session.
- Desktop: page zoom with Ctrl/Cmd + = / - / 0 and Ctrl+wheel, remembered
  per window.
- Ctrl+wheel (or a trackpad pinch) over Markdown, the editor, node bodies
  and comment boxes scales their text (70 to 200 %); Ctrl+0 there resets it.
- Videos the app cannot decode show a note and "Open in system player"; on
  Linux the note names the packages to install. Video attachments show their
  first frame with a play mark.
- Ideas › Import: clicking a source node shows its details with Import this
  node / with child nodes. InfoHub is always offered as a source, and its
  dataset path is set in the Import view's filters.
- About: the current one-line description and the affiliation logos.

### Changed

- Linux desktop: Settings › Window › Hardware acceleration is Automatic
  (default), On or Off. Automatic uses a compatible mode with NVIDIA drivers
  and renders on the CPU in virtual machines or when only software OpenGL is
  available. If the window stops drawing, the app restarts once on the CPU
  and tells you. The 2.1.10 "turn off" switch carries over as Off.
- Linux desktop: the .deb recommends the GStreamer decoders that H.264
  videos need, so they play after a normal install.
- Graphs: the Force graph draws faster on CPU-rendered canvases (Linux
  desktop, HiDPI screens).
- Scheduled tasks run with the project's Assistant key and model instead of
  the personal key of whoever saved them last. Without a project key they
  wait, and Settings links to the place to set it.
- Every feature is always shown: the "Show advanced features" switch is
  gone. Message agent (experimental) is on by default and can still be
  turned off.
- Editor preferences, the Message agent switch and the Home filter follow
  your account across browsers; the Home filter is one setting for all
  projects.
- Search: a hit in a comment or a node's body opens the details at that
  comment or paragraph.

### Removed

- The legacy server token endpoint (`GET /api/agent/token`) and its Settings
  panel. Agents use personal agent tokens.

### Fixed

- Review: media submitted with a node's first review round is marked new.
- Home: Continue on a finished session clears its answer box.
- Topics: "No topics yet" shows only when there are none.
- Agent rules panel: no stray "null".

## [2.1.10] - 2026-11-29

### Added

- Home is the message center: everything that waits for you in the project,
  by research line or by kind. Decisions are decided in the row; reviews
  show the review note with Accept / Send back; unread replies and
  @mentions, units assigned to you, and agent sessions that finished,
  failed, wait for approval or ask you something each get an answer box in
  place. j / k, Enter and Ctrl+Enter move and act. The project summary,
  agents and hosts, GPU, deadlines and activity sit beside it.
- My Board (top bar and project picker): the same panel for every project
  with something for you, one section per project, without switching
  projects. Projects and research lines fold, remembered per person.
- Research › Review uses the same panel and adds checkboxes, select all and
  a bulk bar: Accept, Send back and Comment for decisions and reviews, Mark
  read and Clear for replies, mentions and assignments. Review › History
  also lists the replies, mentions and assignments you dealt with. Needs you
  has "Mark all read".
- Comments: bodies render as Markdown (links, code, math, diagrams, [[UID]]
  references), long ones start folded, and every comment has Reply. A reply
  to a person's comment waits for them in Needs you.
- @mentions: "@username" in a comment notifies that project member. Comment,
  reply and note boxes have an @ picker for the project's members.
- Agent sessions that end with a question for you show as "waiting on you"
  (amber), with the questions, or the decisions the agent filed, on Home,
  the boards and in phone notifications. Agents file open questions as
  decisions with options in one call (`POST /api/agent/v1/ask`).
- Drafts: reply, comment, review and session boxes keep their text until it
  is sent (per project, for up to two weeks).
- Inbox: items pushed from other tools and scripts land in your personal
  Inbox, outside any project. The Assistant proposes a project, parent, line
  and agent for each; you accept, edit or reject, and sure proposals are
  filed automatically (threshold adjustable, or off). Push tokens are
  created in Settings › Agent access and can only create Inbox items. See
  docs/agents/inbox.md.
- Setup check: Home › Connect your agent offers an "ARK & dependency config"
  prompt. An external coding agent checks this machine (agent CLIs and their
  sign-in, git, node, ssh, rg, ffmpeg, network and proxy, updates, the
  Assistant key), fixes what it can and lists what is still not ready.
  Settings › Overview shows the same checks with hints. Local users and
  organization admins see it, and only when something needs attention.
- Desktop: "Update and restart" shows a progress bar with size, percent and
  speed, then "Installing…", or the error with Retry.
- Graphs: an Activity mode for the Force graph (2D and 3D, also on topic
  pages) fades nodes by their recent activity, with source, minimum opacity,
  decay and a 1 to 30 day window. The filter panel's Time › Activity hides
  nodes below an activity threshold.
- Topics: Ctrl/Cmd+click or Shift+click several research lines for one
  combined view (long press on a touch screen); the address keeps the
  selection.
- Topics side bar: every line row shows its status and last activity.
  Right-click a line to copy its name or tag, rename or move it, open it or
  add it to the combined view.
- Dark mode: softer graph, type, status and accent colours that keep a
  readable contrast (Settings › Appearance › Softer colours in dark mode, on
  by default).

### Changed

- Execute: the Board tab is now Tasks. Task columns wrap with the page
  instead of scrolling sideways, and the overall board folds projects and
  lines like Needs you.
- Sessions: starting, continuing or sending input to a session needs write
  access to the project; viewers keep the read-only views. A session's read
  token ends with the session.
- Sessions with sign-in: each member's sessions run under their own Linux
  account. When that account cannot be used, the launch is refused instead
  of running under the server's account. Settings › Admin can turn
  per-member accounts off.
- Research lines: a parent line's status and last activity include its
  sub-lines; it is done only when nothing below it is open.
- Home, the boards and Review grow with the page instead of scrolling inside
  it; long lists fold behind "Show more". The page has no scrollbar at the
  window's right edge.
- Linux desktop: windows ask WebKitGTK for hardware acceleration (GPU
  rendering, WebGL, 2D canvas). On GPUs that show blank windows, Settings ›
  Window › Turn off hardware acceleration, or `ARK_WEBKIT_SOFTWARE=1`,
  renders on the CPU.
- Graphs: the Force layout settles in the same time when frames are slow
  (CPU rendering, HiDPI screens).
- Project menu: the open project is the highlighted card instead of a
  separate Current row. The top bar's refresh sits left of the inbox.

### Fixed

- Desktop on Ubuntu: "Back to this computer" and the restart after an update
  no longer stop at the "belongs to the desktop app" page.
- Reply notices: one line each and only unread ones. Open scrolls to the
  reply and keeps it in view while the details panel finishes loading;
  "Review this" anchors and review group links do the same.
- A reply still reaches you when its author resolves your comment in the
  same step.
- Read @mentions no longer come back as unread.
- Replying to a running session from Home works and keeps the session's
  access.
- Adding a comment in the details panel no longer redraws the page under it.
  Accept, Send back and Mark decided clear the comment draft, and a sent
  answer empties every copy of its box.
- Inline math follows Pandoc's dollar rule, so prices stay text.
- Sign-in page: no module error in the browser console.
- Topics page: "Topic list" opens the side bar list.
- Lines: a plain click after picking several lines clears the selection.
- Note boxes on Home and the boards fit their text: they no longer grow on
  focus or show a resize handle.

## [2.1.9] - 2026-11-27

### Added

- Sessions: Gemini CLI as a session agent next to Claude Code and Codex.
  ARK runs it headless with its stream-json events, so the chat shows its
  messages, tool calls with their results, warnings, errors and token usage.
  Every later message continues the same Gemini conversation (`--resume`);
  the model list comes from `gemini --list-models`; read-only, plan and full
  access map to Gemini's approval modes; pasted images reach Gemini as
  `@path` references; a failed turn reports Gemini's own error. On Windows
  ARK starts the npm-installed `gemini` with Node, so messages with line
  breaks or quotes arrive unchanged.
- Graphs: a Timeline graph layout (Map, topics). Node cards run left to
  right in time order (start date, else created, else updated), one lane per
  research line (`branch:` tags; sub-lines under their parent, untagged work
  in its own lane). *depends on* and *derived from* links keep a node right
  of its inputs, so the lane changes show where lines meet. Dates mark the
  columns where the day changes. The layout is always automatic and leaves
  the node graph's arrangement alone.
- Agents and Hosts cards on Home and the Board: right-click a row for
  "Message this agent" or "Message agents on this host" (turn on
  Settings › Advanced › "Experimental: message agents").
- Decision nodes: "Mark decided" next to Add comment records the text
  above it as the decision and closes the node.
- Graphs: a node's popover can open full screen.

### Changed

- Graphs: the 3D button shows only with the Force layout. Picking another
  layout leaves 3D; Force brings it back when it was the last choice.
- GPU tab: Refresh is faster. The two queries to a server run side by side,
  overlapping refreshes share one run, and on Linux and macOS the SSH
  connection is reused.
- Research › Topics: a research line always opens its own view with every
  node of the line, apart from topics; a topic linked to the line shows as a
  chip that opens it. All topics and lines use one graph layout.
- Mermaid diagrams load faster: the library is cached, loaded only when a
  page has a diagram, and draws the visible diagrams first. Click a diagram
  to zoom.
- Filters: the selected tag chips sit at the bottom of the filter panel.

### Removed

- Graphs: the Tree layout. Pages and topics that remembered it open in Force.

### Fixed

- Graphs: changing a filter keeps the view on the nodes that remain
  instead of leaving the screen empty.
- A topic's Time filter spans the times of its own members, also those
  without planned dates.
- Review groups: a heading link in the group's note opens that heading in
  the member it names.

## [2.1.8] - 2026-11-27

### Added

- Desktop app: a Proxy setting in the app's settings window: follow the
  system (the default), no proxy, or your own http, https or socks5 proxy
  with a list of addresses to reach directly. It applies to the app window,
  updates and the app's own connections; the app offers to restart when the
  window needs it. Local addresses (localhost, 127.0.0.1, ::1) always
  connect directly.
- About in the web app, the desktop app and the Android app links to the
  official website.

### Changed

- Research › Topics: the topic explorer (Topics, Lines, Outline) is a view of
  its own in the left sidebar with a button in the activity bar; move or
  hide it like the other views. The graph gets the full width.
- Android app: the update page always says that updates come from the
  GitHub release, and no longer shows the paired server's address. Phones
  with 2.1.2 to 2.1.7 update in the app.

### Fixed

- Desktop app with a proxy on (seen on Linux): the window could open on the
  phone pairing page or on "This ARK server belongs to the ARK Studio desktop
  app", because the window's requests to its own local server went through
  the proxy and looked non-local. The app now lets localhost, 127.0.0.1 and
  ::1 bypass the proxy (added to `no_proxy`; remote servers still use the
  proxy), and the local server treats any request carrying the window's
  desktop cookie as the app itself. Until the new desktop build is
  installed, add `localhost,127.0.0.1,::1` to `no_proxy` or to the proxy's
  ignored hosts.
- Requests refused for where they come from (through a proxy, or a desktop
  browser on another computer) now see "This address is outside the service
  range" with a hint about proxies, instead of the phone pairing page; the
  pairing page is kept for phones (through the tunnel, or a phone browser on
  a server phones can reach), and the "Open in browser" page for a browser on
  the same computer without the app. `GET /api/mobile/session` reports
  `reason: "not_local"` for these.
- The pairing page in a wide window (desktop browser, desktop app) styles
  the whole card: the logo, the eyebrow and the fact chips no longer stack
  on lines of their own.
- Review notes: a link to a heading still opens the right place after the
  heading was renamed.
- Sessions sidebar: clicking an image you sent opens the preview instead of
  a new page.

## [2.1.7] - 2026-11-26

### Added

- Sessions show how their main conversation's last turn ended: a pulsing
  blue dot while it works, green when it finished and waits for your reply,
  red when it stopped with an error (API error, usage limit, crash), grey
  when it was stopped or closed. Sessions that stopped since you last opened
  them are marked in the list and counted on Execute and Runs (orange, red
  while one failed); opening the session clears it on every device. A stop
  also notifies you: a toast in ARK, a system notification from the desktop
  app or the browser when the page is in the background, and the Android app
  ("WM-HOI 已完成一轮，等待你回复", "SandBox 出错停止：…"). Settings ›
  Personal › Session alerts has a switch for finished turns and one for
  errors (both on). `GET`/`POST /api/agent-sessions/notices`; session
  payloads carry `turn_end`.
- Needs you: review items assigned to someone else count as seen for you
  (grey, no dot, not in "N new" or the project picker's count) unless you
  turn on Settings › Personal › Display › "Highlight others' reviews"
  (prefs.highlight_others_reviews, stored on your account).
- Needs you and Review: a small orange dot marks a card not opened in Node
  details yet (a review group while any member is not), and the right-click
  or long-press menu offers "Mark as unread" / "Mark as read" (stored per
  person on the server). Rows put the owner at the far right; line chips
  are small grey metadata.
- Needs you counts are orange while an item has not been opened in Node
  details yet and grey once every item was ("3 · 1 new" when some are):
  the line groups on Home and in Research › Review, the Needs you and
  Review counts and the Home tab badge. Only opening an item in Node
  details counts as seen; a new review round makes it new again. The
  project picker's "new" badge counts the same way. `GET /api/needs/new`;
  `POST /api/needs/seen` takes `opened` and answers `new_keys`.
- The line tree of Needs you and Research › Review folds like the Editor
  outline: Expand all / Collapse all / L1-L3 above the list, the Editor's
  fold keys (Ctrl+K Ctrl+0, Ctrl+K Ctrl+J, Ctrl+K Ctrl+1-7, Ctrl+Shift+[ / ])
  while the list has focus, ← / → on a group head; also in the command
  palette and the shortcut reference. Folds are remembered per person and
  project.
- Scheduled Assistant tasks (Settings › Scheduled tasks): a fixed prompt the
  built-in Assistant runs daily, weekly or every few hours as the admin who
  saved it, in suggest mode (the default: nothing changes, the suggestions
  become one node to review) or apply mode. Templates: maintain line tags,
  tidy orphan nodes, stalled lines summary. Each run is logged with its
  summary, the nodes it touched and its transcript; failures show in
  Settings and in Needs you; a run stops at its model-call, change and
  token limits; a task never runs twice at once, and runs missed while the
  server was down run once. `GET/POST /api/project/schedules`,
  `GET/POST /api/agent/v1/schedules`.
- Line names are paths (`branch:hoi/pilot/stairs`): Needs you on Home and
  Research › Review groups lines as a foldable tree whose parents roll up
  counts, last activity and the stalled status; the line filter and the
  Topics "Lines" section are trees; a line's topic shows the lines below it
  (or "This line only"); "Rename / move" rewrites a line and the lines
  below it with a preview and Undo (`POST /api/project/branches/rename`).
  Research › Review shares Home's by-line layout and switch.
- Settings › Lines: the line tag prefix and "Suggest line tags", a list of
  proposed tags to apply row by row or all at once. Needs you's "No line"
  group and the Topics "Lines" section link to it. A topic that carries
  exactly one line tag is that line's topic.
- Lines of work: a line is the tag `branch:<name>` (the namespace is the
  project setting `branches.prefix`). Home's Needs you is grouped by line
  (stalled lines first, "No line" last; a switch goes back to one list and
  is remembered per person and project), with a line filter, a "Stalled"
  badge for a line whose waiting items saw no activity for three days, and
  a link to the line's topic. Every line is a topic: a topic whose rule is
  the line's tag shows it; otherwise Topics lists an automatic topic page
  under "Lines", which "Pin as topic" stores. On a line's topic, adding and
  removing nodes edits their tag. `GET /api/project/branches`,
  `GET /api/agent/v1/branches`, `GET /api/project/branch-topic` and
  `GET /api/project/branches/suggest` (line tags proposed from part_of
  links, nothing written). Rule C2 tells agents to carry the parent's line
  tags over and to start or remove a line only when asked.
- A server's Home in ARK Studio 2.1.1 or older (apps that look for updates
  only at start) says when the server runs a newer release and how to
  update the app, with a link to that release on GitHub.
- Phones: one phone is one device. The app sends a stable device ID when it
  signs in, so signing in again after an update no longer adds another device;
  Settings › Mobile merges a phone's earlier sign-ins and lists stale devices.
- Graph: an optional 3D view (the 3D button in the graph toolbar on the Map,
  topic graphs and Ideas), and an optional "cluster by type" force that
  groups nodes of the same type.
- Editor: an Outline of Markdown headings and code symbols, a Timeline, the
  Explorer follows the open file, folding, find and replace, and an HTML
  preview.
- GPU tab: "Occupied only" shows just the servers this project is using.

### Changed

- Research › Topics: the strip of topic cards is gone and the page head is
  one slim row. A Topics view in the workbench (left sidebar by default,
  its own activity-bar button) holds Topics (nested by part_of), Lines
  (branch: paths as a tree, with counts) and the open topic's Outline with
  the topic as level 0 (click selects the node in the graph, drag to
  arrange, folding with the Ctrl+K chords); without the workbench sidebars
  it is a drawer on the topic page. The topic's head shows its body only
  when it is short plain text that fits in two lines; the whole body is
  level 0 of Document. The Canvas view is gone:
  a topic opens in the Graph, Force layout by default; a layout picked in
  the graph toolbar (Node keeps the saved positions) is remembered per
  topic. The former Outline view is now Document.
- The Android APK always comes from the GitHub release: the server no
  longer serves a copy from `ARK_DOWNLOAD_DIR` (removed) or `dist/`.
  `/download/android-apps.json` reports `source: "github"` with the asset's
  URL, size, SHA-256 and the version code and name read from it, and the old
  `/download/*.apk` paths redirect to the asset.
- Agents ARK launches are told the exact folder for their work on this
  device: the folder of the task it belongs to, or, for an idea, question,
  claim or result with no task above it, that node's own folder. The Start
  section and ARK-TASK.md name the starting node's folder (created at
  launch) and how to get the folder of any other node the session moves on
  to; `ark-server agent folder <UID>` prints it. Agents may keep their own
  scratch in the session workspace.
- `GET /api/agent/v1/setup/paths` lists every place registered for the
  device (`writable`) and, for a unit (`?unit=`, which also creates the
  folder) or the calling session, the exact folder (`task_folder.path`).
- Codex sessions with write access can write to the registered task space,
  repositories and storage of the device; everything else stays read-only.
- Without a task space, agents ask for one before writing any file; a task
  space in the OS temp dir or a session workspace is refused.
- After each turn, a session shows a warning listing files the agent made
  outside the registered places, and results recorded in ARK that still
  sit in the session workspace. Scratch is not reported; nothing is deleted.
- The core rules (C10, P4, self-check) say files go only in registered
  places and task-related files go in the folder of the task (or node) they
  belong to.
- Messages to an agent session have no practical length limit any more:
  prompts, Start sections, send-back comments, attached units and snippets,
  steer and follow-up messages arrive whole (up to 1,000,000 characters;
  longer text is refused with a clear error instead of being cut). Long
  prompts reach Codex and Claude Code through stdin and other agents through
  a file in the session workspace, so they also work on Windows.
- The command palette opens with Ctrl+P (Ctrl+K starts the folding
  shortcuts). In the Chinese interface, lines of work are called 研究线.
- Your comments, Accept, Send back and decisions wake only the agents that
  wrote or last edited the node, not every session of the project.
- Desktop app: every download asks where to save it and shows its progress.
- Desktop app: the SSH entry it writes to `~/.ssh/config` is named after the
  address, and key login always goes through that entry, so keys with a
  non-default name work in VS Code and the terminal.
- Desktop and Android updates come only from the GitHub release. Phones
  with 2.1.2 to 2.1.6 update in the app.

### Fixed

- Phones: notifications (toasts) sit between the screen edges above the tab
  bar and wrap long text; half of each one used to be off the left edge.
- Paired phones: Settings no longer asks the server for things only a
  computer may manage (providers, personal settings, agent tokens, members,
  storage, …), so opening it shows no "not available to a paired device"
  errors; those sections say "Manage this on a computer." instead.
- Phones: in a session conversation, a tool row with a long summary
  ("Edited 2 files, ran a command, searched once, read 2 files", a
  sub-agent's task) no longer runs past the right edge of the screen; it
  wraps, and its arrow and open button stay visible. Your messages keep a
  margin on the left again.
- A click right after a page loads is no longer ignored.

## [2.1.6] - 2026-11-24

### Added

- Sessions started by ARK are woken when their GPU jobs finish, fail, time
  out or are cancelled, and when their background tasks end, so an agent
  goes on with its work without anyone nudging it.
- Board and Home show the agents and hosts actually at work: your running
  sessions with their state, model and task, agents that wrote to the
  project in the last day, and the devices and GPU servers that are set up.
- Run an agent: "Start with" picks the session's first step from the prompt
  library (set up this device, continue a task, plan an idea, and your own
  prompts) or leaves it free. ARK suggests one: setup when the device is not
  set up yet, continue when a task is open. The message box hint follows
  the choice.
- Standby servers: a second server can run read-only beside the main one,
  kept in sync every few minutes. Its pages show a banner with the last sync
  time; hide it for the session and a Read-only chip stays in the top bar.
- Resources: each machine's SSH address is stored once and reused by the
  device dialog, the GPU tab and the Resources graph. The device dialog is
  filled in from what ARK already knows, and Open in VS Code, Cursor or a
  terminal works right after setup. The desktop app's Open in terminal
  opens a local terminal in the folder.
- Filters: a Min. links slider after Time shows only nodes with at least N
  links (incoming and outgoing, counted over the whole project graph; on a
  topic page, over the topic's links). It works on the Map, Ideas and topic
  pages, shows a "Links ≥ N" chip and is remembered per tab.
- The PredActor example project links its code repository
  (https://github.com/MasterYip/PredActor) in its description and in the
  story "PredActor — the paper as a graph". Example projects created
  before 2.1.6 keep their description.

### Changed

- Agents put work up for review only with a review note that says what to
  look at; a hand-off without one is refused with an example of what to
  send.
- Agents keep files outside the repository in this device's task space and
  ask you to choose one when there is none, instead of inventing folders.
  Paths written in ARK are absolute and name the device they are on.
- Sessions started by ARK use their own token, and the agents panel lists
  each agent once.
- Android app: phones with 2.1.2 to 2.1.5 update in the app.

### Fixed

- One phone no longer shows as several devices. The Android app (from
  2.1.7) and the web app send a hashed device id with sign-in and every
  request; a new sign-in from the same phone replaces its earlier one (the
  old token is revoked once the new one is used), and the app's native and
  web modes count as one device. Settings › Mobile and the resources graph
  offer "Merge into one device" for a person's phones of one type (preview
  first, the most recently used sign-in stays), and Settings lists devices
  unused for 30 days with a one-click removal. Older apps keep working
  without the merge-on-sign-in.
- Open in VS Code no longer uses an SSH alias that was never written to
  `~/.ssh/config`; it uses the machine's own alias or writes it first.
- Links typed in Chinese text end where the Chinese text or full-width
  punctuation begins.
- Filters: clicking a tag or removing an active chip no longer scrolls the
  filter panel back to the top, and tag groups you opened stay open.
- The mouse wheel scrolls pages again in the Linux desktop app and in
  Safari.


## [2.1.5] - 2026-11-23

### Added

- Settings → Mobile on the desktop app (or any local `ark-server`) can let
  phones connect through a free Cloudflare quick tunnel, or your own named
  tunnel, without a public address and without an ARK relay. A new phone is
  confirmed on the computer with a 6-digit code. When the quick tunnel's
  address changes, phones re-link with a QR code or a short code and keep
  their access. The address may be slow or unreachable on some networks.
- GPU tab and Resources: Open in VS Code and Open SSH terminal sign in with
  your key or password. ARK uses a matching Host entry in `~/.ssh/config`,
  or offers to add one (key login or password login; ARK never stores the
  password). The SSH button works on Windows too.

### Changed

- Android app: phones with 2.1.2, 2.1.3 or 2.1.4 update in the app.
- Run an agent in ARK: the dialog shows platform, model, reasoning effort,
  access (read only or full access), task and an optional first message;
  title, worktree, working subfolder and agent setup are under Advanced.
  Reasoning effort works for Claude Code and Codex, with the provider's
  default named ("Default (High)"); the model list names the configured
  default. The task is filled in from the open node, the title from the task,
  and the last platform, model, effort, access and worktree are remembered
  per person and project, also for "Run with agent". "Agent setup" lists
  Claude Code agents and Codex profiles instead of a free-text field.
- Codex sessions read Codex's event stream: messages, commands with their
  output, file changes and plans show as in Claude Code sessions, without
  Codex's log lines, escape codes or repeated answers.
- Phones in Web mode, the default, list and switch between all projects
  your account can open. Settings > Mobile on a phone shows the app
  downloads instead of the pairing settings.

### Fixed

- Import, split and merge plans that include decision nodes can be applied
  again; before, the plan's own approval decision took one of the new IDs
  and the plan was always refused as out of date. New IDs are assigned when
  a plan is applied, so work in either project while a plan waits no longer
  makes it out of date. A plan goes out of date only when the nodes it
  covers, their links, attachments or comments change; the plan view then
  lists what changed and offers "Refresh plan", which keeps the approval
  request.
- Links to a split, merge or import plan in a decision node open the plan
  view instead of an error page.
- Agents on the same address are no longer locked out because another agent
  keeps using a revoked token: a valid token is never rate-limited.
- Codex sessions on Windows are woken by the ARK watcher again. When a
  wake-up cannot be given, the watcher says why. Sessions started by ARK
  are woken for reviews whatever the old "Nudge idle sessions" setting
  was; the setting is gone.

## [2.1.4] - 2026-11-23

### Changed

- Pairing a phone signs it in as you, not into one project: a paired phone
  (QR code or password) switches between all projects you can open, in Web
  mode and in Native mode, with your role in each. Settings → Mobile lists
  your paired devices on every project with their current project and last
  use, and sets each to full access or read-only, or revokes it. Phones paired
  earlier switch projects too.
- Android app: in Web mode the status and navigation bars follow the site's
  light or dark theme. Back twice at the site's root returns to the server
  list without signing out. The server list shows each server's address and
  signed-in account with Open and Refresh, and holds the app settings (open
  with Web or Native, language, notifications, updates and version).
  Phones with 2.1.2 or 2.1.3 update in the app.
- Assistant: it works on the open project by default and can also read
  your other projects, with your access in each. It changes another project
  only when you ask and your access there is write or admin. A node from
  another project shows the project's name and opens it when clicked.

## [2.1.3] - 2026-11-23

### Added

- Android app: one app with two modes. Web mode, the default, opens the
  full ARK workspace full screen; Native mode opens the Android screens and
  reaches the rest through the Web button. Switch modes in the app's
  settings. Phones with 2.1.2 update in the app; phones with 2.1.1 or
  earlier uninstall once and install 2.1.3.
- Needs you: when someone assigns nodes to you, they appear under
  "Assigned to me", the project selector shows them, and the Android app
  sends a notification. Several nodes assigned at once arrive as one notice.

### Changed

- Personal agent tokens have no count limit any more: create as many as you
  need in Settings > Personal > Agent access, and Copy prompt no longer stops
  at 10 active tokens. The token list shows how many are active.
- Agents lay out a planned idea as a small tree of nodes: the question, the
  plan task, one to three claims and the tasks that test each claim. The
  starter prompts' "Plan this idea" option and core rule G1 describe it, and
  the agent checks the tree before it hands the plan over.

### Fixed

- Sessions started by ARK get "ARK UPDATE" messages again after you accept,
  send back or comment on a review, also while their background tasks or
  sub-agents run, and no update is lost when the server restarts.

## [2.1.2] - 2026-11-22

### Added

- Split and merge projects: move weakly linked branches into a new project,
  or merge a whole project into another. ARK suggests what to split, an
  agent proposes the plan as a decision in Needs you, and nothing moves until
  a person approves it. Moves can be undone for 30 days; node details show
  where a node came from and links to other projects.
- Agents can copy nodes from another project into this one with an import
  plan that a person approves first (`/api/agent/v1/import-ark`); the agent
  guide "Project content" explains inspecting, planning, applying and
  reporting.
- Home prompt library: More prompts opens built-in prompts (organize
  project content, sort the review backlog, continue a task, plan an idea,
  status check, resume interrupted work, set up this device) in English and
  Chinese. Pin the ones you use to Home, reorder them, and write your own
  personal or project prompts with `{project}`, `{unit}` and `{user}`;
  export and import them as JSON. Agents can save a prompt for you.
- Node markers: choosing a marker a node already has removes it; stars,
  flags, priority and progress allow one marker each per node. Settings >
  Appearance > Node markers edits the project's marker groups; the graph
  menu has Remove marker and Clear markers.
- Android app: About and updates with a daily check. The app downloads the
  update from your ARK server when the server has the APK, else from GitHub,
  and checks the download's SHA-256 and signing key before installing. From
  2.1.2 on, releases are signed with one fixed key, so each one installs over
  the last. An APK from 2.1.1 or earlier has a different key: uninstall it
  once, then install 2.1.2.
- Android app: system notifications for new reviews (a review already opened
  in the browser does not notify), decisions, approval requests and session
  errors across the account's projects, grouped per project, with quiet hours
  and per-project mute (no push service: checked every 15 minutes and when the
  app opens).
- Runs on phones: full-screen conversation with one compact header, tabs, a
  composer that stays above the keyboard, the session list and session
  properties as bottom sheets, long press for menus and larger touch targets.
- Agent sessions keep running when the Linux server restarts or is updated;
  the server reconnects to them when it starts again.
- Runs: the page is the conversation, with tabs for sub-agents and forks.
  Fork in new tab continues a session in a separate conversation (Claude
  Code and Codex fork natively).
- Locate in map in every node menu (Alt+M): opens the Map, shows the node
  even when filters hide it, centers it and opens it in Details. Filter chips
  have Only this, Select all and Invert (right click or long press;
  Alt+click is Only this).
- Resources: open a location in VS Code or Cursor (local folders and Remote
  SSH), open an SSH terminal (desktop app), or copy the SSH command or path.
- Desktop app: downloads such as "Download project ZIP" are saved to
  Downloads and shown in the app window, with Show in folder.
- Sessions: a session whose sub-agents or background tasks still run shows
  Running with the reason ("Running · 2 sub-agents").
- One delivery, one review (project preference, on by default): when an
  agent puts several nodes up for review at once, they arrive as one review
  group with a note that says what to look at.
- Desktop app: Settings > App inside ARK lists the app's own settings
  (version and updates, saved servers, start-up, window, data) next to the
  server's settings; the Settings header says whose settings you are looking
  at. The app's settings window links back to the server's Settings.
- Desktop app: when a newer version is found, a system notification (once
  per version) and a notice with Update / Later on every page in the app
  window, local or remote. The app checks at start and every 12 hours while
  it runs (can be turned off).
- Desktop app: after an update, the local Home and Settings > About show
  "ARK Studio was updated to ..." with the main changes of the release.
- Servers: after an upgrade, each person sees "This server was updated to
  ..." once on Home.
- Switching projects keeps each project's page: back in a project you get
  the page you left with its view, the node open in Details and its scroll
  position, the graph's zoom, position and layout, the selected run and its
  list filters, and the session open in the Sessions view. A project you
  open for the first time starts at Home. After the page hung, ARK still
  starts at Home and forgets that project's page.
- Project picker: each project shows how many items in Needs you are new
  for you since you last looked ("3 new") and how many there are in all;
  the project selector shows a dot when another project has new ones.
  Opening Needs you or an item marks it seen, on every device.

### Changed

- Servers: `ARK_DOWNLOAD_DIR` names a folder with the Android app's APK;
  phones then download the app and its updates from the server instead of
  GitHub, which some networks cannot reach.
- Home: Copy prompt reuses one personal token per project instead of creating
  a new one on every copy, so copies no longer run into the 10-token limit.
  The dialog has a New token button (revokes the previous one) and, at the
  limit, offers to revoke the project's older prompt tokens. Settings >
  Personal > Agent access can revoke old starter-prompt tokens at once.

- Settings > About is a top-level page next to the overview (it was under
  Personal; old links still open it). It shows the version, and in the
  desktop app the install type, the last update check, "Check for updates",
  "Update and restart" (or "Download" for the portable build) and the
  start-up check switch. On a server it shows the server's version.
- The Settings overview starts with an "About ARK Studio" card: version and
  update state at a glance.
- The activity bar has an About button above Settings; a dot marks a newer
  version of the desktop app.

### Fixed

- Settings no longer repaints every few seconds on a public server, and a
  change made elsewhere refreshes Settings only when the data it shows
  changed, never over unsaved edits. The status bar says "Syncing" only
  for requests that take longer than a moment.
- Search palette: clicking a result opens it again (hovering no longer
  replaced the row under the pointer).
- Settings: unticking "enabled" for a project coding agent stays unticked
  after Save.
- Needs you no longer lists closed decisions (done, abandoned or archived).
- Phones: the session list and session details sheets on Runs respond to
  taps again.
- Node details opens in Read at every start; only the Read/Edit buttons
  change what it remembers.
- Queued messages leave the queued-turns list once delivered; a failed one
  can be retried or removed.
- Graph checks find tasks without a parent and can attach them.
- Android app updates work on servers that cannot reach GitHub's download
  host: the checksum comes from the release itself.

### Removed

- The WebView Android app (ARK Studio Web, `com.masteryip.arkstudio.web`) is
  no longer built or attached to releases; the Android app is ARK Studio
  (`com.masteryip.arkstudio`). `/download/ARK-Studio-webapp.apk` now downloads
  ARK Studio.

## [2.1.1] - 2026-11-21

### Added

- Settings > Admin > Project storage location: shows the folder where new
  projects are created, its free space and the folders that hold projects,
  and lets you choose another folder (folder picker in the desktop app).
  Existing projects are never moved or deleted. Local mode and organization
  admins only.
- Needs you on phones and in the Android app follows the review flow:
  review and decision cards with the "Review this" note and its anchors,
  rounds, changes since the last review and Accept / Send back. The Android
  app's Home shows these cards instead of the old "Needs attention" list.

### Changed

- ARK watcher: `ark-server agent watch` is the preferred watcher. The
  PowerShell and shell scripts are saved as files and run, no longer piped
  into a shell, which some antivirus programs flagged.

### Fixed

- Desktop app: the local server accepts personal agent tokens again.
  Tokens created in Settings > Agent tokens or by "Copy prompt", and the
  token of each session ARK starts when sign-in is enabled, were refused
  with "This ARK server belongs to the ARK Studio desktop app". Revoked,
  expired and unknown tokens are still refused, and read-only tokens stay
  read-only.
- Desktop app: connecting to a server no longer reports "not responding"
  for a server that is reachable, and when a connection does fail it says
  why. The check follows the current proxy settings.
- Sessions started by ARK are woken by ARK when there is news, so they no
  longer also run their own ARK watcher.
- The top bar stays in place when the page is pulled past its top with a
  trackpad, precision wheel or touch.

## [2.1.0] - 2026-11-20

### Desktop app

- One default page: ARK Studio starts the local server and opens the local
  Home. Saved servers open in the same window; local and remote projects are
  reached through the project switcher. Desktop links list and create
  projects on linked servers.
- Updates: Settings > About checks for updates (at most once a day at start,
  or on demand) and installers update themselves. When a newer version is
  found, the local Home shows "ARK Studio x.y.z is available" with Update
  and Later. The updater asks the latest release first and then a fixed
  `updater` release, which keeps a copy of the newest `latest.json`.
- Installing over an existing copy, updating and reinstalling keep projects,
  settings, page preferences (theme, language) and shortcuts; uninstalling
  keeps the data folder.
- Windows: the tray menu is a small ARK-styled window (version, local server
  state, keyboard navigation); the top bar's buttons keep clear of the window
  controls at every scale and width.
- External links open in the system browser; "Link this desktop" shows its
  progress and times out after 15 seconds instead of hanging.
- Closing the window keeps ARK Studio in the tray by default.

### Projects and nodes

- Recycle bin (Settings > Project > Recycle bin): restore, delete
  permanently or empty. Deleting a node is called Delete / Move to recycle
  bin everywhere.
- Multi-selection: group siblings under a new parent (Ctrl+Enter) and edit
  their shared attributes at once in the inspector.
- Map: Delete / Backspace remove the selected link; links have a context
  menu.
- Ideas: import from InfoHub or from another ARK project.
- Project picker: cards with personal order, pinning and hiding; creator and
  latest writer; a "Created by me" filter. Project invite links let admins
  bring new people in.
- Filters: only Type chips carry colour dots.
- Image previews: right-click to copy the image, copy its link or open it.

### Review

- Review requests: a review note with anchors to the exact places, review
  rounds with the changes since the last review, and review groups for a
  delivery of several nodes.
- Node details: Accept, Send back and Add comment on one row for nodes in
  review; the review note at the top.
- Needs you and Research > Review: accept several at once with a shared note
  and Undo.

### Home

- Faster on large projects; "Home shows" limits Home to the newest nodes per
  person and project.
- KPI tiles, a 14-day card, Connect your agent, a getting-started checklist,
  a first-run welcome and an interactive guide.
- After a page hang, reloading starts at Home.

### Agents and sessions

- Agent presence: the graphs show which agent works on which node;
  sub-agents are shown separately.
- Sessions sidebar: tabs, Send now, images, rename, start without a prompt,
  sub-agents and background tasks apart, long-lived Claude Code sessions;
  long sessions no longer freeze the page.
- Agent rules in Settings (catalog, composer, `GET /api/agent/v1/rules`),
  setup per person and per device, and core rules in the starter prompts.
- The watcher wakes idle agents (Claude Code and Codex) when people reply;
  ARK-launched sessions get `ARK_URL`, `ARK_PROJECT` and `ARK_TOKEN`.
- Agent API: list, delete and retype links.
- Run panel: lists the models from the configuration and detects how Claude
  Code is signed in.

### Resources

- The folder size of each resource location, per device.

### Android

- Both apps follow the system language (English or Chinese).

### Interface

- Top bar: one control style for search, sync, Assistant, layout, theme and
  language; Sync now reloads the project data. Pull to sync on phones.
- Workbench views can be dragged; the layout follows the account. View
  plugins.
- Settings opens on an overview and shows each setting's scope.
- Graph walkthroughs for Force, Mind and Node graph; node size follows the
  number of links; full screen for the Map.

### Changed

- Documentation is grouped into `docs/guide/`, `docs/operations/`,
  `docs/agents/` and `docs/development/`.
- Scripts are grouped into `scripts/bench/`, `scripts/release/`,
  `scripts/agents/` and `scripts/dev/`.
- Tests are grouped into `tests/python/<area>/`, `tests/js/` and
  `tests/browser/`; the test commands are unchanged.
- Example host names in the demo project, docs and GPU example configuration
  are generic placeholders.

### Removed

- Old logo boards, the brand-lockup tuning tool, finished planning documents,
  outdated screenshots, one-off smoke scripts and unused code.

### Added

- Map graphs: a selected link is deleted with Delete or Backspace (after a
  confirmation; Ctrl+Z restores it), and a link's right-click menu offers
  Delete link and Change relation.
- Agents can list, retype and remove links: `GET /api/agent/v1/units/{uid}/links`,
  `DELETE /api/agent/v1/links` with `{source, target, relation?}` (409 lists the
  relations when the pair has several), `DELETE /api/agent/v1/links/{id}` and
  `PATCH /api/agent/v1/links/{id}` `{relation}`.
- Agents watch ARK for replies: `GET /api/agent/v1/updates` returns what
  people did since a cursor (comments, replies, Send back, Accept, decisions,
  changes to the agent's units, assigned tasks, setup confirmations), with
  an optional long poll; `ark-server agent watch` prints them. The Home
  starter prompts (R6) and docs/agents/working-mode.md tell agents when to
  check.
- Experimental, off by default (Settings > Advanced): send a message to your
  agent from Home or a node; agents get it in the update feed and reply
  through the agent API (docs/development/agent-messaging.md).
- Browser project cache: pages, node details and tab switches render from
  IndexedDB at once and revalidate with ETags and snapshot deltas
  (`GET /api/changes`); project changes arrive over `GET /api/events`
  instead of 3.5 s polling. Cached data is per account and removed on
  sign-out, account switch and revoked grants; offline shows it read-only.
  Settings › Account can clear it. See `docs/development/client-cache.md`.
- Contributing guide, code of conduct, security policy, support file, issue
  and pull request templates, and `.editorconfig`.

### Licence

- ARK Studio is licensed under the GNU AGPL-3.0, with commercial licences on
  request.

## [2.0.0]

- Version declared in `pyproject.toml` before this changelog was started.
