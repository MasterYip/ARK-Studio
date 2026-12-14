// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/demo_preview_guard.test.mjs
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
  get isConnected() { return true; }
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
    const m = /^\[([a-z0-9-]+)\]$/.exec(selector);
    if (m) return findOne(this, (n) => Object.hasOwn(n.attrs, m[1]));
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
const dispatchedEvents = [];
const toastCalls = [];
const docEl = new FakeElement("html");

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
  location: { search: "", hash: "" },
  document: {
    documentElement: docEl,
    hidden: false,
    createElement: (tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
  },
  window: {
    dispatchEvent: (ev) => { dispatchedEvents.push(ev); },
  },
  setTimeout: () => 0,
  clearTimeout: () => {},
  setInterval: () => 1,
  clearInterval: () => {},
  requestAnimationFrame: () => 0,
  console,
  __toastCalls: toastCalls,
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
  "components.js": `
    export function toast(message, kind = "", opts = {}) {
      globalThis.__toastCalls.push({ message, kind, opts });
    }
  `,
  "api.js": "export const api = { setupStatus: async () => null, createProject: async () => ({}), createUnit: async () => ({}), bootstrap: async () => ({}) };",
  "dark-soft.js": "export const displayColor = (x) => x;",
  "graph-core.js": "export const TYPE_COLORS = {}; export const typeColor = () => '';",
  "dom.js": `
    export { h } from "./dom-core.js";
    export function clear(el) { el.childNodes = []; }
  `,
  "starter-prompts.js": "export const BUILTIN_PROMPTS = []; export const arkConfigEntry = () => ({ id: 'ark_config' });",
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
  "views/onboarding.js": "export const entryPromptText = () => ''; export const loadSetupState = async () => null; export const loadComposedRules = () => {};",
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

const guardMod = await loadModule("demo-preview-guard.js");
await guardMod.evaluate();
const wtMod = await loadModule("views/onboarding-walkthrough.js");
await wtMod.evaluate();
const modelMod = await loadModule("onboarding-flow-model.js");
await modelMod.evaluate();

const {
  demoPreviewBanner,
  demoPreviewTopbarPill,
  blockDemoPreviewAction,
  isDemoPreviewActive,
  guardDemoPreview,
} = guardMod.namespace;

const {
  renderOnboardingWalkthrough,
  returnToOnboardingWalkthrough,
  setDemoPreviewAttr,
  setOnboardingLockAttr,
} = wtMod.namespace;

const {
  enterDemoPreviewPatch,
  readOnboardingRecord,
  saveOnboardingRecord,
} = modelMod.namespace;

function resetEnv() {
  storage.clear();
  dispatchedEvents.length = 0;
  toastCalls.length = 0;
  docEl.dataset = {};
}

test("demoPreviewBanner renders non-dismissible sticky banner and invokes return callback", async () => {
  resetEnv();
  let returned = 0;
  const ctx = { S: { session: { user: "alice" } } };
  const el = demoPreviewBanner(ctx, { onReturn: () => { returned += 1; } });

  assert.equal(el.tagName, "SECTION");
  assert.ok(el.className.includes("demo-preview-banner"));
  assert.equal(el.getAttribute("data-demo-preview-banner"), "1");

  const cta = findOne(el, (n) => n.getAttribute("data-demo-return-onboarding") === "1");
  assert.ok(cta, "banner must contain data-demo-return-onboarding CTA button");
  assert.equal(cta.tagName, "BUTTON");

  // Non-dismissible: no close button inside banner.
  const closeBtn = findOne(el, (n) => n.getAttribute("data-icon") === "x" || n.className.includes("close"));
  assert.equal(closeBtn, null);

  await cta.click();
  assert.equal(returned, 1);
});

test("demoPreviewTopbarPill renders compact pill and triggers return handler", async () => {
  resetEnv();
  let returned = 0;
  const ctx = { S: { session: { user: "alice" } } };
  const pill = demoPreviewTopbarPill(ctx, { onReturn: () => { returned += 1; } });

  assert.equal(pill.tagName, "BUTTON");
  assert.ok(pill.className.includes("demo-preview-top-pill"));
  assert.equal(pill.getAttribute("data-demo-return-topbar"), "1");

  await pill.click();
  assert.equal(returned, 1);
});

test("blockDemoPreviewAction emits polite info toast with one-click return action that restores onboarding", () => {
  resetEnv();
  saveOnboardingRecord(storage, "alice", enterDemoPreviewPatch("create_project"));
  setDemoPreviewAttr(true);
  setOnboardingLockAttr(false);

  const calls = [];
  const ctx = {
    S: { session: { user: "alice" }, tab: "map" },
    navigateWorkspace: (ws) => calls.push(["nav", ws]),
    renderTopbar: () => calls.push(["topbar"]),
    renderRoute: () => calls.push(["route"]),
  };

  const allowed = blockDemoPreviewAction(ctx);
  assert.equal(allowed, false);
  assert.equal(toastCalls.length, 1);
  assert.equal(toastCalls[0].message, "onboard.demo_preview.blocked_toast");
  assert.equal(toastCalls[0].kind, "info");
  assert.equal(toastCalls[0].opts.action.label, "onboard.demo_preview.topbar_pill");
  assert.equal(typeof toastCalls[0].opts.action.onClick, "function");

  // Triggering the toast action restores onboarding lock cleanly.
  toastCalls[0].opts.action.onClick();
  const rec = readOnboardingRecord(storage, "alice");
  assert.equal(rec.demoPreview, false);
  assert.equal(rec.demoPreviewSince, null);
  assert.equal(rec.forceShow, true);
  assert.equal(rec.completedAt ?? null, null);
  assert.equal(docEl.dataset.onboardingLock, "1");
  assert.equal(docEl.dataset.onboardingDemoPreview, undefined);
  assert.deepEqual(calls, [["nav", "home"], ["topbar"], ["route"]]);
});

test("setDemoPreviewAttr toggles html[data-onboarding-demo-preview] and dispatches ark:demo-preview-change", () => {
  resetEnv();
  setDemoPreviewAttr(true);
  assert.equal(docEl.dataset.onboardingDemoPreview, "1");
  assert.equal(dispatchedEvents.length, 1);
  assert.equal(dispatchedEvents[0].type, "ark:demo-preview-change");
  assert.deepEqual({ ...dispatchedEvents[0].detail }, { active: true });

  // Idempotent when unchanged.
  setDemoPreviewAttr(true);
  assert.equal(dispatchedEvents.length, 1);

  setDemoPreviewAttr(false);
  assert.equal(docEl.dataset.onboardingDemoPreview, undefined);
  assert.equal(dispatchedEvents.length, 2);
  assert.deepEqual({ ...dispatchedEvents[1].detail }, { active: false });
});

test("guardDemoPreview blocks disallowed routes/actions only while demo preview is active", () => {
  resetEnv();
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const ctx = {
    S: {
      session: { user: "alice" },
      project: demo,
      projects: [demo],
      _onboardingArkStatus: null,
    },
  };

  // Not in demo preview yet -> guard returns true (Phase 1 lock handles normal walkthrough).
  assert.equal(isDemoPreviewActive(ctx), false);
  assert.equal(guardDemoPreview(ctx, { workspace: "settings" }), true);
  assert.equal(toastCalls.length, 0);

  // Enter demo preview -> allowed routes pass, blocked routes toast and return false.
  saveOnboardingRecord(storage, "alice", enterDemoPreviewPatch("create_project"));
  assert.equal(isDemoPreviewActive(ctx), true);
  assert.equal(guardDemoPreview(ctx, { workspace: "home", tab: "overview", action: "read" }), true);
  assert.equal(toastCalls.length, 0);

  assert.equal(guardDemoPreview(ctx, { workspace: "settings" }), false);
  assert.equal(toastCalls.length, 1);
  assert.equal(guardDemoPreview(ctx, { action: "ui_mode" }), false);
  assert.equal(toastCalls.length, 2);
});

test("walkthrough renders Try Demo button on Steps 1-3 when demo project exists, hides it otherwise, and enters preview without completing onboarding", async () => {
  const demoProj = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const freshProj = { id: "prj_new", demo: false, name: "My Project" };

  // Step 1 (ark_config): button shown when demo exists.
  resetEnv();
  let switchedTo = null;
  let topbarCalls = 0;
  const ctx1 = {
    S: {
      session: { user: "u1" },
      project: freshProj,
      projects: [freshProj, demoProj],
      _onboardingArkStatus: { mode: "local", ready: false, checks: [] },
    },
    switchProject: async (p) => { switchedTo = p; },
    renderTopbar: () => { topbarCalls += 1; },
  };
  const root1 = renderOnboardingWalkthrough(ctx1);
  const btn1 = findOne(root1, (n) => n.getAttribute("data-wt-try-demo") === "1");
  assert.ok(btn1, "Step 1 must show Try Demo button when demo project exists");

  await btn1.click();
  const rec1 = readOnboardingRecord(storage, "u1");
  assert.equal(rec1.demoPreview, true);
  assert.equal(rec1.demoReturnStep, "ark_config");
  assert.equal(rec1.completedAt ?? null, null);
  assert.equal(docEl.dataset.onboardingLock, undefined);
  assert.equal(docEl.dataset.onboardingDemoPreview, "1");
  assert.equal(switchedTo?.id, "ark-demo");
  assert.ok(topbarCalls >= 1);

  // Step 2 (create_project) already on demo project -> invokes onUnlock({ startTour: false, demoPreview: true }).
  resetEnv();
  let unlockPayload = null;
  let switchCalled = false;
  const ctx2 = {
    S: {
      session: { user: "u2" },
      project: demoProj,
      projects: [demoProj],
      _onboardingArkStatus: null,
    },
    switchProject: async () => { switchCalled = true; },
    renderTopbar: () => {},
  };
  const root2 = renderOnboardingWalkthrough(ctx2, { onUnlock: (p) => { unlockPayload = p; } });
  const btn2 = findOne(root2, (n) => n.getAttribute("data-wt-try-demo") === "1");
  assert.ok(btn2, "Step 2 must show Try Demo button when demo project exists");

  await btn2.click();
  assert.equal(switchCalled, false);
  assert.deepEqual({ ...unlockPayload }, { startTour: false, demoPreview: true });
  assert.equal(readOnboardingRecord(storage, "u2").completedAt ?? null, null);

  // Step 3 (setup_project): button shown when demo exists.
  resetEnv();
  const ctx3 = {
    S: {
      session: { user: "u3" },
      project: freshProj,
      projects: [freshProj, demoProj],
      _onboardingArkStatus: null,
      _onboardingSetupState: { layers: { project: { state: "unset" } } },
    },
    switchProject: async () => {},
    renderTopbar: () => {},
  };
  const root3 = renderOnboardingWalkthrough(ctx3);
  assert.ok(findOne(root3, (n) => n.getAttribute("data-wt-try-demo") === "1"), "Step 3 must show Try Demo button");

  // No demo project in S.projects -> button must NOT render.
  resetEnv();
  const ctxNoDemo = {
    S: {
      session: { user: "u4" },
      project: null,
      projects: [],
      _onboardingArkStatus: null,
    },
  };
  const rootNoDemo = renderOnboardingWalkthrough(ctxNoDemo);
  assert.equal(findOne(rootNoDemo, (n) => n.getAttribute("data-wt-try-demo") === "1"), null);
});

test("returnToOnboardingWalkthrough works when already on home (calls refresh fallback)", () => {
  resetEnv();
  saveOnboardingRecord(storage, "alice", enterDemoPreviewPatch("create_project"));
  const calls = [];
  const ctx = {
    S: { session: { user: "alice" }, tab: "overview" },
    navigateWorkspace: (ws) => calls.push(["nav", ws]),
    renderTopbar: () => calls.push(["topbar"]),
    refresh: () => calls.push(["refresh"]),
  };

  returnToOnboardingWalkthrough(ctx);
  assert.deepEqual(calls, [["nav", "home"], ["topbar"], ["refresh"]]);
  assert.equal(readOnboardingRecord(storage, "alice").demoPreview, false);
  assert.equal(readOnboardingRecord(storage, "alice").forceShow, true);
  assert.equal(docEl.dataset.onboardingLock, "1");
});

test("demo-preview.css includes license header, required guard selectors, and obeys CSS hygiene", async () => {
  const css = await readFile(new URL("../../ark_studio/web/css/demo-preview.css", import.meta.url), "utf8");
  assert.match(css, /Copyright \(c\) 2026 Raymon Yip/);
  assert.match(css, /SPDX-License-Identifier: AGPL-3\.0-only/);

  const stripped = css.replace(/\/\*[\s\S]*?\*\//g, "");
  assert.doesNotMatch(stripped, /backdrop-filter\s*:\s*[^;}]*blur/i, "no backdrop-filter blur allowed");
  assert.doesNotMatch(stripped, /font-size\s*:\s*[\d.]+(?:px|rem)/i, "use typography tokens for font-size");

  for (const sel of [
    ".demo-preview-banner",
    ".demo-preview-top-pill",
    'html[data-onboarding-demo-preview="1"] .settings-top-btn',
    'html[data-onboarding-demo-preview="1"] .wb-foot-btn[data-workspace="settings"]',
    'html[data-onboarding-demo-preview="1"] [data-workspace="settings"]',
    'html[data-onboarding-demo-preview="1"] [data-workspace="assistant"]',
    'html[data-onboarding-demo-preview="1"] .assistant-top-btn',
    'html[data-onboarding-demo-preview="1"] .hero-secondary[data-telemetry-variant="idea"]',
    'html[data-onboarding-demo-preview="1"] [data-launch-agent]',
  ]) {
    assert.ok(css.includes(sel), `missing selector in demo-preview.css: ${sel}`);
  }
});

test("guardDemoPreview blocks project_switch, create_unit, import, assistant, export, and ui_mode during Demo preview", () => {
  resetEnv();
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const ctx = {
    S: {
      session: { user: "alice" },
      project: demo,
      projects: [demo],
      _onboardingArkStatus: null,
    },
  };
  saveOnboardingRecord(storage, "alice", enterDemoPreviewPatch("create_project"));
  assert.equal(isDemoPreviewActive(ctx), true);

  for (const check of [
    { action: "project_switch" },
    { action: "create_unit" },
    { action: "import" },
    { workspace: "assistant", action: "assistant" },
    { action: "export" },
    { action: "ui_mode" },
  ]) {
    const before = toastCalls.length;
    assert.equal(guardDemoPreview(ctx, check), false, `expected blocked: ${JSON.stringify(check)}`);
    assert.equal(toastCalls.length, before + 1);
  }
});

test("app.js wires Demo preview and onboarding-lock guards across desktop brand menu, mobile menu, and Command Palette", async () => {
  const appJs = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");

  // Desktop brand logo opens project menu via openAppMenu({ trigger }) without projects: true;
  // openAppMenu must guard both projects and !isMobileViewport().
  assert.match(
    appJs,
    /function openAppMenu\([\s\S]*?if \(\(projects \|\| !isMobileViewport\(\)\) && !guardDemoPreview\(ctx, \{ action: "project_switch" \}\)\) return;/,
  );

  // Mobile menu sheet routes New Node through ctx.openCreate({}) and gates openProjectModal(ctx).
  const mobileBlock = appJs.slice(appJs.indexOf("function mobileMenuSheet"), appJs.indexOf("function mobileMenuSheet") + 2200);
  assert.match(mobileBlock, /ctx\.openCreate\(\{\}\)/);
  assert.match(mobileBlock, /guardDemoPreview\(ctx, \{ action: "project_switch" \}\)\) openProjectModal\(ctx\)/);
  assert.doesNotMatch(mobileBlock, /openCreateUnit\(ctx/);

  // Command Palette gates new, import, assistant, ui-mode (demo preview + onboarding lock), and export.
  const paletteStart = appJs.indexOf("function openPalette()");
  const paletteEnd = appJs.indexOf("let items = commands.map", paletteStart);
  const paletteBlock = appJs.slice(paletteStart, paletteEnd);
  assert.match(paletteBlock, /id:\s*"new"[\s\S]*?run:\s*\(\)\s*=>\s*ctx\.openCreate\(\{\}\)/);
  assert.match(paletteBlock, /id:\s*"import"[\s\S]*?guardDemoPreview\(ctx, \{ action: "import" \}\)\) openImportModal\(ctx\)/);
  assert.match(paletteBlock, /id:\s*"assistant"[\s\S]*?guardDemoPreview\(ctx, \{ workspace: "assistant", action: "assistant" \}\)\) openAssistant\(ctx\)/);
  assert.match(paletteBlock, /id:\s*"export"[\s\S]*?guardDemoPreview\(ctx, \{ action: "export" \}\)\) openExport\(\)/);
  assert.match(
    paletteBlock,
    /id:\s*"ui-mode"[\s\S]*?if \(!guardDemoPreview\(ctx, \{ action: "ui_mode" \}\)\) return;[\s\S]*?document\.documentElement\?\.dataset\?\.onboardingLock === "1"[\s\S]*?toast\(/,
  );
});

