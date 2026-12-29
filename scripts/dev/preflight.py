#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Unified zero-dependency 5-tier quality gate & pre-flight runner for ARK Studio.

Tiers (strictly nested: G0 ⊂ G1 ⊂ G2 ⊂ G3 ⊂ G4):
  --staged      G0: Fast (<3s) pre-commit check on staged files.
  --push        G1: Diff-aware pre-push check routed across affected domains.
  --deploy      G2: Fast (~45s) pre-deploy gate invoked by scripts/dev/deploy_local.sh.
  --pr          G3: Full PR pre-flight gate (100% Go race, temp binary, 10 Python guards, Web, Rust clippy/test, linters).
  --release     G4: Full offline release gate (G3 + CHANGELOG + all 7 bench suites + Android 7-gate + Playwright E2E).
  --list-gates  Print the G0-G4 tier matrix and exit 0.

Options:
  --json                 Emit machine-readable JSON report to stdout (logs go to stderr).
  --base <ref>           Override diff base ref for --push mode.
  --files <...>          Override staged file list for --staged mode.
  --strict-tools         Fail on missing optional tools in --pr mode.
  --allow-missing-tools  Downgrade missing required tools from FAIL to WARN in --release mode.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
import tempfile
import time
from dataclasses import asdict
from pathlib import Path

try:
    from scripts.dev import preflight_steps as steps
    from scripts.dev.preflight_reap import reap_temp_session_relays
except ImportError:
    import preflight_steps as steps  # type: ignore[no-redef]
    from preflight_reap import reap_temp_session_relays  # type: ignore[no-redef]

ROOT = steps.ROOT
ENV = steps.ENV
StepResult = steps.StepResult
Runner = steps.Runner

