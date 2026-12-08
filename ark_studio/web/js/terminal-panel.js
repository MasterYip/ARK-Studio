// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Terminal panel: interactive shells in the project folder, like VS
// Code's integrated terminal. Each tab is a shell on a pseudo-terminal on
// the server (/api/workspace/terminals/shells, routes_shells.go) drawn by
// xterm.js (web/vendor/xterm) over a WebSocket: colours, full-screen
// programs, line editing, Ctrl+C, resize. A shell keeps running when the
// page reloads; the panel reattaches and replays its recent output.
// One panel is created per page and kept alive while hidden or moved.

import { clear, h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api, appUrl, authenticatedUrl } from "./api.js";
import { toast } from "./components.js";
import { openContextMenu } from "./context-menu.js";
import { getShortcut, shortcutMatches } from "./shortcuts.js";
import {
  terminalTheme, socketUrl, reconnectDelay, terminalKeyAction, tabLabel, nextActive, exitNotice, clampFontSize,
} from "./terminal-model.js";

const SHELLS = "/api/workspace/terminals/shells";
const FONT_KEY = "ark.terminal.fontSize";
const COPY_ON_SELECT_KEY = "ark.terminal.copyOnSelect";
const MAC = /Mac|iPhone|iPad/.test(globalThis.navigator?.platform || "");

let xtermLoad = null;
export function loadXterm() {
  if (!xtermLoad) {
    if (!document.querySelector("link[data-ark-xterm]")) {
      document.head.appendChild(h("link", { rel: "stylesheet", href: appUrl("vendor/xterm/xterm.css"), "data-ark-xterm": "1" }));
    }
    xtermLoad = Promise.all([
      import("../vendor/xterm/xterm.js"),
      import("../vendor/xterm/addon-fit.js"),
      import("../vendor/xterm/addon-web-links.js"),
      import("../vendor/xterm/addon-unicode11.js"),
      import("../vendor/xterm/addon-search.js"),
    ]).then(([core, fit, links, unicode, search]) => ({
      Terminal: core.Terminal, FitAddon: fit.FitAddon, WebLinksAddon: links.WebLinksAddon,
      Unicode11Addon: unicode.Unicode11Addon, SearchAddon: search.SearchAddon,
    })).catch((error) => { xtermLoad = null; throw error; });
  }
  return xtermLoad;
}

function readStored(key, fallback) {
  try { return localStorage.getItem(key) ?? fallback; } catch { return fallback; }
}
function writeStored(key, value) {
  try { localStorage.setItem(key, String(value)); } catch { /* storage unavailable */ }
}

function isDark() {
  return document.documentElement.dataset.theme !== "light";
}

export function themeNow() {
  const css = getComputedStyle(document.documentElement);
  const vars = {};
  for (const name of ["--bg2", "--lane", "--ink", "--accent", "--accent-2"]) vars[name] = css.getPropertyValue(name);
  return terminalTheme(isDark(), vars);
}

export function monoFont() {
  const mono = getComputedStyle(document.documentElement).getPropertyValue("--mono").trim();
  return mono || "ui-monospace, Consolas, monospace";
}

