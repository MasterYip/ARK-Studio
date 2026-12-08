// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// web/js/download-link.js: every download goes through saveDownload.
// Browsers keep their own download; ARK Studio 2.1.7+ saves through the
// app ("Save as" dialog, streamed, progress, Show in folder); older apps
// save through the page (showSaveFilePicker, else a blob link). The last
// tests scan the web app so no download button bypasses the helper.
import assert from "node:assert/strict";
import { readFileSync, readdirSync, statSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";
import {
  canSaveAs, dataUrlToBlob, desktopShell, dispositionName, downloadLinkTarget, downloadManager, downloadRoute, exportFileName, installDownloadLinks, isSameOriginDownloadUrl, nameFromUrl, saveAsRoute, saveDownload, saveDownloadAs,
} from "../../ark_studio/web/js/download-link.js";

// ------------------------------------------------------------ a tiny DOM
class El {
  constructor(tag) {
    this.tagName = tag.toUpperCase(); this.children = []; this.attrs = {}; this.listeners = {};
    this.className = ""; this.textContent = ""; this.parent = null; this.clicked = 0;
  }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...kids) { for (const k of kids) { k.parent = this; this.children.push(k); } }
  remove() { if (this.parent) this.parent.children = this.parent.children.filter((c) => c !== this); this.parent = null; }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  click() { this.clicked += 1; for (const fn of this.listeners.click || []) fn({}); }
  get buttons() { return this.children.filter((c) => c.tagName === "BUTTON"); }
}
function fakeDoc() {
  const root = new El("div");
  const body = new El("body");
  const listeners = {};
  return {
    root, body, listeners,
    getElementById: (id) => (id === "toast-root" ? root : null),
    createElement: (tag) => new El(tag),
    addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
  };
}
function fakeWin(desktop, extra = {}) {
  const listeners = {};
  return {
    __ARK_DESKTOP__: desktop, listeners, ...extra,
    addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
    removeEventListener(type, fn) { listeners[type] = (listeners[type] || []).filter((f) => f !== fn); },
    emit(type, detail) { for (const fn of listeners[type] || []) fn({ detail }); },
  };
}
const card = (doc) => doc.root.children[0];
const tick = () => new Promise((r) => setTimeout(r, 0));

function streamResponse(chunks, { status = 200, headers = {} } = {}) {
  let i = 0;
  const h = new Map(Object.entries(headers).map(([k, v]) => [k.toLowerCase(), v]));
  return {
    ok: status >= 200 && status < 300, status,
    headers: { get: (k) => h.get(k.toLowerCase()) ?? null },
    body: { getReader: () => ({ read: async () => (i < chunks.length ? { done: false, value: chunks[i++] } : { done: true }) }) },
    text: async () => new TextDecoder().decode(Buffer.concat(chunks.map((c) => Buffer.from(c)))),
  };
}

// ---------------------------------------------------------------- routes
test("the route follows the shell", () => {
  assert.equal(downloadRoute(fakeWin(undefined)), "browser");
  assert.equal(downloadRoute(fakeWin({ downloads: true })), "browser", "not the ARK shell");
  assert.equal(downloadRoute(fakeWin({ shell: "tauri", saveDownload() {} })), "native", "2.1.7+");
  assert.equal(downloadRoute(fakeWin({ shell: "tauri", downloads: true }, { showSaveFilePicker() {} })), "picker", "2.1.2-2.1.6");
  assert.equal(downloadRoute(fakeWin({ shell: "tauri" }, { showSaveFilePicker() {} })), "picker", "2.1.1");
  assert.equal(downloadRoute(fakeWin({ shell: "tauri" })), "blob");
  assert.equal(desktopShell(fakeWin(null)), null);
  // 2.1.12+: the download manager wins over the Save as dialog; a shell
  // without it (2.1.11 and older) keeps its route.
  const manager = { start() {}, saveBytes() {}, open() {} };
  assert.equal(downloadRoute(fakeWin({ shell: "tauri", saveDownload() {}, downloadManager: manager })), "manager");
  assert.equal(downloadRoute(fakeWin({ shell: "tauri", saveDownload() {}, downloadManager: {} })), "native", "no start(): older");
  assert.equal(downloadRoute(fakeWin({ downloadManager: manager })), "browser", "not the ARK shell");
  assert.equal(downloadManager(fakeWin({ shell: "tauri", downloadManager: manager })), manager);
  assert.equal(downloadManager(fakeWin(undefined)), null);
});

