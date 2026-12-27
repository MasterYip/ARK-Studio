// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for Home / MyBoard bottom scroll panels and activity ellipsis (T-1047).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

const read = (rel) => readFileSync(resolve(process.cwd(), rel), "utf8");

test("T-1047: home-layout.css scrolls .ov-panel-body instead of .panel with sticky .panel-head", () => {
  const css = read("ark_studio/web/css/home-layout.css");
  assert.ok(
    css.includes('.hw-widget[data-height-mode="scroll"] .hw-widget-body > .panel > .ov-panel-body'),
    "scroll-mode rule must include .ov-panel-body",
  );
  assert.ok(
    !css.includes('.hw-widget[data-home-widget="due"] .hw-widget-body > .panel > .panel-head'),
    "due/research/support must not use sticky .panel-head inside a padded scroll .panel",
  );
  assert.ok(
    !css.includes('.hw-widget[data-home-widget="support"] .hw-widget-body > .panel > .panel-head'),
    "support must not use sticky .panel-head inside a padded scroll .panel",
  );
  assert.ok(
    css.includes(".ov-runs > .ov-panel-body > .ov-hint + .ov-hint"),
    "support card hint separator must remain compatible with .ov-panel-body wrapper",
  );
  assert.ok(
    /\.hw-widget\[data-height-mode="scroll"\]\s*\.hw-widget-body\s*>\s*\.panel\s*>\s*\.ov-panel-body\s*\{\s*overflow:\s*visible;?\s*\}/.test(css),
    "mobile media query must reset .ov-panel-body overflow to visible",
  );
});

test("T-1047: activity feed .agent-name renders inline so long agent labels ellipsize", () => {
  const css = read("ark_studio/web/css/home-layout.css");
  assert.match(css, /\.ov-feed-txt\s+\.agent-name\s*\{\s*display:\s*inline;?\s*\}/);
});

test("T-1047: duePanel, researchPanel, and homeSupportCard wrap content below .panel-head in .ov-panel-body", () => {
  const overview = read("ark_studio/web/js/views/overview.js");
  const support = read("ark_studio/web/js/support-panel.js");

  const dueStart = overview.indexOf("function duePanel(");
  const dueEnd = overview.indexOf("function blockerText(");
  const dueSrc = overview.slice(dueStart, dueEnd);
  assert.ok(dueSrc.includes('const body = h("div", { class: "ov-panel-body" });'));
  assert.ok(dueSrc.includes("body.append("));
  assert.ok(!dueSrc.includes("panel.append(...["));

  const resStart = overview.indexOf("function researchPanel(");
  const resEnd = overview.indexOf("function activityPanel(");
  const resSrc = overview.slice(resStart, resEnd);
  assert.ok(resSrc.includes('const body = h("div", { class: "ov-panel-body" });'));
  assert.ok(resSrc.includes('body.appendChild(h("div", { class: "ov-rstats" }'));

  const supStart = support.indexOf("export function homeSupportCard(");
  const supEnd = support.indexOf("function gpuLine(");
  const supSrc = support.slice(supStart, supEnd);
  assert.ok(supSrc.includes('const body = h("div", { class: "ov-panel-body" });'));
  assert.ok(supSrc.includes("panel.append(head, body);"));
});
