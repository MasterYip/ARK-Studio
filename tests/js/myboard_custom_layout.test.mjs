// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/myboard_custom_layout.test.mjs
// T-0986 / D-0841: MyBoard unified-view custom home layout sharing one unified
// per-user home_layout with single-project Home, preserving project-only widgets,
// surviving live repaints in edit mode, and leaving projects/lanes untouched.
import assert from "node:assert/strict";
import test from "node:test";

const noop = () => {};
const winListeners = new Map();
const docListeners = new Map();

class FakeNode {
  constructor() { this.childNodes = []; this.parentNode = null; }
  get parentElement() { return this.parentNode instanceof FakeElement ? this.parentNode : null; }
  get children() { return this.childNodes.filter((c) => c instanceof FakeElement); }
  get childElementCount() { return this.children.length; }
  get firstChild() { return this.childNodes[0] || null; }
  get firstElementChild() { return this.children[0] || null; }
  get isConnected() {
    let cur = this;
    while (cur) {
      if (cur === docBody || cur === docEl) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  appendChild(child) {
    if (!child) return child;
    if (child instanceof FakeFragment) {
      for (const c of [...child.childNodes]) this.appendChild(c);
      return child;
    }
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }
  removeChild(child) {
    const idx = this.childNodes.indexOf(child);
    if (idx >= 0) { this.childNodes.splice(idx, 1); child.parentNode = null; }
    return child;
  }
  insertBefore(nextChild, refChild) {
    const idx = refChild ? this.childNodes.indexOf(refChild) : -1;
    if (idx === -1) return this.appendChild(nextChild);
    if (nextChild.parentNode) nextChild.parentNode.removeChild(nextChild);
    nextChild.parentNode = this;
    this.childNodes.splice(idx, 0, nextChild);
    return nextChild;
  }
  append(...items) {
    for (const item of items) {
      if (item === null || item === undefined || item === false) continue;
      this.appendChild(item instanceof FakeNode ? item : new FakeText(String(item)));
    }
  }
  replaceChildren(...items) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    this.append(...items);
  }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(""); }
  set textContent(value) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    if (value !== "" && value !== null && value !== undefined) this.appendChild(new FakeText(String(value)));
  }
}

