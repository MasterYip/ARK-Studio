// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/remote_worker_card.test.mjs
// Unit tests for multi-directory local computer bridge helpers (T-0260).
import assert from "node:assert/strict";
import { test } from "node:test";

// Minimal browser global shims so remote-worker-card.js (which imports dom/i18n/icons)
// can be imported directly under plain `node --test`.
globalThis.location ??= { search: "", origin: "http://localhost", href: "http://localhost/" };
globalThis.localStorage ??= { getItem: () => null, setItem() {} };
globalThis.document ??= {
  baseURI: "http://localhost/",
  documentElement: { lang: "", dataset: {}, setAttribute() {}, classList: { toggle() {}, add() {}, remove() {} } },
  createElement: () => ({ style: {} }),
  querySelector: () => null,
};
globalThis.window ??= globalThis;

const {
  normalizeWorkerDirs,
  mergeAddedDir,
  removeDirAt,
  isLocalWorker,
  patchBridgeDirs,
  markWorkerSelectChanged,
  isWorkerSelectClickThrough,
  runWorkerBridgeOp,
  broadcastWorkerBridge,
  subscribeWorkerBridge,
  createLocalWorkerSettingsPanel,
} = await import("../../ark_studio/web/js/remote-worker-card.js");
const { hasNextTurnChanges } = await import("../../ark_studio/web/js/session-model.js");

test("normalizeWorkerDirs handles multi-dir entries and dirs", () => {
  const res = normalizeWorkerDirs({
    running: true,
    workerId: "pc-abc",
    dir: "D:\\Work\\A",
    dirs: ["D:\\Work\\A\\", "D:\\Work\\B"],
    entries: [
      { dir: "D:\\Work\\A\\", workerId: "pc-abc", running: true },
      { dir: "D:\\Work\\B", workerId: "pc-abc-123456", running: false },
    ],
  });
  assert.deepEqual(res.dirs, ["D:\\Work\\A", "D:\\Work\\B"]);
  assert.deepEqual(res.entries, [
    { dir: "D:\\Work\\A", workerId: "pc-abc", running: true },
    { dir: "D:\\Work\\B", workerId: "pc-abc-123456", running: false },
  ]);
});

test("normalizeWorkerDirs supports legacy single-dir and defaultDir bridges", () => {
  const legacyRunning = normalizeWorkerDirs({
    running: true,
    workerId: "pc-old",
    dir: "/srv/dev/repo/",
    defaultDir: "/srv/dev",
  });
  assert.deepEqual(legacyRunning, {
    dirs: ["/srv/dev/repo"],
    entries: [{ dir: "/srv/dev/repo", workerId: "pc-old", running: true }],
  });

  const legacyFallback = normalizeWorkerDirs({
    running: false,
    defaultDir: "/srv/dev/",
  });
  assert.deepEqual(legacyFallback, {
    dirs: ["/srv/dev"],
    entries: [{ dir: "/srv/dev", workerId: "", running: false }],
  });

  // Explicitly empty multi-dir state stays empty (does not revive defaultDir).
  const cleared = normalizeWorkerDirs({
    running: false,
    dir: "",
    dirs: [],
    entries: [],
    defaultDir: "/srv/dev",
  });
  assert.deepEqual(cleared, { dirs: [], entries: [] });

  assert.deepEqual(normalizeWorkerDirs(null), { dirs: [], entries: [] });
});

test("mergeAddedDir deduplicates trailing slashes and Windows path case", () => {
  const r1 = mergeAddedDir(["/data/a/"], "/data/a");
  assert.equal(r1.added, false);
  assert.deepEqual(r1.dirs, ["/data/a"]);

  // Unix paths stay case-sensitive.
  const r2 = mergeAddedDir(["/data/a"], "/data/A");
  assert.equal(r2.added, true);
  assert.deepEqual(r2.dirs, ["/data/a", "/data/A"]);

  // Windows paths deduplicate case-insensitively across slash styles.
  const w1 = mergeAddedDir(["C:\\Users\\Alice\\Proj\\"], "c:/users/alice/proj");
  assert.equal(w1.added, false);
  assert.deepEqual(w1.dirs, ["C:\\Users\\Alice\\Proj"]);

  const w2 = mergeAddedDir(["C:\\"], "D:\\Work\\");
  assert.equal(w2.added, true);
  assert.deepEqual(w2.dirs, ["C:\\", "D:\\Work"]);

  const empty = mergeAddedDir(["/data/a"], "   ");
  assert.equal(empty.added, false);
  assert.deepEqual(empty.dirs, ["/data/a"]);
});

