// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";
import test from "node:test";

function worker() {
  const handlers = {}, stores = new Map();
  const key = (r) => typeof r === "string" ? r : r.url;
  const caches = {
    async open(name) {
      if (!stores.has(name)) stores.set(name, new Map());
      const entries = stores.get(name);
      return {
        async match(r) { return entries.get(key(r))?.clone(); },
        async put(r, response) { entries.set(key(r), response.clone()); },
        async keys() { return [...entries.keys()]; },
        async delete(r) { return entries.delete(key(r)); },
      };
    },
    async match(r) { for (const entries of stores.values()) if (entries.has(key(r))) return entries.get(key(r)).clone(); },
    async keys() { return [...stores.keys()]; },
    async delete(name) { return stores.delete(name); },
  };
  let fetcher, calls = 0;
  const posted = [];
  const self = { location: new URL("https://ark.test/prefix/sw.js"),
    addEventListener(type, fn) { handlers[type] = fn; }, skipWaiting: async () => {},
    clients: { claim: async () => {}, matchAll: async () => [{ postMessage: (msg) => posted.push(msg) }] } };
  vm.runInNewContext(fs.readFileSync(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"), {
    self, URL, caches, Response, Headers, setTimeout, clearTimeout,
    fetch: (...args) => { calls++; return fetcher(...args); },
  });
  return {
    self, caches, stores, handlers, posted,
    set fetch(fn) { fetcher = fn; }, get calls() { return calls; },
    async request(path, destination = "script", mode = "cors") {
      let response;
      const pending = [];
      handlers.fetch({ request: { url: new URL(path, self.location).href, method: "GET", destination, mode },
        respondWith(value) { response = value; }, waitUntil(value) { pending.push(value); } });
      const result = await response;
      await Promise.all(pending);
      return result;
    },
  };
}
const javascript = (text, immutable = true) => new Response(text, { headers: {
  "Content-Type": "text/javascript", "Cache-Control": immutable ? "private, max-age=31536000, immutable" : "no-store",
} });

test("versioned modules reuse exact cached releases and never mix offline versions", async () => {
  const w = worker();
  w.fetch = async () => javascript("release-a");
  assert.equal(await (await w.request("./js/app.js?v=a")).text(), "release-a");
  w.fetch = async () => { throw new Error("offline"); };
  assert.equal(await (await w.request("./js/app.js?v=a")).text(), "release-a");
  assert.equal(w.calls, 1);
  assert.equal((await w.request("./js/app.js?v=b")).type, "error");
  assert.equal(w.calls, 4); // 1 for v=a + 1 initial + 2 transient retries for v=b
});

test("a mismatched release URL is never retained under the old version", async () => {
  const w = worker();
  w.fetch = async () => javascript("current", false);
  await w.request("./js/app.js?v=old");
  await w.request("./js/app.js?v=old");
  assert.equal(w.calls, 2);
  assert.equal(await w.caches.match("https://ark.test/prefix/js/app.js?v=old"), undefined);
});

test("API/auth routes bypass shell caches; redirected login HTML is never stored", async () => {
  const w = worker();
  w.fetch = async () => { throw new Error("Must bypass worker"); };
  assert.equal(await w.request("./api/bootstrap"), undefined);
  assert.equal(await w.request("./login", "document", "navigate"), undefined);
  assert.equal(await w.request("./logout", "document", "navigate"), undefined);
  assert.equal(await w.request("/__ark_desktop/claim?t=1.n.s&next=%2F", "document", "navigate"), undefined);
  assert.equal(w.calls, 0);
  const login = new Response('<input name="csrf" value="secret">', { headers: { "Content-Type": "text/html" } });
  Object.defineProperty(login, "redirected", { value: true });
  w.fetch = async () => login;
  await w.request("./", "document", "navigate");
  assert.equal([...w.stores.values()].reduce((n, entries) => n + entries.size, 0), 0);
});

test("offline preparation uses the HTML build for every asset URL", async () => {
  const w = worker();
  const paths = [];
  w.fetch = async (url) => {
    paths.push(String(url));
    if (String(url).endsWith("index.html")) return new Response('<meta name="ark-build" content="release42">', { headers: { "Content-Type": "text/html" } });
    assert.equal(new URL(url).searchParams.get("v"), "release42");
    return javascript("asset");
  };
  let installed;
  w.handlers.install({ waitUntil(value) { installed = value; } });
  await installed;
  assert.equal(paths.length, w.self.ARK_SHELL_ASSETS.length - 1);
  assert.ok(await w.caches.match("https://ark.test/prefix/index.html"));
});

