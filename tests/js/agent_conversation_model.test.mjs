// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Conversations with agents (web/js/agent-conversation-model.js): where
// "Message agent" goes, the thread model and the composer payload.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import * as M from "../../ark_studio/web/js/agent-conversation-model.js";
import { rowTarget } from "../../ark_studio/web/js/agent-messages-model.js";
import { projectMessages } from "../../ark_studio/web/js/board-model.js";

const sessions = [
  { id: "s1", status: "running", title: "Sweep", linked_units: ["T-0002"], project: { id: "p1" } },
  { id: "s2", status: "completed", title: "Old", linked_units: ["T-0003"], project: { id: "p1" } },
  { id: "s3", status: "idle", title: "Other project", linked_units: ["T-0004"], project: { id: "p2" } },
  { id: "s4", status: "idle", title: "Task", task_ref: "T-0005", project: { id: "p1" } },
];

test("routing: an ARK session opens in the sidebar", () => {
  const preset = rowTarget("agent", { kind: "session", id: "s9", state: "done", title: "Done" });
  assert.deepEqual(M.routeMessage({ preset }), { to: "session", id: "s9", unit: "" });
  // Narrow window: still the session (the Sessions page).
  assert.equal(M.routeMessage({ preset, sidebar: false }).to, "session");
});

test("routing: node menu picks a live session working on the node, else the conversation with my agents", () => {
  assert.deepEqual(M.routeMessage({ unitUid: "T-0002", sessions, projectId: "p1" }), { to: "session", id: "s1", unit: "T-0002" });
  assert.deepEqual(M.routeMessage({ unitUid: "T-0005", sessions, projectId: "p1" }), { to: "session", id: "s4", unit: "T-0005" });
  // A finished session or another project's does not take it.
  assert.deepEqual(M.routeMessage({ unitUid: "T-0003", sessions, projectId: "p1" }),
    { to: "conversation", target: "mine", unit: "T-0003", label: "" });
  assert.equal(M.routeMessage({ unitUid: "T-0004", sessions, projectId: "p1" }).to, "conversation");
});

test("routing: external agents and hosts get a conversation, on any window", () => {
  const actor = rowTarget("agent", { kind: "external", id: "agent:ana/coder", title: "coder" });
  assert.deepEqual(M.routeMessage({ preset: actor }), { to: "conversation", target: "actor:agent:ana/coder", unit: "", label: "coder" });
  const host = rowTarget("host", { deviceId: "dev-1", label: "Laptop" });
  assert.equal(M.routeMessage({ preset: host }).target, "host:dev-1");
  assert.equal(M.routeMessage({ preset: { value: "mine", kind: "mine" } }).target, "mine");
  assert.equal(M.routeMessage({ preset: actor, sidebar: false }).to, "conversation");
  assert.equal(M.routeMessage({ preset: { value: "host:bad id", kind: "host" } }).to, "dialog");
  assert.equal(M.routeMessage({ preset: { value: "x", kind: "weird" } }).to, "dialog");
});

test("targets: labels and switcher values", () => {
  assert.equal(M.externalTarget(M.externalValue("label:laptop")), "label:laptop");
  assert.equal(M.externalTarget("s1"), "");
  assert.deepEqual(M.targetLabel("mine"), { kind: "mine", label: "", key: "conv.target.mine" });
  assert.equal(M.targetLabel("token:t1", { tokens: [{ id: "t1", label: "laptop" }] }).label, "laptop");
  assert.equal(M.targetLabel("actor:agent:ana/coder").label, "ana/coder");
  assert.equal(M.targetLabel("host:dev-1", { hosts: { "dev-1": "Laptop" } }).label, "Laptop");
  assert.ok(M.validTarget("actor:agent:a/b"));
  assert.ok(!M.validTarget("everyone"));
});

test("message state: sent, delivered, seen, replied", () => {
  assert.equal(M.messageState({ status: "queued" }), "sent");
  assert.equal(M.messageState({ status: "delivered" }), "delivered");
  assert.equal(M.messageState({ status: "delivered", seen_at: "2026-11-30T00:00:00+00:00" }), "seen");
  assert.equal(M.messageState({ status: "read" }), "seen");
  assert.equal(M.messageState({ status: "answered" }), "replied");
});