test("onboarding-walkthrough preserves right showcase iframe across left-side interactions and cleans up only on exit (T-0655)", async () => {
  resetEnv();
  const demoProj = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const freshProj = { id: "prj_new", demo: false, name: "My Project" };
  const ctx = {
    S: {
      session: { user: "cleanup_user" },
      project: freshProj,
      projects: [freshProj, demoProj],
      _onboardingArkStatus: { mode: "local", ready: false, checks: [] },
    },
    switchProject: async () => {},
    renderTopbar: () => {},
  };

  // 1. Exiting walkthrough via Try Demo cleans up showcase exactly once.
  const root = renderOnboardingWalkthrough(ctx);
  const firstShowcase = root.querySelector("[data-wt-showcase]");
  assert.ok(firstShowcase, "walkthrough should mount showcase");
  let cleaned = 0;
  const origCleanup = firstShowcase.__cleanupShowcase;
  firstShowcase.__cleanupShowcase = () => {
    cleaned += 1;
    origCleanup?.();
  };

  const tryDemoBtn = findOne(root, (n) => n.getAttribute("data-wt-try-demo") === "1");
  assert.ok(tryDemoBtn);
  await tryDemoBtn.click();
  assert.equal(cleaned, 1, "exiting walkthrough must invoke __cleanupShowcase exactly once");

  // 2. Left-side button interactions & route-level __refreshWalkthrough keep exact same showcase & iframe mounted.
  resetEnv();
  const root2 = renderOnboardingWalkthrough(ctx);
  const showcase2 = root2.querySelector("[data-wt-showcase]");
  const iframe2 = root2.querySelector("[data-wt-showcase-frame]");
  assert.ok(showcase2 && iframe2, "walkthrough should mount showcase and iframe");
  let cleanedOnLeftAction = 0;
  const origCleanup2 = showcase2.__cleanupShowcase;
  showcase2.__cleanupShowcase = () => {
    cleanedOnLeftAction += 1;
    origCleanup2?.();
  };

  // Click Skip ARK (advances from Step 1 to Step 2)
  const skipBtn = findOne(root2, (n) => n.getAttribute("data-wt-skip-ark") === "1");
  assert.ok(skipBtn, "Step 1 should render Skip ARK button");
  await skipBtn.click();
  assert.equal(cleanedOnLeftAction, 0, "left-side Skip ARK must NOT tear down showcase");
  assert.equal(root2.querySelector("[data-wt-showcase]"), showcase2, "showcase panel instance must be preserved");
  assert.equal(root2.querySelector("[data-wt-showcase-frame]"), iframe2, "showcase iframe instance must be preserved");
  assert.equal(root2.querySelector("[data-wt-stage]")?.getAttribute("data-wt-stage"), "setup_project");

  // Click Back (returns to previous step without rebuilding showcase)
  const backBtn = findOne(root2, (n) => n.getAttribute("data-wt-back") !== null);
  assert.ok(backBtn, "Step 3 should render Back button");
  await backBtn.click();
  assert.equal(cleanedOnLeftAction, 0, "left-side Back must NOT tear down showcase");
  assert.equal(root2.querySelector("[data-wt-showcase-frame]"), iframe2, "showcase iframe must remain identical after Back");
  assert.notEqual(root2.querySelector("[data-wt-stage]")?.getAttribute("data-wt-stage"), "setup_project");

  // Route-level refresh / relocalize must also preserve showcase in-place and dedupe identical postMessage calls.
  const posted = [];
  iframe2.contentWindow = { postMessage: (msg) => posted.push(msg) };
  for (const fn of iframe2.listeners.get("load") || []) fn();
  assert.equal(posted.length, 1, "initial iframe load posts state once");
  const reused = root2.__refreshWalkthrough({ relocalize: true });
  assert.equal(reused, true);
  assert.equal(cleanedOnLeftAction, 0, "__refreshWalkthrough must NOT tear down showcase");
  assert.equal(root2.querySelector("[data-wt-showcase-frame]"), iframe2, "showcase iframe must remain identical after __refreshWalkthrough");
  assert.equal(posted.length, 1, "identical slide/lang/theme refresh must NOT resend postMessage");

  // Source guards for app.js, overview.js, and isolated left-slot CSS containment (T-0656).
  assert.ok(root2.querySelector("[data-wt-left-slot]"), "walkthrough must isolate step card inside persistent left slot");
  const appSource = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  const overviewSource = await readFile(new URL("../../ark_studio/web/js/views/overview.js", import.meta.url), "utf8");
  const cssSource = await readFile(new URL("../../ark_studio/web/css/demo-preview.css", import.meta.url), "utf8");
  assert.match(appSource, /reuseLockedWalkthrough/);
  assert.match(overviewSource, /__refreshWalkthrough/);
  assert.match(cssSource, /\.onboard-wt-left-slot\s*\{[\s\S]*contain:\s*layout style/);
  assert.match(cssSource, /\.onboard-wt-showcase\s*\{[\s\S]*contain:\s*layout style paint/);
});

test("onboarding-showcase survives pre-mount theme events and syncs dark theme via direct apply before iframe load (T-0657)", async () => {
  const showcaseMod = await loadModule("views/onboarding-showcase.js");
  const { createOnboardingShowcase } = showcaseMod.namespace;
  const winListeners = new Map();
  context.window.addEventListener = (type, fn) => {
    if (!winListeners.has(type)) winListeners.set(type, new Set());
    winListeners.get(type).add(fn);
  };
  context.window.removeEventListener = (type, fn) => {
    winListeners.get(type)?.delete(fn);
  };
  const fireWin = (type, ev = {}) => {
    for (const fn of Array.from(winListeners.get(type) || [])) fn(ev);
  };

  docEl.dataset.theme = "light";
  const panel = createOnboardingShowcase({ lang: () => "zh", autoMs: 0 });
  const frameEl = panel.querySelector("[data-wt-showcase-frame]");
  assert.ok(frameEl, "showcase should create iframe");

  // Simulate panel not connected yet when an initial ark:theme-applied fires during boot.
  let connected = false;
  Object.defineProperty(panel, "isConnected", { get: () => connected, configurable: true });
  fireWin("ark:theme-applied");
  assert.equal(winListeners.get("ark:theme-applied")?.size, 1, "pre-mount theme event must NOT disconnect listener");

  // Now connect panel and provide same-origin __arkApplyShowcaseState BEFORE iframe load fires.
  connected = true;
  const applied = [];
  frameEl.contentWindow = {
    __arkApplyShowcaseState: (payload) => applied.push(payload),
    postMessage: () => {},
  };

  // Toggle dark theme before iframe load event completes.
  docEl.dataset.theme = "dark";
  fireWin("ark:theme-applied");
  assert.equal(applied.length, 1, "dark theme must sync immediately via __arkApplyShowcaseState before iframe load");
  assert.equal(applied[0].theme, "dark");

  // Toggle back to light theme.
  docEl.dataset.theme = "light";
  fireWin("ark:theme-applied");
  assert.equal(applied.length, 2);
  assert.equal(applied[1].theme, "light");
  assert.equal(frameEl.style.colorScheme, "light");

  // Guard against iframe color-scheme mismatch causing opaque white backdrop in dark mode.
  const cssSource = await readFile(new URL("../../ark_studio/web/css/demo-preview.css", import.meta.url), "utf8");
  const htmlSource = await readFile(new URL("../../ark_studio/web/onboarding-showcase/index.html", import.meta.url), "utf8");
  assert.match(cssSource, /\.onboard-showcase-frame\s*\{[\s\S]*color-scheme:\s*inherit/);
  assert.match(htmlSource, /<meta name="color-scheme" content="light dark">/);
  assert.match(htmlSource, /html\[data-theme="dark"\]\s*\{\s*color-scheme:\s*dark;\s*\}/);

  // Once detached after being connected, next theme event cleans up listeners cleanly.
  connected = false;
  fireWin("ark:theme-applied");
  assert.equal(winListeners.get("ark:theme-applied")?.size, 0, "post-detach theme event must clean up listener");
  delete context.window.addEventListener;
  delete context.window.removeEventListener;
});