test("project images are cached per account, served without a request and dropped on sign-out", async () => {
  const w = worker();
  const send = (data) => {
    const pending = [];
    w.handlers.message({ data, waitUntil: (value) => pending.push(value) });
    return Promise.all(pending);
  };
  const image = () => new Response("png-bytes", { headers: {
    "Content-Type": "image/png", "Content-Length": "9", ETag: '"f1-9"' } });
  // No confirmed account: straight to the network, nothing stored.
  w.fetch = async () => image();
  await w.request("./api/media/7/raw?ark_project=p1", "image");
  assert.equal([...w.stores.keys()].some((name) => name.startsWith("ark-media-a")), false);
  await send({ type: "ark-media-identity", id: "acct1" });
  await w.request("./api/media/7/raw?ark_project=p1", "image");
  const calls = w.calls;
  w.fetch = async () => { throw new Error("must be served from the cache"); };
  assert.equal(await (await w.request("./api/media/7/raw?ark_project=p1", "image")).text(), "png-bytes");
  assert.equal(w.calls, calls, "a fresh cached image costs no request");
  // Downloads and other API calls are never cached.
  w.fetch = async () => image();
  await w.request("./api/media/7/raw?download=1", "image");
  assert.equal(w.stores.get("ark-media-acct1").size, 1);
  // Another account (or sign-out) removes the previous account's images.
  await send({ type: "ark-media-identity", id: "acct2" });
  assert.equal(w.stores.has("ark-media-acct1"), false);
  await send({ type: "ark-media-clear" });
  assert.equal([...w.stores.keys()].filter((name) => /^ark-media-acct/.test(name)).length, 0);
});

test("redirected navigation converts to a real 302 redirect and login-form HTML is never cached", async () => {
  const w = worker();
  const redirected = new Response('<!doctype html><meta name="ark-build" content="r1"><form class="login-form"></form>', {
    headers: { "Content-Type": "text/html" },
  });
  Object.defineProperty(redirected, "redirected", { value: true });
  Object.defineProperty(redirected, "url", { value: "https://ark.test/prefix/login?next=%2Fprefix%2F" });
  w.fetch = async () => redirected;

  const res = await w.request("./", "document", "navigate");
  assert.equal(res.status, 302);
  assert.equal(res.redirected, false);
  assert.equal(res.headers.get("location"), "https://ark.test/prefix/login?next=%2Fprefix%2F");
  assert.equal([...w.stores.values()].reduce((n, entries) => n + entries.size, 0), 0);

  // Even a non-redirected HTML response carrying ark-build + login-form must never be cached as INDEX.
  const loginHtml = new Response('<!doctype html><meta name="ark-build" content="r1"><form class="login-form"><input name="csrf" value="s"></form>', {
    headers: { "Content-Type": "text/html" },
  });
  w.fetch = async () => loginHtml;
  const direct = await w.request("./", "document", "navigate");
  assert.equal(direct.status, 200);
  assert.equal(await w.caches.match("https://ark.test/prefix/index.html"), undefined);

  // Cross-cache fallback: if CACHE_VERSION lacks INDEX and network fails, fall back to any older cached INDEX.
  const oldCache = await w.caches.open("ark-shell-v529");
  await oldCache.put("https://ark.test/prefix/index.html", new Response("cached-old-shell", { headers: { "Content-Type": "text/html" } }));
  w.fetch = async () => { throw new Error("offline"); };
  const offlineRes = await w.request("./", "document", "navigate");
  assert.equal(await offlineRes.text(), "cached-old-shell");
});

test("install still calls skipWaiting when precache fails during sign-out or rollout", async () => {
  const w = worker();
  let skipped = false;
  w.self.skipWaiting = async () => { skipped = true; };
  w.fetch = async () => { throw new Error("transient network error"); };
  let installed;
  w.handlers.install({ waitUntil(value) { installed = value; } });
  await installed;
  assert.equal(skipped, true);
});

