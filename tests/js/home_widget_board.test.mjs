// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_widget_board.test.mjs
// T-0873: Free-form Home widget board DOM harness — visible-only building,
// edit mode, grid placement, widget menu (move/width/height/remove), component
// library add, presets, undo/redo and debounced saving.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

const noop = () => {};

class FakeNode {
  constructor() { this.childNodes = []; this.parentNode = null; }
  get parentElement() { return this.parentNode instanceof FakeElement ? this.parentNode : null; }
  get children() { return this.childNodes.filter((c) => c instanceof FakeElement); }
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
  setPointerCapture(id) { this._capturedPointer = id; }
  releasePointerCapture(id) { if (this._capturedPointer === id) this._capturedPointer = null; }
  getBoundingClientRect() { return this._rect || { left: 0, top: 0, right: 1200, bottom: 800, width: 1200, height: 800 }; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  querySelectorAll(selector) {
    const out = [];
    const attrEq = /^\[([a-z0-9-]+)(?:=["']?([^"'\]]*)["']?)?\]$/i.exec(selector.trim());
    const classSel = /^\.([a-z0-9_-]+)$/i.exec(selector.trim());
    const walk = (node) => {
      for (const child of node.childNodes || []) {
        if (child instanceof FakeElement) {
          if (attrEq) {
            const [, attr, val] = attrEq;
            if (Object.hasOwn(child.attrs, attr) && (val === undefined || child.attrs[attr] === val)) out.push(child);
          } else if (classSel && child.classList.contains(classSel[1])) out.push(child);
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
}

const storage = (() => {
  const map = new Map([["ark.lang", "en"], ["ark.uiMode", "full"]]);
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    clear: () => { map.clear(); map.set("ark.lang", "en"); },
  };
})();
const docEl = new FakeElement("html");
const docBody = new FakeElement("body");
docEl.appendChild?.(docBody);
globalThis.Node = FakeNode;
globalThis.HTMLElement = FakeElement;
globalThis.CustomEvent = class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } };
globalThis.localStorage = storage;
globalThis.sessionStorage = storage;
globalThis.location = { origin: "http://127.0.0.1", href: "http://127.0.0.1/", pathname: "/", search: "", hash: "" };
globalThis.getComputedStyle = () => ({
  getPropertyValue: (name) => (name === "--hw-row-h" ? "76px" : ""),
  columnGap: "12px", gap: "12px", gridAutoRows: "76px",
});
globalThis.addEventListener = noop;
globalThis.removeEventListener = noop;
globalThis.matchMedia = () => ({ matches: false, addEventListener: noop, removeEventListener: noop });
globalThis.requestAnimationFrame = () => 0;
globalThis.cancelAnimationFrame = noop;
globalThis.fetch = async () => ({ ok: true, status: 200, headers: new Headers({ "content-type": "application/json" }), json: async () => ({}), text: async () => "{}" });
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: docEl, body: docBody, head: new FakeElement("head"), hidden: false,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  createDocumentFragment: () => new FakeFragment(),
  addEventListener: noop, removeEventListener: noop,
  querySelector: (sel) => docBody.querySelector(sel),
  querySelectorAll: (sel) => docBody.querySelectorAll(sel),
};
globalThis.window = {
  addEventListener: noop, removeEventListener: noop, dispatchEvent: noop,
  matchMedia: globalThis.matchMedia, innerWidth: 1280, innerHeight: 800,
  location: globalThis.location, localStorage: storage, devicePixelRatio: 1,
  getComputedStyle: globalThis.getComputedStyle, requestAnimationFrame: globalThis.requestAnimationFrame,
};

const { createHomeWidgetBoard } = await import("../../ark_studio/web/js/home-widget-board.js");
const model = await import("../../ark_studio/web/js/home-layout-model.js");

function find(el, pred, out = []) {
  if (!el) return out;
  if (pred(el)) out.push(el);
  for (const child of el.children || []) find(child, pred, out);
  return out;
}
const byDataset = (root, key, value) => find(root, (el) => el?.dataset?.[key] === value)[0] || null;
const allByDataset = (root, key) => find(root, (el) => Boolean(el?.dataset?.[key]));

function makeBoard(initial = model.defaultHomeLayout(), { saveLayout = async (layout) => layout } = {}) {
  const built = [];
  const saved = [];
  const controller = createHomeWidgetBoard({ S: { project: { id: "proj-1" } } }, initial, {
    buildWidget: (id) => { built.push(id); return new FakeElement("div"); },
    saveLayout: async (layout) => { saved.push(layout); return saveLayout(layout); },
    debounceMs: 10000,
  });
  docBody.replaceChildren();
  docBody.appendChild(controller.element);
  return { controller, built, saved };
}

test("board builds only visible widgets, separates upper/feed/lower zones, and keeps self-hidden strips connected", () => {
  const { controller, built } = makeBoard();
  const root = controller.element;
  assert.equal(root.dataset.homeBoard, "1");
  assert.ok(byDataset(root, "homeBoardGrid", "upper"));
  assert.ok(byDataset(root, "homeFeedBand", "1"));
  assert.ok(byDataset(root, "homeBoardGrid", "lower"));
  assert.ok(built.includes("hero") && built.includes("pulse") && built.includes("feed"));
  assert.equal(built.includes("cost_budget"), false, "hidden cost_budget is not built");
  const upperOrder = byDataset(root, "homeBoardGrid", "upper").children.filter((el) => el.dataset?.homeWidget).map((el) => el.dataset.homeWidget);
  const lowerOrder = byDataset(root, "homeBoardGrid", "lower").children.filter((el) => el.dataset?.homeWidget).map((el) => el.dataset.homeWidget);
  assert.equal(upperOrder[0], "hero");
  assert.ok(upperOrder.includes("agents") && upperOrder.includes("gpu") && upperOrder.includes("devices"));
  assert.equal(upperOrder.includes("feed"), false, "feed lives in its own exclusive full-width band");
  assert.ok(lowerOrder.includes("pipeline") && lowerOrder.includes("team") && lowerOrder.includes("due"));
  const hero = byDataset(root, "homeWidget", "hero");
  const gpu = byDataset(root, "homeWidget", "gpu");
  const feed = byDataset(root, "homeWidget", "feed");
  assert.equal(hero.style.gridColumn, "1 / span 7");
  assert.equal(hero.dataset.widgetX, "0");
  assert.equal(hero.dataset.widgetY, "0");
  assert.equal(gpu.dataset.widgetX, "4");
  assert.equal(gpu.dataset.widgetW, "4");
  assert.equal(feed.dataset.widgetW, "12");
  // Edit mode starts off; toolbar hidden, no guides, no menu/resize active.
  assert.equal(controller.isEditing(), false);
  assert.equal(byDataset(root, "homeBoardToolbar", "1").hidden, true);
  assert.equal(byDataset(root, "homeBoardGrid", "upper").classList.contains("is-editing"), false);
  controller.toggleEdit();
  assert.equal(controller.isEditing(), true);
  assert.equal(byDataset(root, "homeBoardToolbar", "1").hidden, false);
  assert.equal(byDataset(root, "homeBoardGrid", "upper").classList.contains("is-editing"), true);
  assert.equal(hero.getAttribute("tabindex"), "0");
  // Built-in onboarding banners (starter / checklist) stay full-width in normal view
  // and are hidden + excluded from edit chrome/library during edit mode (D-0751).
  assert.equal(byDataset(root, "homeWidget", "starter").hidden, true);
  assert.equal(byDataset(root, "homeWidget", "checklist").hidden, true);
  assert.equal(byDataset(root, "homeWidgetMenu", "starter"), null);
  assert.equal(byDataset(root, "homeWidgetMenu", "checklist"), null);
  assert.equal(byDataset(root, "homeWidgetLibraryItem", "starter"), null);
  assert.equal(byDataset(root, "homeWidgetLibraryItem", "checklist"), null);
  controller.toggleEdit();
  assert.equal(hero.hasAttribute?.("tabindex") ?? false, false);
  assert.equal(byDataset(root, "homeWidget", "starter").hidden, false);
  assert.equal(byDataset(root, "homeWidget", "starter").dataset.renderW, "12");
  assert.equal(byDataset(root, "homeWidget", "checklist").hidden, false);
  assert.equal(byDataset(root, "homeWidget", "checklist").dataset.renderW, "12");
});

test("widget menu applies supported shapes, moves across zones, library adds lazily, presets & undo/redo work", async () => {
  const { controller, built, saved } = makeBoard();
  const root = controller.element;
  controller.toggleEdit();
  // Open hero menu and pick a supported full-width shape (12x3).
  byDataset(root, "homeWidgetMenu", "hero").click();
  const heroMenu = byDataset(root, "homeWidgetMenuPanel", "hero");
  assert.equal(heroMenu.hidden, false);
  const shapeFull = find(heroMenu, (el) => el.dataset?.homeWidgetShape === "12x3")[0];
  assert.ok(shapeFull);
  shapeFull.click();
  assert.equal(controller.layout().widgets.find((w) => w.id === "hero").w, 12);
  assert.equal(controller.layout().widgets.find((w) => w.id === "hero").h, 3);
  assert.equal(byDataset(root, "homeWidget", "hero").style.gridColumn, "1 / span 12");
  assert.equal(byDataset(root, "homeWidgetMenuPanel", "hero").hidden, true, "menu closes after action");
  assert.equal(byDataset(root, "homeBoardStatus", "1").textContent.length > 0, true);
  // Undo / redo.
  assert.equal(byDataset(root, "homeBoardUndo", "1").disabled, false);
  byDataset(root, "homeBoardUndo", "1").click();
  assert.equal(controller.layout().widgets.find((w) => w.id === "hero").w, 7);
  assert.equal(byDataset(root, "homeBoardRedo", "1").disabled, false);
  byDataset(root, "homeBoardRedo", "1").click();
  assert.equal(controller.layout().widgets.find((w) => w.id === "hero").w, 12);
  // Cross-zone move via menu (pipeline lower -> upper -> lower).
  byDataset(root, "homeWidgetMenu", "pipeline").click();
  const toUpper = find(byDataset(root, "homeWidgetMenuPanel", "pipeline"), (el) => el.dataset?.homeWidgetZoneMove === "upper")[0];
  assert.ok(toUpper);
  toUpper.click();
  assert.equal(model.homeWidgetZone(controller.layout(), "pipeline"), "upper");
  assert.equal(byDataset(root, "homeWidget", "pipeline").parentNode, byDataset(root, "homeBoardGrid", "upper"));
  // Library lists every widget; adding hidden cost_budget builds it lazily.
  assert.equal(built.includes("cost_budget"), false);
  controller.setLibraryOpen(true);
  assert.equal(byDataset(root, "homeWidgetLibrary", "1").hidden, false);
  const addCost = byDataset(root, "homeWidgetAdd", "cost_budget");
  assert.equal(addCost.disabled, false);
  addCost.click();
  assert.equal(controller.layout().widgets.find((w) => w.id === "cost_budget").hidden, false);
  assert.equal(byDataset(root, "homeWidget", "cost_budget") !== null, true);
  assert.ok(built.includes("cost_budget"));
  assert.equal(byDataset(root, "homeWidgetAdd", "cost_budget").disabled, true);
  assert.equal(byDataset(root, "homeWidgetAdd", "hero").disabled, true);
  // Remove cost_budget again through its menu.
  byDataset(root, "homeWidgetMenu", "cost_budget").click();
  const removeBtn = byDataset(root, "homeWidgetRemove", "cost_budget");
  assert.equal(removeBtn.disabled, false);
  removeBtn.click();
  assert.equal(controller.layout().widgets.find((w) => w.id === "cost_budget").hidden, true);
  assert.equal(byDataset(root, "homeWidget", "cost_budget"), null);
  // Exclusive feed band has no remove button and stays full-width.
  assert.equal(byDataset(root, "homeWidgetMenu", "feed"), null);
  assert.equal(byDataset(root, "homeWidget", "feed").dataset.widgetW, "12");
  // syncFeedMode keeps in-memory feed choice synced so edits never revert it.
  controller.syncFeedMode("waterfall", "full");
  assert.equal(controller.layout().feed.full, "waterfall");
  // Presets: compact hides most, original restores default.
  byDataset(root, "homeBoardPreset", "compact").click();
  assert.equal(model.activePreset(controller.layout()), "compact");
  assert.equal(byDataset(root, "homeWidget", "agents"), null);
  assert.ok(byDataset(root, "homeWidget", "hero"));
  byDataset(root, "homeBoardPreset", "original").click();
  assert.equal(model.activePreset(controller.layout()), "original");
  assert.ok(byDataset(root, "homeWidget", "agents"));
  // Debounced save + flushSave.
  byDataset(root, "homeBoardReset", "1").click();
  controller.applyPreset("current");
  assert.equal(model.activePreset(controller.layout()), "current");
  assert.equal(byDataset(root, "homeWidget", "cost_budget") !== null, true, "current shows cost budget");
  const before = saved.length;
  controller.flushSave();
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.ok(saved.length > before);
  assert.equal(saved.at(-1).v, 2);
  assert.match(byDataset(root, "homeBoardStatus", "1").textContent, /Saved/);
  byDataset(root, "homeBoardDone", "1").click();
  assert.equal(controller.isEditing(), false);
});

test("board CSS has dual-zone 12-col grids, restored hero styles, container queries, opaque menus and resize ghost", async () => {
  const css = await readFile(new URL("../../ark_studio/web/css/home-layout.css", import.meta.url), "utf8");
  assert.match(css, /\.hw-board-grid\.hw-zone-grid\s*\{[^}]*grid-template-columns:\s*repeat\(12,\s*minmax\(0,\s*1fr\)\)/);
  assert.match(css, /\.hw-board-grid\.is-editing\s*\{[^}]*background-image:[\s\S]*?linear-gradient\(to bottom/);
  assert.match(css, /\.hw-widget\[data-home-widget="hero"\]\s+\.hw-widget-body\s*>\s*\.hero/);
  assert.match(css, /\.hw-widget\.is-self-hidden\s*>\s*\.hw-widget-bar/);
  assert.match(css, /\.hw-zone\.has-menu-open/);
  assert.match(css, /\.hw-resize-ghost\s*\{[^}]*z-index:\s*45/);
  assert.match(css, /\.hw-toggle-btn\[aria-pressed="true"\]/);
  assert.match(css, /\.hw-board\.is-no-height-fill\s+\.hw-board-grid\.hw-zone-grid\s*\{[^}]*align-items:\s*start/);
  assert.match(css, /\.hw-board\.is-no-height-fill\s+\.hw-widget\.is-2d-span\[data-height-mode="scroll"\]\s*\{[^}]*height:\s*var\(--hw-scroll-h/);
  assert.match(css, /\.hw-board:not\(\.is-no-height-fill\)\s+\.hw-widget\[data-home-widget="quota_health"\]\s+\.hw-quota-strip\s*\{[^}]*flex:\s*1 1 auto;[^}]*justify-content:\s*center/);
  assert.match(css, /\.hw-board:not\(\.is-no-height-fill\)\s+\.hw-widget\[data-home-widget="cost_budget"\]\s+\.cost-widget-card\s*\{[^}]*flex:\s*1 1 auto/);
  assert.match(css, /@container hw-tile/);
  assert.match(css, /\.hw-widget-resize::after/);
  assert.match(css, /@media \(max-width: 760px\)\s*\{[\s\S]*?\.hw-board-grid\.hw-zone-grid\s*\{[^}]*display:\s*flex;[^}]*flex-direction:\s*column/);
});

test("live resize ghost shows height cells during drag before pointerup and menu elevates its zone", () => {
  const winListeners = new Map();
  const prevAdd = globalThis.window.addEventListener;
  const prevRem = globalThis.window.removeEventListener;
  globalThis.window.addEventListener = (type, fn) => {
    if (!winListeners.has(type)) winListeners.set(type, []);
    winListeners.get(type).push(fn);
  };
  globalThis.window.removeEventListener = (type, fn) => {
    if (winListeners.has(type)) winListeners.set(type, winListeners.get(type).filter((f) => f !== fn));
  };
  try {
    const { controller } = makeBoard();
    const root = controller.element;
    controller.toggleEdit();
    // Opening a menu elevates its zone above the Feed band.
    const upperZone = byDataset(root, "homeZone", "upper");
    byDataset(root, "homeWidgetMenu", "quota_health").click();
    assert.equal(upperZone.classList.contains("has-menu-open"), true);
    controller.closeMenu();
    assert.equal(upperZone.classList.contains("has-menu-open"), false);

    // Resizing a flow widget (hero) shows live height-cell ghost BEFORE pointerup.
    const resizeHandle = byDataset(root, "homeWidgetResize", "hero");
    const ghost = byDataset(root, "homeResizeGhost", "hero");
    const badge = byDataset(root, "homeSizeBadge", "hero");
    assert.equal(ghost.hidden, true);
    const downFn = resizeHandle.listeners.get("pointerdown")[0];
    downFn({ button: 0, clientX: 700, clientY: 260, preventDefault: noop, stopPropagation: noop });
    assert.equal(ghost.hidden, false, "resize ghost appears immediately on pointerdown");
    assert.equal(ghost.dataset.resizeCells, "7×4");
    for (const fn of [...(winListeners.get("pointermove") || [])]) fn({ clientX: 700, clientY: 340 });
    assert.equal(ghost.hidden, false);
    assert.equal(ghost.dataset.resizeCells, "7×5", "resize ghost updates height cells live on pointermove");
    assert.match(badge.textContent, /7×5/);
    for (const fn of [...(winListeners.get("pointerup") || [])]) fn({ type: "pointerup" });
    assert.equal(ghost.hidden, true, "resize ghost hides on pointerup");
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").h, 5);
    // Custom W x H input in widget menu applies arbitrary clamped sizes.
    byDataset(root, "homeWidgetMenu", "hero").click();
    const wIn = byDataset(root, "homeWidgetCustomW", "hero");
    const hIn = byDataset(root, "homeWidgetCustomH", "hero");
    wIn.value = "8";
    hIn.value = "3";
    byDataset(root, "homeWidgetCustomApply", "hero").click();
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").w, 8);
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").h, 3);
  } finally {
    globalThis.window.addEventListener = prevAdd;
    globalThis.window.removeEventListener = prevRem;
  }
});

test("width-fill and height-fill toolbar toggles update aria-pressed, board classes, grid columns, undo/redo, and save", async () => {
  const { controller, saved } = makeBoard();
  const root = controller.element;
  controller.toggleEdit();

  const widthBtn = byDataset(root, "homeBoardToggle", "autoFillWidth");
  const heightBtn = byDataset(root, "homeBoardToggle", "autoFillHeight");
  assert.ok(widthBtn, "width fill toggle button exists in toolbar");
  assert.ok(heightBtn, "height fill toggle button exists in toolbar");
  assert.equal(widthBtn.getAttribute("aria-pressed"), "true");
  assert.equal(heightBtn.getAttribute("aria-pressed"), "true");
  assert.equal(root.classList.contains("is-no-height-fill"), false);

  // Remove devices so agents + gpu form a partial 4+4 row: stretched to 6+6 when width-fill is on.
  controller.removeWidget("devices");
  assert.equal(byDataset(root, "homeWidget", "agents").style.gridColumn, "1 / span 6");
  assert.equal(byDataset(root, "homeWidget", "gpu").style.gridColumn, "7 / span 6");

  // Click width-fill toggle OFF -> keeps exact 4+4 columns.
  widthBtn.click();
  assert.equal(controller.layout().autoFillWidth, false);
  assert.equal(widthBtn.getAttribute("aria-pressed"), "false");
  assert.equal(root.dataset.autoFillWidth, "0");
  assert.equal(byDataset(root, "homeWidget", "agents").style.gridColumn, "1 / span 4");
  assert.equal(byDataset(root, "homeWidget", "gpu").style.gridColumn, "5 / span 4");

  // Click height-fill toggle OFF -> adds .is-no-height-fill on board.
  heightBtn.click();
  assert.equal(controller.layout().autoFillHeight, false);
  assert.equal(heightBtn.getAttribute("aria-pressed"), "false");
  assert.equal(root.dataset.autoFillHeight, "0");
  assert.equal(root.classList.contains("is-no-height-fill"), true);

  // Undo restores height-fill ON while keeping width-fill OFF; redo flips height-fill OFF again.
  byDataset(root, "homeBoardUndo", "1").click();
  assert.equal(controller.layout().autoFillHeight, true);
  assert.equal(controller.layout().autoFillWidth, false);
  assert.equal(heightBtn.getAttribute("aria-pressed"), "true");
  assert.equal(root.classList.contains("is-no-height-fill"), false);

  byDataset(root, "homeBoardRedo", "1").click();
  assert.equal(controller.layout().autoFillHeight, false);
  assert.equal(heightBtn.getAttribute("aria-pressed"), "false");
  assert.equal(root.classList.contains("is-no-height-fill"), true);

  // Flush save persists both fill flags.
  const before = saved.length;
  controller.flushSave();
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.ok(saved.length > before);
  assert.equal(saved.at(-1).autoFillWidth, false);
  assert.equal(saved.at(-1).autoFillHeight, false);
});

test("T-0961: default-height flow strips omit --hw-flow-min-h across height-fill toggles, while explicit enlargement sets it", () => {
  const winListeners = new Map();
  const prevAdd = globalThis.window.addEventListener;
  const prevRem = globalThis.window.removeEventListener;
  globalThis.window.addEventListener = (type, fn) => {
    if (!winListeners.has(type)) winListeners.set(type, []);
    winListeners.get(type).push(fn);
  };
  globalThis.window.removeEventListener = (type, fn) => {
    if (winListeners.has(type)) winListeners.set(type, winListeners.get(type).filter((f) => f !== fn));
  };
  try {
    const { controller } = makeBoard();
    const root = controller.element;
    const quotaEl = () => byDataset(root, "homeWidget", "quota_health");
    const costEl = () => byDataset(root, "homeWidget", "cost_budget");

    // Default layout: quota_health at h=2 (== def.h) has no --hw-flow-min-h.
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");

    // Add cost_budget (default h=2 == def.h): also has no --hw-flow-min-h.
    controller.toggleEdit();
    controller.addWidget("cost_budget");
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
    assert.equal(costEl().style.getPropertyValue("--hw-flow-min-h"), "");

    // Toggle height-fill OFF -> ON: persisted custom layout still has h=2, no --hw-flow-min-h.
    const heightBtn = byDataset(root, "homeBoardToggle", "autoFillHeight");
    heightBtn.click();
    assert.equal(controller.layout().autoFillHeight, false);
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
    assert.equal(costEl().style.getPropertyValue("--hw-flow-min-h"), "");

    heightBtn.click();
    assert.equal(controller.layout().autoFillHeight, true);
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
    assert.equal(costEl().style.getPropertyValue("--hw-flow-min-h"), "");

    // Explicitly enlarge quota_health to h=3 (> def.h=2): sets --hw-flow-min-h to 192px.
    controller.resizeWidget("quota_health", 12, 3);
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "192px");

    // Resize quota_health back to default h=2: removes --hw-flow-min-h.
    controller.resizeWidget("quota_health", 12, 2);
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");

    // Live drag resize matches release behavior without jump: h=3 sets 192px, dragging back to h=2 clears it.
    const resizeHandle = byDataset(root, "homeWidgetResize", "quota_health");
    const downFn = resizeHandle.listeners.get("pointerdown")[0];
    downFn({ button: 0, clientX: 1200, clientY: 124, preventDefault: noop, stopPropagation: noop });
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
    for (const fn of [...(winListeners.get("pointermove") || [])]) fn({ clientX: 1200, clientY: 200 });
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "192px");
    for (const fn of [...(winListeners.get("pointermove") || [])]) fn({ clientX: 1200, clientY: 124 });
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
    for (const fn of [...(winListeners.get("pointerup") || [])]) fn({ type: "pointerup" });
    assert.equal(quotaEl().style.getPropertyValue("--hw-flow-min-h"), "");
  } finally {
    globalThis.window.addEventListener = prevAdd;
    globalThis.window.removeEventListener = prevRem;
  }
});

