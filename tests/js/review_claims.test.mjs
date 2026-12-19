// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import assert from "node:assert/strict";
import test from "node:test";

// Minimal DOM shim for testing renderClaimChecksBanner in Node.
class FakeNode {
  constructor(tag) {
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.style = {};
    this.children = [];
    this.hidden = false;
    this.textContent = "";
    this.className = "";
  }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k]; }
  append(...nodes) {
    for (const n of nodes) {
      if (n === null || n === undefined || n === false) continue;
      this.children.push(n);
      if (typeof n === "string") this.textContent += n;
      else if (n.textContent) this.textContent += n.textContent;
    }
  }
  appendChild(n) { this.append(n); return n; }
  addEventListener(evt, fn) { this["on" + evt] = fn; }
}
globalThis.Node = FakeNode;

globalThis.document = {
  baseURI: "http://127.0.0.1:8443/",
  createElement: (tag) => new FakeNode(tag),
  createTextNode: (txt) => Object.assign(new FakeNode("#text"), { textContent: String(txt) }),
  documentElement: { lang: "zh-CN", dataset: {} },
};
globalThis.window = globalThis;
globalThis.location = { href: "http://127.0.0.1:8443/", origin: "http://127.0.0.1:8443", search: "" };
globalThis.navigator = { language: "zh-CN" };
globalThis.localStorage = { getItem: () => null, setItem: () => {} };

const { renderClaimChecksBanner, createClaimChecksCompact } = await import("../../ark_studio/web/js/review-claims.js");
const { parseBoardFeed } = await import("../../ark_studio/web/js/feed/feed-parse.js");

test("renderClaimChecksBanner returns null when no claims exist", () => {
  assert.equal(renderClaimChecksBanner(null), null);
  assert.equal(renderClaimChecksBanner({ summary: { total: 0 }, items: [] }), null);
});

test("renderClaimChecksBanner renders collapsed green banner when all claims pass", () => {
  const el = renderClaimChecksBanner({
    ok: true,
    summary: { total: 2, passed: 2, errors: 0, warnings: 0, info: 0 },
    items: [
      { kind: "unit_ref", severity: "ok", target: "T-0504", message: "Verified" },
      { kind: "media_ref", severity: "ok", target: "media:12", message: "Verified" },
    ],
  });
  assert.equal(el.className, "claim-checks-banner ok");
  assert.equal(el.dataset.claimChecks, "ok");
  const list = el.children[1];
  assert.equal(list.hidden, true);
  // Clicking header expands list
  el.children[0].onclick();
  assert.equal(list.hidden, false);
});

test("renderClaimChecksBanner auto-expands and sorts errors first", () => {
  const el = renderClaimChecksBanner({
    ok: false,
    summary: { total: 3, passed: 1, errors: 1, warnings: 1, info: 0 },
    items: [
      { kind: "unit_ref", severity: "ok", target: "T-0504", message: "ok" },
      { kind: "file_path", severity: "warning", target: "/tmp/missing", message: "missing" },
      { kind: "media_ref", severity: "error", target: "media:999", message: "missing media" },
    ],
  });
  assert.equal(el.className, "claim-checks-banner err");
  const list = el.children[1];
  assert.equal(list.hidden, false);
  assert.equal(list.children[0].dataset.claimSeverity, "error");
  assert.equal(list.children[1].dataset.claimSeverity, "warning");
  assert.equal(list.children[2].dataset.claimSeverity, "ok");
});

test("createClaimChecksCompact renders concise status pill and toggles detail on click", () => {
  assert.equal(createClaimChecksCompact(null), null);
  assert.equal(createClaimChecksCompact({ summary: { total: 0 }, items: [] }), null);

  const okW = createClaimChecksCompact({
    ok: true,
    summary: { total: 4, passed: 4, errors: 0, warnings: 0, info: 0 },
    items: [{ kind: "unit_ref", severity: "ok", target: "T-0518", message: "Verified" }],
  });
  assert.equal(okW.pill.dataset.claimChecks, "ok");
  assert.match(okW.pill.textContent, /4/);
  assert.equal(okW.detail.hidden, true);

  let stopped = false;
  okW.pill.onclick({ stopPropagation() { stopped = true; } });
  assert.equal(stopped, true);
  assert.equal(okW.detail.hidden, false);
  assert.equal(okW.pill.getAttribute("aria-expanded"), "true");

  const errW = createClaimChecksCompact({
    ok: false,
    summary: { total: 3, passed: 1, errors: 1, warnings: 1, info: 0 },
    items: [
      { kind: "unit_ref", severity: "ok", target: "T-0518", message: "ok" },
      { kind: "file_path", severity: "warning", target: "/tmp/a", message: "missing" },
      { kind: "media_ref", severity: "error", target: "media:99", message: "not found" },
    ],
  }, { compact: true });
  assert.equal(errW.pill.dataset.claimChecks, "err");
  assert.equal(errW.pill.dataset.claimErrors, "1");
  assert.equal(errW.pill.dataset.claimWarnings, "1");
  assert.equal(errW.detail.hidden, true);
});

test("createClaimChecksCompact caps expanded rows and shows the remaining count", () => {
  const items = Array.from({ length: 10 }, (_, i) => ({
    kind: "file_path", severity: "warning", target: `/tmp/missing-${i}`, message: "Local file path does not exist",
  }));
  const w = createClaimChecksCompact({
    ok: false,
    summary: { total: 26, passed: 16, errors: 0, warnings: 10, info: 0 },
    items,
  }, { compact: true });
  assert.equal(w.pill.dataset.claimChecks, "warn");
  assert.match(w.pill.textContent, /10/);
  assert.equal(w.detail.hidden, true);
  const rows = w.detail.children[1].children;
  assert.equal(rows.length, 6);
  assert.match(rows[5].textContent, /\+5/);
});

test("parseBoardFeed propagates claim_checks from board and needsLookup", () => {
  const cc = { ok: false, summary: { total: 2, passed: 1, errors: 1, warnings: 0 }, items: [] };
  const items = parseBoardFeed({
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        review: [{
          key: "u:F-0001",
          kind: "review",
          uid: "F-0001",
          type: "artifact",
          title: "Report",
          claim_checks: cc,
        }],
      },
    }],
  }, { currentProjectId: "prj_1" });
  assert.equal(items.length, 1);
  assert.deepEqual(items[0].claimChecks, cc);
});
