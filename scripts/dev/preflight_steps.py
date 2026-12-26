#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Reusable gate helpers, portable tool discovery, and G3/G4 step runners for preflight.py."""
from __future__ import annotations

import glob
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

try:
    from scripts.dev.preflight_tap import (
        is_optional_browser_e2e_skip,
        parse_node_tap_counts,
        parse_node_tap_skips,
        relocate_in_repo_tmpdir,
        tap_sigsegv_only_files,
    )
except ImportError:
    from preflight_tap import (  # type: ignore[no-redef]
        is_optional_browser_e2e_skip,
        parse_node_tap_counts,
        parse_node_tap_skips,
        relocate_in_repo_tmpdir,
        tap_sigsegv_only_files,
    )

ROOT = Path(__file__).resolve().parents[2]

TOOL_INSTALL_HINTS = {
    "go": "install Go (https://go.dev/dl/) or add /usr/local/go/bin to PATH",
    "gofmt": "install Go (https://go.dev/dl/) or add /usr/local/go/bin to PATH",
    "cargo": "install Rust toolchain via rustup (https://www.rust-lang.org/tools/install) and add ~/.cargo/bin to PATH",
    "chromium": "install Chromium or Playwright browsers, or set ARK_SMOKE_CHROME / ARK_TEST_BROWSER",
    "playwright": "install Playwright + Chromium (`npm install playwright && npx playwright install chromium`) or set NODE_PATH + PLAYWRIGHT_BROWSERS_PATH",
    "android": "install JDK 17, Gradle 7.6+, and Android SDK (set ANDROID_HOME or ARK_ANDROID_ENV_SCRIPT)",
    "golangci-lint": "install golangci-lint v2 (`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`)",
    "biome": "install @biomejs/biome (`npm i -g @biomejs/biome` or add biome to PATH)",
    "ruff": "install ruff (`pip install --user ruff` or `pipx install ruff`)",
    "gitleaks": "install gitleaks (https://github.com/gitleaks/gitleaks/releases)",
    "shellcheck": "install shellcheck (`apt-get install shellcheck` or https://github.com/koalaman/shellcheck)",
    "actionlint": "install actionlint (`go install github.com/rhysd/actionlint/cmd/actionlint@latest`)",
}


@dataclass
class StepResult:
    name: str
    status: str  # PASS | FAIL | WARN | SKIP
    duration_s: float
    detail: str
    command: str = ""


def build_env(extra: dict[str, str] | None = None) -> dict[str, str]:
    env = os.environ.copy()
    # Child checks are tests/tools: never hand them a live organization DB (T-0825)
    # or an active ARK agent/production server environment (T-0982).
    keep_ark = {
        "ARK_ALLOW_LARGE_FILES",
        "ARK_ANDROID_ENV_SCRIPT",
        "ARK_BROWSER_TEST_CONCURRENCY",
        "ARK_JS_TEST_CONCURRENCY",
        "ARK_PUBLIC_EXPORT_AUDIT_SCRIPT",
        "ARK_SMOKE_CHROME",
        "ARK_TEST_BROWSER",
    }
    for key in [k for k in env if k.startswith("ARK_") and k not in keep_ark]:
        env.pop(key, None)
    env.pop("ARKT", None)
    relocate_in_repo_tmpdir(env, ROOT)
    path_parts = [p for p in env.get("PATH", "").split(os.pathsep) if p]
    home = Path.home()
    for candidate in (
        home / ".local" / "bin",
        home / ".cargo" / "bin",
        home / "go" / "bin",
        Path("/usr/local/go/bin"),
        home / "ark-dev" / "go" / "bin",
    ):
        c_str = str(candidate)
        if candidate.is_dir() and c_str not in path_parts:
            path_parts.insert(0, c_str)
    env["PATH"] = os.pathsep.join(path_parts)
    if extra:
        env.update(extra)
    return env


ENV = build_env()


def which(name: str, env: dict[str, str] | None = None) -> str | None:
    return shutil.which(name, path=(env if env is not None else ENV).get("PATH"))