function installPointerHarness() {
  const winListeners = new Map();
  const docListeners = new Map();
  const prevWinAdd = globalThis.window.addEventListener;
  const prevWinRem = globalThis.window.removeEventListener;
  const prevDocAdd = globalThis.document.addEventListener;
  const prevDocRem = globalThis.document.removeEventListener;
  globalThis.window.addEventListener = (type, fn) => {
    if (!winListeners.has(type)) winListeners.set(type, []);
    winListeners.get(type).push(fn);
  };
  globalThis.window.removeEventListener = (type, fn) => {
    if (winListeners.has(type)) winListeners.set(type, winListeners.get(type).filter((f) => f !== fn));
  };
  globalThis.document.addEventListener = (type, fn) => {
    if (!docListeners.has(type)) docListeners.set(type, []);
    docListeners.get(type).push(fn);
  };
  globalThis.document.removeEventListener = (type, fn) => {
    if (docListeners.has(type)) docListeners.set(type, docListeners.get(type).filter((f) => f !== fn));
  };
  const emitWin = (type, ev) => { for (const fn of [...(winListeners.get(type) || [])]) fn(ev); };
  const restore = () => {
    globalThis.window.addEventListener = prevWinAdd;
    globalThis.window.removeEventListener = prevWinRem;
    globalThis.document.addEventListener = prevDocAdd;
    globalThis.document.removeEventListener = prevDocRem;
  };
  return { emitWin, restore, winListeners };
}