test("removeDirAt removes matching Unix or Windows paths cleanly", () => {
  assert.deepEqual(removeDirAt(["/a/", "/b", "/c"], "/b/"), ["/a", "/c"]);
  assert.deepEqual(removeDirAt(["/a", "/A"], "/a"), ["/A"]);
  assert.deepEqual(removeDirAt(["D:\\Work\\One", "D:\\Work\\Two"], "d:/work/one/"), ["D:\\Work\\Two"]);
  assert.deepEqual(removeDirAt(["/only"], "/only"), []);
});

test("isLocalWorker matches primary workerId and any multi-dir entry workerId", () => {
  const bridge = {
    workerId: "pc-main",
    entries: [
      { dir: "D:\\a", workerId: "pc-main", running: true },
      { dir: "D:\\b", workerId: "pc-main-a1b2c3", running: true },
    ],
  };
  assert.equal(isLocalWorker({ id: "pc-main" }, bridge), true);
  assert.equal(isLocalWorker({ id: "pc-main-a1b2c3" }, bridge), true);
  assert.equal(isLocalWorker("pc-main-a1b2c3", bridge), true);
  assert.equal(isLocalWorker({ id: "pc-other" }, bridge), false);
  assert.equal(isLocalWorker(null, bridge), false);
  assert.equal(isLocalWorker({ id: "pc-main" }, null), false);
});

test("patchBridgeDirs updates dir, dirs, and entries while preserving known IDs", () => {
  const updated = patchBridgeDirs(
    {
      workerId: "pc-main",
      allowAccess: false,
      entries: [
        { dir: "D:\\a", workerId: "pc-main", running: false },
        { dir: "D:\\b", workerId: "pc-main-112233", running: false },
      ],
    },
    ["D:\\b", "D:\\c/"],
  );
  assert.equal(updated.dir, "D:\\b");
  assert.deepEqual(updated.dirs, ["D:\\b", "D:\\c"]);
  assert.deepEqual(updated.entries, [
    { dir: "D:\\b", workerId: "pc-main-112233", running: false },
    { dir: "D:\\c", workerId: "", running: false },
  ]);
});

test("T-0262 click-through guard blocks toggle immediately after select change", () => {
  markWorkerSelectChanged(1000);
  assert.equal(isWorkerSelectClickThrough(1050), true);
  assert.equal(isWorkerSelectClickThrough(1239), true);
  assert.equal(isWorkerSelectClickThrough(1250), false);
});

test("T-0262 runWorkerBridgeOp enforces single-flight mutex and broadcast notifies listeners", async () => {
  let runs = 0;
  let release;
  const blocker = new Promise((r) => { release = r; });
  const p1 = runWorkerBridgeOp(async () => {
    runs += 1;
    await blocker;
    return "first";
  });
  const p2 = runWorkerBridgeOp(async () => {
    runs += 1;
    return "second";
  });
  const r2 = await p2;
  assert.equal(r2.skipped, true);
  assert.equal(runs, 1);
  release();
  const r1 = await p1;
  assert.equal(r1.skipped, false);
  assert.equal(r1.value, "first");

  let received = null;
  const unsub = subscribeWorkerBridge((d) => { received = d; });
  broadcastWorkerBridge({ ok: true });
  assert.deepEqual(received, { ok: true });
  unsub();
});

