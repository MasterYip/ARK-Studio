# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""TAP output parsers and Node test helpers for preflight_steps.py."""
from __future__ import annotations

import os
from pathlib import Path
import re


def relocate_in_repo_tmpdir(env: dict[str, str], repo_root: Path) -> None:
    """Relocate TMPDIR/TEMP/TMP outside repo_root so git check-ignore never skips temp fixtures (T-1004)."""
    root_resolved = repo_root.resolve()
    outside: str | None = None
    candidates: list[Path] = []
    if os.name != "nt":
        candidates.append(Path("/tmp"))
    for raw in (os.environ.get("XDG_RUNTIME_DIR"), "/var/tmp"):
        if raw:
            candidates.append(Path(raw))
    for cand in candidates:
        try:
            resolved = cand.resolve()
            if resolved != root_resolved and not resolved.is_relative_to(root_resolved):
                if resolved.is_dir() and os.access(resolved, os.W_OK | os.X_OK):
                    outside = str(resolved)
                    break
        except OSError:
            continue
    for key in ("TMPDIR", "TEMP", "TMP"):
        raw = env.get(key, "").strip()
        if not raw:
            continue
        try:
            p = Path(raw).resolve()
            in_repo = p == root_resolved or p.is_relative_to(root_resolved)
        except OSError:
            in_repo = False
        if in_repo:
            if outside:
                env[key] = outside
            else:
                env.pop(key, None)


def parse_node_tap_counts(stdout: str) -> dict[str, int]:
    counts: dict[str, int] = {}
    for key in ("tests", "pass", "fail", "skipped"):
        matches = re.findall(rf"(?m)^#\s+{key}\s+(\d+)\s*$", stdout or "")
        if matches:
            counts[key] = int(matches[-1])
    return counts


def parse_node_tap_skips(stdout: str) -> list[str]:
    skips: list[str] = []
    for m in re.finditer(r"(?m)^\s*ok\s+\d+\s+-\s+(.+?)\s+#\s*SKIP\b(.*)$", stdout or ""):
        name, reason = m.group(1).strip(), m.group(2).strip()
        skips.append(f"{name} ({reason})" if reason else name)
    return skips


def is_optional_browser_e2e_skip(entry: str, env: dict[str, str]) -> bool:
    low = entry.lower()
    if "webkit is not installed" in low and low.startswith("webkit:"):
        return True
    if not env.get("ARK_E2E_URL") and low.startswith("project permission matrix:"):
        return True
    return False


def tap_sigsegv_only_files(stdout: str, active: list[str]) -> list[str]:
    """Return active JS files ONLY if every TAP failure was a Node VM worker SIGSEGV."""
    blocks = list(re.finditer(r"(?ms)^not ok \d+ - (.+?)\n(.*?)(?=^(?:ok |not ok |\d+\.\.\d+)|\Z)", stdout or ""))
    if not blocks:
        return []
    out: list[str] = []
    for m in blocks:
        label, body = m.group(1).strip(), m.group(2)
        if "signal: 'SIGSEGV'" not in body and 'signal: "SIGSEGV"' not in body:
            return []
        match = next((f for f in active if label.endswith(f)), None)
        if not match:
            return []
        if match not in out:
            out.append(match)
    return out