function assignBoardRects(root, { feedTop = 520, feedHeight = 1200, boardWidth = 1200 } = {}) {
  const mk = (left, top, width, height) => ({ left, top, right: left + width, bottom: top + height, width, height });
  root._rect = mk(0, 0, boardWidth, feedTop + feedHeight + 600);
  const colW = boardWidth / 12;
  const upperGrid = byDataset(root, "homeBoardGrid", "upper");
  const lowerGrid = byDataset(root, "homeBoardGrid", "lower");
  const feedSlot = byDataset(root, "homeFeedBand", "1");
  upperGrid._rect = mk(0, 0, boardWidth, feedTop - 20);
  feedSlot._rect = mk(0, feedTop, boardWidth, feedHeight);
  lowerGrid._rect = mk(0, feedTop + feedHeight + 12, boardWidth, 420);

  const placeZoneRects = (grid, baseTop) => {
    for (const child of grid.children) {
      if (!child.dataset?.homeWidget || child.hidden) continue;
      const colMatch = /^(\d+)\s*\/\s*span\s+(\d+)$/.exec(child.style.gridColumn || "");
      const row = Number(child.dataset.renderRow || 0);
      const x = colMatch ? Number(colMatch[1]) - 1 : 0;
      const w = colMatch ? Number(colMatch[2]) : 12;
      child._rect = mk(x * colW, baseTop + row * 160, w * colW, 148);
    }
  };
  placeZoneRects(upperGrid, 0);
  placeZoneRects(lowerGrid, feedTop + feedHeight + 12);
}

