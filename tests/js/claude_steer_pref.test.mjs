// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/claude_steer_pref.test.mjs
// T-0530: Claude Code immediate Steer default + Settings preference (immediate vs queue).
import assert from "node:assert/strict";
import { test } from "node:test";

import {
  DEFAULT_SESSION_STEER_MODE, SESSION_STEER_MODE_KEY, SESSION_STEER_MODES,
  adoptSessionSteerMode, normalizeSessionSteerMode, onSessionSteerModeChange,
  sessionSteerMode, writeSessionSteerMode,
} from "../../ark_studio/web/js/session-steer-pref.js";
import {
  composerHintKey, composerKeyAction, composerPlaceholderKey, turnRunning,
} from "../../ark_studio/web/js/session-sidebar-model.js";

function memoryStorage(entries = {}) {
  const map = new Map(Object.entries(entries));
  return {
    getItem: (key) => (map.has(key) ? map.get(key) : null),
    setItem: (key, value) => { map.set(key, String(value)); },
    removeItem: (key) => { map.delete(key); },
    map,
  };
}

const claudeStreamRunning = {
  id: "s_claude_1",
  platform: "claude",
  status: "running",
  capabilities: { stream_input: true, followup: true, live_steer: true, turn_state: "running" },
};

const claudeStreamIdle = {
  id: "s_claude_1",
  platform: "claude",
  status: "idle",
  capabilities: { stream_input: true, followup: true, live_steer: true, turn_state: "waiting" },
};

const oneShotRunning = {
  id: "s_oneshot_1",
  platform: "gemini",
  status: "running",
  capabilities: { stream_input: false, followup: false, live_steer: false },
};

test("steer preference defaults to immediate and persists cleanly", () => {
  const storage = memoryStorage();
  assert.equal(DEFAULT_SESSION_STEER_MODE, "immediate");
  assert.deepEqual(SESSION_STEER_MODES, ["immediate", "queue"]);
  assert.equal(sessionSteerMode(storage), "immediate");
  assert.equal(normalizeSessionSteerMode("bogus"), "");

  const events = [];
  onSessionSteerModeChange((value) => events.push(value));
  assert.equal(writeSessionSteerMode("queue", storage), "queue");
  assert.equal(storage.map.get(SESSION_STEER_MODE_KEY), "queue");
  assert.equal(sessionSteerMode(storage), "queue");
  assert.deepEqual(events, ["queue"]);

  assert.equal(writeSessionSteerMode("immediate", storage), "immediate");
  assert.equal(sessionSteerMode(storage), "immediate");
  assert.deepEqual(events, ["queue", "immediate"]);

  // Adopting account preference updates local storage without echoing back.
  assert.equal(adoptSessionSteerMode({ session_steer_mode: "queue" }, storage), null);
  assert.equal(sessionSteerMode(storage), "queue");
  assert.equal(events.length, 2);

  // When the account has no stored preference yet, local choice is returned to upload once.
  assert.deepEqual(adoptSessionSteerMode({}, storage), { session_steer_mode: "queue" });

  onSessionSteerModeChange(null);
});

test("default immediate mode: Enter and Ctrl/Cmd+Enter both send immediately on live-steer Claude Code", () => {
  const running = turnRunning(claudeStreamRunning);
  const liveSteer = Boolean(claudeStreamRunning.capabilities.live_steer);
  assert.equal(running, true);
  assert.equal(liveSteer, true);

  // Default steerMode is "immediate".
  assert.equal(composerKeyAction({ key: "Enter" }, { running, liveSteer }), "now");
  assert.equal(composerKeyAction({ key: "Enter" }, { running, liveSteer, steerMode: "immediate" }), "now");
  assert.equal(composerKeyAction({ key: "Enter", ctrlKey: true }, { running, liveSteer, steerMode: "immediate" }), "now");
  assert.equal(composerKeyAction({ key: "Enter", metaKey: true }, { running, liveSteer, steerMode: "immediate" }), "now");
  assert.equal(composerKeyAction({ key: "Enter", shiftKey: true }, { running, liveSteer, steerMode: "immediate" }), "newline");
  assert.equal(composerKeyAction({ key: "Enter", isComposing: true }, { running, liveSteer, steerMode: "immediate" }), null);

  assert.equal(composerHintKey(running, claudeStreamRunning, "immediate"), "session.composer.keys_steer");
  assert.equal(
    composerPlaceholderKey({ mode: "steer", channel: "stdin" }, claudeStreamRunning, "immediate"),
    "tasks.thread.steer_placeholder",
  );
});

test("queue mode: Enter queues and Ctrl/Cmd+Enter sends immediately on live-steer Claude Code", () => {
  const running = turnRunning(claudeStreamRunning);
  const liveSteer = Boolean(claudeStreamRunning.capabilities.live_steer);

  assert.equal(composerKeyAction({ key: "Enter" }, { running, liveSteer, steerMode: "queue" }), "queue");
  assert.equal(composerKeyAction({ key: "Enter", ctrlKey: true }, { running, liveSteer, steerMode: "queue" }), "now");
  assert.equal(composerKeyAction({ key: "Enter", metaKey: true }, { running, liveSteer, steerMode: "queue" }), "now");
  assert.equal(composerKeyAction({ key: "Enter", shiftKey: true }, { running, liveSteer, steerMode: "queue" }), "newline");

  assert.equal(composerHintKey(running, claudeStreamRunning, "queue"), "session.composer.keys_running");
  assert.equal(
    composerPlaceholderKey({ mode: "steer", channel: "stdin" }, claudeStreamRunning, "queue"),
    "tasks.thread.queue_placeholder",
  );
});

test("idle stream session and non-live-steer one-shot session keep safe behavior in both modes", () => {
  // Waiting between turns: Enter always sends normally regardless of preference.
  const idleRunning = turnRunning(claudeStreamIdle);
  assert.equal(idleRunning, false);
  assert.equal(composerKeyAction({ key: "Enter" }, { running: idleRunning, liveSteer: true, steerMode: "queue" }), "send");
  assert.equal(composerHintKey(idleRunning, claudeStreamIdle, "queue"), "session.composer.keys_idle");

  // Non-live-steer one-shot session: plain Enter still queues so it never interrupts unexpectedly.
  const oneShotActive = turnRunning(oneShotRunning);
  assert.equal(oneShotActive, true);
  assert.equal(composerKeyAction({ key: "Enter" }, { running: oneShotActive, liveSteer: false, steerMode: "immediate" }), "queue");
  assert.equal(composerKeyAction({ key: "Enter", ctrlKey: true }, { running: oneShotActive, liveSteer: false, steerMode: "immediate" }), "now");
  assert.equal(composerHintKey(oneShotActive, oneShotRunning, "immediate"), "session.composer.keys_running");
});
