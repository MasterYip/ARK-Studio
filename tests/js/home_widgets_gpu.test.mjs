// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";

// Minimal DOM shim so home-widgets.js can be imported and rendered directly
// under plain `node --test` (no browser or experimental flags required).
class FakeNode {
  constructor() { this.children = []; }
}
class FakeText extends FakeNode {
  constructor(data) { super(); this.data = String(data); }
  get textContent() { return this.data; }
}
class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.className = "";
    this.dataset = {};
    this.attrs = {};
    this.style = { setProperty: (k, v) => { this.style[k] = v; } };
    this.listeners = new Map();
    this.classList = {
      add: (...cls) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) s.add(c);
        this.className = [...s].join(" ");
      },
      toggle: (c, force) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !s.has(c) : force) s.add(c);
        else s.delete(c);
        this.className = [...s].join(" ");
      },
    };
  }
  appendChild(child) { this.children.push(child); return child; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  set textContent(v) { this.children = v ? [new FakeText(v)] : []; }
  get textContent() { return this.children.map((c) => c.textContent || "").join(""); }
  set innerHTML(v) { this.children = v ? [new FakeText(v)] : []; }
  hasClass(cls) { return this.className.split(/\s+/).includes(cls); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) {
      if (c instanceof FakeElement) c.findAll(pred, out);
    }
    return out;
  }
}

const memStorage = new Map();
globalThis.Node = FakeNode;
globalThis.localStorage = {
  getItem: (k) => (memStorage.has(k) ? memStorage.get(k) : null),
  setItem: (k, v) => memStorage.set(k, String(v)),
  removeItem: (k) => memStorage.delete(k),
};
globalThis.window = {
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "" },
  addEventListener() {},
};
globalThis.location = globalThis.window.location;
globalThis.navigator = { language: "en-US" };
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: new FakeElement("html"),
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
};

const { runtimeCommandPanel } = await import("../../ark_studio/web/js/home-widgets.js");
const { setLang } = await import("../../ark_studio/web/js/i18n.js");
setLang("en");

function renderGpuCard(pulse, variant) {
  memStorage.clear();
  const key = "ark.homeWidgets:alice:p1";
  memStorage.set(key, JSON.stringify({ gpu: variant }));
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse,
    projectId: "p1",
    layout: "monitors",
  });
  const card = root.findAll((el) => el.hasClass("hw-gpu-card"))[0];
  assert.ok(card, "expected hw-gpu-card");
  return card;
}

test("errored GPU job renders with bad dot and Failed label in queue-list", () => {
  const card = renderGpuCard({
    health: "alert",
    gpu: {
      configured: true,
      enabled: true,
      running: 0,
      queued: 0,
      failed: 1,
      items: [{ id: "gpu_1", name: "train-oom", status: "errored", server_name: "srv-a", gpus: 1 }],
    },
  }, "queue-list");
  const row = card.findAll((el) => el.hasClass("hw-gpu-row"))[0];
  assert.ok(row, "expected gpu row for errored job");
  assert.ok(row.hasClass("state-bad"), `expected state-bad on errored row, got ${row.className}`);
  const tag = row.findAll((el) => el.hasClass("hw-state-tag"))[0];
  assert.equal(tag.textContent, "Failed");
  const pill = card.findAll((el) => el.hasClass("hw-count-pill"))[0];
  assert.ok(pill.hasClass("bad"), "header count pill should be bad when failed > 0");
});

test("gpu-slots and gpu-curve fall back cleanly to real probed project GPUs when ours=0", () => {
  const pulse = {
    health: "idle",
    gpu: {
      configured: true,
      enabled: true,
      running: 0,
      queued: 0,
      failed: 0,
      ours_gpus: 0,
      free_gpus: 1,
      total_gpus: 2,
      servers: [{
        id: "srv-a",
        name: "srv-a",
        ok: true,
        ours_gpus: 0,
        free_gpus: 1,
        total_gpus: 2,
        slots: [
          { index: 0, state: "free", free: true, ours: false, util_pct: 2, mem_pct: 4, mem_used_mb: 1024, mem_total_mb: 24576 },
          { index: 1, state: "busy", free: false, ours: false, util_pct: 92, mem_pct: 80, mem_used_mb: 19660, mem_total_mb: 24576 },
        ],
      }],
    },
  };

  // Header badge shows free/total ratio when ours_gpus == 0 and probed GPUs exist.
  const slotsCard = renderGpuCard(pulse, "gpu-slots");
  const badge = slotsCard.findAll((el) => el.hasClass("hw-count-pill"))[0];
  assert.ok(badge.textContent.includes("1/2 free"), `expected free ratio in badge, got ${badge.textContent}`);

  // gpu-slots shows real free + hot tiles instead of misleading empty state!
  assert.equal(slotsCard.findAll((el) => el.hasClass("hw-empty")).length, 0);
  const tiles = slotsCard.findAll((el) => el.hasClass("hw-slot-tile"));
  assert.equal(tiles.length, 2);
  assert.ok(tiles[0].hasClass("free"), `GPU 0 should be free: ${tiles[0].className}`);
  assert.ok(tiles[1].hasClass("hot"), `GPU 1 should be hot: ${tiles[1].className}`);

  // gpu-curve falls back to busy non-ARK card instead of misleading empty state!
  const barsCard = renderGpuCard(pulse, "gpu-curve");
  assert.equal(barsCard.findAll((el) => el.hasClass("hw-empty")).length, 0);
  const miniCards = barsCard.findAll((el) => el.hasClass("hw-gpu-mini-card"));
  assert.equal(miniCards.length, 1);
  assert.ok(miniCards[0].textContent.includes("G1"));
  assert.ok(!miniCards[0].hasClass("is-ours"));
});

test("gpu-slots and gpu-curve highlight ours GPUs when project jobs own cards", () => {
  const pulse = {
    health: "healthy",
    gpu: {
      configured: true,
      enabled: true,
      running: 1,
      queued: 0,
      failed: 0,
      ours_gpus: 1,
      free_gpus: 1,
      total_gpus: 2,
      servers: [{
        id: "srv-a",
        name: "srv-a",
        ok: true,
        occupied_by_us: true,
        ours_gpus: 1,
        free_gpus: 1,
        total_gpus: 2,
        slots: [
          { index: 0, state: "ours", free: false, ours: true, util_pct: 85, own_util_pct: 85, mem_pct: 70, own_mem_pct: 70, tasks: ["Train v2"] },
          { index: 1, state: "free", free: true, ours: false, util_pct: 0, mem_pct: 1 },
        ],
      }],
    },
  };
  const slotsCard = renderGpuCard(pulse, "gpu-slots");
  const tiles = slotsCard.findAll((el) => el.hasClass("hw-slot-tile"));
  assert.equal(tiles.length, 1);
  assert.ok(tiles[0].hasClass("ours"));
  assert.ok(slotsCard.findAll((el) => el.hasClass("hw-ours-badge")).length === 1);
});

test("gpu-panel manual Refresh triggers fresh probe before dashboard", () => {
  const src = fs.readFileSync(path.resolve("ark_studio/web/js/gpu-panel.js"), "utf8");
  assert.ok(src.includes("api.gpuProbe({ fresh: true })"), "manual Refresh should call api.gpuProbe({ fresh: true })");
});
