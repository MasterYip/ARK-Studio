#!/usr/bin/env node
// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Generates ark_studio/web/css/color-tokens.css from design/color-tokens.json.
// Usage: node scripts/gen_color_tokens.mjs [--check]

import { readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, "..");
const SOURCE_PATH = resolve(ROOT, "design/color-tokens.json");
const CSS_OUT_PATH = resolve(ROOT, "ark_studio/web/css/color-tokens.css");

function emitRoleVars(roles) {
  const lines = [];
  for (const [role, tokens] of Object.entries(roles)) {
    lines.push(
      `  --sem-${role}: ${tokens.base};` +
      ` --sem-${role}-solid: ${tokens.solid};` +
      ` --sem-on-${role}: ${tokens.on};` +
      ` --sem-${role}-bg: ${tokens.bg};` +
      ` --sem-${role}-soft: ${tokens.bg};` +
      ` --sem-${role}-border: ${tokens.border};`
    );
  }
  if (roles.seen) {
    lines.push(`  --sem-seen-ink: ${roles.seen.base};`);
  }
  return lines;
}

function emitRankVars(rank) {
  if (!rank) return [];
  const entries = Object.entries(rank).map(([k, v]) => `--sem-rank-${k}: ${v};`);
  return [`  ${entries.join(" ")}`];
}

function emitBlock(selector, theme) {
  const lines = [
    ...emitRoleVars(theme.roles),
    ...emitRankVars(theme.rank),
  ];
  return `${selector} {\n${lines.join("\n")}\n}`;
}

export function buildColorTokensCss(spec) {
  const { themes } = spec;
  const sections = [
    "/*",
    " * Copyright (c) 2026 Raymon Yip (MasterYip).",
    " * SPDX-License-Identifier: AGPL-3.0-only",
    " */",
    "",
    "/* Generated from design/color-tokens.json by scripts/gen_color_tokens.mjs — do not edit by hand. */",
    "/* Unified Semantic Color System (D-0113, D-0114). */",
    "",
    emitBlock(":root,\n:root[data-theme=\"light\"]", themes.light),
    "",
    emitBlock(":root[data-theme=\"dark\"]", themes.dark),
    "",
    emitBlock(":root[data-theme=\"dark\"][data-dark-soft=\"on\"]", themes["dark-soft"]),
    "",
    emitBlock(":root[data-contrast=\"high\"],\n:root[data-theme=\"high-contrast\"],\n:root[data-theme=\"light\"][data-contrast=\"high\"]", themes["high-contrast"]),
    "",
    emitBlock(":root[data-theme=\"dark\"][data-contrast=\"high\"]", themes["high-contrast-dark"]),
    "",
    "/* Settings > Appearance: collapsible semantic status colors & live preview strip (D-0114). */",
    ".sem-preview-bar {",
    "  display: flex;",
    "  flex-wrap: wrap;",
    "  align-items: center;",
    "  gap: 6px;",
    "  padding: 8px 10px;",
    "  margin: 8px 0 10px;",
    "  border: 1px solid var(--line-soft);",
    "  border-radius: var(--radius-sm, 8px);",
    "  background: var(--bg2);",
    "}",
    ".sem-preview-label {",
    "  font-size: var(--fs-2xs);",
    "  font-weight: var(--fw-semibold, 600);",
    "  color: var(--mute);",
    "  margin-right: 4px;",
    "  white-space: nowrap;",
    "}",
    ".sem-preview-chip {",
    "  display: inline-flex;",
    "  align-items: center;",
    "  gap: 5px;",
    "  padding: 2px 8px;",
    "  border-radius: 99px;",
    "  font-size: var(--fs-2xs);",
    "  font-weight: var(--fw-bold, 700);",
    "  line-height: var(--lh-snug, 1.35);",
    "  font-variant-numeric: tabular-nums;",
    "  white-space: nowrap;",
    "  border: 1px solid transparent;",
    "}",
    ".sem-preview-chip.is-unread { background: var(--sem-unread-solid); color: var(--sem-on-unread); }",
    ".sem-preview-chip.is-seen { background: var(--sem-seen-bg); color: var(--sem-seen); border-color: var(--sem-seen-border); }",
    ".sem-preview-chip.is-running { background: var(--sem-running-bg); color: var(--sem-running); border-color: var(--sem-running-border); }",
    ".sem-preview-chip.is-ok { background: var(--sem-ok-bg); color: var(--sem-ok); border-color: var(--sem-ok-border); }",
    ".sem-preview-chip.is-warn { background: var(--sem-warn-bg); color: var(--sem-warn); border-color: var(--sem-warn-border); }",
    ".sem-preview-chip.is-error { background: var(--sem-error-bg); color: var(--sem-error); border-color: var(--sem-error-border); }",
    ".sem-preview-chip.is-comment { background: var(--sem-comment-bg); color: var(--sem-comment); border-color: var(--sem-comment-border); }",
    ".sem-preview-chip.is-assigned { background: var(--sem-assigned-bg); color: var(--sem-assigned); border-color: var(--sem-assigned-border); }",
    ".sem-preview-dot {",
    "  width: 6px;",
    "  height: 6px;",
    "  border-radius: 99px;",
    "  background: currentColor;",
    "  flex: none;",
    "}",
    ".sem-group-details {",
    "  margin: 8px 0 10px;",
    "  border: 1px solid var(--line-soft);",
    "  border-radius: var(--radius-sm, 8px);",
    "  background: var(--bg2);",
    "  padding: 6px 10px;",
    "}",
    ".sem-group-details > summary {",
    "  cursor: pointer;",
    "  font-size: var(--fs-xs);",
    "  font-weight: var(--fw-semibold, 600);",
    "  color: var(--sub);",
    "  user-select: none;",
    "  list-style: none;",
    "  display: flex;",
    "  align-items: center;",
    "  justify-content: space-between;",
    "  gap: 8px;",
    "  padding: 2px 0;",
    "}",
    ".sem-group-details > summary::-webkit-details-marker { display: none; }",
    ".sem-group-details > summary::after {",
    "  content: \"+\";",
    "  font-family: var(--font-mono);",
    "  font-size: var(--fs-sm);",
    "  color: var(--mute);",
    "}",
    ".sem-group-details[open] > summary::after { content: \"-\"; }",
    ".sem-group-details > .palette-grid { margin: 8px 0 2px; }",
    ".sem-group-hint {",
    "  margin: 4px 0 0;",
    "  font-size: var(--fs-2xs);",
    "  color: var(--mute);",
    "}",
    ".settings-inherited .sem-group-details { opacity: .6; }",
    "",
  ];
  return sections.join("\n");
}

function main() {
  const check = process.argv.includes("--check");
  const spec = JSON.parse(readFileSync(SOURCE_PATH, "utf8"));
  const css = buildColorTokensCss(spec);
  if (check) {
    let existing = "";
    try { existing = readFileSync(CSS_OUT_PATH, "utf8"); } catch { existing = ""; }
    if (existing !== css) {
      console.error("ark_studio/web/css/color-tokens.css is out of date. Run: node scripts/gen_color_tokens.mjs");
      process.exit(1);
    }
    console.log("color-tokens.css is up to date.");
    return;
  }
  writeFileSync(CSS_OUT_PATH, css, "utf8");
  console.log(`Generated ${CSS_OUT_PATH}`);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main();
}
