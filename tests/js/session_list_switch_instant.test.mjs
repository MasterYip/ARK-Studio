// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import {
  scheduleNextFrame,
  syncSessionListNotices,
  syncSessionListSelection,
} from "../../ark_studio/web/js/session-list-dom.js";

function makeRow({ sessionRow = "", extRow = "", on = false, unseen = false } = {}) {
  const classes = new Set(["sw-session", ...(on ? ["on"] : []), ...(unseen ? ["unseen"] : [])]);
  const attrs = new Map();
  if (on) attrs.set("aria-current", "true");
  let dot = unseen ? { className: "sw-unseen-dot done", title: "", setAttribute(k, v) { this[k] = v; }, remove() { dot = null; } } : null;
  const top = {
    querySelector(sel) { return sel === ".sw-session-time" ? null : null; },
    insertBefore(node) { dot = node; },
  };
  return {
    dataset: { ...(sessionRow ? { sessionRow } : {}), ...(extRow ? { extRow } : {}) },
    classList: {
      toggle(name, force) { if (force) classes.add(name); else classes.delete(name); },
      contains(name) { return classes.has(name); },
    },
    setAttribute(k, v) { attrs.set(k, v); },
    removeAttribute(k) { attrs.delete(k); },
    getAttribute(k) { return attrs.get(k); },
    querySelector(sel) {
      if (sel === ".sw-unseen-dot") return dot;
      if (sel === ".sw-session-top") return top;
      return null;
    },
    hasDot() { return Boolean(dot); },
  };
}

test("syncSessionListSelection flips .on/aria-current in-place and clears unseen dot without rebuilding DOM", () => {
  const rowA = makeRow({ sessionRow: "s_a", on: true });
  const rowB = makeRow({ sessionRow: "s_b", on: false, unseen: true });
  const rowExt = makeRow({ extRow: "agent:ext", on: false });
  const listBody = { querySelectorAll: () => [rowA, rowB, rowExt] };

  const unseenMap = new Map(); // s_b already marked seen by viewSession()
  assert.equal(syncSessionListSelection(listBody, { selectedId: "s_b", selectedExternal: "", unseenMap }), true);
  assert.equal(rowA.classList.contains("on"), false);
  assert.equal(rowA.getAttribute("aria-current"), undefined);
  assert.equal(rowB.classList.contains("on"), true);
  assert.equal(rowB.getAttribute("aria-current"), "true");
  assert.equal(rowB.classList.contains("unseen"), false);
  assert.equal(rowB.hasDot(), false);

  // Switch to external row
  assert.equal(syncSessionListSelection(listBody, { selectedId: "s_b", selectedExternal: "agent:ext", unseenMap }), true);
  assert.equal(rowB.classList.contains("on"), false);
  assert.equal(rowExt.classList.contains("on"), true);
  assert.equal(rowExt.getAttribute("aria-current"), "true");

  // Unmounted folded child returns false so caller falls back to paintList({ force: true })
  assert.equal(syncSessionListSelection(listBody, { selectedId: "s_hidden_child", selectedExternal: "", unseenMap }), false);
});

test("syncSessionListNotices clears stale unseen dots in-place while hovering list", () => {
  const rowA = makeRow({ sessionRow: "s_a", on: true, unseen: true });
  const listBody = { querySelectorAll: () => [rowA] };
  syncSessionListNotices(listBody, new Map());
  assert.equal(rowA.classList.contains("unseen"), false);
  assert.equal(rowA.hasDot(), false);
});

test("scheduleNextFrame falls back synchronously when requestAnimationFrame is unavailable", () => {
  let ran = false;
  scheduleNextFrame(() => { ran = true; });
  assert.equal(ran, true);
});

test("session-workspace.js uses in-place list selection, resets activity/busyKey, and defers heavy loadTranscript", async () => {
  const wsSrc = await readFile(new URL("../../ark_studio/web/js/session-workspace.js", import.meta.url), "utf8");
  assert.match(wsSrc, /syncSessionListSelection\(listBody,/);
  assert.match(wsSrc, /syncSessionListNotices\(listBody,/);
  assert.match(wsSrc, /activitySig = ""; activityFor = ""; busyKey = "";/);
  assert.match(wsSrc, /viewSession\(ctx, id\);\s*if \(!syncSessionListSelection\(/);
  assert.match(wsSrc, /scheduleNextFrame\(\(\) => \{\s*if \(destroyed \|\| selectedId !== id \|\| transcriptSeq !== seq\) return;/);
  assert.match(wsSrc, /collapsedGroups\.add\("external"\); paintList\(\{ force: true \}\);/);
  assert.match(wsSrc, /session\.status = "stopping";\s*paintList\(\{ force: true \}\);/);

  const loadStart = wsSrc.indexOf("async function loadTranscript(initial = false)");
  assert.ok(loadStart >= 0, "loadTranscript found");
  const loadBody = wsSrc.slice(loadStart, loadStart + 900);
  const cachedIdx = loadBody.indexOf("sessionStream.cachedTranscript(key)");
  const followIdx = loadBody.indexOf("follow();");
  assert.ok(cachedIdx > 0 && followIdx > cachedIdx, "cached transcript must hydrate before follow() subscribes");
});
