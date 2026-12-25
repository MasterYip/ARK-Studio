// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/create_idea_session.test.mjs
// T-0615: Create idea / question / task dialog offers "Create & start session"
// alongside plain "Create", dynamically follows type selection, supports
// Ctrl/Cmd+Enter in title and body while keeping plain Enter in title creating
// only, and guards against failed creation, demo/read-only projects, and IME.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const web = new URL("../../ark_studio/web/js/", import.meta.url);

function makeDom() {
  class FakeClassList {
    constructor(el) { this.el = el; this.set = new Set(); }
    _syncFrom(str) { this.set = new Set(String(str || "").split(/\s+/).filter(Boolean)); }
    add(...names) { for (const n of names) if (n) this.set.add(n); this.el._className = [...this.set].join(" "); }
    remove(...names) { for (const n of names) this.set.delete(n); this.el._className = [...this.set].join(" "); }
    toggle(name, force) {
      const next = force === undefined ? !this.set.has(name) : Boolean(force);
      if (next) this.set.add(name); else this.set.delete(name);
      this.el._className = [...this.set].join(" ");
      return next;
    }
    contains(name) { return this.set.has(name); }
  }

  class FakeNode {
    constructor(tag) {
      this.tag = tag;
      this.parentNode = null;
      this.children = [];
      this.attrs = {};
      this.style = {};
      this.dataset = {};
      this.listeners = new Map();
      this.classList = new FakeClassList(this);
      this._className = "";
      this.textContent = "";
      this.value = "";
      this.disabled = false;
      this.hidden = false;
      this.focused = false;
    }
    get className() { return this._className; }
    set className(v) { this._className = String(v || ""); this.classList._syncFrom(this._className); }
    get placeholder() { return this.attrs.placeholder || ""; }
    set placeholder(v) { this.attrs.placeholder = String(v ?? ""); }
    get firstChild() { return this.children[0] || null; }
    appendChild(child) {
      if (child == null) return child;
      child.parentNode = this;
      this.children.push(child);
      return child;
    }
    append(...items) { for (const item of items) if (item != null) this.appendChild(item); }
    removeChild(child) {
      const idx = this.children.indexOf(child);
      if (idx >= 0) { this.children.splice(idx, 1); child.parentNode = null; }
      return child;
    }
    remove() { this.parentNode?.removeChild(this); }
    setAttribute(k, v) {
      this.attrs[k] = String(v);
      if (k === "hidden") this.hidden = true;
    }
    getAttribute(k) { return this.attrs[k] ?? null; }
    removeAttribute(k) { delete this.attrs[k]; if (k === "hidden") this.hidden = false; }
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    }
    removeEventListener(type, fn) {
      const list = this.listeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    }
    dispatchEvent(event) {
      event.target = event.target || this;
      let stopped = false;
      event.preventDefault = event.preventDefault || (() => { event.defaultPrevented = true; });
      event.stopPropagation = event.stopPropagation || (() => { stopped = true; });
      for (const fn of [...(this.listeners.get(event.type) || [])]) fn(event);
      if (!stopped && event.bubbles !== false && this.parentNode) {
        this.parentNode.dispatchEvent(event);
      } else if (!stopped && event.bubbles !== false && !this.parentNode) {
        document.dispatchEvent(event);
      }
      return !event.defaultPrevented;
    }
    click() {
      if (this.disabled) return;
      this.dispatchEvent({ type: "click", bubbles: false });
    }
    focus() { this.focused = true; }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
    querySelectorAll(sel) {
      const parts = sel.split(",").map((s) => s.trim()).filter(Boolean);
      const out = [];
      const visit = (node) => {
        for (const child of node.children) {
          if (child instanceof FakeNode) {
            if (parts.some((p) => matches(child, p))) out.push(child);
            visit(child);
          }
        }
      };
      visit(this);
      return out;
    }
  }

  function matchesSingle(el, tok) {
    if (tok.startsWith(":scope > ")) return matchesSingle(el, tok.slice(9));
    if (tok.startsWith(".")) return el.classList.contains(tok.slice(1));
    if (tok.startsWith("#")) return el.attrs.id === tok.slice(1);
    const attrMatch = tok.match(/^\[([^=\]]+)(?:="([^"]*)")?\]$/);
    if (attrMatch) {
      const [, name, val] = attrMatch;
      return val === undefined ? name in el.attrs : el.attrs[name] === val;
    }
    const dotIdx = tok.indexOf(".");
    if (dotIdx > 0) return el.tag === tok.slice(0, dotIdx) && el.classList.contains(tok.slice(dotIdx + 1));
    return el.tag === tok;
  }

  function matches(el, selector) {
    if (selector.startsWith(":scope > ")) return matchesSingle(el, selector.slice(9));
    const tokens = selector.split(/\s+/).filter(Boolean);
    if (tokens.length === 1) return matchesSingle(el, tokens[0]);
    if (!matchesSingle(el, tokens[tokens.length - 1])) return false;
    let cur = el.parentNode;
    for (let i = tokens.length - 2; i >= 0; i--) {
      while (cur && !matchesSingle(cur, tokens[i])) cur = cur.parentNode;
      if (!cur) return false;
      cur = cur.parentNode;
    }
    return true;
  }

  const overlayRoot = new FakeNode("div");
  overlayRoot.attrs.id = "overlay-root";
  const toastRoot = new FakeNode("div");
  toastRoot.attrs.id = "toast-root";
  const docListeners = new Map();
  const document = {
    createElement: (tag) => new FakeNode(tag),
    createTextNode: (text) => { const n = new FakeNode("#text"); n.textContent = String(text); return n; },
    getElementById: (id) => (id === "overlay-root" ? overlayRoot : id === "toast-root" ? toastRoot : null),
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = docListeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    dispatchEvent(event) {
      for (const fn of [...(docListeners.get(event.type) || [])]) fn(event);
    },
  };
  const window = { dispatchEvent() {}, innerWidth: 1280 };
  return { FakeNode, document, window, overlayRoot, toastRoot };
}

