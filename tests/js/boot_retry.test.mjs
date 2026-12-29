// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/boot_retry.test.mjs
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";
import test from "node:test";

const BOOT_SRC = fs.readFileSync(new URL("../../ark_studio/web/js/boot.js", import.meta.url), "utf8");

function makeStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
    _map: map,
  };
}

function runBoot({ sessionInit = {}, authReply = { auth_required: false, authenticated: true }, modules = ["js/app.js", "js/dom.js"] } = {}) {
  const sessionStorage = makeStorage(sessionInit);
  const localStorage = makeStorage({ "ark.lang": "en" });
  const classes = new Set();
  const attrs = new Map();
  const listeners = new Map();
  const appendedHead = [];
  const deletedCaches = [];
  let swUpdated = 0;
  let reloaded = 0;
  let assignedUrl = "";
  let retryClick = null;

  const makeEl = (tag) => ({
    tagName: tag,
    textContent: "",
    style: {},
    classList: {
      add: (c) => classes.add(c),
      remove: (c) => classes.delete(c),
      contains: (c) => classes.has(c),
    },
    setAttribute: (k, v) => attrs.set(k, v),
    removeAttribute: (k) => attrs.delete(k),
    addEventListener: (ev, fn) => { if (ev === "click") retryClick = fn; },
    remove: () => {},
  });

  const stage = makeEl("span");
  const track = makeEl("div");
  const bar = makeEl("i");
  track.querySelector = () => bar;
  const retry = makeEl("button");
  const h1 = makeEl("h1");
  const slowNote = makeEl("span");
  const host = {
    classList: {
      add: (c) => classes.add(c),
      remove: (c) => classes.delete(c),
      contains: (c) => classes.has(c),
    },
    querySelector: (sel) => ({
      ".entry-stage": stage,
      '[role="progressbar"]': track,
      h1,
      ".entry-retry": retry,
      ".entry-slow-note": slowNote,
    }[sel] || makeEl("div")),
    remove: () => {},
  };

  const timers = [];
  const fakeSetTimeout = (fn, ms) => {
    const t = { fn, ms, cleared: false };
    timers.push(t);
    return t;
  };
  const fakeClearTimeout = (t) => { if (t) t.cleared = true; };

  const location = {
    pathname: "/",
    search: "",
    hash: "#/home",
    reload: () => { reloaded += 1; },
    assign: (u) => { assignedUrl = u; },
  };
  const caches = {
    keys: async () => ["ark-shell-v648", "ark-media-acct1"],
    delete: async (k) => { deletedCaches.push(k); return true; },
  };
  const navigator = {
    userAgent: "Safari/605.1.15",
    serviceWorker: {
      controller: {},
      getRegistrations: async () => [{ update: async () => { swUpdated += 1; } }],
    },
  };
  const document = {
    baseURI: "https://ark.test/",
    documentElement: { dataset: {} },
    head: { appendChild: (el) => appendedHead.push(el) },
    getElementById: (id) => {
      if (id === "ark-startup") return host;
      if (id === "ark-modules") return { textContent: JSON.stringify(modules) };
      return null;
    },
    querySelector: (sel) => (sel === 'meta[name="ark-build"]' ? { content: "build-v2" } : null),
    querySelectorAll: () => [],
    createElement: (tag) => ({ tagName: tag, rel: "", href: "" }),
  };
  const fetch = async (url) => {
    if (String(url).includes("/api/auth/session")) {
      return { ok: true, json: async () => authReply };
    }
    return { ok: true, text: async () => "{}", headers: new Headers() };
  };
  const windowObj = {
    caches,
    fetch,
    location,
    sessionStorage,
    localStorage,
    addEventListener: (ev, fn) => listeners.set(ev, fn),
    removeEventListener: (ev) => listeners.delete(ev),
  };

  const sandbox = {
    window: windowObj,
    document,
    navigator,
    location,
    caches,
    fetch,
    sessionStorage,
    localStorage,
    URL,
    URLSearchParams,
    Headers,
    Promise,
    Date,
    Math,
    Number,
    String,
    Boolean,
    Array,
    JSON,
    Error,
    encodeURIComponent,
    setTimeout: fakeSetTimeout,
    clearTimeout: fakeClearTimeout,
    requestAnimationFrame: (fn) => fn(),
    performance: { mark: () => {}, now: () => 0 },
  };
  vm.runInNewContext(BOOT_SRC, sandbox);

  const flushMicrotasks = async () => {
    for (let i = 0; i < 40; i++) await Promise.resolve();
  };
  const runDueTimers = async (maxMs = 2000) => {
    for (const t of [...timers]) {
      if (!t.cleared && t.ms <= maxMs) {
        t.cleared = true;
        t.fn();
        await flushMicrotasks();
      }
    }
  };

  return {
    windowObj, sessionStorage, stage, classes, appendedHead,
    deletedCaches, get swUpdated() { return swUpdated; },
    get reloaded() { return reloaded; }, get assignedUrl() { return assignedUrl; },
    get retryClick() { return retryClick; },
    flushMicrotasks, runDueTimers,
  };
}

