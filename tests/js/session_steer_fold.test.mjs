// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-1113: long queued steer messages fold by default with an expand/collapse toggle.
// Run: node --test tests/js/session_steer_fold.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { isLongSteerText, steerPanelItems, steerCanResend, steerRetryKey }
  from "../../ark_studio/web/js/session-steer-uptake.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const WEB = new URL("../../ark_studio/web/", import.meta.url);

class FakeNode {
  constructor(tag, props = {}, children = []) {
    this.tag = tag;
    this.props = props || {};
    this.children = children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== false);
  }
  get classList() {
    return String(this.props.class || "").split(/\s+/).filter(Boolean);
  }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const child of this.children) {
      if (child instanceof FakeNode) child.findAll(pred, out);
    }
    return out;
  }
  text() {
    return this.children.map((c) => (c instanceof FakeNode ? c.text() : String(c))).join("");
  }
}

function extractFunction(src, name) {
  const start = src.indexOf(`function ${name}(`);
  assert.ok(start >= 0, `missing function ${name}`);
  const bodyStart = src.indexOf("{", start);
  let depth = 0;
  for (let i = bodyStart; i < src.length; i += 1) {
    if (src[i] === "{") depth += 1;
    else if (src[i] === "}") {
      depth -= 1;
      if (depth === 0) return src.slice(start, i + 1);
    }
  }
  throw new Error(`unclosed function ${name}`);
}

function makePanelHarness(source) {
  const expandedSteerIds = new Set();
  const state = { steerEditing: null, composerSignature: "initial", syncCount: 0 };
  const h = (tag, props, ...children) => new FakeNode(tag, props, children);
  const fnSource = extractFunction(source, "steerQueuePanel");
  const syncComposer = () => { state.syncCount += 1; };
  const build = new Function(
    "deps",
    `const { steerPanelItems, queuedSteerItems, editableSteer, isLongSteerText, expandedSteerIds,
       state, h, icon, t, steerLabel, steerCanResend, steerRetryKey, sendNowMode, isActiveSession,
       sendQueuedNow, sessionProjectId, ctx, jumpPill, refreshSessions, loadTranscript,
       moveSteer, saveSteer, removeSteer, syncComposer } = deps;
     return (${fnSource.replace(/\bsteerEditing\b/g, "state.steerEditing").replace(/\bcomposerSignature\b/g, "state.composerSignature")});`,
  );
  const panel = build({
    steerPanelItems,
    queuedSteerItems: (s) => (s.steer_queue || []).filter((i) => i.status === "queued"),
    editableSteer: (i) => i.status === "queued",
    isLongSteerText,
    expandedSteerIds,
    state,
    h,
    icon: (name) => new FakeNode("svg", { "data-icon": name }),
    t: (key, vars = {}) => (EN[key] || key).replace("{n}", String(vars.n ?? "")),
    steerLabel: (i) => i.status,
    steerCanResend,
    steerRetryKey,
    sendNowMode: () => "queue",
    isActiveSession: () => true,
    sendQueuedNow: async () => ({}),
    sessionProjectId: () => "",
    ctx: { toast() {} },
    jumpPill: { jumpToBottom() {} },
    refreshSessions: async () => {},
    loadTranscript: () => {},
    moveSteer: () => {},
    saveSteer: () => {},
    removeSteer: () => {},
    syncComposer,
  });
  return { panel, expandedSteerIds, state };
}

