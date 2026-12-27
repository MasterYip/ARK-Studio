// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for the Inspector floating tag picker popover (T-1021).
import test from "node:test";
import assert from "node:assert/strict";
import vm from "node:vm";
import { readFile } from "node:fs/promises";

const WEB = new URL("../../ark_studio/web/", import.meta.url);

class FakeNode {
  constructor(tag) {
    this.tagName = String(tag || "div").toUpperCase();
    this.children = [];
    this.parent = null;
    this.attrs = {};
    this.style = {};
    this.listeners = {};
    this.value = "";
    this.hidden = false;
    this.focused = false;
    this.classList = {
      _set: new Set(),
      add: (...c) => c.forEach((x) => this.classList._set.add(x)),
      remove: (...c) => c.forEach((x) => this.classList._set.delete(x)),
      contains: (c) => this.classList._set.has(c),
    };
  }
  get className() { return [...this.classList._set].join(" "); }
  set className(v) { this.classList._set = new Set(String(v || "").split(/\s+/).filter(Boolean)); }
  append(...nodes) { for (const n of nodes) this.appendChild(n); }
  appendChild(n) {
    if (typeof n === "string") n = { text: n, nodeType: 3, parent: this };
    if (n && typeof n === "object") { n.parent = this; this.children.push(n); }
    return n;
  }
  remove() {
    if (this.parent) this.parent.children = this.parent.children.filter((x) => x !== this);
    this.parent = null;
  }
  contains(target) {
    if (target === this) return true;
    return this.children.some((c) => typeof c.contains === "function" && c.contains(target));
  }
  focus() { this.focused = true; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  removeEventListener(type, fn) { this.listeners[type] = (this.listeners[type] || []).filter((f) => f !== fn); }
  emit(type, ev = {}) {
    const e = { type, target: this, currentTarget: this, preventDefault() {}, stopPropagation() {}, ...ev };
    for (const fn of [...(this.listeners[type] || [])]) fn(e);
  }
  getBoundingClientRect() { return { left: 120, top: 200, bottom: 228, right: 220, width: 100, height: 28 }; }
  findAll(pred) {
    const out = [];
    if (pred(this)) out.push(this);
    for (const c of this.children) if (typeof c.findAll === "function") out.push(...c.findAll(pred));
    return out;
  }
  get text() {
    return this.children.map((c) => (c.nodeType === 3 ? c.text : c.text || "")).join("");
  }
}

async function loadTagPicker() {
  const body = new FakeNode("body");
  const docListeners = {};
  const document = {
    body,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); },
    removeEventListener(type, fn) { docListeners[type] = (docListeners[type] || []).filter((f) => f !== fn); },
    emit(type, ev = {}) { for (const fn of [...(docListeners[type] || [])]) fn({ preventDefault() {}, stopPropagation() {}, ...ev }); },
  };
  const win = { innerWidth: 1280, innerHeight: 720, addEventListener() {}, removeEventListener() {} };
  const context = vm.createContext({ document, window: win, console, Array, Object, Set, Map, String, Number, Math });
  const domCore = new vm.SyntheticModule(["h", "clear"], function () {
    this.setExport("h", (tag, attrs, ...children) => {
      const el = new FakeNode(tag);
      if (attrs) {
        for (const [k, v] of Object.entries(attrs)) {
          if (v == null || v === false) continue;
          if (k === "class") el.className = v;
          else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
          else el.setAttribute(k, v);
        }
      }
      for (const ch of children.flat(Infinity)) if (ch != null && ch !== false) el.appendChild(ch);
      return el;
    });
    this.setExport("clear", (el) => { el.children = []; });
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () { this.setExport("t", (k) => k); }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () { this.setExport("icon", () => new FakeNode("svg")); }, { context });
  const markers = new vm.SyntheticModule(["isMarkerTag"], function () {
    this.setExport("isMarkerTag", (tag) => String(tag || "").startsWith("mark:"));
  }, { context });

  const mod = new vm.SourceTextModule(await readFile(new URL("js/tag-picker.js", WEB), "utf8"), { context });
  await mod.link((s) => ({ "./dom-core.js": domCore, "./i18n.js": i18n, "./icons.js": icons, "./markers.js": markers }[s]));
  await mod.evaluate();
  return { tp: mod.namespace, body, document };
}

