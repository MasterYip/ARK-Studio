// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-1153:
// 1. Legacy directory-mirror mount sits below desktopBox in session-workspace.js & session-sidebar.js.
// 2. Access selector always lives inside configPanel (inlineAccessChip === false in both modes).
// 3. Model / Mode label & select horizontal alignment (.sw-config-grid align-items:end + .sw-config-field-label min-height:18px).
// 4. Composer config drawer typography converged to --fs-xs / --fs-sm (no --fs-2xs) and weights 400 / 600.
// 5. Real-time draft & settings sync between sidebar and main workspace via drafts.js + session-composer-store.js.

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { simpleSessionUiOptions } from "../../ark_studio/web/js/simple-mode-ui.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("T-1153 #1: legacyDetails sits at the bottom after desktopBox in both session-workspace.js and session-sidebar.js", () => {
  const ws = read("ark_studio/web/js/session-workspace.js");
  assert.match(ws, /mountedBar,\s*desktopBox,\s*legacyDetails\);/);
  assert.doesNotMatch(ws, /mountedBar,\s*legacyDetails,\s*desktopBox\);/);

  const ssb = read("ark_studio/web/js/session-sidebar.js");
  const drawerIdx = ssb.indexOf('data-ssb-worker-drawer');
  assert.ok(drawerIdx > 0, "expected sidebar new-session worker drawer");
  const drawerChunk = ssb.slice(drawerIdx, drawerIdx + 1200);
  const desktopPos = drawerChunk.indexOf("desktopBox,");
  const legacyPos = drawerChunk.indexOf("data-ssb-legacy-worker");
  assert.ok(desktopPos > 0 && legacyPos > desktopPos, "expected desktopBox before legacy worker details in sidebar");
});

test("T-1153 #2: inlineAccessChip is false in both Simple Mode and Full Mode", () => {
  assert.equal(simpleSessionUiOptions(true, { id: "s1" }).inlineAccessChip, false);
  assert.equal(simpleSessionUiOptions(false, { id: "s1" }).inlineAccessChip, false);
  assert.equal(simpleSessionUiOptions(false, { id: "s2", remote_worker: { id: "pc-1" } }).inlineAccessChip, false);
});