test("steerQueuePanel folds long messages, toggles aria-expanded, leaves short text untouched, and prunes stale IDs", () => {
  const workspace = readFileSync(new URL("js/session-workspace.js", WEB), "utf8");
  const { panel, expandedSteerIds, state } = makePanelHarness(workspace);
  const longMsg = "line 1\nline 2\nline 3\nline 4";
  const shortMsg = "keep this short";
  const session = {
    platform: "claude",
    steer_queue: [
      { id: "st_short", status: "queued", text: shortMsg },
      { id: "st_long", status: "queued", text: longMsg },
    ],
  };

  expandedSteerIds.add("st_stale");
  const first = panel(session);
  assert.equal(expandedSteerIds.has("st_stale"), false);

  const texts = first.findAll((n) => n.classList.includes("sw-steer-item-text"));
  assert.equal(texts.length, 2);
  assert.deepEqual(texts[0].classList, ["sw-steer-item-text"]);
  assert.deepEqual(texts[1].classList, ["sw-steer-item-text", "collapsed"]);

  const toggles = first.findAll((n) => n.classList.includes("sw-steer-toggle"));
  assert.equal(toggles.length, 1);
  assert.equal(toggles[0].props["data-steer-toggle"], "st_long");
  assert.equal(toggles[0].props["aria-expanded"], "false");
  assert.equal(toggles[0].text(), EN["session.steer.expand"]);

  // Click expand -> expanded class + aria-expanded="true" + Collapse label + re-sync.
  toggles[0].props.onclick();
  assert.equal(expandedSteerIds.has("st_long"), true);
  assert.equal(state.composerSignature, "");
  assert.equal(state.syncCount, 1);

  const second = panel(session);
  const textsExpanded = second.findAll((n) => n.classList.includes("sw-steer-item-text"));
  assert.deepEqual(textsExpanded[1].classList, ["sw-steer-item-text", "expanded"]);
  const toggleExpanded = second.findAll((n) => n.classList.includes("sw-steer-toggle"))[0];
  assert.equal(toggleExpanded.props["aria-expanded"], "true");
  assert.equal(toggleExpanded.text(), EN["session.steer.collapse"]);

  // Click collapse -> collapsed class + aria-expanded="false" + Expand label + re-sync.
  state.composerSignature = "rebuilt";
  toggleExpanded.props.onclick();
  assert.equal(expandedSteerIds.has("st_long"), false);
  assert.equal(state.composerSignature, "");
  assert.equal(state.syncCount, 2);
  const third = panel(session);
  assert.deepEqual(third.findAll((n) => n.classList.includes("sw-steer-item-text"))[1].classList, ["sw-steer-item-text", "collapsed"]);
  assert.equal(third.findAll((n) => n.classList.includes("sw-steer-toggle"))[0].props["aria-expanded"], "false");

  // Edit mode shows the textarea without clamp or toggle button.
  state.steerEditing = { id: "st_long", text: longMsg };
  const editing = panel(session);
  assert.equal(editing.findAll((n) => n.tag === "textarea").length, 1);
  assert.equal(editing.findAll((n) => n.classList.includes("sw-steer-toggle")).length, 0);
  state.steerEditing = null;

  // Empty queue clears stale IDs too.
  assert.equal(panel({ platform: "claude", steer_queue: [] }), null);
  assert.equal(expandedSteerIds.size, 0);
});

test("app.css caps steer queue list height and clamps collapsed steer text, with symmetric i18n keys", () => {
  const css = readFileSync(new URL("css/app.css", WEB), "utf8");
  assert.match(css, /\.sw-steer-list\{[^}]*max-height:\s*min\(32vh,\s*240px\)[^}]*overflow-y:\s*auto/);
  assert.match(css, /\.sw-steer-item-text\.collapsed\{[^}]*display:\s*-webkit-box[^}]*-webkit-box-orient:\s*vertical[^}]*-webkit-line-clamp:\s*3[^}]*overflow:\s*hidden/);
  assert.match(css, /\.sw-steer-item-text\.expanded\{[^}]*max-height:\s*260px[^}]*overflow-y:\s*auto[^}]*white-space:\s*pre-wrap/);
  assert.match(css, /\.sw-steer-toggle\{[^}]*color:\s*var\(--accent-2\)/);
  assert.match(css, /\.sw-steer-toggle:hover\{[^}]*text-decoration:\s*underline/);
  assert.equal(EN["session.steer.expand"], "Show more");
  assert.equal(EN["session.steer.collapse"], "Show less");
  assert.equal(ZH["session.steer.expand"], "展开");
  assert.equal(ZH["session.steer.collapse"], "收起");
});
