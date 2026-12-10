#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Android APK Performance Ratchet Guard.

Enforces monotonically tightening performance ceilings so future APK builds can
only get faster and leaner, never regress:
  1. Static performance hazards in app/src/main/java (per-file exact ratchets:
     fullScroll, 2-arg String.replaceAll, regex String.split, inline
     Pattern.compile, removeAllViews, notifyDataSetChanged, BitmapFactory.decode,
     Thread.sleep, new SimpleDateFormat). Zero new files permitted; existing
     counts may only decrease.
  2. Layout XML complexity ceilings in app/src/main/res/layout (nesting depth
     and view count per layout).
  3. Built APK binary, DEX, resource, and WebView bundle payload ratchets
     (app-preview.apk and app-debug.apk).
  4. Runtime JVM hot-path allocation & CPU-time baselines stored in the same
     perf_ratchet_baseline.json and verified by ApkPerformanceRatchetTest in
     Gradle Gate 2.

Usage:
    python3 perf_ratchet.py --check                # Verify static + layouts + built APKs
    python3 perf_ratchet.py --check --static-only  # Verify static hazards + layouts only
    python3 perf_ratchet.py --check --apk-only     # Verify built APKs only
    python3 perf_ratchet.py --tighten              # One-way lower ceilings where improved
    python3 perf_ratchet.py --tighten --jvm-report <file.json>
    python3 perf_ratchet.py --init [--jvm-report <file.json>]
