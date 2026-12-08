// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/account_sync_prefs.test.mjs
// D-0055: keyboard shortcuts and the guided tour's progress follow the
// account (prefs.shortcuts / prefs.guidance) with this browser's storage as
// the cache; one browser copy of the theme preference; retired browser keys.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

function memoryStorage(entries = {}) {
  const map = new Map(Object.entries(entries));
  return {
    getItem: (key) => (map.has(key) ? map.get(key) : null),
    setItem: (key, value) => { map.set(key, String(value)); },
    removeItem: (key) => { map.delete(key); },
    map,
  };
}

globalThis.localStorage = memoryStorage();
const shortcuts = await import("../../ark_studio/web/js/shortcuts.js");
const guidance = await import("../../ark_studio/web/js/guidance-model.js");
const themePref = await import("../../ark_studio/web/js/appearance.js");
const { homeIsBoard } = await import("../../ark_studio/web/js/home-flags.js");

test("shortcuts: the account form holds only what differs from the defaults", () => {
  globalThis.localStorage = memoryStorage();
  const sent = [];
  shortcuts.onShortcutsChange((value) => sent.push(value));
  assert.equal(shortcuts.hasCustomShortcuts(), false);
  shortcuts.setShortcut("chat", "Alt+K");
  shortcuts.setTagShortcut(" idea ", "Alt+1");
  assert.deepEqual(sent.at(-1), { actions: { chat: "Alt+K" }, tags: { idea: "Alt+1" } });
  assert.equal(shortcuts.hasCustomShortcuts(), true);
  shortcuts.removeTagShortcut("idea");
  shortcuts.resetShortcuts();
  assert.deepEqual(sent.at(-1), { actions: {}, tags: {} });
  assert.equal(sent.length, 4);
  shortcuts.onShortcutsChange(null);
});

test("shortcuts: the account copy replaces this browser's without echoing back", () => {
  globalThis.localStorage = memoryStorage({
    "ark.shortcuts.v1": JSON.stringify({ chat: "Alt+Q" }), "ark.tagShortcuts.v1": JSON.stringify({ old: "Alt+9" }),
  });
  let echoed = 0;
  shortcuts.onShortcutsChange(() => { echoed += 1; });
  shortcuts.adoptShortcutPrefs({ actions: { palette: "Ctrl+Shift+P", unknown: "Alt+U" }, tags: { idea: "Alt+1" } });
  assert.equal(echoed, 0);
  assert.equal(shortcuts.getShortcut("palette"), "Ctrl+Shift+P");
  assert.equal(shortcuts.getShortcut("chat"), shortcuts.DEFAULT_SHORTCUTS.chat);
  assert.deepEqual(shortcuts.getTagShortcuts(), { idea: "Alt+1" });
  assert.equal("unknown" in shortcuts.getShortcuts(), false);
  // An empty account copy means all defaults.
  shortcuts.adoptShortcutPrefs({});
  assert.equal(globalThis.localStorage.map.size, 0);
  shortcuts.onShortcutsChange(null);
});

test("guided tour: every saved change reaches the account hook; adopting does not", () => {
  const storage = memoryStorage();
  const key = guidance.guidanceKey("ann");
  const sent = [];
  guidance.onGuidanceChange((value) => sent.push(value));
  assert.equal(guidance.hasGuidanceProgress(storage, key), false);
  guidance.saveGuidance(storage, key, { status: "paused", step: 2 });
  assert.deepEqual(sent, [{ status: "paused", step: 2 }]);
  assert.equal(guidance.hasGuidanceProgress(storage, key), true);
  guidance.adoptGuidance(storage, key, { status: "completed", step: 99 });
  assert.equal(sent.length, 1);
  assert.deepEqual(guidance.readGuidance(storage, key), { status: "completed", step: guidance.GUIDANCE_STEPS.length - 1 });
  guidance.adoptGuidance(storage, key, "junk");
  assert.deepEqual(guidance.readGuidance(storage, key), { status: "new", step: 0 });
  assert.equal(guidance.hasGuidanceProgress(storage, key), false);
  guidance.onGuidanceChange(null);
});

test("theme: one browser key; the old copies are read once, then removed", () => {
  const { readThemePref, resolveTheme, writeThemePref, THEME_PREF_KEY } = themePref;
  assert.equal(THEME_PREF_KEY, "ark.themePref");
  let storage = memoryStorage({ "ark.theme": "dark", "ark.loginTheme": "light", "ark.prefsV2": "1" });
  assert.equal(readThemePref(storage), "light"); // the sign-in page's choice was the newer one
  assert.equal(storage.map.get("ark.themePref"), "light");
  assert.equal(storage.map.has("ark.theme") || storage.map.has("ark.loginTheme"), false);
  storage = memoryStorage({ "ark.theme": "dark" });
  assert.equal(readThemePref(storage), "dark");
  storage = memoryStorage({ "ark.themePref": "system", "ark.theme": "light" });
  assert.equal(readThemePref(storage), "system");
  assert.equal(storage.map.has("ark.theme"), false);
  assert.equal(readThemePref(memoryStorage()), null);
  assert.equal(readThemePref(null), null);
  assert.equal(writeThemePref(storage, "bogus"), "light");
  assert.equal(resolveTheme("system", true), "dark");
  assert.equal(resolveTheme("system", false), "light");
  assert.equal(resolveTheme(null, true), "light");
  assert.equal(resolveTheme("dark", false), "dark");
});

