// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// web/js/media-fallback.js: a <video> the engine cannot decode (H.264 in
// WebKitGTK without the GStreamer decoders) is replaced by a note and an
// "Open in system player" button; Linux WebKit also gets the install hint.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  LINUX_DECODERS_COMMAND, fallbackPanel, handleMediaError, installMediaFallback, isLinuxWebKit, isSameOriginUrl,
  mediaOf, mediaSource, openInSystemPlayer, probeMediaError, undecodable,
} from "../../ark_studio/web/js/media-fallback.js";

class El {
  constructor(tag) {
    this.localName = tag; this.children = []; this.attrs = {}; this.listeners = {}; this.dataset = {};
    this.style = {}; this.textContent = ""; this.className = ""; this.parentElement = null; this.hidden = false;
  }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  hasAttribute(k) { return k in this.attrs; }
  append(...kids) { for (const k of kids) { k.parentElement = this; this.children.push(k); } }
  after(el) {
    const p = this.parentElement;
    p.children.splice(p.children.indexOf(this) + 1, 0, el);
    el.parentElement = p;
  }
  remove() {
    const p = this.parentElement;
    if (!p) return;
    const i = p.children.indexOf(this);
    if (i >= 0) p.children.splice(i, 1);
    this.parentElement = null;
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  click() { for (const fn of this.listeners.click || []) fn({}); }
  pause() { this.paused = true; }
  querySelector() { return null; }
  text() { return [this.textContent, ...this.children.map((c) => c.text())].join(""); }
  find(cls) { return this.className.split(" ").includes(cls) ? this : this.children.map((c) => c.find(cls)).find(Boolean) || null; }
}
const doc = () => ({ createElement: (tag) => new El(tag) });
const t = (key) => `[${key}]`;
const WEBKITGTK = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15";
const CHROME_LINUX = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36";
const WINDOWS_APP = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 Edg/130.0";
const win = (desktop) => ({ location: { href: "http://127.0.0.1:8891/#/home", origin: "http://127.0.0.1:8891" }, __ARK_DESKTOP__: desktop });
const appShell = (extra = {}) => ({ shell: "tauri", saveDownload: async () => ({}), ...extra });

function player({ code = 4, controls = true, src = "/api/media/12/raw#t=0.1" } = {}) {
  const box = new El("div");
  const v = new El("video");
  if (controls) { v.controls = true; v.setAttribute("controls", ""); }
  v.setAttribute("src", src);
  v.error = code ? { code } : null;
  box.append(v);
  return { box, v };
}

test("decode and unsupported-source errors count; network errors do not", () => {
  assert.equal(undecodable(player({ code: 4 }).v), true);
  assert.equal(undecodable(player({ code: 3 }).v), true);
  assert.equal(undecodable(player({ code: 2 }).v), false);
  const { v } = player({ code: 0 });
  v.networkState = 3; // a failing <source> child: no MediaError
  assert.equal(undecodable(v), true);
  const source = new El("source");
  v.append(source);
  assert.equal(mediaOf(source), v);
  assert.equal(mediaOf(new El("img")), null);
});

test("only WebKitGTK on Linux gets the GStreamer hint", () => {
  assert.equal(isLinuxWebKit(WEBKITGTK), true);
  assert.equal(isLinuxWebKit(CHROME_LINUX), false);
  assert.equal(isLinuxWebKit(WINDOWS_APP), false);
  assert.equal(isLinuxWebKit("Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Version/4.0 Safari/537.36"), false);
});

test("the source address drops the #t= fragment and is absolute", () => {
  assert.equal(mediaSource(player().v, "http://127.0.0.1:8891/#/home"), "http://127.0.0.1:8891/api/media/12/raw");
});

test("a player that cannot decode is replaced by the note, button and Linux hint", () => {
  const { box, v } = player();
  const opened = [];
  const panel = handleMediaError({ target: v }, { doc: doc(), win: win(appShell()), t, ua: WEBKITGTK, open: (url) => opened.push(url) });
  assert.ok(panel);
  assert.equal(box.children[1], panel);
  assert.equal(v.hidden, true);
  assert.equal(v.style.display, "none");
  assert.equal(v.paused, true);
  assert.match(panel.text(), /\[media\.video_unplayable\]/);
  assert.match(panel.text(), /\[media\.linux_decoders\]/);
  assert.ok(panel.text().includes(LINUX_DECODERS_COMMAND));
  const button = panel.find("media-fallback-open");
  assert.equal(button.textContent, "[media.open_system_player]");
  button.click();
  assert.deepEqual(opened, ["http://127.0.0.1:8891/api/media/12/raw"]);
  // Once per element.
  assert.equal(handleMediaError({ target: v }, { doc: doc(), win: win(appShell()), t, ua: WEBKITGTK }), null);
  assert.equal(box.children.length, 2);
});

test("Windows/macOS and browsers: no Linux hint; a browser downloads instead", () => {
  const panel = fallbackPanel(player().v, { doc: doc(), win: win(appShell()), t, ua: WINDOWS_APP });
  assert.doesNotMatch(panel.text(), /linux_decoders/);
  const browser = fallbackPanel(player().v, { doc: doc(), win: win(undefined), t, ua: CHROME_LINUX });
  assert.equal(browser.find("media-fallback-open").textContent, "[action.download]");
});

test("thumbnails are marked, not replaced; network errors are left alone", () => {
  const thumb = player({ controls: false });
  assert.equal(handleMediaError({ target: thumb.v }, { doc: doc(), win: win(), t, ua: WEBKITGTK }), null);
  assert.equal(thumb.v.dataset.mediaFailed, "1");
  assert.equal(thumb.v.title, "[media.video_unplayable]");
  assert.equal(thumb.box.children.length, 1);
  const offline = player({ code: 2 });
  assert.equal(handleMediaError({ target: offline.v }, { doc: doc(), win: win(), t, ua: WEBKITGTK }), null);
  assert.equal(offline.v.dataset.mediaFailed, undefined);
});

test("open in system player: the app saves the file, then opens it", async () => {
  const calls = [];
  const shell = appShell({ openLocal: async (path) => { calls.push(["open", path]); } });
  const save = async (url, opts) => { calls.push(["save", url, opts.filename]); return { state: "saved", path: "/home/u/Videos/run.mp4" }; };
  const result = await openInSystemPlayer("http://127.0.0.1:8891/api/workspace/raw?path=out%2Frun.mp4", { win: win(shell), doc: doc(), save });
  assert.equal(result.state, "opened");
  assert.deepEqual(calls, [
    ["save", "http://127.0.0.1:8891/api/workspace/raw?path=out%2Frun.mp4", "run.mp4"],
    ["open", "/home/u/Videos/run.mp4"],
  ]);
  // Cancelled "Save as": nothing opens.
  calls.length = 0;
  const cancelled = await openInSystemPlayer("/api/media/12/raw", { win: win(shell), doc: doc(), save: async () => ({ state: "cancelled" }) });
  assert.equal(cancelled.state, "cancelled");
  assert.deepEqual(calls, []);
});

test("open in system player: files of other sites go to the system browser", async () => {
  const opened = [];
  const w = { ...win(appShell()), open: (...args) => opened.push(args) };
  const result = await openInSystemPlayer("https://example.com/a.mp4", { win: w, doc: doc(), save: () => assert.fail("no save") });
  assert.equal(result.state, "external");
  assert.deepEqual(opened, [["https://example.com/a.mp4", "_blank", "noopener"]]);
});

test("installed once, capturing (media errors do not bubble), from app.js; both languages", () => {
  const listeners = [];
  const d = { addEventListener: (...args) => listeners.push(args) };
  assert.equal(installMediaFallback({ doc: d, win: win(), t }), true);
  assert.equal(installMediaFallback({ doc: d, win: win(), t }), false);
  assert.equal(listeners.length, 1);
  assert.equal(listeners[0][0], "error");
  assert.equal(listeners[0][2], true);
  const app = readFileSync(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  assert.match(app, /installMediaFallback\(\{ t \}\)/);
  for (const lang of ["en", "zh"]) {
    const dict = readFileSync(new URL(`../../ark_studio/web/js/i18n-${lang}.js`, import.meta.url), "utf8");
    for (const key of [
      "media.video_unplayable", "media.audio_unplayable", "media.error_forbidden", "media.error_not_found",
      "media.open_system_player", "media.linux_decoders",
    ]) {
      assert.ok(dict.includes(`"${key}":`), `${lang} ${key}`);
    }
  }
  const zh = readFileSync(new URL("../../ark_studio/web/js/i18n-zh.js", import.meta.url), "utf8");
  assert.ok(zh.includes('"media.open_system_player": "在系统播放器中打开"'));
});

const flushMicrotasks = () => new Promise((resolve) => setTimeout(resolve, 0));

test("HEAD probe distinguishes HTTP 403 forbidden from codec failure", async () => {
  const { v } = player({ code: 4, src: "/api/media/1522/raw#t=0.1" });
  const calls = [];
  const fetch = async (url, init) => { calls.push([url, init]); return { status: 403 }; };
  const panel = handleMediaError({ target: v }, { doc: doc(), win: win(appShell()), t, ua: WEBKITGTK, fetch });
  assert.ok(panel);
  // Sync fallback is shown immediately before HEAD resolves.
  assert.equal(panel.find("media-fallback-msg").textContent, "[media.video_unplayable]");
  await flushMicrotasks();
  assert.deepEqual(calls, [["http://127.0.0.1:8891/api/media/1522/raw", { method: "HEAD", credentials: "same-origin" }]]);
  assert.equal(panel.find("media-fallback-msg").textContent, "[media.error_forbidden]");
  assert.equal(panel.dataset.mediaErrorStatus, "403");
  assert.equal(panel.find("media-fallback-open"), null);
  assert.equal(panel.find("media-fallback-hint"), null);
});

test("HEAD probe distinguishes HTTP 404 missing file from codec failure", async () => {
  const { v } = player({ code: 4, src: "/api/media/99/raw" });
  const fetch = async () => ({ status: 404 });
  const panel = handleMediaError({ target: v }, { doc: doc(), win: win(appShell()), t, ua: WEBKITGTK, fetch });
  assert.ok(panel);
  await flushMicrotasks();
  assert.equal(panel.find("media-fallback-msg").textContent, "[media.error_not_found]");
  assert.equal(panel.dataset.mediaErrorStatus, "404");
  assert.equal(panel.find("media-fallback-open"), null);
  assert.equal(panel.find("media-fallback-hint"), null);
});

test("HEAD probe keeps codec fallback on HTTP 200 and 206", async () => {
  for (const status of [200, 206]) {
    const { v } = player({ code: 4, src: "/api/media/12/raw" });
    const panel = handleMediaError({ target: v }, {
      doc: doc(), win: win(appShell()), t, ua: WEBKITGTK, fetch: async () => ({ status }),
    });
    assert.ok(panel);
    await flushMicrotasks();
    assert.equal(panel.find("media-fallback-msg").textContent, "[media.video_unplayable]");
    assert.equal(panel.dataset.mediaErrorStatus, undefined);
    assert.ok(panel.find("media-fallback-open"));
    assert.ok(panel.find("media-fallback-hint"));
  }
});

test("cross-origin URLs skip HEAD probe and keep codec fallback", async () => {
  assert.equal(isSameOriginUrl("https://example.com/clip.mp4", win()), false);
  assert.equal(isSameOriginUrl("http://127.0.0.1:8891/api/media/12/raw", win()), true);
  assert.equal(isSameOriginUrl("blob:http://127.0.0.1:8891/abc", win()), false);
  const { v } = player({ code: 4, src: "https://example.com/clip.mp4" });
  let called = false;
  const panel = handleMediaError({ target: v }, {
    doc: doc(), win: win(appShell()), t, ua: WINDOWS_APP,
    fetch: async () => { called = true; return { status: 403 }; },
  });
  assert.ok(panel);
  await flushMicrotasks();
  assert.equal(called, false);
  assert.equal(panel.find("media-fallback-msg").textContent, "[media.video_unplayable]");
  assert.ok(panel.find("media-fallback-open"));
});

test("HEAD probe guards against stale races when panel is removed or media src changes", async () => {
  // 1. Panel removed before HEAD resolves.
  const first = player({ code: 4, src: "/api/media/1/raw" });
  let resolve1;
  const panel1 = handleMediaError({ target: first.v }, {
    doc: doc(), win: win(appShell()), t, ua: WINDOWS_APP,
    fetch: () => new Promise((r) => { resolve1 = r; }),
  });
  panel1.remove();
  resolve1({ status: 403 });
  await flushMicrotasks();
  assert.equal(panel1.find("media-fallback-msg").textContent, "[media.video_unplayable]");

  // 2. Media element reused with a different src before HEAD resolves.
  const second = player({ code: 4, src: "/api/media/2/raw" });
  let resolve2;
  const panel2 = handleMediaError({ target: second.v }, {
    doc: doc(), win: win(appShell()), t, ua: WINDOWS_APP,
    fetch: () => new Promise((r) => { resolve2 = r; }),
  });
  second.v.setAttribute("src", "/api/media/3/raw");
  resolve2({ status: 404 });
  await flushMicrotasks();
  assert.equal(panel2.find("media-fallback-msg").textContent, "[media.video_unplayable]");

  // 3. Missing or failing fetch is safely ignored, and thumbnail title updates on 403.
  const thumb = player({ code: 4, controls: false, src: "/api/media/7/raw" });
  assert.equal(handleMediaError({ target: thumb.v }, {
    doc: doc(), win: win(), t, ua: WINDOWS_APP, fetch: async () => ({ status: 403 }),
  }), null);
  await flushMicrotasks();
  assert.equal(thumb.v.title, "[media.error_forbidden]");

  const noFetch = player({ code: 4, src: "/api/media/8/raw" });
  noFetch.v.dataset.mediaFailed = "1";
  assert.equal(await probeMediaError(noFetch.v, null, { win: win(), t, fetch: null }), null);
  assert.equal(await probeMediaError(noFetch.v, null, { win: win(), t, fetch: async () => { throw new Error("net"); } }), null);
});
