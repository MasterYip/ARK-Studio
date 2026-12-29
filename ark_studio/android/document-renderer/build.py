# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Rebuild the checked-in offline reader with esbuild 0.25.12 (ESBUILD or PATH)."""
import gzip
import os
from pathlib import Path
import subprocess
import re

source = Path(__file__).resolve().parent
compiler = os.environ.get("ESBUILD", "esbuild")
version = subprocess.check_output([compiler, "--version"], text=True).strip()
if version != "0.25.12":
    raise SystemExit(f"Expected esbuild 0.25.12, found {version}")

# Keep the Web and Android document renderers on one table CSS source. The
# Android asset keeps the same marked block in Git so source guards can compare
# it, while this build step makes drift fail fast and copies the Web block
# deterministically before bundling the renderer.
shared_start = "/* BEGIN shared Markdown table styles (Web + Android document renderer) */"
shared_end = "/* END shared Markdown table styles (Web + Android document renderer) */"
web_css = source.parent.parent / "web/css/bookmarks.css"
android_css = source.parent / "app/src/main/assets/document/style.css"
web_text = web_css.read_text(encoding="utf-8")
match = re.search(re.escape(shared_start) + r".*?" + re.escape(shared_end), web_text, re.S)
if not match:
    raise SystemExit(f"Missing shared Markdown table CSS block in {web_css}")
shared_block = match.group(0)
android_text = android_css.read_text(encoding="utf-8")
android_match = re.search(re.escape(shared_start) + r".*?" + re.escape(shared_end), android_text, re.S)
if not android_match:
    raise SystemExit(f"Missing generated Markdown table CSS block in {android_css}")
if android_match.group(0) != shared_block:
    android_css.write_text(android_text[:android_match.start()] + shared_block
                           + android_text[android_match.end():], encoding="utf-8")
data = subprocess.check_output(
    [compiler, "document.js", "--bundle", "--format=iife", "--target=chrome80",
     "--minify", "--charset=utf8", "--legal-comments=inline"], cwd=source
)
asset = source.parent / "app/src/main/assets/document/renderer.js.gz"
with asset.open("wb") as stream, gzip.GzipFile(fileobj=stream, filename="", mode="wb", mtime=0) as output:
    output.write(data)