test("boot redirects cleanly to /login when auth expired causes 'Importing a module script failed'", async () => {
  const env = runBoot({
    authReply: { auth_required: true, authenticated: false },
  });
  env.windowObj.ARKBoot.fail("TypeError: Importing a module script failed.");
  await env.flushMicrotasks();
  assert.equal(env.reloaded, 0, "must not reload in a loop when auth expired");
  assert.equal(env.assignedUrl, "./login?next=%2F%23%2Fhome");
  assert.deepEqual(env.deletedCaches, ["ark-shell-v648"]);
  assert.equal(env.swUpdated, 1);
});

test("boot auto-recovers up to 3 times with cache clear, SW update, and skipPreload before showing error", async () => {
  // Attempt 1 (fresh boot): auto-reloads after 500ms, clears cache, sets skipPreload=1.
  const b1 = runBoot();
  assert.equal(b1.appendedHead.filter((e) => e.rel === "modulepreload").length, 3); // i18n-en + 2 ark-modules
  b1.windowObj.ARKBoot.fail("TypeError: Importing a module script failed.");
  await b1.flushMicrotasks();
  await b1.runDueTimers(600);
  assert.equal(b1.reloaded, 1);
  assert.equal(b1.sessionStorage.getItem("ark.boot.retryCount"), "1");
  assert.equal(b1.sessionStorage.getItem("ark.boot.skipPreload"), "1");
  assert.deepEqual(b1.deletedCaches, ["ark-shell-v648"]);
  assert.equal(b1.swUpdated, 1);

  // Attempt 2 (recovery reload): skips #ark-modules preload storm, still allows 2nd backoff retry (1500ms).
  const b2 = runBoot({
    sessionInit: {
      "ark.boot.retriedAt": String(Date.now()),
      "ark.boot.retryCount": "1",
      "ark.boot.skipPreload": "1",
    },
  });
  assert.equal(b2.appendedHead.filter((e) => e.rel === "modulepreload").length, 1, "must skip #ark-modules preload storm on recovery reload");
  assert.equal(b2.sessionStorage.getItem("ark.boot.skipPreload"), null);
  b2.windowObj.ARKBoot.fail("TypeError: Importing a module script failed.");
  await b2.flushMicrotasks();
  await b2.runDueTimers(1600);
  assert.equal(b2.reloaded, 1);
  assert.equal(b2.sessionStorage.getItem("ark.boot.retryCount"), "2");

  // Attempt 3 (recovery reload): still allows 3rd backoff retry (3000ms) for a deploy restart window.
  const b3 = runBoot({
    sessionInit: {
      "ark.boot.retriedAt": String(Date.now()),
      "ark.boot.retryCount": "2",
    },
  });
  b3.windowObj.ARKBoot.fail("Stylesheet unavailable");
  await b3.flushMicrotasks();
  await b3.runDueTimers(3100);
  assert.equal(b3.reloaded, 1);
  assert.equal(b3.sessionStorage.getItem("ark.boot.retryCount"), "3");

  // Attempt 4 (retries exhausted within 30s): shows error & manual Retry resets counters and reloads.
  const b4 = runBoot({
    sessionInit: {
      "ark.boot.retriedAt": String(Date.now()),
      "ark.boot.retryCount": "3",
    },
  });
  b4.windowObj.ARKBoot.fail("TypeError: Importing a module script failed.");
  await b4.flushMicrotasks();
  assert.equal(b4.reloaded, 0);
  assert.equal(b4.classes.has("has-error"), true);
  assert.equal(b4.stage.textContent, "TypeError: Importing a module script failed.");

  b4.retryClick();
  await b4.flushMicrotasks();
  assert.equal(b4.reloaded, 1);
  assert.equal(b4.sessionStorage.getItem("ark.boot.retryCount"), null);
  assert.equal(b4.sessionStorage.getItem("ark.boot.skipPreload"), "1");
});

test("boot finish() clears retry timestamps, counters, and skipPreload flag", () => {
  const env = runBoot({
    sessionInit: {
      "ark.boot.retriedAt": String(Date.now()),
      "ark.boot.retryCount": "1",
      "ark.boot.skipPreload": "1",
    },
  });
  env.windowObj.ARKBoot.finish();
  assert.equal(env.sessionStorage.getItem("ark.boot.retriedAt"), null);
  assert.equal(env.sessionStorage.getItem("ark.boot.retryCount"), null);
  assert.equal(env.sessionStorage.getItem("ark.boot.skipPreload"), null);
});

test("boot caps synchronous #ark-modules preloads to avoid a burst storm", () => {
  const manyModules = Array.from({ length: 80 }, (_, i) => `js/mod-${i}.js`);
  const env = runBoot({ modules: manyModules });
  const preloads = env.appendedHead.filter((e) => e.rel === "modulepreload");
  assert.equal(preloads.length, 49, "expected 1 i18n preload + 48 capped #ark-modules preloads");
  assert.ok(preloads.some((e) => e.href.includes("./js/mod-0.js?v=build-v2")));
  assert.ok(preloads.some((e) => e.href.includes("./js/mod-47.js?v=build-v2")));
  assert.ok(!preloads.some((e) => e.href.includes("./js/mod-48.js")));
});