test("2.1.12+: the download manager takes it; the page shows only a short toast", async () => {
  const doc = fakeDoc();
  doc.title = "ARK_Develop · ARK";
  const calls = [];
  const manager = {
    start: async (url, opts) => { calls.push(["start", url, opts]); return { state: "started", id: "7", name: "ARK_Develop.ark.zip" }; },
    saveBytes: async (bytes, name) => { calls.push(["bytes", new TextDecoder().decode(bytes), name]); return { state: "started", id: "8", name }; },
    open: async () => { calls.push(["open"]); },
  };
  const desktop = {
    shell: "tauri", downloadManager: manager,
    saveDownload: () => { throw new Error("the Save as route is not used"); },
  };
  const win = fakeWin(desktop);
  const r = await saveDownload("/api/export?format=project&project=p1", { filename: "ARK_Develop.ark.zip", win, doc });
  assert.deepEqual(r, { state: "started", id: "7", name: "ARK_Develop.ark.zip" });
  assert.deepEqual(calls[0], ["start", "/api/export?format=project&project=p1", { name: "ARK_Develop.ark.zip", source: "ARK_Develop · ARK" }]);
  assert.equal(doc.root.children.length, 1, "one toast, no progress card");
  const toast = card(doc);
  assert.notEqual(toast.getAttribute("data-download-started"), null);
  assert.equal(toast.children[0].textContent, "Download started · view it in Downloads");
  assert.equal(toast.children.some((c) => c.tagName === "PROGRESS"), false);
  toast.buttons.find((b) => b.textContent === "Downloads").click();
  await tick();
  assert.deepEqual(calls.at(-1), ["open"]);
  assert.equal(doc.root.children.length, 0, "opening the manager closes the toast");

  // a second download replaces the toast instead of stacking them
  await saveDownload("/a.zip", { win, doc });
  await saveDownload("/b.zip", { win, doc });
  assert.equal(doc.root.children.length, 1);

  // page-made files go to the manager as bytes
  doc.root.children.length = 0;
  const b = await saveDownload(new Blob(["log line"]), { filename: "run.log", win, doc });
  assert.equal(b.state, "started");
  assert.deepEqual(calls.at(-1), ["bytes", "log line", "run.log"]);
});

test("2.1.12+: a refused hand-off is shown; the dialog's Cancel stays silent", async () => {
  const doc = fakeDoc();
  let reply = async () => { throw "Only files of this ARK server can be saved here."; };
  const win = fakeWin({ shell: "tauri", downloadManager: { start: () => reply(), saveBytes: () => reply() } });
  const r = await saveDownload("https://other.example/x.zip", { filename: "x.zip", win, doc });
  assert.equal(r.state, "failed");
  assert.equal(card(doc).getAttribute("data-download-state"), "err");
  assert.equal(card(doc).children[0].textContent, "Download failed: x.zip (Only files of this ARK server can be saved here.)");
  card(doc).remove();
  reply = async () => ({ state: "cancelled" });
  assert.equal((await saveDownload(new Blob(["x"]), { filename: "a.txt", win, doc })).state, "cancelled");
  assert.equal(doc.root.children.length, 0);
});

test("file names", () => {
  assert.equal(nameFromUrl("/api/agent-sessions/s1/artifacts/download?path=out%2Fplot.png"), "plot.png");
  assert.equal(nameFromUrl("https://h/files/Paper%20draft.pdf"), "Paper draft.pdf");
  assert.equal(nameFromUrl("/api/export?format=project"), "");
  assert.equal(nameFromUrl("blob:http://x/1"), "");
  assert.equal(dispositionName(`attachment; filename="ARK_Develop.ark.zip"; filename*=UTF-8''ARK_Develop.ark.zip`), "ARK_Develop.ark.zip");
  assert.equal(dispositionName("attachment; filename*=UTF-8''%E9%A1%B9%E7%9B%AE.zip"), "项目.zip");
  assert.equal(dispositionName('attachment; filename="a.json"'), "a.json");
  assert.equal(exportFileName("ARK_Develop", "project"), "ARK_Develop.ark.zip");
  assert.equal(exportFileName("项目 一", "project"), "ark-project.ark.zip");
  assert.equal(exportFileName("My Notes", "svg"), "My-Notes-map.svg");
});

test("browsers keep the normal download", async () => {
  const doc = fakeDoc();
  const got = await saveDownload("/api/export?format=project&sessions=1", { filename: "A.ark.zip", win: fakeWin(undefined), doc });
  assert.equal(got.state, "browser");
  assert.equal(doc.body.children.length, 0, "the link is removed again");
  assert.equal(doc.root.children.length, 0, "no app card in browsers");
});

test("2.1.7+: the app saves it; progress, Saved to ..., Show in folder", async () => {
  const doc = fakeDoc();
  const calls = [];
  let finish;
  const desktop = {
    shell: "tauri",
    saveDownload: (url, opts) => { calls.push([url, opts]); return new Promise((r) => { finish = r; }); },
    revealDownload: async (id) => { calls.push(["reveal", id]); },
    cancelDownload: async (t) => { calls.push(["cancel", t]); },
  };
  const win = fakeWin(desktop);
  for (const url of ["/api/export?format=project&project=p1", "/api/export?format=project&project=p1&sessions=1"]) {
    calls.length = 0;
    const p = saveDownload(url, { filename: "ARK_Develop.ark.zip", win, doc });
    await tick();
    assert.equal(calls[0][0], url, "the export URL as given (sessions on and off)");
    assert.equal(calls[0][1].name, "ARK_Develop.ark.zip");
    const ticket = calls[0][1].ticket;
    assert.ok(ticket);
    win.emit("ark-download-progress", { ticket: "other", state: "progress", received: 1, total: 2 });
    win.emit("ark-download-progress", { ticket, state: "progress", name: "ARK_Develop.ark.zip", received: 5 * 1048576, total: 10 * 1048576 });
    assert.match(card(doc).children[0].textContent, /Downloading ARK_Develop\.ark\.zip · 5\.0 MB of 10\.0 MB/);
    finish({ state: "saved", id: "3", name: "ARK_Develop.ark.zip", path: "D:\\dl\\ARK_Develop.ark.zip" });
    assert.deepEqual(await p, { state: "saved", name: "ARK_Develop.ark.zip", path: "D:\\dl\\ARK_Develop.ark.zip" });
    const c = card(doc);
    assert.equal(c.getAttribute("data-download-state"), "ok");
    assert.equal(c.children[0].textContent, "Saved to D:\\dl\\ARK_Develop.ark.zip");
    const reveal = c.buttons.find((b) => b.textContent === "Show in folder");
    reveal.click();
    assert.deepEqual(calls.at(-1), ["reveal", "3"]);
    c.remove();
  }
});