MAX_STAGED_BYTES = 2 * 1024 * 1024
CONFLICT_MARKER_RE = re.compile(r"^(<{7}|>{7})( |$)|^={7}$", re.MULTILINE)
BLOCKED_BASENAMES = {
    ".env", "server.json", "assistant.json", "users.json", "test-accounts.json",
    "test-fixtures.json", "gpu_servers.yaml", "gpu_servers.yml", "servers_rp.yaml",
    ".agent-token", ".auth-secret", "local.properties",
}
ALLOWED_ENV_NAMES = {".env.example", ".env.template"}
BLOCKED_SUFFIXES = {".sqlite", ".sqlite3", ".db", ".jks", ".keystore", ".pem", ".key", ".p12", ".pfx"}
BLOCKED_DB_SIDE_RE = re.compile(r"\.(?:sqlite3?|db)-", re.IGNORECASE)
TEXT_CONFLICT_SUFFIXES = {
    ".py", ".js", ".mjs", ".cjs", ".css", ".html", ".json", ".webmanifest",
    ".go", ".java", ".xml", ".gradle", ".ps1", ".sh", ".cs", ".service",
    ".yaml", ".yml", ".toml", ".rs", ".swift", ".md", ".txt",
}
VERSION_PATHS = {
    "VERSION",
    "ark_studio/desktop/package.json",
    "ark_studio/desktop/src-tauri/Cargo.toml",
    "ark_studio/desktop/src-tauri/tauri.conf.json",
    "ark_studio/server/cmd/ark-server/release.go",
    "ark_studio/android/app/build.gradle",
    "ark_studio/python/pyproject.toml",
    "ark_studio/python/arkstudio/__init__.py",
}
GO_CORE_FAST_SERVER_TEST_RE = (
    "TestSessionTokenSurvivesTurnFinishInspectAndRestartUntilClosed|"
    "TestSessionTokenRevokedOnDeleteEvent|"
    "TestTurnInspectEndToEndPreservesTokenAndUpdatesNotices|"
    "TestEndedSessionAgentTokensRevokedAtStart|"
    "TestAssistantAgentSessionMobileCrossProject|"
    "TestWorkerRoutesLoopbackServerAgentInMultiUserMode|"
    "TestIndexStylesheetsAndScriptsLoad|"
    "TestServiceWorkerIsPublicWhenSignedOut|"
    "TestStaticAssetMarksStaleBuildVersion|"
    "TestProjectModelAccountImportPersonal|"
    "TestProjectModelAccountImportPersonalSecurityAndCleanup|"
    "TestSecurityReadOnlyBoundarySessionsAndDevices|"
    "TestSecurityShellPresetAndPersonalAgentOverrides|"
    "TestSessionArtifactDownloadInlinePDF|"
    "TestReviewGroupCommentsPersistAndSearchAfterClose|"
    "TestProfileHomeLayoutPrefs|"
    "TestCrossHarnessAgentAPI|"
    "TestXmind|"
    "TestGitGraph"
)
GO_CORE_FAST_SESSIONS_TEST_RE = (
    "TestTurnInspect|"
    "TestWaitingOn|"
    "TestRecheck|"
    "TestCodexAppApproval|"
    "TestAntigravityACPApproval|"
    "TestRegisterPermissionRequestNeverDrops|"
    "TestCodexAppBeginClearsStaleSteer|"
    "TestAntigravitySendMessage|"
    "TestAntigravityDispatchMatrix|"
    "TestAntigravitySubagent|"
    "TestAgentTranscriptAntigravitySubagent|"
    "TestBusy|"
    "TestClaudeSendMessage|"
    "TestCodexSendInput|"
    "TestCodexSubagents|"
    "TestCodexAppSubagent|"
    "TestDSHResumeWake|"
    "TestDSHSubagent|"
    "TestFallbackChain"
)
GATES_SPEC = [
    {
        "tier": "G0",
        "flag": "--staged",
        "target_time": "<3s",
        "summary": "Pre-commit guard on staged files",
        "checks": [
            "staged secret/private file blocklist & >2 MiB file guard",
            "staged conflict markers, forbidden hosts, SPDX headers, gofmt",
            "staged web JS syntax & sw.js manifest, arch-ratchet",
            "optional warn-only shellcheck & actionlint on staged files",
        ],
    },
    {
        "tier": "G1",
        "flag": "--push",
        "target_time": "~15-45s",
        "summary": "Diff-aware pre-push checks across affected domains (G0 ⊂ G1)",
        "checks": [
            "repo invariants: SPDX, arch-ratchet, conflict-markers, check-hosts, version-parity, preflight-gates-test",
            "go domain: gofmt, go vet, archtest/agentdocs, affected -short -race tests",
            "web domain: active JS unit suite (--test-concurrency=4), i18n-audit, test_i18n_audit, test_js_helper_imports",
            "contract/desktop/android domains: contracts benchmark/generators, cargo check, android static ratchet",
        ],
    },
    {
        "tier": "G2",
        "flag": "--deploy",
        "target_time": "~45s",
        "summary": "Pre-deploy fast gate invoked by scripts/dev/deploy_local.sh (G1 ⊂ G2)",
        "checks": [
            "all repo invariants + gofmt + Go vet/core-race/static-SW-tests/perf-ratchet",
            "temp ark-server build (fresh embedded webui) + mandatory browser-boot-smoke (--require-browser)",
            "web JS active suite (--test-concurrency=4), i18n audit/test, js-helper-imports",
            "offline contracts benchmark, test_go_only, android static ratchet, cargo check",
        ],
    },
    {
        "tier": "G3",
        "flag": "--pr",
        "target_time": "~3-6m",
        "summary": "Full PR pre-flight verification suite (G2 ⊂ G3)",
        "checks": [
            "all repo invariants + all 10 non-legacy Python repo-guard unittests",
            "go generate (webui + agentdocs), go vet, 100% full ARK_REQUIRE_EMBEDDED_DOCS=1 go test -race ./..., TestPerfRatchet",
            "single temp ark-server build reused across docs-check, record_fixtures --check, contract harness, browser boot smoke",
            "web JS active suite, i18n, contract generators, cargo check + clippy + test --lib, android static ratchet, public export dry-run",
            "6 static linters (golangci-lint, biome, ruff, gitleaks, shellcheck, actionlint; --strict-tools fails on missing)",
        ],
    },
    {
        "tier": "G4",
        "flag": "--release",
        "target_time": "~10-20m",
        "summary": "Full offline release gate — all deterministic tests at $0 LLM cost (G3 ⊂ G4)",
        "checks": [
            "everything in G3 + CHANGELOG.md non-empty check",
            "all 7 offline benchmark & Harness TCK suites (--mode offline --suite all) using temp ark-server",
            "full Android 7-gate suite (ark_studio/android/scripts/verify_consistency.sh)",
            "full Playwright browser E2E suite (tests/browser/*.test.cjs) using temp ark-server",
            "strict non-skipping default: missing required tools FAIL unless --allow-missing-tools is passed",
        ],
    },
]