class FakeText extends FakeNode {
  constructor(text) { super(); this.data = String(text); }
  get textContent() { return this.data; }
  set textContent(v) { this.data = String(v); }
}
class FakeFragment extends FakeNode {}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.hidden = false;
    this.disabled = false;
    this.value = "";
    this.checked = false;
    this.scrollTop = 0;
    this.scrollHeight = 100;
    this.clientHeight = 100;
    const styleProps = new Map();
    this.style = {
      setProperty: (k, v) => { styleProps.set(k, String(v)); },
      removeProperty: (k) => { const prev = styleProps.get(k) || ""; styleProps.delete(k); return prev; },
      getPropertyValue: (k) => styleProps.get(k) || "",
    };
    this.listeners = new Map();
    this.classList = {
      add: (...cls) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) set.add(c);
        this.className = [...set].join(" ");
      },
      remove: (...cls) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) set.delete(c);
        this.className = [...set].join(" ");
      },
      contains: (c) => this.className.split(/\s+/).includes(c),
      toggle: (c, force) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !set.has(c) : Boolean(force)) set.add(c);
        else set.delete(c);
        this.className = [...set].join(" ");
      },
    };
  }
  get className() { return this.attrs.class || ""; }
  set className(v) { this.attrs.class = String(v); }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = String(v);
    }
  }
  getAttribute(k) { return Object.hasOwn(this.attrs, k) ? this.attrs[k] : null; }
  removeAttribute(k) {
    delete this.attrs[k];
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      delete this.dataset[camel];
    }
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((f) => f !== fn));
  }
  contains(node) {
    let cur = node;
    while (cur) {
      if (cur === this) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  focus() {}
  blur() {}
  matches(selector) {
    const parts = String(selector || "").split(",").map((s) => s.trim()).filter(Boolean);
    return parts.some((sel) => {
      if (sel.startsWith(".")) return this.classList.contains(sel.slice(1));
      const attrMatch = /^\[([a-z0-9-]+)(?:=["']?([^"'\]]*)["']?)?\]$/i.exec(sel);
      if (attrMatch) {
        const [, attr, val] = attrMatch;
        return Object.hasOwn(this.attrs, attr) && (val === undefined || this.attrs[attr] === val);
      }
      return this.tagName === sel.toUpperCase();
    });
  }
  closest(selector) {
    let cur = this;
    while (cur instanceof FakeElement) {
      if (cur.matches(selector)) return cur;
      cur = cur.parentElement;
    }
    return null;
  }
  getBoundingClientRect() { return this._rect || { left: 0, top: 0, right: 1200, bottom: 800, width: 1200, height: 800 }; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  querySelectorAll(selector) {
    const out = [];
    const parts = String(selector || "").split(",").map((s) => s.trim()).filter(Boolean);
    const walk = (node) => {
      for (const child of node.childNodes || []) {
        if (child instanceof FakeElement) {
          if (parts.some((p) => child.matches(p))) out.push(child);
          walk(child);
        }
      }
    };
    walk(this);
    return out;
  }
  click() {
    const ev = { currentTarget: this, target: this, preventDefault: noop, stopPropagation: noop };
    if (typeof this.onclick === "function") this.onclick(ev);
    for (const fn of this.listeners.get("click") || []) fn(ev);
  }
  dispatchEvent(ev) {
    const event = { target: this, currentTarget: this, preventDefault: noop, stopPropagation: noop, ...ev };
    for (const fn of [...(this.listeners.get(event.type) || [])]) fn(event);
    return true;
  }
}

const storage = (() => {
  const map = new Map([["ark.lang", "en"], ["ark.uiMode", "full"]]);
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    clear: () => { map.clear(); map.set("ark.lang", "en"); map.set("ark.uiMode", "full"); },
  };
})();

const docEl = new FakeElement("html");
const docBody = new FakeElement("body");
docEl.appendChild(docBody);

globalThis.Node = FakeNode;
globalThis.HTMLElement = FakeElement;
globalThis.CustomEvent = class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } };
globalThis.localStorage = storage;
globalThis.sessionStorage = storage;
globalThis.location = { origin: "http://127.0.0.1", href: "http://127.0.0.1/#/myboard", pathname: "/", search: "", hash: "#/myboard" };
globalThis.getComputedStyle = () => ({
  getPropertyValue: (name) => (name === "--hw-row-h" ? "56px" : ""),
  columnGap: "12px", gap: "12px", gridAutoRows: "56px", overflowY: "visible",
});
globalThis.matchMedia = () => ({ matches: false, addEventListener: noop, removeEventListener: noop });
globalThis.requestAnimationFrame = () => 0;
globalThis.cancelAnimationFrame = noop;
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: docEl,
  scrollingElement: docEl,
  body: docBody,
  head: new FakeElement("head"),
  hidden: false,
  activeElement: null,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  createDocumentFragment: () => new FakeFragment(),
  addEventListener: (type, fn) => {
    if (!docListeners.has(type)) docListeners.set(type, []);
    docListeners.get(type).push(fn);
  },
  removeEventListener: (type, fn) => {
    if (docListeners.has(type)) docListeners.set(type, docListeners.get(type).filter((f) => f !== fn));
  },
  dispatchEvent: (ev) => {
    for (const fn of [...(docListeners.get(ev?.type) || [])]) fn(ev);
    return true;
  },
  querySelector: (sel) => docBody.querySelector(sel),
  querySelectorAll: (sel) => docBody.querySelectorAll(sel),
};
globalThis.window = {
  addEventListener: (type, fn) => {
    if (!winListeners.has(type)) winListeners.set(type, []);
    winListeners.get(type).push(fn);
  },
  removeEventListener: (type, fn) => {
    if (winListeners.has(type)) winListeners.set(type, winListeners.get(type).filter((f) => f !== fn));
  },
  dispatchEvent: (ev) => {
    for (const fn of [...(winListeners.get(ev?.type) || [])]) fn(ev);
    return true;
  },
  matchMedia: globalThis.matchMedia,
  innerWidth: 1280,
  innerHeight: 800,
  location: globalThis.location,
  localStorage: storage,
  devicePixelRatio: 1,
  getComputedStyle: globalThis.getComputedStyle,
  requestAnimationFrame: globalThis.requestAnimationFrame,
};
globalThis.addEventListener = globalThis.window.addEventListener;
globalThis.removeEventListener = globalThis.window.removeEventListener;
globalThis.dispatchEvent = globalThis.window.dispatchEvent;

