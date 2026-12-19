// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/session_stop_tool_settle.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

class FakeElement {
  constructor(tag, text = "") {
    this.tagName = String(tag).toUpperCase();
    this.nodeType = tag === "#text" ? 3 : 1;
    this.childNodes = [];
    this.attrs = {};
    this.dataset = {};
    this.className = "";
    this._text = text;
    this.open = false;
  }
  appendChild(child) {
    if (child != null) this.childNodes.push(child);
    return child;
  }
  get textContent() {
    if (this.nodeType === 3) return this._text;
    return this.childNodes.map((c) => c.textContent).join("");
  }
  set textContent(v) {
    this._text = String(v ?? "");
    this.childNodes = [];
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  querySelectorAll(selector) {
    const out = [];
    const cls = selector.startsWith(".") ? selector.slice(1) : "";
    const tag = !cls ? selector.toUpperCase() : "";
    const visit = (node) => {
      for (const child of node.childNodes || []) {
        if (child.nodeType !== 1) continue;
        const classes = String(child.className || "").split(/\s+/).filter(Boolean);
        if ((cls && classes.includes(cls)) || (tag && child.tagName === tag)) out.push(child);
        visit(child);
      }
    };
    visit(this);
    return out;
  }
}

function fakeH(tag, props, ...children) {
  const el = new FakeElement(tag);
  if (props) {
    for (const [k, v] of Object.entries(props)) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class") el.className = String(v);
      else if (k === "open") el.open = Boolean(v);
      else if (k === "dataset") Object.assign(el.dataset, v);
      else el.attrs[k] = v;
    }
  }
  const add = (c) => {
    if (c === null || c === undefined || c === false) return;
    if (Array.isArray(c)) { c.forEach(add); return; }
    el.appendChild(typeof c === "object" ? c : new FakeElement("#text", String(c)));
  };
  children.forEach(add);
  return el;
}

async function loadPure(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  await mod.link(() => { throw new Error(`unexpected import from ${name}`); });
  await mod.evaluate();
  return mod.namespace;
}

const EN = (await loadPure("i18n-en.js")).EN;
const ZH = (await loadPure("i18n-zh.js")).ZH;
const sessionModel = await loadPure("session-model.js");
const activityModel = await loadPure("session-activity-model.js");
const activityFold = await loadPure("session-activity-fold.js");

let currentDict = EN;
function translate(key, vars = {}) {
  let text = currentDict[key] ?? key;
  for (const [k, v] of Object.entries(vars || {})) text = text.replaceAll(`{${k}}`, String(v));
  return text;
}

async function loadThreadParts() {
  const source = await readFile(new URL("../../ark_studio/web/js/session-thread-parts.js", import.meta.url), "utf8");
  const cache = new Map();
  const synth = (id, exportsObj) => {
    if (cache.has(id)) return cache.get(id);
    const m = new vm.SyntheticModule(Object.keys(exportsObj), function () {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { identifier: id });
    cache.set(id, m);
    return m;
  };
  const mod = new vm.SourceTextModule(source, { identifier: "session-thread-parts.js" });
  await mod.link((spec) => {
    if (spec === "./dom.js") return synth(spec, { h: fakeH });
    if (spec === "./image-viewer.js") return synth(spec, { openImageLightbox: () => {} });
    if (spec === "./image-copy.js") return synth(spec, { attachImageContextMenu: () => {} });
    if (spec === "./i18n.js") return synth(spec, { t: translate });
    if (spec === "./icons.js") return synth(spec, { icon: (name) => fakeH("i", { class: `ico-${name}` }) });
    if (spec === "./session-model.js") return synth(spec, sessionModel);
    if (spec === "./session-activity-model.js") return synth(spec, activityModel);
    if (spec === "./session-activity-fold.js") return synth(spec, activityFold);
    throw new Error(`unhandled import: ${spec}`);
  });
  await mod.evaluate();
  return mod.namespace;
}

const parts = await loadThreadParts();

test("toolGroupSummary settles running tools when sessionEnded or turn inactive", () => {
  const fgCmd = { id: "t1", type: "tool", name: "Bash", input: { command: "sleep 60" }, status: "running" };
  const bgCmd = { id: "t2", type: "tool", name: "Bash", input: { command: "npm run dev", run_in_background: true }, status: "running", task: { background: true, status: "running" } };

  const active = sessionModel.toolGroupSummary([fgCmd, bgCmd], { sessionEnded: false, turnActive: true });
  assert.equal(active.running, 2);
  assert.equal(active.stopped, 0);

  const idleBetweenTurns = sessionModel.toolGroupSummary([fgCmd, bgCmd], { sessionEnded: false, turnActive: false });
  assert.equal(idleBetweenTurns.running, 1, "background task stays running while waiting between turns");
  assert.equal(idleBetweenTurns.stopped, 1, "foreground tool settles to stopped when turn is inactive");

  const ended = sessionModel.toolGroupSummary([fgCmd, bgCmd], { sessionEnded: true, turnActive: false });
  assert.equal(ended.running, 0, "ended session has zero running tools");
  assert.equal(ended.stopped, 2, "all running tools count as stopped once session ends");

  const backendSettled = sessionModel.toolGroupSummary([{ ...fgCmd, status: "stopped" }]);
  assert.equal(backendSettled.running, 0);
  assert.equal(backendSettled.stopped, 1);
});

test("toolStatusLabel and toolSummaryText render crisp stopped labels in EN and ZH", () => {
  const cmdRunning = { id: "t1", type: "tool", name: "Bash", input: { command: "pytest" }, status: "running" };
  const cmdStopped = { ...cmdRunning, status: "stopped" };
  const editStopped = { id: "t2", type: "tool", name: "write_file", input: { path: "a.js" }, status: "stopped" };
  const readDone = { id: "t3", type: "tool", name: "read_file", input: { path: "b.js" }, status: "ok" };

  currentDict = EN;
  assert.equal(parts.toolStatusLabel("stopped"), "Stopped");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([cmdRunning]), [cmdRunning]), "Running command");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([cmdRunning], { sessionEnded: true }), [cmdRunning], { sessionEnded: true }), "Stopped command");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([cmdStopped]), [cmdStopped]), "Stopped command");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([editStopped]), [editStopped]), "Stopped tool");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([readDone, cmdStopped]), [readDone, cmdStopped]), "Read 1 file · Stopped command");

  // Even a stale summary with running=1 never displays "Running command" when sessionEnded=true.
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([cmdRunning]), [cmdRunning], { sessionEnded: true }), "Stopped command");

  currentDict = ZH;
  assert.equal(parts.toolStatusLabel("stopped"), "已停止");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([cmdStopped]), [cmdStopped]), "已停止命令");
  assert.equal(parts.toolSummaryText(sessionModel.toolGroupSummary([editStopped]), [editStopped]), "已停止工具");
  currentDict = EN;
});