test("T-0262 hasNextTurnChanges tracks explicit remote worker switches", () => {
  const stdSession = { platform: "claude", model: "", effort: "", access_mode: "read_only" };
  assert.equal(hasNextTurnChanges(stdSession, { worker_id: "pc-1", worker_explicit: false }), false);
  assert.equal(hasNextTurnChanges(stdSession, { worker_id: "pc-1", worker_explicit: true }), true);
  assert.equal(hasNextTurnChanges(stdSession, { worker_id: "", worker_explicit: true }), false);

  const rwSession = { ...stdSession, remote_worker: { id: "pc-1" } };
  assert.equal(hasNextTurnChanges(rwSession, { worker_id: "pc-1", worker_explicit: true }), false);
  assert.equal(hasNextTurnChanges(rwSession, { worker_id: "", worker_explicit: true }), true);
  assert.equal(hasNextTurnChanges(rwSession, { worker_id: "pc-2", worker_explicit: true }), true);
});

test("T-0434 createLocalWorkerSettingsPanel renders in browser and desktop modes", async () => {
  const prevNode = globalThis.Node;
  const prevCreate = globalThis.document.createElement;
  const prevCreateNS = globalThis.document.createElementNS;
  const prevCreateText = globalThis.document.createTextNode;
  class MockNode {
    constructor(tag) {
      this.tagName = String(tag || "").toUpperCase();
      this.attrs = {};
      this.children = [];
      this.style = {};
      this.className = "";
      this.isConnected = true;
      this.dataset = {};
      this.listeners = {};
      this.classList = { toggle() {}, add() {}, remove() {} };
    }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    appendChild(c) { this.children.push(c); return c; }
    append(...cs) { this.children.push(...cs); }
    replaceChildren(...cs) { this.children = [...cs]; }
    addEventListener(type, fn) { (this.listeners[type] ??= []).push(fn); }
    removeEventListener() {}
  }
  const makeNode = (tag) => new MockNode(tag);
  globalThis.Node = MockNode;
  globalThis.document.createElement = makeNode;
  globalThis.document.createElementNS = (_ns, tag) => makeNode(tag);
  globalThis.document.createTextNode = (txt) => {
    const n = new MockNode("#text");
    n.nodeType = 3;
    n.textContent = String(txt);
    return n;
  };
  const collectText = (n) => {
    if (!n) return "";
    if (typeof n === "string") return n;
    if (n.nodeType === 3) return n.textContent || "";
    return (n.children || []).map(collectText).join(" ");
  };
  const findAttr = (n, attr) => {
    if (!n || typeof n !== "object") return null;
    if (n.attrs && Object.prototype.hasOwnProperty.call(n.attrs, attr)) return n;
    for (const c of n.children || []) {
      const hit = findAttr(c, attr);
      if (hit) return hit;
    }
    return null;
  };
  try {
    let minted = 0;
    const panel = createLocalWorkerSettingsPanel({
      bridge: null,
      origin: "https://ark.example.com",
      api: {
        workers: async () => ({ workers: [{ id: "w1", name: "Workstation", os: "linux", root_name: "repo", online: true }] }),
        workerToken: async () => { minted += 1; return { token: "wkt_demo_token" }; },
      },
      copyText: async () => true,
      toast: () => {},
    });
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(panel.attrs["data-local-worker-settings"] !== undefined);
    const txt = collectText(panel);
    assert.ok(txt.includes("Workstation"), `expected online worker in panel: ${txt}`);
    assert.ok(txt.includes("ark-server worker --server https://ark.example.com"), `expected CLI cmd in panel: ${txt}`);
    const mintBtn = findAttr(panel, "data-worker-mint");
    assert.ok(mintBtn, "expected mint token button");
    await (mintBtn.onclick || mintBtn.listeners.click?.[0])();
    assert.equal(minted, 1);
    assert.ok(collectText(panel).includes("wkt_demo_token"), "expected minted token in command");
  } finally {
    if (prevNode === undefined) delete globalThis.Node;
    else globalThis.Node = prevNode;
    globalThis.document.createElement = prevCreate;
    globalThis.document.createElementNS = prevCreateNS;
    globalThis.document.createTextNode = prevCreateText;
  }
});