let mockBoardPayload = {
  projects: [
    {
      id: "proj-a",
      name: "Project Alpha",
      groups: { decision: [], review: [], assigned: [], reply: [], session: [] },
      overview: { stats: { total: 10, links: 4, by_type: { claim: 3, task: 4 } }, days: [] },
      pulse: { health: "healthy", needs_breakdown: { total: 0, unread: 0 }, agents: { running: 1, waiting: 0, items: [] }, gpu: { servers: [], jobs: [] }, devices: { items: [] } },
    },
    {
      id: "proj-b",
      name: "Project Beta",
      groups: { decision: [], review: [], assigned: [], reply: [], session: [] },
      overview: { stats: { total: 5, links: 2, by_type: { claim: 1, task: 2 } }, days: [] },
      pulse: { health: "idle", needs_breakdown: { total: 0, unread: 0 }, agents: { running: 0, waiting: 0, items: [] }, gpu: { servers: [], jobs: [] }, devices: { items: [] } },
    },
  ],
};

globalThis.fetch = async (url) => {
  const s = String(url);
  let body = {};
  if (s.includes("/api/me/board")) body = mockBoardPayload;
  else if (s.includes("/api/project/support")) body = { agents: [], hosts: [], gpu: { configured: false }, can_write: true };
  else if (s.includes("/api/project")) body = { needs_you: [] };
  else if (s.includes("/api/needs/")) body = { items: [] };
  return {
    ok: true,
    status: 200,
    headers: new Headers({ "content-type": "application/json" }),
    json: async () => body,
    text: async () => JSON.stringify(body),
  };
};

const { createHomeWidgetBoard } = await import("../../ark_studio/web/js/home-widget-board.js");
const { buildLibraryItems } = await import("../../ark_studio/web/js/home-widget-board-chrome.js");
const { createMyBoardWidgetBoard, MYBOARD_WIDGET_IDS } = await import("../../ark_studio/web/js/myboard-widget-board.js");
const { globalBoard, loadBoard } = await import("../../ark_studio/web/js/board-ui.js");
const model = await import("../../ark_studio/web/js/home-layout-model.js");
const profile = await import("../../ark_studio/web/js/profile.js");

function find(el, pred, out = []) {
  if (!el) return out;
  if (pred(el)) out.push(el);
  for (const child of el.children || []) find(child, pred, out);
  return out;
}
const byDataset = (root, key, value) => find(root, (el) => el?.dataset?.[key] === value)[0] || null;
const allByDataset = (root, key) => find(root, (el) => Boolean(el?.dataset?.[key]));

