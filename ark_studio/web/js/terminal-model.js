// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers of the Terminal panel (terminal-panel.js): the xterm.js
// theme from ARK's palette, the WebSocket address, reconnect timing,
// keyboard shortcuts that the panel keeps for itself, and the tab list.

// ARK's colours for xterm.js; ANSI colours close to VS Code's defaults.
export function terminalTheme(dark, vars = {}) {
  const pick = (name, fallback) => (vars[name] && String(vars[name]).trim()) || fallback;
  if (dark) {
    return {
      background: pick("--bg2", "#0b1017"),
      foreground: pick("--ink", "#e8eef6"),
      cursor: pick("--accent-2", "#60a5fa"),
      cursorAccent: pick("--bg2", "#0b1017"),
      selectionBackground: "rgba(96,165,250,0.35)",
      black: "#1e2530", red: "#f14c4c", green: "#23d18b", yellow: "#f5f543",
      blue: "#3b8eea", magenta: "#d670d6", cyan: "#29b8db", white: "#cccccc",
      brightBlack: "#767676", brightRed: "#f14c4c", brightGreen: "#23d18b", brightYellow: "#f5f543",
      brightBlue: "#3b8eea", brightMagenta: "#d670d6", brightCyan: "#29b8db", brightWhite: "#ffffff",
    };
  }
  return {
    background: pick("--lane", "#ffffff"),
    foreground: pick("--ink", "#1a2231"),
    cursor: pick("--accent", "#2563eb"),
    cursorAccent: pick("--lane", "#ffffff"),
    selectionBackground: "rgba(37,99,235,0.22)",
    black: "#000000", red: "#cd3131", green: "#00bc00", yellow: "#949800",
    blue: "#0451a5", magenta: "#bc05bc", cyan: "#0598bc", white: "#555555",
    brightBlack: "#666666", brightRed: "#cd3131", brightGreen: "#14ce14", brightYellow: "#b5ba00",
    brightBlue: "#0451a5", brightMagenta: "#bc05bc", brightCyan: "#0598bc", brightWhite: "#a5a5a5",
  };
}

// The ws:// or wss:// address of a terminal's socket. httpUrl is the
// page-relative http(s) URL of the socket path (already carrying any
// mobile token); ticket and offset are added here.
export function socketUrl(httpUrl, ticket, offset) {
  const url = new URL(httpUrl);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("ticket", String(ticket || ""));
  url.searchParams.set("offset", String(Math.max(0, Math.floor(Number(offset) || 0))));
  return url.toString();
}

// Reconnect backoff: 0.5 s, 1 s, 2 s, 4 s, then every 8 s.
export function reconnectDelay(attempt) {
  const n = Math.max(0, Math.floor(Number(attempt) || 0));
  return Math.min(8000, 500 * 2 ** n);
}

// What a key press in the terminal means to the panel rather than the
// shell: "copy", "paste", "find", or "" (the shell gets it).
// Ctrl+C copies only while text is selected; otherwise it interrupts.
export function terminalKeyAction(event, { hasSelection = false, mac = false } = {}) {
  if (!event || event.type !== "keydown") return "";
  const key = String(event.key || "").toLowerCase();
  const mod = mac ? event.metaKey : event.ctrlKey;
  if (!mod || event.altKey) return "";
  if (mac) {
    if (key === "c" && hasSelection) return "copy";
    if (key === "v") return "paste";
    if (key === "f") return "find";
    return "";
  }
  if (event.shiftKey) {
    if (key === "c") return "copy";
    if (key === "v") return "paste";
    if (key === "f") return "find";
    return "";
  }
  if (key === "c" && hasSelection) return "copy";
  if (key === "v") return "paste";
  return "";
}

// A tab's label: the name given to it, else the shell's name.
export function tabLabel(terminal) {
  const title = String(terminal?.title || "").trim();
  if (title) return title;
  return String(terminal?.shell || "terminal");
}

// The next tab to show after closing id: the one to its right, else left.
export function nextActive(ids, closing, active) {
  const list = Array.isArray(ids) ? ids : [];
  if (active !== closing && list.includes(active)) return active;
  const i = list.indexOf(closing);
  const rest = list.filter((x) => x !== closing);
  if (!rest.length) return "";
  return rest[Math.min(Math.max(i, 0), rest.length - 1)];
}

// The exit line written into the terminal when its shell ends.
export function exitNotice(code, reason, t) {
  const tr = typeof t === "function" ? t : (key, params) => `${key} ${JSON.stringify(params || {})}`;
  if (reason === "detached") return tr("terminal.ended_detached");
  if (reason === "idle") return tr("terminal.ended_idle");
  if (reason === "server_shutdown") return tr("terminal.ended_server");
  if (reason === "disabled") return tr("terminal.ended_disabled");
  if (reason === "signin_failed") return tr("terminal.ended_signin_failed");
  if (reason === "signin_timeout") return tr("terminal.ended_signin_timeout");
  return tr("terminal.exited", { code: Number.isFinite(Number(code)) ? Number(code) : "?" });
}

// Font size bounds of the terminal text.
export function clampFontSize(size) {
  const n = Math.round(Number(size));
  if (!Number.isFinite(n)) return 13;
  return Math.min(28, Math.max(8, n));
}