test("versioned static module retries transient network errors and 503 during hot-deploy", async () => {
  const w = worker();
  let attempts = 0;
  w.fetch = async () => {
    attempts += 1;
    if (attempts === 1) throw new Error("connection reset during restart");
    if (attempts === 2) return new Response("restarting", { status: 503 });
    return javascript("release-v2");
  };
  const res = await w.request("./js/app.js?v=v2");
  assert.equal(attempts, 3);
  assert.equal(res.status, 200);
  assert.equal(await res.text(), "release-v2");
  assert.ok(await w.caches.match("https://ark.test/prefix/js/app.js?v=v2"));
});

test("stale-build response (X-ARK-Stale-Build: 1) evicts cached INDEX across all shell caches and is never stored under old ?v=", async () => {
  const w = worker();
  const prevCache = await w.caches.open("ark-shell-v648");
  await prevCache.put("https://ark.test/prefix/index.html", new Response('<meta name="ark-build" content="old">', { headers: { "Content-Type": "text/html" } }));
  const curCache = await w.caches.open("ark-shell-v649");
  await curCache.put("https://ark.test/prefix/index.html", new Response('<meta name="ark-build" content="old">', { headers: { "Content-Type": "text/html" } }));

  w.fetch = async () => new Response("export const fresh = 1;", {
    status: 200,
    headers: {
      "Content-Type": "text/javascript",
      "Cache-Control": "no-store",
      "X-ARK-Stale-Build": "1",
      "X-ARK-Build": "new",
    },
  });
  const res = await w.request("./js/views/settings.js?v=old");
  assert.equal(res.status, 200);
  assert.equal(await w.caches.match("https://ark.test/prefix/js/views/settings.js?v=old"), undefined);
  assert.equal(await prevCache.match("https://ark.test/prefix/index.html"), undefined);
  assert.equal(await curCache.match("https://ark.test/prefix/index.html"), undefined);
  assert.deepEqual(JSON.parse(JSON.stringify(w.posted)), [{ type: "ark-stale-build", build: "new" }]);
});

test("handleStaleBuildMessage reloads once per build and avoids reload loops", async () => {
  const { handleStaleBuildMessage } = await import("../../ark_studio/web/js/mobile-core.js");
  const mem = new Map();
  const storage = {
    getItem: (k) => (mem.has(k) ? mem.get(k) : null),
    setItem: (k, v) => mem.set(k, String(v)),
  };
  let reloads = 0;
  const reload = () => { reloads += 1; };

  assert.equal(handleStaleBuildMessage({ type: "other", build: "v2" }, { currentBuild: "v1", storage, reload }), false);
  assert.equal(handleStaleBuildMessage({ type: "ark-stale-build", build: "v1" }, { currentBuild: "v1", storage, reload }), false);
  assert.equal(reloads, 0);

  assert.equal(handleStaleBuildMessage({ type: "ark-stale-build", build: "v2" }, { currentBuild: "v1", storage, reload }), true);
  assert.equal(handleStaleBuildMessage({ type: "ark-stale-build", build: "v2" }, { currentBuild: "v1", storage, reload }), false);
  assert.equal(reloads, 1);

  assert.equal(handleStaleBuildMessage({ type: "ark-stale-build", build: "v3" }, { currentBuild: "v2", storage, reload }), true);
  assert.equal(reloads, 2);

  const brokenStorage = {
    getItem: () => { throw new Error("storage blocked"); },
    setItem: () => { throw new Error("storage blocked"); },
  };
  assert.equal(handleStaleBuildMessage({ type: "ark-stale-build", build: "v4" }, { currentBuild: "v3", storage: brokenStorage, reload }), false);
  assert.equal(reloads, 2);
});

test("login redirect on static or navigation clears INDEX across all older ark-shell caches", async () => {
  const w = worker();
  const prevCache = await w.caches.open("ark-shell-v648");
  await prevCache.put("https://ark.test/prefix/index.html", new Response('<meta name="ark-build" content="old">', { headers: { "Content-Type": "text/html" } }));
  const loginRes = new Response("<form class='login-form'></form>", { headers: { "Content-Type": "text/html" } });
  Object.defineProperty(loginRes, "redirected", { value: true });
  Object.defineProperty(loginRes, "url", { value: "https://ark.test/prefix/login?next=%2F" });
  w.fetch = async () => loginRes;

  const res = await w.request("./js/app.js?v=old");
  assert.equal(res.status, 401);
  assert.equal(await prevCache.match("https://ark.test/prefix/index.html"), undefined);
});