# Re-export core helpers for backwards compatibility and unit tests.
_build_env = steps.build_env
_which = steps.which
_run = steps.run_cmd
_tail = steps.tail
_active_js_tests = steps.active_js_tests
_optional_bench_script = steps.optional_bench_script
_optional_publish_script = steps.optional_publish_script


def format_gates_list() -> str:
    lines = ["ARK Studio 5-Tier Quality Gates (strict nesting: G0 ⊂ G1 ⊂ G2 ⊂ G3 ⊂ G4)", ""]
    for g in GATES_SPEC:
        lines.append(f"{g['tier']}  {g['flag']:<10} [{g['target_time']:<7}]  {g['summary']}")
        lines.extend(f"      - {chk}" for chk in g["checks"])
        lines.append("")
    lines.append("Strictness flags:")
    lines.append("  --strict-tools         Fail (instead of skip/warn) when optional tools are missing in --pr.")
    lines.append("  --allow-missing-tools  Downgrade missing required tools from FAIL to WARN in --release.")
    return "\n".join(lines)


def _git_rev() -> str:
    p = _run(["git", "rev-parse", "--short", "HEAD"])
    return p.stdout.strip() if p.returncode == 0 else "unknown"


def _git_branch() -> str:
    p = _run(["git", "rev-parse", "--abbrev-ref", "HEAD"])
    return p.stdout.strip() if p.returncode == 0 and p.stdout.strip() else "unknown"


def _staged_files() -> list[str]:
    p = _run(["git", "diff", "--cached", "--name-only", "--diff-filter=ACMR"])
    return [ln.strip() for ln in p.stdout.splitlines() if ln.strip()] if p.returncode == 0 else []


def _detect_push_base(explicit: str | None) -> str | None:
    if explicit:
        return explicit
    for candidate in ("@{u}", "origin/main", "main", "HEAD~1"):
        if _run(["git", "rev-parse", "--verify", "--quiet", candidate]).returncode == 0:
            return candidate
    return None


def _push_changed_files(base: str | None) -> list[str]:
    if base:
        p = _run(["git", "diff", "--name-only", "--diff-filter=ACMR", f"{base}...HEAD"])
        if p.returncode == 0:
            files = [ln.strip() for ln in p.stdout.splitlines() if ln.strip()]
            if files:
                return files
    p = _run(["git", "diff-tree", "--no-commit-id", "--name-only", "-r", "--diff-filter=ACMR", "HEAD"])
    return [ln.strip() for ln in p.stdout.splitlines() if ln.strip()] if p.returncode == 0 else []


def _classify_domains(files: list[str]) -> set[str]:
    domains: set[str] = set()
    for rel in files:
        if rel.startswith("ark_studio/server/"):
            domains.add("go")
        if rel.startswith(("ark_studio/web/", "tests/js/")):
            domains.add("web")
        if rel.startswith("ark_studio/desktop/"):
            domains.add("desktop")
        if rel.startswith("ark_studio/android/"):
            domains.add("android")
        if rel in VERSION_PATHS or rel.startswith("scripts/release/"):
            domains.add("version")
        if (
            rel.startswith(("tests/python/contract/", "ark_studio/python/", "docs/development/go-port/", "docs/agents/"))
            or rel.startswith(("ark_studio/server/internal/skillkit/", "ark_studio/server/internal/sessions/"))
            or rel.startswith("ark_studio/server/internal/server/routes")
            or rel in {
                "ark_studio/server/internal/store/needscards.go",
                "ark_studio/web/js/session-activity-model.js",
                "ark_studio/web/js/simple-feed-model.js",
            }
            or rel.startswith("ark_studio/web/js/feed/")
        ):
            domains.add("contract")
    return domains


