// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_activity_fold.test.mjs
// T-0804: DSH thinking + tool_call/tool_result steps fold into one collapsed
// activity group, with thoughts and tools expanded in chronological order.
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

const sessionModel = await loadPure("session-model.js");
const activityModel = await loadPure("session-activity-model.js");
const fold = await loadPure("session-activity-fold.js");
const EN = (await loadPure("i18n-en.js")).EN;
const ZH = (await loadPure("i18n-zh.js")).ZH;
const fixture = JSON.parse(await readFile(new URL("./fixtures/dsh_activity_sample.json", import.meta.url), "utf8"));

function translateFor(dict) {
  return (key, vars = {}) => {
    let text = dict[key] ?? key;
    for (const [k, v] of Object.entries(vars || {})) text = text.replaceAll(`{${k}}`, String(v));
    return text;
  };
}
const tEN = translateFor(EN);
const tZH = translateFor(ZH);

let currentT = tEN;
async function loadThreadParts() {
  const source = await readFile(new URL("../../ark_studio/web/js/session-thread-parts.js", import.meta.url), "utf8");
  const cache = new Map();
  const synth = (id, exportsObj) => {
    if (cache.has(id)) return cache.get(id);
    const mod = new vm.SyntheticModule(Object.keys(exportsObj), function () {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { identifier: id });
    cache.set(id, mod);
    return mod;
  };
  const mod = new vm.SourceTextModule(source, { identifier: "session-thread-parts.js" });
  await mod.link((spec) => {
    if (spec === "./dom.js") return synth(spec, { h: fakeH });
    if (spec === "./image-viewer.js") return synth(spec, { openImageLightbox: () => {} });
    if (spec === "./image-copy.js") return synth(spec, { attachImageContextMenu: () => {} });
    if (spec === "./i18n.js") return synth(spec, { t: (key, vars) => currentT(key, vars) });
    if (spec === "./icons.js") return synth(spec, { icon: (name) => fakeH("i", { class: `ico-${name}` }) });
    if (spec === "./session-model.js") return synth(spec, sessionModel);
    if (spec === "./session-activity-model.js") return synth(spec, activityModel);
    if (spec === "./session-activity-fold.js") return synth(spec, fold);
    throw new Error(`unhandled import: ${spec}`);
  });
  await mod.evaluate();
  return mod.namespace;
}

const parts = await loadThreadParts();

function user(id, at = "2026-12-19T08:00:00Z") {
  return { id, type: "message", role: "user", text: "ask", at, source: "prompt" };
}
function thought(id, text, extra = {}) {
  return { id, type: "notice", level: "reasoning", text, at: "2026-12-19T08:00:01Z", source: "stdout", ...extra };
}
function tool(id, name = "run_command", input = { command: "npm test" }, extra = {}) {
  return { id, type: "tool", name, input, status: "ok", output: "ok", at: "2026-12-19T08:00:02Z", source: "stdout", ...extra };
}
function assistant(id, text = "done") {
  return { id, type: "message", role: "assistant", text, at: "2026-12-19T08:00:09Z", markdown: true, source: "stdout" };
}

// The transcript items the server's DSH event parser builds from the sample
// NDJSON events: thinking -> reasoning notice, tool_call -> running tool,
// tool_result -> completes that tool, text -> assistant message.
function transcriptFromDshEvents(sample) {
  const items = [user("m-u1", sample.user.at)];
  const calls = new Map();
  let thoughtN = 0, msgN = 0;
  for (const ev of sample.events) {
    if (ev.type === "thinking") {
      items.push(thought(`n-${++thoughtN}`, ev.text, { at: ev.at }));
    } else if (ev.type === "tool_call") {
      const item = tool(`dsh-${ev.callId}`, ev.tool, ev.input, { status: "running", output: null, at: ev.at });
      calls.set(ev.callId, item);
      items.push(item);
    } else if (ev.type === "tool_result") {
      const item = calls.get(ev.callId);
      if (item) {
        item.status = ev.status === "error" ? "error" : "ok";
        item.output = ev.result;
        item.completed_at = ev.at;
      }
    } else if (ev.type === "text") {
      items.push(assistant(`m-a${++msgN}`, ev.text));
      items[items.length - 1].at = ev.at;
    }
  }
  return items;
}

function renderBlock(block, { open = false, sessionEnded = false, turnActive = true } = {}) {
  const openSet = new Set(open ? [block.key] : []);
  const opts = { sessionEnded, turnActive };
  return parts.renderToolGroup(block, {
    openSet,
    summary: sessionModel.toolGroupSummary(block.items, opts),
    renderThought: (text) => fakeH("div", { class: "rich" }, text),
    ...opts,
  });
}

test("DSH thinking/tool_call/tool_result pairs fold into one ordered activity block", () => {
  const items = transcriptFromDshEvents(fixture);
  const blocks = sessionModel.threadBlocks(items);
  assert.deepEqual(blocks.map((block) => block.kind), ["separator", "user", "tools", "assistant"]);
  const activity = blocks[2];
  assert.equal(activity.key, "tools-n-1", "key stays anchored to the first activity step");
  assert.deepEqual(activity.items.map((item) => item.id), ["dsh-call_read_1", "dsh-call_run_2"]);
  assert.deepEqual(activity.thoughts.map((item) => item.id), ["n-1", "n-2"]);
  assert.deepEqual(activity.steps.map((item) => item.id), ["n-1", "dsh-call_read_1", "n-2", "dsh-call_run_2"]);
  assert.deepEqual(activity.steps.map((item) => item.type), ["notice", "tool", "notice", "tool"]);
  assert.deepEqual(fold.activitySteps(activity).map((item) => item.id), activity.steps.map((item) => item.id));
  assert.deepEqual(fold.activityThoughts(activity).map((item) => item.id), ["n-1", "n-2"]);
  assert.equal(activityModel.blockKeyFor(blocks, "n-2"), activity.key);
  assert.equal(activityModel.blockKeyFor(blocks, "dsh-call_run_2"), activity.key);

  // Summary label counts thoughts and commands in both languages.
  const toolText = parts.toolSummaryText(sessionModel.toolGroupSummary(activity.items), activity.items);
  assert.equal(fold.activitySummaryLabel(activity.thoughts, toolText, { t: tEN }), "2 thoughts · Ran a command, read 1 file");
  currentT = tZH;
  assert.equal(fold.activitySummaryLabel(activity.thoughts, parts.toolSummaryText(sessionModel.toolGroupSummary(activity.items), activity.items), { t: tZH }),
    "2 段思考 · 运行了 1 条命令, 读取了 1 个文件");

  // Expanded group renders thoughts and tools in their original order.
  currentT = tEN;
  const collapsed = renderBlock(activity);
  assert.equal(collapsed.querySelector(".sw-act-body").childNodes.length, 0, "collapsed by default");
  const details = renderBlock(activity, { open: true });
  assert.equal(details.querySelector(".sw-act-label").textContent, "2 thoughts · Ran a command, read 1 file");
  assert.equal(details.querySelector(".sw-act-preview").textContent, "npm test");
  const body = details.querySelector(".sw-act-body");
  assert.equal(body.childNodes.length, 4);
  assert.deepEqual(body.childNodes.map((node) => node.className.split(/\s+/).includes("sw-act-thought")),
    [true, false, true, false]);
  assert.match(body.childNodes[0].querySelector(".sw-thought-body").textContent, /read the project README/);
  assert.match(body.childNodes[1].querySelector(".sw-act-cmd").textContent, /README\.md/);
  assert.match(body.childNodes[2].querySelector(".sw-thought-body").textContent, /run it now/);
  assert.match(body.childNodes[3].querySelector(".sw-act-cmd").textContent, /npm test/);

  currentT = tZH;
  const zhDetails = renderBlock(activity);
  assert.equal(zhDetails.querySelector(".sw-act-label").textContent, "2 段思考 · 运行了 1 条命令, 读取了 1 个文件");
  currentT = tEN;
});

test("user, assistant, error and permission separators still break activity groups", () => {
  const items = [
    user("u1"),
    thought("r1", "first thought"),
    tool("t1"),
    assistant("a1"),
    { id: "e1", type: "error", text: "boom", at: "2026-12-19T08:00:05Z" },
    thought("r2", "second thought"),
    tool("t2"),
    { id: "p1", type: "permission", text: "allow?", at: "2026-12-19T08:00:06Z" },
    user("u2"),
    thought("r3", "third thought"),
    assistant("a2"),
  ];
  const blocks = sessionModel.threadBlocks(items);
  assert.deepEqual(blocks.map((block) => block.kind),
    ["separator", "user", "tools", "assistant", "error", "tools", "permission", "separator", "user", "tools", "assistant"]);
  assert.deepEqual(blocks[2].steps.map((item) => item.id), ["r1", "t1"]);
  assert.deepEqual(blocks[5].steps.map((item) => item.id), ["r2", "t2"]);
  assert.deepEqual(blocks[9].steps.map((item) => item.id), ["r3"]);
  assert.deepEqual(blocks[9].items, []);
});

test("reasoning-only runs fold into one thought group with a count", () => {
  const items = [user("u1"), thought("r1", "first thought"), thought("r2", "second thought"), assistant("a1")];
  const blocks = sessionModel.threadBlocks(items);
  assert.deepEqual(blocks.map((block) => block.kind), ["separator", "user", "tools", "assistant"]);
  const activity = blocks[2];
  assert.equal(activity.key, "tools-r1");
  assert.deepEqual(activity.items, []);
  assert.deepEqual(activity.thoughts.map((item) => item.id), ["r1", "r2"]);
  assert.equal(fold.activityThinking(activity), false);
  assert.equal(fold.activitySummaryLabel(activity.thoughts, "", { t: tEN }), "2 thoughts");
  currentT = tEN;
  const details = renderBlock(activity, { open: true });
  assert.equal(details.querySelector(".sw-act-label").textContent, "2 thoughts");
  assert.equal(details.querySelector(".sw-act-preview").textContent, "second thought");
  const thoughts = details.querySelectorAll(".sw-act-thought");
  assert.equal(thoughts.length, 2);
  assert.match(thoughts[0].querySelector(".sw-thought-body").textContent, /first thought/);
  assert.match(thoughts[1].querySelector(".sw-thought-body").textContent, /second thought/);
});

test("running state: streaming thought shows Thinking shimmer; running/failed tools report counts", () => {
  const streaming = sessionModel.threadBlocks([
    user("u1"), thought("r1", "thinking...", { streaming: true }), tool("t1", "run_command", { command: "pytest" }, { status: "running", output: null }),
  ])[2];
  // While a new reasoning item streams, the summary still shows the thinking state.
  const streamingOnly = sessionModel.threadBlocks([user("u1"), thought("r1", "still thinking", { streaming: true })])[2];
  currentT = tEN;
  const thinkingDetails = renderBlock(streamingOnly);
  assert.ok(thinkingDetails.className.split(/\s+/).includes("running"));
  assert.equal(thinkingDetails.querySelector(".sw-act-label").textContent, "Thinking");
  assert.equal(thinkingDetails.querySelector(".sw-act-preview").textContent, "still thinking");
  const endedThinking = renderBlock(streamingOnly, { sessionEnded: true, turnActive: false });
  assert.ok(!endedThinking.className.split(/\s+/).includes("running"));
  assert.equal(endedThinking.querySelector(".sw-act-label").textContent, "1 thought");

  // A running tool after a thought reports both the count and the running state.
  const runningDetails = renderBlock(streaming);
  assert.equal(fold.activityThinking(streaming), false, "the running tool is the newest step, not a streaming thought");
  assert.ok(runningDetails.className.split(/\s+/).includes("running"));
  assert.equal(runningDetails.querySelector(".sw-act-label").textContent, "1 thought · Running command");
  const stopped = renderBlock(streaming, { sessionEnded: true, turnActive: false });
  assert.ok(!stopped.className.split(/\s+/).includes("running"));
  assert.equal(stopped.querySelector(".sw-act-label").textContent, "1 thought · Stopped command");

  // Failed tools keep the failure count beside the thought/tool summary.
  const failedBlock = sessionModel.threadBlocks([
    user("u1"),
    thought("r1", "checking"),
    tool("t1", "run_command", { command: "false" }, { status: "error", output: "boom" }),
    tool("t2", "run_command", { command: "true" }),
  ])[2];
  const failed = renderBlock(failedBlock);
  assert.ok(failed.className.split(/\s+/).includes("failed"));
  assert.equal(failed.querySelector(".sw-act-fail").textContent, "1 failed");
  assert.equal(failed.querySelector(".sw-act-label").textContent, "1 thought · Ran 2 commands");
  currentT = tEN;
});

test("keys/signatures stay stable across incremental polls and change as steps stream", () => {
  const poll1 = sessionModel.threadBlocks([user("u1"), thought("r1", "plan"), tool("t1", "run_command", { command: "pytest" }, { status: "running", output: null })]);
  const a1 = poll1[2];
  assert.equal(a1.key, "tools-r1");
  const sig1 = sessionModel.blockSignature(a1);

  const poll2 = sessionModel.threadBlocks([
    user("u1"),
    thought("r1", "plan"),
    tool("t1", "run_command", { command: "pytest" }, { status: "ok", output: "ok" }),
    thought("r2", "now checking the logs", { streaming: true }),
  ]);
  const a2 = poll2[2];
  assert.equal(a2.key, a1.key, "same group key when a new thought streams in");
  const sig2 = sessionModel.blockSignature(a2);
  assert.notEqual(sig2, sig1, "signature updates when a streaming thought is appended");
  assert.equal(fold.activityThinking(a2), true);
  currentT = tEN;
  assert.equal(renderBlock(a2).querySelector(".sw-act-label").textContent, "Thinking");

  const poll3 = sessionModel.threadBlocks([
    user("u1"),
    thought("r1", "plan"),
    tool("t1", "run_command", { command: "pytest" }, { status: "ok", output: "ok" }),
    thought("r2", "now checking the logs", { streaming: false }),
    tool("t2", "read_file", { path: "app.log" }, { status: "running", output: null }),
  ]);
  const a3 = poll3[2];
  assert.equal(a3.key, a2.key);
  const sig3 = sessionModel.blockSignature(a3);
  assert.notEqual(sig3, sig2, "signature updates when the thought finishes and a tool starts");
  assert.equal(fold.activityThinking(a3), false);
  assert.deepEqual(a3.steps.map((item) => item.id), ["r1", "t1", "r2", "t2"]);
  const runningDetails = renderBlock(a3);
  assert.ok(runningDetails.className.split(/\s+/).includes("running"));
  assert.equal(runningDetails.querySelector(".sw-act-label").textContent, "2 thoughts · Reading files");

  // Same content on a later poll gives the same signature; a new assistant reply is a separate block.
  const poll4 = sessionModel.threadBlocks([
    user("u1"),
    thought("r1", "plan"),
    tool("t1", "run_command", { command: "pytest" }, { status: "ok", output: "ok" }),
    thought("r2", "now checking the logs", { streaming: false }),
    tool("t2", "read_file", { path: "app.log" }, { status: "running", output: null }),
    assistant("a1"),
  ]);
  assert.equal(poll4[2].key, a3.key);
  assert.equal(sessionModel.blockSignature(poll4[2]), sig3);
  assert.equal(poll4[3].kind, "assistant");

  // Streaming/text changes alone move the signature too.
  const grown = sessionModel.threadBlocks([user("u1"), thought("r1", "plan"), thought("r2", "now checking the logs", { streaming: true })])[2];
  const before = sessionModel.blockSignature(grown);
  grown.thoughts[1].text += " again";
  assert.notEqual(sessionModel.blockSignature(grown), before);
  grown.thoughts[1].streaming = false;
  assert.notEqual(sessionModel.blockSignature(grown), before);
});

test("existing tool-only groups keep the single-row summary and open behavior", () => {
  const blocks = sessionModel.threadBlocks([
    user("u1"),
    tool("t1", "run_command", { command: "git status" }),
    tool("t2", "run_command", { command: "pytest -q" }),
    assistant("a1"),
  ]);
  assert.deepEqual(blocks.map((block) => block.kind), ["separator", "user", "tools", "assistant"]);
  const activity = blocks[2];
  assert.deepEqual(activity.thoughts, []);
  assert.deepEqual(activity.steps.map((item) => item.id), ["t1", "t2"]);
  currentT = tEN;
  const details = renderBlock(activity);
  assert.equal(details.querySelector(".sw-act-label").textContent, "Ran 2 commands");
  assert.equal(details.querySelector(".sw-act-preview").textContent, "pytest -q");
  const open = renderBlock(activity, { open: true });
  const body = open.querySelector(".sw-act-body");
  assert.equal(body.childNodes.length, 2);
  assert.deepEqual(body.childNodes.map((node) => node.className.split(/\s+/).includes("sw-act-thought")), [false, false]);
});
