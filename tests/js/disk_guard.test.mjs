// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import test from "node:test";

class FakeNode {
  constructor(tag = "") {
    this.tagName = tag.toUpperCase();
    this.children = [];
    this.attrs = new Map();
    this.listeners = new Map();
    this.dataset = {};
    this.parentNode = null;
    this.className = "";
    this.textContent = "";
    const classes = new Set();
    this.classList = {
      add: (...names) => names.forEach((n) => classes.add(n)),
      remove: (...names) => names.forEach((n) => classes.delete(n)),
      toggle: (n, force) => (force === undefined ? (classes.has(n) ? (classes.delete(n), false) : (classes.add(n), true)) : (force ? (classes.add(n), true) : (classes.delete(n), false))),
      contains: (n) => classes.has(n),
    };
  }
  setAttribute(k, v) {
    this.attrs.set(k, String(v));
    if (k === "id") this.id = String(v);
  }
  getAttribute(k) { return this.attrs.has(k) ? this.attrs.get(k) : null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  click() {
    for (const fn of this.listeners.get("click") || []) fn({ target: this });
  }
  appendChild(child) {
    if (child && typeof child === "object") child.parentNode = this;
    this.children.push(child);
    return child;
  }
  prepend(child) {
    if (child && typeof child === "object") child.parentNode = this;
    this.children.unshift(child);
  }
  remove() {
    if (!this.parentNode) return;
    const idx = this.parentNode.children.indexOf(this);
    if (idx >= 0) this.parentNode.children.splice(idx, 1);
    this.parentNode = null;
  }
  find(pred) {
    if (pred(this)) return this;
    for (const c of this.children) {
      if (c && typeof c.find === "function") {
        const hit = c.find(pred);
        if (hit) return hit;
      }
    }
    return null;
  }
  textAll() {
    if (this.tagName === "#TEXT") return this.textContent;
    if (this.children.length === 0) return this.textContent || "";
    return this.children.map((c) => (typeof c === "string" ? c : c.textAll?.() || "")).join("");
  }
}

function makeEnv() {
  const documentElement = new FakeNode("html");
  const body = new FakeNode("body");
  const doc = {
    documentElement,
    body,
    createElement: (tag) => new FakeNode(tag),
    createTextNode: (text) => {
      const n = new FakeNode("#text");
      n.textContent = String(text);
      return n;
    },
    getElementById: (id) => body.find((n) => n.id === id),
  };
  const store = new Map();
  const storage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => { store.set(k, String(v)); },
    removeItem: (k) => { store.delete(k); },
  };
  globalThis.Node = FakeNode;
  globalThis.document = doc;
  globalThis.sessionStorage = storage;
  return { doc, storage };
}

globalThis.window = globalThis;
globalThis.location = new URL("https://ark.test/");
if (!globalThis.navigator) Object.defineProperty(globalThis, "navigator", { value: { language: "en" }, configurable: true });
const fakeLocal = new Map();
globalThis.localStorage = {
  getItem: (k) => (fakeLocal.has(k) ? fakeLocal.get(k) : null),
  setItem: (k, v) => { fakeLocal.set(k, String(v)); },
  removeItem: (k) => { fakeLocal.delete(k); },
};
makeEnv();

const {
  formatFreeGiB,
  applyDiskGuardStatus,
  pollDiskGuard,
  installDiskGuard,
  resetDiskGuardState,
} = await import("../../ark_studio/web/js/disk-guard.js");

const GIB = 1024 ** 3;

test("formatFreeGiB formats GiB and MiB cleanly", () => {
  assert.equal(formatFreeGiB(15.25 * GIB), "15.3 GiB");
  assert.equal(formatFreeGiB(512 * 1024 * 1024), "512 MiB");
  assert.equal(formatFreeGiB(-1), "");
});