test("thread blocks: messages, replies, comments and questions in server order", () => {
  const items = [
    { kind: "message", key: "m1", id: 1, body: "Stop at 8", status: "answered", at: "a", unit: { uid: "T-0001" }, refs: ["T-0001", "T-0002"] },
    { kind: "reply", key: "r1.0", message_id: 1, by: "agent:ana/coder", body: "Stopping.", at: "b" },
    { kind: "comment", key: "c4", by: "agent:ana/coder", body: "Plots", at: "c", unit: { uid: "T-0002", title: "Plots" } },
    { kind: "ask", key: "a9", by: "agent:ana/coder", at: "d", task: "T-0001", unit: { uid: "D-0001", title: "Keep?", status: "open" } },
    { kind: "unknown", key: "z" },
    { kind: "reply" },
  ];
  const blocks = M.threadBlocks(items);
  assert.deepEqual(blocks.map((b) => b.kind), ["user", "agent", "comment", "ask"]);
  assert.deepEqual(blocks[0].refs, ["T-0001", "T-0002"]);
  assert.equal(blocks[0].state, "replied");
  assert.equal(blocks[1].by, "ana/coder");
  assert.equal(blocks[1].message, 1);
  assert.equal(blocks[3].text, "Keep?");
  assert.notEqual(M.blockSignature(blocks[0]), M.blockSignature({ ...blocks[0], state: "seen" }));
});

test("pages: older ones go first, without repeats", () => {
  const latest = [{ key: "m3" }, { key: "m4" }];
  assert.deepEqual(M.prependPage(latest, [{ key: "m1" }, { key: "m3" }]).map((x) => x.key), ["m1", "m3", "m4"]);
});

test("conversation list: pending targets first, no duplicates", () => {
  const list = [{ target: "mine", unread: 1 }, { target: "label:laptop" }];
  const out = M.conversationList(list, ["host:dev-1", "mine"]);
  assert.deepEqual(out.map((x) => x.target), ["host:dev-1", "mine", "label:laptop"]);
  assert.equal(out[0].pending, true);
});

test("composer payload: text, target and up to ten unit references", () => {
  assert.deepEqual(M.sendPayload("mine", "  hi  "), { body: "hi", target: "mine" });
  const refs = ["T-1", "T-2", "T-1", ...Array.from({ length: 12 }, (_, i) => `X-${i}`)];
  const body = M.sendPayload("label:laptop", "go", refs);
  assert.equal(body.unit, "T-1");
  assert.equal(body.refs.length, M.MAX_REFS);
  assert.equal(M.sendProblem(" "), "agent_msg.empty");
  assert.equal(M.sendProblem("x".repeat(5), 4), "agent_msg.too_long");
  assert.equal(M.sendProblem("ok"), "");
});

test("board: an agent reply without a node is titled by the agent", () => {
  const list = projectMessages({ id: "p1", groups: { reply: [
    { key: "am:7", kind: "agent_reply", id: 7, uid: "", author: "agent:ana/coder", author_name: "ana/coder", body: "Done", new: true, at: "2026-11-30T00:00:00+00:00" },
    { key: "am:8", kind: "agent_reply", id: 8, uid: "T-0001", title: "Sweep", author_name: "ana/coder", body: "Read", new: false },
  ] } });
  assert.equal(list.length, 1); // read reply notices leave the board
  assert.equal(list[0].title, "ana/coder");
  assert.equal(list[0].key, "am:7");
});

