// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/onboarding_walkthrough_existing_project.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

class FakeNode {
  constructor() {
    this.childNodes = [];
    this.parentNode = null;
  }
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
    this.style = { setProperty: () => {} };
    this.listeners = new Map();
    this.value = "";
    this.disabled = false;
  }
  setAttribute(key, value) { this.attrs[key] = String(value); }
  getAttribute(key) { return Object.hasOwn(this.attrs, key) ? this.attrs[key] : null; }
  set className(value) { this.attrs.class = String(value); }
  get className() { return this.attrs.class || ""; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  async click() {
    const handlers = this.listeners.get("click") || [];
    if (typeof this.onclick === "function") await this.onclick({ currentTarget: this, target: this });
    for (const fn of handlers) await fn({ currentTarget: this, target: this });
  }
  focus() {}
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

function deferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

const storage = makeStorage();
const docEl = new FakeElement("html");
let loadSetupHandler = async () => ({ layers: { project: { state: "unset" } } });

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
  window: {
    dispatchEvent: () => {},
  },
  setTimeout: () => 0,
  clearTimeout: () => {},
  setInterval: () => 1,
  clearInterval: () => {},
  requestAnimationFrame: () => 0,
  console,
  __callLoadSetupState: () => loadSetupHandler(),
});

const STUBS = {
  "i18n.js": `
    export const t = (key) => key;
    export const getLang = () => "zh";
    export const setLang = () => "zh";
    export const ensureLang = async () => ({});
    export const hasChosenLang = () => true;
    export const locale = () => "zh-CN";
    export const typeLabel = (x) => x;
  `,
  "icons.js": "export const icon = (name) => { const el = document.createElement('span'); el.setAttribute('data-icon', name); return el; };",
  "components.js": "export function toast() {}",
  "api.js": "export const api = { setupStatus: async () => null, createProject: async () => ({}), createUnit: async () => ({}), bootstrap: async () => ({}) };",
  "dark-soft.js": "export const displayColor = (x) => x;",
  "graph-core.js": "export const TYPE_COLORS = {}; export const typeColor = () => '';",
  "dom.js": `
    export { h } from "./dom-core.js";
    export function clear(el) { el.childNodes = []; }
  `,
  "starter-prompts.js": "export const BUILTIN_PROMPTS = [{ id: 'setup' }, { id: 'team' }]; export const arkConfigEntry = () => ({ id: 'ark_config' });",
  "setup-health-model.js": `
    export const offerArkConfig = (st) => Boolean(st && st.ready === false);
    export const orderedRows = () => [];
  `,
  "setup-review-model.js": `
    export const needsConfirm = () => false;
    export const isHostOnlyUserDraft = () => false;
  `,
  "views/setup-resources.js": "export const openSetupReview = () => {};",
  "views/agent-tokens.js": "export const copyOnboardingPrompt = async () => ({ copied: false });",
  "views/onboarding.js": `
    export const entryPromptText = () => '';
    export const loadSetupState = () => globalThis.__callLoadSetupState();
    export const loadComposedRules = () => {};
  `,
  "session-context-model.js": "export const newArkSessionId = () => 's_test';",
  "guidance-model.js": "export const guidanceKey = (u) => 'g:' + u; export const readGuidance = () => ({ status: 'new' });",
  "ui-mode.js": `
    let mode = "simple";
    export const getUiMode = () => mode;
    export const setUiMode = (m) => { mode = m; };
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
const modelMod = await loadModule("onboarding-flow-model.js");
await modelMod.evaluate();

const { renderOnboardingWalkthrough } = wtMod.namespace;
const { readOnboardingRecord, saveOnboardingRecord } = modelMod.namespace;

function resetEnv({ chooseFull = true } = {}) {
  storage.clear();
  docEl.dataset = {};
  if (chooseFull) saveOnboardingRecord(storage, "freshuser", { onboardingPath: "full" });
  loadSetupHandler = async () => ({ layers: { project: { state: "unset" } } });
}

function freshProfile(id = "u_fresh") {
  return { id, username: "freshuser", created_at: new Date().toISOString(), prefs: {} };
}

function currentStage(root) {
  const card = findOne(root, (n) => n.getAttribute("data-wt-stage") !== null);
  return card ? card.getAttribute("data-wt-stage") : null;
}

test("Case 1: same === true fresh account clicking existing project saves projectPickedId, loads setup state, and advances to Step 3", async () => {
  resetEnv();
  const proj = { id: "prj_existing", demo: false, name: "Existing Lab" };
  let loadCalls = 0;
  loadSetupHandler = async () => {
    loadCalls += 1;
    return { layers: { project: { state: "unset" } } };
  };
  const switchCalls = [];
  let topbarCalls = 0;
  const ctx = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: proj,
      projects: [proj],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    // Mirrors app.js switchProject when same === true: does NOT re-render route.
    switchProject: async (p, opts) => {
      switchCalls.push({ id: p?.id, opts });
    },
    renderTopbar: () => { topbarCalls += 1; },
  };

  const root = renderOnboardingWalkthrough(ctx);
  assert.equal(currentStage(root), "create_project", "fresh account with unpicked active project should start on Step 2");

  const chip = findOne(root, (n) => n.getAttribute("data-wt-switch-project") === "prj_existing");
  assert.ok(chip, "existing project chip must render on Step 2");

  await chip.click();

  assert.equal(readOnboardingRecord(storage, "freshuser").projectPickedId, "prj_existing");
  assert.equal(switchCalls.length, 1);
  assert.equal(switchCalls[0].id, "prj_existing");
  assert.deepEqual({ ...switchCalls[0].opts }, { targetHash: "#/overview" });
  assert.equal(topbarCalls, 1);
  assert.equal(loadCalls, 1, "must fetch setup state for the picked project");
  assert.equal(currentStage(root), "setup_project", "DOM must advance to Step 3 (setup_project)");
});

test("Case 2: same === true fresh account with already-confirmed project setup advances directly to Step 4", async () => {
  resetEnv();
  const proj = { id: "prj_confirmed", demo: false, name: "Confirmed Lab" };
  let loadCalls = 0;
  loadSetupHandler = async () => {
    loadCalls += 1;
    return { layers: { project: { state: "confirmed" } } };
  };
  const ctx = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: proj,
      projects: [proj],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    switchProject: async () => {},
    renderTopbar: () => {},
  };

  const root = renderOnboardingWalkthrough(ctx);
  assert.equal(currentStage(root), "create_project");

  const chip = findOne(root, (n) => n.getAttribute("data-wt-switch-project") === "prj_confirmed");
  assert.ok(chip);
  await chip.click();

  assert.equal(readOnboardingRecord(storage, "freshuser").projectPickedId, "prj_confirmed");
  assert.equal(loadCalls, 1);
  assert.equal(currentStage(root), "start_team", "confirmed setup state must advance DOM directly to Step 4 (start_team)");
});

test("Case 3: revisiting Step 2 via back button while same === true returns to Step 3 on existing project chip click", async () => {
  resetEnv();
  const proj = { id: "prj_back", demo: false, name: "Back Nav Lab" };
  saveOnboardingRecord(storage, "freshuser", { projectPickedId: "prj_back" });
  let loadCalls = 0;
  loadSetupHandler = async () => {
    loadCalls += 1;
    return { layers: { project: { state: "unset" } } };
  };
  const ctx = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: proj,
      projects: [proj],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    switchProject: async () => {},
    renderTopbar: () => {},
  };

  const root = renderOnboardingWalkthrough(ctx);
  assert.equal(currentStage(root), "setup_project", "should start on Step 3 when projectPickedId matches active project");

  const backBtn = findOne(root, (n) => n.getAttribute("data-wt-back") === "create_project");
  assert.ok(backBtn, "Step 3 must have a back button to create_project");
  await backBtn.click();
  assert.equal(currentStage(root), "create_project", "back button must revisit Step 2");

  const chip = findOne(root, (n) => n.getAttribute("data-wt-switch-project") === "prj_back");
  assert.ok(chip);
  await chip.click();

  assert.equal(loadCalls, 1);
  assert.equal(currentStage(root), "setup_project", "clicking existing project chip from revisited Step 2 must return to Step 3");
});

test("Case 4: cross-project switch passes targetHash '#/overview' and deduplicates loadSetupState triggered by __refreshWalkthrough", async () => {
  resetEnv();
  const projA = { id: "prj_a", demo: false, name: "Project A" };
  const projB = { id: "prj_b", demo: false, name: "Project B" };

  // 4a: __refreshWalkthrough starts an in-flight loadSetupState before switchProject resolves.
  const pendingSetup = deferred();
  let loadCalls = 0;
  loadSetupHandler = () => {
    loadCalls += 1;
    return pendingSetup.promise;
  };
  const switchCalls = [];
  let root = null;
  const ctx = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: projA,
      projects: [projA, projB],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    switchProject: async (p, opts) => {
      switchCalls.push({ id: p?.id, opts });
      ctx.S.project = p;
      // Mirrors overview.js:80 refreshing the existing walkthrough during applyBootstrap.
      root.__refreshWalkthrough({ relocalize: true });
    },
    renderTopbar: () => {},
  };

  root = renderOnboardingWalkthrough(ctx);
  assert.equal(currentStage(root), "create_project");

  const chipB = findOne(root, (n) => n.getAttribute("data-wt-switch-project") === "prj_b");
  assert.ok(chipB);

  const clickPromise = chipB.click();
  await new Promise((r) => setImmediate(r));
  assert.equal(switchCalls.length, 1);
  assert.deepEqual({ ...switchCalls[0].opts }, { targetHash: "#/overview" });
  assert.equal(loadCalls, 1, "in-flight loadSetupState from __refreshWalkthrough must not be double-fetched");
  assert.equal(currentStage(root), "setup_project", "__refreshWalkthrough should render Step 3 immediately");

  pendingSetup.resolve({ layers: { project: { state: "confirmed" } } });
  await clickPromise;
  assert.equal(loadCalls, 1, "loadSetupState must still be called exactly once after resolution");
  assert.equal(currentStage(root), "start_team", "resolved confirmed setup state should advance to Step 4");

  // 4b: __refreshWalkthrough already finished loading setup state before switchProject returns -> still 1 call.
  resetEnv();
  loadCalls = 0;
  loadSetupHandler = async () => {
    loadCalls += 1;
    return { layers: { project: { state: "unset" } } };
  };
  let root2 = null;
  const ctx2 = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: projA,
      projects: [projA, projB],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    switchProject: async (p) => {
      ctx2.S.project = p;
      root2.__refreshWalkthrough({ relocalize: true });
      // Allow the setup fetch triggered by __refreshWalkthrough to settle before switchProject resolves.
      await Promise.resolve();
      await Promise.resolve();
    },
    renderTopbar: () => {},
  };

  root2 = renderOnboardingWalkthrough(ctx2);
  const chipB2 = findOne(root2, (n) => n.getAttribute("data-wt-switch-project") === "prj_b");
  await chipB2.click();
  assert.equal(loadCalls, 1, "must not re-fetch when __refreshWalkthrough already populated _onboardingSetupState");
  assert.equal(currentStage(root2), "setup_project");
});

test("stale setup fetch from an earlier project does not overwrite active project state or re-render", async () => {
  resetEnv();
  const projA = { id: "prj_a", demo: false, name: "Project A" };
  const projB = { id: "prj_b", demo: false, name: "Project B" };
  const setupA = deferred();
  const setupB = deferred();
  let calls = 0;
  loadSetupHandler = () => {
    calls += 1;
    return calls === 1 ? setupA.promise : setupB.promise;
  };
  const ctx = {
    S: {
      session: { user: "freshuser" },
      profile: freshProfile(),
      project: projA,
      projects: [projA, projB],
      _onboardingArkStatus: null,
      _onboardingSetupState: undefined,
    },
    switchProject: async (p) => {
      ctx.S.project = p;
    },
    renderTopbar: () => {},
  };

  // Mount starts setup fetch #1 for projA.
  const root = renderOnboardingWalkthrough(ctx);
  assert.equal(calls, 1);
  assert.equal(currentStage(root), "create_project");

  // User clicks projB before projA's setup fetch resolves.
  const chipB = findOne(root, (n) => n.getAttribute("data-wt-switch-project") === "prj_b");
  const clickPromise = chipB.click();
  await new Promise((r) => setImmediate(r));
  assert.equal(calls, 2);

  // Stale projA response resolves as confirmed; must be ignored because active project is projB.
  setupA.resolve({ layers: { project: { state: "confirmed" } } });
  await new Promise((r) => setImmediate(r));
  assert.equal(ctx.S._onboardingSetupState, undefined, "stale projA response must not overwrite projB setup state");

  // projB response resolves as unset -> Step 3 (not Step 4 from stale projA).
  setupB.resolve({ layers: { project: { state: "unset" } } });
  await clickPromise;
  assert.deepEqual(ctx.S._onboardingSetupState, { layers: { project: { state: "unset" } } });
  assert.equal(currentStage(root), "setup_project");
});
