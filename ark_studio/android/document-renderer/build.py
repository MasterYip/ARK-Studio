# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Rebuild the checked-in offline reader with esbuild 0.25.12 (ESBUILD or PATH)."""
import gzip
import os
from pathlib import Path
import subprocess

source = Path(__file__).resolve().parent
compiler = os.environ.get("ESBUILD", "esbuild")
version = subprocess.check_output([compiler, "--version"], text=True).strip()
if version != "0.25.12":
    raise SystemExit(f"Expected esbuild 0.25.12, found {version}")
data = subprocess.check_output(
    [compiler, "document.js", "--bundle", "--format=iife", "--target=chrome80",
     "--minify", "--charset=utf8", "--legal-comments=inline"], cwd=source
)
asset = source.parent / "app/src/main/assets/document/renderer.js.gz"
with asset.open("wb") as stream, gzip.GzipFile(fileobj=stream, filename="", mode="wb", mtime=0) as output:
    output.write(data)
