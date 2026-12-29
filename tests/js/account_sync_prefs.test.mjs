// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/account_sync_prefs.test.mjs
// D-0055: keyboard shortcuts and the guided tour's progress follow the
// account (prefs.shortcuts / prefs.guidance) with this browser's storage as
// the cache; one browser copy of the theme preference; retired browser keys.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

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

async function loadProfile({ profile, storage = new Map(), saved = [], S = {}, failUpdate = null }) {
  const context = vm.createContext({
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    location: { search: "" }, window: { addEventListener() {}, matchMedia: () => null, dispatchEvent() {} },
    CustomEvent: class {}, setTimeout, clearTimeout, URLSearchParams,
  });
  const stub = (names, values = {}) => function () {
    for (const name of names) this.setExport(name, values[name] || (() => ({})));
  };
  const readWeb = (name) => readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(await readWeb("profile.js"), { context });
  await module.link(async (specifier, parent) => {
    const source = await readWeb(specifier.slice(2));
    if (["./home-layout-model.js", "./home-filter-model.js", "./synced-switches.js"].includes(specifier)) {
      const real = new vm.SourceTextModule(source, { context: parent.context });
      await real.link(async (dep, p) => {
        if (dep === "./home-board-packer.js") {
          const packer = new vm.SourceTextModule(await readWeb("home-board-packer.js"), { context: p.context });
          await packer.link(() => { throw new Error("no imports"); });
          return packer;
        }
        throw new Error(`unexpected import: ${dep}`);
      });
      return real;
    }
    const names = [...new Set([...source.matchAll(/export (?:async )?(?:function\*?|class|const|let) (\w+)/g)].map((m) => m[1]))];
    if (specifier === "./api.js") {
      const api = {
        me: async () => ({ profile: null }),
        updateMe: async (body) => {
          if (failUpdate?.()) throw new Error("offline");
          saved.push(body);
          return { profile: { ...profile, prefs: { ...(profile?.prefs || {}), ...body.prefs } } };
        },
      };
      return new vm.SyntheticModule(names, stub(names, { api }), { context: parent.context });
    }
    if (specifier === "./plugin-configs.js") {
      const real = new vm.SourceTextModule(source, { context: parent.context });
      await real.link(() => { throw new Error("no imports"); });
      return real;
    }
    if (specifier === "./state.js") return new vm.SyntheticModule(names, stub(names, { S }), { context: parent.context });
    return new vm.SyntheticModule(names, stub(names), { context: parent.context });
  });
  await module.evaluate();
  return module.namespace;
}

const plain = (value) => JSON.parse(JSON.stringify(value));

