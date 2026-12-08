#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Architecture ratchet guard for ARK Studio (Go backend, Web JS/CSS, Desktop Rust, Python, scripts).

Enforces monotonically tightening structural limits (D-0238 / T-0328 / T-0455):
  1. New owned source files must stay under the area line ceiling (default 800 lines).
  2. Existing oversized files (> ceiling) are grandfathered at their exact baseline line
     count in scripts/dev/arch_ratchet_baseline.json and may ONLY shrink, never grow.
  3. Web JS static ES module import cycles are ratcheted (zero new cycles permitted).

Usage:
    python3 scripts/dev/arch_ratchet.py --check      # Verify no regressions (exit 1 on failure)
    python3 scripts/dev/arch_ratchet.py --tighten    # Lower baseline ceilings after refactoring
    python3 scripts/dev/arch_ratchet.py --init       # Create/reset baseline from current HEAD
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
from pathlib import Path

BASELINE_REL = Path("scripts/dev/arch_ratchet_baseline.json")

AREA_SPECS = {
    "go_server": {
        "root": "ark_studio/server",
        "exts": {".go"},
        "skip_suffixes": ("_test.go",),
        "skip_prefixes": ("ark_studio/server/internal/server/zz_",),
        "max_new_lines": 800,
    },
    "web_js": {
        "root": "ark_studio/web/js",
        "exts": {".js", ".mjs", ".cjs"},
        "skip_suffixes": (),
        "skip_prefixes": ("ark_studio/web/vendor/",),
        "skip_exact": {"ark_studio/web/js/i18n-en.js", "ark_studio/web/js/i18n-zh.js"},
        "max_new_lines": 800,
    },
    "web_css": {
        "root": "ark_studio/web/css",
        "exts": {".css"},
        "skip_suffixes": (),
        "skip_prefixes": ("ark_studio/web/vendor/",),
        "max_new_lines": 800,
    },
    "desktop_rust": {
        "root": "ark_studio/desktop/src-tauri/src",
        "exts": {".rs"},
        "skip_suffixes": (),
        "skip_prefixes": (),
        "max_new_lines": 800,
    },
    "python_pkg": {
        "root": "ark_studio/python",
        "exts": {".py"},
        "skip_suffixes": (),
        "skip_prefixes": (),
        "max_new_lines": 800,
    },
    "scripts": {
        "root": "scripts",
        "exts": {".py", ".sh", ".mjs", ".js"},
        "skip_suffixes": (),
        "skip_prefixes": ("scripts/bench/",),
        "skip_exact": {"scripts/release/publish_" + "public.py"},
        "max_new_lines": 800,
    },
}

EXCLUDED_DIRS = {".git", "vendor", "node_modules", "target", "dist", "build", "__pycache__"}
IMPORT_RE = re.compile(r"""(?:import|export)\s+(?:[^'"]*?\s+from\s+)?['"](\.[^'"]+)['"]""")


def repo_root() -> Path:
    return Path(__file__).resolve().parents[2]


def count_lines(path: Path) -> int:
    with path.open("rb") as fh:
        return sum(1 for _ in fh)


def scan_oversized(root: Path) -> dict[str, int]:
    oversized: dict[str, int] = {}
    for spec in AREA_SPECS.values():
        base = root / spec["root"]
        if not base.exists():
            continue
        ceiling = spec["max_new_lines"]
        skip_exact = spec.get("skip_exact", set())
        for dirpath, dirnames, filenames in os.walk(base):
            dirnames[:] = sorted(d for d in dirnames if d not in EXCLUDED_DIRS)
            for fname in sorted(filenames):
                p = Path(dirpath) / fname
                if p.suffix.lower() not in spec["exts"]:
                    continue
                rel = p.relative_to(root).as_posix()
                if rel in skip_exact:
                    continue
                if any(rel.endswith(suf) for suf in spec["skip_suffixes"]):
                    continue
                if any(rel.startswith(pre) for pre in spec["skip_prefixes"]):
                    continue
                lines = count_lines(p)
                if lines > ceiling:
                    oversized[rel] = lines
    return dict(sorted(oversized.items()))


