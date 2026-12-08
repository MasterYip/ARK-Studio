// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Admin › Remote access: pure helpers (no DOM, no imports;
// tests/js/remote_access_model.test.mjs). The server side is
// ark_studio/server/internal/server/remote_access.go; the password rules
// below mirror its PasswordProblem so the form can say what is missing
// before anything is sent.

export const PASSWORD_MIN = 12;

const COMMON = ["password", "passwort", "123456", "qwerty", "abcdef", "letmein", "arkstudio", "iloveyou"];

/** Why `password` is too weak for an account reachable from the internet ("" = fine). */
export function passwordProblem(username, password) {
  const text = String(password || "");
  const chars = [...text];
  if (chars.length < PASSWORD_MIN) return "PASSWORD_TOO_SHORT";
  if (new TextEncoder().encode(text).length > 1024) return "PASSWORD_TOO_LONG";
  const classes = [/\p{Ll}/u, /\p{Lu}/u, /\p{Nd}/u].filter((re) => re.test(text)).length
    + (chars.some((ch) => !/[\p{Ll}\p{Lu}\p{Nd}]/u.test(ch)) ? 1 : 0);
  if (new Set(chars).size < 6) return "PASSWORD_REPETITIVE";
  const low = text.toLowerCase();
  const user = String(username || "").trim().toLowerCase();
  if (user.length >= 3 && low.includes(user)) return "PASSWORD_HAS_USERNAME";
  if (COMMON.some((word) => low.includes(word))) return "PASSWORD_COMMON";
  if (classes < 3 && chars.length < 16) return "PASSWORD_WEAK";
  return "";
}

/**
 * The strength meter: `{ level, code }`, level 0 (empty) … 3 (strong).
 * Anything the server would refuse is level 1.
 */
export function passwordStrength(username, password) {
  const text = String(password || "");
  if (!text) return { level: 0, code: "" };
  const code = passwordProblem(username, text);
  if (code) return { level: 1, code };
  return { level: [...text].length >= 16 ? 3 : 2, code: "" };
}

/** Usernames the server accepts (auth.UsernameRe, not "local"). */
export function usernameProblem(username) {
  const text = String(username || "").trim();
  if (!/^[A-Za-z0-9_.@+-]{1,64}$/.test(text)) return "INVALID_USERNAME";
  if (text.toLowerCase() === "local") return "INVALID_USERNAME";
  return "";
}

/** The whole account form: the first problem, or "" when it can be sent. */
export function accountFormProblem({ username, password, confirm }) {
  return usernameProblem(username) || passwordProblem(username, password)
    || (String(password || "") !== String(confirm || "") ? "PASSWORD_MISMATCH" : "");
}

export function isLoopbackHostname(hostname) {
  const host = String(hostname || "").toLowerCase().replace(/^\[|\]$/g, "");
  return host === "localhost" || host === "127.0.0.1" || host === "::1";
}

/**
 * Whether Settings offers the Remote access page: a local ARK (local mode),
 * or a page opened on the computer itself (the desktop app's local window,
 * server mode on). A server's page, also inside the desktop app, does not.
 */
export function remoteAccessOffered({ local = false, hostname = "" } = {}) {
  return Boolean(local || isLoopbackHostname(hostname));
}

const STATES = {
  off: ["off", ""],
  starting: ["starting", "warn"],
  downloading: ["starting", "warn"],
  restarting: ["starting", "warn"],
  running: ["running", "ok"],
  error: ["error", "bad"],
  stopped: ["off", ""],
};

/**
 * What the page shows for a GET /api/mobile/remote-access reply:
 * `{ step, stateKey, tone, busy }`. step: "unavailable" (another server or
 * another device), "account" (create the account first), "ready" (accounts
 * on, remote access off) or "on" (the tunnel is enabled).
 */
export function remoteAccessView(status) {
  if (!status?.available) return { step: "unavailable", stateKey: "", tone: "", busy: false };
  if (!status.accounts?.enabled) return { step: "account", stateKey: "settings.remote_access.state_local", tone: "", busy: false };
  const tunnel = status.tunnel || {};
  if (!tunnel.enabled) return { step: "ready", stateKey: "settings.remote_access.state_off", tone: "", busy: false };
  const [key, tone] = STATES[tunnel.state] || STATES.starting;
  const busy = ["starting", "downloading", "restarting"].includes(tunnel.state);
  return { step: "on", stateKey: `settings.remote_access.state_${key}`, tone, busy };
}

/** The address remote people open, once the tunnel has one. */
export function remoteAddress(status) {
  const tunnel = status?.tunnel || {};
  return tunnel.enabled && tunnel.state === "running" && tunnel.url ? String(tunnel.url) : "";
}