test("supportedWidgets filters board rendering and widget library strictly to MyBoard widgets", () => {
  const built = [];
  const controller = createHomeWidgetBoard({ S: { project: { id: "proj-a" } } }, model.defaultHomeLayout(), {
    supportedWidgets: MYBOARD_WIDGET_IDS,
    buildWidget: (id) => { built.push(id); return new FakeElement("div"); },
    saveLayout: async (l) => l,
    debounceMs: 10000,
  });
  docBody.replaceChildren(controller.element);

  const projectOnly = ["starter", "checklist", "pipeline", "team", "due", "research", "activity"];
  for (const id of projectOnly) {
    assert.equal(built.includes(id), false, `project-only widget ${id} must not be built on MyBoard`);
    assert.equal(byDataset(controller.element, "homeWidget", id), null, `project-only widget ${id} must not mount on MyBoard`);
  }
  for (const id of ["hero", "pulse", "agents", "gpu", "devices", "quota_health", "feed", "support"]) {
    assert.ok(byDataset(controller.element, "homeWidget", id), `supported visible widget ${id} should render`);
  }

  // Library items strictly restricted to MYBOARD_WIDGET_IDS.
  const libItems = allByDataset(controller.element, "homeWidgetLibraryItem").map((el) => el.dataset.homeWidgetLibraryItem);
  assert.deepEqual([...libItems].sort(), [...MYBOARD_WIDGET_IDS].sort());

  // Direct buildLibraryItems check.
  const directItems = buildLibraryItems({ layout: model.defaultHomeLayout(), supportedWidgets: MYBOARD_WIDGET_IDS, onAdd: noop });
  assert.deepEqual(directItems.map((el) => el.dataset.homeWidgetLibraryItem).sort(), [...MYBOARD_WIDGET_IDS].sort());
});

test("editing on MyBoard writes shared user home_layout while preserving project-only widgets intact", async () => {
  storage.clear();
  // Seed a custom project-side layout where pipeline is resized to 12x4 and team is hidden.
  let initial = model.defaultHomeLayout();
  initial = model.resizeHomeWidget(initial, "pipeline", 12, 4);
  initial = model.removeHomeWidget(initial, "team");
  await profile.saveHomeLayout(initial);

  const myBoard = createHomeWidgetBoard({ S: { project: { id: "proj-a" } } }, profile.homeLayoutFor(), {
    supportedWidgets: MYBOARD_WIDGET_IDS,
    buildWidget: () => new FakeElement("div"),
    saveLayout: (l) => profile.saveHomeLayout(l),
    debounceMs: 10000,
  });
  docBody.replaceChildren(myBoard.element);
  myBoard.toggleEdit(true);

  // Edit MyBoard: hide devices, move gpu before agents, resize hero to 12x3, add cost_budget, toggle autoFillWidth.
  myBoard.removeWidget("devices");
  myBoard.dropWidget("gpu", { zone: "upper", mode: "row-reorder", anchorId: "agents", insertIndex: 0, beforeId: "agents" });
  myBoard.resizeWidget("hero", 12, 3);
  myBoard.addWidget("cost_budget");
  myBoard.setFillOptions({ autoFillWidth: false });
  myBoard.flushSave();
  await new Promise((r) => setTimeout(r, 0));

  // Verify shared per-user profile.homeLayoutFor() reflects MyBoard edits AND preserves project-only widgets!
  const shared = profile.homeLayoutFor();
  assert.equal(shared.widgets.find((w) => w.id === "devices").hidden, true);
  assert.equal(shared.widgets.find((w) => w.id === "cost_budget").hidden, false);
  assert.equal(shared.widgets.find((w) => w.id === "hero").w, 12);
  assert.ok(shared.widgets.find((w) => w.id === "gpu").x < shared.widgets.find((w) => w.id === "agents").x);
  assert.equal(shared.autoFillWidth, false);

  // Project-only widgets kept their prior state!
  assert.equal(shared.widgets.find((w) => w.id === "pipeline").w, 12);
  assert.equal(shared.widgets.find((w) => w.id === "pipeline").hidden, false);
  assert.equal(shared.widgets.find((w) => w.id === "team").hidden, true);
  assert.equal(shared.widgets.find((w) => w.id === "due").hidden, false);
  assert.equal(shared.widgets.find((w) => w.id === "research").hidden, false);
  assert.equal(shared.widgets.find((w) => w.id === "activity").hidden, false);

  // Single-project Home reads the exact same layout and reflects every change.
  const projectHome = createHomeWidgetBoard({ S: { project: { id: "proj-b" } } }, profile.homeLayoutFor(), {
    buildWidget: () => new FakeElement("div"),
    saveLayout: (l) => profile.saveHomeLayout(l),
    debounceMs: 10000,
  });
  assert.equal(byDataset(projectHome.element, "homeWidget", "devices"), null);
  assert.ok(byDataset(projectHome.element, "homeWidget", "cost_budget"));
  assert.ok(byDataset(projectHome.element, "homeWidget", "pipeline"));
  assert.equal(byDataset(projectHome.element, "homeWidget", "team"), null);
  assert.equal(byDataset(projectHome.element, "homeWidget", "hero").dataset.widgetW, "12");
});