def scan_web_js_cycles(root: Path) -> list[list[str]]:
    js_root = root / "ark_studio/web/js"
    if not js_root.exists():
        return []
    graph: dict[str, list[str]] = {}
    for p in sorted(js_root.rglob("*.js")):
        rel = p.relative_to(root).as_posix()
        try:
            text = p.read_text(encoding="utf-8", errors="ignore")
        except OSError:
            continue
        deps: list[str] = []
        for m in IMPORT_RE.finditer(text):
            target = (p.parent / m.group(1)).resolve()
            if target.is_file():
                try:
                    trel = target.relative_to(root).as_posix()
                    if trel.startswith("ark_studio/web/js/"):
                        deps.append(trel)
                except ValueError:
                    pass
        graph[rel] = sorted(set(deps))

    # Tarjan SCC to deterministically report strongly connected components with >= 2 nodes.
    index = 0
    stack: list[str] = []
    on_stack: set[str] = set()
    indices: dict[str, int] = {}
    lowlink: dict[str, int] = {}
    sccs: list[list[str]] = []

    def strongconnect(v: str) -> None:
        nonlocal index
        indices[v] = index
        lowlink[v] = index
        index += 1
        stack.append(v)
        on_stack.add(v)
        for w in graph.get(v, ()):
            if w not in indices:
                strongconnect(w)
                lowlink[v] = min(lowlink[v], lowlink[w])
            elif w in on_stack:
                lowlink[v] = min(lowlink[v], indices[w])
        if lowlink[v] == indices[v]:
            comp: list[str] = []
            while True:
                w = stack.pop()
                on_stack.remove(w)
                comp.append(w)
                if w == v:
                    break
            if len(comp) > 1:
                sccs.append(sorted(comp))

    sys.setrecursionlimit(max(4000, len(graph) * 4))
    for node in sorted(graph):
        if node not in indices:
            strongconnect(node)
    return sorted(sccs)


def load_baseline(root: Path) -> dict:
    bp = root / BASELINE_REL
    if not bp.is_file():
        raise FileNotFoundError(f"Missing baseline {bp}; run with --init first.")
    return json.loads(bp.read_text(encoding="utf-8"))


def save_baseline(root: Path, data: dict) -> None:
    bp = root / BASELINE_REL
    bp.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description="ARK Studio architecture ratchet guard.")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--check", action="store_true")
    group.add_argument("--tighten", action="store_true")
    group.add_argument("--init", action="store_true")
    args = parser.parse_args()

    root = repo_root()
    current_over = scan_oversized(root)
    current_sccs = scan_web_js_cycles(root)
    cycle_members = sorted({n for comp in current_sccs for n in comp})

    if args.init:
        existing_drifted: list[str] = []
        bp = root / BASELINE_REL
        if bp.is_file():
            existing_drifted = json.loads(bp.read_text(encoding="utf-8")).get("known_drifted_js_tests", [])
        data = {
            "max_new_file_lines": 800,
            "oversized_files": current_over,
            "web_js_cycle_members": cycle_members,
            "known_drifted_js_tests": existing_drifted,
        }
        save_baseline(root, data)
        print(f"INIT: recorded {len(current_over)} oversized files, {len(cycle_members)} JS cycle members in {BASELINE_REL}.")
        return 0

    baseline = load_baseline(root)
    base_over: dict[str, int] = baseline.get("oversized_files", {})
    base_cycles: set[str] = set(baseline.get("web_js_cycle_members", []))

    if args.tighten:
        new_over: dict[str, int] = {}
        shrunk = 0
        removed = 0
        for path, old_limit in sorted(base_over.items()):
            cur = current_over.get(path)
            if cur is None:
                removed += 1
                continue
            if cur < old_limit:
                shrunk += 1
                new_over[path] = cur
            else:
                new_over[path] = old_limit
        new_cycles = sorted(set(cycle_members) & base_cycles)
        baseline["oversized_files"] = new_over
        baseline["web_js_cycle_members"] = new_cycles
        save_baseline(root, baseline)
        print(f"TIGHTENED: {shrunk} files lowered, {removed} files graduated below 800 lines; "
              f"remaining oversized={len(new_over)}, cycle_members={len(new_cycles)}.")
        return 0

    # --check mode
    errors: list[str] = []
    for path, lines in current_over.items():
        if path not in base_over:
            errors.append(f"NEW oversized file (>800 lines): {path} ({lines} lines)")
        elif lines > base_over[path]:
            errors.append(f"GROWN oversized file: {path} grew {base_over[path]} -> {lines} (+{lines - base_over[path]})")

    new_cycle_nodes = sorted(set(cycle_members) - base_cycles)
    if new_cycle_nodes:
        errors.append(f"NEW Web JS import cycle members ({len(new_cycle_nodes)}): {', '.join(new_cycle_nodes[:12])}")

    if errors:
        print(f"FAIL: architecture ratchet detected {len(errors)} regression(s):", file=sys.stderr)
        for e in errors:
            print(f"  - {e}", file=sys.stderr)
        return 1

    slack = sum(1 for p, lim in base_over.items() if current_over.get(p, 0) < lim)
    print(f"OK: architecture ratchet passed ({len(current_over)} grandfathered >800L files, "
          f"{len(cycle_members)} JS cycle members; {slack} file(s) ready to --tighten).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