export function createTerminalPanel() {
  let destroyed = false;
  let lib = null;
  let loaded = false;
  let loading = null;
  let shells = [];               // shells offered by the server (Windows)
  let blocked = "";              // why terminals are unavailable here
  let off = false;               // the server switch is off (terminal_settings.go)
  let canEnable = false;         // ... and this person may turn it on
  const tabs = new Map();        // id -> tab
  let order = [];
  let active = "";
  let fontSize = clampFontSize(readStored(FONT_KEY, 13));
  let copyOnSelect = readStored(COPY_ON_SELECT_KEY, "0") === "1";
  const encoder = new TextEncoder();

  const root = h("section", { class: "wb-terminal term-panel", "aria-label": t("files.terminal") });
  const tabStrip = h("div", { class: "term-tabs", role: "tablist", "aria-label": t("terminal.tabs") });
  const newBtn = h("button", {
    class: "icon-btn term-new", type: "button", title: t("terminal.new"), "aria-label": t("terminal.new"),
    onclick: () => newTerminal(),
  }, icon("plus", "sm"));
  const shellBtn = h("button", {
    class: "icon-btn term-shell-menu", type: "button", title: t("terminal.new_with"), "aria-label": t("terminal.new_with"),
    hidden: true, onclick: (event) => shellMenu(event),
  }, icon("chevron", "sm"));
  const findBtn = h("button", {
    class: "icon-btn", type: "button", title: t("terminal.find"), "aria-label": t("terminal.find"),
    onclick: () => toggleFind(true),
  }, icon("search", "sm"));
  const killBtn = h("button", {
    class: "icon-btn", type: "button", title: t("terminal.kill"), "aria-label": t("terminal.kill"),
    onclick: () => { if (active) killTab(active); },
  }, icon("trash", "sm"));
  const status = h("span", { class: "term-status", "aria-live": "polite" });
  const findInput = h("input", {
    class: "input term-find-input", type: "search", spellcheck: false,
    placeholder: t("terminal.find"), "aria-label": t("terminal.find"),
  });
  const findBar = h("div", { class: "term-find", hidden: true },
    findInput,
    h("button", { class: "icon-btn", type: "button", title: t("terminal.find_prev"), "aria-label": t("terminal.find_prev"),
      onclick: () => find(-1) }, icon("arrowUp", "sm")),
    h("button", { class: "icon-btn", type: "button", title: t("terminal.find_next"), "aria-label": t("terminal.find_next"),
      onclick: () => find(1) }, icon("arrowDown", "sm")),
    h("button", { class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"),
      onclick: () => toggleFind(false) }, icon("x", "sm")));
  findInput.addEventListener("input", () => find(1, true));
  findInput.addEventListener("keydown", (event) => {
    if (event.key === "Enter") { event.preventDefault(); find(event.shiftKey ? -1 : 1); }
    if (event.key === "Escape") { event.preventDefault(); toggleFind(false); }
  });
  const body = h("div", { class: "term-body" });
  const note = h("div", { class: "term-note", hidden: true });
  root.append(
    h("div", { class: "term-head" }, tabStrip, newBtn, shellBtn, h("span", { class: "spacer" }), status, findBtn, killBtn),
    findBar, body, note);

  function showNote(text, action = null) {
    note.hidden = !text;
    clear(note);
    if (!text) return;
    note.append(h("span", null, text));
    if (action) note.append(" ", action);
  }

  // Terminals are off on this server: who can turn them on, or a button.
  function showOff() {
    if (!canEnable) { showNote(`${blocked} ${t("terminal.off_ask")}`); return; }
    const button = h("button", {
      class: "primary-btn sm", type: "button", "data-terminal-enable": "",
      onclick: async () => {
        button.disabled = true;
        try {
          await api.saveTerminalSettings({ enabled: true });
        } catch (err) {
          button.disabled = false;
          showNote(err.message);
          return;
        }
        loaded = false;
        blocked = "";
        off = false;
        canEnable = false;
        showNote("");
        start();
      },
    }, t("terminal.off_enable"));
    showNote(blocked, button);
  }

  // ------------------------------------------------------------ tabs
  function paintTabs() {
    tabStrip.replaceChildren(...order.map((id) => {
      const tab = tabs.get(id);
      const label = tabLabel(tab.info);
      const ended = tab.state === "exited";
      const button = h("button", {
        class: `term-tab${id === active ? " on" : ""}${ended ? " ended" : ""}`, type: "button", role: "tab",
        "aria-selected": id === active ? "true" : "false", title: tab.processTitle || label,
        onclick: () => activate(id),
        ondblclick: () => renameTab(id),
        oncontextmenu: (event) => { event.preventDefault(); tabMenu(event, id); },
        onauxclick: (event) => { if (event.button === 1) { event.preventDefault(); killTab(id); } },
      },
        icon("terminal", "sm"),
        h("span", { class: "name" }, label),
        tab.state === "connecting" || tab.state === "reconnecting" ? h("span", { class: "term-dot", title: t("terminal.reconnecting") }) : null,
        h("span", {
          class: "term-tab-close", role: "button", tabindex: "-1", title: t("terminal.kill"), "aria-label": t("terminal.kill"),
          onclick: (event) => { event.stopPropagation(); killTab(id); },
        }, icon("x", "sm")));
      return button;
    }));
    killBtn.disabled = !active;
    findBtn.disabled = !active;
    shellBtn.hidden = !shells.length;
    const tab = tabs.get(active);
    status.textContent = tab ? statusText(tab) : "";
    root.dataset.terminals = String(order.length);
  }

  function statusText(tab) {
    if (tab.state === "reconnecting" || tab.state === "connecting") return t("terminal.reconnecting");
    if (tab.state === "exited") return t("terminal.ended");
    const info = tab.info || {};
    const parts = [];
    if (info.cwd) parts.push(info.cwd);
    if (info.account) parts.push(t("terminal.as_account", { account: info.account }));
    return parts.join(" · ");
  }

  function activate(id) {
    if (!tabs.has(id)) return;
    active = id;
    for (const [key, tab] of tabs) tab.host.hidden = key !== id;
    paintTabs();
    const tab = tabs.get(id);
    requestAnimationFrame(() => {
      if (destroyed || active !== id) return;
      fitTab(tab);
      tab.term.focus();
    });
  }

  function tabMenu(event, id) {
    const tab = tabs.get(id);
    if (!tab) return;
    const selection = tab.term.hasSelection();
    openContextMenu({
      x: event.clientX, y: event.clientY,
      items: [
        { label: t("terminal.copy"), icon: "copy", disabled: !selection, onClick: () => copySelection(tab) },
        { label: t("terminal.paste"), icon: "file", onClick: () => pasteInto(tab) },
        { label: t("terminal.select_all"), onClick: () => tab.term.selectAll() },
        { separator: true },
        { label: t("terminal.find"), icon: "search", onClick: () => { activate(id); toggleFind(true); } },
        { label: t("terminal.clear"), onClick: () => tab.term.clear() },
        { label: t("terminal.copy_on_select"), checked: copyOnSelect, onClick: () => {
          copyOnSelect = !copyOnSelect;
          writeStored(COPY_ON_SELECT_KEY, copyOnSelect ? "1" : "0");
        } },
        { label: t("terminal.font_larger"), icon: "zoomIn", onClick: () => setFontSize(fontSize + 1) },
        { label: t("terminal.font_smaller"), icon: "zoomOut", onClick: () => setFontSize(fontSize - 1) },
        { separator: true },
        { label: t("terminal.rename"), icon: "edit", onClick: () => renameTab(id) },
        { label: t("terminal.kill"), icon: "trash", danger: true, onClick: () => killTab(id) },
      ],
    });
  }

  function shellMenu(event) {
    const rect = event.currentTarget.getBoundingClientRect();
    openContextMenu({
      x: rect.left, y: rect.bottom + 4, returnFocus: event.currentTarget,
      items: shells.map((name) => ({ label: t(`terminal.shell_${name}`), icon: "terminal", onClick: () => newTerminal({ shell: name }) })),
    });
  }

  async function renameTab(id) {
    const tab = tabs.get(id);
    if (!tab) return;
    const name = h("span", { class: "name" });
    const input = h("input", { class: "input term-rename", type: "text", value: tabLabel(tab.info), maxlength: "80", spellcheck: false });
    const button = [...tabStrip.children][order.indexOf(id)];
    const label = button?.querySelector(".name");
    if (!label) return;
    label.replaceWith(input);
    input.focus();
    input.select();
    let done = false;
    const finish = async (save) => {
      if (done) return;
      done = true;
      const title = input.value.trim();
      input.replaceWith(name);
      if (save && title && title !== tabLabel(tab.info)) {
        try {
          const data = await api.shellRename(id, title);
          tab.info = { ...tab.info, ...data.terminal };
        } catch (err) { toast(err.message, "err"); }
      }
      paintTabs();
      if (active === id) tab.term.focus();
    };
    input.addEventListener("keydown", (event) => {
      event.stopPropagation();
      if (event.key === "Enter") { event.preventDefault(); finish(true); }
      if (event.key === "Escape") { event.preventDefault(); finish(false); }
    });
    input.addEventListener("blur", () => finish(true));
    input.addEventListener("click", (event) => event.stopPropagation());
  }

  async function killTab(id) {
    const tab = tabs.get(id);
    if (!tab) return;
    disposeTab(tab);
    tabs.delete(id);
    const was = order;
    order = order.filter((x) => x !== id);
    if (active === id) active = nextActive(was, id, active);
    paintTabs();
    if (active) activate(active);
    api.shellKill(id).catch(() => {});
  }

  function disposeTab(tab) {
    tab.disposed = true;
    clearTimeout(tab.retryTimer);
    try { tab.socket?.close(); } catch { /* closed */ }
    tab.socket = null;
    tab.term.dispose();
    tab.host.remove();
  }

  // ------------------------------------------------------------ xterm
  function makeTab(info) {
    const host = h("div", { class: "term-host", hidden: true, dataset: { terminalId: info.id } });
    body.appendChild(host);
    const term = new lib.Terminal({
      allowProposedApi: true,
      cursorBlink: true,
      fontFamily: monoFont(),
      fontSize,
      lineHeight: 1.15,
      scrollback: 10000,
      theme: themeNow(),
      macOptionIsMeta: true,
      rightClickSelectsWord: false,
      windowsPty: info.shell && /^(pwsh|powershell|cmd)$/.test(info.shell) ? { backend: "conpty" } : undefined,
    });
    const fit = new lib.FitAddon();
    const search = new lib.SearchAddon();
    term.loadAddon(fit);
    term.loadAddon(search);
    term.loadAddon(new lib.WebLinksAddon((event, uri) => {
      event.preventDefault?.();
      window.open(uri, "_blank", "noopener,noreferrer");
    }));
    const unicode = new lib.Unicode11Addon();
    term.loadAddon(unicode);
    term.unicode.activeVersion = "11";
    term.open(host);
    const tab = {
      id: info.id, info, host, term, fit, search, socket: null, offset: 0, state: "connecting",
      attempt: 0, retryTimer: null, disposed: false, pending: [], processTitle: "",
    };
    term.attachCustomKeyEventHandler((event) => {
      // The command palette and the Assistant keep their shortcuts.
      if (event.type === "keydown" && (shortcutMatches(event, getShortcut("palette")) || shortcutMatches(event, getShortcut("chat")))) {
        return false;
      }
      const action = terminalKeyAction(event, { hasSelection: term.hasSelection(), mac: MAC });
      if (!action) return true;
      event.preventDefault();
      if (action === "copy") copySelection(tab);
      else if (action === "paste") pasteInto(tab);
      else if (action === "find") toggleFind(true);
      return false;
    });
    term.onData((data) => sendInput(tab, encoder.encode(data)));
    term.onBinary((data) => {
      const bytes = new Uint8Array(data.length);
      for (let i = 0; i < data.length; i += 1) bytes[i] = data.charCodeAt(i) & 0xff;
      sendInput(tab, bytes);
    });
    term.onResize(({ cols, rows }) => sendControl(tab, { type: "resize", cols, rows }));
    term.onTitleChange((title) => { tab.processTitle = String(title || ""); paintTabs(); });
    term.onSelectionChange(() => {
      if (copyOnSelect && term.hasSelection()) navigator.clipboard?.writeText(term.getSelection()).catch(() => {});
    });
    host.addEventListener("contextmenu", (event) => { event.preventDefault(); tabMenu(event, tab.id); });
    return tab;
  }

  function copySelection(tab) {
    const text = tab.term.getSelection();
    if (!text) return;
    navigator.clipboard?.writeText(text).then(() => tab.term.clearSelection()).catch(() => toast(t("terminal.clipboard_denied"), "err"));
  }

  async function pasteInto(tab) {
    try {
      const text = await navigator.clipboard.readText();
      // term.paste wraps the text in bracketed-paste markers when the
      // program asked for them, and normalises line endings.
      if (text) tab.term.paste(text);
    } catch {
      toast(t("terminal.clipboard_denied"), "err");
    }
    tab.term.focus();
  }

  function fitTab(tab) {
    if (!tab || tab.disposed || tab.host.hidden || !tab.host.clientWidth || !tab.host.clientHeight) return;
    try { tab.fit.fit(); } catch { /* not laid out yet */ }
  }

  function setFontSize(size) {
    fontSize = clampFontSize(size);
    writeStored(FONT_KEY, fontSize);
    for (const tab of tabs.values()) tab.term.options.fontSize = fontSize;
    fitTab(tabs.get(active));
  }

  function applyTheme() {
    const theme = themeNow();
    const fontFamily = monoFont();
    for (const tab of tabs.values()) {
      tab.term.options.theme = theme;
      tab.term.options.fontFamily = fontFamily;
    }
  }

  let findOpen = false;
  function toggleFind(open) {
    findOpen = Boolean(open) && Boolean(active);
    findBar.hidden = !findOpen;
    if (findOpen) { findInput.focus(); findInput.select(); return; }
    const tab = tabs.get(active);
    tab?.search.clearDecorations?.();
    tab?.term.focus();
  }

  function find(direction, incremental = false) {
    const tab = tabs.get(active);
    const query = findInput.value;
    if (!tab || !query) return;
    const opts = { incremental, decorations: {
      matchOverviewRuler: "#888", activeMatchColorOverviewRuler: "#f59e0b",
      matchBackground: "#f59e0b55", activeMatchBackground: "#f59e0baa",
    } };
    if (direction < 0) tab.search.findPrevious(query, opts);
    else tab.search.findNext(query, opts);
  }

  // ------------------------------------------------------------ socket
  function sendInput(tab, bytes) {
    if (tab.state === "exited" || !bytes.length) return;
    const socket = tab.socket;
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(bytes);
      return;
    }
    // Typed while reconnecting: kept briefly, sent once connected.
    const queued = tab.pending.reduce((n, b) => n + b.length, 0);
    if (queued + bytes.length <= 64 * 1024) tab.pending.push(bytes);
  }

  function sendControl(tab, message) {
    const socket = tab.socket;
    if (socket && socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(message));
  }

  async function connect(tab) {
    if (tab.disposed || tab.state === "exited") return;
    tab.state = tab.attempt ? "reconnecting" : "connecting";
    paintTabs();
    let data;
    try {
      data = await api.shellTicket(tab.id);
    } catch (err) {
      if (tab.disposed) return;
      if (err.status === 404) {
        // The server no longer has it (restarted, or ended long ago).
        markEnded(tab, t("terminal.gone"));
        return;
      }
      if (err.status === 403) {
        markEnded(tab, err.message);
        return;
      }
      scheduleReconnect(tab);
      return;
    }
    if (tab.disposed) return;
    const url = socketUrl(authenticatedUrl(appUrl(data.url.replace(/^\//, ""))), data.ticket, tab.offset);
    let socket;
    try {
      socket = new WebSocket(url);
    } catch {
      scheduleReconnect(tab);
      return;
    }
    socket.binaryType = "arraybuffer";
    tab.socket = socket;
    let greeted = false;
    socket.onmessage = (event) => {
      if (tab.disposed || tab.socket !== socket) return;
      if (typeof event.data !== "string") {
        const bytes = new Uint8Array(event.data);
        tab.offset += bytes.length;
        tab.term.write(bytes);
        return;
      }
      let message;
      try { message = JSON.parse(event.data); } catch { return; }
      if (message.type === "hello") {
        greeted = true;
        if (message.reset && tab.offset > 0) tab.term.reset();
        tab.offset = Number(message.offset) || 0;
        tab.info = { ...tab.info, ...(message.terminal || {}) };
        tab.state = "open";
        tab.attempt = 0;
        // Tell the shell the panel's size, then send what was typed meanwhile.
        fitTab(tab);
        sendControl(tab, { type: "resize", cols: tab.term.cols, rows: tab.term.rows });
        for (const bytes of tab.pending.splice(0)) socket.send(bytes);
        paintTabs();
      } else if (message.type === "exit") {
        tab.term.write(`\r\n\x1b[2m${exitNotice(message.code, message.reason, t)}\x1b[0m\r\n`);
        tab.state = "exited";
        tab.info = { ...tab.info, status: "exited", exit_code: message.code };
        paintTabs();
      }
    };
    socket.onclose = () => {
      if (tab.socket !== socket) return;
      tab.socket = null;
      if (tab.disposed || tab.state === "exited") return;
      if (greeted) tab.attempt = 0; // a working connection dropped: retry at once
      scheduleReconnect(tab);
    };
  }

  function scheduleReconnect(tab) {
    if (tab.disposed || destroyed) return;
    tab.state = "reconnecting";
    paintTabs();
    clearTimeout(tab.retryTimer);
    tab.retryTimer = setTimeout(() => connect(tab), reconnectDelay(tab.attempt));
    tab.attempt += 1;
  }

  function markEnded(tab, text) {
    tab.state = "exited";
    tab.term.write(`\r\n\x1b[2m${String(text || "").replace(/[\x00-\x1f]/g, " ")}\x1b[0m\r\n`);
    paintTabs();
  }

  // ------------------------------------------------------------ lifecycle
  function addTab(info, { focus = true } = {}) {
    const tab = makeTab(info);
    tabs.set(info.id, tab);
    order.push(info.id);
    if (info.status === "exited") {
      tab.state = "exited";
    }
    if (focus || !active) activate(info.id);
    else paintTabs();
    connect(tab);
    return tab;
  }

  function currentSize() {
    const tab = tabs.get(active);
    if (tab) return { cols: tab.term.cols, rows: tab.term.rows };
    // Before the first terminal: estimate from the panel.
    const width = body.clientWidth || 800;
    const height = body.clientHeight || 240;
    return {
      cols: Math.max(20, Math.floor((width - 16) / (fontSize * 0.6))),
      rows: Math.max(5, Math.floor((height - 8) / (fontSize * 1.15 * 1.2))),
    };
  }

  let creating = 0;
  async function newTerminal({ cwd = "", shell = "" } = {}) {
    creating += 1;
    try {
      try {
        await ensureLoaded();
      } catch (err) {
        showNote(t("terminal.load_failed", { error: err.message }));
        return;
      }
      if (blocked) { showNote(blocked); return; }
      try {
        const size = currentSize();
        const data = await api.shellCreate({ cwd, shell, cols: size.cols, rows: size.rows });
        if (destroyed) return;
        showNote("");
        addTab(data.terminal);
      } catch (err) {
        if (err.status === 403) showNote(err.message);
        else toast(err.message, "err");
      }
    } finally {
      creating -= 1;
    }
  }

  async function ensureLoaded() {
    if (loaded) return;
    if (!loading) {
      loading = (async () => {
        lib = await loadXterm();
        let list;
        try {
          list = await api.shellList();
        } catch (err) {
          if (err.status === 403 || err.status === 401) {
            blocked = err.message;
            loaded = true;
            return;
          }
          throw err;
        }
        if (list.enabled === false) {
          blocked = t("server.error.TERMINAL_DISABLED");
          off = true;
          canEnable = Boolean(list.can_enable);
          loaded = true;
          return;
        }
        shells = Array.isArray(list.shells) ? list.shells : [];
        for (const info of list.terminals || []) {
          if (!tabs.has(info.id)) addTab(info, { focus: false });
        }
        loaded = true;
      })().finally(() => { loading = null; });
    }
    await loading;
  }

  async function start() {
    try {
      await ensureLoaded();
    } catch (err) {
      showNote(t("terminal.load_failed", { error: err.message }));
      return;
    }
    if (destroyed) return;
    if (blocked) { if (off) showOff(); else showNote(blocked); paintTabs(); return; }
    if (!order.length && !creating) await newTerminal();
    else if (!active) activate(order[0]);
    else activate(active);
  }

  let resizeTimer = null;
  const resizeObserver = typeof ResizeObserver === "function" ? new ResizeObserver(() => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => { if (!destroyed) fitTab(tabs.get(active)); }, 60);
  }) : null;
  resizeObserver?.observe(body);
  const themeObserver = typeof MutationObserver === "function" ? new MutationObserver(() => applyTheme()) : null;
  themeObserver?.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "style", "class"] });
  paintTabs();

  return {
    el: root,
    // Called whenever the view is shown: the first time it loads xterm.js,
    // reattaches to running shells or opens one.
    shown() { start(); },
    focus() { tabs.get(active)?.term.focus(); },
    running: () => [...tabs.values()].some((tab) => tab.state !== "exited"),
    // "Open in Terminal" (Explorer, editor tabs): a new shell in that folder.
    openAt(cwd) { return newTerminal({ cwd: String(cwd || "") }); },
    destroy() {
      destroyed = true;
      clearTimeout(resizeTimer);
      resizeObserver?.disconnect();
      themeObserver?.disconnect();
      // Shells keep running on the server; the next page reattaches.
      for (const tab of tabs.values()) disposeTab(tab);
      tabs.clear();
    },
  };
}