test("2.1.7+: dialog cancelled, page Cancel, server error", async () => {
  const doc = fakeDoc();
  let reply;
  const calls = [];
  const desktop = {
    shell: "tauri",
    saveDownload: (url, opts) => { calls.push(opts.ticket); return reply(); },
    cancelDownload: (t) => { calls.push(["cancel", t]); },
  };
  const win = fakeWin(desktop);
  reply = async () => ({ state: "cancelled" });
  assert.equal((await saveDownload("/x.zip", { win, doc })).state, "cancelled");
  assert.equal(doc.root.children.length, 0, "the dialog's Cancel leaves no card");

  let release;
  reply = () => new Promise((r) => { release = r; });
  const p = saveDownload("/api/export?format=project", { filename: "A.ark.zip", win, doc });
  await tick();
  card(doc).buttons.find((b) => b.textContent === "Cancel").click();
  assert.deepEqual(calls.at(-1), ["cancel", calls.at(-2)]);
  release({ state: "aborted", name: "A.ark.zip" });
  assert.equal((await p).state, "cancelled");
  assert.match(card(doc).children[0].textContent, /Download cancelled/);
  card(doc).remove();

  reply = async () => { throw "Project not found or not accessible for this account."; };
  const failed = await saveDownload("/api/export?format=project", { filename: "A.ark.zip", win, doc });
  assert.equal(failed.state, "failed");
  assert.equal(card(doc).getAttribute("data-download-state"), "err");
  assert.equal(card(doc).children[0].textContent, "Download failed: A.ark.zip (Project not found or not accessible for this account.)");
});

test("2.1.7+: page-made files (logs, prompt exports) go to the app as bytes", async () => {
  const doc = fakeDoc();
  const got = [];
  const desktop = { shell: "tauri", saveDownload() {}, saveBytes: async (bytes, name) => { got.push([new TextDecoder().decode(bytes), name]); return { state: "saved", id: "1", name, path: `C:\\x\\${name}` }; } };
  const r = await saveDownload(new Blob(["hello"]), { filename: "run.log", win: fakeWin(desktop), doc });
  assert.equal(r.state, "saved");
  assert.deepEqual(got, [["hello", "run.log"]]);
});

test("older apps: the system dialog opens from the click, the page streams the file", async () => {
  const doc = fakeDoc();
  const written = [];
  let pickerCalls = 0;
  const writable = { write: async (c) => { written.push(c); }, close: async () => { written.push("closed"); }, abort: async () => {} };
  const win = fakeWin({ shell: "tauri", downloads: true }, {
    showSaveFilePicker: (opts) => { pickerCalls += 1; assert.equal(opts.suggestedName, "ARK_Develop.ark.zip"); return Promise.resolve({ name: "ARK_Develop.ark.zip", createWritable: async () => writable }); },
  });
  const fetched = [];
  const fetchImpl = async (url, init) => { fetched.push([url, init.credentials]); return streamResponse([new Uint8Array(3), new Uint8Array(4)], { headers: { "Content-Length": "7" } }); };
  const p = saveDownload("/api/export?format=project&sessions=1", { filename: "ARK_Develop.ark.zip", win, doc, fetch: fetchImpl });
  assert.equal(pickerCalls, 1, "the picker opens before the first await (user activation)");
  const r = await p;
  assert.equal(r.state, "saved");
  assert.deepEqual(fetched, [["/api/export?format=project&sessions=1", "same-origin"]]);
  assert.equal(written.length, 3);
  assert.equal(written.at(-1), "closed");
  assert.equal(card(doc).children[0].textContent, "Saved to ARK_Develop.ark.zip");
});

test("older apps: a server error is shown, the half file is dropped", async () => {
  const doc = fakeDoc();
  let aborted = false;
  const win = fakeWin({ shell: "tauri" }, {
    showSaveFilePicker: async () => ({ name: "a.zip", createWritable: async () => ({ write: async () => {}, close: async () => {}, abort: async () => { aborted = true; } }) }),
  });
  const fetchImpl = async () => streamResponse([Buffer.from('{"error":"Sign in first"}')], { status: 401 });
  const r = await saveDownload("/api/export?format=project", { filename: "a.zip", win, doc, fetch: fetchImpl });
  assert.equal(r.state, "failed");
  assert.equal(r.error, "Sign in first");
  assert.ok(aborted);
  assert.equal(card(doc).getAttribute("data-download-state"), "err");
});

