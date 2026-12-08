// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Agent names by session: "Person/SessionShortName" with the session id
// beside it (agent-names.js), carried through presence, comments and the
// support rows.
// Run: node --test tests/js/agent_names.test.mjs
import assert from "node:assert/strict";
import test from "node:test";

import { agentNameWithSession, agentTitle, arkSessionOf, sessionIdOf, shortSessionId } from "../../ark_studio/web/js/agent-names.js";
import { activeAgents, createPresenceModel, mergePresence } from "../../ark_studio/web/js/presence-model.js";
import { authorName } from "../../ark_studio/web/js/comments-model.js";
import { agentRows } from "../../ark_studio/web/js/support-model.js";

test("short session ids keep the start and the end", () => {
  assert.equal(shortSessionId("s_8c1d2e3f9b0a180a6"), "s_…a180a6");
  assert.equal(shortSessionId("abcdef0123456789"), "…456789");
  assert.equal(shortSessionId("s_12345678"), "s_12345678");
  assert.equal(shortSessionId(""), "");
});

test("the ARK session wins over the agent's own session id", () => {
  assert.equal(arkSessionOf({ session: "s_abcdefgh12" }), "s_abcdefgh12");
  assert.equal(arkSessionOf({ session: "not-a-session" }), "");
  assert.equal(sessionIdOf({ session: null, agent_session: "cc-1234" }), "cc-1234");
  assert.equal(agentNameWithSession("ana/Android APK…", { session: "s_8c1d2e3f9b0a180a6" }), "ana/Android APK… · s_…a180a6");
  assert.equal(agentNameWithSession("ana", {}), "ana");
  assert.equal(agentTitle("ana/x", { session: "s_8c1d2e3f9b0a180a6" }), "ana/x\ns_8c1d2e3f9b0a180a6");
});

test("two sessions of one person are two presence agents", () => {
  const model = createPresenceModel();
  const at = new Date().toISOString();
  const base = { kind: "cursor", state: "writing", action: "update", at, expires_at: new Date(Date.now() + 30000).toISOString(), person: "ana", agent: "agent:ana" };
  mergePresence(model, { project: "p", entries: [
    { ...base, actor: "agent:ana#s_aaaaaaaa11", label: "ana/Android APK…", color_key: "agent:ana#s_aaaaaaaa11", session: "s_aaaaaaaa11", unit: 1 },
    { ...base, actor: "agent:ana#s_bbbbbbbb22", label: "ana/Video fonts", color_key: "agent:ana#s_bbbbbbbb22", session: "s_bbbbbbbb22", unit: 1 },
  ] });
  const agents = activeAgents(model);
  assert.equal(agents.length, 2);
  assert.deepEqual(agents.map((a) => a.session).sort(), ["s_aaaaaaaa11", "s_bbbbbbbb22"]);
  assert.notEqual(agents[0].color, agents[1].color);
  assert.equal(agents[0].initials, agents[1].initials); // the person's badge letters
});

test("comment authors use the server label of an agent session", () => {
  assert.equal(authorName({ author: "agent:ana", author_label: "ana/Android APK…" }), "ana/Android APK…");
  assert.equal(authorName({ author: "agent:ana" }), "ana");
  assert.equal(authorName({ author: "bob", author_label: "x" }), "bob");
});

test("support rows carry the label and the session ids", () => {
  const rows = agentRows({
    agents: {
      sessions: [{ id: "s_8c1d2e3f9b0a180a6", title: "Android APK update and release", agent_label: "ana/Android APK…", status: "running" }],
      external: [{ actor: "agent:ana", label: "ana/lab-pc·a1b2", agent_session: "cc-a1b2", writes: 2, last_at: "2026-11-30T10:00:00+00:00" }],
    },
  });
  const session = rows.find((r) => r.kind === "session");
  assert.equal(session.label, "ana/Android APK…");
  assert.equal(session.title, "Android APK update and release");
  assert.equal(session.session, "s_8c1d2e3f9b0a180a6");
  const external = rows.find((r) => r.kind === "external");
  assert.equal(external.label, "ana/lab-pc·a1b2");
  assert.equal(external.agent_session, "cc-a1b2");
});

test("agent replies, assignments and conversation items use the server label", async () => {
  const { agentDisplay, labelledRow } = await import("../../ark_studio/web/js/agent-names.js");
  assert.equal(agentDisplay("agent:ana", "ana/lab-pc·abcd"), "ana/lab-pc·abcd");
  assert.equal(agentDisplay("agent:ana/claude", ""), "ana/claude");
  assert.equal(agentDisplay("ana", "ignored for people"), "ana");
  assert.deepEqual(labelledRow({ author_label: "ana/Fonts", session: "s_8c1d2e3f9b0a180a6" }),
    { session: "s_8c1d2e3f9b0a180a6", agent_session: "" });
  assert.equal(labelledRow({ author: "agent:ana" }), null);
  assert.deepEqual(labelledRow({ by_label: "ana/x", agent_session: "cc-1" }, "by_label"), { session: "", agent_session: "cc-1" });

  const { threadBlocks } = await import("../../ark_studio/web/js/agent-conversation-model.js");
  const [labelled, old] = threadBlocks([
    { key: "r1.0", kind: "reply", by: "agent:ana", author_label: "ana/lab-pc·abcd", agent_session: "cc-0000abcd", body: "Done." },
    { key: "r2.0", kind: "reply", by: "agent:ana", body: "Old." },
  ]);
  assert.equal(labelled.by, "ana/lab-pc·abcd");
  assert.deepEqual(labelled.byRow, { session: "", agent_session: "cc-0000abcd" });
  assert.equal(old.by, "ana");
  assert.equal(old.byRow, null);

  const { replyNotice } = await import("../../ark_studio/web/js/comments-model.js");
  const n = replyNotice({ author: "agent:ana", author_name: "ana", author_label: "ana/Fonts", session: "s_8c1d2e3f9b0a180a6", kind: "agent_reply" });
  assert.equal(n.who, "ana/Fonts");
  assert.deepEqual(n.row, { session: "s_8c1d2e3f9b0a180a6", agent_session: "" });
  const plain = replyNotice({ author: "agent:ana", author_name: "ana", kind: "agent_reply" });
  assert.equal(plain.who, "ana");
  assert.equal(plain.row, null);

  const { historyFromNotice } = await import("../../ark_studio/web/js/needs-model.js");
  const h = historyFromNotice({ kind: "assigned", who: "ana", who_name: "Ana", who_label: "ana/Fonts", agent_session: "cc-1" });
  assert.equal(h.whoName, "ana/Fonts");
  assert.deepEqual(h.whoRow, { session: "", agent_session: "cc-1" });
});
