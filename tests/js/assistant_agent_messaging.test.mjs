// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

test("T-0363: assistant-response renders Agent session patrol/message tool steps with session jump & delivery badges", () => {
  const src = readFileSync(new URL("../../ark_studio/web/js/assistant-response.js", import.meta.url), "utf8");
  for (const needle of [
    "list_agent_sessions",
    "get_agent_session_status",
    "message_agent_session",
    "assistant-session-link",
    "assistant-delivery-badge",
    "openSessionInSidebar",
    "chat.tool.agent_sent",
    "chat.tool.agent_queued",
    "chat.tool.agent_resumed",
  ]) {
    assert.ok(src.includes(needle), `assistant-response.js should include ${needle}`);
  }
  const chatView = readFileSync(new URL("../../ark_studio/web/js/views/chat.js", import.meta.url), "utf8");
  assert.ok(chatView.includes("chat.tool.agent_patrol"), "views/chat.js should list agent patrol capability");

  const en = readFileSync(new URL("../../ark_studio/web/js/i18n-en.js", import.meta.url), "utf8");
  const zh = readFileSync(new URL("../../ark_studio/web/js/i18n-zh.js", import.meta.url), "utf8");
  for (const key of [
    "chat.tool.agent_patrol",
    "chat.tool.agent_sessions",
    "chat.tool.agent_status",
    "chat.tool.agent_message",
    "chat.tool.agent_sent",
    "chat.tool.agent_queued",
    "chat.tool.agent_resumed",
    "chat.tool.agent_open",
    "log.assistant.session.message",
  ]) {
    assert.ok(en.includes(`"${key}"`), `i18n-en.js missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `i18n-zh.js missing ${key}`);
  }
  assert.ok(src.includes("resolveToolProjectId"), "assistant-response.js must resolve project names to IDs before openSessionInSidebar");
});
