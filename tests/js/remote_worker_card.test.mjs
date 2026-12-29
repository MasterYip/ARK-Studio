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
  hasUnrestrictedFS,
  workerMatchesSyncState,
  renderLocalWorkerCard,
  localWorkerSettingsTarget,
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

test("T-1068/T-1069: legacyIds, hasUnrestrictedFS, work_roots polling, confirm dialog, and canRemove", async () => {
  // legacyIds match in isLocalWorker
  const bridge = { workerId: "pc-main", legacyIds: ["pc-main-old123"], entries: [{ dir: "/a", workerId: "pc-main", running: true }] };
  assert.equal(isLocalWorker({ id: "pc-main-old123" }, bridge), true);

  // hasUnrestrictedFS checks both field and capabilities_list
  assert.equal(hasUnrestrictedFS({ allow_unrestricted_fs: false, capabilities_list: ["exec", "fs"] }), false);
  assert.equal(hasUnrestrictedFS({ allow_unrestricted_fs: true }), true);
  assert.equal(hasUnrestrictedFS({ capabilities_list: ["fs", "fs_unrestricted"] }), true);

  // work_roots & flags polling
  const wOnline = { id: "pc-main", online: true, allow_exec: true, allow_unrestricted_fs: false, capabilities: { work_roots: ["E:\\Repo\\", "/opt/data"] } };
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", expectedDir: "e:/repo" }), true);
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", expectedDir: "/missing" }), false);
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", removedDir: "e:/repo" }), false);
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", removedDir: "/gone" }), true);
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", expectedUnrestricted: true }), false);
  assert.equal(workerMatchesSyncState(wOnline, { expectedId: "pc-main", expectedExec: true }), true);

  // renderLocalWorkerCard: confirm dialog on enable, immediate off, unrestricted badge & canRemove on last dir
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
      this.listeners = {};
      this.classList = { toggle() {}, add() {}, remove() {} };
    }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    appendChild(c) { this.children.push(c); return c; }
    append(...cs) { this.children.push(...cs); }
    addEventListener(type, fn) { (this.listeners[type] ??= []).push(fn); }
  }
  const makeNode = (tag) => new MockNode(tag);
  globalThis.Node = MockNode;
  globalThis.document.createElement = makeNode;
  globalThis.document.createElementNS = (_ns, tag) => makeNode(tag);
  globalThis.document.createTextNode = (txt) => { const n = new MockNode("#text"); n.nodeType = 3; n.textContent = String(txt); return n; };
  const findAttr = (n, attr) => {
    if (!n || typeof n !== "object") return null;
    if (n.attrs && Object.prototype.hasOwnProperty.call(n.attrs, attr)) return n;
    for (const c of n.children || []) { const hit = findAttr(c, attr); if (hit) return hit; }
    return null;
  };
  try {
    let confirmCalls = 0;
    let confirmResult = false;
    const toggled = [];
    const cardOff = renderLocalWorkerCard({
      bridge: { start() {} },
      info: { running: true, allowAccess: true, allowExec: true, allowUnrestrictedFs: false, workerId: "pc-main", entries: [{ dir: "/only", workerId: "pc-main", running: true }] },
      onRemoveDir: () => {},
      onToggleExec: (v) => toggled.push(["exec", v]),
      onToggleUnrestrictedFs: (v) => toggled.push(["unrestricted", v]),
      confirmDialog: async () => { confirmCalls += 1; return confirmResult; },
    });
    assert.equal(findAttr(cardOff, "data-unrestricted-badge"), null);
    // Cancel confirm must NOT enable unrestricted FS and must reset checkbox.
    const unresInput = findAttr(cardOff, "data-worker-unrestricted-toggle");
    const fakeEventCancel = { target: { checked: true } };
    await unresInput.listeners.change[0](fakeEventCancel);
    assert.equal(confirmCalls, 1);
    assert.equal(fakeEventCancel.target.checked, false);
    assert.deepEqual(toggled, []);

    // Accept confirm enables unrestricted FS.
    confirmResult = true;
    const fakeEventOk = { target: { checked: true } };
    await unresInput.listeners.change[0](fakeEventOk);
    assert.equal(confirmCalls, 2);
    assert.deepEqual(toggled, [["unrestricted", true]]);

    // Unrestricted ON shows badge, allows disabling without confirm, and allows removing last dir.
    const cardOn = renderLocalWorkerCard({
      bridge: { start() {} },
      info: { running: true, allowAccess: true, allowExec: true, allowUnrestrictedFs: true, workerId: "pc-main", entries: [{ dir: "/only", workerId: "pc-main", running: true }] },
      onRemoveDir: () => {},
      onToggleUnrestrictedFs: (v) => toggled.push(["unrestricted", v]),
      confirmDialog: async () => { confirmCalls += 1; return true; },
    });
    assert.ok(findAttr(cardOn, "data-unrestricted-badge"));
    assert.ok(findAttr(cardOn, "aria-label")); // remove button present on last dir when unrestricted ON
    await findAttr(cardOn, "data-worker-unrestricted-toggle").listeners.change[0]({ target: { checked: false } });
    assert.equal(confirmCalls, 2);
    assert.deepEqual(toggled, [["unrestricted", true], ["unrestricted", false]]);
  } finally {
    if (prevNode === undefined) delete globalThis.Node;
    else globalThis.Node = prevNode;
    globalThis.document.createElement = prevCreate;
    globalThis.document.createElementNS = prevCreateNS;
    globalThis.document.createTextNode = prevCreateText;
  }
});