test("tag-picker pure helpers filter reserved namespaces, exclude existing tags, and sort by frequency", async () => {
  const { tp } = await loadTagPicker();
  assert.equal(tp.isReservedTag("type:task"), true);
  assert.equal(tp.isReservedTag("status:done"), true);
  assert.equal(tp.isReservedTag("importance:p1"), true);
  assert.equal(tp.isReservedTag("mark:star"), true);
  assert.equal(tp.isReservedTag("area:analytics"), false);
  assert.equal(tp.isReservedTag("branch:核心体验"), false);

  const units = [
    { tags: ["type:task", "area:ui", "web", "mark:pin"] },
    { tags: ["status:open", "web", "desktop"] },
  ];
  assert.deepEqual([...tp.collectProjectTags(units, ["desktop"])], ["web", "area:ui"]);
  assert.deepEqual([...tp.filterTagSuggestions(["web", "area:ui", "backend"], "UI")], ["area:ui"]);
});

test("openTagPicker adds typed and suggested tags, rejects reserved namespaces, and closes on Esc or outside click", async () => {
  const { tp, body, document } = await loadTagPicker();
  const anchor = new FakeNode("button");
  const current = ["existing"];
  const added = [];
  const ctx = { S: { units: [{ tags: ["existing", "area:analytics", "web", "type:task"] }] } };

  const handle = tp.openTagPicker({
    anchor,
    ctx,
    getTags: () => current,
    onAdd: (v) => { current.push(v); added.push(v); },
  });
  assert.ok(handle);
  assert.equal(body.children.length, 1);
  const input = handle.el.findAll((el) => el.classList.contains("tag-picker-input"))[0];
  const hint = handle.el.findAll((el) => el.classList.contains("tag-picker-hint"))[0];
  assert.equal(input.focused, true);

  // Reserved tag rejected with error highlight
  input.value = "status:done";
  input.emit("keydown", { key: "Enter" });
  assert.equal(added.length, 0);
  assert.equal(hint.classList.contains("is-err"), true);

  // Valid tag added on Enter
  input.value = "branch:新路线,";
  input.emit("keydown", { key: "Enter" });
  assert.deepEqual(added, ["branch:新路线"]);
  assert.equal(input.value, "");
  assert.equal(hint.classList.contains("is-err"), false);

  // Clicking a suggestion chip adds it and removes it from suggestions
  const chips = handle.el.findAll((el) => el.classList.contains("tag-picker-chip"));
  assert.equal(chips.length, 2);
  chips[0].emit("click");
  assert.equal(added.length, 2);
  assert.equal(handle.el.findAll((el) => el.classList.contains("tag-picker-chip")).length, 1);

  // Pressing Escape closes popover and restores focus to anchor
  document.emit("keydown", { key: "Escape" });
  assert.equal(body.children.length, 0);
  assert.equal(anchor.focused, true);

  // Outside click closes popover
  tp.openTagPicker({ anchor, ctx, getTags: () => current, onAdd: () => {} });
  assert.equal(body.children.length, 1);
  document.emit("mousedown", { target: new FakeNode("div") });
  assert.equal(body.children.length, 0);
});

test("inspector removes inline tag-input and wires tag-picker across sw.js and index.html", async () => {
  const [inspector, indexHtml, sw] = await Promise.all([
    readFile(new URL("js/inspector.js", WEB), "utf8"),
    readFile(new URL("index.html", WEB), "utf8"),
    readFile(new URL("sw.js", WEB), "utf8"),
  ]);
  assert.doesNotMatch(inspector, /class:\s*"tag-input"/);
  assert.match(inspector, /openTagPicker\(/);
  assert.ok(indexHtml.includes("./css/tag-picker.css"));
  assert.ok(sw.includes("./css/tag-picker.css"));
  assert.ok(sw.includes("./js/tag-picker.js"));
});