test("feed mode persistence and external PROFILE_REFRESHED sync stay unified and respect edit mode", async () => {
  storage.clear();
  await profile.saveHomeLayout(model.defaultHomeLayout());

  let feedLayoutCb = null;
  const fakeFeed = new FakeElement("div");
  fakeFeed.dataset.fakeFeed = "1";
  const mb = createMyBoardWidgetBoard({ S: { project: { id: "proj-a" } } }, {
    initialHeroCard: new FakeElement("section"),
    initialUnifiedPanel: new FakeElement("section"),
    createSimpleFeed: ({ onLayoutChange, defaultLayout }) => {
      assert.equal(defaultLayout, "lines");
      feedLayoutCb = onLayoutChange;
      return fakeFeed;
    },
  });
  docBody.replaceChildren(mb.element);

  // Switching feed mode persists to shared home_layout.feed.full.
  feedLayoutCb("waterfall");
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(mb.layout().feed.full, "waterfall");
  assert.equal(profile.homeLayoutFor().feed.full, "waterfall");

  // External layout update (e.g. from another device / PROFILE_REFRESHED) applies when NOT editing.
  const external = model.removeHomeWidget(profile.homeLayoutFor(), "devices");
  await profile.saveHomeLayout(external);
  window.dispatchEvent(new CustomEvent(profile.PROFILE_REFRESHED, { detail: {} }));
  assert.equal(mb.layout().widgets.find((w) => w.id === "devices").hidden, true);

  // While editing, external PROFILE_REFRESHED does NOT clobber active edit state.
  mb.setEditing(true);
  const external2 = model.addHomeWidget(profile.homeLayoutFor(), "devices");
  await profile.saveHomeLayout(external2);
  window.dispatchEvent(new CustomEvent(profile.PROFILE_REFRESHED, { detail: {} }));
  assert.equal(mb.isEditing(), true);
  assert.equal(mb.layout().widgets.find((w) => w.id === "devices").hidden, true);
  mb.destroy();
});

test("live MyBoard updates refresh widget content in place without recreating boardController or exiting edit mode", () => {
  storage.clear();
  let feedBuilds = 0;
  let syncCalls = 0;
  const fakeFeed = new FakeElement("div");
  fakeFeed.syncExternalBoard = () => { syncCalls += 1; };

  const hero1 = new FakeElement("section");
  hero1.textContent = "Hero v1";
  const panel1 = new FakeElement("section");
  panel1.textContent = "Panel v1";

  const mb = createMyBoardWidgetBoard({ S: { project: { id: "proj-a" } } }, {
    initialHeroCard: hero1,
    initialUnifiedPanel: panel1,
    createSimpleFeed: ({ renderLinesView }) => {
      feedBuilds += 1;
      fakeFeed.appendChild(renderLinesView());
      return fakeFeed;
    },
  });
  docBody.replaceChildren(mb.element);
  mb.setEditing(true);
  assert.equal(mb.isEditing(), true);
  const boardElRef = mb.board.element;
  assert.equal(byDataset(mb.element, "homeWidgetBody", "hero").textContent, "Hero v1");

  // Simulate 30s reload / filter toggle updating hero + panel while user is in edit mode.
  const hero2 = new FakeElement("section");
  hero2.textContent = "Hero v2";
  const panel2 = new FakeElement("section");
  panel2.textContent = "Panel v2";
  mb.update({ heroCard: hero2, unifiedPanel: panel2, syncFeedPayload: { data: mockBoardPayload } });

  assert.equal(mb.board.element, boardElRef, "same widget board instance stays mounted");
  assert.equal(mb.isEditing(), true, "live repaint never exits edit mode");
  assert.equal(feedBuilds, 1, "feed component is created once and preserved");
  assert.equal(syncCalls, 1, "external board payload synced");
  assert.equal(byDataset(mb.element, "homeWidgetBody", "hero").textContent, "Hero v2");
  assert.match(fakeFeed.textContent, /Panel v2/);
  mb.destroy();
});

