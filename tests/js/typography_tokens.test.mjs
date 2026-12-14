// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const ROOT = path.resolve(import.meta.dirname, "../..");
const CSS_FILES = [
  "ark_studio/web/css/app.css",
  "ark_studio/web/css/mobile.css",
  "ark_studio/web/css/login.css",
  "ark_studio/web/css/startup.css",
  "ark_studio/web/css/quota-bar.css",
  "ark_studio/web/css/auto-approval.css",
];

function stripComments(css) {
  return css.replace(/\/\*[\s\S]*?\*\//g, "");
}

function walkJs(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkJs(full));
    else if (entry.isFile() && entry.name.endsWith(".js")) out.push(full);
  }
  return out;
}

test(":root in app.css defines all global typography tokens with >= 10px floor", () => {
  const css = stripComments(fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8"));
  const rootMatch = css.match(/:root\s*\{([^}]*)\}/);
  assert.ok(rootMatch, "app.css must define :root");
  const rootBody = rootMatch[1];
  const required = [
    "--font-sans", "--font-mono", "--font", "--mono",
    "--fw-regular", "--fw-medium", "--fw-semibold", "--fw-bold",
    "--lh-tight", "--lh-snug", "--lh-normal", "--lh-relaxed",
    "--fs-page", "--fs-heading", "--fs-body", "--fs-ui", "--fs-sm", "--fs-xs", "--fs-2xs",
    "--fs-mono", "--fs-mono-sm",
  ];
  for (const tok of required) {
    assert.ok(rootBody.includes(`${tok}:`), `missing :root token ${tok}`);
  }
  const floorMatch = rootBody.match(/--fs-2xs\s*:\s*([0-9.]+)rem/);
  assert.ok(floorMatch, "--fs-2xs must be in rem");
  assert.ok(parseFloat(floorMatch[1]) >= 0.625, `--fs-2xs floor must be >= 0.625rem (10px), got ${floorMatch[1]}rem`);
});

test("non-vendor CSS uses semantic typography tokens (no raw rem/px font-size or non-standard weights)", () => {
  const badSizes = [];
  const badWeights = [];
  const NON_STANDARD_WEIGHT = /\b(300|550|620|650|720|750|780|800)\b/;

  for (const rel of CSS_FILES) {
    const raw = stripComments(fs.readFileSync(path.join(ROOT, rel), "utf8"));
    // Remove :root{...} and html{...} blocks where base tokens and root font-scale live
    const body = raw
      .replace(/:root(?:\[[^\]]*\])?\s*\{[^}]*\}/g, "")
      .replace(/(^|[}\s])html\s*\{[^}]*\}/g, "$1");

    // 1. Check font-size: declarations
    for (const m of body.matchAll(/font-size\s*:\s*([^;}\n]+)/gi)) {
      const val = m[1].trim();
      if (/^(?:0|inherit|initial|unset)$/i.test(val)) continue;
      if (/^var\(--(?:fs|ss|sp)-/.test(val)) continue;
      if (/^calc\(\s*var\(--(?:fs|ss|sp)-/.test(val)) continue;
      if (/^[0-9.]+em(?:\s*!important)?$/i.test(val)) continue;
      badSizes.push(`${rel}: font-size:${val}`);
    }

    // 2. Check font: shorthands with raw rem/px sizes
    for (const m of body.matchAll(/(?:^|[;{]\s*)font\s*:\s*([^;}\n]+)/gi)) {
      const val = m[1].trim();
      if (/^inherit\b/i.test(val)) continue;
      if (/\b\d*\.?\d+(?:rem|px)\b/i.test(val)) {
        badSizes.push(`${rel}: font:${val}`);
      }
      if (NON_STANDARD_WEIGHT.test(val)) {
        badWeights.push(`${rel}: font:${val}`);
      }
    }

    // 3. Check font-weight: declarations
    for (const m of body.matchAll(/font-weight\s*:\s*([^;}\n]+)/gi)) {
      const val = m[1].trim();
      if (NON_STANDARD_WEIGHT.test(val)) {
        badWeights.push(`${rel}: font-weight:${val}`);
      }
    }
  }

  assert.deepEqual(badSizes.slice(0, 20), [], `Found ${badSizes.length} raw font-size declarations`);
  assert.deepEqual(badWeights.slice(0, 20), [], `Found ${badWeights.length} non-standard font-weight declarations`);
});

test("web JS contains no hardcoded inline px/rem fontSize styles outside Canvas/dom helpers", () => {
  const jsFiles = walkJs(path.join(ROOT, "ark_studio/web/js"));
  const allowed = new Set(["dom.js", "graph.js"]);
  const violations = [];
  for (const full of jsFiles) {
    const base = path.basename(full);
    if (allowed.has(base)) continue;
    const rel = path.relative(ROOT, full);
    const lines = fs.readFileSync(full, "utf8").split("\n");
    lines.forEach((line, idx) => {
      if (/fontSize\s*:\s*["'`]\s*[\d.]+(?:px|rem)\s*["'`]/i.test(line)) {
        violations.push(`${rel}:${idx + 1}: ${line.trim()}`);
      }
      if (/font-size\s*:\s*[\d.]+(?:px|rem)/i.test(line)) {
        violations.push(`${rel}:${idx + 1}: ${line.trim()}`);
      }
    });
  }
  assert.deepEqual(violations.slice(0, 20), [], `Found ${violations.length} hardcoded inline fontSize usages in JS`);
});

test("Inspector links, media, activity, and inline .agent-name use unified semantic typography", () => {
  const css = stripComments(fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8"));
  assert.match(css, /\.read-section>h4\{[^}]*var\(--fs-xs\)/);
  assert.match(css, /\.link-item\{[^}]*var\(--fs-sm\)/);
  assert.match(css, /\.media-preview-trigger\{[^}]*var\(--fs-sm\)/);
  assert.match(css, /\.unit-log\{[^}]*var\(--fs-sm\)/);
  assert.match(css, /(?:^|\n)\.agent-name\{[^}]*font-size:inherit/);
  assert.match(css, /\.agent-row>\.agent-name\{[^}]*min-width:150px/);
});

test("Settings enforces strictly monotonic heading-to-body type scale and hierarchical indentation (T-0652)", () => {
  const css = stripComments(fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8"));
  assert.match(css, /\.settings-title\{[^}]*font-size:var\(--fs-page\)/);
  assert.match(css, /\.settings-page \.settings-content \.panel-head h3\{[^}]*font-size:var\(--fs-heading\)/);
  assert.match(css, /\.settings-page \.settings-content \.settings-sub[^{]*\{[^}]*font-size:var\(--fs-body\)/);
  assert.match(css, /\.harness-accounts-title\{[^}]*font-size:var\(--fs-body\)/);
  assert.match(css, /\.settings-page \.settings-content\{[^}]*font-size:var\(--fs-ui\)/);
  assert.match(css, /\.settings-page \.settings-content \.settings-lead\{[^}]*font-size:var\(--fs-sm\)/);
  assert.match(css, /\.settings-page \.settings-content \.field>label\{[^}]*font-size:var\(--fs-sm\)/);
  assert.match(css, /--settings-indent-1:14px/);
  assert.match(css, /--settings-indent-2:12px/);
  assert.match(css, /\.harness-accounts-list\{[^}]*border-left:1px solid var\(--line-soft\)/);
  assert.match(css, /\.settings-page \.settings-content \.settings-panel>\.panel-head[^{]*\{[^}]*border-bottom:0/);
});