test("older apps: picker cancelled is silent; no picker means a blob link", async () => {
  const doc = fakeDoc();
  const cancelled = fakeWin({ shell: "tauri" }, { showSaveFilePicker: async () => { throw Object.assign(new Error("x"), { name: "AbortError" }); } });
  let fetched = 0;
  assert.equal((await saveDownload("/a.zip", { win: cancelled, doc, fetch: async () => { fetched += 1; } })).state, "cancelled");
  assert.equal(fetched, 0);
  assert.equal(doc.root.children.length, 0);

  const blobWin = fakeWin({ shell: "tauri" });
  globalThis.URL.createObjectURL ||= () => "blob:x";
  const r = await saveDownload("/api/export?format=project", { filename: "a.zip", win: blobWin, doc,
    fetch: async () => streamResponse([new Uint8Array(2)], { headers: { "Content-Disposition": 'attachment; filename="Real.ark.zip"' } }) });
  assert.equal(r.state, "saved");
  assert.equal(r.name, "Real.ark.zip", "the server's name");
  assert.equal(card(doc).children[0].textContent, "Saved to Downloads: Real.ark.zip");
});

test("in the app every <a download> click goes through saveDownload", async () => {
  const doc = fakeDoc();
  const seen = [];
  const win = fakeWin({ shell: "tauri", saveDownload: async (url, o) => { seen.push([url, o.name]); return { state: "cancelled" }; } });
  assert.equal(installDownloadLinks({ win, doc }), true);
  assert.equal(installDownloadLinks({ win, doc }), false, "once");
  const [onClick] = doc.listeners.click;
  const link = { href: "http://127.0.0.1:1/api/export?format=project", getAttribute: () => "Demo.ark.zip" };
  let prevented = false;
  onClick({ button: 0, target: { closest: (sel) => (sel === "a[download]" ? link : null) }, preventDefault() { prevented = true; } });
  await tick();
  assert.ok(prevented);
  assert.deepEqual(seen, [["http://127.0.0.1:1/api/export?format=project", "Demo.ark.zip"]]);
  onClick({ button: 0, ctrlKey: true, target: { closest: () => link }, preventDefault() { throw new Error("modifier clicks stay"); } });
  onClick({ button: 0, target: { closest: () => null }, preventDefault() { throw new Error("other clicks stay"); } });

  const browserDoc = fakeDoc();
  assert.equal(installDownloadLinks({ win: fakeWin(undefined), doc: browserDoc }), false);
  assert.equal(browserDoc.listeners.click, undefined, "browsers: untouched");
  assert.equal(browserDoc.listeners.contextmenu?.length, 1, "browsers still get right-click download menu");
});

test("saveAsRoute / canSaveAs and saveDownloadAs pick OS path picker on desktop and modern browsers", async () => {
  const manager = { start() { throw new Error("direct manager must not run on saveAs"); }, saveBytes() {}, open() {} };
  const desktop212 = fakeWin({ shell: "tauri", downloadManager: manager, saveDownload() {} });
  assert.equal(downloadRoute(desktop212), "manager");
  assert.equal(saveAsRoute(desktop212), "native");
  assert.equal(canSaveAs(desktop212), true);

  const chromium = fakeWin(undefined, { showSaveFilePicker() {} });
  assert.equal(downloadRoute(chromium), "browser");
  assert.equal(saveAsRoute(chromium), "picker");
  assert.equal(canSaveAs(chromium), true);

  const plainBrowser = fakeWin(undefined);
  assert.equal(saveAsRoute(plainBrowser), "browser");
  assert.equal(canSaveAs(plainBrowser), false);

  // Desktop 2.1.12+: saveDownloadAs bypasses downloadManager and calls native Save As dialog.
  const doc = fakeDoc();
  const nativeCalls = [];
  const winDesk = fakeWin({
    shell: "tauri",
    downloadManager: manager,
    saveDownload: async (url, opts) => {
      nativeCalls.push([url, opts.name]);
      return { state: "saved", id: "9", name: opts.name, path: "D:\\Videos\\clip.mp4" };
    },
  });
  const resDesk = await saveDownloadAs("/api/media/9/raw", { filename: "clip.mp4", win: winDesk, doc });
  assert.deepEqual(nativeCalls, [["/api/media/9/raw", "clip.mp4"]]);
  assert.equal(resDesk.state, "saved");
  assert.equal(resDesk.path, "D:\\Videos\\clip.mp4");

  // Chromium browser: saveDownload(..., { saveAs: true }) opens showSaveFilePicker synchronously.
  const docPick = fakeDoc();
  let pickerOpened = 0;
  const written = [];
  const winPick = fakeWin(undefined, {
    showSaveFilePicker: (opts) => {
      pickerOpened += 1;
      assert.equal(opts.suggestedName, "clip.mp4");
      return Promise.resolve({
        name: "clip.mp4",
        createWritable: async () => ({
          write: async (c) => written.push(c),
          close: async () => written.push("closed"),
          abort: async () => {},
        }),
      });
    },
  });
  const pPick = saveDownload("/api/media/9/raw", {
    saveAs: true,
    filename: "clip.mp4",
    win: winPick,
    doc: docPick,
    fetch: async () => streamResponse([new Uint8Array([1, 2, 3])], { headers: { "Content-Length": "3" } }),
  });
  assert.equal(pickerOpened, 1, "picker opens before first await");
  const resPick = await pPick;
  assert.equal(resPick.state, "saved");
  assert.equal(written.at(-1), "closed");

  // Browser without showSaveFilePicker: clean fallback to browser download.
  const docFallback = fakeDoc();
  const resFallback = await saveDownloadAs("/api/media/9/raw", { filename: "clip.mp4", win: plainBrowser, doc: docFallback });
  assert.equal(resFallback.state, "browser");
});