test("theme: no other browser copy is written", async () => {
  const web = new URL("../../ark_studio/web/js/", import.meta.url);
  for (const name of ["state.js", "profile.js", "startup-graph.js", "i18n.js"]) {
    const source = await readFile(new URL(name, web), "utf8");
    assert.doesNotMatch(source, /setItem\("ark\.(theme|loginTheme|prefsV2)"/, name);
  }
});

test("retired switches and migrations are gone", async () => {
  globalThis.localStorage = memoryStorage({ "ark.flag.homeBoard": "0" });
  assert.equal(homeIsBoard(), true);
  const web = new URL("../../ark_studio/web/js/", import.meta.url);
  const profile = await readFile(new URL("profile.js", web), "utf8");
  assert.doesNotMatch(profile, /migrateLegacyGraphDisplay|ark\.loginTheme/);
  const display = await import("../../ark_studio/web/js/graph-display.js");
  assert.equal(display.migrateLegacyMind, undefined);
  assert.equal(display.LEGACY_MIND_KEY, undefined);
  const prompts = await readFile(new URL("starter-prompts.js", web), "utf8");
  assert.doesNotMatch(prompts, /\.agent-token|Agent access|智能体访问令牌/);
  assert.match(prompts, /Settings → Personal → Access tokens/);
  assert.match(prompts, /设置 → 个人 → 访问令牌/);
});

test("editor and experiment switches: browser cache, account form, migration", async () => {
  const sw = await import("../../ark_studio/web/js/synced-switches.js");
  const editorModel = await import("../../ark_studio/web/js/editor-model.js");
  const messages = await import("../../ark_studio/web/js/agent-messages-model.js");
  assert.equal(editorModel.VIEW_FIRST_KEY, "ark.editor.viewFirst");
  assert.equal(messages.AGENT_MESSAGES_KEY, "ark.exp.agentMessages");
  // Every switch is on by default; only an explicit "0" turns one off.
  let storage = memoryStorage();
  assert.equal(editorModel.viewFirstEnabled(storage), true);
  assert.equal(messages.messagesEnabledIn(storage), true);
  assert.equal(messages.messagesEnabledIn(memoryStorage({ "ark.exp.agentMessages": "yes" })), true);
  assert.equal(messages.messagesEnabledIn(memoryStorage({ "ark.exp.agentMessages": "0" })), false);
  assert.deepEqual(sw.switchGroupValue("experiments", storage), {});
  // A change is written to the browser and handed to the account hook.
  const sent = [];
  sw.onSwitchChange((group, value) => sent.push([group, value]));
  editorModel.setViewFirst(false, storage);
  sw.writeSwitch("experiments", "agent_messages", false, storage);
  sw.writeSwitch("editor", "auto_reveal", true, storage);
  sw.writeSwitch("editor", "unknown", true, storage);
  assert.deepEqual(sent, [
    ["editor", { view_first: false }],
    ["experiments", { agent_messages: false }],
    ["editor", { view_first: false, auto_reveal: true }],
  ]);
  assert.equal(editorModel.viewFirstEnabled(storage), false);
  assert.equal(messages.messagesEnabledIn(storage), false);
  // First sign-in with an account without them: this browser's are uploaded.
  storage = memoryStorage({ "ark.editor.viewFirst": "0", "ark.editor.syncScroll": "1", "ark.exp.agentMessages": "0" });
  assert.deepEqual(sw.adoptSwitches({}, storage),
    { editor: { view_first: false, sync_scroll: true }, experiments: { agent_messages: false } });
  assert.deepEqual(sw.adoptSwitches({}, memoryStorage()), {}, "nothing set: nothing to upload");
  // The account's copy replaces the browser's (missing = default), without echo.
  sent.length = 0;
  assert.deepEqual(sw.adoptSwitches({ editor: { auto_reveal: false }, experiments: { agent_messages: true } }, storage), {});
  assert.equal(sent.length, 0);
  assert.equal(storage.map.has("ark.editor.viewFirst"), false);
  assert.equal(storage.map.get("ark.editor.autoReveal"), "0");
  assert.equal(storage.map.get("ark.exp.agentMessages"), "1");
  assert.equal(editorModel.viewFirstEnabled(storage), true);
  // Account explicitly off keeps it off; an empty or broken copy means defaults.
  assert.deepEqual(sw.adoptSwitchGroup("experiments", { agent_messages: false }, storage), ["agent_messages"]);
  assert.equal(messages.messagesEnabledIn(storage), false);
  sw.adoptSwitchGroup("experiments", "junk", storage);
  assert.equal(messages.messagesEnabledIn(storage), true);
  // Blocked storage: defaults, no throw.
  const blocked = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("blocked"); } };
  assert.equal(editorModel.viewFirstEnabled(blocked), true);
  sw.writeSwitch("editor", "view_first", false, blocked);
  sw.onSwitchChange(null);
});