test("ok, warn (with dismissal), critical escalation, and recovery updates", () => {
  const { doc, storage } = makeEnv();
  resetDiskGuardState();

  // ok -> no banner
  assert.equal(applyDiskGuardStatus({ level: "ok", min_free_bytes: 50 * GIB }, { doc, storage }), false);
  assert.equal(doc.getElementById("ark-disk-guard-banner"), null);
  assert.equal(doc.documentElement.classList.contains("ark-disk-guard-banner"), false);

  // warn -> amber banner with GiB readout and close button
  assert.equal(applyDiskGuardStatus({ level: "warn", min_free_bytes: 15.5 * GIB }, { doc, storage }), true);
  let banner = doc.getElementById("ark-disk-guard-banner");
  assert.ok(banner, "warn banner rendered");
  assert.equal(banner.getAttribute("data-level"), "warn");
  assert.equal(banner.getAttribute("role"), "status");
  assert.ok(banner.textAll().includes("15.5 GiB"), `expected 15.5 GiB in ${banner.textAll()}`);
  assert.equal(doc.documentElement.classList.contains("ark-disk-guard-warn"), true);

  // Dismiss warn for this session -> banner hides and stays hidden on repeated warn polls
  const closeBtn = banner.find((n) => n.tagName === "BUTTON");
  assert.ok(closeBtn, "warn banner has dismiss button");
  closeBtn.click();
  assert.equal(doc.getElementById("ark-disk-guard-banner"), null);
  assert.equal(applyDiskGuardStatus({ level: "warn", min_free_bytes: 14.2 * GIB }, { doc, storage }), false);
  assert.equal(doc.getElementById("ark-disk-guard-banner"), null);

  // Escalate to critical -> overrides dismissal, persistent red banner without close button
  assert.equal(applyDiskGuardStatus({ level: "critical", shedding: true, min_free_bytes: 4.2 * GIB }, { doc, storage }), true);
  banner = doc.getElementById("ark-disk-guard-banner");
  assert.ok(banner, "critical banner rendered");
  assert.equal(banner.getAttribute("data-level"), "critical");
  assert.equal(banner.getAttribute("role"), "alert");
  assert.ok(banner.textAll().includes("4.2 GiB"), `expected 4.2 GiB in ${banner.textAll()}`);
  assert.equal(banner.find((n) => n.tagName === "BUTTON"), null, "critical banner stays persistent");
  assert.equal(doc.documentElement.classList.contains("ark-disk-guard-critical"), true);

  // Recover to ok -> removes banner and clears dismissal
  assert.equal(applyDiskGuardStatus({ level: "ok", min_free_bytes: 30 * GIB }, { doc, storage }), false);
  assert.equal(doc.getElementById("ark-disk-guard-banner"), null);
  assert.equal(doc.documentElement.classList.contains("ark-disk-guard-banner"), false);

  // Subsequent drop back to warn displays again
  assert.equal(applyDiskGuardStatus({ level: "warn", min_free_bytes: 18 * GIB }, { doc, storage }), true);
  assert.ok(doc.getElementById("ark-disk-guard-banner"));

  resetDiskGuardState();
});

test("pollDiskGuard and installDiskGuard fetch /api/system/disk-guard and update banner", async () => {
  const { doc, storage } = makeEnv();
  resetDiskGuardState();
  const seen = [];
  const fetcher = async (url) => {
    seen.push(url);
    return {
      ok: true,
      json: async () => ({ ok: true, level: "critical", shedding: true, min_free_bytes: 3.1 * GIB }),
    };
  };
  const stop = installDiskGuard({ pollMs: 0, fetcher, doc, storage });
  await pollDiskGuard({ fetcher, doc, storage });
  stop();
  assert.ok(seen.includes("./api/system/disk-guard"));
  const banner = doc.getElementById("ark-disk-guard-banner");
  assert.ok(banner && banner.getAttribute("data-level") === "critical");
  assert.ok(banner.textAll().includes("3.1 GiB"));
  resetDiskGuardState();
});

test("sw.js registers disk-guard assets and bumped CACHE_VERSION", () => {
  const swSrc = fs.readFileSync(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  assert.ok(swSrc.includes('"./js/disk-guard.js"'), "sw.js must cache ./js/disk-guard.js");
  assert.ok(swSrc.includes('"./css/disk-guard.css"'), "sw.js must cache ./css/disk-guard.css");
  const m = swSrc.match(/const CACHE_VERSION = "ark-shell-v(\d+)";/);
  assert.ok(m && Number(m[1]) >= 746, `expected CACHE_VERSION >= 746, got ${m?.[0]}`);
});