test("installDownloadLinks installs right-click Direct download / Save as menu in both desktop and browser", async () => {
  // Desktop 2.1.12+
  const deskDoc = fakeDoc();
  const calls = [];
  const menus = [];
  const deskWin = fakeWin({
    shell: "tauri",
    downloadManager: {
      start: async (url, o) => { calls.push(["direct", url, o.name]); return { state: "started", id: "1", name: o.name }; },
    },
    saveDownload: async (url, o) => { calls.push(["saveAs", url, o.name]); return { state: "cancelled" }; },
  });
  installDownloadLinks({ win: deskWin, doc: deskDoc, openMenu: (m) => menus.push(m) });
  const [onCtx] = deskDoc.listeners.contextmenu;
  const anchor = {
    href: "https://ark.test/api/media/7/raw",
    getAttribute: (k) => (k === "download" ? "video.mp4" : null),
  };
  let prevented = false;
  onCtx({
    clientX: 40, clientY: 60,
    target: { closest: (sel) => (sel.includes("a[download]") ? anchor : null) },
    preventDefault() { prevented = true; },
    stopPropagation() {},
  });
  assert.ok(prevented);
  assert.equal(menus.length, 1);
  assert.deepEqual(menus[0].items.map((i) => i.id), ["download-direct", "download-save-as"]);
  assert.deepEqual(menus[0].items.map((i) => i.label), ["Direct download", "Save as…"]);
  await menus[0].items[0].onClick();
  await menus[0].items[1].onClick();
  assert.deepEqual(calls, [
    ["direct", "https://ark.test/api/media/7/raw", "video.mp4"],
    ["saveAs", "https://ark.test/api/media/7/raw", "video.mp4"],
  ]);

  // Browser with data-ark-download-url
  const browserDoc = fakeDoc();
  const browserMenus = [];
  let pickerArgs = null;
  const browserWin = fakeWin(undefined, {
    showSaveFilePicker: (opts) => { pickerArgs = opts; return Promise.reject(Object.assign(new Error("cancel"), { name: "AbortError" })); },
  });
  installDownloadLinks({ win: browserWin, doc: browserDoc, openMenu: (m) => browserMenus.push(m) });
  const [onBrowserCtx] = browserDoc.listeners.contextmenu;
  const customEl = {
    getAttribute: (k) => (k === "data-ark-download-url" ? "/files/report.pdf" : k === "data-ark-download-name" ? "report.pdf" : null),
  };
  let browserPrevented = false;
  onBrowserCtx({
    clientX: 12, clientY: 24,
    target: { closest: () => customEl },
    preventDefault() { browserPrevented = true; },
  });
  assert.ok(browserPrevented);
  assert.equal(browserMenus.length, 1);
  await browserMenus[0].items[1].onClick();
  assert.deepEqual(pickerArgs, { suggestedName: "report.pdf" });

  // Non-download target is untouched
  onBrowserCtx({
    clientX: 1, clientY: 1,
    target: { closest: () => null },
    preventDefault() { throw new Error("non-download element must keep default menu"); },
  });
});

