#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Glossary and duplicate-key checks for ark_studio/web/js/i18n-zh.js."""
from __future__ import annotations

import bisect
import json
import re
from pathlib import Path

GLOSSARY_BANNED_TERMS = (
    "力导向",
    "力导图",
    "硬红线",
    "硬安全红线",
    "降级（Tab）",
    "工程空间",
    "派发契约",
    "运行契约",
    "幂等投递键",
    "加密落库",
    "图谱控制面",
    "思维图",
    "论点",
    "提供商",
    "覆写",
    "接入本地电脑",
)


def glossary_audit(path: Path, tokenize, dict_names: dict[str, str], rel_fn) -> dict:
    """Scan i18n-zh.js for duplicate keys and banned P0 glossary terms."""
    src = path.read_text(encoding="utf-8")
    nl = [m.start() for m in re.finditer("\n", src)]

    def line_of(pos: int) -> int:
        return bisect.bisect_left(nl, pos) + 1

    toks, _ = tokenize(src)
    seen: dict[str, int] = {}
    duplicates: list[dict] = []
    banned_hits: list[dict] = []
    term_counts: dict[str, int] = {term: 0 for term in GLOSSARY_BANNED_TERMS}
    i = 0
    while i < len(toks) - 3:
        a, b, c, d = toks[i:i + 4]
        if a.kind == "ident" and a.val == "const" and b.kind == "ident" and c.val == "=" and d.val == "{" \
                and b.val in dict_names:
            depth, j = 1, i + 4
            while j < len(toks) and depth:
                tk = toks[j]
                if tk.kind == "punct" and tk.val in "([{":
                    depth += 1
                elif tk.kind == "punct" and tk.val in ")]}":
                    depth -= 1
                elif depth == 1 and tk.kind == "str" and j + 2 < len(toks) and toks[j + 1].val == ":" \
                        and toks[j - 1].val in ("{", ","):
                    key = tk.val
                    ln = line_of(tk.pos)
                    if key in seen:
                        duplicates.append({"key": key, "first_line": seen[key], "line": ln})
                    else:
                        seen[key] = ln
                    val_tok = toks[j + 2]
                    val = val_tok.val if val_tok.kind == "str" else val_tok.static
                    for term in GLOSSARY_BANNED_TERMS:
                        if term in val:
                            term_counts[term] += 1
                            banned_hits.append({"term": term, "key": key, "line": ln, "value": val})
                j += 1
            i = j
        else:
            i += 1
    return {
        "file": rel_fn(path),
        "duplicate_count": len(duplicates),
        "duplicates": duplicates,
        "banned_total": len(banned_hits),
        "term_counts": {k: v for k, v in term_counts.items() if v},
        "banned_hits": banned_hits,
    }


def run_glossary_cli(args, path: Path, tokenize, dict_names: dict[str, str], rel_fn) -> int:
    g = glossary_audit(path, tokenize, dict_names, rel_fn)
    if args.json:
        print(json.dumps(g, ensure_ascii=False, indent=1))
    else:
        print(f'glossary check ({g["file"]}): '
              f'duplicates {g["duplicate_count"]}, banned term hits {g["banned_total"]}')
        for dup in g["duplicates"]:
            print(f'  [dup] {dup["key"]} (lines {dup["first_line"]}, {dup["line"]})')
        for term, count in sorted(g["term_counts"].items()):
            print(f'  [term] {term}: {count}')
        if args.list:
            for hit in g["banned_hits"]:
                print(f'  {g["file"]}:{hit["line"]}: [{hit["term"]}] {hit["key"]} = {hit["value"]!r}')
    return 1 if (args.strict and (g["duplicate_count"] or g["banned_total"])) else 0