async function loadComponents() {
  const dom = makeDom();
  let createUnitImpl = async (payload) => ({ unit: { uid: "I-0101", title: payload.title, type: payload.type } });
  const apiCalls = [];

  const context = vm.createContext({
    console,
    document: dom.document,
    window: dom.window,
    Node: dom.FakeNode,
    CustomEvent: class CustomEvent { constructor(type, init) { this.type = type; this.detail = init?.detail; } },
    setTimeout: (fn) => { fn(); return 1; },
    clearTimeout() {},
    localStorage: { getItem: () => null, setItem() {} },
    __callCreateUnit: (payload) => { apiCalls.push(payload); return createUnitImpl(payload); },
  });

  const STUBS = {
    "./i18n.js": `
      export const t = (k, p) => p ? \`\${k}:\${JSON.stringify(p)}\` : k;
      export const getLang = () => "en";
      export const typeLabel = (id) => id;
      export const statusLabel = (id) => id;
      export const impLabel = (id) => id;
      export const relLabel = (id) => id;
      export const nsLabel = (id) => id;
      export const locale = () => "en-US";
    `,
    "./icons.js": `
      export const icon = (name, size = "") => {
        const el = document.createElement("svg");
        el.setAttribute("data-icon", name);
        if (size) el.setAttribute("data-size", size);
        return el;
      };
    `,
    "./api.js": `export const api = { createUnit: (payload) => __callCreateUnit(payload) };`,
    "./needs-model.js": `export const sortNeedsValues = (x) => x;`,
    "./state.js": `
      export const S = {};
      export const baseTypes = () => [];
      export const selectedTypes = () => [];
      export const typeChips = () => [];
      export const selectedStatuses = () => [];
      export const selectedImportance = () => [];
      export const activeFilterCount = () => 0;
      export const filterDiffFromDefault = () => ({});
      export const hasFilterDefault = () => false;
      export const emptyFilters = () => ({});
      export const normalizeFilters = (f) => f;
      export const toggleTypeFilter = () => {};
      export const toggleStatusFilter = () => {};
      export const toggleImportanceFilter = () => {};
      export const RECENT_DAYS = [7, 14];
    `,
    "./context-menu.js": `export const openContextMenu = () => {};`,
    "./filter-chip-menu.js": `export const attachChipGroupMenu = () => {}; export const railChip = () => null;`,
    "./filter-group-model.js": `export const applyRailGroup = () => {};`,
    "./tag-tree.js": `export const tagTree = () => null;`,
    "./tag-tree-model.js": `export const applyToggle = () => {}; export const buildTagTree = () => []; export const subtreePaths = () => []; export const treePaths = () => [];`,
    "./assignee.js": `export const assigneeChip = () => null; export const assigneeFilterSection = () => null;`,
    "./import-ark-model.js": `export const isArkSource = () => false; export const rememberInfoHubPath = () => {};`,
    "./users.js": `export const displayName = (x) => x;`,
    "./agent-names.js": `export const agentTitle = () => ""; export const arkSessionOf = () => ""; export const sessionIdOf = () => ""; export const shortSessionId = (x) => x;`,
    "./desktop-hub.js": `export const withDesktopGroups = (x) => x; export const newProjectLocation = () => null;`,
    "./project-picker.js": `export const liveProjectPicker = () => ({ el: document.createElement("div") });`,
    "./project-storage-model.js": `export const fallbackNotice = () => null;`,
    "./scroll-keep.js": `export const keepView = (fn) => fn(); export const scrollParent = () => null;`,
    "./feed/feed-marker-filter.js": `export const renderFullModeMarkerFilterGroup = () => null; export const formatSelectedMarkerTag = () => "";`,
    "./notifications-center.js": `export const pushNotification = () => {}; export const isDrawerOpen = () => false; export const normalizeNotificationKind = (k) => k || "info"; export const defaultToastDuration = () => 3500;`,
    "./dark-soft.js": `export const displayColor = (c) => c;`,
    "./graph-core.js": `export const TYPE_COLORS = {}; export const typeColor = () => "#888";`,
  };

  const cache = new Map();
  async function load(spec) {
    if (cache.has(spec)) return cache.get(spec);
    const source = STUBS[spec] ?? await readFile(new URL(spec.replace(/^\.\//, ""), web), "utf8");
    const mod = new vm.SourceTextModule(source, { identifier: spec, context });
    cache.set(spec, mod);
    await mod.link((child) => load(child));
    return mod;
  }

  const root = await load("./components.js");
  await root.evaluate();

  return {
    ns: root.namespace,
    dom,
    apiCalls,
    setCreateUnit: (fn) => { createUnitImpl = fn; },
    reset() {
      apiCalls.length = 0;
      dom.overlayRoot.children.length = 0;
      dom.toastRoot.children.length = 0;
      createUnitImpl = async (payload) => ({ unit: { uid: "I-0101", title: payload.title, type: payload.type } });
    },
  };
}

const env = await loadComponents();
const { canStartSessionFromCreate, ideaSessionPrefill, openCreateUnit } = env.ns;

function makeCtx(overrides = {}) {
  const toasts = [];
  const openedUnits = [];
  const launched = [];
  let refreshes = 0;
  const ctx = {
    S: {
      tab: "ideas",
      sub: "",
      project: { id: "prj_1", name: "Main", demo: false },
      vocab: {
        types: ["idea", "question", "task", "note", "claim", "evidence"].map((id) => ({ id })),
        statuses: [{ id: "open" }, { id: "inbox" }],
        importance: [{ id: "p1" }, { id: "p2" }],
      },
    },
    readOnly: false,
    toast: (msg, kind) => toasts.push({ msg, kind }),
    refresh: async () => { refreshes += 1; },
    openUnit: (uid) => openedUnits.push(uid),
    openSessionLaunch: (prefill) => launched.push(prefill),
    ...overrides,
  };
  return { ctx, toasts, openedUnits, launched, getRefreshes: () => refreshes };
}

function getDialogParts() {
  const modal = env.dom.overlayRoot.querySelector(".modal");
  const title = modal.querySelector("#create-title");
  const body = modal.querySelector("textarea");
  const selects = modal.querySelectorAll("select");
  const typeSel = selects[0];
  const buttons = modal.querySelector(".modal-foot").querySelectorAll("button");
  const startBtn = modal.querySelector('[data-create-start-session="1"]');
  const createBtn = buttons.find((b) => b.children.some((c) => c.textContent === "action.create"));
  return { modal, title, body, typeSel, buttons, createBtn, startBtn };
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
const same = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual)), expected, msg);

test("canStartSessionFromCreate allows idea, question, and task on writable non-demo projects with launcher", () => {
  for (const type of ["idea", "question", "task"]) {
    assert.equal(canStartSessionFromCreate({ type, project: { id: "prj_1", demo: false }, readOnly: false, hasLauncher: true }), true);
  }
  for (const type of ["note", "claim", "evidence", "experiment", ""]) {
    assert.equal(canStartSessionFromCreate({ type, project: { id: "prj_1", demo: false }, readOnly: false, hasLauncher: true }), false);
  }
  assert.equal(canStartSessionFromCreate({ type: "idea", project: { id: "prj_1", demo: true }, readOnly: false, hasLauncher: true }), false);
  assert.equal(canStartSessionFromCreate({ type: "idea", project: { id: "ark-demo", demo: false }, readOnly: false, hasLauncher: true }), false);
  assert.equal(canStartSessionFromCreate({ type: "idea", project: { id: "prj_1" }, readOnly: true, hasLauncher: true }), false);
  assert.equal(canStartSessionFromCreate({ type: "idea", project: { id: "prj_1" }, readOnly: false, hasLauncher: false }), false);
});

test("ideaSessionPrefill builds task, title, and combined prompt cleanly", () => {
  same(
    ideaSessionPrefill({ uid: "I-0042", title: "Sparse attention idea" }, { title: "Sparse attention idea", body: "Test on 4k context." }),
    { task: "I-0042", title: "Sparse attention idea", prompt: "Sparse attention idea\n\nTest on 4k context." },
  );
  same(
    ideaSessionPrefill({ uid: "Q-0007", title: "Why does loss spike?" }, { title: "Why does loss spike?", body: "   \n  " }),
    { task: "Q-0007", title: "Why does loss spike?", prompt: "Why does loss spike?" },
  );
  same(
    ideaSessionPrefill({ uid: "T-0011" }, { title: "  Fallback title ", body: "Details" }),
    { task: "T-0011", title: "Fallback title", prompt: "Fallback title\n\nDetails" },
  );
});

test("openCreateUnit shows start-session as primary for idea/question/task and toggles dynamically on type change", () => {
  env.reset();
  const { ctx } = makeCtx();
  openCreateUnit(ctx, { type: "idea" });
  const { typeSel, createBtn, startBtn } = getDialogParts();

  assert.ok(startBtn, "start-session button exists");
  assert.equal(startBtn.hidden, false);
  assert.equal(startBtn.classList.contains("primary"), true);
  assert.equal(createBtn.classList.contains("primary"), false);
  assert.equal(createBtn.classList.contains("ghost"), false);
  assert.ok(startBtn.querySelector('[data-icon="play"]'), "start-session button includes play icon");

  // Switching to note hides start-session and promotes Create to primary.
  typeSel.value = "note";
  typeSel.dispatchEvent({ type: "change" });
  assert.equal(startBtn.hidden, true);
  assert.equal(startBtn.classList.contains("primary"), false);
  assert.equal(createBtn.classList.contains("primary"), true);

  // Switching to task restores start-session as primary.
  typeSel.value = "task";
  typeSel.dispatchEvent({ type: "change" });
  assert.equal(startBtn.hidden, false);
  assert.equal(startBtn.classList.contains("primary"), true);
  assert.equal(createBtn.classList.contains("primary"), false);
});

test("openCreateUnit hides start-session for demo, readOnly, or missing launcher", () => {
  for (const overrides of [
    { S: { ...makeCtx().ctx.S, project: { id: "demo", demo: true } } },
    { readOnly: true },
    { openSessionLaunch: undefined },
  ]) {
    env.reset();
    const { ctx } = makeCtx(overrides);
    openCreateUnit(ctx, { type: "idea" });
    const { createBtn, startBtn } = getDialogParts();
    assert.equal(startBtn.hidden, true);
    assert.equal(createBtn.classList.contains("primary"), true);
  }
});

test("clicking Create & start session creates unit, refreshes, and launches session with prefill", async () => {
  env.reset();
  env.setCreateUnit(async (payload) => ({ unit: { uid: "I-0205", title: payload.title, type: payload.type } }));
  const { ctx, toasts, openedUnits, launched, getRefreshes } = makeCtx();
  openCreateUnit(ctx, { type: "idea" });
  const { title, body, startBtn } = getDialogParts();

  title.value = "Explore hybrid retrieval";
  body.value = "Compare BM25 + dense vectors on our benchmark.";
  startBtn.click();
  await flush();

  assert.equal(env.apiCalls.length, 1);
  assert.equal(env.apiCalls[0].type, "idea");
  assert.equal(env.apiCalls[0].title, "Explore hybrid retrieval");
  assert.equal(env.dom.overlayRoot.children.length, 0, "modal closed after creation");
  assert.equal(getRefreshes(), 1);
  assert.equal(openedUnits.length, 0, "does not open unit drawer when starting session");
  same(launched, [{
    task: "I-0205",
    title: "Explore hybrid retrieval",
    prompt: "Explore hybrid retrieval\n\nCompare BM25 + dense vectors on our benchmark.",
  }]);
  assert.ok(toasts.some((item) => item.kind === "ok" && item.msg.includes("toast.created")));
});

test("clicking plain Create keeps existing create-and-open-unit behavior", async () => {
  env.reset();
  const { ctx, openedUnits, launched, getRefreshes } = makeCtx();
  openCreateUnit(ctx, { type: "idea" });
  const { title, createBtn } = getDialogParts();

  title.value = "Plain idea only";
  createBtn.click();
  await flush();

  assert.equal(env.apiCalls.length, 1);
  assert.equal(getRefreshes(), 1);
  assert.deepEqual(openedUnits, ["I-0101"]);
  assert.equal(launched.length, 0);
});

test("failed creation or empty title keeps modal open and never launches session", async () => {
  env.reset();
  const { ctx, toasts, openedUnits, launched, getRefreshes } = makeCtx();
  openCreateUnit(ctx, { type: "idea" });
  const { title, startBtn } = getDialogParts();

  // Empty title validation.
  startBtn.click();
  await flush();
  assert.equal(env.apiCalls.length, 0);
  assert.equal(env.dom.overlayRoot.children.length, 1, "modal stays open on empty title");
  assert.equal(toasts[0].msg, "error.required");
  assert.equal(launched.length, 0);

  // API failure.
  env.setCreateUnit(async () => { throw new Error("server boom"); });
  title.value = "Will fail";
  startBtn.click();
  await flush();
  assert.equal(env.apiCalls.length, 1);
  assert.equal(env.dom.overlayRoot.children.length, 1, "modal stays open on API failure");
  assert.equal(getRefreshes(), 0);
  assert.equal(openedUnits.length, 0);
  assert.equal(launched.length, 0);
  assert.equal(toasts[1].msg, "server boom");
});

test("keyboard shortcuts: Enter in title creates only; Ctrl/Cmd+Enter in title or body creates and starts session; IME is guarded", async () => {
  // 1. Plain Enter in title -> create only.
  env.reset();
  let run = makeCtx();
  openCreateUnit(run.ctx, { type: "idea" });
  let parts = getDialogParts();
  parts.title.value = "Enter creates only";
  parts.title.dispatchEvent({ type: "keydown", key: "Enter", isComposing: false, keyCode: 13 });
  await flush();
  assert.deepEqual(run.openedUnits, ["I-0101"]);
  assert.equal(run.launched.length, 0);

  // 2. Ctrl+Enter in title -> create & start session.
  env.reset();
  run = makeCtx();
  openCreateUnit(run.ctx, { type: "idea" });
  parts = getDialogParts();
  parts.title.value = "Ctrl Enter launches";
  parts.title.dispatchEvent({ type: "keydown", key: "Enter", ctrlKey: true, isComposing: false, keyCode: 13 });
  await flush();
  assert.equal(run.openedUnits.length, 0);
  assert.equal(run.launched.length, 1);
  assert.equal(run.launched[0].prompt, "Ctrl Enter launches");

  // 3. Cmd+Enter in body -> create & start session; plain Enter in body does not submit.
  env.reset();
  run = makeCtx();
  openCreateUnit(run.ctx, { type: "question" });
  parts = getDialogParts();
  parts.title.value = "Body shortcut";
  parts.body.value = "More context";
  parts.body.dispatchEvent({ type: "keydown", key: "Enter", isComposing: false, keyCode: 13 });
  await flush();
  assert.equal(env.apiCalls.length, 0, "plain Enter in body does not submit");
  parts.body.dispatchEvent({ type: "keydown", key: "Enter", metaKey: true, isComposing: false, keyCode: 13 });
  await flush();
  assert.equal(run.launched.length, 1);
  assert.equal(run.launched[0].prompt, "Body shortcut\n\nMore context");

  // 4. Ctrl+Enter in title or body for non-session types (note) falls back to create-only.
  env.reset();
  run = makeCtx();
  openCreateUnit(run.ctx, { type: "note" });
  parts = getDialogParts();
  parts.title.value = "Note fallback";
  parts.body.dispatchEvent({ type: "keydown", key: "Enter", ctrlKey: true, isComposing: false, keyCode: 13 });
  await flush();
  assert.deepEqual(run.openedUnits, ["I-0101"]);
  assert.equal(run.launched.length, 0);

  // 5. IME composition blocks submission in both title and body.
  env.reset();
  run = makeCtx();
  openCreateUnit(run.ctx, { type: "idea" });
  parts = getDialogParts();
  parts.title.value = "中文输入";
  parts.title.dispatchEvent({ type: "keydown", key: "Enter", isComposing: true, keyCode: 229 });
  parts.body.dispatchEvent({ type: "keydown", key: "Enter", ctrlKey: true, isComposing: true, keyCode: 229 });
  await flush();
  assert.equal(env.apiCalls.length, 0);
});

test("T-0961: quick-create dialog renders segmented idea/task/question switcher synced with heading, placeholder, typeSel, and submission", async () => {
  env.reset();
  const { ctx } = makeCtx();
  openCreateUnit(ctx, { type: "idea" });
  const { modal, title, typeSel, createBtn, startBtn } = getDialogParts();
  const heading = modal.querySelector(".modal-head h3");
  const nodeText = (el) => el.textContent || el.children.map((c) => c.textContent).join("");
  const quickForm = modal.querySelector('[data-create-quick="1"]');
  const typeBar = modal.querySelector('[data-quick-type-bar="1"]');

  assert.ok(typeBar, "segmented quick-type bar is rendered in quick mode");
  assert.equal(quickForm.children[0], typeBar, "quick-type bar sits directly above title field");
  const ideaBtn = typeBar.querySelector('[data-quick-type="idea"]');
  const taskBtn = typeBar.querySelector('[data-quick-type="task"]');
  const questionBtn = typeBar.querySelector('[data-quick-type="question"]');
  assert.ok(ideaBtn && taskBtn && questionBtn);
  assert.ok(ideaBtn.querySelector('[data-icon="bulb"]'));
  assert.ok(taskBtn.querySelector('[data-icon="tasks"]'));
  assert.ok(questionBtn.querySelector('[data-icon="markerQuestion"]'));
  assert.equal(ideaBtn.classList.contains("is-active"), true);
  assert.equal(ideaBtn.getAttribute("aria-pressed"), "true");
  assert.equal(taskBtn.getAttribute("aria-pressed"), "false");
  assert.equal(title.placeholder, "create.quick_placeholder");
  assert.equal(nodeText(heading), 'create.new_type:{"type":"idea"}');

  // Switch to task via segmented pill
  taskBtn.click();
  assert.equal(typeSel.value, "task");
  assert.equal(heading.textContent, 'create.new_type:{"type":"task"}');
  assert.equal(title.placeholder, "create.quick_placeholder_task");
  assert.equal(ideaBtn.classList.contains("is-active"), false);
  assert.equal(taskBtn.classList.contains("is-active"), true);
  assert.equal(taskBtn.getAttribute("aria-pressed"), "true");
  assert.equal(startBtn.hidden, false);
  assert.equal(startBtn.classList.contains("primary"), true);

  // Switch to question via segmented pill
  questionBtn.click();
  assert.equal(typeSel.value, "question");
  assert.equal(heading.textContent, 'create.new_type:{"type":"question"}');
  assert.equal(title.placeholder, "create.quick_placeholder_question");
  assert.equal(questionBtn.classList.contains("is-active"), true);
  assert.equal(questionBtn.getAttribute("aria-pressed"), "true");
  assert.equal(taskBtn.classList.contains("is-active"), false);
  assert.equal(startBtn.hidden, false);

  // Expand "More fields" and pick claim -> clears all quick pills, hides start-session, falls back placeholder
  modal.querySelector('[data-create-more="1"]').click();
  typeSel.value = "claim";
  typeSel.dispatchEvent({ type: "change" });
  assert.equal(heading.textContent, 'create.new_type:{"type":"claim"}');
  assert.equal(title.placeholder, "common.title");
  for (const btn of [ideaBtn, taskBtn, questionBtn]) {
    assert.equal(btn.classList.contains("is-active"), false);
    assert.equal(btn.getAttribute("aria-pressed"), "false");
  }
  assert.equal(startBtn.hidden, true);
  assert.equal(createBtn.classList.contains("primary"), true);

  // Pick task in typeSel -> highlights task pill again and restores start-session
  typeSel.value = "task";
  typeSel.dispatchEvent({ type: "change" });
  assert.equal(taskBtn.classList.contains("is-active"), true);
  assert.equal(taskBtn.getAttribute("aria-pressed"), "true");
  assert.equal(title.placeholder, "create.quick_placeholder_task");
  assert.equal(startBtn.hidden, false);

  // Submitting sends selected type ("task")
  title.value = "Ship quick-create task";
  createBtn.click();
  await flush();
  assert.equal(env.apiCalls.length, 1);
  assert.equal(env.apiCalls[0].type, "task");

  // Simple Mode (default) opens task creation in compact quick-create mode (T-0978)
  env.reset();
  openCreateUnit(makeCtx().ctx, { type: "task" });
  const simpleTask = getDialogParts();
  assert.ok(simpleTask.modal.querySelector('[data-quick-type-bar="1"]'));

  // Explicit non-quick dialog omits segmented quick-type bar and uses common.title placeholder
  env.reset();
  openCreateUnit(makeCtx().ctx, { type: "task", quick: false });
  const nonQuick = getDialogParts();
  assert.equal(nonQuick.modal.querySelector('[data-quick-type-bar="1"]'), null);
  assert.equal(nonQuick.title.placeholder, "common.title");
});