test("home layout: account sync, local fallback, no redundant feed save, migration", async () => {
  const model = await import("../../ark_studio/web/js/home-layout-model.js");
  const saved = [];
  const profile = {
    prefs: { home_layout: {
      v: 1, order: ["hero", "feed"], hidden: [], feed: { simple: "reading", full: "reading" },
    } },
    permissions: { read_only: false },
  };
  const account = await loadProfile({ profile, saved });
  account.initProfilePrefs(profile);
  assert.equal(account.homeLayoutFor().v, 2);
  assert.equal(account.homeLayoutFor().widgets.length, 16);
  assert.equal(account.homeLayoutFor().feed.full, "reading");
  assert.deepEqual(plain(account.homeLayoutFor().hidden), []);
  assert.equal(account.homeLayoutFor().order.length, 16);
  assert.equal(account.homeLayoutFor().order[0], "hero");
  // Saving the feed mode it already has makes no request.
  const before = saved.length;
  await account.saveHomeFeedLayout("reading", "full");
  assert.equal(saved.length, before, "no redundant feed save");
  // A changed feed mode saves the whole v2 layout once.
  await account.saveHomeFeedLayout("lines", "full");
  assert.equal(saved.length, before + 1);
  assert.equal(saved.at(-1).prefs.home_layout.v, 2);
  assert.equal(saved.at(-1).prefs.home_layout.feed.full, "lines");
  assert.equal(saved.at(-1).prefs.home_layout.widgets.length, 16);
  assert.equal(Object.hasOwn(saved.at(-1).prefs.home_layout, "order"), false);
  assert.equal(saved.at(-1).prefs.home_layout.widgets.every((w) => w.hidden === false), true);
  assert.equal(account.homeLayoutFor().feed.full, "lines");
  // Restoring the original default clears the account preference (null).
  await account.saveHomeLayout(model.defaultHomeLayout());
  assert.deepEqual(plain(saved.at(-1)), { prefs: { home_layout: null } });
  assert.equal(account.homeLayoutFor().hidden.includes("cost_budget"), true);
  assert.equal(account.homeLayoutFor().feed.full, "lines");
  await account.saveHomeLayout(model.presetHomeLayout("current"));
  const currentEntry = plain(saved.at(-1).prefs.home_layout);
  assert.equal(currentEntry.v, 2);
  assert.equal(currentEntry.preset, "current");
  assert.equal(currentEntry.widgets.some((w) => w.hidden), false);
  assert.equal(account.homeLayoutFor().feed.full, "reading");

  // A read-only / no-account device keeps the layout in this browser.
  const deviceStorage = new Map();
  const deviceSaved = [];
  const device = await loadProfile({ profile: null, storage: deviceStorage, saved: deviceSaved });
  device.initProfilePrefs({ prefs: {}, permissions: { read_only: true } });
  assert.deepEqual(plain(device.homeLayoutFor().hidden), ["cost_budget"]);
  assert.equal(device.homeLayoutFor().v, 2);
  const custom = model.normalizeHomeLayout({ v: 1, order: ["feed", "hero"], hidden: ["support"], feed: { simple: "waterfall", full: "lines" } });
  await device.saveHomeLayout(custom);
  assert.equal(deviceSaved.length, 0, "no account request on a read-only device");
  assert.deepEqual(plain(device.homeLayoutFor()), custom);
  assert.equal(deviceStorage.has("ark.homeLayout.v1"), true);
  assert.equal(deviceStorage.get("ark.simpleFeed.layout.v1"), "waterfall");
  assert.equal(deviceStorage.get("ark.fullFeed.layout.v1"), "lines");

  // An offline save stays cached and serves until the account is reachable.
  const offlineSaved = [];
  let offline = true;
  const offlineProfile = {
    prefs: { home_layout: { v: 1, order: ["hero"], hidden: [], feed: { simple: "reading", full: "lines" } } },
    permissions: { read_only: false },
  };
  const offlineAccount = await loadProfile({
    profile: offlineProfile, saved: offlineSaved, failUpdate: () => offline,
  });
  offlineAccount.initProfilePrefs(offlineProfile);
  const offlineLayout = model.normalizeHomeLayout({ v: 1, order: ["feed", "hero"], hidden: ["support"], feed: { simple: "reading", full: "reading" } });
  await assert.rejects(() => offlineAccount.saveHomeLayout(offlineLayout), /offline/);
  assert.deepEqual(plain(offlineAccount.homeLayoutFor()), offlineLayout, "pending local edit wins while offline");
  assert.equal(offlineSaved.length, 0);
  offline = false;
  await offlineAccount.saveHomeLayout(offlineLayout);
  assert.equal(offlineSaved.length, 1);
  assert.deepEqual(plain(offlineAccount.homeLayoutFor()), offlineLayout);

  // First sign-in preserves an explicit old local Feed layout (Full reading)
  // and uploads it once with the default hidden cost_budget.
  const legacyStorage = new Map([["ark.fullFeed.layout.v1", "reading"]]);
  const legacySaved = [];
  const legacyProfile = { prefs: {}, permissions: { read_only: false } };
  const migrated = await loadProfile({ profile: legacyProfile, storage: legacyStorage, saved: legacySaved });
  migrated.initProfilePrefs(legacyProfile);
  assert.equal(migrated.homeLayoutFor().feed.full, "reading");
  await new Promise((resolve) => setTimeout(resolve, 450));
  const upload = legacySaved.find((body) => body.prefs && Object.hasOwn(body.prefs, "home_layout"));
  assert.ok(upload, "legacy local feed layout is uploaded");
  assert.equal(upload.prefs.home_layout.v, 2);
  assert.equal(upload.prefs.home_layout.feed.full, "reading");
  assert.equal(upload.prefs.home_layout.widgets.length, 16);
  assert.equal(upload.prefs.home_layout.widgets.find((w) => w.id === "cost_budget").hidden, true);
  assert.equal(upload.prefs.home_layout.widgets.find((w) => w.id === "quota_health").hidden, false);
  // With the account copy present nothing is uploaded again.
  const again = [];
  const second = await loadProfile({
    profile: { prefs: { home_layout: { v: 1, hidden: [], feed: { simple: "reading", full: "lines" } } }, permissions: { read_only: false } },
    storage: legacyStorage, saved: again,
  });
  second.initProfilePrefs({ prefs: { home_layout: { v: 1, hidden: [], feed: { simple: "reading", full: "lines" } } }, permissions: { read_only: false } });
  await new Promise((resolve) => setTimeout(resolve, 450));
  assert.equal(again.some((body) => body.prefs && Object.hasOwn(body.prefs, "home_layout")), false);
  assert.equal(second.homeLayoutFor().hidden.includes("cost_budget"), false);
});