test("media thumbnails (/thumb and /thumb?w=...) are cached per account alongside /raw with 256MB/800-entry caps", async () => {
  const swSrc = fs.readFileSync(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  assert.match(swSrc, /const MEDIA_MAX_ENTRIES = 800;/);
  assert.match(swSrc, /const MEDIA_MAX_BYTES = 256 \* 1024 \* 1024;/);

  const w = worker();
  const send = (data) => {
    const pending = [];
    w.handlers.message({ data, waitUntil: (value) => pending.push(value) });
    return Promise.all(pending);
  };
  await send({ type: "ark-media-identity", id: "acct1" });
  w.fetch = async () => new Response("jpeg-thumb", {
    headers: { "Content-Type": "image/jpeg", "Content-Length": "10", ETag: '"t1"' },
  });
  await w.request("./api/media/42/thumb?w=480&ark_project=p1", "image");
  const afterFirst = w.calls;
  w.fetch = async () => { throw new Error("thumbnail must be served from SW media cache"); };
  assert.equal(await (await w.request("./api/media/42/thumb?w=480&ark_project=p1", "image")).text(), "jpeg-thumb");
  assert.equal(w.calls, afterFirst);
});

test("embedded iframes and sub-frame HTML bypass networkFirstNavigation and never poison INDEX", async () => {
  const w = worker();
  const shellCache = await w.caches.open("ark-shell-v729");
  await shellCache.put("https://ark.test/prefix/index.html", new Response(
    '<!doctype html><meta name="ark-build" content="r1"><main id="app"></main>',
    { headers: { "Content-Type": "text/html" } },
  ));
  w.fetch = async () => { throw new Error("Must bypass service worker for iframes/sub-frames"); };

  // Any iframe navigation must bypass networkFirstNavigation (prevents recursive SPA-in-iframe boot).
  assert.equal(await w.request("./onboarding-showcase/index.html?slide=sync", "iframe", "navigate"), undefined);
  assert.equal(await w.request("./some-other-frame.html", "iframe", "navigate"), undefined);
  // Explicit sub-frame HTML routes bypass even when requested with destination=document.
  assert.equal(await w.request("./onboarding-showcase/index.html", "document", "navigate"), undefined);
  assert.equal(await w.request("./plugin-frame.html", "document", "navigate"), undefined);
  assert.equal(await w.request("./viz-frame.html", "document", "navigate"), undefined);
  assert.equal(w.calls, 0);
});

test("networkFirstNavigation requires id=\"app\" before caching INDEX so sub-frame HTML cannot overwrite it", async () => {
  const w = worker();
  // HTML with ark-build but without id="app" must NOT be cached into INDEX.
  w.fetch = async () => new Response(
    '<!doctype html><meta name="ark-build" content="r2"><div id="showcase">subframe</div>',
    { headers: { "Content-Type": "text/html" } },
  );
  const subRes = await w.request("./", "document", "navigate");
  assert.equal(subRes.status, 200);
  assert.equal(await w.caches.match("https://ark.test/prefix/index.html"), undefined);

  // Real SPA shell HTML carrying both ark-build and id="app" IS cached into INDEX.
  w.fetch = async () => new Response(
    '<!doctype html><meta name="ark-build" content="r2"><main id="app"></main>',
    { headers: { "Content-Type": "text/html" } },
  );
  const spaRes = await w.request("./", "document", "navigate");
  assert.equal(spaRes.status, 200);
  const cached = await w.caches.match("https://ark.test/prefix/index.html");
  assert.ok(cached, "real SPA shell should be cached into INDEX");
  assert.match(await cached.text(), /id="app"/);
});

test("T-0873: the free-form Home widget board is precached and CACHE_VERSION is bumped", () => {
  const src = fs.readFileSync(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  const m = src.match(/const CACHE_VERSION = "ark-shell-v(\d+)";/);
  assert.ok(m && Number(m[1]) >= 795, `expected CACHE_VERSION >= 795, got ${m?.[0]}`);
  assert.match(src, /"\.\/js\/home-widget-board\.js"/);
});