test("renderToolGroup drops .running shimmer class and renderToolEntry drops waiting_output on stopped session", () => {
  const runningItem = {
    id: "t1", type: "tool", name: "Bash", input: { command: "sleep 30" }, status: "running",
    task: { id: "tk1", type: "command", background: true, status: "running" },
  };
  const block = { kind: "tools", key: "tools-t1", items: [runningItem] };

  // Active session: .running is applied and expanded row shows "Waiting for output…".
  const activeDetails = parts.renderToolGroup(block, {
    openSet: new Set([block.key]),
    summary: sessionModel.toolGroupSummary(block.items, { sessionEnded: false, turnActive: true }),
    sessionEnded: false,
    turnActive: true,
  });
  assert.ok(activeDetails.className.split(/\s+/).includes("running"), "active session keeps .running shimmer class");
  assert.equal(activeDetails.querySelector(".sw-act-label").textContent, "Running command");
  assert.ok(activeDetails.querySelector(".sw-act-wait"), "active running tool shows waiting_output");

  // Stopped session: .running is NEVER applied, label is Stopped command, badge is Stopped, no waiting_output.
  const endedDetails = parts.renderToolGroup(block, {
    openSet: new Set([block.key]),
    summary: sessionModel.toolGroupSummary(block.items, { sessionEnded: true, turnActive: false }),
    sessionEnded: true,
    turnActive: false,
  });
  assert.ok(!endedDetails.className.split(/\s+/).includes("running"), "stopped session must NOT have .running shimmer class");
  assert.equal(endedDetails.querySelector(".sw-act-label").textContent, "Stopped command");
  const statusEl = endedDetails.querySelector(".sw-act-status");
  assert.ok(statusEl, "stopped tool renders status badge");
  assert.ok(statusEl.className.split(/\s+/).includes("stopped"));
  assert.equal(statusEl.textContent, "Stopped");
  assert.equal(endedDetails.querySelector(".sw-act-wait"), null, "stopped tool must not show waiting_output");
  const taskEl = endedDetails.querySelector(".sw-act-task");
  assert.ok(taskEl && taskEl.className.split(/\s+/).includes("stopped"), "stopped session settles task line too");
});

test("renderToolEntry settles foreground running tool when turnActive=false", () => {
  const fg = { id: "t1", type: "tool", name: "Bash", input: { command: "pytest" }, status: "running" };
  const node = parts.renderToolEntry(fg, { sessionEnded: false, turnActive: false });
  assert.ok(node.className.split(/\s+/).includes("stopped"));
  assert.equal(node.querySelector(".sw-act-status").textContent, "Stopped");
  assert.equal(node.querySelector(".sw-act-wait"), null);
});
