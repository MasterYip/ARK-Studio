// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/onboarding_quick_start.test.mjs
// Verifies T-0934 (including RG-300 revisions):
// 1. Initial Choose Path (`choose_mode`) offers 2 clear paths: Quick Start (1 step)
//    vs Full ARK Initial Setup (4 steps), with Back to language and Demo preview.
// 2. Full Setup Step 1 (`ark_config`) has NO extra Global Assistant button/card, shows
//    `assistant_key` naturally in the machine checks list, copies the ARK config prompt
//    including Global Assistant API instructions, and returns to `choose_mode` on Back.
// 3. Quick-Start creates/picks a project, copies the `quick-start` prompt with embedded
//    token + project ID, supports returning to `choose_mode`, and unlocks Home with
//    `startTour: true` so the unified spotlight tour launches automatically.
// 4. Bug #2 fix: `startPanel()` sets `dataset.homeBlock = "starter"`, survives
//    `orderElements(..., "page")` in Simple Mode, and toggling `toggleStarter()` works
//    cleanly before and after `applyHomeLayout(..., "simple")`.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

class FakeClassList {
  constructor(el) {
    this.el = el;
    this.set = new Set();
  }
  syncFromString(str) {
    this.set = new Set(String(str || "").split(/\s+/).filter(Boolean));
  }
  syncToAttr() {
    this.el.attrs.class = [...this.set].join(" ");
  }
  add(...names) {
    for (const n of names) if (n) this.set.add(n);
    this.syncToAttr();
  }
  remove(...names) {
    for (const n of names) this.set.delete(n);
    this.syncToAttr();
  }
  contains(name) { return this.set.has(name); }
  toggle(name, force) {
    const next = force !== undefined ? Boolean(force) : !this.set.has(name);
    if (next) this.set.add(name);
    else this.set.delete(name);
    this.syncToAttr();
    return next;
  }
}

class FakeNode {
  constructor() {
    this.childNodes = [];
    this.parentNode = null;
  }
  get children() { return this.childNodes.filter((c) => c instanceof FakeElement); }
  appendChild(child) {
    child.parentNode?.removeChild(child);
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }
  removeChild(child) {
    this.childNodes = this.childNodes.filter((c) => c !== child);
    child.parentNode = null;
    return child;
  }
  remove() { this.parentNode?.removeChild(this); }
  replaceChild(nextChild, oldChild) {
    const idx = this.childNodes.indexOf(oldChild);
    if (idx === -1) return this.appendChild(nextChild);
    nextChild.parentNode?.removeChild(nextChild);
    oldChild.parentNode = null;
    nextChild.parentNode = this;
    this.childNodes[idx] = nextChild;
    return oldChild;
  }
  insertBefore(nextChild, refChild) {
    const idx = refChild ? this.childNodes.indexOf(refChild) : -1;
    if (idx === -1) return this.appendChild(nextChild);
    nextChild.parentNode?.removeChild(nextChild);
    nextChild.parentNode = this;
    this.childNodes.splice(idx, 0, nextChild);
    return nextChild;
  }
  get firstChild() { return this.childNodes[0] || null; }
  get isConnected() { return this._connected !== false; }
  append(...items) {
    for (const item of items) {
      if (item === null || item === undefined || item === false) continue;
      this.appendChild(item instanceof FakeNode ? item : new FakeText(String(item)));
    }
  }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(""); }
  set textContent(value) {
    this.childNodes = [];
    if (value !== "") this.appendChild(new FakeText(String(value)));
  }
}

