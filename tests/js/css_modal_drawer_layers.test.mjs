// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Guard against modal dialogs (accept/send-back/confirm/etc.) stacking beneath
// task detail drawers or mobile sidebars (T-0553).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const readCss = (name) =>
  readFileSync(new URL(`../../ark_studio/web/css/${name}`, import.meta.url), "utf8")
    .replace(/\/\*[\s\S]*?\*\//g, "");

function extractRulesWithZIndex(css) {
  const results = [];
  let i = 0;
  const n = css.length;
  function scanBlock(endLimit) {
    while (i < endLimit) {
      while (i < endLimit && /\s/.test(css[i])) i++;
      if (i >= endLimit) break;
      const start = i;
      while (i < endLimit && css[i] !== "{" && css[i] !== "}") i++;
      if (i >= endLimit || css[i] === "}") {
        i++;
        break;
      }
      const header = css.slice(start, i).trim();
      i++; // skip '{'
      // Find matching '}'
      let depth = 1;
      const bodyStart = i;
      while (i < endLimit && depth > 0) {
        if (css[i] === "{") depth++;
        else if (css[i] === "}") depth--;
        i++;
      }
      const bodyEnd = i - 1;
      if (header.startsWith("@media") || header.startsWith("@supports") || header.startsWith("@container")) {
        const savedEnd = i;
        i = bodyStart;
        scanBlock(bodyEnd);
        i = savedEnd;
      } else if (!header.startsWith("@")) {
        const body = css.slice(bodyStart, bodyEnd);
        const matches = [...body.matchAll(/z-index\s*:\s*(\d+)/g)];
        if (matches.length > 0) {
          const z = Number(matches[matches.length - 1][1]);
          for (const sel of header.split(",")) {
            const trimmed = sel.trim().replace(/\s+/g, " ");
            if (trimmed) results.push({ selector: trimmed, z });
          }
        }
      }
    }
  }
  scanBlock(n);
  return results;
}

function zFor(rules, selector) {
  const hits = rules.filter((r) => r.selector === selector);
  assert.ok(hits.length > 0, `Expected CSS rule with z-index for selector "${selector}"`);
  return hits[hits.length - 1].z;
}

test("modal-backdrop sits above every task drawer, mobile sheet, notification drawer, and mobile sidebar", () => {
  const appRules = extractRulesWithZIndex(readCss("app.css"));
  const mobileRules = extractRulesWithZIndex(readCss("mobile.css"));
  const notifRules = extractRulesWithZIndex(readCss("notifications.css"));
  const allRules = [
    ...appRules.map((r) => ({ ...r, file: "app.css" })),
    ...mobileRules.map((r) => ({ ...r, file: "mobile.css" })),
    ...notifRules.map((r) => ({ ...r, file: "notifications.css" })),
  ];

  const modalZ = zFor(appRules, ".modal-backdrop");
  // mobile.css must never lower .modal-backdrop below its app.css z-index
  for (const r of mobileRules) {
    if (r.selector === ".modal-backdrop") {
      assert.ok(
        r.z >= modalZ,
        `mobile.css lowered .modal-backdrop z-index (${r.z} < ${modalZ})`,
      );
    }
  }

  // Every drawer, drawer-backdrop, mobile menu, and mobile sidebar must stay strictly under .modal-backdrop
  const mustStayBelowModal = allRules.filter(({ selector }) =>
    /(^|[ >+~])\.drawer(\b|[.:])/.test(selector) ||
    /\.drawer-backdrop\b/.test(selector) ||
    /\.wb-notif-drawer\b/.test(selector) ||
    /\.mobile-menu-backdrop\b/.test(selector) ||
    /\.sw-side\b/.test(selector) ||
    /\.chat-side\b/.test(selector) ||
    /\.sw-mobile-scrim\b/.test(selector) ||
    /\.chat-scrim\b/.test(selector),
  );
  assert.ok(mustStayBelowModal.length >= 10, `Expected >=10 drawer/sidebar z-index rules, got ${mustStayBelowModal.length}`);

  for (const r of mustStayBelowModal) {
    assert.ok(
      modalZ > r.z,
      `.modal-backdrop (z=${modalZ}) must be strictly above ${r.file} "${r.selector}" (z=${r.z})`,
    );
  }
});

test("modal variants, toasts, and overlays keep monotonic stacking hierarchy", () => {
  const appRules = extractRulesWithZIndex(readCss("app.css"));
  const modalZ = zFor(appRules, ".modal-backdrop");
  const historyZ = zFor(appRules, ".modal-backdrop.history-backdrop");
  const mediaPreviewZ = zFor(appRules, ".modal-backdrop.media-preview-backdrop");
  const raisedModalZ = zFor(appRules, ".modal-backdrop.raised");
  const toastZ = zFor(appRules, ".toast-wrap");
  const mentionZ = zFor(appRules, ".mention-pop");

  assert.ok(historyZ >= modalZ, `history-backdrop (${historyZ}) must be >= modal-backdrop (${modalZ})`);
  assert.ok(mediaPreviewZ > modalZ, `media-preview-backdrop (${mediaPreviewZ}) must be > modal-backdrop (${modalZ})`);
  assert.ok(raisedModalZ > mediaPreviewZ, `modal-backdrop.raised (${raisedModalZ}) must be > media-preview-backdrop (${mediaPreviewZ})`);
  assert.ok(toastZ > modalZ, `toast-wrap (${toastZ}) must be > modal-backdrop (${modalZ})`);
  assert.ok(toastZ > raisedModalZ, `toast-wrap (${toastZ}) must be > modal-backdrop.raised (${raisedModalZ})`);
  assert.ok(mentionZ > raisedModalZ, `mention-pop (${mentionZ}) must be > modal-backdrop.raised (${raisedModalZ})`);
});