test("Runs list: conversations follow the session search and filters", () => {
  const list = [
    { target: "mine", unread: 2, agents: ["agent:ana/coder"], last: { from: "agent", body: "Epoch 6" } },
    { target: "label:laptop", unread: 0, last: { from: "person", body: "Which GPU?", status: "delivered" } },
    { target: "host:dev-1", unread: 0, agents: ["agent:ana/plots"], last: { from: "agent", body: "Plots done" } },
  ];
  const label = (t) => M.targetLabel(t).label || "Any of my agents";
  const ids = (out) => out.map((c) => c.target);
  assert.deepEqual(ids(M.filterConversations(list, { label })), ["mine", "label:laptop", "host:dev-1"]);
  assert.deepEqual(ids(M.filterConversations(list, { filter: "active", label })), ["mine", "label:laptop"]);
  assert.deepEqual(ids(M.filterConversations(list, { filter: "completed", label })), ["host:dev-1"]);
  assert.deepEqual(M.filterConversations(list, { filter: "subagents", label }), []);
  assert.deepEqual(ids(M.filterConversations(list, { query: "laptop", label })), ["label:laptop"]);
  assert.deepEqual(ids(M.filterConversations(list, { query: "PLOTS", label })), ["host:dev-1"]);
  assert.deepEqual(ids(M.filterConversations(list, { query: "ana/coder", label })), ["mine"]);
  assert.equal(M.conversationActive({ last: { from: "person", status: "answered" } }), false);
});

test("agents seen calling ARK: presence, host names and the row target (D-0060)", () => {
  assert.deepEqual(M.conversationPresence({ online: true, last_seen: "2026-11-30T10:00:00+00:00" }),
    { online: true, lastSeen: "2026-11-30T10:00:00+00:00" });
  assert.deepEqual(M.conversationPresence({ online: false, last_seen: "2026-11-29T10:00:00+00:00" }),
    { online: false, lastSeen: "2026-11-29T10:00:00+00:00" });
  assert.equal(M.conversationPresence({ online: false, last_seen: null }), null);
  assert.equal(M.conversationPresence(undefined), null);
  const list = [
    { target: "host:dev-1", count: 0, last: null, host_name: "Laptop", online: true },
    { target: "token:t1", count: 2, host_name: "ignored" },
  ];
  assert.deepEqual(M.hostNames(list), { "dev-1": "Laptop" });
  assert.equal(M.targetLabel("host:dev-1", { hosts: M.hostNames(list) }).label, "Laptop");
  // A seen agent without messages is listed after a pending one, as given.
  assert.deepEqual(M.conversationList(list, ["mine"]).map((c) => c.target), ["mine", "host:dev-1", "token:t1"]);
  // The Home card row goes to the server's target, the same conversation.
  assert.deepEqual(rowTarget("agent", { kind: "external", id: "agent:ana", title: "ana", target: "host:dev-1" }),
    { value: "host:dev-1", kind: "host", label: "ana" });
  assert.deepEqual(rowTarget("agent", { kind: "external", id: "agent:ana", title: "ana", target: "token:t9" }),
    { value: "token:t9", kind: "token", label: "ana" });
  assert.deepEqual(rowTarget("agent", { kind: "external", id: "agent:ana", title: "ana", target: "host:bad id" }),
    { value: "actor:agent:ana", kind: "actor", label: "ana" });
  const route = M.routeMessage({ preset: rowTarget("agent", { kind: "external", id: "agent:ana", title: "ana", target: "host:dev-1" }) });
  assert.equal(route.to, "conversation");
  assert.equal(route.target, "host:dev-1");
});

test("T-0622: external conversation header stays pinned at top in 0-session projects and lays out status horizontally", () => {
  const css = fs.readFileSync(path.resolve(process.cwd(), "ark_studio/web/css/app.css"), "utf8");
  // Empty-session :has(.sw-empty-line) rules must never hijack .sw-main.sw-ext-on > .sw-ext-host > .sw-ext-head.
  assert.equal(css.includes(".sw-main:has(.sw-empty-line)"), false, "unguarded .sw-main:has(.sw-empty-line) would hijack external conversation header");
  assert.match(css, /\.sw-main:not\(\.sw-ext-on\):has\(\.sw-empty-line\)\s+\.sw-main-head\{/);
  // .sw-ext-head .sw-head-status carries .ssb-status (column in sidebar) and must explicitly reset to row in the main header.
  assert.match(css, /\.sw-ext-head\s+\.sw-head-status\{[^}]*flex-direction:row/);
});