test("globalBoard mounts widget board only in unified mode and leaves projects and lanes modes untouched", async () => {
  storage.clear();
  await loadBoard("");

  const ctx = { S: { project: { id: "proj-a" }, session: { user: "tester" } } };
  const boardEl = globalBoard(ctx, {
    createSimpleFeed: ({ renderLinesView }) => {
      const f = new FakeElement("div");
      f.className = "sf-page sf-embedded";
      f.syncExternalBoard = noop;
      f.appendChild(renderLinesView());
      return f;
    },
  });
  docBody.replaceChildren(boardEl);

  // Default mode is unified -> widget board mounted + Customize Home button present.
  assert.equal(boardEl.dataset.viewMode, "unified");
  const hwBoard = byDataset(boardEl, "homeBoard", "1");
  assert.ok(hwBoard, "unified mode mounts the free-form home widget board");
  const customizeBtn = byDataset(boardEl, "homeLayoutOpen", "1");
  assert.ok(customizeBtn, "unified mode hero has Customize Home button");
  customizeBtn.click();
  assert.equal(hwBoard.dataset.editing, "1", "clicking Customize Home enters edit mode");

  // Switch to projects mode -> edit mode closes, no widget board, project grid renders.
  const projBtn = byDataset(boardEl, "viewMode", "projects");
  assert.ok(projBtn);
  projBtn.click();
  assert.equal(boardEl.dataset.viewMode, "projects");
  assert.equal(byDataset(boardEl, "homeBoard", "1"), null, "projects mode has no widget board");
  assert.equal(byDataset(boardEl, "homeLayoutOpen", "1"), null, "projects mode has no Customize Home button");
  assert.ok(boardEl.querySelector(".mb-project-grid"), "projects mode renders classic project grid");

  // Switch to lanes mode -> no widget board, lanes view renders.
  const lanesBtn = byDataset(boardEl, "viewMode", "lanes");
  assert.ok(lanesBtn);
  lanesBtn.click();
  assert.equal(boardEl.dataset.viewMode, "lanes");
  assert.equal(byDataset(boardEl, "homeBoard", "1"), null, "lanes mode has no widget board");
  assert.equal(byDataset(boardEl, "homeLayoutOpen", "1"), null, "lanes mode has no Customize Home button");

  // Switch back to unified -> widget board cleanly remounts in non-editing state.
  const unifiedBtn = byDataset(boardEl, "viewMode", "unified");
  assert.ok(unifiedBtn);
  unifiedBtn.click();
  assert.equal(boardEl.dataset.viewMode, "unified");
  const remounted = byDataset(boardEl, "homeBoard", "1");
  assert.ok(remounted);
  assert.equal(remounted.dataset.editing, "0");
});