class FakeText extends FakeNode {
  constructor(text) { super(); this.text = text; }
  get textContent() { return this.text; }
  set textContent(value) { this.text = String(value); }
}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = tag.toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.classList = new FakeClassList(this);
    this.style = { setProperty: () => {} };
    this.listeners = new Map();
    this.value = "";
    this.disabled = false;
    this.hidden = false;
    this.scrolled = 0;
  }
  setAttribute(key, value) {
    if (key === "value") this.value = String(value);
    if (key === "disabled") this.disabled = Boolean(value);
    if (key === "class") this.classList.syncFromString(value);
    this.attrs[key] = String(value);
  }
  getAttribute(key) { return Object.hasOwn(this.attrs, key) ? this.attrs[key] : null; }
  set className(value) { this.classList.syncFromString(value); this.attrs.class = String(value); }
  get className() { return this.attrs.class || ""; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  async click() {
    if (this.disabled) return;
    const handlers = this.listeners.get("click") || [];
    if (typeof this.onclick === "function") await this.onclick({ currentTarget: this, target: this });
    for (const fn of handlers) await fn({ currentTarget: this, target: this });
  }
  focus() {}
  scrollIntoView() { this.scrolled += 1; }
  querySelector(selector) {
    const attrEq = /^\[([a-z0-9-]+)="([^"]+)"\]$/.exec(selector);
    if (attrEq) return findOne(this, (n) => n.getAttribute(attrEq[1]) === attrEq[2]);
    const attrOnly = /^\[([a-z0-9-]+)\]$/.exec(selector);
    if (attrOnly) return findOne(this, (n) => Object.hasOwn(n.attrs, attrOnly[1]));
    return null;
  }
}

function findAll(root, predicate, out = []) {
  if (root instanceof FakeElement && predicate(root)) out.push(root);
  for (const child of root.childNodes || []) findAll(child, predicate, out);
  return out;
}

function findOne(root, predicate) {
  return findAll(root, predicate)[0] || null;
}

function makeStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    clear: () => { map.clear(); },
  };
}

const storage = makeStorage();
const docEl = new FakeElement("html");
let copiedPrompts = [];
let createProjectCalls = [];
let setupStatusResp = null;

class FakeCustomEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.detail = init.detail;
  }
}