test("dataUrlToBlob and saveDownload handle Mermaid UTF-8 SVGs and base64 data: URLs synchronously", async () => {
  const mermaidUrl = "data:image/svg+xml;charset=utf-8,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%3E%3C%2Fsvg%3E";
  const svgBlob = dataUrlToBlob(mermaidUrl);
  assert.ok(svgBlob instanceof Blob);
  assert.equal(svgBlob.type, "image/svg+xml");
  assert.equal(await svgBlob.text(), '<svg xmlns="http://www.w3.org/2000/svg"></svg>');

  const b64Svg = dataUrlToBlob("data:image/svg+xml;charset=utf-8;base64,PHN2Zz48L3N2Zz4=");
  assert.ok(b64Svg instanceof Blob);
  assert.equal(b64Svg.type, "image/svg+xml");
  assert.equal(await b64Svg.text(), "<svg></svg>");

  const pngBlob = dataUrlToBlob("data:image/png;base64,AAEC");
  assert.ok(pngBlob instanceof Blob);
  assert.equal(pngBlob.type, "image/png");
  assert.deepEqual([...new Uint8Array(await pngBlob.arrayBuffer())], [0, 1, 2]);

  assert.equal(dataUrlToBlob("https://ark.test/a.png"), null);
  assert.equal(dataUrlToBlob("data:image/png;base64,%%%not-base64%%%"), null);
  assert.equal(dataUrlToBlob("data:text/plain,%E0%A4%A"), null);

  // Desktop 2.1.12+ direct download (manager) and Save As (native) both receive Blob bytes, not raw data: URL string.
  const doc = fakeDoc();
  const calls = [];
  const win = fakeWin({
    shell: "tauri",
    downloadManager: {
      start: async () => { throw new Error("data: URL must use saveBytes, not manager.start"); },
      saveBytes: async (bytes, name) => {
        calls.push(["manager.saveBytes", new TextDecoder().decode(bytes), name]);
        return { state: "started", id: "m1", name };
      },
      open: async () => {},
    },
    saveDownload: async () => { throw new Error("data: URL must use saveBytes, not desktop.saveDownload"); },
    saveBytes: async (bytes, name) => {
      calls.push(["desktop.saveBytes", new TextDecoder().decode(bytes), name]);
      return { state: "saved", id: "n1", name, path: `/tmp/${name}` };
    },
  }, { location: { origin: "https://ark.test", href: "https://ark.test/#/home" } });

  const r1 = await saveDownload(mermaidUrl, { filename: "diagram.svg", win, doc });
  assert.equal(r1.state, "started");
  const r2 = await saveDownloadAs(mermaidUrl, { filename: "diagram.svg", win, doc });
  assert.equal(r2.state, "saved");
  assert.deepEqual(calls, [
    ["manager.saveBytes", '<svg xmlns="http://www.w3.org/2000/svg"></svg>', "diagram.svg"],
    ["desktop.saveBytes", '<svg xmlns="http://www.w3.org/2000/svg"></svg>', "diagram.svg"],
  ]);

  // Browser picker route: data: URL converts synchronously BEFORE showSaveFilePicker (user activation intact).
  const pickDoc = fakeDoc();
  let pickerSyncCalls = 0;
  const written = [];
  const pickWin = fakeWin(undefined, {
    showSaveFilePicker: (opts) => {
      pickerSyncCalls += 1;
      assert.equal(opts.suggestedName, "diagram.svg");
      return Promise.resolve({
        name: "diagram.svg",
        createWritable: async () => ({
          write: async (chunk) => written.push(chunk),
          close: async () => written.push("closed"),
          abort: async () => {},
        }),
      });
    },
  });
  const p = saveDownloadAs(mermaidUrl, { filename: "diagram.svg", win: pickWin, doc: pickDoc });
  assert.equal(pickerSyncCalls, 1, "showSaveFilePicker is called synchronously");
  assert.equal((await p).state, "saved");
  assert.ok(written[0] instanceof Blob);
  assert.equal(await written[0].text(), '<svg xmlns="http://www.w3.org/2000/svg"></svg>');
});