test("T-0980 pointer drag: whole-card grab, 4px threshold, live sibling reflow BEFORE pointerup, WYSIWYG commit, undo/redo", () => {
  const harness = installPointerHarness();
  try {
    const { controller } = makeBoard();
    const root = controller.element;
    controller.toggleEdit();
    assignBoardRects(root);

    const hero = byDataset(root, "homeWidget", "hero");
    const heroBody = byDataset(root, "homeWidgetBody", "hero");
    const pulse = byDataset(root, "homeWidget", "pulse");
    const upperPreview = byDataset(root, "homeDropPreview", "upper");
    const downFn = hero.listeners.get("pointerdown")[0];
    assert.ok(downFn, "pointerdown is bound on entire widget wrapper");

    // Clicking menu button inside widget must NOT start drag.
    const menuBtn = byDataset(root, "homeWidgetMenu", "hero");
    downFn({ button: 0, pointerId: 1, clientX: 50, clientY: 50, target: menuBtn, currentTarget: hero, preventDefault: noop });
    harness.emitWin("pointermove", { clientX: 900, clientY: 50 });
    assert.equal(hero.classList.contains("is-dragging"), false);

    // Dragging from card BODY starts drag only after 4px threshold.
    downFn({ button: 0, pointerId: 7, clientX: 100, clientY: 70, target: heroBody, currentTarget: hero, preventDefault: noop });
    harness.emitWin("pointermove", { clientX: 102, clientY: 71 });
    assert.equal(hero.classList.contains("is-dragging"), false, "< 4px movement stays idle");
    assert.equal(docBody.classList.contains("hw-is-dragging"), false);

    // Move onto right half of pulse (x=1050, y=74) -> live reflow BEFORE pointerup!
    harness.emitWin("pointermove", { clientX: 1050, clientY: 74 });
    assert.equal(hero.classList.contains("is-dragging"), true);
    assert.equal(hero._capturedPointer, 7, "pointer capture acquired");
    assert.equal(docBody.classList.contains("hw-is-dragging"), true);
    assert.match(hero.style.transform, /translate3d\(.*scale\(1\.015\)/);
    assert.equal(pulse.style.gridColumn, "1 / span 5", "pulse shifts left LIVE before pointerup");
    assert.equal(upperPreview.hidden, false, "drop preview is visible in upper grid");
    assert.equal(upperPreview.style.gridColumn, "6 / span 7", "drop preview aligns to hero projected slot");
    assert.equal(upperPreview.style.gridRow, "1 / span 1");

    // scheduleRelayout() mid-drag must NOT clobber live preview state!
    controller.scheduleRelayout();
    controller.relayout();
    assert.equal(pulse.style.gridColumn, "1 / span 5", "scheduleRelayout guarded during drag");
    assert.equal(upperPreview.hidden, false);

    // Release -> exact WYSIWYG commit, cleanup, undo/redo works.
    harness.emitWin("pointerup", { type: "pointerup" });
    assert.equal(hero.classList.contains("is-dragging"), false);
    assert.equal(docBody.classList.contains("hw-is-dragging"), false);
    assert.equal(upperPreview.hidden, true);
    assert.equal(controller.layout().widgets.find((w) => w.id === "pulse").x, 0);
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").x, 5);
    assert.equal(pulse.style.gridColumn, "1 / span 5");
    assert.equal(hero.style.gridColumn, "6 / span 7");

    controller.undo();
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").x, 0);
    assert.equal(controller.layout().widgets.find((w) => w.id === "pulse").x, 7);
    controller.redo();
    assert.equal(controller.layout().widgets.find((w) => w.id === "hero").x, 5);
  } finally {
    harness.restore();
  }
});

test("T-0980 pointer drag: downward drop of pipeline below due row commits without snap-back, Escape cancels cleanly, cross-Feed threshold & sidebar-narrow desktop drag work", async () => {
  const harness = installPointerHarness();
  try {
    const { controller } = makeBoard();
    const root = controller.element;
    controller.toggleEdit();

    // 1. Desktop sidebar-narrow width (boardWidth=620 <= 680, viewport matchMedia max-width:760px is FALSE)
    //    MUST still allow dragging!
    assignBoardRects(root, { feedTop: 520, feedHeight: 1200, boardWidth: 620 });
    const pipeline = byDataset(root, "homeWidget", "pipeline");
    const team = byDataset(root, "homeWidget", "team");
    const due = byDataset(root, "homeWidget", "due");
    const lowerPreview = byDataset(root, "homeDropPreview", "lower");
    const pipeDown = pipeline.listeners.get("pointerdown")[0];
    const lowerTop = 520 + 1200 + 12;

    // Drag pipeline from row 0 (y=lowerTop+70) down to bottom half of due row (y=lowerTop+160+120).
    // At 620px desktop-with-sidebars width, due/research/support/activity wrap 2+2 (rows 2 & 3),
    // so pipeline projects onto row 4 below them.
    pipeDown({ button: 0, pointerId: 2, clientX: 100, clientY: lowerTop + 70, target: pipeline, currentTarget: pipeline, preventDefault: noop });
    harness.emitWin("pointermove", { clientX: 100, clientY: lowerTop + 160 + 120 });
    assert.equal(pipeline.classList.contains("is-dragging"), true, "desktop sidebar-narrow container stays draggable");
    assert.equal(team.style.gridColumn, "1 / span 12", "team expands cleanly on row 1 during live preview");
    assert.equal(team.style.gridRow, "1 / span 1");
    assert.equal(due.style.gridRow, "2 / span 1");
    assert.equal(lowerPreview.hidden, false);
    assert.equal(lowerPreview.style.gridRow, "4 / span 1", "drop preview occupies row 4 below wrapped 2+2 due/support rows");

    harness.emitWin("pointerup", { type: "pointerup" });
    const afterPipe = controller.layout();
    const wPipe = afterPipe.widgets.find((w) => w.id === "pipeline");
    const wDue = afterPipe.widgets.find((w) => w.id === "due");
    const wTeam = afterPipe.widgets.find((w) => w.id === "team");
    assert.ok(wPipe.y >= wDue.y + wDue.h, "pipeline stays below due row after pointerup (zero snap-back)");
    assert.ok(wTeam.y < wDue.y, "team stays above due row");

    // On mobile viewport (matchMedia max-width: 760px === true), dragging is disabled to match CSS.
    const prevMM = globalThis.window.matchMedia;
    globalThis.window.matchMedia = (q) => ({ matches: q.includes("760px"), addEventListener: noop, removeEventListener: noop });
    try {
      pipeDown({ button: 0, pointerId: 9, clientX: 100, clientY: lowerTop + 70, target: pipeline, currentTarget: pipeline, preventDefault: noop });
      harness.emitWin("pointermove", { clientX: 100, clientY: lowerTop + 300 });
      assert.equal(pipeline.classList.contains("is-dragging"), false, "mobile <= 760px disables pointer drag");
    } finally {
      globalThis.window.matchMedia = prevMM;
    }

    // 2. Escape cancels drag and restores baseLayout cleanly without pushing undo history.
    assignBoardRects(root, { feedTop: 520, feedHeight: 1200, boardWidth: 1200 });
    const historyBefore = controller.history().past.length;
    const hero = byDataset(root, "homeWidget", "hero");
    const pulse = byDataset(root, "homeWidget", "pulse");
    const heroDown = hero.listeners.get("pointerdown")[0];
    heroDown({ button: 0, pointerId: 3, clientX: 100, clientY: 70, target: hero, currentTarget: hero, preventDefault: noop });
    harness.emitWin("pointermove", { clientX: 1050, clientY: 74 });
    assert.equal(pulse.style.gridColumn, "1 / span 5");
    harness.emitWin("keydown", { key: "Escape", preventDefault: noop, stopPropagation: noop });
    assert.equal(hero.classList.contains("is-dragging"), false);
    assert.equal(docBody.classList.contains("hw-is-dragging"), false);
    assert.equal(pulse.style.gridColumn, "8 / span 5", "Escape restores pulse to original slot");
    assert.equal(controller.history().past.length, historyBefore, "Escape does not commit history");

    // 3. Cross-Feed threshold = min(feedHeight / 2, 160px):
    //    With feedTop=520, feedHeight=1200, dragging agents to clientY=690 (170px into feed, well above feedMidY=1120)
    //    immediately targets lower zone!
    const agents = byDataset(root, "homeWidget", "agents");
    const agentsDown = agents.listeners.get("pointerdown")[0];
    agentsDown({ button: 0, pointerId: 4, clientX: 100, clientY: 220, target: agents, currentTarget: agents, preventDefault: noop });
    harness.emitWin("pointermove", { clientX: 100, clientY: 690 });
    assert.equal(lowerPreview.hidden, false, "crossing 160px into tall Feed activates lower zone preview");
    assert.equal(lowerPreview.style.gridRow, "1 / span 1");
    harness.emitWin("pointerup", { type: "pointerup" });
    assert.equal(model.homeWidgetZone(controller.layout(), "agents"), "lower");

    // 4. CSS & app.js guards exist.
    const css = await readFile(new URL("../../ark_studio/web/css/home-layout.css", import.meta.url), "utf8");
    assert.match(css, /body\.hw-is-dragging/);
    assert.match(css, /\.hw-board\.is-editing\s+\.hw-widget:not\(\.is-exclusive-band\):not\(\.is-builtin-banner\)\s*>\s*\.hw-widget-body\s*\{[^}]*pointer-events:\s*none/);
    assert.match(css, /@media\s*\(prefers-reduced-motion:\s*reduce\)/);
    const appJs = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
    assert.match(appJs, /\.hw-board\.is-editing,\s*\.hw-widget\.is-dragging,\s*\.hw-widget\.is-resizing/);
  } finally {
    harness.restore();
  }
});