const context = vm.createContext({
  Node: FakeNode,
  CustomEvent: FakeCustomEvent,
  URL,
  URLSearchParams,
  localStorage: storage,
  location: { search: "", hash: "#/overview" },
  document: {
    documentElement: docEl,
    hidden: false,
    createElement: (tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
  },
  window: { dispatchEvent: () => {} },
  setTimeout: () => 0,
  clearTimeout: () => {},
  setInterval: () => 1,
  clearInterval: () => {},
  requestAnimationFrame: () => 0,
  console,
  __api: {
    setupStatus: async () => setupStatusResp,
    setupState: async () => ({ layers: { project: { state: "unset" } } }),
    agentRules: async () => ({ effective: null }),
    prompts: async () => ({ pins: null, user: [], project: [] }),
    promptsPost: async () => ({}),
    createProject: async (payload) => {
      createProjectCalls.push(payload);
      return {
        summary: { id: "prj_quick_1", name: payload.name, demo: false },
        project: { id: "prj_quick_1", name: payload.name, demo: false },
      };
    },
    createUnit: async () => ({}),
    bootstrap: async () => ({}),
  },
  __copyPrompt: async (buildText) => {
    const text = buildText("arka_test_token_99");
    copiedPrompts.push(text);
    return { copied: true, reused: false, tokenCached: true };
  },
});

const STUBS = {
  "i18n.js": `
    export const t = (key, vars = {}) => {
      let out = String(key);
      for (const [k, v] of Object.entries(vars || {})) out += ":" + k + "=" + v;
      return out;
    };
    export const getLang = () => "zh";
    export const setLang = () => "zh";
    export const ensureLang = async () => ({});
    export const hasChosenLang = () => true;
    export const locale = () => "zh-CN";
    export const typeLabel = (x) => x;
  `,
  "icons.js": "export const icon = (name) => { const el = document.createElement('span'); el.setAttribute('data-icon', name); return el; };",
  "components.js": "export function toast() {} export function openModal() { return { modal: document.createElement('div'), backdrop: document.createElement('div'), close: () => {} }; }",
  "api.js": "export const api = globalThis.__api; export const appUrl = (p) => 'http://ark-test:18891' + (p || '');",
  "dark-soft.js": "export const displayColor = (x) => x;",
  "graph-core.js": "export const TYPE_COLORS = {}; export const typeColor = () => '';",
  "dom.js": `
    export { h } from "./dom-core.js";
    export function clear(el) { el.childNodes = []; }
  `,
  "setup-review-model.js": `
    export const needsConfirm = () => false;
    export const needsReview = () => false;
    export const confirmPlan = () => ({ confirm: [] });
    export const isHostOnlyUserDraft = () => false;
  `,
  "views/setup-resources.js": "export const openSetupReview = () => {};",
  "views/agent-tokens.js": "export const copyOnboardingPrompt = (...args) => globalThis.__copyPrompt(...args); export const copyPromptWithToken = (...args) => globalThis.__copyPrompt(...args);",
  "views/agent-connect.js": "export const connectionStatus = () => ({ el: document.createElement('span'), refresh: () => {} });",
  "views/prompt-library.js": "export const openPromptLibrary = () => {};",
  "profile.js": "export const homeLayoutFor = () => ({}); export const saveHomeLayout = async () => ({});",
  "guidance-model.js": "export const guidanceKey = (u) => 'g:' + u; export const readGuidance = () => ({ status: 'new' });",
  "ui-mode.js": `
    let mode = "simple";
    export const getUiMode = () => mode;
    export const setUiMode = (m) => { mode = m; };
    export const isSimpleMode = () => mode === "simple";
  `,
};

const moduleCache = new Map();
function loadModule(relPath) {
  if (moduleCache.has(relPath)) return moduleCache.get(relPath);
  const promise = (async () => {
    const source = STUBS[relPath]
      ?? await readFile(new URL(`../../ark_studio/web/js/${relPath}`, import.meta.url), "utf8");
    const mod = new vm.SourceTextModule(source, { identifier: relPath, context });
    const dir = relPath.includes("/") ? relPath.slice(0, relPath.lastIndexOf("/") + 1) : "";
    await mod.link((spec) => {
      const resolved = new URL(spec, `file:///${dir}`).pathname.slice(1);
      return loadModule(resolved);
    });
    return mod;
  })();
  moduleCache.set(relPath, promise);
  return promise;
}

const wtMod = await loadModule("views/onboarding-walkthrough.js");
await wtMod.evaluate();
const flowMod = await loadModule("onboarding-flow-model.js");
await flowMod.evaluate();
const onboardingMod = await loadModule("views/onboarding.js");
await onboardingMod.evaluate();
const homeLayoutModelMod = await loadModule("home-layout-model.js");
await homeLayoutModelMod.evaluate();
const homeLayoutUiMod = await loadModule("home-layout-ui.js");
await homeLayoutUiMod.evaluate();

const { renderOnboardingWalkthrough, restartOnboardingWalkthrough } = wtMod.namespace;
const { readOnboardingRecord } = flowMod.namespace;
const { startPanel } = onboardingMod.namespace;
const { defaultHomeLayout, orderElements } = homeLayoutModelMod.namespace;
const { applyHomeLayout } = homeLayoutUiMod.namespace;

function resetEnv() {
  storage.clear();
  docEl.dataset = {};
  copiedPrompts = [];
  createProjectCalls = [];
  setupStatusResp = {
    mode: "server",
    ready: true,
    not_ready: [],
    checks: [
      { id: "agent_cli", ok: true, level: "required", label: "Agent CLI" },
      { id: "tool.git", ok: true, level: "optional", label: "git" },
      { id: "tool.node", ok: true, level: "optional", label: "node" },
      { id: "tool.ssh", ok: true, level: "optional", label: "ssh" },
      { id: "tool.rg", ok: true, level: "optional", label: "rg" },
      { id: "tool.ffmpeg", ok: true, level: "optional", label: "ffmpeg" },
      { id: "assistant_key", ok: false, level: "optional", state: "missing", label: "Assistant API key" },
    ],
  };
}

function stageOf(root) {
  return findOne(root, (n) => n.getAttribute("data-wt-stage") !== null)?.getAttribute("data-wt-stage") || null;
}

test("RG-300 #3 & #1: Choose Path gates Quick Start vs 4-step Full Setup; Step 1 puts Global Assistant inside prompt with no extra button", async () => {
  resetEnv();
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const ctx = {
    S: {
      session: { user: "alice" },
      project: demo,
      projects: [demo],
      _onboardingArkStatus: setupStatusResp,
    },
  };
  const root = renderOnboardingWalkthrough(ctx);

  // Fresh user after language lands on choose_mode with 2 clear options + demo link.
  assert.equal(stageOf(root), "choose_mode");
  const quickBtn = findOne(root, (n) => n.getAttribute("data-wt-choose-path") === "quick");
  const fullBtn = findOne(root, (n) => n.getAttribute("data-wt-choose-path") === "full");
  assert.ok(quickBtn, "choose_mode renders Quick Start option");
  assert.ok(fullBtn, "choose_mode renders Full Setup option");
  assert.ok(findOne(root, (n) => n.getAttribute("data-wt-try-demo") === "1"), "choose_mode keeps Try Demo button");

  // Back from choose_mode opens language step; Forward returns to choose_mode.
  await findOne(root, (n) => n.getAttribute("data-wt-back") === "language").click();
  assert.equal(stageOf(root), "language");
  await findOne(root, (n) => n.getAttribute("data-wt-next") !== null).click();
  assert.equal(stageOf(root), "choose_mode");

  // Clicking Full Setup enters 4-step Step 1 (ark_config).
  await findOne(root, (n) => n.getAttribute("data-wt-choose-path") === "full").click();
  assert.equal(stageOf(root), "ark_config");
  assert.equal(readOnboardingRecord(storage, "alice").onboardingPath, "full");

  // Point 1: NO extra Global Assistant API button/card, NO bottom quick-start bypass button.
  assert.equal(findOne(root, (n) => n.getAttribute("data-wt-assistant-card") !== null), null);
  assert.equal(findOne(root, (n) => n.getAttribute("data-wt-config-assistant") !== null), null);
  assert.equal(findOne(root, (n) => n.getAttribute("data-wt-quick-start") !== null), null);

  // assistant_key IS shown naturally in Step 1's checks list.
  const checkTexts = findAll(root, (n) => n.className.includes("onboard-wt-check-label")).map((n) => n.textContent);
  assert.ok(checkTexts.some((txt) => /assistant_key|assistant/i.test(txt)), `assistant_key should appear in checks: ${JSON.stringify(checkTexts)}`);

  // Copying Step 1's prompt includes Global Assistant API instructions.
  await findOne(root, (n) => n.getAttribute("data-wt-copy") === "ark-config").click();
  assert.equal(copiedPrompts.length, 1);
  assert.match(copiedPrompts[0], /assistant_key/);
  assert.match(copiedPrompts[0], /设置 › 服务端 › 全局助手/);
  assert.match(copiedPrompts[0], /GET \/api\/server\/settings/);

  // Clicking Back from Step 1 returns cleanly to choose_mode.
  await findOne(root, (n) => n.getAttribute("data-wt-back") === "choose_mode").click();
  assert.equal(stageOf(root), "choose_mode");
});

test("RG-300 #3: Quick-Start creates project, copies quick-start prompt, and enters Home with unified spotlight tour (startTour: true)", async () => {
  resetEnv();
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const unlocked = [];
  let topbarCalls = 0;
  let bootstrapCalls = 0;
  const ctx = {
    S: {
      session: { user: "bob" },
      project: demo,
      projects: [demo],
      _onboardingArkStatus: setupStatusResp,
    },
    applyBootstrap: (data) => {
      bootstrapCalls += 1;
      if (data?.project) ctx.S.project = data.project;
    },
    renderTopbar: () => { topbarCalls += 1; },
  };

  const root = renderOnboardingWalkthrough(ctx, { onUnlock: (info) => unlocked.push(info) });
  assert.equal(stageOf(root), "choose_mode");
  await findOne(root, (n) => n.getAttribute("data-wt-choose-path") === "quick").click();
  assert.equal(stageOf(root), "quick_start");
  assert.equal(readOnboardingRecord(storage, "bob").onboardingPath, "quick");

  // Copy & Enter buttons are disabled until a project exists.
  assert.equal(findOne(root, (n) => n.getAttribute("data-wt-qs-copy") === "1").disabled, true);
  assert.equal(findOne(root, (n) => n.getAttribute("data-wt-qs-enter") === "1").disabled, true);

  // Create blank project.
  const nameInput = findOne(root, (n) => n.getAttribute("data-wt-qs-name") === "1");
  nameInput.value = "Quick Lab";
  await findOne(root, (n) => n.getAttribute("data-wt-qs-create") === "1").click();

  assert.equal(createProjectCalls.length, 1);
  assert.deepEqual({ ...createProjectCalls[0] }, { name: "Quick Lab", description: "", template: "blank" });
  assert.equal(bootstrapCalls, 1);
  assert.equal(topbarCalls, 1);
  assert.equal(readOnboardingRecord(storage, "bob").projectPickedId, "prj_quick_1");
  assert.ok(findOne(root, (n) => n.getAttribute("data-wt-qs-project-ready") === "1"));

  // Back even after creating a project returns cleanly to choose_mode, and re-entering quick keeps project ready.
  await findOne(root, (n) => n.getAttribute("data-wt-qs-back") === "1").click();
  assert.equal(stageOf(root), "choose_mode");
  await findOne(root, (n) => n.getAttribute("data-wt-choose-path") === "quick").click();
  assert.equal(stageOf(root), "quick_start");

  // Copy Quick-Start Prompt embeds token + project ID.
  const copyBtn = findOne(root, (n) => n.getAttribute("data-wt-qs-copy") === "1");
  assert.equal(copyBtn.disabled, false);
  await copyBtn.click();
  assert.equal(copiedPrompts.length, 1);
  assert.match(copiedPrompts[0], /arka_test_token_99/);
  assert.match(copiedPrompts[0], /X-ARK-Project: prj_quick_1/);
  assert.match(copiedPrompts[0], /GET http:\/\/ark-test:18891\/api\/agent\/v1\/whoami/);

  // Enter project home finishes onboarding with startTour: true (unified spotlight tour!).
  const enterBtn = findOne(root, (n) => n.getAttribute("data-wt-qs-enter") === "1");
  assert.equal(enterBtn.disabled, false);
  await enterBtn.click();
  assert.equal(unlocked.length, 1);
  assert.deepEqual({ ...unlocked[0] }, { startTour: true });
  assert.ok(readOnboardingRecord(storage, "bob").completedAt);
  assert.equal(readOnboardingRecord(storage, "bob").tourPending, true);

  // Restarting onboarding resets onboardingPath to "choose" so choose_mode shows again.
  restartOnboardingWalkthrough(ctx);
  assert.equal(readOnboardingRecord(storage, "bob").onboardingPath, "choose");
  assert.equal(readOnboardingRecord(storage, "bob").forceShow, true);
});

test("RG-300 #2: startPanel carries dataset.homeBlock='starter', survives Simple Mode orderElements, and toggles cleanly after applyHomeLayout", () => {
  resetEnv();
  const toggleStates = [];
  const ctx = {
    S: {
      session: { user: "alice" },
      project: { id: "prj_simple_1", name: "Simple Proj", demo: false },
    },
  };
  const starter = startPanel(ctx, {
    externalToggle: true,
    simpleMode: true,
    onToggle: (collapsed) => toggleStates.push(collapsed),
  });
  assert.equal(starter.dataset.homeBlock, "starter", "startPanel must set dataset.homeBlock='starter'");

  const layout = defaultHomeLayout();
  const checklist = new FakeElement("section");
  checklist.dataset.homeBlock = "checklist";
  const ordered = orderElements([starter, checklist], layout, "page");
  assert.equal(ordered.length, 2, "orderElements must keep starter in Simple Mode");
  assert.equal(ordered[0], starter);
  assert.equal(ordered[1], checklist);

  // Mount inside a Simple Mode page alongside a hidden pulse block and run applyHomeLayout.
  const page = new FakeElement("div");
  page.dataset.homeContainer = "page";
  const pulse = new FakeElement("section");
  pulse.dataset.homeBlock = "pulse";
  pulse.hidden = true;
  page.append(pulse, ...ordered);

  // Initial state: starter expanded (hidden=false), pulse hidden (hidden=true).
  applyHomeLayout(page, layout, "simple");
  assert.equal(starter.hidden, false);
  assert.equal(starter.classList.contains("collapsed"), false);
  assert.equal(pulse.hidden, true, "applyHomeLayout in simple mode must not clobber hidden pulse drawer");

  // Click Hero Starter toggle -> collapses and hides starter; re-applying layout keeps it hidden.
  starter.toggleStarter();
  assert.equal(starter.hidden, true);
  assert.equal(starter.classList.contains("collapsed"), true);
  assert.deepEqual(toggleStates, [true]);
  applyHomeLayout(page, layout, "simple");
  assert.equal(starter.hidden, true, "applyHomeLayout must respect collapsed starter state");

  // Click Hero Starter toggle again -> opens starter and scrolls it into view.
  starter.toggleStarter();
  assert.equal(starter.hidden, false);
  assert.equal(starter.classList.contains("collapsed"), false);
  assert.equal(starter.scrolled, 1);
  assert.deepEqual(toggleStates, [true, false]);
});