"""

from __future__ import annotations

import argparse
import json
import math
import re
import struct
import sys
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path
from typing import Any

SCRIPT_DIR = Path(__file__).resolve().parent
ANDROID_DIR = SCRIPT_DIR.parent
BASELINE_PATH = SCRIPT_DIR / "perf_ratchet_baseline.json"
MAIN_JAVA_DIR = ANDROID_DIR / "app" / "src" / "main" / "java"
LAYOUT_DIR = ANDROID_DIR / "app" / "src" / "main" / "res" / "layout"

APK_VARIANTS = {
    "directPreview": ANDROID_DIR / "app" / "build" / "outputs" / "apk" / "direct" / "preview" / "app-direct-preview.apk",
    "directDebug": ANDROID_DIR / "app" / "build" / "outputs" / "apk" / "direct" / "debug" / "app-direct-debug.apk",
    "storeDebug": ANDROID_DIR / "app" / "build" / "outputs" / "apk" / "store" / "debug" / "app-store-debug.apk",
}

TRACKED_BUNDLES = (
    "assets/document/renderer.js",
    "assets/force/renderer.js",
    "assets/force/resources.js",
    "assets/force/force.css",
    "res/font/harmonyos_sans_regular.ttf",
)

# Default headroom for APK/DEX/asset byte ratchets so trivial bugfixes or
# versionCode bumps never cause false-positive friction, while bloat regressions
# fail immediately. --tighten ONLY pulls baselines downward when metrics improve.
DEFAULT_APK_TOLERANCES: dict[str, dict[str, float]] = {
    "apk_size_bytes": {"pct": 1.0, "min_delta": 65536},
    "dex_count": {"pct": 0.0, "min_delta": 0},
    "dex_raw_bytes": {"pct": 1.0, "min_delta": 65536},
    "dex_compressed_bytes": {"pct": 1.0, "min_delta": 32768},
    "dex_methods": {"pct": 1.0, "min_delta": 400},
    "dex_classes": {"pct": 1.0, "min_delta": 80},
    "assets_raw_bytes": {"pct": 1.0, "min_delta": 32768},
    "assets_compressed_bytes": {"pct": 1.0, "min_delta": 16384},
    "res_raw_bytes": {"pct": 1.0, "min_delta": 32768},
    "resources_arsc_bytes": {"pct": 2.0, "min_delta": 8192},
}

DEFAULT_BUNDLE_TOLERANCE = {"pct": 1.0, "min_delta": 16384}

DEFAULT_LAYOUT_MAX_DEPTH = 5
DEFAULT_LAYOUT_MAX_VIEWS = 60

BLOCK_COMMENT_RE = re.compile(r"/\*[\s\S]*?\*/")
LINE_COMMENT_RE = re.compile(r"//[^\n]*")
STATIC_ARRAY_DECL_RE = re.compile(r"\bstatic\b[^;{}]*Pattern\s*\[\s*\]\s*[^;{}]*=\s*\{")

HAZARD_PATTERNS: dict[str, re.Pattern[str]] = {
    "fullScroll_calls": re.compile(r"\bfullScroll\s*\("),
    "string_replaceAll_2arg": re.compile(r"\.replaceAll\s*\([^,\n]+,"),
    "string_split_regex": re.compile(r'\.split\s*\(\s*"[^"]*(?:\\\\|\+|\*|\[|\||\?|\()'),
    "removeAllViews_calls": re.compile(r"\bremoveAllViews\s*\("),
    "notifyDataSetChanged_calls": re.compile(r"\bnotifyDataSetChanged\s*\("),
    "bitmap_decode_calls": re.compile(r"\bBitmapFactory\.decode"),
    "thread_sleep_calls": re.compile(r"\bThread\.sleep\s*\("),
    "new_simple_date_format": re.compile(r"\bnew\s+SimpleDateFormat\s*\("),
}


def strip_comments(src: str) -> str:
    return LINE_COMMENT_RE.sub("", BLOCK_COMMENT_RE.sub("", src))


def count_inline_pattern_compile(src_no_comments: str) -> int:
    """Count Pattern.compile(...) invocations that are NOT static field/array initializers."""
    static_array_spans: list[tuple[int, int]] = []
    for m in STATIC_ARRAY_DECL_RE.finditer(src_no_comments):
        brace_start = m.end() - 1
        depth = 0
        end = brace_start
        for idx in range(brace_start, len(src_no_comments)):
            ch = src_no_comments[idx]
            if ch == "{":
                depth += 1
            elif ch == "}":
                depth -= 1
                if depth == 0:
                    end = idx
                    break
        static_array_spans.append((brace_start, end))

    count = 0
    for m in re.finditer(r"Pattern\.compile\s*\(", src_no_comments):
        pos = m.start()
        if any(lo <= pos <= hi for lo, hi in static_array_spans):
            continue
        pre = src_no_comments[max(0, pos - 160):pos]
        last_sep = max(pre.rfind(";"), pre.rfind("{"), pre.rfind("}"))
        stmt_head = pre[last_sep + 1:] if last_sep >= 0 else pre
        if not re.search(r"\bstatic\b", stmt_head):
            count += 1
    return count


def scan_static_hazards(java_root: Path = MAIN_JAVA_DIR) -> dict[str, dict[str, int]]:
    results: dict[str, dict[str, int]] = {name: {} for name in HAZARD_PATTERNS}
    results["inline_pattern_compile"] = {}

    for path in sorted(java_root.rglob("*.java")):
        rel = path.relative_to(java_root).as_posix()
        src = strip_comments(path.read_text(encoding="utf-8"))
        for name, rx in HAZARD_PATTERNS.items():
            c = len(rx.findall(src))
            if c > 0:
                results[name][rel] = c
        inline_c = count_inline_pattern_compile(src)
        if inline_c > 0:
            results["inline_pattern_compile"][rel] = inline_c

    return {k: dict(sorted(v.items())) for k, v in sorted(results.items())}


def _xml_depth_and_views(elem: ET.Element) -> tuple[int, int]:
    children = list(elem)
    if not children:
        return 1, 1
    max_d = 0
    total = 1
    for child in children:
        d, cnt = _xml_depth_and_views(child)
        if d > max_d:
            max_d = d
        total += cnt
    return max_d + 1, total


def scan_layout_xml(layout_dir: Path = LAYOUT_DIR) -> dict[str, dict[str, int]]:
    out: dict[str, dict[str, int]] = {}
    if not layout_dir.is_dir():
        return out
    for xml_path in sorted(layout_dir.glob("*.xml")):
        tree = ET.parse(xml_path)
        depth, views = _xml_depth_and_views(tree.getroot())
        out[xml_path.name] = {"max_depth": depth, "views": views}
    return out


def inspect_apk(apk_path: Path) -> dict[str, Any]:
    size = apk_path.stat().st_size
    dex_count = dex_raw = dex_comp = dex_methods = dex_classes = 0
    assets_raw = assets_comp = res_raw = arsc_raw = 0
    bundles: dict[str, int] = {}

    with zipfile.ZipFile(apk_path) as zf:
        for zi in zf.infolist():
            fn = zi.filename
            if fn.endswith(".dex"):
                dex_count += 1
                dex_raw += zi.file_size
                dex_comp += zi.compress_size
                hdr = zf.read(fn)[:112]
                if len(hdr) >= 100 and hdr[:4] == b"dex\n":
                    m_cnt, = struct.unpack_from("<I", hdr, 88)
                    c_cnt, = struct.unpack_from("<I", hdr, 96)
                    dex_methods += m_cnt
                    dex_classes += c_cnt
            elif fn.startswith("assets/"):
                assets_raw += zi.file_size
                assets_comp += zi.compress_size
            elif fn == "resources.arsc":
                arsc_raw += zi.file_size
            elif fn.startswith("res/"):
                res_raw += zi.file_size

            if fn in TRACKED_BUNDLES:
                bundles[fn] = zi.file_size

    return {
        "apk_size_bytes": size,
        "dex_count": dex_count,
        "dex_raw_bytes": dex_raw,
        "dex_compressed_bytes": dex_comp,
        "dex_methods": dex_methods,
        "dex_classes": dex_classes,
        "assets_raw_bytes": assets_raw,
        "assets_compressed_bytes": assets_comp,
        "res_raw_bytes": res_raw,
        "resources_arsc_bytes": arsc_raw,
        "bundles": dict(sorted(bundles.items())),
    }


def scan_apks() -> dict[str, dict[str, Any]]:
    out: dict[str, dict[str, Any]] = {}
    for variant, apk_path in sorted(APK_VARIANTS.items()):
        if apk_path.is_file():
            out[variant] = inspect_apk(apk_path)
    return out


def allowed_ceiling(baseline_val: int, tol: dict[str, float]) -> int:
    pct = float(tol.get("pct", 0.0))
    min_delta = int(tol.get("min_delta", 0))
    if pct == 0.0 and min_delta == 0:
        return baseline_val
    delta = max(min_delta, int(math.ceil(baseline_val * pct / 100.0)))
    return baseline_val + delta


def load_baseline(path: Path | None = None) -> dict[str, Any]:
    bp = path if path is not None else BASELINE_PATH
    if not bp.is_file():
        raise FileNotFoundError(f"Missing baseline {bp}; run perf_ratchet.py --init first.")
    return json.loads(bp.read_text(encoding="utf-8"))


def save_baseline(data: dict[str, Any], path: Path | None = None) -> None:
    bp = path if path is not None else BASELINE_PATH
    bp.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def merge_jvm_report(existing_jvm: dict[str, Any], report_path: Path, tighten_only: bool) -> tuple[dict[str, Any], int]:
    measured = json.loads(report_path.read_text(encoding="utf-8"))
    benchmarks = dict(existing_jvm.get("benchmarks", {}))
    tightened = 0
    for name, vals in sorted(measured.items()):
        alloc_b = int(vals["alloc_bytes"])
        cpu_ms = round(float(vals["cpu_ms"]), 3)
        if name not in benchmarks or not tighten_only:
            prev = benchmarks.get(name, {})
            benchmarks[name] = {
                "baseline_alloc_bytes": alloc_b,
                "baseline_cpu_ms": cpu_ms,
                "alloc_tolerance_pct": prev.get("alloc_tolerance_pct", 5.0),
                "alloc_min_delta_bytes": prev.get("alloc_min_delta_bytes", 16384),
                "cpu_multiplier": prev.get("cpu_multiplier", 3.0),
                "cpu_floor_ms": prev.get("cpu_floor_ms", 12.0),
            }
        else:
            cur = dict(benchmarks[name])
            if alloc_b < int(cur["baseline_alloc_bytes"]):
                cur["baseline_alloc_bytes"] = alloc_b
                tightened += 1
            if cpu_ms < float(cur["baseline_cpu_ms"]):
                cur["baseline_cpu_ms"] = cpu_ms
                tightened += 1
            benchmarks[name] = cur
    out = dict(existing_jvm)
    out["benchmarks"] = benchmarks
    return out, tightened


def run_init(jvm_report: Path | None) -> int:
    existing = load_baseline() if BASELINE_PATH.is_file() else {}
    hazards = scan_static_hazards()
    layouts = scan_layout_xml()
    apks = scan_apks()

    jvm_section = existing.get(
        "jvm_benchmarks",
        {
            "scaling_ceilings": {
                "fuzzy_search_4x_alloc_ratio": 5.5,
                "markdown_parse_4x_alloc_ratio": 5.0,
            },
            "benchmarks": {},
        },
    )
    if jvm_report is not None:
        jvm_section, _ = merge_jvm_report(jvm_section, jvm_report, tighten_only=False)

    data = {
        "schema_version": 1,
        "policy": "monotonic-ratchet (values may only tighten via --tighten; regressions fail --check)",
        "static_hazards": hazards,
        "layout_xml": {
            "default_max_depth": DEFAULT_LAYOUT_MAX_DEPTH,
            "default_max_views": DEFAULT_LAYOUT_MAX_VIEWS,
            "files": layouts,
        },
        "apk_artifacts": {
            "tolerances": DEFAULT_APK_TOLERANCES,
            "bundle_tolerance": DEFAULT_BUNDLE_TOLERANCE,
            "variants": apks,
        },
        "jvm_benchmarks": jvm_section,
    }
    save_baseline(data)
    total_hazards = sum(sum(files.values()) for files in hazards.values())
    print(
        f"INIT: recorded {total_hazards} static hazard hits across {len(hazards)} categories, "
        f"{len(layouts)} layouts, {len(apks)} APK variant(s), "
        f"{len(jvm_section.get('benchmarks', {}))} JVM benchmark(s) in {BASELINE_PATH.name}."
    )
    return 0


def run_tighten(jvm_report: Path | None) -> int:
    baseline = load_baseline()
    cur_hazards = scan_static_hazards()
    cur_layouts = scan_layout_xml()
    cur_apks = scan_apks()

    tightened_items = 0

    # 1. Tighten static hazards (never add files, never raise counts)
    base_hazards = baseline.get("static_hazards", {})
    for cat, base_files in sorted(base_hazards.items()):
        cur_files = cur_hazards.get(cat, {})
        new_files: dict[str, int] = {}
        for rel, old_limit in sorted(base_files.items()):
            cur_val = cur_files.get(rel, 0)
            if cur_val == 0:
                tightened_items += 1
                continue
            if cur_val < old_limit:
                new_files[rel] = cur_val
                tightened_items += 1
            else:
                new_files[rel] = old_limit
        base_hazards[cat] = new_files
    baseline["static_hazards"] = base_hazards

    # 2. Tighten layout XML ceilings
    base_layout_files = baseline.get("layout_xml", {}).get("files", {})
    for name in list(base_layout_files.keys()):
        if name not in cur_layouts:
            del base_layout_files[name]
            tightened_items += 1
            continue
        for k in ("max_depth", "views"):
            if cur_layouts[name][k] < base_layout_files[name][k]:
                base_layout_files[name][k] = cur_layouts[name][k]
                tightened_items += 1

    # 3. Tighten APK artifact baselines (one-way lower only)
    base_variants = baseline.get("apk_artifacts", {}).get("variants", {})
    for variant, base_m in sorted(base_variants.items()):
        cur_m = cur_apks.get(variant)
        if not cur_m:
            continue
        for metric in DEFAULT_APK_TOLERANCES:
            if metric in cur_m and metric in base_m and cur_m[metric] < base_m[metric]:
                base_m[metric] = cur_m[metric]
                tightened_items += 1
        base_bundles = base_m.get("bundles", {})
        cur_bundles = cur_m.get("bundles", {})
        for bname in list(base_bundles.keys()):
            if bname not in cur_bundles:
                del base_bundles[bname]
                tightened_items += 1
            elif cur_bundles[bname] < base_bundles[bname]:
                base_bundles[bname] = cur_bundles[bname]
                tightened_items += 1

    # 4. Optionally tighten JVM benchmarks from a fresh Gradle report
    if jvm_report is not None:
        jvm_sec, jvm_tight = merge_jvm_report(
            baseline.get("jvm_benchmarks", {}), jvm_report, tighten_only=True
        )
        baseline["jvm_benchmarks"] = jvm_sec
        tightened_items += jvm_tight

    save_baseline(baseline)
    print(f"TIGHTENED: lowered/graduated {tightened_items} ratchet baseline item(s) in {BASELINE_PATH.name}.")
    return 0


def run_check(check_static: bool, check_apk: bool) -> int:
    baseline = load_baseline()
    errors: list[str] = []
    slack = 0

    if check_static:
        cur_hazards = scan_static_hazards()
        base_hazards = baseline.get("static_hazards", {})
        for cat, cur_files in sorted(cur_hazards.items()):
            base_files = base_hazards.get(cat, {})
            for rel, count in sorted(cur_files.items()):
                if rel not in base_files:
                    errors.append(f"[static:{cat}] NEW violation in {rel}: {count} (ceiling=0)")
                elif count > base_files[rel]:
                    errors.append(
                        f"[static:{cat}] REGRESSION in {rel}: {base_files[rel]} -> {count} (+{count - base_files[rel]})"
                    )
            for rel, lim in base_files.items():
                if cur_files.get(rel, 0) < lim:
                    slack += 1

        cur_layouts = scan_layout_xml()
        layout_cfg = baseline.get("layout_xml", {})
        def_depth = int(layout_cfg.get("default_max_depth", DEFAULT_LAYOUT_MAX_DEPTH))
        def_views = int(layout_cfg.get("default_max_views", DEFAULT_LAYOUT_MAX_VIEWS))
        base_layouts = layout_cfg.get("files", {})
        for name, vals in sorted(cur_layouts.items()):
            lim = base_layouts.get(name)
            max_d = int(lim["max_depth"]) if lim else def_depth
            max_v = int(lim["views"]) if lim else def_views
            if vals["max_depth"] > max_d:
                errors.append(f"[layout] {name} nesting depth regressed: {vals['max_depth']} > {max_d}")
            if vals["views"] > max_v:
                errors.append(f"[layout] {name} view count regressed: {vals['views']} > {max_v}")
            if lim and (vals["max_depth"] < max_d or vals["views"] < max_v):
                slack += 1

    if check_apk:
        apk_cfg = baseline.get("apk_artifacts", {})
        tolerances = apk_cfg.get("tolerances", DEFAULT_APK_TOLERANCES)
        bundle_tol = apk_cfg.get("bundle_tolerance", DEFAULT_BUNDLE_TOLERANCE)
        base_variants = apk_cfg.get("variants", {})
        cur_apks = scan_apks()

        if not base_variants:
            errors.append("[apk] No APK variant baselines recorded in perf_ratchet_baseline.json")

        for variant, base_m in sorted(base_variants.items()):
            if variant not in cur_apks:
                errors.append(f"[apk:{variant}] Missing built APK: {APK_VARIANTS[variant]}")
                continue
            cur_m = cur_apks[variant]
            for metric, tol in sorted(tolerances.items()):
                if metric not in base_m:
                    continue
                bval = int(base_m[metric])
                cval = int(cur_m[metric])
                ceil = allowed_ceiling(bval, tol)
                if cval > ceil:
                    errors.append(
                        f"[apk:{variant}] {metric} regressed: {cval:,} > ceiling {ceil:,} (baseline {bval:,})"
                    )
                elif cval < bval:
                    slack += 1

            base_bundles = base_m.get("bundles", {})
            cur_bundles = cur_m.get("bundles", {})
            for bname, bsize in sorted(cur_bundles.items()):
                if bname not in base_bundles:
                    errors.append(f"[apk:{variant}] NEW tracked heavy bundle {bname}: {bsize:,} B")
                    continue
                bbase = int(base_bundles[bname])
                bceil = allowed_ceiling(bbase, bundle_tol)
                if bsize > bceil:
                    errors.append(
                        f"[apk:{variant}] bundle {bname} regressed: {bsize:,} B > ceiling {bceil:,} B (baseline {bbase:,} B)"
                    )
                elif bsize < bbase:
                    slack += 1

    if errors:
        print(f"FAIL: Android APK performance ratchet detected {len(errors)} regression(s):", file=sys.stderr)
        for err in errors:
            print(f"  - {err}", file=sys.stderr)
        return 1

    parts = []
    if check_static:
        parts.append("static hazards + layout XML")
    if check_apk:
        parts.append("APK binary/DEX/assets")
    print(
        f"OK: Android APK performance ratchet passed ({' & '.join(parts)}; "
        f"{slack} metric(s) improved and ready for --tighten)."
    )
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Android APK performance ratchet guard.")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true", help="Fail if any tracked metric regresses.")
    mode.add_argument("--tighten", action="store_true", help="One-way lower baselines where improved.")
    mode.add_argument("--init", action="store_true", help="Initialize baseline from current workspace.")
    parser.add_argument("--static-only", action="store_true", help="Only check static hazards & layouts.")
    parser.add_argument("--apk-only", action="store_true", help="Only check built APK artifacts.")
    parser.add_argument("--jvm-report", type=Path, default=None, help="JSON report from ApkPerformanceRatchetTest.")
    args = parser.parse_args()

    if args.init:
        return run_init(args.jvm_report)
    if args.tighten:
        return run_tighten(args.jvm_report)

    check_static = not args.apk_only
    check_apk = not args.static_only
    return run_check(check_static=check_static, check_apk=check_apk)


if __name__ == "__main__":
    raise SystemExit(main())