def _is_blocked_secret_path(rel: str) -> bool:
    name = Path(rel).name.lower()
    if name in ALLOWED_ENV_NAMES:
        return False
    if name in BLOCKED_BASENAMES or name.startswith(".env."):
        return True
    if Path(rel).suffix.lower() in BLOCKED_SUFFIXES or BLOCKED_DB_SIDE_RE.search(name):
        return True
    return ".local." in name or name.endswith(".local")


def _run_always_on_invariants(r: Runner, *, include_conflict_markers: bool = True) -> None:
    r.run_cmd_step("spdx-headers", [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check"])
    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])
    if include_conflict_markers:
        r.run_cmd_step("conflict-markers", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_no_conflict_markers"])
    r.run_cmd_step("check-hosts", ["node", "scripts/release/check-hosts.mjs"])
    r.run_cmd_step("version-parity", ["node", "scripts/release/version.mjs", "--check"])


def _step_go_deploy_core(r: Runner) -> None:
    srv, ge = ROOT / "ark_studio/server", steps.go_clean_env()
    r.run_cmd_step("go-vet", ["go", "vet", "./..."], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-arch-and-docs", ["go", "test", "-count=1", "./internal/archtest", "./internal/agentdocs"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-core-race", ["go", "test", "-race", "./internal/chat", "./internal/resources", "./internal/api/gpu", "./internal/modelaccounts"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-sessions-race", ["go", "test", "-race", "-run", GO_CORE_FAST_SESSIONS_TEST_RE, "./internal/sessions"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-gpu-race", ["go", "test", "-race", "./internal/gpu"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-server-integration", ["go", "test", "-race", "-run", GO_CORE_FAST_SERVER_TEST_RE, "./internal/server"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-perf-ratchet", ["go", "test", "-run", "TestPerfRatchet", "./internal/sessions", "./internal/server"], cwd=srv, extra_env=ge)


# ---- modes -------------------------------------------------------------------

def run_staged(r: Runner, files: list[str]) -> set[str]:
    domains = _classify_domains(files)
    existing = [f for f in files if (ROOT / f).is_file()]

    def _secrets() -> tuple[str, str, str]:
        blocked = [f for f in files if _is_blocked_secret_path(f)]
        if blocked:
            return ("FAIL", f"blocked secret/private file(s) staged: {', '.join(blocked)}", "blocklist")
        return ("PASS", f"0 blocked private/secret files ({len(files)} staged)", "blocklist")

    r.run_step("staged-secret-blocklist", _secrets)

    def _large_files() -> tuple[str, str, str]:
        if os.environ.get("ARK_ALLOW_LARGE_FILES") == "1":
            return ("SKIP", "ARK_ALLOW_LARGE_FILES=1 set", "size-check")
        oversized = [f"{rel} ({(ROOT / rel).stat().st_size / (1024 * 1024):.2f} MiB)" for rel in existing if (ROOT / rel).stat().st_size > MAX_STAGED_BYTES]
        if oversized:
            return ("FAIL", f"staged file(s) exceed 2 MiB: {', '.join(oversized)}", "size-check")
        return ("PASS", f"all {len(existing)} staged file(s) <= 2 MiB", "size-check")

    r.run_step("staged-large-files", _large_files)

    def _conflicts() -> tuple[str, str, str]:
        hits = []
        for rel in existing:
            p = ROOT / rel
            if p.suffix.lower() not in TEXT_CONFLICT_SUFFIXES:
                continue
            try:
                text = p.read_text(encoding="utf-8")
            except UnicodeDecodeError:
                continue
            for m in CONFLICT_MARKER_RE.finditer(text):
                hits.append(f"{rel}:{text.count(chr(10), 0, m.start()) + 1}")
        if hits:
            return ("FAIL", f"conflict markers found: {', '.join(hits[:10])}", "conflict-scan")
        return ("PASS", f"0 conflict markers in {len(existing)} staged file(s)", "conflict-scan")

    r.run_step("staged-conflict-markers", _conflicts)

    host_targets = [f for f in existing if not f.endswith("_test.go")]
    if host_targets:
        r.run_cmd_step("staged-check-hosts", ["node", "scripts/release/check-hosts.mjs", *host_targets])
    else:
        r.run_step("staged-check-hosts", lambda: ("SKIP", "no staged non-test files", "check-hosts.mjs"))

    if existing:
        r.run_cmd_step("staged-spdx-headers", [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check", "--files", *existing])
    else:
        r.run_step("staged-spdx-headers", lambda: ("SKIP", "no staged files", "apply_license_headers.py"))

    steps.step_gofmt(r, existing)

    staged_web_js = [f for f in existing if f.startswith("ark_studio/web/js/") and f.endswith(".js")]
    staged_sw = any(f == "ark_studio/web/sw.js" for f in existing)
    if staged_web_js or staged_sw:
        def _js_syntax() -> tuple[str, str, str]:
            targets = list(staged_web_js) + (["ark_studio/web/sw.js"] if staged_sw else [])
            bad = [f"{rel}: {_tail(p, 4)}" for rel in targets if (p := _run(["node", "--check", rel])).returncode != 0]
            return ("FAIL", "\n".join(bad), "node --check") if bad else ("PASS", f"{len(targets)} staged JS file(s) syntax OK", "node --check")

        r.run_step("staged-js-syntax", _js_syntax)
        r.run_cmd_step("staged-sw-manifest", ["node", "--test", "tests/js/mobile.test.mjs"])
    else:
        r.run_step("staged-js-and-sw", lambda: ("SKIP", "no ark_studio/web/js/* or sw.js staged", ""))

    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])

    staged_shell = [f for f in existing if f.endswith(".sh") or f.startswith(".githooks/")]
    if staged_shell:
        if _which("shellcheck"):
            r.run_cmd_step("shellcheck", ["shellcheck", *staged_shell], warn_only=True)
        else:
            r.run_step("shellcheck", lambda: ("SKIP", "shellcheck not installed (optional)", "shellcheck"))
    staged_wf = [f for f in existing if f.startswith(".github/workflows/") and f.endswith((".yml", ".yaml"))]
    if staged_wf:
        if _which("actionlint"):
            r.run_cmd_step("actionlint", ["actionlint", *staged_wf], warn_only=True)
        else:
            r.run_step("actionlint", lambda: ("SKIP", "actionlint not installed (optional)", "actionlint"))

    return domains


def run_push(r: Runner, base_arg: str | None) -> set[str]:
    base = _detect_push_base(base_arg)
    changed = _push_changed_files(base)
    domains = _classify_domains(changed)
    r.log(f"Diff-aware --push (base={base or 'HEAD'}, changed={len(changed)}, domains={sorted(domains) or ['core']})")

    _run_always_on_invariants(r)
    if (ROOT / "tests/python/server/test_preflight_gates.py").is_file():
        r.run_cmd_step("preflight-gates-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_preflight_gates"])

    if "go" in domains:
        steps.step_gofmt(r)
        srv, go_env = ROOT / "ark_studio/server", steps.go_clean_env()
        r.run_cmd_step("go-vet", ["go", "vet", "./..."], cwd=srv, extra_env=go_env)
        r.run_cmd_step("go-arch-and-docs", ["go", "test", "-count=1", "./internal/archtest", "./internal/agentdocs"], cwd=srv, extra_env=go_env)
        pkgs = sorted({
            "./" + Path(f).relative_to("ark_studio/server").parent.as_posix()
            for f in changed
            if f.startswith("ark_studio/server/") and f.endswith(".go") and (ROOT / f).is_file()
        })
        pkgs = [p for p in pkgs if p not in ("./internal/archtest", "./internal/agentdocs", "./.")]
        other_pkgs = [p for p in pkgs if p not in ("./internal/server", "./internal/sessions")]
        if other_pkgs:
            r.run_cmd_step("go-affected-short", ["go", "test", "-short", "-race", *other_pkgs], cwd=srv, extra_env=go_env)
        if "./internal/sessions" in pkgs:
            r.run_cmd_step("go-sessions-fast-race", ["go", "test", "-race", "-run", GO_CORE_FAST_SESSIONS_TEST_RE + "|TestTranscriptVectors", "./internal/sessions"], cwd=srv, extra_env=go_env)
        if "./internal/server" in pkgs:
            r.run_cmd_step("go-server-fast-race", ["go", "test", "-race", "-run", GO_CORE_FAST_SERVER_TEST_RE, "./internal/server"], cwd=srv, extra_env=go_env)

    if "web" in domains:
        steps.step_js_active_suite(r)
        r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
        r.run_cmd_step("i18n-audit-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_i18n_audit"])
        r.run_cmd_step("js-helper-imports", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_js_helper_imports"])

    if "contract" in domains:
        steps.step_contracts_and_generators(r)
    if "desktop" in domains:
        steps.step_cargo(r, run_tests=False, run_clippy=False)
    if "android" in domains:
        steps.step_android_static(r)
    return domains


def _build_temp_ark_server(r: Runner, tmp_dir: Path, *, generate_webui: bool = False) -> Path | None:
    if not steps.which("go"):
        return None
    srv, ge = ROOT / "ark_studio/server", steps.go_clean_env()
    if generate_webui:
        gen = r.run_cmd_step("go-generate-webui", ["go", "generate", "./internal/webui"], cwd=srv, extra_env=ge, ok_detail="generated embedded webui")
        if gen.status != "PASS":
            return None
    bin_path = tmp_dir / "ark-server"
    res = r.run_cmd_step("go-build-temp", ["go", "build", "-o", str(bin_path), "./cmd/ark-server"], cwd=srv, extra_env=ge, ok_detail=f"built {bin_path.name}")
    return bin_path if res.status == "PASS" and bin_path.is_file() else None


def _step_browser_boot_smoke(
    r: Runner,
    bin_path: Path | None,
    *,
    strict_tools: bool,
    release: bool,
    warn_on_pr: bool = False,
    env_script_vars: dict[str, str] | None = None,
    prev_binary: Path | None = None,
) -> None:
    if bin_path is None:
        r.run_step("browser-boot-smoke", lambda: ("FAIL", "skipped because temporary ark-server build failed", ""))
        return
    smoke = ROOT / "scripts/dev/smoke_browser_boot.py"
    if not smoke.is_file():
        if strict_tools:
            r.run_step("browser-boot-smoke", lambda: ("FAIL", "scripts/dev/smoke_browser_boot.py not found", ""))
        return
    chrome = steps.discover_chromium(env_script_vars=env_script_vars)
    if not chrome:
        steps.record_missing_tool(
            r, "browser-boot-smoke", "chromium", "smoke_browser_boot.py --require-browser",
            strict_tools=strict_tools, release=release, warn_on_pr=warn_on_pr,
            detail_prefix="headless Chromium not found for browser boot smoke",
        )
        return
    cmd = [sys.executable, "-B", str(smoke.relative_to(ROOT)), "--binary", str(bin_path), "--require-browser"]
    if prev_binary is not None and prev_binary.is_file() and os.access(prev_binary, os.X_OK):
        cmd.extend(["--prev-binary", str(prev_binary)])
    r.run_cmd_step("browser-boot-smoke", cmd, extra_env={"ARK_SMOKE_CHROME": chrome})


def _step_temp_server_g3_checks(
    r: Runner,
    bin_path: Path | None,
    *,
    strict_tools: bool,
    release: bool,
    env_script_vars: dict[str, str],
) -> None:
    if bin_path is None:
        r.run_step("temp-server-checks", lambda: ("FAIL", "skipped because temporary ark-server build failed", ""))
        return

    def _docs_check() -> tuple[str, str, str]:
        p1 = steps.run_cmd([str(bin_path), "docs-check"])
        if p1.returncode != 0:
            return ("FAIL", steps.tail(p1), "ark-server docs-check")
        p2 = steps.run_cmd([str(bin_path), "docs-check", "--docs", str(ROOT / "docs")])
        if p2.returncode != 0:
            return ("FAIL", steps.tail(p2), "ark-server docs-check --docs docs")
        return ("PASS", "embedded & repo docs verified", "ark-server docs-check (+ --docs)")

    r.run_step("docs-check", _docs_check)
    rec = ROOT / "tests/python/contract/record_fixtures.py"
    if rec.is_file():
        r.run_cmd_step("contract-fixtures-check", [sys.executable, "-B", str(rec.relative_to(ROOT)), "--check"])
    harness = ROOT / "tests/python/contract/harness.py"
    if harness.is_file():
        r.run_cmd_step("contract-harness", [sys.executable, "-B", str(harness.relative_to(ROOT))], extra_env={"ARK_CONTRACT_SERVER": str(bin_path)})
    _step_browser_boot_smoke(r, bin_path, strict_tools=strict_tools, release=release, warn_on_pr=True, env_script_vars=env_script_vars)


def run_deploy(r: Runner) -> set[str]:
    domains = {"go", "web", "contract", "desktop", "android", "version"}
    _run_always_on_invariants(r)
    if (ROOT / "tests/python/server/test_preflight_gates.py").is_file():
        r.run_cmd_step("preflight-gates-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_preflight_gates"])
    steps.step_gofmt(r)
    _step_go_deploy_core(r)
    env_script_vars = steps.load_env_script_vars(steps.find_android_env_script())
    installed = Path.home() / ".local/bin/ark-server"
    prev_bin = installed if installed.is_file() and os.access(installed, os.X_OK) else None
    with tempfile.TemporaryDirectory(prefix="ark-preflight-deploy-bin-") as tmp:
        try:
            bin_path = _build_temp_ark_server(r, Path(tmp), generate_webui=True)
            _step_browser_boot_smoke(
                r,
                bin_path,
                strict_tools=True,
                release=False,
                env_script_vars=env_script_vars,
                prev_binary=prev_bin,
            )
        finally:
            reap_temp_session_relays(tmp)
    steps.step_js_active_suite(r)
    r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
    r.run_cmd_step("i18n-audit-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_i18n_audit"])
    r.run_cmd_step("js-helper-imports", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_js_helper_imports"])
    bench = _optional_bench_script()
    if bench.is_file():
        r.run_cmd_step("contracts-benchmark", [sys.executable, "-B", str(bench.relative_to(ROOT)), "--mode", "offline", "--suite", "contracts"])
    r.run_cmd_step("contract-go-only", [sys.executable, "-B", "-m", "unittest", "tests.python.contract.test_go_only"])
    steps.step_android_static(r)
    steps.step_cargo(r, run_tests=False, run_clippy=False)
    return domains


def run_pr_or_release(
    r: Runner,
    *,
    release: bool,
    strict_tools: bool = False,
    allow_missing_tools: bool = False,
) -> set[str]:
    effective_strict = strict_tools or (release and not allow_missing_tools)
    domains = {"go", "web", "contract", "desktop", "android", "version"}

    _run_always_on_invariants(r, include_conflict_markers=False)
    if release:
        def _changelog() -> tuple[str, str, str]:
            cl = ROOT / "CHANGELOG.md"
            if not cl.is_file() or not cl.read_text(encoding="utf-8").strip():
                return ("FAIL", "CHANGELOG.md is missing or empty", "check CHANGELOG.md")
            return ("PASS", "CHANGELOG.md present", "check CHANGELOG.md")

        r.run_step("release-changelog", _changelog)
        r.run_cmd_step("release-build-number-parity", ["node", "scripts/release/version.mjs", "--check-build-numbers"])

    r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
    steps.step_python_repo_guards(r)
    steps.step_gofmt(r, strict_tools=effective_strict, release=release)
    go_ok = steps.step_go_full_race(r, release=release)
    steps.step_js_active_suite(r)
    steps.step_contracts_and_generators(r, include_bench_contracts=not release, include_unit_tests=False)

    env_script_vars = steps.load_env_script_vars(steps.find_android_env_script())

    with tempfile.TemporaryDirectory(prefix="ark-preflight-bin-") as tmp:
        tmp_dir = Path(tmp)
        try:
            bin_path = _build_temp_ark_server(r, tmp_dir) if go_ok else None
            _step_temp_server_g3_checks(r, bin_path, strict_tools=effective_strict, release=release, env_script_vars=env_script_vars)
            if release:
                steps.step_benchmarks_all(r, bin_path, tmp_dir)
                steps.step_playwright_browser_e2e(r, bin_path, strict_tools=effective_strict, release=release, env_script_vars=env_script_vars)
        finally:
            reap_temp_session_relays(tmp_dir)

    steps.step_cargo(r, run_tests=True, run_clippy=True, strict_tools=effective_strict, release=release)
    if release:
        steps.step_android_full(r, strict_tools=effective_strict, release=release, env_script_vars=env_script_vars)
    else:
        steps.step_android_static(r)
    steps.step_public_export(r)
    steps.step_static_linters(r, _detect_push_base(None), strict_tools=effective_strict, release=release)
    return domains


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="ARK Studio unified 5-tier pre-flight quality gate.")
    mode_grp = parser.add_mutually_exclusive_group(required=True)
    mode_grp.add_argument("--staged", action="store_true", help="G0: Fast (<3s) pre-commit checks on staged files.")
    mode_grp.add_argument("--push", action="store_true", help="G1: Diff-aware pre-push checks across affected domains.")
    mode_grp.add_argument("--deploy", action="store_true", help="G2: Pre-deploy fast gate for scripts/dev/deploy_local.sh.")
    mode_grp.add_argument("--pr", action="store_true", help="G3: Full PR pre-flight verification suite.")
    mode_grp.add_argument("--release", action="store_true", help="G4: Full offline release verification suite.")
    mode_grp.add_argument("--list-gates", action="store_true", help="Print the G0-G4 tier matrix and exit 0.")
    parser.add_argument("--json", action="store_true", help="Print machine-readable JSON report to stdout.")
    parser.add_argument("--base", default=None, help="Base git ref for --push diff routing.")
    parser.add_argument("--files", nargs="*", default=None, help="Explicit file list for --staged mode.")
    parser.add_argument("--strict-tools", action="store_true", help="Fail on missing optional tools in --pr mode.")
    parser.add_argument("--allow-missing-tools", action="store_true", help="Downgrade missing required tools from FAIL to WARN in --release mode.")
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.strict_tools and args.allow_missing_tools:
        parser.error("--strict-tools and --allow-missing-tools are mutually exclusive")

    if args.list_gates:
        print(json.dumps(GATES_SPEC, indent=2, ensure_ascii=False) if args.json else format_gates_list())
        return 0

    mode = "staged" if args.staged else "push" if args.push else "deploy" if args.deploy else "pr" if args.pr else "release"
    t0 = time.monotonic()
    runner = Runner(json_mode=args.json)
    runner.log(f"=== ARK Studio Preflight ({mode}) ===")

    if args.staged:
        domains = run_staged(runner, args.files if args.files is not None else _staged_files())
    elif args.push:
        domains = run_push(runner, args.base)
    elif args.deploy:
        domains = run_deploy(runner)
    else:
        domains = run_pr_or_release(runner, release=args.release, strict_tools=args.strict_tools, allow_missing_tools=args.allow_missing_tools)

    total_s = round(time.monotonic() - t0, 3)
    failed = [s for s in runner.results if s.status == "FAIL"]
    ok = len(failed) == 0
    summary = {
        "mode": mode,
        "ok": ok,
        "exit_code": 0 if ok else 1,
        "git_rev": _git_rev(),
        "branch": _git_branch(),
        "duration_s": total_s,
        "domains": sorted(domains),
        "counts": {
            "pass": sum(1 for s in runner.results if s.status == "PASS"),
            "fail": len(failed),
            "warn": sum(1 for s in runner.results if s.status == "WARN"),
            "skip": sum(1 for s in runner.results if s.status == "SKIP"),
        },
        "steps": [asdict(s) for s in runner.results],
    }
    runner.log(
        f"=== Preflight ({mode}): {'PASS' if ok else 'FAIL'} in {total_s:.2f}s "
        f"(pass={summary['counts']['pass']} fail={summary['counts']['fail']} "
        f"warn={summary['counts']['warn']} skip={summary['counts']['skip']}) ==="
    )
    if args.json:
        print(json.dumps(summary, indent=2, ensure_ascii=False))
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