def run_cmd(
    cmd: list[str],
    *,
    cwd: Path = ROOT,
    extra_env: dict[str, str] | None = None,
    base_env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    base = base_env if base_env is not None else ENV
    env = base if not extra_env else {**base, **extra_env}
    return subprocess.run(cmd, cwd=str(cwd), env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")


def tail(proc: subprocess.CompletedProcess[str], limit: int = 12) -> str:
    lines = [ln for ln in ((proc.stdout or "") + "\n" + (proc.stderr or "")).splitlines() if ln.strip()]
    if not lines:
        return f"exit code {proc.returncode}"
    if proc.returncode != 0:
        fail_lines = [ln for ln in lines if ln.startswith(("FAIL\t", "--- FAIL:", "FAIL "))]
        if fail_lines:
            picked = fail_lines[-limit:]
            return "\n".join(picked)
    return "\n".join(lines[-limit:])


def js_test_concurrency() -> int:
    raw = os.environ.get("ARK_JS_TEST_CONCURRENCY", "").strip()
    return int(raw) if raw.isdigit() and int(raw) >= 1 else max(1, min(os.cpu_count() or 4, 4))


def browser_test_concurrency() -> int:
    raw = os.environ.get("ARK_BROWSER_TEST_CONCURRENCY", "").strip()
    return int(raw) if raw.isdigit() and int(raw) >= 1 else max(1, min(os.cpu_count() or 2, 4))


def go_clean_env(base_env: dict[str, str] | None = None) -> dict[str, str]:
    env = base_env if base_env is not None else ENV
    out = {"ARK_SESSION_ID": "", "ARK_WAKE": ""}
    if env.get("TMPDIR", "").startswith(str(ROOT)) and Path("/tmp").is_dir():
        out["TMPDIR"] = "/tmp"
    return out


def optional_bench_script(root: Path = ROOT) -> Path:
    return root / "tests" / "benchmarks" / "run.py"


def optional_publish_script(root: Path = ROOT) -> Path:
    return root / "scripts" / "release" / ("publish_" + "public.py")


def optional_public_export_test(root: Path = ROOT) -> Path:
    return root / "tests" / "python" / "server" / ("test_public_" + "export.py")


def active_js_tests(root: Path = ROOT) -> tuple[list[str], int]:
    baseline = json.loads((root / "scripts/dev/arch_ratchet_baseline.json").read_text(encoding="utf-8"))
    drifted = set(baseline.get("known_drifted_js_tests", []))
    all_tests = sorted(Path(p).relative_to(root).as_posix() for p in glob.glob(str(root / "tests/js/*.test.mjs")))
    return [t for t in all_tests if t not in drifted], len(drifted)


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
            proc = run_cmd(cmd, cwd=cwd, extra_env=extra_env)
            cmd_str = " ".join(cmd)
            if proc.returncode == 0:
                first = next((ln.strip() for ln in proc.stdout.splitlines() if ln.strip()), ok_detail)
                return ("PASS", first, cmd_str)
            return ("WARN" if warn_only else "FAIL", tail(proc), cmd_str)

        return self.run_step(name, _exec)


def missing_tool_status(*, strict_tools: bool, release: bool, warn_on_pr: bool = False) -> str:
    if strict_tools:
        return "FAIL"
    return "WARN" if (release or warn_on_pr) else "SKIP"


def record_missing_tool(
    r: Runner,
    step_name: str,
    tool_key: str,
    command: str,
    *,
    strict_tools: bool,
    release: bool,
    warn_on_pr: bool = False,
    detail_prefix: str = "",
) -> StepResult:
    status = missing_tool_status(strict_tools=strict_tools, release=release, warn_on_pr=warn_on_pr)
    hint = TOOL_INSTALL_HINTS.get(tool_key, f"install {tool_key} and ensure it is in PATH")
    prefix = detail_prefix or f"{tool_key} not found"
    suffix = " (pass --allow-missing-tools to downgrade to WARN)" if (strict_tools and release) else ""
    return r.run_step(step_name, lambda: (status, f"{prefix} — {hint}{suffix}", command))


# ---- portable toolchain discovery -------------------------------------------

def find_android_env_script(env: dict[str, str] | None = None) -> Path | None:
    target = env if env is not None else ENV
    explicit = target.get("ARK_ANDROID_ENV_SCRIPT", "").strip()
    if explicit and Path(explicit).expanduser().is_file():
        return Path(explicit).expanduser()
    default = Path.home() / ".ark-toolchains" / "android-env" / "activate.sh"
    return default if default.is_file() else None


def load_env_script_vars(script_path: Path | None, base_env: dict[str, str] | None = None) -> dict[str, str]:
    if script_path is None or not script_path.is_file():
        return {}
    proc = run_cmd(["bash", "-c", 'set +e; source "$1" >/dev/null 2>&1; env -0', "_", str(script_path)], base_env=base_env)
    if proc.returncode != 0:
        return {}
    return {k: v for entry in proc.stdout.split("\0") if "=" in entry for k, v in (entry.split("=", 1),)}


def _is_exec_file(path_str: str) -> bool:
    return bool(path_str) and os.path.isfile(path_str) and os.access(path_str, os.X_OK)


def _glob_chromium_in(base_dir: Path) -> str | None:
    if not base_dir.is_dir():
        return None
    for pat in (
        "chromium-*/chrome-linux/chrome",
        "chromium-*/chrome-linux64/chrome",
        "chromium_headless_shell-*/chrome-linux/headless_shell",
        "chromium_headless_shell-*/chrome-linux64/chrome-headless-shell",
        "chrome-linux/chrome",
        "chrome-linux64/chrome",
        "chrome",
    ):
        for m in sorted(glob.glob(str(base_dir / pat)), reverse=True):
            if _is_exec_file(m):
                return m
    return None


def discover_chromium(env: dict[str, str] | None = None, *, env_script_vars: dict[str, str] | None = None) -> str | None:
    target, script_vars = env if env is not None else ENV, env_script_vars or {}
    for key in ("ARK_SMOKE_CHROME", "ARK_TEST_BROWSER"):
        for src in (target, script_vars):
            if _is_exec_file(src.get(key, "").strip()):
                return src[key].strip()

    merged_path = os.pathsep.join(p for p in (target.get("PATH", ""), script_vars.get("PATH", "")) if p)
    for name in ("chromium", "chromium-browser", "google-chrome", "google-chrome-stable"):
        found = shutil.which(name, path=merged_path)
        if found:
            return found

    probe_dirs: list[Path] = [
        Path(src["PLAYWRIGHT_BROWSERS_PATH"]).expanduser()
        for src in (target, script_vars)
        if src.get("PLAYWRIGHT_BROWSERS_PATH", "").strip()
    ]
    env_script = find_android_env_script(target)
    if env_script is not None:
        for base in (env_script.parent, env_script.parent.parent):
            probe_dirs.extend(base / sub for sub in ("browser", "browsers", "ms-playwright"))
    probe_dirs.append(Path.home() / ".cache" / "ms-playwright")

    seen: set[str] = set()
    for d in probe_dirs:
        if str(d) in seen:
            continue
        seen.add(str(d))
        found = _glob_chromium_in(d)
        if found:
            return found
    return None


def discover_playwright_env(env: dict[str, str] | None = None, *, env_script_vars: dict[str, str] | None = None) -> dict[str, str]:
    target, script_vars = env if env is not None else ENV, env_script_vars or {}
    node_paths: list[str] = []

    def _add_np(raw: str) -> None:
        for part in raw.split(os.pathsep):
            p = part.strip()
            if p and Path(p).is_dir() and p not in node_paths:
                node_paths.append(p)

    _add_np(target.get("NODE_PATH", ""))
    _add_np(script_vars.get("NODE_PATH", ""))
    env_script = find_android_env_script(target)
    if env_script is not None:
        for base in (env_script.parent, env_script.parent.parent):
            for sub in ("node_modules", "playwright/node_modules", "pw/node_modules"):
                _add_np(str(base / sub))
    for cand in (Path.home() / ".ark-toolchains/playwright/node_modules", Path.home() / ".ark-toolchains/node_modules"):
        _add_np(str(cand))

    out: dict[str, str] = {}
    if node_paths:
        out["NODE_PATH"] = os.pathsep.join(node_paths)

    pw_browsers = target.get("PLAYWRIGHT_BROWSERS_PATH", "").strip() or script_vars.get("PLAYWRIGHT_BROWSERS_PATH", "").strip()
    if not pw_browsers and env_script is not None:
        for base in (env_script.parent, env_script.parent.parent):
            for sub in ("browser", "browsers", "ms-playwright"):
                if (base / sub).is_dir():
                    pw_browsers = str(base / sub)
                    break
            if pw_browsers:
                break
    if pw_browsers:
        out["PLAYWRIGHT_BROWSERS_PATH"] = pw_browsers

    chrome = discover_chromium(target, env_script_vars=script_vars)
    if chrome:
        out["ARK_TEST_BROWSER"] = chrome

    check_env = {**target, **out}
    node_bin = which("node", check_env)
    probe = run_cmd([node_bin, "-e", "require.resolve('playwright')"], base_env=check_env) if node_bin else None
    out["_playwright_ok"] = "1" if (probe is not None and probe.returncode == 0) else ""
    return out


def discover_android_env(
    env: dict[str, str] | None = None,
    *,
    env_script_vars: dict[str, str] | None = None,
    root: Path = ROOT,
) -> dict[str, str]:
    target, script_vars = env if env is not None else ENV, env_script_vars or {}
    merged = {**target, **script_vars}
    env_script = find_android_env_script(target)
    gradle = which("gradle", merged) or ""
    sdk_dir = ""
    for key in ("ANDROID_HOME", "ANDROID_SDK_ROOT"):
        val = merged.get(key, "").strip()
        if val and Path(val).expanduser().is_dir():
            sdk_dir = str(Path(val).expanduser())
            break
    if not sdk_dir and (Path.home() / "Android" / "Sdk").is_dir():
        sdk_dir = str(Path.home() / "Android" / "Sdk")
    if not sdk_dir and (root / "ark_studio" / "android" / "local.properties").is_file():
        sdk_dir = "local.properties"
    return {
        "env_script": str(env_script) if env_script else "",
        "gradle": gradle,
        "sdk_dir": sdk_dir,
        "ready": "1" if (gradle and sdk_dir) else "",
    }


# ---- reusable step helpers --------------------------------------------------

def step_gofmt(r: Runner, files: list[str] | None = None, *, strict_tools: bool = False, release: bool = False) -> None:
    if not which("gofmt"):
        record_missing_tool(r, "gofmt", "gofmt", "gofmt", strict_tools=strict_tools, release=release)
        return

    def _check() -> tuple[str, str, str]:
        if files is not None:
            go_files = [f for f in files if f.endswith(".go") and (ROOT / f).is_file()]
            if not go_files:
                return ("SKIP", "no staged .go files", "gofmt -l")
            cmd, proc = ["gofmt", "-l", *go_files], run_cmd(["gofmt", "-l", *go_files])
        else:
            cmd = ["gofmt", "-l", "./cmd", "./internal"]
            proc = run_cmd(cmd, cwd=ROOT / "ark_studio/server")
        if proc.returncode != 0:
            return ("FAIL", tail(proc), " ".join(cmd))
        unformatted = [ln.strip() for ln in proc.stdout.splitlines() if ln.strip()]
        if unformatted:
            sample = ", ".join(unformatted[:8])
            more = f" (+{len(unformatted) - 8} more)" if len(unformatted) > 8 else ""
            return ("FAIL", f"{len(unformatted)} unformatted Go file(s): {sample}{more}", " ".join(cmd))
        scope = f"{len(files)} staged" if files is not None else "./cmd ./internal"
        return ("PASS", f"0 unformatted Go files ({scope})", " ".join(cmd))

    r.run_step("gofmt", _check)


def step_cargo(
    r: Runner,
    *,
    run_tests: bool = False,
    run_clippy: bool = False,
    strict_tools: bool = False,
    release: bool = False,
) -> None:
    if not which("cargo"):
        record_missing_tool(r, "desktop-rust", "cargo", "cargo check", strict_tools=strict_tools, release=release)
        return

    def _check() -> tuple[str, str, str]:
        manifest = "ark_studio/desktop/src-tauri/Cargo.toml"
        extra_env = {"CARGO_TARGET_DIR": ENV.get("CARGO_TARGET_DIR", str(Path.home() / ".cache/ark-cargo-target"))}
        rustc = run_cmd(["rustc", "-vV"], extra_env=extra_env)
        triple = next((ln.split(":", 1)[1].strip() for ln in rustc.stdout.splitlines() if ln.startswith("host:")), "")
        sidecar = ROOT / f"ark_studio/desktop/src-tauri/binaries/ark-server-{triple}" if triple else None
        created = False
        try:
            if sidecar is not None and not sidecar.exists():
                sidecar.parent.mkdir(parents=True, exist_ok=True)
                sidecar.write_bytes(b"")
                created = True
            checks: list[tuple[str, list[str]]] = [("cargo check", ["cargo", "check", "--locked", "--manifest-path", manifest])]
            if run_clippy:
                checks.append(("cargo clippy", ["cargo", "clippy", "--locked", "--manifest-path", manifest]))
            if run_tests:
                checks.append(("cargo test --lib", ["cargo", "test", "--lib", "--locked", "--manifest-path", manifest]))
            last_cmd = ""
            for _label, cmd in checks:
                proc = run_cmd(cmd, extra_env=extra_env)
                last_cmd = " ".join(cmd)
                if proc.returncode != 0:
                    return ("FAIL", tail(proc), last_cmd)
            return ("PASS", " + ".join(lbl for lbl, _ in checks) + " passed", last_cmd)
        finally:
            if created and sidecar is not None and sidecar.exists():
                sidecar.unlink()

    r.run_step("desktop-rust", _check)


def _is_optional_browser_e2e_skip(entry: str) -> bool:
    return is_optional_browser_e2e_skip(entry, ENV)


def step_js_active_suite(r: Runner) -> None:
    def _run_js() -> tuple[str, str, str]:
        active, drifted_cnt = active_js_tests()
        conc = js_test_concurrency()
        proc = run_cmd(["node", "--experimental-vm-modules", "--test", f"--test-concurrency={conc}", "--test-reporter=tap", *active])
        cmd_desc = f"node --experimental-vm-modules --test --test-concurrency={conc} ({len(active)} active JS files)"
        retried: list[str] = []
        if proc.returncode != 0:
            crashed = tap_sigsegv_only_files(proc.stdout, active)
            if not crashed:
                return ("FAIL", tail(proc, 20), cmd_desc)
            rproc = run_cmd(["node", "--experimental-vm-modules", "--test", "--test-concurrency=1", "--test-reporter=tap", *crashed])
            if rproc.returncode != 0:
                return ("FAIL", tail(rproc, 20), cmd_desc)
            retried = crashed
        c = parse_node_tap_counts(proc.stdout)
        extra = f", tests={c['tests']} pass={c.get('pass', 0)} fail={c.get('fail', 0)} skipped={c.get('skipped', 0)}" if "tests" in c else ""
        if retried:
            extra += f", retried_sigsegv={len(retried)} [{', '.join(Path(p).name for p in retried)}]"
        return ("PASS", f"{len(active)}/{len(active)} active JS test files passed ({drifted_cnt} drifted tracked, concurrency={conc}{extra})", cmd_desc)

    r.run_step("web-js-tests", _run_js)


def step_python_repo_guards(r: Runner) -> None:
    """Run all non-legacy Python repo-guard unittests present in this checkout."""
    guards = (
        ("conflict-markers", "tests/python/server/test_no_conflict_markers.py", "tests.python.server.test_no_conflict_markers"),
        ("i18n-audit-test", "tests/python/server/test_i18n_audit.py", "tests.python.server.test_i18n_audit"),
        ("js-helper-imports", "tests/python/server/test_js_helper_imports.py", "tests.python.server.test_js_helper_imports"),
        ("contract-go-only", "tests/python/contract/test_go_only.py", "tests.python.contract.test_go_only"),
        ("preflight-gates-test", "tests/python/server/test_preflight_gates.py", "tests.python.server.test_preflight_gates"),
        ("contract-inventory", "tests/python/contract/test_contract_inventory.py", "tests.python.contract.test_contract_inventory"),
        ("cli-contract", "tests/python/contract/test_cli_contract.py", "tests.python.contract.test_cli_contract"),
        ("smoke-org-db-isolation", "tests/python/server/test_smoke_org_db_isolation.py", "tests.python.server.test_smoke_org_db_isolation"),
        ("backfill-approval-outcomes", "tests/python/store/test_backfill_approval_outcomes.py", "tests.python.store.test_backfill_approval_outcomes"),
    )
    for step_name, rel_path, module in guards:
        if (ROOT / rel_path).is_file():
            r.run_cmd_step(step_name, [sys.executable, "-B", "-m", "unittest", module])


def step_contracts_and_generators(r: Runner, *, include_bench_contracts: bool = True, include_unit_tests: bool = True) -> None:
    if include_bench_contracts:
        bench = optional_bench_script()
        if bench.is_file():
            r.run_cmd_step("contracts-benchmark", [sys.executable, "-B", str(bench.relative_to(ROOT)), "--mode", "offline", "--suite", "contracts"])
        else:
            r.run_step("contracts-benchmark", lambda: ("SKIP", "private benchmark suite not present", ""))

    if include_unit_tests:
        r.run_cmd_step("contract-go-only", [sys.executable, "-B", "-m", "unittest", "tests.python.contract.test_go_only"])
        if (ROOT / "tests/python/contract/test_contract_inventory.py").is_file():
            r.run_cmd_step("contract-inventory", [sys.executable, "-B", "-m", "unittest", "tests.python.contract.test_contract_inventory"])

    gens = sorted((ROOT / "tests/python/contract").glob("gen_*.py"))
    if gens:
        def _run_gens() -> tuple[str, str, str]:
            failures = []
            for g in gens:
                proc = run_cmd([sys.executable, "-B", str(g.relative_to(ROOT)), "--check"])
                if proc.returncode != 0:
                    failures.append(f"{g.name}: {tail(proc, 3)}")
            return ("FAIL", "\n".join(failures), "gen_*.py --check") if failures else ("PASS", f"{len(gens)}/{len(gens)} generators up to date", "gen_*.py --check")

        r.run_step("contract-generators", _run_gens)


def step_public_export(r: Runner) -> None:
    pub = optional_publish_script()
    if not pub.is_file():
        r.run_step("public-export", lambda: ("SKIP", "maintainer exporter not present in this checkout", ""))
        return

    def _run_pub() -> tuple[str, str, str]:
        with tempfile.TemporaryDirectory(prefix="ark-pub-dryrun-") as tmp:
            cmd = [sys.executable, "-B", str(pub.relative_to(ROOT)), "--output", str(Path(tmp) / "export"), "--dry-run"]
            proc = run_cmd(cmd)
            if proc.returncode != 0:
                return ("FAIL", tail(proc, 20), " ".join(cmd))
        if optional_public_export_test().is_file():
            mod = "tests.python.server.test_public_" + "export"
            ut = run_cmd([sys.executable, "-B", "-m", "unittest", mod])
            if ut.returncode != 0:
                return ("FAIL", tail(ut, 15), f"unittest {mod}")
            return ("PASS", "dry-run export + public export unittest passed", "publish --dry-run + unittest")
        return ("PASS", "dry-run export passed", "publish --dry-run")

    r.run_step("public-export", _run_pub)


def step_android_static(r: Runner) -> None:
    script = ROOT / "ark_studio/android/scripts/perf_ratchet.py"
    if not script.is_file():
        r.run_step("android-perf-ratchet", lambda: ("SKIP", "android perf_ratchet.py not present", ""))
        return
    r.run_cmd_step("android-perf-ratchet", [sys.executable, "-B", str(script.relative_to(ROOT)), "--check", "--static-only"])


def step_android_full(r: Runner, *, strict_tools: bool, release: bool, env_script_vars: dict[str, str]) -> None:
    script = ROOT / "ark_studio/android/scripts/verify_consistency.sh"
    if not script.is_file():
        r.run_step("android-full-qa", lambda: ("SKIP", "android verify_consistency.sh not present", ""))
        return
    aenv = discover_android_env(env_script_vars=env_script_vars)
    if not aenv.get("ready"):
        record_missing_tool(
            r,
            "android-full-qa",
            "android",
            "bash ark_studio/android/scripts/verify_consistency.sh",
            strict_tools=strict_tools,
            release=release,
            detail_prefix=f"Android SDK/Gradle not ready (gradle={aenv.get('gradle') or 'missing'}, sdk={aenv.get('sdk_dir') or 'missing'})",
        )
        step_android_static(r)
        return

    extra: dict[str, str] = {}
    if aenv.get("env_script"):
        extra["ARK_ANDROID_ENV_SCRIPT"] = aenv["env_script"]
    pub = optional_publish_script()
    if pub.is_file():
        extra["ARK_PUBLIC_EXPORT_AUDIT_SCRIPT"] = str(pub)
    pw_env = discover_playwright_env(env_script_vars=env_script_vars)
    for key in ("NODE_PATH", "PLAYWRIGHT_BROWSERS_PATH", "ARK_TEST_BROWSER"):
        if pw_env.get(key):
            extra[key] = pw_env[key]
    r.run_cmd_step("android-full-qa", ["bash", str(script.relative_to(ROOT))], extra_env=extra, ok_detail="all 7 Android QA gates passed")


def step_go_full_race(r: Runner, *, release: bool) -> bool:
    if not which("go"):
        record_missing_tool(r, "go-test-race-all", "go", "go test -race ./...", strict_tools=True, release=release)
        return False
    srv, ge = ROOT / "ark_studio/server", go_clean_env()
    r.run_cmd_step("go-generate", ["go", "generate", "./internal/webui", "./internal/agentdocs"], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-vet", ["go", "vet", "./..."], cwd=srv, extra_env=ge)
    r.run_cmd_step("go-test-race-all", ["go", "test", "-race", "./..."], cwd=srv, extra_env={**ge, "ARK_REQUIRE_EMBEDDED_DOCS": "1"})
    r.run_cmd_step("go-perf-ratchet", ["go", "test", "-count=1", "-run", "TestPerfRatchet", "./internal/sessions", "./internal/server"], cwd=srv, extra_env=ge)
    return True


def build_temp_ark_server(r: Runner, tmp_dir: Path) -> Path | None:
    if not which("go"):
        return None
    bin_path = tmp_dir / "ark-server"
    res = r.run_cmd_step(
        "go-build-temp",
        ["go", "build", "-o", str(bin_path), "./cmd/ark-server"],
        cwd=ROOT / "ark_studio/server",
        extra_env=go_clean_env(),
        ok_detail=f"built {bin_path.name}",
    )
    return bin_path if res.status == "PASS" and bin_path.is_file() else None


def step_temp_server_g3_checks(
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
        p1 = run_cmd([str(bin_path), "docs-check"])
        if p1.returncode != 0:
            return ("FAIL", tail(p1), "ark-server docs-check")
        p2 = run_cmd([str(bin_path), "docs-check", "--docs", str(ROOT / "docs")])
        if p2.returncode != 0:
            return ("FAIL", tail(p2), "ark-server docs-check --docs docs")
        return ("PASS", "embedded & repo docs verified", "ark-server docs-check (+ --docs)")

    r.run_step("docs-check", _docs_check)

    rec = ROOT / "tests/python/contract/record_fixtures.py"
    if rec.is_file():
        r.run_cmd_step("contract-fixtures-check", [sys.executable, "-B", str(rec.relative_to(ROOT)), "--check"])

    harness = ROOT / "tests/python/contract/harness.py"
    if harness.is_file():
        r.run_cmd_step("contract-harness", [sys.executable, "-B", str(harness.relative_to(ROOT))], extra_env={"ARK_CONTRACT_SERVER": str(bin_path)})

    smoke = ROOT / "scripts/dev/smoke_browser_boot.py"
    if smoke.is_file():
        chrome = discover_chromium(env_script_vars=env_script_vars)
        if not chrome:
            record_missing_tool(
                r,
                "browser-boot-smoke",
                "chromium",
                "smoke_browser_boot.py --require-browser",
                strict_tools=strict_tools,
                release=release,
                warn_on_pr=True,
                detail_prefix="headless Chromium not found for browser boot smoke",
            )
        else:
            r.run_cmd_step(
                "browser-boot-smoke",
                [sys.executable, "-B", str(smoke.relative_to(ROOT)), "--binary", str(bin_path), "--require-browser"],
                extra_env={"ARK_SMOKE_CHROME": chrome},
            )


def step_benchmarks_all(r: Runner, bin_path: Path | None, tmp_dir: Path) -> None:
    bench = optional_bench_script()
    if not bench.is_file():
        r.run_step("benchmarks-offline-all", lambda: ("SKIP", "private benchmark suite not present", ""))
        return
    if bin_path is None:
        r.run_step("benchmarks-offline-all", lambda: ("FAIL", "cannot run offline benchmarks: ark-server build failed", ""))
        return
    r.run_cmd_step(
        "benchmarks-offline-all",
        [sys.executable, "-B", str(bench.relative_to(ROOT)), "--mode", "offline", "--suite", "all", "--ark-bin", str(bin_path), "--out", str(tmp_dir / "bench")],
        ok_detail="all 7 offline benchmark & TCK suites passed",
    )


def step_playwright_browser_e2e(
    r: Runner,
    bin_path: Path | None,
    *,
    strict_tools: bool,
    release: bool,
    env_script_vars: dict[str, str],
) -> None:
    browser_tests = sorted(Path(p).relative_to(ROOT).as_posix() for p in glob.glob(str(ROOT / "tests/browser/*.test.cjs")))
    if not browser_tests:
        r.run_step("playwright-browser-e2e", lambda: ("SKIP", "no tests/browser/*.test.cjs found", ""))
        return
    if bin_path is None:
        r.run_step("playwright-browser-e2e", lambda: ("FAIL", "cannot run browser E2E: ark-server build failed", ""))
        return

    pw_env = discover_playwright_env(env_script_vars=env_script_vars)
    if not pw_env.get("_playwright_ok") or not pw_env.get("ARK_TEST_BROWSER"):
        missing = [lbl for cond, lbl in ((not pw_env.get("_playwright_ok"), "Playwright npm package"), (not pw_env.get("ARK_TEST_BROWSER"), "Chromium binary")) if cond]
        record_missing_tool(
            r,
            "playwright-browser-e2e",
            "playwright",
            f"node --test tests/browser/*.test.cjs ({len(browser_tests)} files)",
            strict_tools=strict_tools,
            release=release,
            detail_prefix=f"missing {', '.join(missing)}",
        )
        return

    extra = {"ARK_TEST_SERVER": str(bin_path), "ARK_GPU_QUEUE_DISABLED": "1"}
    for key in ("NODE_PATH", "PLAYWRIGHT_BROWSERS_PATH", "ARK_TEST_BROWSER"):
        if pw_env.get(key):
            extra[key] = pw_env[key]
    conc = browser_test_concurrency()
    with tempfile.TemporaryDirectory(prefix="ark-preflight-pw-home-") as pw_home:
        extra["HOME"] = pw_home
        cmd = ["node", "--test", f"--test-concurrency={conc}", "--test-timeout=240000", "--test-reporter=tap", *browser_tests]
        cmd_desc = f"node --test --test-concurrency={conc} ({len(browser_tests)} Playwright browser E2E files)"

        def _run_pw() -> tuple[str, str, str]:
            proc = run_cmd(cmd, extra_env=extra)
            if proc.returncode != 0:
                return ("FAIL", tail(proc, 20), cmd_desc)
            c = parse_node_tap_counts(proc.stdout)
            if "tests" in c:
                skips = parse_node_tap_skips(proc.stdout)
                unexpected = [s for s in skips if not _is_optional_browser_e2e_skip(s)]
                skip_note = f", env-optional skips: [{'; '.join(skips)}]" if skips else ""
                summary = f"{len(browser_tests)}/{len(browser_tests)} browser E2E files passed (tests={c['tests']}, pass={c.get('pass', 0)}, fail={c.get('fail', 0)}, skipped={c.get('skipped', 0)}, concurrency={conc}{skip_note})"
                if release and (unexpected or c.get("skipped", 0) > len(skips)):
                    bad = "; ".join(unexpected) if unexpected else "unlisted skipped test"
                    return ("FAIL", f"unexpected skipped browser E2E tests in release mode ({bad}): {summary}", cmd_desc)
                return ("PASS", summary, cmd_desc)
            return ("PASS", f"{len(browser_tests)}/{len(browser_tests)} Playwright browser E2E files passed (concurrency={conc})", cmd_desc)

        r.run_step("playwright-browser-e2e", _run_pw)


def step_static_linters(r: Runner, base: str | None, *, strict_tools: bool, release: bool) -> None:
    rev = base or "HEAD~1"
    rev_ok = run_cmd(["git", "rev-parse", "--verify", "--quiet", rev]).returncode == 0

    if which("golangci-lint") and (ROOT / ".golangci.yml").is_file():
        flag = f"--new-from-rev={rev}" if rev_ok else "--new"
        r.run_cmd_step("golangci-lint", ["golangci-lint", "run", "--config", "../../.golangci.yml", flag], cwd=ROOT / "ark_studio/server")
    else:
        record_missing_tool(r, "golangci-lint", "golangci-lint", "golangci-lint run", strict_tools=strict_tools, release=release)

    if which("biome") and (ROOT / "biome.json").is_file():
        r.run_cmd_step("biome", ["biome", "lint", "--config-path=biome.json", "ark_studio/web/js", "tests/js"])
    else:
        record_missing_tool(r, "biome", "biome", "biome lint", strict_tools=strict_tools, release=release)

    if which("ruff"):
        targets = [d for d in ("scripts", "tests/python") if (ROOT / d).is_dir()]
        bench_dir = optional_bench_script().parent
        if bench_dir.is_dir():
            targets.append(bench_dir.relative_to(ROOT).as_posix())
        cfg = ROOT / "ark_studio/python/pyproject.toml"
        cmd = ["ruff", "check"] + (["--config", str(cfg.relative_to(ROOT))] if cfg.is_file() else ["--select", "E9,F63,F7,F82,W605"]) + targets
        r.run_cmd_step("ruff", cmd)
    else:
        record_missing_tool(r, "ruff", "ruff", "ruff check", strict_tools=strict_tools, release=release)

    if which("gitleaks"):
        r.run_cmd_step("gitleaks", ["gitleaks", "git", "--redact", f"--log-opts={rev}..HEAD" if rev_ok else "--log-opts=-n 1"])
    else:
        record_missing_tool(r, "gitleaks", "gitleaks", "gitleaks git", strict_tools=strict_tools, release=release)

    sh_files = sorted(
        p.relative_to(ROOT).as_posix()
        for pat in (".githooks/*", "scripts/dev/*.sh", "scripts/release/*.sh")
        for p in ROOT.glob(pat)
        if p.is_file()
    )
    if sh_files:
        if which("shellcheck"):
            r.run_cmd_step("shellcheck", ["shellcheck", "-S", "error", *sh_files])
        else:
            record_missing_tool(r, "shellcheck", "shellcheck", "shellcheck -S error", strict_tools=strict_tools, release=release)

    wf_files = sorted(p.relative_to(ROOT).as_posix() for p in ROOT.glob(".github/workflows/*.yml") if p.is_file())
    if wf_files:
        if which("actionlint"):
            r.run_cmd_step("actionlint", ["actionlint", *wf_files])
        else:
            record_missing_tool(r, "actionlint", "actionlint", "actionlint", strict_tools=strict_tools, release=release)
