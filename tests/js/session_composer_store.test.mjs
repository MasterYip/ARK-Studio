// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { describe, it, beforeEach, afterEach } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";

import {
  getSessionChoices,
  peekSessionChoices,
  notifySessionChoicesChanged,
  reconcileSessionChoices,
  resetSessionChoices,
  subscribeSessionChoices,
  _clearSessionChoicesForTest,
} from "../../ark_studio/web/js/session-composer-store.js";

function makeMemoryStorage() {
  const data = new Map();
  return {
    getItem: (k) => (data.has(k) ? data.get(k) : null),
    setItem: (k, v) => { data.set(k, String(v)); },
    removeItem: (k) => { data.delete(k); },
    clear: () => { data.clear(); },
    _map: data,
  };
}

describe("session-composer-store", () => {
  let prevStorage;
  let storage;

  beforeEach(() => {
    prevStorage = globalThis.sessionStorage;
    storage = makeMemoryStorage();
    Object.defineProperty(globalThis, "sessionStorage", { value: storage, configurable: true, writable: true });
    _clearSessionChoicesForTest();
  });

  afterEach(() => {
    _clearSessionChoicesForTest();
    if (prevStorage === undefined) delete globalThis.sessionStorage;
    else Object.defineProperty(globalThis, "sessionStorage", { value: prevStorage, configurable: true, writable: true });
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

  it("persists only dirty entries to sessionStorage, restores on fresh read, caps at 64, and clears on reset", () => {
    const clean = getSessionChoices({ id: "s_clean", platform: "claude", model: "sonnet", access_mode: "read_only" });
    notifySessionChoicesChanged("s_clean");
    assert.equal(storage.getItem("ark_session_composer_choices_v1"), null);
    assert.equal(clean.dirty, false);

    const dirty = getSessionChoices({ id: "s_dirty", platform: "codex", model: "gpt-5", effort: "low", access_mode: "read_only" });
    dirty.effort = "high";
    dirty.worker_id = "w_1";
    dirty.worker_explicit = true;
    dirty.dirty = true;
    notifySessionChoicesChanged("s_dirty");

    const raw = JSON.parse(storage.getItem("ark_session_composer_choices_v1"));
    assert.deepEqual(Object.keys(raw), ["s_dirty"]);
    assert.equal(raw.s_dirty.effort, "high");
    assert.equal(raw.s_dirty.worker_id, "w_1");
    assert.equal(raw.s_dirty.worker_explicit, true);

    // Simulate reload: clear in-memory cache only, keep sessionStorage.
    const saved = storage.getItem("ark_session_composer_choices_v1");
    _clearSessionChoicesForTest();
    storage.setItem("ark_session_composer_choices_v1", saved);
    assert.equal(peekSessionChoices("s_dirty")?.effort, "high");
    assert.equal(peekSessionChoices("s_dirty")?.worker_id, "w_1");
    assert.equal(peekSessionChoices("s_dirty")?.worker_explicit, true);

    // Reset removes from both memory and sessionStorage.
    resetSessionChoices("s_dirty");
    assert.equal(peekSessionChoices("s_dirty"), null);
    assert.equal(storage.getItem("ark_session_composer_choices_v1"), null);

    // Enforce 64-entry cap keeping the most recently updated entries.
    for (let i = 0; i < 70; i += 1) {
      const ch = getSessionChoices({ id: `s_cap_${i}`, platform: "codex", access_mode: "read_only" });
      ch.effort = "high";
      ch.dirty = true;
      notifySessionChoicesChanged(`s_cap_${i}`);
    }
    const capped = JSON.parse(storage.getItem("ark_session_composer_choices_v1"));
    assert.equal(Object.keys(capped).length, 64);
    assert.equal(capped.s_cap_0, undefined);
    assert.equal(capped.s_cap_5, undefined);
    assert.equal(capped.s_cap_6.effort, "high");
    assert.equal(capped.s_cap_69.effort, "high");
  });

  it("degrades gracefully on corrupt JSON, quota errors, or missing sessionStorage", () => {
    storage.setItem("ark_session_composer_choices_v1", "{bad json");
    assert.equal(peekSessionChoices("s_x"), null);

    storage.setItem = () => { throw new Error("QuotaExceededError"); };
    const ch = getSessionChoices({ id: "s_quota", platform: "codex", access_mode: "read_only" });
    ch.effort = "high";
    ch.dirty = true;
    assert.doesNotThrow(() => notifySessionChoicesChanged("s_quota"));

    delete globalThis.sessionStorage;
    _clearSessionChoicesForTest();
    const mem = getSessionChoices({ id: "s_mem", platform: "codex", access_mode: "read_only" });
    mem.effort = "medium";
    mem.dirty = true;
    assert.doesNotThrow(() => notifySessionChoicesChanged("s_mem"));
    assert.equal(peekSessionChoices("s_mem")?.effort, "medium");
  });

  it("reconcileSessionChoices never clamps while presetReady is false and clamps when ready", () => {
    const ch = { access_mode: "plan", effort: "xhigh", project_manage: true };
    reconcileSessionChoices({
      choices: ch,
      session: { access_mode: "read_only" },
      allowedAccess: ["read_only"],
      efforts: [],
      presetReady: false,
      hasPermissionModes: true,
      fallbackAccess: "read_only",
    });
    assert.equal(ch.access_mode, "plan");
    assert.equal(ch.effort, "xhigh");
    assert.equal(ch.project_manage, true);

    reconcileSessionChoices({
      choices: ch,
      session: { access_mode: "read_only" },
      allowedAccess: ["read_only"],
      efforts: ["low", "medium"],
      presetReady: true,
      hasPermissionModes: false,
      fallbackAccess: "read_only",
    });
    assert.equal(ch.access_mode, "plan", "no permission modes declared: leave access_mode alone");
    assert.equal(ch.effort, "", "ready preset clears unsupported effort");

    reconcileSessionChoices({
      choices: ch,
      session: { access_mode: "read_only" },
      allowedAccess: ["read_only"],
      efforts: ["low", "medium"],
      presetReady: true,
      hasPermissionModes: true,
      fallbackAccess: "read_only",
    });
    assert.equal(ch.access_mode, "read_only");
    assert.equal(ch.project_manage, false);
  });

  it("T-1135: app.css scopes borderless access select to composer tools and keeps effort select visible when disabled", () => {
    const css = fs.readFileSync("ark_studio/web/css/app.css", "utf8");
    assert.match(css, /^\.sw-composer-tools>\.sw-select\.sw-access-select\{/m);
    assert.match(css, /^\.sw-composer-tools>\.sw-select\.sw-access-select:hover\{/m);
    assert.match(css, /^\.sw-composer-tools>\.sw-select\.sw-access-select\.full_access\{/m);
    assert.doesNotMatch(css, /^\.sw-select\.sw-access-select\{/m);
    assert.match(css, /\.sw-access-chip \.sw-select\.sw-access-select\{[^}]*border:0/);
    assert.match(css, /\.sw-select:disabled\{[^}]*opacity:\.66/);

    const sidebar = fs.readFileSync("ark_studio/web/js/session-sidebar.js", "utf8");
    const workspace = fs.readFileSync("ark_studio/web/js/session-workspace.js", "utf8");
    assert.doesNotMatch(sidebar, /const effortSel = efforts\.length \?/);
    assert.doesNotMatch(sidebar, /effortSel \? field\("session\.composer\.sel_effort"/);
    assert.match(sidebar, /disabled: !efforts\.length/);
    assert.match(sidebar, /effort_fixed_by_model/);
    assert.doesNotMatch(workspace, /efforts\.length \? configField\("session\.composer\.sel_effort"/);
    assert.match(workspace, /effort_fixed_by_model/);
  });
});