test("T-1153 #3 & #4: app.css aligns config grid/labels and converges drawer typography to --fs-xs/--fs-sm & 400/600", () => {
  const css = read("ark_studio/web/css/app.css");
  const lines = css.split("\n").length - (css.endsWith("\n") ? 1 : 0);
  assert.ok(lines <= 9776, `app.css must stay <= 9776 lines, got ${lines}`);

  assert.match(css, /\.sw-config-grid\{[^}]*align-items:end/);
  assert.match(css, /\.sw-config-field-label\{[^}]*display:flex;align-items:center;min-height:18px;font-size:var\(--fs-xs\);color:var\(--mute\);line-height:1\.25/);
  assert.match(css, /\.sw-config-field \.sw-select,\.sw-config-field \.sw-model-picker \.sw-select\{[^}]*font-family:var\(--font-sans\);font-size:var\(--fs-sm\)/);
  assert.match(css, /\.ssb-worker-dot\{[^}]*font-size:var\(--fs-xs\);font-weight:600/);
  assert.match(css, /\.sw-composer-config \.device-pref-chip\{font-size:var\(--fs-sm\);font-weight:400\}/);
  assert.match(css, /\.sw-composer-config \.device-pref-box \.small\{font-size:var\(--fs-xs\)\}/);
  assert.match(css, /\.sw-composer-config \.my-devices-adv>summary\{font-size:var\(--fs-sm\);font-weight:600\}/);

  // Composer config & drawer rules must no longer use --fs-2xs.
  const configLines = css.split("\n").filter((line) => /^\.(sw-config-|sw-composer-config|sw-next-turn-pill|ssb-worker-)/.test(line));
  for (const line of configLines) {
    assert.ok(!line.includes("var(--fs-2xs)"), `unexpected --fs-2xs in composer config CSS: ${line}`);
  }

  // Settings page overrides stay untouched.
  assert.match(css, /\.settings-page \.ssb-worker-toggle\{font-size:var\(--fs-body\)/);

  // Compact remote worker card and effort-fixed pills avoid --fs-2xs.
  const rwc = read("ark_studio/web/js/remote-worker-card.js");
  assert.ok(!rwc.includes("var(--fs-2xs)"), "remote-worker-card.js must not use --fs-2xs");
  const ws = read("ark_studio/web/js/session-workspace.js");
  const ssb = read("ark_studio/web/js/session-sidebar.js");
  for (const [name, src] of [["session-workspace.js", ws], ["session-sidebar.js", ssb]]) {
    const idx = src.indexOf("effortFixed: \"\"");
    assert.ok(idx > 0, `expected effortFixed pill in ${name}`);
    const pillBlock = src.slice(idx, idx + 420);
    assert.ok(pillBlock.includes("var(--fs-xs)"), `${name} effortFixed pill must use --fs-xs`);
    assert.ok(!pillBlock.includes("var(--fs-2xs)"), `${name} effortFixed pill must not use --fs-2xs`);
  }
});

test("T-1153 #5a: drafts.js broadcasts live edits, clears, dropDraft, and avoids duplicate listeners on re-bind", async () => {
  const store = new Map();
  globalThis.localStorage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => store.set(k, String(v)),
    removeItem: (k) => store.delete(k),
    key: (i) => [...store.keys()][i] ?? null,
    get length() { return store.size; },
  };
  const boxes = [];
  const docListeners = {};
  globalThis.document = {
    visibilityState: "visible",
    querySelectorAll: () => boxes,
    addEventListener: (type, fn) => { docListeners[type] = fn; },
  };
  const winListeners = {};
  globalThis.window = {
    addEventListener: (type, fn) => { winListeners[type] = fn; },
  };
  const { keepDraft, dropDraft, draftText, setDraft, subscribeDraft, flushDraft } = await import("../../ark_studio/web/js/drafts.js");

  const makeBox = () => {
    const counts = {};
    const handlers = {};
    const el = {
      value: "",
      dataset: {},
      addEventListener: (type, fn) => {
        counts[type] = (counts[type] || 0) + 1;
        handlers[type] = [...(handlers[type] || []), fn];
      },
      fire: (type) => { for (const fn of handlers[type] || []) fn(); },
      listenerCount: (type) => counts[type] || 0,
    };
    boxes.push(el);
    return el;
  };

  try {
    const events = [];
    const unsub = subscribeDraft((e) => events.push(e));
    const sidebarBox = makeBox();
    const mainBox = makeBox();
    keepDraft(sidebarBox, "board:session::s100", "prj_sync");
    keepDraft(mainBox, "board:session::s100", "prj_sync");

    // Re-binding reused sidebar textarea to another session and back attaches listeners only once.
    keepDraft(sidebarBox, "board:session::s200", "prj_sync");
    assert.equal(sidebarBox.listenerCount("input"), 1);
    assert.equal(sidebarBox.listenerCount("blur"), 1);
    keepDraft(sidebarBox, "board:session::s100", "prj_sync");
    assert.equal(sidebarBox.listenerCount("input"), 1);

    // Typing in sidebar immediately updates mainBox & subscribers before the 250ms write timer fires.
    sidebarBox.value = "live draft";
    sidebarBox.fire("input");
    assert.equal(mainBox.value, "live draft");
    assert.equal(draftText("board:session::s100", "prj_sync"), "live draft");
    assert.equal(events.at(-1)?.text, "live draft");
    assert.equal(events.at(-1)?.source, sidebarBox);

    // Clearing in mainBox immediately clears sidebarBox & draftText.
    mainBox.value = "";
    mainBox.fire("input");
    assert.equal(sidebarBox.value, "");
    assert.equal(draftText("board:session::s100", "prj_sync"), "");
    assert.equal(events.at(-1)?.text, "");

    // Programmatic setDraft updates both boxes immediately.
    setDraft("board:session::s100", "edited text", { project: "prj_sync", immediate: true });
    assert.equal(sidebarBox.value, "edited text");
    assert.equal(mainBox.value, "edited text");
    assert.equal(draftText("board:session::s100", "prj_sync"), "edited text");

    // dropDraft clears both boxes and notifies subscribers.
    dropDraft(mainBox);
    assert.equal(sidebarBox.value, "");
    assert.equal(mainBox.value, "");
    assert.equal(draftText("board:session::s100", "prj_sync"), "");
    assert.equal(events.at(-1)?.text, "");

    // Cross-tab storage event updates live boxes.
    const fullKey = mainBox.dataset.draftKey;
    winListeners.storage?.({ key: fullKey, newValue: JSON.stringify({ text: "from tab 2", at: Date.now() }) });
    assert.equal(sidebarBox.value, "from tab 2");
    assert.equal(mainBox.value, "from tab 2");

    // flushDraft persists pending text immediately without throwing.
    sidebarBox.value = "flushed";
    flushDraft(sidebarBox);
    assert.equal(JSON.parse(store.get(fullKey) || "{}").text, "flushed");
    unsub();
  } finally {
    delete globalThis.document;
    delete globalThis.window;
  }
});

test("T-1153 #5b: session-sidebar.js uses shared drafts.js and session-workspace.js syncs worker & preferred_devices", () => {
  const ssb = read("ark_studio/web/js/session-sidebar.js");
  assert.doesNotMatch(ssb, /const drafts = new Map\(\);/);
  assert.match(ssb, /from "\.\/drafts\.js"/);
  assert.match(ssb, /subscribeDraft\(/);
  assert.match(ssb, /board:session::\$\{id\}/);
  assert.match(ssb, /\(session\?\.preferred_devices \|\| \[\]\)\.join\(","\)/);

  const ws = read("ark_studio/web/js/session-workspace.js");
  assert.match(ws, /subscribeDraft\(/);
  assert.match(ws, /stopDraftWatch\(\);/);
  assert.match(ws, /selectedConfigWorkerId = ch\?\.worker_explicit \? \(ch\.worker_id \|\| ""\) : "";/);
  assert.match(ws, /api\.setSessionDevices\(session\.id, next\);[\s\S]{0,260}notifySessionChoicesChanged\(session\.id\)/);
  assert.match(ws, /\(session\.preferred_devices \|\| \[\]\)\.join\(","\)/);
});