test("isSameOriginDownloadUrl and saveDownload cross-origin fallback avoid manager/native/picker errors", async () => {
  const arkWin = fakeWin(undefined, { location: { origin: "https://ark.test", href: "https://ark.test/#/board" } });
  assert.equal(isSameOriginDownloadUrl("/api/media/1/raw", arkWin), true);
  assert.equal(isSameOriginDownloadUrl("files/report.pdf", arkWin), true);
  assert.equal(isSameOriginDownloadUrl("https://ark.test/api/media/1/raw", arkWin), true);
  assert.equal(isSameOriginDownloadUrl("blob:https://ark.test/123", arkWin), true);
  assert.equal(isSameOriginDownloadUrl("data:image/png;base64,AA==", arkWin), true);

  assert.equal(isSameOriginDownloadUrl("https://github.com/org/repo", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("http://ark.test/api/media/1/raw", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("//cdn.other.example/a.png", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("file:///C:/Users/me/doc.pdf", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("javascript:alert(1)", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("mailto:user@example.com", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("#", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("#section", arkWin), false);
  assert.equal(isSameOriginDownloadUrl("", arkWin), false);

  // Non-browser test env (no origin / opaque "null"): allows relative & http(s), still rejects file:/javascript:/mailto:/#
  const noOriginWin = fakeWin(undefined, { location: { origin: "null" } });
  assert.equal(isSameOriginDownloadUrl("/api/media/1/raw", noOriginWin), true);
  assert.equal(isSameOriginDownloadUrl("https://other.example/x.zip", noOriginWin), true);
  assert.equal(isSameOriginDownloadUrl("file:///tmp/a.txt", noOriginWin), false);
  assert.equal(isSameOriginDownloadUrl("javascript:void(0)", noOriginWin), false);
  assert.equal(isSameOriginDownloadUrl("mailto:user@example.com", noOriginWin), false);
  assert.equal(isSameOriginDownloadUrl("#", noOriginWin), false);

  // saveDownload & saveDownloadAs fall back cleanly for cross-origin and file:// URLs without hitting manager/native/picker.
  const doc = fakeDoc();
  const opened = [];
  const deskWin = fakeWin({
    shell: "tauri",
    downloadManager: { start: () => { throw new Error("must not call manager for cross-origin"); } },
    saveDownload: () => { throw new Error("must not call native for cross-origin"); },
  }, {
    location: { origin: "https://ark.test", href: "https://ark.test/#/home" },
    showSaveFilePicker: () => { throw new Error("must not call picker for cross-origin"); },
    open: (url, target, features) => { opened.push([url, target, features]); },
  });

  const extDirect = await saveDownload("https://other.example/files/spec.pdf", { win: deskWin, doc });
  assert.deepEqual(extDirect, { state: "browser", name: "spec.pdf" });
  const extSaveAs = await saveDownloadAs("https://other.example/files/spec.pdf", { filename: "spec.pdf", win: deskWin, doc });
  assert.deepEqual(extSaveAs, { state: "browser", name: "spec.pdf" });
  const fileRes = await saveDownloadAs("file:///C:/docs/a.pdf", { filename: "a.pdf", win: deskWin, doc });
  assert.deepEqual(fileRes, { state: "browser", name: "a.pdf" });
  assert.deepEqual(opened, [
    ["https://other.example/files/spec.pdf", "_blank", "noopener"],
    ["https://other.example/files/spec.pdf", "_blank", "noopener"],
    ["file:///C:/docs/a.pdf", "_blank", "noopener"],
  ]);
});

test("downloadLinkTarget rejects empty, javascript:, and # placeholder hrefs", () => {
  const mk = (attrs, href = "") => ({
    closest: () => ({
      href,
      getAttribute: (k) => (k in attrs ? attrs[k] : null),
    }),
  });
  assert.equal(downloadLinkTarget(mk({ download: "a.txt", href: "#" }, "https://ark.test/#")), null);
  assert.equal(downloadLinkTarget(mk({ download: "a.txt", href: "#top" }, "https://ark.test/#top")), null);
  assert.equal(downloadLinkTarget(mk({ download: "a.txt", href: "javascript:void(0)" }, "javascript:void(0)")), null);
  assert.equal(downloadLinkTarget(mk({ download: "a.txt", href: "JAVASCRIPT:alert(1)" }, "JAVASCRIPT:alert(1)")), null);
  assert.equal(downloadLinkTarget(mk({ download: "a.txt" }, "")), null);
  assert.equal(downloadLinkTarget(mk({ "data-ark-download-url": "#" })), null);
  assert.equal(downloadLinkTarget(mk({ "data-ark-download-url": "javascript:void(0)" })), null);

  const valid = downloadLinkTarget(mk({ download: "a.txt", href: "/api/media/1/raw" }, "https://ark.test/api/media/1/raw"));
  assert.equal(valid?.url, "https://ark.test/api/media/1/raw");
  assert.equal(valid?.filename, "a.txt");
});

test("export-menu downloadBundle keeps picker user activation synchronous and suppresses misleading toasts", async () => {
  async function loadExportMenu({ route = "picker", saveAsResult = { state: "saved" }, saveResult = { state: "browser" }, checkCalls, toasts, saveCalls }) {
    const context = vm.createContext({ Set, Promise, Math, Number, String, Error });
    const src = read("export-menu.js");
    const mod = new vm.SourceTextModule(src, { identifier: "export-menu.js", context });
    await mod.link(async (spec) => {
      const stubs = {
        "./i18n.js": { t: (k, v) => `${k}:${JSON.stringify(v || {})}` },
        "./api.js": {
          bundleExportUrl: (uids, opts) => `/api/bundle?u=${uids.join(",")}&d=${opts.depth}`,
          checkBundleExport: async (uids, opts) => {
            checkCalls.push({ uids, opts });
            return { nodes: uids.length, files: 2, bytes: 2048 };
          },
        },
        "./components.js": { toast: (msg, kind) => toasts.push({ msg, kind }) },
        "./state.js": { S: { project: { id: "p1" } } },
        "./download-link.js": {
          saveAsRoute: () => route,
          saveDownload: (url, opts) => { saveCalls.push(["direct", url, opts]); return Promise.resolve(saveResult); },
          saveDownloadAs: (url, opts) => { saveCalls.push(["saveAs", url, opts]); return Promise.resolve(saveAsResult); },
        },
      };
      const vals = stubs[spec];
      return new vm.SyntheticModule(Object.keys(vals), function () {
        for (const [k, v] of Object.entries(vals)) this.setExport(k, v);
      }, { context });
    });
    await mod.evaluate();
    return mod.namespace;
  }

  // 1. Browser picker route: saveDownloadAs MUST run synchronously BEFORE any await, with no started toast.
  {
    const checkCalls = [], toasts = [], saveCalls = [];
    const { downloadBundle } = await loadExportMenu({ route: "picker", saveAsResult: { state: "cancelled" }, checkCalls, toasts, saveCalls });
    const p = downloadBundle(["u1"], 1, "p1", { saveAs: true });
    assert.equal(saveCalls.length, 1, "picker saveDownloadAs runs synchronously before first await");
    assert.equal(checkCalls.length, 0, "does not await checkBundleExport before picker");
    await p;
    assert.equal(toasts.length, 0, "no misleading started toast on picker route");
  }

  // 2. Desktop native route: cancelling Save As dialog shows NO started toast.
  {
    const checkCalls = [], toasts = [], saveCalls = [];
    const { downloadBundle } = await loadExportMenu({ route: "native", saveAsResult: { state: "cancelled" }, checkCalls, toasts, saveCalls });
    await downloadBundle(["u1"], 0, "p1", { saveAs: true });
    assert.equal(checkCalls.length, 1);
    assert.equal(saveCalls.length, 1);
    assert.equal(toasts.length, 0, "no misleading started toast when native Save As is cancelled");
  }

  // 3. Browser fallback route (no showSaveFilePicker): shows started toast.
  {
    const checkCalls = [], toasts = [], saveCalls = [];
    const { downloadBundle } = await loadExportMenu({ route: "browser", saveAsResult: { state: "browser" }, checkCalls, toasts, saveCalls });
    await downloadBundle(["u1"], 1, "p1", { saveAs: true });
    assert.equal(toasts.length, 1);
    assert.match(toasts[0].msg, /^export_bundle\.started:/);
  }
});

test("inspector media list guards download/save-as buttons against external bookmarks and file:// URIs", () => {
  const inspectorSrc = read("inspector.js");
  assert.match(inspectorSrc, /import \{[^}]*isSameOriginDownloadUrl[^}]*\} from "\.\/download-link\.js"/);
  assert.match(inspectorSrc, /const canDownload = Boolean\(rawHref\) && \(Boolean\(item\.raw_url\) \|\| isSameOriginDownloadUrl\(rawHref\)\);/);
  assert.match(inspectorSrc, /canDownload \? h\("a", \{\s*class: "media-dl"/);
  assert.match(inspectorSrc, /canDownload \? h\("button", \{\s*class: "media-save-as"/);
  const cssSrc = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  assert.match(cssSrc, /\.sw-media-actions\{[^}]*flex-wrap:wrap[^}]*gap:4px 6px/);
});

// ------------------------------------------------ every button, by source
const WEB = new URL("../../ark_studio/web/js/", import.meta.url);
function sources(dir = WEB, out = []) {
  for (const name of readdirSync(dir)) {
    const url = new URL(name, dir);
    if (statSync(url).isDirectory()) sources(new URL(`${name}/`, dir), out);
    else if (name.endsWith(".js")) out.push([url.pathname.split("/web/js/")[1], readFileSync(url, "utf8")]);
  }
  return out;
}
const ALL = sources();
const read = (rel) => ALL.find(([f]) => f === rel)[1];

test("no script starts a download behind the helper's back", () => {
  for (const [file, text] of ALL) {
    if (file === "download-link.js") continue;
    assert.doesNotMatch(text, /\.download\s*=/, `${file}: a script-made <a download>; use saveDownload`);
    assert.doesNotMatch(text, /location\.href\s*=\s*(?:exportUrl|bundleExportUrl|api\.\w*Url)/, `${file}: navigating to a download; use saveDownload`);
    assert.doesNotMatch(text, /window\.open\([^)]*(?:exportUrl|rawUrl|download)/i, `${file}: a download in a new window; use saveDownload`);
  }
});

test("the known download buttons use the helper or a plain <a download> the app catches", () => {
  const viaHelper = {
    "views/settings.js": /download: exportFileName\(project\.name, "project"\)/, // Settings > Data > Export project (<a download>)
    "app.js": /saveDownload\(exportUrl\(format/, // Export JSON / Markdown / CSV / SVG
    "export-menu.js": /saveDownload\(bundleExportUrl\(/, // Export as Markdown bundle
    "dom.js": /return saveDownload\(blob/, // task log, prompt library export
  };
  for (const [file, re] of Object.entries(viaHelper)) assert.match(read(file), re, file);
  const historyDownloads = read("session-library.js").match(/saveDownload\(sessionContextApi\.rawUrl\(item\.id\), \{ filename: `\$\{item\.id\}\.jsonl` \}\)/g);
  assert.equal(historyDownloads?.length, 2, "the transcript action and the history row menu both save the named JSONL");
  const anchors = {
    "session-workspace.js": 3, // artifact / image / file Download
    "views/editor.js": 2, // editor Download (toolbar, binary view)
  };
  for (const [file, n] of Object.entries(anchors)) {
    const count = (read(file).match(/h\("a", \{[^}]*\bdownload: /g) || []).length;
    assert.equal(count, n, `${file}: <a download> links (caught by installDownloadLinks)`);
  }
  assert.match(read("app.js"), /installDownloadLinks\(\);/, "the app installs the link handler at start");
  assert.match(read("app.js"), /setDownloadText\(t\);/);
});

test("the download strings exist in both languages", () => {
  const keys = ["preparing", "progress", "progress_total", "saved", "saved_downloads", "show_folder", "failed", "cancel", "cancelled", "started", "open_manager", "direct", "save_as"];
  for (const lang of ["en", "zh"]) {
    const text = read(`i18n-${lang}.js`);
    for (const k of keys) assert.match(text, new RegExp(`"download\\.${k}":`), `${lang}: download.${k}`);
  }
  assert.match(read("i18n-zh.js"), /"download\.show_folder": "打开文件夹"/);
  assert.match(read("i18n-zh.js"), /"download\.saved": "已保存到 \{path\}"/);
  assert.match(read("i18n-zh.js"), /"download\.started": "已开始下载 · 在下载管理中查看"/);
  assert.match(read("i18n-zh.js"), /"download\.direct": "直接下载"/);
  assert.match(read("i18n-zh.js"), /"download\.save_as": "另存为…"/);
});
