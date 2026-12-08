// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { describe, it, beforeEach } from "node:test";
import assert from "node:assert/strict";

import {
  getSessionChoices,
  peekSessionChoices,
  notifySessionChoicesChanged,
  resetSessionChoices,
  subscribeSessionChoices,
  _clearSessionChoicesForTest,
} from "../../ark_studio/web/js/session-composer-store.js";

describe("session-composer-store", () => {
  beforeEach(() => {
    _clearSessionChoicesForTest();
  });

  it("returns the exact same mutable choices object across Sidebar and Runs view", () => {
    const session = {
      id: "s_shared_1",
      platform: "codex",
      model: "gpt-5",
      effort: "medium",
      access_mode: "read_only",
      model_account: "",
      remote_worker: null,
    };
    const fromSidebar = getSessionChoices(session);
    const fromRuns = getSessionChoices(session);
    assert.strictEqual(fromSidebar, fromRuns);

    // Mutating in Sidebar is immediately visible in Runs view via the same reference.
    fromSidebar.model = "gpt-5.4";
    fromSidebar.effort = "high";
    fromSidebar.access_mode = "full_access";
    fromSidebar.dirty = true;
    assert.equal(fromRuns.model, "gpt-5.4");
    assert.equal(fromRuns.effort, "high");
    assert.equal(fromRuns.access_mode, "full_access");
    assert.equal(peekSessionChoices("s_shared_1")?.model, "gpt-5.4");
  });

  it("notifies subscribed surfaces on change and reset", () => {
    const session = { id: "s_sync_2", platform: "antigravity", model: "gemini-2.5-pro", access_mode: "full_access" };
    const seen = [];
    const off = subscribeSessionChoices((sid) => seen.push(sid));
    try {
      const choices = getSessionChoices(session);
      choices.model = "claude-opus-4";
      choices.dirty = true;
      notifySessionChoicesChanged(session.id);
      assert.deepEqual(seen, ["s_sync_2"]);

      resetSessionChoices(session.id);
      assert.deepEqual(seen, ["s_sync_2", "s_sync_2"]);
      assert.equal(peekSessionChoices(session.id), null);
    } finally {
      off();
    }
  });

  it("preserves dirty user edits across server polls, but refreshes clean entries", () => {
    const s1 = { id: "s_poll_3", platform: "claude", model: "sonnet", effort: "", access_mode: "read_only" };
    const clean = getSessionChoices(s1);
    assert.equal(clean.model, "sonnet");

    // Server updates model while user has NOT edited -> refreshes cleanly.
    const s2 = { ...s1, model: "opus" };
    const refreshed = getSessionChoices(s2);
    assert.equal(refreshed.model, "opus");

    // Once user makes a dirty edit, background polls must NOT overwrite it.
    refreshed.model = "haiku";
    refreshed.dirty = true;
    const s3 = { ...s2, model: "sonnet-4" };
    const kept = getSessionChoices(s3);
    assert.strictEqual(kept, refreshed);
    assert.equal(kept.model, "haiku");
  });
});
