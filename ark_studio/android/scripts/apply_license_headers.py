#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Batch-apply or verify the standardized ARK-Studio license header under ark_studio/android/.

Usage:
    python3 apply_license_headers.py          # Apply headers idempotently
    python3 apply_license_headers.py --check  # Fail (exit 1) if any owned file lacks header
"""

from __future__ import annotations

import argparse
import os
import sys
from pathlib import Path

COPYRIGHT_MARKER = "Copyright (c) 2026 Raymon Yip (MasterYip)."
SPDX_MARKER = "SPDX-License-Identifier: AGPL-3.0-only"

C_STYLE_HEADER = (
    "/*\n"
    f" * {COPYRIGHT_MARKER}\n"
    f" * {SPDX_MARKER}\n"
    " */\n"
)

HASH_STYLE_HEADER = (
    f"# {COPYRIGHT_MARKER}\n"
    f"# {SPDX_MARKER}\n"
)

C_STYLE_EXTS = {".java", ".js", ".cjs", ".gradle"}
HASH_STYLE_EXTS = {".py", ".sh"}

EXCLUDED_DIRS = {
    ".git",
    ".gradle",
    "build",
    "node_modules",
    "__pycache__",
}

EXCLUDED_REL_PREFIXES = (
    "app/build",
    "gradle/wrapper",
    "app/src/main/assets/document",
)


def is_excluded(rel_posix: str) -> bool:
    for prefix in EXCLUDED_REL_PREFIXES:
        if rel_posix == prefix or rel_posix.startswith(prefix + "/"):
            return True
    return False


def has_standard_header(text: str) -> bool:
    head = "\n".join(text.splitlines()[:10])
    return COPYRIGHT_MARKER in head and SPDX_MARKER in head


def apply_header(path: Path, text: str) -> str:
    ext = path.suffix.lower()
    if ext in C_STYLE_EXTS:
        # Insert before package/code; separate with a single blank line if not already empty
        return C_STYLE_HEADER + "\n" + text.lstrip("\n")
    if ext in HASH_STYLE_EXTS:
        lines = text.splitlines(keepends=True)
        if lines and lines[0].startswith("#!"):
            shebang = lines[0]
            rest = "".join(lines[1:]).lstrip("\n")
            return shebang + HASH_STYLE_HEADER + rest
        return HASH_STYLE_HEADER + text.lstrip("\n")
    return text


def iter_owned_files(android_root: Path):
    for root, dirs, files in os.walk(android_root):
        dirs[:] = sorted(d for d in dirs if d not in EXCLUDED_DIRS)
        root_path = Path(root)
        rel_root = root_path.relative_to(android_root).as_posix()
        if rel_root != "." and is_excluded(rel_root):
            dirs[:] = []
            continue
        for fname in sorted(files):
            fpath = root_path / fname
            ext = fpath.suffix.lower()
            if ext not in C_STYLE_EXTS and ext not in HASH_STYLE_EXTS:
                continue
            rel = fpath.relative_to(android_root).as_posix()
            if is_excluded(rel):
                continue
            yield fpath, rel


def main() -> int:
    parser = argparse.ArgumentParser(description="Apply or check ARK-Studio license headers.")
    parser.add_argument("--check", action="store_true", help="Check only; exit 1 if any file is missing the header.")
    parser.add_argument("--root", type=Path, default=None, help="Android root directory (defaults to parent of scripts/).")
    args = parser.parse_args()

    android_root = (args.root or Path(__file__).resolve().parent.parent).resolve()
    total = 0
    missing: list[str] = []
    updated = 0

    for fpath, rel in iter_owned_files(android_root):
        total += 1
        text = fpath.read_text(encoding="utf-8")
        if has_standard_header(text):
            continue
        missing.append(rel)
        if not args.check:
            new_text = apply_header(fpath, text)
            fpath.write_text(new_text, encoding="utf-8")
            updated += 1

    if args.check:
        if missing:
            print(f"[FAIL] {len(missing)}/{total} owned Android files missing standard SPDX/Copyright header:", file=sys.stderr)
            for rel in missing[:50]:
                print(f"  - {rel}", file=sys.stderr)
            if len(missing) > 50:
                print(f"  ... and {len(missing) - 50} more", file=sys.stderr)
            return 1
        print(f"[OK] {total}/{total} owned Android files have standardized Copyright/SPDX header.")
        return 0

    print(f"[OK] Scanned {total} owned Android files; updated {updated}; already compliant {total - updated}.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