test("mid-drag refreshWidgets defers until drag ends and flushes on both cancel and commit paths (T-0992)", () => {
  storage.clear();
  let heroVersion = 1;
  let agentsVersion = 1;
  const board = createHomeWidgetBoard(
    { S: { project: { id: "proj-a" } } },
    model.presetHomeLayout("original"),
    {
      supportedWidgets: MYBOARD_WIDGET_IDS,
      buildWidget: (id) => {
        const el = new FakeElement("section");
        if (id === "hero") el.textContent = `Hero v${heroVersion}`;
        else if (id === "agents") el.textContent = `Agents v${agentsVersion}`;
        else el.textContent = `${id} ok`;
        return el;
      },
    },
  );
  docBody.replaceChildren(board.element);
  board.setEditing(true);

  const upperGrid = byDataset(board.element, "homeBoardGrid", "upper");
  const lowerGrid = byDataset(board.element, "homeBoardGrid", "lower");
  const feedSlot = byDataset(board.element, "homeFeedBand", "1");
  upperGrid._rect = { left: 0, top: 0, right: 1200, bottom: 320, width: 1200, height: 320 };
  feedSlot._rect = { left: 0, top: 340, right: 1200, bottom: 520, width: 1200, height: 180 };
  lowerGrid._rect = { left: 0, top: 540, right: 1200, bottom: 720, width: 1200, height: 180 };

  const heroTile = byDataset(board.element, "homeWidget", "hero");
  const agentsTile = byDataset(board.element, "homeWidget", "agents");
  assert.ok(heroTile && agentsTile, "hero and agents tiles are mounted");
  heroTile._rect = { left: 0, top: 0, right: 600, bottom: 140, width: 600, height: 140 };
  agentsTile._rect = { left: 0, top: 152, right: 400, bottom: 292, width: 400, height: 140 };

  assert.equal(byDataset(board.element, "homeWidgetBody", "hero").textContent, "Hero v1");

  // 1. Cancel path: start dragging hero, receive refreshWidgets mid-drag, cancel via Escape -> flushes Hero v2.
  heroTile.dispatchEvent({ type: "pointerdown", button: 0, pointerId: 1, clientX: 100, clientY: 50 });
  window.dispatchEvent({ type: "pointermove", clientX: 140, clientY: 60 });
  assert.equal(board.element.classList.contains("is-dragging-board"), true, "drag activated");

  heroVersion = 2;
  board.refreshWidgets(["hero"]);
  assert.equal(
    byDataset(board.element, "homeWidgetBody", "hero").textContent,
    "Hero v1",
    "refresh is deferred while drag interaction is active",
  );

  document.dispatchEvent({ type: "keydown", key: "Escape", preventDefault: noop, stopPropagation: noop });
  assert.equal(board.element.classList.contains("is-dragging-board"), false, "Escape cancels drag");
  assert.equal(
    byDataset(board.element, "homeWidgetBody", "hero").textContent,
    "Hero v2",
    "cancel path consumes pendingRelayout and flushes deferred refreshWidgets",
  );

  // 2. Commit path: drag agents across feed into lower zone so layout changes, trigger refreshWidgets mid-drag, pointerup -> commits & flushes Hero v3 + Agents v2.
  agentsTile.dispatchEvent({ type: "pointerdown", button: 0, pointerId: 2, clientX: 100, clientY: 200 });
  window.dispatchEvent({ type: "pointermove", clientX: 100, clientY: 600 });
  assert.equal(board.element.classList.contains("is-dragging-board"), true, "second drag activated");

  heroVersion = 3;
  agentsVersion = 2;
  board.refreshWidgets(["hero", "agents"]);
  assert.equal(
    byDataset(board.element, "homeWidgetBody", "hero").textContent,
    "Hero v2",
    "second refresh deferred during active drag",
  );

  window.dispatchEvent({ type: "pointerup", clientX: 100, clientY: 600 });
  assert.equal(board.element.classList.contains("is-dragging-board"), false, "pointerup commits drag");
  assert.equal(
    byDataset(board.element, "homeWidgetBody", "hero").textContent,
    "Hero v3",
    "commit path consumes pendingRelayout and flushes deferred hero refresh",
  );
  assert.equal(
    byDataset(board.element, "homeWidgetBody", "agents").textContent,
    "Agents v2",
    "commit path consumes pendingRelayout and flushes deferred agents refresh",
  );
  assert.equal(
    model.homeWidgetZone(board.layout(), "agents"),
    "lower",
    "commit path actually moved agents into lower zone (exercised onCommit, not onCancel)",
  );
  board.destroy();
});
