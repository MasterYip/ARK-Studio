#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Unified zero-dependency quality gate & pre-flight runner for ARK Studio.

Modes:
  --staged   Fast (<5s) pre-commit check on staged files.
  --push     Diff-aware pre-push check routed across affected domains.
  --pr       Full PR pre-flight gate (static hygiene + Go + Web + contracts + export).
  --deploy   Pre-deploy gate invoked by scripts/dev/deploy_local.sh.
  --release  Full release pre-flight gate (PR gates + Rust lib tests + changelog).

Options:
  --json         Emit machine-readable JSON report to stdout (logs go to stderr).
  --base <ref>   Override diff base ref for --push mode.
  --files <...>  Override staged file list for --staged mode.
"""
from __future__ import annotations

import argparse
import glob
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Callable

ROOT = Path(__file__).resolve().parents[2]
MAX_STAGED_BYTES = 2 * 1024 * 1024
CONFLICT_MARKER_RE = re.compile(r"^(<{7}|>{7})( |$)|^={7}$", re.MULTILINE)
BLOCKED_BASENAMES = {
    ".env",
    "server.json",
    "assistant.json",
    "users.json",
    "test-accounts.json",
    "test-fixtures.json",
    "gpu_servers.yaml",
    "gpu_servers.yml",
    "servers_rp.yaml",
    ".agent-token",
    ".auth-secret",
    "local.properties",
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
    "TestServiceWorkerIsPublicWhenSignedOut|"
    "TestStaticAssetMarksStaleBuildVersion"
)
GO_CORE_PR_SERVER_TEST_RE = (
    "TestSessionToken|TestEndedSessionAgentTokensRevokedAtStart|"
    "TestTurnInspectEndToEnd|TestParseTurnInspect|TestInspectSessionTurn|"
    "TestAssistantAgent|TestScheduleAgentPatrol|TestWorker|TestGPU|"
    "TestServiceWorkerIsPublicWhenSignedOut|TestStaticAssetMarksStaleBuildVersion"
)


@dataclass
class StepResult:
    name: str
    status: str  # PASS | FAIL | WARN | SKIP
    duration_s: float
    detail: str
    command: str = ""


def _build_env(extra: dict[str, str] | None = None) -> dict[str, str]:
    env = os.environ.copy()
    # Child checks are tests/tools: never hand them a live organization
    # database from the caller's shell (T-0825).
    env.pop("ARK_ORG_DB", None)
    path_parts = [p for p in env.get("PATH", "").split(os.pathsep) if p]
    home = Path.home()
    for candidate in (home / "ark-dev" / "go" / "bin", home / ".cargo" / "bin"):
        c_str = str(candidate)
        if candidate.is_dir() and c_str not in path_parts:
            path_parts.insert(0, c_str)
    env["PATH"] = os.pathsep.join(path_parts)
    if extra:
        env.update(extra)
    return env


ENV = _build_env()


def _which(name: str) -> str | None:
    return shutil.which(name, path=ENV.get("PATH"))


def _run(
    cmd: list[str],
    *,
    cwd: Path = ROOT,
    extra_env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    env = ENV if not extra_env else {**ENV, **extra_env}
    return subprocess.run(cmd, cwd=str(cwd), env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")


def _tail(proc: subprocess.CompletedProcess[str], limit: int = 12) -> str:
    lines = [ln for ln in ((proc.stdout or "") + "\n" + (proc.stderr or "")).splitlines() if ln.strip()]
    return "\n".join(lines[-limit:]) if lines else f"exit code {proc.returncode}"


def _git_rev() -> str:
    p = _run(["git", "rev-parse", "--short", "HEAD"])
    return p.stdout.strip() if p.returncode == 0 else "unknown"


def _git_branch() -> str:
    p = _run(["git", "rev-parse", "--abbrev-ref", "HEAD"])
    return p.stdout.strip() if p.returncode == 0 and p.stdout.strip() else "unknown"


def _staged_files() -> list[str]:
    p = _run(["git", "diff", "--cached", "--name-only", "--diff-filter=ACMR"])
    if p.returncode != 0:
        return []
    return [ln.strip() for ln in p.stdout.splitlines() if ln.strip()]


def _detect_push_base(explicit: str | None) -> str | None:
    if explicit:
        return explicit
    for candidate in ("@{u}", "origin/main", "main", "HEAD~1"):
        p = _run(["git", "rev-parse", "--verify", "--quiet", candidate])
        if p.returncode == 0:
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
    if p.returncode == 0:
        return [ln.strip() for ln in p.stdout.splitlines() if ln.strip()]
    return []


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
    if ".local." in name or name.endswith(".local"):
        return True
    return False


def _active_js_tests() -> tuple[list[str], int]:
    baseline = json.loads((ROOT / "scripts/dev/arch_ratchet_baseline.json").read_text(encoding="utf-8"))
    drifted = set(baseline.get("known_drifted_js_tests", []))
    all_tests = sorted(
        Path(p).relative_to(ROOT).as_posix() for p in glob.glob(str(ROOT / "tests/js/*.test.mjs"))
    )
    active = [t for t in all_tests if t not in drifted]
    return active, len(drifted)


def _optional_bench_script() -> Path:
    return ROOT / "tests" / "benchmarks" / "run.py"


def _optional_publish_script() -> Path:
    return ROOT / "scripts" / "release" / ("publish_" + "public.py")


class Runner:
    def __init__(self, json_mode: bool) -> None:
        self.json_mode = json_mode
        self.results: list[StepResult] = []
        self.stream = sys.stderr if json_mode else sys.stdout

    def log(self, msg: str) -> None:
        print(msg, file=self.stream, flush=True)

    def run_step(self, name: str, fn: Callable[[], tuple[str, str, str]]) -> StepResult:
        t0 = time.monotonic()
        status, detail, command = fn()
        dt = round(time.monotonic() - t0, 3)
        res = StepResult(name=name, status=status, duration_s=dt, detail=detail, command=command)
        self.results.append(res)
        self.log(f"[{status:4s}] {name} ({dt:.2f}s) — {detail.splitlines()[0] if detail else ''}")
        if status in ("FAIL", "WARN") and "\n" in detail:
            for line in detail.splitlines()[1:]:
                self.log(f"       {line}")
        return res

    def run_cmd_step(
        self,
        name: str,
        cmd: list[str],
        *,
        cwd: Path = ROOT,
        extra_env: dict[str, str] | None = None,
        warn_only: bool = False,
        ok_detail: str = "passed",
    ) -> StepResult:
        def _exec() -> tuple[str, str, str]:
            proc = _run(cmd, cwd=cwd, extra_env=extra_env)
            cmd_str = " ".join(cmd)
            if proc.returncode == 0:
                first = next((ln.strip() for ln in proc.stdout.splitlines() if ln.strip()), ok_detail)
                return ("PASS", first, cmd_str)
            status = "WARN" if warn_only else "FAIL"
            return (status, _tail(proc), cmd_str)

        return self.run_step(name, _exec)


# ---- reusable step helpers ---------------------------------------------------

def _step_gofmt(r: Runner, files: list[str] | None = None) -> None:
    if not _which("gofmt"):
        r.run_step("gofmt", lambda: ("SKIP", "gofmt not found in PATH", "gofmt"))
        return

    def _check() -> tuple[str, str, str]:
        if files is not None:
            go_files = [f for f in files if f.endswith(".go") and (ROOT / f).is_file()]
            if not go_files:
                return ("SKIP", "no staged .go files", "gofmt -l")
            cmd = ["gofmt", "-l", *go_files]
            proc = _run(cmd)
        else:
            cmd = ["gofmt", "-l", "./cmd", "./internal"]
            proc = _run(cmd, cwd=ROOT / "ark_studio/server")
        if proc.returncode != 0:
            return ("FAIL", _tail(proc), " ".join(cmd))
        unformatted = [ln.strip() for ln in proc.stdout.splitlines() if ln.strip()]
        if unformatted:
            sample = ", ".join(unformatted[:8])
            more = f" (+{len(unformatted) - 8} more)" if len(unformatted) > 8 else ""
            return ("FAIL", f"{len(unformatted)} unformatted Go file(s): {sample}{more}", " ".join(cmd))
        scope = f"{len(files)} staged" if files is not None else "./cmd ./internal"
        return ("PASS", f"0 unformatted Go files ({scope})", " ".join(cmd))

    r.run_step("gofmt", _check)


def _step_cargo(r: Runner, *, run_tests: bool = False) -> None:
    if not _which("cargo"):
        r.run_step("desktop-rust", lambda: ("SKIP", "cargo not installed", "cargo check"))
        return

    def _check() -> tuple[str, str, str]:
        manifest = "ark_studio/desktop/src-tauri/Cargo.toml"
        extra_env = {"CARGO_TARGET_DIR": ENV.get("CARGO_TARGET_DIR", str(Path.home() / ".cache/ark-cargo-target"))}
        rustc = _run(["rustc", "-vV"], extra_env=extra_env)
        triple = ""
        for ln in rustc.stdout.splitlines():
            if ln.startswith("host:"):
                triple = ln.split(":", 1)[1].strip()
                break
        sidecar = ROOT / f"ark_studio/desktop/src-tauri/binaries/ark-server-{triple}" if triple else None
        created = False
        try:
            if sidecar is not None and not sidecar.exists():
                sidecar.parent.mkdir(parents=True, exist_ok=True)
                sidecar.write_bytes(b"")
                created = True
            cmd = ["cargo", "check", "--locked", "--manifest-path", manifest]
            proc = _run(cmd, extra_env=extra_env)
            if proc.returncode != 0:
                return ("FAIL", _tail(proc), " ".join(cmd))
            if run_tests:
                tcmd = ["cargo", "test", "--lib", "--locked", "--manifest-path", manifest]
                tproc = _run(tcmd, extra_env=extra_env)
                if tproc.returncode != 0:
                    return ("FAIL", _tail(tproc), " ".join(tcmd))
                return ("PASS", "cargo check + cargo test --lib passed", " ".join(tcmd))
            return ("PASS", "cargo check --locked passed", " ".join(cmd))
        finally:
            if created and sidecar is not None and sidecar.exists():
                sidecar.unlink()

    r.run_step("desktop-rust", _check)


def _step_js_active_suite(r: Runner) -> None:
    def _run_js() -> tuple[str, str, str]:
        active, drifted_cnt = _active_js_tests()
        cmd = ["node", "--test", "--test-concurrency=16", "--test-reporter=dot", *active]
        proc = _run(cmd, extra_env={"NODE_OPTIONS": "--experimental-vm-modules"})
        if proc.returncode != 0:
            return ("FAIL", _tail(proc, 20), f"node --test ({len(active)} active JS files)")
        return (
            "PASS",
            f"{len(active)}/{len(active)} active JS test files passed ({drifted_cnt} drifted tracked)",
            f"node --test ({len(active)} active JS files)",
        )

    r.run_step("web-js-tests", _run_js)


def _step_contracts_and_generators(r: Runner) -> None:
    bench = _optional_bench_script()
    if bench.is_file():
        r.run_cmd_step(
            "contracts-benchmark",
            [sys.executable, "-B", str(bench.relative_to(ROOT)), "--mode", "offline", "--suite", "contracts"],
        )
    else:
        r.run_step("contracts-benchmark", lambda: ("SKIP", "private benchmark suite not present", ""))

    r.run_cmd_step(
        "contract-go-only",
        [sys.executable, "-B", "-m", "unittest", "tests.python.contract.test_go_only"],
    )

    inv = ROOT / "tests/python/contract/test_contract_inventory.py"
    if inv.is_file():
        r.run_cmd_step(
            "contract-inventory",
            [sys.executable, "-B", "-m", "unittest", "tests.python.contract.test_contract_inventory"],
        )

    gens = sorted((ROOT / "tests/python/contract").glob("gen_*.py"))
    if gens:
        def _run_gens() -> tuple[str, str, str]:
            failures = []
            for g in gens:
                proc = _run([sys.executable, "-B", str(g.relative_to(ROOT)), "--check"])
                if proc.returncode != 0:
                    failures.append(f"{g.name}: {_tail(proc, 3)}")
            if failures:
                return ("FAIL", "\n".join(failures), "gen_*.py --check")
            return ("PASS", f"{len(gens)}/{len(gens)} generators up to date", "gen_*.py --check")

        r.run_step("contract-generators", _run_gens)


def _step_public_export(r: Runner) -> None:
    pub = _optional_publish_script()
    if not pub.is_file():
        r.run_step("public-export", lambda: ("SKIP", "maintainer exporter not present in this checkout", ""))
        return

    def _run_pub() -> tuple[str, str, str]:
        with tempfile.TemporaryDirectory(prefix="ark-pub-dryrun-") as tmp:
            cmd = [sys.executable, "-B", str(pub.relative_to(ROOT)), "--output", str(Path(tmp) / "export"), "--dry-run"]
            proc = _run(cmd)
            if proc.returncode != 0:
                return ("FAIL", _tail(proc, 20), " ".join(cmd))
        ut = _run([sys.executable, "-B", "-m", "unittest", "tests.python.server.test_public_export"])
        if ut.returncode != 0:
            return ("FAIL", _tail(ut, 15), "unittest test_public_export")
        return ("PASS", "dry-run export + test_public_export passed", "publish_public --dry-run + unittest")

    r.run_step("public-export", _run_pub)


def _step_android_static(r: Runner) -> None:
    script = ROOT / "ark_studio/android/scripts/perf_ratchet.py"
    if not script.is_file():
        r.run_step("android-perf-ratchet", lambda: ("SKIP", "android perf_ratchet.py not present", ""))
        return
    r.run_cmd_step(
        "android-perf-ratchet",
        [sys.executable, "-B", str(script.relative_to(ROOT)), "--check", "--static-only"],
    )


def _step_go_core(r: Runner, *, fast: bool) -> None:
    srv = ROOT / "ark_studio/server"
    r.run_cmd_step("go-vet", ["go", "vet", "./..."], cwd=srv)
    r.run_cmd_step("go-arch-and-docs", ["go", "test", "-count=1", "./internal/archtest", "./internal/agentdocs"], cwd=srv)
    r.run_cmd_step("go-core-race", ["go", "test", "-race", "./internal/chat", "./internal/resources", "./internal/api/gpu"], cwd=srv)
    r.run_cmd_step("go-sessions-race", ["go", "test", "-race", "-run", "TestTurnInspect|TestWaitingOn|TestRecheck", "./internal/sessions"], cwd=srv)
    r.run_cmd_step("go-gpu-race", ["go", "test", "-race", "./internal/gpu"], cwd=srv)
    srv_re = GO_CORE_FAST_SERVER_TEST_RE if fast else GO_CORE_PR_SERVER_TEST_RE
    r.run_cmd_step("go-server-integration", ["go", "test", "-race", "-run", srv_re, "./internal/server"], cwd=srv)
    r.run_cmd_step("go-perf-ratchet", ["go", "test", "-run", "TestPerfRatchet", "./internal/sessions", "./internal/server"], cwd=srv)


def _step_optional_linters(r: Runner) -> None:
    base = _detect_push_base(None) or "HEAD~1"
    if _which("golangci-lint") and (ROOT / ".golangci.yml").is_file():
        r.run_cmd_step(
            "golangci-lint",
            ["golangci-lint", "run", "--config", "../../.golangci.yml", f"--new-from-rev={base}"],
            cwd=ROOT / "ark_studio/server",
        )
    else:
        r.run_step("golangci-lint", lambda: ("SKIP", "golangci-lint not installed locally (optional)", "golangci-lint run"))

    if _which("biome") and (ROOT / "biome.json").is_file():
        r.run_cmd_step("biome", ["biome", "lint", "--config-path=biome.json", "ark_studio/web/js", "tests/js"])
    else:
        r.run_step("biome", lambda: ("SKIP", "biome not installed locally (optional)", "biome lint"))

    if _which("ruff"):
        targets = [d for d in ("scripts", "tests/python") if (ROOT / d).is_dir()]
        bench_dir = _optional_bench_script().parent
        if bench_dir.is_dir():
            targets.append(bench_dir.relative_to(ROOT).as_posix())
        cfg = ROOT / "ark_studio/python/pyproject.toml"
        cmd = ["ruff", "check"] + (["--config", str(cfg.relative_to(ROOT))] if cfg.is_file() else ["--select", "E9,F63,F7,F82,W605"]) + targets
        r.run_cmd_step("ruff", cmd)
    else:
        r.run_step("ruff", lambda: ("SKIP", "ruff not installed locally (optional)", "ruff check"))

    if _which("gitleaks"):
        r.run_cmd_step("gitleaks", ["gitleaks", "git", "--redact", f"--log-opts={base}..HEAD"])
    else:
        r.run_step("gitleaks", lambda: ("SKIP", "gitleaks not installed locally (optional)", "gitleaks git"))


# ---- modes -------------------------------------------------------------------

def run_staged(r: Runner, files: list[str]) -> set[str]:
    domains = _classify_domains(files)
    existing = [f for f in files if (ROOT / f).is_file()]

    # 1. Secret / private file blocklist
    def _secrets() -> tuple[str, str, str]:
        blocked = [f for f in files if _is_blocked_secret_path(f)]
        if blocked:
            return ("FAIL", f"blocked secret/private file(s) staged: {', '.join(blocked)}", "blocklist")
        return ("PASS", f"0 blocked private/secret files ({len(files)} staged)", "blocklist")

    r.run_step("staged-secret-blocklist", _secrets)

    # 2. Large file guard (>2MB)
    def _large_files() -> tuple[str, str, str]:
        if os.environ.get("ARK_ALLOW_LARGE_FILES") == "1":
            return ("SKIP", "ARK_ALLOW_LARGE_FILES=1 set", "size-check")
        oversized = []
        for rel in existing:
            sz = (ROOT / rel).stat().st_size
            if sz > MAX_STAGED_BYTES:
                oversized.append(f"{rel} ({sz / (1024 * 1024):.2f} MiB)")
        if oversized:
            return ("FAIL", f"staged file(s) exceed 2 MiB: {', '.join(oversized)}", "size-check")
        return ("PASS", f"all {len(existing)} staged file(s) <= 2 MiB", "size-check")

    r.run_step("staged-large-files", _large_files)

    # 3. Conflict markers on staged text files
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
                ln = text.count("\n", 0, m.start()) + 1
                hits.append(f"{rel}:{ln}")
        if hits:
            return ("FAIL", f"conflict markers found: {', '.join(hits[:10])}", "conflict-scan")
        return ("PASS", f"0 conflict markers in {len(existing)} staged file(s)", "conflict-scan")

    r.run_step("staged-conflict-markers", _conflicts)

    # 4. check-hosts.mjs on staged files (mirror check-hosts.mjs skipping *_test.go)
    host_targets = [f for f in existing if not f.endswith("_test.go")]
    if host_targets:
        r.run_cmd_step("staged-check-hosts", ["node", "scripts/release/check-hosts.mjs", *host_targets])
    else:
        r.run_step("staged-check-hosts", lambda: ("SKIP", "no staged non-test files", "check-hosts.mjs"))

    # 5. Incremental SPDX license headers
    if existing:
        r.run_cmd_step(
            "staged-spdx-headers",
            [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check", "--files", *existing],
        )
    else:
        r.run_step("staged-spdx-headers", lambda: ("SKIP", "no staged files", "apply_license_headers.py"))

    # 6. Staged Go formatting
    _step_gofmt(r, existing)

    # 7. Web JS syntax & sw.js precache completeness when web JS / sw.js staged
    staged_web_js = [f for f in existing if f.startswith("ark_studio/web/js/") and f.endswith(".js")]
    staged_sw = any(f == "ark_studio/web/sw.js" for f in existing)
    if staged_web_js or staged_sw:
        def _js_syntax() -> tuple[str, str, str]:
            targets = list(staged_web_js) + (["ark_studio/web/sw.js"] if staged_sw else [])
            bad = []
            for rel in targets:
                proc = _run(["node", "--check", rel])
                if proc.returncode != 0:
                    bad.append(f"{rel}: {_tail(proc, 4)}")
            if bad:
                return ("FAIL", "\n".join(bad), "node --check")
            return ("PASS", f"{len(targets)} staged JS file(s) syntax OK", "node --check")

        r.run_step("staged-js-syntax", _js_syntax)
        r.run_cmd_step("staged-sw-manifest", ["node", "--test", "tests/js/mobile.test.mjs"])
    else:
        r.run_step("staged-js-and-sw", lambda: ("SKIP", "no ark_studio/web/js/* or sw.js staged", ""))

    # 8. Architecture ratchet (fast ~0.3s)
    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])

    # 9. Optional warn-only shellcheck & actionlint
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

    # Always-on fast repo invariants
    r.run_cmd_step("spdx-headers", [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check"])
    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])
    r.run_cmd_step("conflict-markers", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_no_conflict_markers"])
    r.run_cmd_step("check-hosts", ["node", "scripts/release/check-hosts.mjs"])
    r.run_cmd_step("version-parity", ["node", "scripts/release/version.mjs", "--check"])

    if "go" in domains:
        _step_gofmt(r)
        srv = ROOT / "ark_studio/server"
        go_env = {"ARK_SESSION_ID": "", "ARK_WAKE": ""}
        if ENV.get("TMPDIR", "").startswith(str(ROOT)) and Path("/tmp").is_dir():
            go_env["TMPDIR"] = "/tmp"
        r.run_cmd_step("go-vet", ["go", "vet", "./..."], cwd=srv)
        r.run_cmd_step("go-arch-and-docs", ["go", "test", "-count=1", "./internal/archtest", "./internal/agentdocs"], cwd=srv, extra_env=go_env)
        pkgs = sorted({
            "./" + Path(f).relative_to("ark_studio/server").parent.as_posix()
            for f in changed
            if f.startswith("ark_studio/server/") and f.endswith(".go") and (ROOT / f).is_file()
        })
        pkgs = [p for p in pkgs if p not in ("./internal/archtest", "./internal/agentdocs") and p != "./."]
        has_server_pkg = "./internal/server" in pkgs
        has_sessions_pkg = "./internal/sessions" in pkgs
        other_pkgs = [p for p in pkgs if p not in ("./internal/server", "./internal/sessions")]
        if other_pkgs:
            cmd = ["go", "test", "-short", "-race"]
            cmd += other_pkgs
            r.run_cmd_step("go-affected-short", cmd, cwd=srv, extra_env=go_env)
        if has_sessions_pkg:
            r.run_cmd_step(
                "go-sessions-fast-race",
                ["go", "test", "-race", "-run", "TestTurnInspect|TestWaitingOn|TestRecheck|TestTranscriptVectors", "./internal/sessions"],
                cwd=srv,
                extra_env=go_env,
            )
        if has_server_pkg:
            r.run_cmd_step(
                "go-server-fast-race",
                ["go", "test", "-race", "-run", GO_CORE_FAST_SERVER_TEST_RE, "./internal/server"],
                cwd=srv,
                extra_env=go_env,
            )

    if "web" in domains:
        _step_js_active_suite(r)
        r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
        r.run_cmd_step("i18n-audit-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_i18n_audit"])

    if "contract" in domains:
        _step_contracts_and_generators(r)

    if "desktop" in domains:
        _step_cargo(r, run_tests=False)

    if "android" in domains:
        _step_android_static(r)

    return domains


def run_pr_or_release(r: Runner, *, release: bool) -> set[str]:
    domains = {"go", "web", "contract", "desktop", "android", "version"}
    r.run_cmd_step("spdx-headers", [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check"])
    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])
    r.run_cmd_step("conflict-markers", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_no_conflict_markers"])
    r.run_cmd_step("check-hosts", ["node", "scripts/release/check-hosts.mjs"])
    r.run_cmd_step("version-parity", ["node", "scripts/release/version.mjs", "--check"])
    if release:
        def _changelog() -> tuple[str, str, str]:
            cl = ROOT / "CHANGELOG.md"
            if not cl.is_file() or not cl.read_text(encoding="utf-8").strip():
                return ("FAIL", "CHANGELOG.md is missing or empty", "check CHANGELOG.md")
            return ("PASS", "CHANGELOG.md present", "check CHANGELOG.md")

        r.run_step("release-changelog", _changelog)
    _step_gofmt(r)
    _step_go_core(r, fast=False)
    _step_js_active_suite(r)
    r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
    r.run_cmd_step("i18n-audit-test", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_i18n_audit"])
    _step_contracts_and_generators(r)
    _step_cargo(r, run_tests=release)
    _step_android_static(r)
    _step_public_export(r)
    _step_optional_linters(r)
    return domains


def run_deploy(r: Runner) -> set[str]:
    domains = {"go", "web", "contract", "desktop", "version"}
    r.run_cmd_step("spdx-headers", [sys.executable, "-B", "scripts/dev/apply_license_headers.py", "--check", "--include-android-check"])
    r.run_cmd_step("arch-ratchet", [sys.executable, "-B", "scripts/dev/arch_ratchet.py", "--check"])
    r.run_cmd_step("conflict-markers", [sys.executable, "-B", "-m", "unittest", "tests.python.server.test_no_conflict_markers"])
    r.run_cmd_step("check-hosts", ["node", "scripts/release/check-hosts.mjs"])
    r.run_cmd_step("version-parity", ["node", "scripts/release/version.mjs", "--check"])
    _step_gofmt(r)
    _step_go_core(r, fast=True)
    _step_js_active_suite(r)
    r.run_cmd_step("i18n-audit", [sys.executable, "-B", "scripts/dev/i18n_audit.py"])
    bench = _optional_bench_script()
    if bench.is_file():
        r.run_cmd_step(
            "contracts-benchmark",
            [sys.executable, "-B", str(bench.relative_to(ROOT)), "--mode", "offline", "--suite", "contracts"],
        )
    _step_cargo(r, run_tests=False)
    return domains


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="ARK Studio unified pre-flight quality gate.")
    mode_grp = parser.add_mutually_exclusive_group(required=True)
    mode_grp.add_argument("--staged", action="store_true", help="Fast (<5s) pre-commit checks on staged files.")
    mode_grp.add_argument("--push", action="store_true", help="Diff-aware pre-push checks across affected domains.")
    mode_grp.add_argument("--pr", action="store_true", help="Full PR pre-flight verification suite.")
    mode_grp.add_argument("--deploy", action="store_true", help="Pre-deploy fast gate for scripts/dev/deploy_local.sh.")
    mode_grp.add_argument("--release", action="store_true", help="Full release pre-flight verification suite.")
    parser.add_argument("--json", action="store_true", help="Print machine-readable JSON report to stdout.")
    parser.add_argument("--base", default=None, help="Base git ref for --push diff routing.")
    parser.add_argument("--files", nargs="*", default=None, help="Explicit file list for --staged mode.")
    args = parser.parse_args(argv)

    mode = (
        "staged" if args.staged else
        "push" if args.push else
        "pr" if args.pr else
        "deploy" if args.deploy else
        "release"
    )
    t0 = time.monotonic()
    runner = Runner(json_mode=args.json)
    runner.log(f"=== ARK Studio Preflight ({mode}) ===")

    if args.staged:
        files = args.files if args.files is not None else _staged_files()
        domains = run_staged(runner, files)
    elif args.push:
        domains = run_push(runner, args.base)
    elif args.deploy:
        domains = run_deploy(runner)
    else:
        domains = run_pr_or_release(runner, release=args.release)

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