test("T-1142: compact local worker card shows 1 checkbox, brief status, and settings link only", async () => {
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
      this.listeners = {};
      this.classList = { toggle() {}, add() {}, remove() {} };
    }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    appendChild(c) { this.children.push(c); return c; }
    append(...cs) { this.children.push(...cs); }
    addEventListener(type, fn) { (this.listeners[type] ??= []).push(fn); }
  }
  const makeNode = (tag) => new MockNode(tag);
  globalThis.Node = MockNode;
  globalThis.document.createElement = makeNode;
  globalThis.document.createElementNS = (_ns, tag) => makeNode(tag);
  globalThis.document.createTextNode = (txt) => { const n = new MockNode("#text"); n.nodeType = 3; n.textContent = String(txt); return n; };
  const findAll = (n, pred, out = []) => {
    if (!n || typeof n !== "object") return out;
    if (pred(n)) out.push(n);
    for (const c of n.children || []) findAll(c, pred, out);
    return out;
  };
  const collectText = (n) => {
    if (!n) return "";
    if (typeof n === "string") return n;
    if (n.nodeType === 3) return n.textContent || "";
    return (n.children || []).map(collectText).join(" ");
  };
  try {
    let settingsOpened = 0;
    let allowToggled = null;
    const compactCard = renderLocalWorkerCard({
      bridge: { start() {} },
      info: { running: true, allowAccess: true, allowExec: true, allowUnrestrictedFs: true, workerId: "pc-main", entries: [{ dir: "/secret/path", workerId: "pc-main", running: true }] },
      compact: true,
      onOpenSettings: () => { settingsOpened += 1; },
      onToggleAllow: (v) => { allowToggled = v; },
      onAddDir: () => { throw new Error("should not render add-dir"); },
      onRemoveDir: () => { throw new Error("should not render remove-dir"); },
      onToggleExec: () => { throw new Error("should not render exec toggle"); },
      onToggleUnrestrictedFs: () => { throw new Error("should not render unrestricted toggle"); },
    });

    assert.equal(compactCard.getAttribute("data-worker-local-compact"), "");
    assert.ok(!String(compactCard.className).includes("ssb-worker-local-card"), "compact card must not render outer nested card class");
    assert.equal(compactCard.style.display, "flex");
    assert.equal(compactCard.style.alignItems, "center");
    assert.equal(compactCard.style.justifyContent, "space-between");
    assert.equal(compactCard.style.flexWrap, "wrap");
    const checkboxes = findAll(compactCard, (n) => n.tagName === "INPUT" && n.getAttribute("type") === "checkbox");
    assert.equal(checkboxes.length, 1, "compact card must render exactly 1 checkbox");
    checkboxes[0].listeners.change[0]({ target: { checked: false } });
    assert.equal(allowToggled, false);

    assert.equal(findAll(compactCard, (n) => n.getAttribute("data-worker-exec-toggle") !== null).length, 0);
    assert.equal(findAll(compactCard, (n) => n.getAttribute("data-worker-unrestricted-toggle") !== null).length, 0);
    assert.equal(findAll(compactCard, (n) => String(n.className).includes("ssb-worker-dir-list")).length, 0);
    assert.equal(findAll(compactCard, (n) => String(n.className).includes("ssb-worker-dir-rm")).length, 0);
    assert.equal(findAll(compactCard, (n) => n.tagName === "DETAILS").length, 0);
    assert.ok(!collectText(compactCard).includes("/secret/path"), "compact card must not render dir paths");

    const settingsBtns = findAll(compactCard, (n) => n.getAttribute("data-worker-open-settings") !== null);
    assert.equal(settingsBtns.length, 1, "compact card must render settings link button");
    settingsBtns[0].listeners.click[0]();
    assert.equal(settingsOpened, 1);

    // Compact browser mode (!bridge) still renders the settings link button and no checkbox.
    let webSettingsOpened = 0;
    const webCompact = renderLocalWorkerCard({
      bridge: null,
      compact: true,
      onOpenSettings: () => { webSettingsOpened += 1; },
    });
    assert.equal(findAll(webCompact, (n) => n.tagName === "INPUT").length, 0);
    assert.ok(!String(webCompact.className).includes("ssb-worker-local-card"), "web compact row must not render outer nested card class");
    assert.equal(webCompact.style.display, "flex");
    assert.equal(webCompact.style.alignItems, "center");
    assert.equal(webCompact.style.justifyContent, "space-between");
    const tipSpan = findAll(webCompact, (n) => n.tagName === "SPAN" && n.getAttribute("title"))[0];
    assert.ok(tipSpan, "web compact tip must carry full tooltip title");
    assert.equal(tipSpan.style.whiteSpace, "nowrap");
    assert.equal(tipSpan.style.textOverflow, "ellipsis");
    const webSettingsBtn = findAll(webCompact, (n) => n.getAttribute("data-worker-open-settings") !== null);
    assert.equal(webSettingsBtn.length, 1);
    webSettingsBtn[0].listeners.click[0]();
    assert.equal(webSettingsOpened, 1);

    // Default compact=false retains full dir list, add-dir button, exec toggle, unrestricted toggle.
    const fullCard = renderLocalWorkerCard({
      bridge: { start() {} },
      info: { running: true, allowAccess: true, allowExec: true, allowUnrestrictedFs: false, workerId: "pc-main", entries: [{ dir: "/dir/a", workerId: "pc-main", running: true }, { dir: "/dir/b", workerId: "pc-b", running: false }] },
      onAddDir: () => {},
      onRemoveDir: () => {},
      onToggleExec: () => {},
      onToggleUnrestrictedFs: () => {},
    });
    assert.equal(fullCard.getAttribute("data-worker-local-compact"), null);
    assert.ok(String(fullCard.className).includes("ssb-worker-local-card"), "full card keeps ssb-worker-local-card");
    assert.equal(findAll(fullCard, (n) => n.tagName === "INPUT" && n.getAttribute("type") === "checkbox").length, 3);
    assert.equal(findAll(fullCard, (n) => String(n.className).includes("ssb-worker-dir-list")).length, 1);
    assert.equal(findAll(fullCard, (n) => String(n.className).includes("ssb-worker-dir-add")).length, 1);
    assert.ok(collectText(fullCard).includes("/dir/a"));
    assert.equal(findAll(fullCard, (n) => n.getAttribute("data-worker-exec-toggle") !== null).length, 1);
    assert.equal(findAll(fullCard, (n) => n.getAttribute("data-worker-unrestricted-toggle") !== null).length, 1);

    // localWorkerSettingsTarget routes desktop -> "app", browser -> "localWorker".
    assert.equal(localWorkerSettingsTarget({ hub: { context() {} } }), "app");
    assert.equal(localWorkerSettingsTarget(null), "localWorker");
  } finally {
    if (prevNode === undefined) delete globalThis.Node;
    else globalThis.Node = prevNode;
    globalThis.document.createElement = prevCreate;
    globalThis.document.createElementNS = prevCreateNS;
    globalThis.document.createTextNode = prevCreateText;
  }
});
