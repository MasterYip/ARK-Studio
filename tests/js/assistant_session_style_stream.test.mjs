// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/assistant_session_style_stream.test.mjs
// Unit tests for T-0442: Session-style Assistant streaming helpers, live tool
// header shimmer, reasoning preview, elapsed timer formatting, and CSS wiring.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

globalThis.location ??= { search: "", origin: "http://localhost", href: "http://localhost/" };
globalThis.localStorage ??= { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.matchMedia ??= () => ({ matches: false, addEventListener() {}, removeEventListener() {} });
globalThis.getComputedStyle ??= () => ({ getPropertyValue: () => "" });
globalThis.document ??= {
  baseURI: "http://localhost/",
  documentElement: {
    lang: "zh",
    dataset: {},
    style: { setProperty() {}, removeProperty() {} },
    setAttribute() {},
    getAttribute: () => null,
    classList: { toggle() {}, add() {}, remove() {} },
  },
  createElement: () => ({ style: {} }),
  querySelector: () => null,
};
globalThis.window ??= globalThis;

const {
  formatAssistantElapsed,
  summarizeAssistantReasoning,
  describeAssistantToolTarget,
  buildAssistantToolHeader,
  buildAssistantLivePhaseText,
} = await import("../../ark_studio/web/js/assistant-response.js");

test("T-0442 formatAssistantElapsed formats m:ss and h:mm:ss cleanly", () => {
  assert.equal(formatAssistantElapsed(0, 5000), "");
  assert.equal(formatAssistantElapsed(10_000, 10_000), "0:00");
  assert.equal(formatAssistantElapsed(10_000, 18_400), "0:08");
  assert.equal(formatAssistantElapsed(1_000, 76_000), "1:15");
  assert.equal(formatAssistantElapsed(1_000, 3_666_000), "1:01:05");
  assert.equal(formatAssistantElapsed(20_000, 10_000), "0:00");
});

test("T-0442 summarizeAssistantReasoning extracts clean single-line preview of latest thought", () => {
  assert.equal(summarizeAssistantReasoning(""), "");
  assert.equal(
    summarizeAssistantReasoning("First line\n\n- **Checking** `T-0427` status in ARK"),
    "Checking T-0427 status in ARK",
  );
  const long = "A".repeat(140);
  const clipped = summarizeAssistantReasoning(long, 110);
  assert.equal(clipped.length, 111);
  assert.ok(clipped.endsWith("…"));
});

test("T-0442 buildAssistantToolHeader shows active running tool, step badge, and finished summary", () => {
  const translate = (k, vars = {}) => {
    if (k === "chat.tool_running") return `正在调用：${vars.tool}`;
    if (k === "chat.tool_step_badge") return `第 ${vars.n} 步`;
    if (k === "chat.tool_steps") return `${vars.n} 个工具步骤`;
    return k;
  };
  const labelOf = (n) => ({ get_unit: "读取单元", search_units: "搜索单元", list_agent_sessions: "查看会话" }[n] || n);
  const tools = [
    { name: "list_agent_sessions", state: "done", ok: true, args: {} },
    { name: "get_unit", state: "running", args: { ref: "T-0427" } },
  ];

  const live = buildAssistantToolHeader(tools, { streaming: true, translate, labelOf });
  assert.equal(live.running, true);
  assert.equal(live.label, "正在调用：读取单元");
  assert.equal(live.preview, "T-0427");
  assert.equal(live.stepBadge, "第 2 步");

  const doneTools = [
    { name: "list_agent_sessions", state: "done", ok: true, args: {} },
    { name: "get_unit", state: "done", ok: false, args: { ref: "T-0427" } },
  ];
  const done = buildAssistantToolHeader(doneTools, { streaming: false, translate, labelOf });
  assert.equal(done.running, false);
  assert.equal(done.failed, 1);
  assert.equal(done.label, "2 个工具步骤");
  assert.equal(done.preview, "查看会话、读取单元");
});

test("T-0442 buildAssistantLivePhaseText prioritizes stopping, active tool, writing, and thinking", () => {
  const translate = (k, vars = {}) => ({
    "chat.stopping": "正在停止…",
    "chat.writing": "正在输出...",
    "chat.thinking": "思考中...",
    "chat.tool_running": `正在调用：${vars.tool}`,
  }[k] || k);
  const labelOf = (n) => (n === "get_agent_session_status" ? "查看会话状态" : n);

  assert.equal(
    buildAssistantLivePhaseText({ phase: "stopping", translate, labelOf }),
    "正在停止…",
  );
  assert.equal(
    buildAssistantLivePhaseText({
      phase: "tool",
      toolsList: [{ name: "get_agent_session_status", state: "running", args: { session_id: "s_abc" } }],
      translate,
      labelOf,
    }),
    "正在调用：查看会话状态 · s_abc",
  );
  assert.equal(
    buildAssistantLivePhaseText({ phase: "writing", hasContent: true, translate, labelOf }),
    "正在输出...",
  );
  assert.equal(
    buildAssistantLivePhaseText({ phase: "thinking", hasContent: false, translate, labelOf }),
    "思考中...",
  );
});

test("T-0442 describeAssistantToolTarget formats cross-project and link targets", () => {
  const projects = [{ id: "p1", name: "Current" }, { id: "p2", name: "HomeParty" }];
  assert.equal(
    describeAssistantToolTarget({ name: "get_unit", args: { ref: "T-0012", project: "p2" } }, projects, "p1"),
    "HomeParty · T-0012",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "link_units", args: { source: "T-0001", target: "TP-0005" } }, projects, "p1"),
    "T-0001 → TP-0005",
  );
});

test("T-0442 CSS keyframes and store liveStartedAt continuity are wired", () => {
  const css = fs.readFileSync(path.join(root, "ark_studio/web/css/app.css"), "utf8");
  assert.match(css, /@keyframes swshine\b/);
  assert.match(css, /@keyframes swtype\b/);
  assert.match(css, /\.assistant-thought\[hidden\],\.assistant-tool-act\[hidden\],\.assistant-live-row\[hidden\]\{display:none\}/);

  const storeSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/assistant-store.js"), "utf8");
  assert.match(storeSrc, /liveStartedAt:\s*0/);
  assert.match(storeSrc, /startedAt:\s*data\.active_run\.started_at/);
});
