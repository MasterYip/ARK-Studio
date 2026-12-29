// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import {
  MOBILE_TOKEN_STORAGE_KEY, MOBILE_PERMISSION_STORAGE_KEY,
  MOBILE_EXPIRES_STORAGE_KEY, ensureDeviceId,
} from "./mobile-core.js";
import { t, serverErrorText } from "./i18n.js";
import { clientCache } from "./client-cache.js";
import { clearStarterTokens } from "./starter-token-store.js";
import { awaitConfirmedClaim } from "./mobile-tunnel-model.js";
import { phoneMayCall } from "./mobile-scope-model.js";
import { createConnectivity, isProxyFailure } from "./connectivity.js";
import { rememberWrites, writtenUnitIds } from "./live-sync-model.js";
import {
  cacheRoute, isValidCachedPayload, mergeBodiesDelta, mergeSnapshotDelta, servePolicy, staleAfterDelta,
} from "./client-cache-model.js";

// Relative app base so a path-prefixed tunnel (https://host/ark/) works without
// hard-coded localhost or root-absolute URLs.  The HTML entry point is the base.
const APP_BASE = new URL("./", document.baseURI);

// One device id per browser (mobile-core.js); the server reads the cookie.
export const deviceId = (() => { try { return ensureDeviceId(); } catch { return ""; } })();

export function getMobileToken() {
  try {
    return localStorage.getItem(MOBILE_TOKEN_STORAGE_KEY) || "";
  } catch {
    return "";
  }
}

export function setMobileToken(token, extra = {}) {
  try {
    localStorage.setItem(MOBILE_TOKEN_STORAGE_KEY, String(token || ""));
    if (extra.permission) localStorage.setItem(MOBILE_PERMISSION_STORAGE_KEY, extra.permission);
    if (extra.expires_at) localStorage.setItem(MOBILE_EXPIRES_STORAGE_KEY, extra.expires_at);
  } catch { /* storage may be disabled */ }
}

// This page runs on a paired phone: the server confirmed a device token,
// which the Android app's WebView sends only as an HttpOnly cookie (so
// getMobileToken() is empty there).  Set from GET /api/mobile/session.
let pairedDevice = false;
export function isPairedDevice() { return pairedDevice || Boolean(getMobileToken()); }
export function setPairedDevice(value) { pairedDevice = Boolean(value); }

export function clearMobileToken() {
  try {
    localStorage.removeItem(MOBILE_TOKEN_STORAGE_KEY);
    localStorage.removeItem(MOBILE_PERMISSION_STORAGE_KEY);
    localStorage.removeItem(MOBILE_EXPIRES_STORAGE_KEY);
  } catch { /* storage may be disabled */ }
}

// The project this browser tab shows.  Every request carries it, so opening or
// creating a project in one tab never moves another tab, device or person.
// sessionStorage is per tab and survives a reload of that tab.
const TAB_PROJECT_KEY = "ark.tabProject";
let tabProject = "";
try { tabProject = sessionStorage.getItem(TAB_PROJECT_KEY) || ""; } catch { /* storage disabled */ }

export function tabProjectId() { return tabProject; }

/**
 * A request for another project than the tab's (the message board acts on
 * every project of the person without opening it): the same request with
 * X-ARK-Project set to `project`.
 */
export function projectRequest(project, path, options = {}) {
  return request(path, { noCache: true, ...options, headers: { ...(options.headers || {}), "X-ARK-Project": project } });
}

/**
 * The calls Needs you makes (list, unseen marks, lines, reviews, comments),
 * on `project` instead of the tab's: the board across projects shows each
 * project's Needs you with the same rows and actions.  The view's ctx
 * carries it as `ctx.api` (apiFor).
 */
export function projectApi(project) {
  const call = (path, options = {}) => projectRequest(project, path, options);
  const u = (id) => encodeURIComponent(id);
  return {
    // Previews load from the tab's project unless the URL names one.
    project: () => call("/api/project").then((data) => ({ ...data, needs_you: scopeMediaUrls(data?.needs_you || [], project) })),
    bootstrap: (options = {}) => call("/api/bootstrap", options),
    overview: (options = {}, query = {}) => call(`/api/project/overview${qs(query)}`, options),
    branches: () => call("/api/project/branches"),
    needsNew: () => call("/api/needs/new"),
    needsAssigned: () => call("/api/needs/assigned"),
    needsReplies: () => call("/api/needs/replies"),
    needsHistory: () => call("/api/needs/history"),
    markNeedsSeen: (body) => call("/api/needs/seen", { method: "POST", body, write: false }),
    units: (params = {}, options = {}) => call(`/api/units${qs(params)}`, options),
    unit: (id, options = {}) => call(`/api/units/${u(id)}`, options).then((data) => scopeMediaUrls(data, project)),
    updateUnit: (id, body) => call(`/api/units/${u(id)}`, { method: "PATCH", body }),
    unitReview: (id) => call(`/api/units/${u(id)}/review`).then((data) => scopeMediaUrls(data, project)),
    addComment: (id, body) => call(`/api/units/${u(id)}/comments`, { method: "POST", body }),
    resolveComment: (id, commentId, resolved = true) => call(`/api/units/${u(id)}/comments/${u(commentId)}/resolve`, { method: "POST", body: { resolved } }),
    sendAgentMessage: (body) => call("/api/agent-messages", { method: "POST", body }),
    reviewGroup: (id) => call(`/api/reviews/${u(id)}`),
    decideReviewGroup: (id, body) => call(`/api/reviews/${u(id)}/decide`, { method: "POST", body }),
    reviewGroupComment: (id, body) => call(`/api/reviews/${u(id)}/comments`, { method: "POST", body }),
    resolveReviewGroupComment: (id, commentId, resolved = true) => call(`/api/reviews/${u(id)}/comments/${u(commentId)}/resolve`, { method: "POST", body: { resolved } }),
    schedules: () => call("/api/project/schedules"),
    projectMentions: () => call("/api/project/mentions"),
    setupState: () => call("/api/skills/setup/state"),
    setupConfirm: (body) => call("/api/skills/setup/confirm", { method: "POST", body }),
    setupAction: (action, body = {}) => call(`/api/skills/setup/${encodeURIComponent(action)}`, { method: "POST", body }),
    sessionPresets: (options = {}) => call("/api/agent-sessions/presets", options),
    agentSession: (id, options = {}) => call(`/api/agent-sessions/${u(id)}`, options),
    createSession: (body) => call("/api/agent-sessions", { method: "POST", body }),
    sessionTranscript: (id, options = {}) => {
      const { query = null, ...rest } = options;
      return call(`/api/agent-sessions/${u(id)}/transcript${qs(query || {})}`, rest);
    },
    sessionInput: (id, text, context = null) => call(`/api/agent-sessions/${u(id)}/input`,
      { method: "POST", body: context ? { text, context } : { text } }),
    sessionSteer: (id, text, context = null, opts = false) => call(`/api/agent-sessions/${u(id)}/steer`,
      { method: "POST", body: { text, ...(context ? { context } : {}), ...(opts?.now || opts === true ? { now: true } : {}), ...(opts?.queue ? { mode: "queue" } : {}) } }),
    sessionSteerNow: (id, steerId) => call(`/api/agent-sessions/${u(id)}/steer/${u(steerId)}`,
      { method: "POST", body: { action: "send_now" } }),
    sessionRemoveSteer: (id, steerId) => call(`/api/agent-sessions/${u(id)}/steer/${u(steerId)}`, { method: "DELETE" }),
    sessionValidateContext: (id, context) => call(`/api/agent-sessions/${u(id)}/context/validate`,
      { method: "POST", body: { context } }),
    continueSession: (id, text, extra = {}) => call(`/api/agent-sessions/${u(id)}/continue`,
      { method: "POST", body: { text, ...extra } }),
    stopSession: (id) => call(`/api/agent-sessions/${u(id)}/stop`, { method: "POST", body: {} }),
    closeSession: (id) => call(`/api/agent-sessions/${u(id)}`, { method: "PATCH", body: { closed: true } }),
    archiveSessionEnded: (id) => call(`/api/agent-sessions/${u(id)}/archive`, { method: "POST", body: { end: true } }),
    deleteSessionEnded: (id) => call(`/api/agent-sessions/${u(id)}?end=1`, { method: "DELETE" }),
    renameSession: (id, title) => call(`/api/agent-sessions/${u(id)}`, { method: "PATCH", body: { title } }),
    forkSession: (id, body) => call(`/api/agent-sessions/${u(id)}/fork`, { method: "POST", body }),
    sessionApproval: (id, requestId, decision, message = "") => call(`/api/agent-sessions/${u(id)}/approvals/${u(requestId)}`,
      { method: "POST", body: { decision, message } }),
    sessionArtifactUrl: (id, path, download = false, opts = null) => authenticatedUrl(
      `/api/agent-sessions/${u(id)}/artifacts/${download ? "download" : "read"}${qs({ path, ...(download && opts?.inline ? { inline: 1 } : {}) })}`, { project }),
    chatStream: (message, onEvent, extra = {}, options = {}) => chatStreamRequest(
      message, onEvent, extra, { ...options, headers: { ...(options?.headers || {}), "X-ARK-Project": project } }),
    chatAttachStream: (streamId, onEvent, options = {}) => chatAttachStreamRequest(
      streamId, onEvent, { ...options, headers: { ...(options?.headers || {}), "X-ARK-Project": project } }),
    chatStop: (streamId = "") => call("/api/chat/stop", { method: "POST", body: streamId ? { stream_id: streamId } : {} }),
    chatSteer: (message, streamId = "", extra = {}) => call("/api/chat/steer", {
      method: "POST",
      body: { message, ...(streamId ? { stream_id: streamId } : {}), ...(extra && typeof extra === "object" ? extra : {}) },
    }),
  };
}

const MEDIA_URL_KEYS = ["raw_url", "thumb_url", "poster_url"]; // i18n-ignore: field names

/**
 * A copy of `value` whose server media URLs ("/api/..." in raw_url,
 * thumb_url, poster_url) name `project` (?ark_project=), so previews of
 * another project load from it (authenticatedUrl keeps a named project).
 */
export function scopeMediaUrls(value, project) {
  if (!project) return value;
  if (Array.isArray(value)) return value.map((v) => scopeMediaUrls(v, project));
  if (!value || typeof value !== "object") return value;
  const out = {};
  for (const [key, v] of Object.entries(value)) {
    if (MEDIA_URL_KEYS.includes(key) && typeof v === "string" && v.startsWith("/api/") && !/[?&]ark_project=/.test(v)) {
      out[key] = `${v}${v.includes("?") ? "&" : "?"}ark_project=${encodeURIComponent(project)}`;
    } else out[key] = scopeMediaUrls(v, project);
  }
  return out;
}

/** The API of a view: its project's (ctx.api, projectApi) or the tab's. */
export function apiFor(ctx) {
  return ctx?.api || api;
}

export function setTabProject(id) {
  tabProject = String(id || "");
  clientCache.project = tabProject;
  try {
    if (tabProject) sessionStorage.setItem(TAB_PROJECT_KEY, tabProject);
    else sessionStorage.removeItem(TAB_PROJECT_KEY);
  } catch { /* storage disabled */ }
}

export function appUrl(path) {
  const clean = String(path || "").replace(/^\.?\//, "");
  return new URL(clean, APP_BASE).toString();
}

function authHeaders(headers = {}) {
  const token = getMobileToken();
  const out = token ? { ...headers, "X-ARK-Mobile-Token": token } : { ...headers };
  // A caller may name a project explicitly (GPU views); otherwise the tab's.
  if (tabProject && !token && !out["X-ARK-Project"]) out["X-ARK-Project"] = tabProject;
  return out;
}

// Append the mobile token for browser-owned resources (img/video/download) that
// cannot attach a header.  Document that query tokens should stay on a trusted
// tunnel because URLs can appear in proxy logs.
// Embedded renderers can serve ARK media through their own authenticated asset loader.
let mediaResolver = null;
export function setRendererMediaResolver(resolve) { mediaResolver = resolve; }

export function authenticatedUrl(value, { project = "" } = {}) {
  if (!value) return value;
  const text = String(value);
  const local = mediaResolver?.(text);
  if (local) return local;
  if (/^(?:data:|blob:)/i.test(text)) return text;
  let url;
  if (/^https?:/i.test(text)) {
    try { url = new URL(text); } catch { return text; }
    if (url.origin !== location.origin) return text;
  } else {
    url = new URL(text.replace(/^\/+/, ""), APP_BASE);
  }
  const token = getMobileToken();
  if (token) url.searchParams.set("mobile_token", token);
  const explicitProject = String(project || "").trim();
  if (explicitProject) url.searchParams.set("ark_project", explicitProject);
  else if (tabProject && !url.searchParams.has("ark_project")) url.searchParams.set("ark_project", tabProject);
  return url.toString();
}

// ------------------------------------------------------------ request log
// Every API call is recorded (route, bytes, time, how it was served, the view
// that asked) for the network benchmark and for diagnosing slow links:
// window.__ARK_NET__ (bounded), summarized by window.ARKNet.summary().
const NET_LOG_LIMIT = 3000;
const netLog = [];
if (typeof window !== "undefined") {
  window.__ARK_NET__ = netLog;
  window.__ARK_PERF__ ||= {};
}

function logNet(entry) {
  netLog.push({ at: Math.round(performance.now()), view: currentViewName(), ...entry });
  if (netLog.length > NET_LOG_LIMIT) netLog.splice(0, netLog.length - NET_LOG_LIMIT);
  if (entry.served !== "cache" && entry.served !== "cache-stale" && Number.isFinite(entry.ms) && entry.ms > 0) {
    syncState.lastApiMs = Math.round(entry.ms);
    syncState.lastApiAt = Date.now();
  }
}

function currentViewName() {
  try { return document.body?.dataset?.tab || ""; } catch { return ""; }
}

/** Mark a performance milestone once (first render from cache, fresh data). */
export function perfMark(name) {
  const perf = typeof window !== "undefined" ? window.__ARK_PERF__ : null;
  if (perf && perf[name] === undefined) perf[name] = Math.round(performance.now());
}

// ------------------------------------------------------------- sync state
// live: the revision stream is connected, so cached entries validated since
// liveSince are current unless a delta marked them stale.  ownWriteAt: this
// tab's last write.  syncRequestedAt: the last "Sync now" (entries checked
// before it are read from the server).  offline: the server is unreachable;
// cached data is shown read-only.  ownUnits: unit id -> when this tab last
// wrote it (live-sync-model.js: a pushed change of only these is its own).
export const syncState = { live: false, liveSince: 0, ownWriteAt: 0, syncRequestedAt: 0, offline: false, syncing: 0, lastApiMs: 0, lastApiAt: 0, connectivity: "online", ownUnits: new Map() };
if (typeof window !== "undefined") window.__ARK_SYNC__ = syncState; // diagnostics and smoke tests

// Server reachability (connectivity.js).  Every response clears it; a
// failed request enters it and starts the health probe, so the offline state
// always ends once the server answers again, even if nothing else is sent.
const PROBE_TIMEOUT_MS = 12_000;
async function probeHealth() {
  const controller = typeof AbortController === "function" ? new AbortController() : null;
  const timer = setTimeout(() => controller?.abort(), PROBE_TIMEOUT_MS);
  try {
    const response = await fetch(appUrl("/api/health"), {
      cache: "no-store", headers: authHeaders(), signal: controller?.signal, priority: "high",
    });
    let data = null;
    try { data = await response.json(); } catch { /* proxy page */ }
    return { status: response.status, data };
  } finally {
    clearTimeout(timer);
  }
}

export const connectivity = createConnectivity({
  probe: probeHealth,
  onChange: ({ state, offline }) => {
    syncState.offline = offline;
    syncState.connectivity = state;
    emit("ark:connectivity", { offline, state });
    // Back online: the push channel reconnects and cached views revalidate.
    if (!offline) emit("ark:reconnected", { state });
  },
});

/** Re-check reachability now (writes, focus, visibility, browser online). */
export function checkConnectivity() {
  return connectivity.check();
}

function syncing(delta) {
  syncState.syncing = Math.max(0, syncState.syncing + delta);
  try { window.dispatchEvent(new CustomEvent("ark:syncing", { detail: { count: syncState.syncing } })); } catch { /* non-browser */ }
}

function emit(name, detail) {
  try { window.dispatchEvent(new CustomEvent(name, { detail })); } catch { /* non-browser */ }
}

// A call a paired phone may not make (mobile-scope-model.js): the section
// shows "manage this on a computer" and no error toast appears.
export function desktopOnlyError() {
  const error = new Error(t("mobile.desktop_only"));
  error.status = 403;
  error.code = "MOBILE_SCOPE";
  error.desktopOnly = true;
  return error;
}

function apiError(response, data) {
  const code = data?.error?.code || "";
  if (response.status === 403 && code === "MOBILE_SCOPE") {
    const error = desktopOnlyError();
    error.serverMessage = data?.error?.message || "";
    error.data = data;
    return error;
  }
  const english = data?.error?.message || (typeof data?.error === "string" ? data.error : "") || `HTTP ${response.status}`;
  // Show the server's message in the UI language when i18n_server.js knows
  // it; keep the English original on serverMessage.
  const error = new Error(data?.error && typeof data.error === "object"
    ? serverErrorText(data.error, english) : english);
  error.serverMessage = english;
  error.status = response.status;
  error.code = code;
  error.data = data;
  return error;
}

function reportAuthErrors(error) {
  if (error.status === 401 && String(error.code).startsWith("MOBILE_")) {
    emit("ark:mobile-auth-required", { code: error.code });
  }
  if (error.status === 401 && error.code === "AUTH_REQUIRED") {
    // The server says this session is not valid: nothing cached may stay.
    clearClientData().catch(() => {});
    emit("ark:auth-required", { code: error.code });
  }
}

// Codes meaning this account cannot read the project at all (grant revoked).
// Anything else that is 403/404 (a private session of someone else, an
// admin-only panel, a deleted session) only drops that one cached entry.
const PROJECT_LOST = new Set(["PROJECT_NOT_ACCESSIBLE", "NO_PROJECT_ACCESS"]);

/** One HTTP exchange; returns { response, text, data } or throws. */
const EXCHANGE_TIMEOUT_MS = 30_000;
async function exchange(path, opts) {
  const started = performance.now();
  let controller = null;
  let timer = 0;
  let fetchOpts = opts;
  const method = String(opts?.method || "GET").toUpperCase();
  if (!opts?.signal && (method === "GET" || method === "HEAD") && typeof AbortController === "function") {
    controller = new AbortController();
    fetchOpts = { ...opts, signal: controller.signal };
    timer = setTimeout(() => controller.abort(), EXCHANGE_TIMEOUT_MS);
  }
  let response;
  try {
    response = await fetch(appUrl(path), fetchOpts);
  } catch (error) {
    if (timer) clearTimeout(timer);
    if (error.name === "AbortError" && !controller) throw error;
    logNet({ path, method: opts.method || "GET", status: 0, ms: Math.round(performance.now() - started), served: "error" });
    connectivity.failure("offline", { confirm: true });
    const failure = new Error(t("api.network_error"));
    failure.network = true;
    throw failure;
  }
  let text = "";
  try {
    text = response.status === 304 ? "" : await response.text();
  } catch (error) {
    if (timer) clearTimeout(timer);
    if (error.name === "AbortError" && !controller) throw error;
    logNet({ path, method: opts.method || "GET", status: 0, ms: Math.round(performance.now() - started), served: "error" });
    connectivity.failure("offline", { confirm: true });
    const failure = new Error(t("api.network_error"));
    failure.network = true;
    throw failure;
  } finally {
    if (timer) clearTimeout(timer);
  }
  logNet({
    path, method: opts.method || "GET", status: response.status, bytes: text.length,
    ms: Math.round(performance.now() - started), served: response.status === 304 ? "304" : "network",
  });
  let data = null;
  try { data = text ? JSON.parse(text) : {}; } catch { data = { raw: text, _parseError: true }; }
  if (isProxyFailure(response.status, data)) {
    connectivity.failure("unreachable");
    const failure = apiError(response, data);
    failure.network = true;
    failure.unreachable = true;
    throw failure;
  }
  connectivity.success();
  return { response, text, data };
}

async function request(path, options = {}) {
  const method = String(options.method || "GET").toUpperCase();
  if (isPairedDevice() && !phoneMayCall(path, method)) throw desktopOnlyError();
  if (method === "GET" && !options.noCache && clientCache.cacheable(path)) {
    return cachedGet(path, options);
  }
  const opts = { headers: {}, ...options };
  delete opts.fresh;
  delete opts.noCache;
  delete opts.write;
  // A POST that changes no project data (opening a project) must not make
  // the next reads skip the cache as if this tab had just written.
  const writes = method !== "GET" && options.write !== false;
  opts.headers = authHeaders(opts.headers);
  if (opts.body && typeof opts.body !== "string" && !(typeof FormData !== "undefined" && opts.body instanceof FormData)) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(opts.body);
  }
  if (method !== "GET" && connectivity.offline && !(await connectivity.check())) {
    // Cached data is read-only while the server is unreachable; a write
    // re-checks first and is never queued.
    const error = new Error(t("cache.offline_write"));
    error.offline = true;
    throw error;
  }
  let result;
  try {
    const reqProject = options.headers?.["X-ARK-Project"] || "";
    const pre = method === "GET" && !options.signal && (!reqProject || reqProject === tabProject) ? takeEarly(path, tabProject) : null;
    const early304 = pre && await pre;
    if (early304?.result && early304.result.response.status !== 304) result = early304.result;
    result ||= await exchange(path, opts);
  } catch (error) {
    throw error;
  } finally {
    if (writes) {
      window.__ARK_LAST_WRITE_AT__ = Date.now();
      syncState.ownWriteAt = Date.now();
    }
  }
  const { response, data, text } = result;
  if (!response.ok || data?.ok === false) {
    const error = apiError(response, data);
    reportAuthErrors(error);
    throw error;
  }
  if (method === "GET" && cacheRoute(path) && !isValidCachedPayload(cacheRoute(path), data)) {
    throw Object.assign(new Error(t("api.network_error")), { network: true }); }
  if (writes) rememberWrites(syncState.ownUnits, writtenUnitIds(path, data));
  if (method === "GET" && !options.noCache && !tabProject && clientCache.identity && cacheRoute(path)) {
    const served = response.headers.get("X-ARK-Project-Id") || ""; // first request of a new tab
    if (served) storeResponse(path, data, { etag: response.headers.get("ETag") || "", text, project: served });
  }
  return data;
}

// --------------------------------------------------------- cached reads
// Cacheable GETs (client-cache-model.js ROUTES) render from the cache: fresh
// entries cost no request, others are shown at once and revalidated in the
// background with If-None-Match (a 304 is a tiny round trip).  A changed
// response updates the cache and fires "ark:cache-updated" {route, kind, data}
// so the view refreshes in place.  The graph snapshot revalidates through
// GET /api/changes (merged locally) instead of downloading it again.
const revalidations = new Map();

function share(data, bytes) {
  // Small payloads are copied so a view mutating its data cannot change the
  // cache; the snapshot is shared (views treat it as read-only).
  if (bytes > 512 * 1024 || typeof structuredClone !== "function") return data;
  try { return structuredClone(data); } catch { return data; }
}

async function cachedGet(path, options) {
  const project = tabProject;
  const entry = await clientCache.get(path, project);
  const rule = cacheRoute(path);
  const policy = servePolicy(entry, rule, { ...syncState, now: Date.now() }, { fresh: Boolean(options.fresh) });
  // Graph data is large and treated as read-only by its users: never copied.
  const size = ["snapshot", "bodies"].includes(rule.kind) ? Infinity : (entry?.bytes || 0);
  if (policy === "fresh") {
    logNet({ path, method: "GET", status: 200, bytes: 0, ms: 0, served: "cache" });
    return share(entry.data, size);
  }
  if (policy === "swr" && !options.fresh) {
    logNet({ path, method: "GET", status: 200, bytes: 0, ms: 0, served: "cache-stale" });
    revalidate(path, entry, project).catch(() => { /* shown from cache; next sync retries */ });
    return share(entry.data, size);
  }
  const data = await revalidate(path, entry, project, options.signal);
  return share(data, size);
}

// ------------------------------------------------------- early requests
// Startup asks the server who is signed in before any cached data may be
// shown.  Requests every start needs anyway (bootstrap, Home overview) are
// sent at the same time and adopted by the cache afterwards, so a cold start
// does not wait for one more round trip.
const early = new Map();

/**
 * Adopt the requests boot.js sent before any module loaded (first visit):
 * they serve as this tab's early requests for the same paths and project.
 */
export function adoptBootRequests() {
  const boot = typeof window !== "undefined" ? window.ARKEarly : null;
  if (!boot?.requests) return;
  window.ARKEarly = null;
  for (const [path, promise] of Object.entries(boot.requests)) {
    const forProject = boot.projects?.[path] ?? boot.project ?? "";
    const pending = promise.then((reply) => {
      let data = null;
      try { data = reply.text ? JSON.parse(reply.text) : {}; } catch { data = { raw: reply.text }; }
      logNet({ path, method: "GET", status: reply.status, bytes: reply.text.length, ms: reply.ms, served: "boot" });
      if (isProxyFailure(reply.status, data)) {
        connectivity.failure("unreachable");
        return null;
      }
      connectivity.success();
      return { etag: "", result: { response: reply, text: reply.text, data } };
    }, () => null);
    const item = { project: typeof forProject === "string" ? forProject : null, pending };
    // A project learned from the bootstrap reply is known once it arrives.
    if (item.project === null) Promise.resolve(forProject).then((id) => { item.project = id || ""; }, () => { item.project = ""; });
    early.set(path, item);
  }
}

export function startEarlyGet(path) {
  if (early.has(path)) return early.get(path).pending;
  const project = tabProject;
  const pending = (async () => {
    // Revalidate whatever this browser holds for the route.  The validator is
    // opaque, and a 304 is only used for the matching account's entry.
    const etag = await clientCache.anyEtag(path, project).catch(() => "");
    const extra = {};
    if (project) extra["X-ARK-Project"] = project;
    if (etag) extra["If-None-Match"] = etag;
    const result = await exchange(path, { headers: authHeaders(extra) }).catch(() => null);
    return { etag, result };
  })();
  early.set(path, { project, pending });
  return pending;
}

function takeEarly(path, project) {
  const item = early.get(path);
  if (!item) return null;
  early.delete(path);
  if (item.expires && Date.now() > item.expires) return null;
  return item.project === project ? item.pending : null;
}

// How long a project-switch prefetch may stand in for the view's own read.
const SWITCH_PREFETCH_MS = 20_000;

/**
 * Project switch: read ``paths`` for ``project`` while POST /api/projects/open
 * is still on its way, so the new project's first screen does not wait for
 * another round trip.  A reply is used only if the server answered for that
 * project (X-ARK-Project-Id; a server with one shared current project may
 * still answer for the old one) and only by the next read of the same path
 * and project within SWITCH_PREFETCH_MS.  ``dropProjectPrefetch`` forgets
 * them when the switch fails or a later click wins.
 */
export function prefetchProject(project, paths) {
  if (!project) return;
  for (const path of paths) {
    if (!clientCache.cacheable(path) || (isPairedDevice() && !phoneMayCall(path))) continue;
    const pending = (async () => {
      const etag = await clientCache.anyEtag(path, project).catch(() => "");
      const extra = { "X-ARK-Project": project };
      if (etag) extra["If-None-Match"] = etag;
      const result = await exchange(path, { headers: authHeaders(extra) }).catch(() => null);
      if (!result || result.response.headers.get("X-ARK-Project-Id") !== project) return null;
      return { etag, result };
    })();
    early.set(path, { project, pending, expires: Date.now() + SWITCH_PREFETCH_MS, prefetch: true });
  }
}

export function dropProjectPrefetch(project = null) {
  for (const [path, item] of early) {
    if (item.prefetch && (project === null || item.project === project)) early.delete(path);
  }
}

/**
 * Prefetch a cacheable GET only when nothing is cached for it yet (idle
 * prefetch must not re-download what the view just loaded).
 */
export async function prefetchRoute(path) {
  if (!clientCache.cacheable(path) || (isPairedDevice() && !phoneMayCall(path))) return false;
  if (await clientCache.get(path, tabProject)) return false;
  await revalidate(path, null, tabProject);
  return true;
}

function revalidate(path, entry, project, signal = null) {
  const key = `${project}|${path}`;
  if (revalidations.has(key)) return revalidations.get(key);
  if (signal) {
    // An abortable read (filter facets) is not shared with other callers.
    return revalidateOnce(path, entry, project, signal);
  }
  const run = revalidateOnce(path, entry, project).finally(() => revalidations.delete(key));
  revalidations.set(key, run);
  return run;
}

function revalidateOnce(path, entry, project, signal = null) {
  syncing(1);
  const run = (async () => {
    const rule = cacheRoute(path);
    if ((rule.kind === "snapshot" || rule.kind === "bodies") && entry?.cursor) {
      const merged = await revalidateByDelta(path, entry, project);
      if (merged) return merged;
    }
    const headers = authHeaders(entry?.etag ? { "If-None-Match": entry.etag } : {});
    if (project) headers["X-ARK-Project"] = headers["X-ARK-Project"] || project;
    let result;
    try {
      // A request started before the account was known (startEarlyGet)
      // serves as this fetch when it was made for the same project.
      const pre = takeEarly(path, project);
      if (pre) {
        const early304 = await pre;
        // A 304 only counts when it confirms the entry this account holds.
        if (early304?.result && !(early304.result.response.status === 304
            && (!entry || entry.etag !== early304.etag))) result = early304.result;
      }
      result ||= await exchange(path, { headers, signal: signal || undefined });
    } catch (error) {
      // No answer from ARK (network or proxy): keep showing the cache.
      if (error.network && entry) return entry.data;
      throw error;
    }
    const { response, text, data } = result;
    if (response.status === 304 && entry) {
      clientCache.validated(path, { project });
      return entry.data;
    }
    if (!response.ok || data?.ok === false) {
      const error = apiError(response, data);
      if (rule.scope === "project" && PROJECT_LOST.has(error.code)) {
        await clientCache.dropProject(project);
        emit("ark:project-access-lost", { project, code: error.code });
      } else if ([403, 404, 410].includes(response.status)) {
        await clientCache.remove(path, project);
      }
      reportAuthErrors(error);
      throw error;
    }
    if (!isValidCachedPayload(rule, data)) {
      if (entry) return entry.data;
      const err = new Error(t("api.network_error")); err.network = true; throw err;
    }
    const served = response.headers.get("X-ARK-Project-Id") || "";
    if (rule.scope === "project" && project && served && served !== project) {
      if (!entry) { // tab project unknown or unreadable: file under served
        storeResponse(path, data, { etag: response.headers.get("ETag") || "", text, project: served });
        return data;
      }
      await clientCache.dropProject(project); // account lost read access
      emit("ark:project-access-lost", { project, served, route: rule.route, data });
      return data;
    }
    const etag = response.headers.get("ETag") || "";
    storeResponse(path, data, { etag, text, project });
    if (entry && entry.etag !== etag) {
      emit("ark:cache-updated", { route: rule.route, kind: rule.kind, data, project });
    }
    return data;
  })().finally(() => syncing(-1));
  return run;
}

function storeResponse(path, data, { etag, text, project }) {
  const rule = cacheRoute(path);
  if (!rule) return;
  if (rule.kind === "unit" && data?.unit) {
    // Cache a unit under both its id and uid (links use either).
    for (const ref of new Set([String(data.unit.id), String(data.unit.uid || "")])) {
      if (ref) clientCache.put(`/api/units/${encodeURIComponent(ref)}`, data, { etag, text, project });
    }
    return;
  }
  clientCache.put(path, data, { etag, text, project });
}

async function revalidateByDelta(path, entry, project) {
  const lite = entry.data?.bodies === false;
  const headers = authHeaders(project ? { "X-ARK-Project": project } : {});
  let result;
  try {
    result = await exchange(`/api/changes${qs({ since: entry.cursor, bodies: lite ? 0 : 1 })}`, { headers });
  } catch (error) {
    if (error.network) return entry.data;
    throw error;
  }
  const { response, data: delta } = result;
  const served = response.headers.get("X-ARK-Project-Id") || "";
  if (!response.ok || delta?.ok === false || (served && project && served !== project)) return null;
  if (delta.reset) return null;
  applyDelta(delta, project, { from: "revalidate" });
  const fresh = await clientCache.get(path, project);
  return fresh?.data || null;
}

/**
 * Apply GET /api/changes to every cached snapshot of the project, mark the
 * affected details/aggregates stale and announce the change.  Returns true
 * when anything changed.
 */
export function applyDelta(delta, project = tabProject, { from = "sync" } = {}) {
  let changed = false;
  for (const path of ["/api/graph/snapshot", "/api/graph/snapshot?bodies=0", "/api/graph/bodies"]) {
    const key = clientCache.keyFor(path, project);
    if (!key) continue;
    const held = clientCache.peek(path, project);
    if (!held) {
      // Not decoded in this tab: revalidate it (through a delta) when used.
      clientCache.markStale((route) => route === cacheRoute(path).route, project);
      continue;
    }
    if (held.cursor === delta.cursor) {
      clientCache.validated(path, { project });
      continue;
    }
    const merged = path === "/api/graph/bodies"
      ? mergeBodiesDelta(held.data, delta) : mergeSnapshotDelta(held.data, delta);
    if (!merged) continue;
    clientCache.put(path, merged, { cursor: delta.cursor, project });
    changed = true;
  }
  const touched = (delta.touched || []).length || (delta.deleted || []).length;
  if (touched) {
    clientCache.markStale((route) => staleAfterDelta(route, delta), project);
    changed = true;
  }
  if (changed) emit("ark:remote-delta", { delta, project, from });
  return changed;
}

/**
 * Prefetch unit details in one round trip (GET /api/unit-details) into the
 * cache.  Returns how many were stored.
 */
export async function prefetchUnits(ids, { project = tabProject } = {}) {
  const list = [...new Set((ids || []).map(String).filter(Boolean))].slice(0, 60);
  if (!list.length || !clientCache.identity) return 0;
  const headers = authHeaders(project ? { "X-ARK-Project": project } : {});
  const { response, data } = await exchange(`/api/unit-details${qs({ ids: list.join(",") })}`, { headers });
  const served = response.headers.get("X-ARK-Project-Id") || "";
  if (!response.ok || data?.ok === false || (served && project && served !== project)) return 0;
  for (const unit of data.units || []) {
    const etag = data.etags?.[String(unit.id)] || "";
    storeResponse(`/api/units/${unit.id}`, { ok: true, unit }, { etag, text: null, project });
  }
  return (data.units || []).length;
}

/**
 * Show cached data at once, then the server's: ``apply(data, {cached})`` runs
 * with the cached copy (if any) and again with the fresh one when it
 * differs.  For views that render live data (sessions, GPU, resources).
 */
export async function cachedThenFresh(path, load, apply) {
  const cached = await peekCached(path).catch(() => null);
  let shown = "";
  if (cached) {
    shown = JSON.stringify(cached);
    apply(cached, { cached: true });
  }
  const fresh = await load({ fresh: true });
  if (!cached || JSON.stringify(fresh) !== shown) apply(fresh, { cached: false });
  return fresh;
}

/** Cached data for a GET path without any request (or null). */
export async function peekCached(path) {
  const entry = await clientCache.get(path, tabProject);
  return entry ? entry.data : null;
}

export function qs(params = {}) {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === "") continue;
    if (Array.isArray(value)) {
      for (const item of value) if (item !== "") search.append(key, item);
    } else search.set(key, value);
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

// A request a user view plugin made through its bridge (plugin-host.js): the
// signed-in user's own session and permissions, labelled with the plugin id
// so the server logs the write as "human:plugin:<id>" (activity, node
// history).  Never cached.
export function pluginRequest(pluginId, path, { method = "GET", body } = {}) {
  return request(path, { method, ...(body === undefined ? {} : { body }), headers: { "X-ARK-Plugin": String(pluginId) }, noCache: true });
}

function createAbortError() {
  const err = new Error("Aborted");
  err.name = "AbortError";
  return err;
}

async function readChatNDJSONResponse(response, onEvent, signal = null, { allowEmptyFinish = false } = {}) {
  if (!response.ok) {
    const text = await response.text();
    let detail = text;
    try {
      const parsed = JSON.parse(text)?.error;
      detail = parsed?.message ? serverErrorText(parsed, parsed.message) : text;
    } catch { /* plain text */ }
    const err = new Error(detail || t("api.chat_stream_failed", { status: response.status }));
    err.status = response.status;
    throw err;
  }
  if (!response.body) throw new Error(t("api.streaming_unsupported"));
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "", finished = false;
  const onAbort = () => { reader.cancel().catch(() => {}); };
  signal?.addEventListener?.("abort", onAbort, { once: true });
  const dispatch = (line) => {
    const event = JSON.parse(line);
    if (event.type === "ping") return;
    if (event.type === "done" || event.type === "error" || event.type === "idle") finished = true;
    onEvent?.(event);
  };
  try {
    while (true) {
      if (signal?.aborted) throw createAbortError();
      const { value, done } = await reader.read();
      if (signal?.aborted) throw createAbortError();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let index;
      while ((index = buffer.indexOf("\n")) >= 0) {
        const line = buffer.slice(0, index).trim();
        buffer = buffer.slice(index + 1);
        if (line) dispatch(line);
      }
    }
    if (signal?.aborted) throw createAbortError();
    buffer += decoder.decode();
    if (buffer.trim()) dispatch(buffer.trim());
    if (!finished && !allowEmptyFinish) throw new Error(t("chat.interrupted"));
  } catch (err) {
    if (signal?.aborted || err?.name === "AbortError") throw (err?.name === "AbortError" ? err : createAbortError());
    throw err;
  } finally {
    signal?.removeEventListener?.("abort", onAbort);
    await reader.cancel().catch(() => {});
    try { reader.releaseLock(); } catch { /* already released */ }
  }
}

async function chatStreamRequest(message, onEvent, extra = {}, options = {}) {
  const signal = options?.signal || null;
  if (signal?.aborted) throw createAbortError();
  const payload = extra && typeof extra === "object" ? { message, ...extra } : { message };
  const response = await fetch(appUrl("/api/chat/stream"), {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json", ...(options?.headers || {}) }),
    body: JSON.stringify(payload),
    ...(signal ? { signal } : {}),
  });
  return readChatNDJSONResponse(response, onEvent, signal);
}

async function chatAttachStreamRequest(streamId = "", onEvent, options = {}) {
  const signal = options?.signal || null;
  if (signal?.aborted) throw createAbortError();
  const url = appUrl(`/api/chat/stream${streamId ? `?stream_id=${encodeURIComponent(streamId)}` : ""}`);
  const response = await fetch(url, {
    method: "GET",
    headers: authHeaders({ ...(options?.headers || {}) }),
    ...(signal ? { signal } : {}),
  });
  return readChatNDJSONResponse(response, onEvent, signal, { allowEmptyFinish: true });
}

export const api = {
  bootstrap: (options = {}) => request("/api/bootstrap", options),
  authSession: () => request("/api/auth/session"),
  // Signing out forgets every cached project of this browser profile first.
  // The server then makes the next signed-in account active (data.user), or
  // with `all` signs out every account of this browser.
  logout: async ({ all = false } = {}) => {
    await clearClientData();
    return request("/api/auth/logout", { method: "POST", body: all ? { all: true } : {} });
  },
  // Accounts signed in on this browser (profile cards, never tokens).
  accounts: () => request("/api/auth/accounts", { noCache: true }),
  switchAccount: (username) => request("/api/auth/switch", { method: "POST", body: { username } }),
  revision: () => request("/api/revision"),
  // Live agent presence (T-0043, presence.js); never cached.
  presence: () => request("/api/presence", { noCache: true }),
  changes: (since, { lite = true } = {}) => request(`/api/changes${qs({ since, bodies: lite ? 0 : 1 })}`),
  remoteInfo: () => request("/api/remote/info"),
  mobileSession: () => request("/api/mobile/session"),
  connectionInfo: () => request("/api/mobile/connection"),
  mobileApps: () => request("/api/mobile/apps"),
  createPairing: (body) => request("/api/mobile/pair", { method: "POST", body }),
  // Through a Cloudflare Tunnel the computer confirms the claim first: the
  // reply is 202 {pending, confirm_code}; onPending shows the code while this
  // waits for the token (mobile-tunnel-model.js).
  claimPairing: async (token, { onPending, isCancelled } = {}) => {
    const first = await request("/api/mobile/pair/claim", { method: "POST", body: { token, device_id: deviceId || undefined } });
    if (!first?.pending) return first;
    return awaitConfirmedClaim(first, token, {
      post: (path, body) => request(`/${path}`, { method: "POST", body }), onPending, isCancelled,
    }).catch((err) => {
      if (err.cancelled) err.message = t("mobile.confirm.cancelled");
      else if (err.message === "expired") err.message = t("mobile.confirm.expired");
      throw err;
    });
  },
  mobileTunnel: () => request("/api/mobile/tunnel", { noCache: true }),
  setMobileTunnel: (body) => request("/api/mobile/tunnel", { method: "POST", body, write: false }),
  // Settings › Admin › Remote access (server mode of a personal ARK).
  remoteAccess: () => request("/api/mobile/remote-access", { noCache: true }),
  setRemoteAccess: (body) => request("/api/mobile/remote-access", { method: "POST", body, write: false }),
  pendingClaims: () => request("/api/mobile/pairs/pending", { noCache: true }),
  confirmClaim: (id, approve) => request(`/api/mobile/pairs/pending/${encodeURIComponent(id)}/confirm`, { method: "POST", body: { approve }, write: false }),
  pairings: () => request("/api/mobile/pairs"),
  revokePairing: (id) => request(`/api/mobile/pairs/${encodeURIComponent(id)}/revoke`, { method: "POST", body: {} }),
  // Merge the person's devices into one ({ids} or {like}; dry_run previews)
  // and list or revoke devices unseen for 30 days.
  mergeDevices: (body) => request("/api/mobile/pairs/merge", { method: "POST", body }),
  staleDevices: (body) => request("/api/mobile/pairs/stale", { method: "POST", body }),
  setPairPermission: (id, permission) => request(`/api/mobile/pairs/${encodeURIComponent(id)}/permission`, { method: "POST", body: { permission } }),
  // ARK Studio desktop link code (Go-only route; desktop-hub.js).
  linkDesktop: ({ signal, ...body } = {}) => request("/api/desktop/link", { method: "POST", body, signal }),
  logoutMobile: () => request("/api/mobile/session", { method: "DELETE" }),
  project: (options = {}) => request("/api/project", options),
  assignees: () => request("/api/project/assignees"),
  projectMentions: (projectId = "") => {
    const key = String(projectId || "");
    return key && key !== tabProjectId()
      ? projectRequest(key, "/api/project/mentions", { noCache: true })
      : request("/api/project/mentions", { noCache: true });
  },
  // `query`: graph_limit/graph_types/graph_statuses/graph_days when the Home filter is not on the account (home-filter-model.js).
  overview: (options = {}, query = {}) => request(`/api/project/overview${qs(query)}`, options),
  // Board and Home support panel (support-panel.js); kept 10 s by the server.
  projectSupport: () => request("/api/project/support", { noCache: true }),
  // Lines of work (branch:<name> tags; store/branches.go); kept per project revision by the server.
  branches: () => request("/api/project/branches", { noCache: true }), gitGraph: (limit = 100, remotes = true) => request(`/api/project/git-graph${qs({ limit, ...(remotes === false ? { remotes: 0 } : {}) })}`, { noCache: true }), gitGraphCommit: (path, hash) => request(`/api/project/git-graph/commit${qs({ path, hash })}`, { noCache: true }), gitGraphDiff: (path, hash, file, oldFile = "") => request(`/api/project/git-graph/diff${qs({ path, hash, file, ...(oldFile ? { old_file: oldFile } : {}) })}`, { noCache: true }),
  // Scheduled Assistant tasks (routes_schedules.go).
  schedules: () => request("/api/project/schedules", { noCache: true }),
  schedulesPost: (body) => request("/api/project/schedules", { method: "POST", body }),
  scheduleRoadmapPreview: (run, scope = "") => request(`/api/project/schedules${qs({ action: "roadmap_preview", run, ...(scope ? { scope } : {}) })}`, { noCache: true }),
  scheduleTranscript: (run) => request(`/api/project/schedules/transcript${qs({ run })}`, { noCache: true }),
  autoResearchGet: (uid) => request(`/api/units/${encodeURIComponent(uid)}/auto-research`, { noCache: true }), // Auto-Research / RRSI (T-0711/T-0713/T-1125)
  autoResearchStart: (uid, body) => request(`/api/units/${encodeURIComponent(uid)}/auto-research`, { method: "POST", body }),
  autoResearchUpdateConfig: (uid, body = {}) => request(`/api/units/${encodeURIComponent(uid)}/auto-research/config`, { method: "POST", body }),
  autoResearchAction: (uid, action, body = {}) => request(`/api/units/${encodeURIComponent(uid)}/auto-research/${encodeURIComponent(action)}`, { method: "POST", body }),
  branchSuggest: (query = {}) => request(`/api/project/branches/suggest${qs(query)}`, { noCache: true }),
  // name: one line, or a list of lines (their combined page).
  branchTopic: (name, { full = false, exact = false, fresh = false } = {}) => request(`/api/project/branch-topic${qs({ name, ...(full ? { full: 1 } : {}), ...(exact ? { exact: 1 } : {}) })}`, { fresh }),
  renameLine: (body) => request("/api/project/branches/rename", { method: "POST", body }),
  projects: () => request("/api/projects"),
  createProject: (body) => request("/api/projects", { method: "POST", body }),
  openProject: (body) => request("/api/projects/open", { method: "POST", body, write: false }),
  // The person looked at the Needs you list (all) or some of its items (project picker badges).
  markNeedsSeen: (body) => request("/api/needs/seen", { method: "POST", body, write: false }),
  needsNew: () => request("/api/needs/new", { noCache: true }),
  // Units others assigned to the person in this project (Needs you › Assigned to me).
  needsAssigned: () => request("/api/needs/assigned"),
  // Replies to the person's comments in this project (Needs you › Replies to my comments).
  needsReplies: () => request("/api/needs/replies"),
  needsHistory: () => request("/api/needs/history", { noCache: true }),
  // The person's message board across projects (myboard.go); `project` limits it to one.
  meBoard: ({ project = "", fresh = false, pulseWindow = "" } = {}) => request(`/api/me/board${qs({
    project: project || undefined,
    fresh: fresh ? 1 : undefined,
    pulse_window: pulseWindow || undefined,
  })}`, { noCache: true }),
  updateProject: (body) => request("/api/project", { method: "PATCH", body }),
  deleteProject: (body) => request("/api/project", { method: "DELETE", body }),
  // Archive or unarchive the open project (project admins; server routes_projectarchive.go).
  archiveProject: () => request("/api/project/archive", { method: "POST", body: {} }),
  unarchiveProject: () => request("/api/project/unarchive", { method: "POST", body: {} }),
  updateSettings: (body) => request("/api/project/settings", { method: "PATCH", body }),
  effectiveSettings: () => request("/api/settings/effective"),
  personalSettings: (scope = "assistant") => request(`/api/personal/settings${qs({ scope })}`),
  savePersonalSettings: (scope, body) => request(
    `/api/personal/settings${qs({ scope })}`, { method: "POST", body }),
  changePassword: (body) => request("/api/org/password", { method: "POST", body }),
  me: (options = {}) => request("/api/me", options),
  updateMe: (body) => request("/api/me", { method: "PATCH", body }),
  uploadAvatar: (body) => request("/api/me/avatar", { method: "POST", body }),
  removeAvatar: () => request("/api/me/avatar", { method: "DELETE" }),
  changeOwnPassword: (body) => request("/api/me/password", { method: "POST", body }),
  orgOverview: () => request("/api/org"),
  orgUsers: () => request("/api/org/users"),
  createOrgUser: (body) => request("/api/org/users", { method: "POST", body }),
  updateOrgUser: (id, body) => request(`/api/org/users/${encodeURIComponent(id)}`,
    { method: "PATCH", body }),
  deleteOrgUser: (id) => request(`/api/org/users/${encodeURIComponent(id)}`,
    { method: "DELETE" }),
  resetOrgPassword: (id, body) => request(
    `/api/org/users/${encodeURIComponent(id)}/password`, { method: "POST", body }),
  orgTeams: () => request("/api/org/teams"),
  orgProject: (id) => request(`/api/org/projects/${encodeURIComponent(id)}`),
  // Terminals switch and terminal account (terminal_settings.go).
  terminalSettings: () => request("/api/org/terminal", { noCache: true }),
  saveTerminalSettings: (body) => request("/api/org/terminal", { method: "POST", body }),
  // Your own Linux account for terminals (terminal_account.go).
  terminalAccount: () => request("/api/personal/terminal-account", { noCache: true }),
  saveTerminalAccount: (body) => request("/api/personal/terminal-account", { method: "POST", body }),
  createOrgTeam: (body) => request("/api/org/teams", { method: "POST", body }),
  updateOrgTeam: (id, body) => request(`/api/org/teams/${encodeURIComponent(id)}`,
    { method: "PATCH", body }),
  deleteOrgTeam: (id) => request(`/api/org/teams/${encodeURIComponent(id)}`,
    { method: "DELETE" }),
  addTeamMember: (id, user) => request(
    `/api/org/teams/${encodeURIComponent(id)}/members`, {
      method: "POST", body: { user },
    }),
  removeTeamMember: (id, userId) => request(
    `/api/org/teams/${encodeURIComponent(id)}/members/${encodeURIComponent(userId)}`,
    { method: "DELETE" }),
  grantProject: (projectId, body) => request(
    `/api/org/projects/${encodeURIComponent(projectId)}/grants`,
    { method: "POST", body }),
  revokeProjectGrant: (projectId, body) => request(
    `/api/org/projects/${encodeURIComponent(projectId)}/grants/revoke`,
    { method: "POST", body }),
  // Project invite links (Go only, routes_invites.go).
  projectInvites: (projectId) => request(`/api/org/projects/${encodeURIComponent(projectId)}/invites`),
  createProjectInvite: (projectId, body) => request(
    `/api/org/projects/${encodeURIComponent(projectId)}/invites`, { method: "POST", body }),
  revokeProjectInvite: (projectId, inviteId) => request(
    `/api/org/projects/${encodeURIComponent(projectId)}/invites/${encodeURIComponent(inviteId)}/revoke`,
    { method: "POST", body: {} }),
  inviteSettings: () => request("/api/org/invite-settings"),
  saveInviteSettings: (body) => request("/api/org/invite-settings", { method: "POST", body }),
  projectStorage: () => request("/api/org/project-storage"),
  saveProjectStorage: (body) => request("/api/org/project-storage", { method: "POST", body }),
  checkProjectStorage: (path) => request("/api/org/project-storage", { method: "POST", body: { check: path }, write: false }),
  revealProject: (body) => request("/api/projects/reveal", { method: "POST", body, write: false }),
  invitePreview: (token) => request("/api/auth/invite/preview", { method: "POST", body: { token }, write: false }),
  acceptInvite: (token) => request("/api/auth/invite/accept", { method: "POST", body: { token } }),

  skills: () => request("/api/skills"),
  setupState: () => request("/api/skills/setup/state"),
  // ARK health check (Settings › Overview); refresh probes the agent CLIs again.
  setupStatus: (refresh = false) => request(`/api/setup/status${refresh ? "?refresh=1" : ""}`),
  // Settings › Server: global Assistant layer and server environment (Go only).
  serverSettings: () => request("/api/server/settings"),
  saveServerAssistant: (body) => request("/api/server/settings/assistant", { method: "PATCH", body, write: false }),
  testServerAssistant: (body) => request("/api/server/settings/assistant/test", { method: "POST", body, write: false }),
  // Model accounts (routes_modelaccounts.go, D-0064).
  modelAccounts: () => request("/api/server/model-accounts", { noCache: true }),
  saveModelAccountSettings: (body) => request("/api/server/model-accounts/settings", { method: "POST", body, write: false }),
  createModelAccount: (body) => request("/api/server/model-accounts", { method: "POST", body, write: false }),
  updateModelAccount: (id, body) => request(`/api/server/model-accounts/${encodeURIComponent(id)}`,
    { method: "POST", body, write: false }),
  modelAccountAction: (id, action, body = {}) => request(
    `/api/server/model-accounts/${encodeURIComponent(id)}/${encodeURIComponent(action)}`, { method: "POST", body, write: false }),
  modelAccountLoginTicket: (terminal) => request(
    `/api/server/model-accounts/login/${encodeURIComponent(terminal)}/ticket`, { method: "POST", body: {}, write: false }),
  modelAccountLoginKill: (terminal) => request(
    `/api/server/model-accounts/login/${encodeURIComponent(terminal)}/kill`, { method: "POST", body: {}, write: false }),
  projectModelAccounts: () => request("/api/project/model-accounts", { noCache: true }),
  saveProjectModelAccounts: (defaults, accounts) => request("/api/project/model-accounts", { method: "POST", body: accounts ? { project_accounts: accounts, accounts } : { defaults } }),
  importPersonalModelAccountsToProject: (body) => request("/api/project/model-accounts/owned/import-personal", { method: "POST", body, write: false }),
  modelAccountsQuotaSummary: (projectId = "") => {
    const pid = String(projectId || "").trim();
    const q = pid.startsWith("prj_") ? `?project=${encodeURIComponent(pid)}` : "";
    return request(`/api/model-accounts/quota-summary${q}`, { noCache: true });
  },
  setupConfirm: (body) => request("/api/skills/setup/confirm", { method: "POST", body }),
  // Multi-user setup (docs/operations/multi-user-setup.md): resource, remove, location,
  // host, propose, verify, request-access, draft.
  setupAction: (action, body = {}) => request(`/api/skills/setup/${encodeURIComponent(action)}`,
    { method: "POST", body }),
  skill: (id) => request(`/api/skills/${encodeURIComponent(id)}`),
  renderSkill: (id, body) => request(`/api/skills/${encodeURIComponent(id)}/render`, { method: "POST", body }),
  validateSkill: (id, body) => request(`/api/skills/${encodeURIComponent(id)}/validate`, { method: "POST", body }),
  skillTask: (id, body) => request(`/api/skills/${encodeURIComponent(id)}/tasks`, { method: "POST", body }),

  units: (params = {}, options = {}) => request(`/api/units${qs(params)}`, options),
  unit: (id, options = {}) => request(`/api/units/${encodeURIComponent(id)}`, options),
  createUnit: (body) => request("/api/units", { method: "POST", body }),
  updateUnit: (id, body) => request(`/api/units/${encodeURIComponent(id)}`, { method: "PATCH", body }),
  nodeHistory: (id, params = {}, project) => request(`/api/units/${encodeURIComponent(id)}/history${qs(params)}`,
    { headers: project ? { "X-ARK-Project": project } : {} }),
  setNodeHistory: (id, enabled, project) => request(`/api/units/${encodeURIComponent(id)}/history`,
    { method: "POST", body: { enabled }, headers: project ? { "X-ARK-Project": project } : {} }),
  nodeRevision: (id, revision, project) => request(`/api/units/${encodeURIComponent(id)}/history/${encodeURIComponent(revision)}`,
    { headers: project ? { "X-ARK-Project": project } : {} }),
  nodeDiff: (id, params = {}, project) => request(`/api/units/${encodeURIComponent(id)}/history/diff${qs(params)}`,
    { headers: project ? { "X-ARK-Project": project } : {} }),
  restoreNodeRevision: (id, body, project) => request(`/api/units/${encodeURIComponent(id)}/history/restore`,
    { method: "POST", body, headers: project ? { "X-ARK-Project": project } : {} }),
  applyNodeHistoryChange: (id, body, project) => request(`/api/units/${encodeURIComponent(id)}/history/apply`,
    { method: "POST", body, headers: project ? { "X-ARK-Project": project } : {} }),
  saveNodeVersion: (id, expected_hash, project) => request(`/api/units/${encodeURIComponent(id)}/history/checkpoint`,
    { method: "POST", body: { expected_hash }, headers: project ? { "X-ARK-Project": project } : {} }),
  // Review requests and review groups (server routes_reviews.go).
  unitReview: (id) => request(`/api/units/${encodeURIComponent(id)}/review`),
  reviewGroups: (params = {}) => request(`/api/reviews${qs(params)}`),
  reviewGroup: (id) => request(`/api/reviews/${encodeURIComponent(id)}`),
  createReviewGroup: (body) => request("/api/reviews", { method: "POST", body }),
  updateReviewGroup: (id, body) => request(`/api/reviews/${encodeURIComponent(id)}`, { method: "POST", body }),
  decideReviewGroup: (id, body) => request(`/api/reviews/${encodeURIComponent(id)}/decide`, { method: "POST", body }),
  reviewGroupComment: (id, body) => request(`/api/reviews/${encodeURIComponent(id)}/comments`, { method: "POST", body }),
  resolveReviewGroupComment: (id, commentId, resolved = true) => request(`/api/reviews/${encodeURIComponent(id)}/comments/${encodeURIComponent(commentId)}/resolve`, { method: "POST", body: { resolved } }),
  archiveUnit: (id) => request(`/api/units/${encodeURIComponent(id)}/archive`, { method: "POST", body: {} }),
  restoreUnit: (id) => request(`/api/units/${encodeURIComponent(id)}/restore`, { method: "POST", body: {} }),
  forceReleaseCheckout: (id) => request(`/api/units/${encodeURIComponent(id)}/checkout/force-release`, { method: "POST", body: {} }),
  trash: () => request("/api/trash"),
  // Go only (routes_projectmove.go): split a project, merge it into another.
  projectMoveClusters: () => request("/api/project-move/clusters"),
  movePlanCreate: (body) => request("/api/project-move/plans", { method: "POST", body }),
  movePlan: (id) => request(`/api/project-move/plans/${encodeURIComponent(id)}`),
  movePlanAction: (id, action, body = {}) => request(`/api/project-move/plans/${encodeURIComponent(id)}/${action}`, { method: "POST", body }),
  purgeUnit: (id) => request(`/api/trash/${encodeURIComponent(id)}`, { method: "DELETE" }),
  emptyTrash: () => request("/api/trash", { method: "DELETE" }),
  insertBetween: (id, body = {}) => request(`/api/units/${encodeURIComponent(id)}/insert-between`, { method: "POST", body }),
  // Multi-selection (Go only): shared-attribute read, one edit for many
  // units in one transaction, and grouping siblings under a new parent.
  unitsBatch: (ids = []) => request(`/api/units/batch${qs({ units: ids.join(",") })}`, { noCache: true }),
  batchUpdate: (body) => request("/api/units/batch", { method: "POST", body }),
  groupUnits: (body) => request("/api/units/group", { method: "POST", body }),
  ungroupUnit: (id, body = {}) => request(`/api/units/${encodeURIComponent(id)}/ungroup`, { method: "POST", body }),
  comments: (id) => request(`/api/units/${encodeURIComponent(id)}/comments`),
  addComment: (id, body) => request(`/api/units/${encodeURIComponent(id)}/comments`, { method: "POST", body }),
  resolveComment: (id, commentId, resolved = true) => request(
    `/api/units/${encodeURIComponent(id)}/comments/${encodeURIComponent(commentId)}/resolve`, { method: "POST", body: { resolved } }),
  graph: (params = {}) => request(`/api/graph${qs(params)}`),
  graphActivity: (days = 7, params = {}) => request(`/api/graph/activity${qs({ days, ...params })}`),
  // Lite snapshot: no node bodies (most of the bytes); graphBodies() adds them
  // for text filtering.  Both revalidate through GET /api/changes.
  graphSnapshot: (options = {}) => request("/api/graph/snapshot?bodies=0", options),
  graphBodies: (options = {}) => request("/api/graph/bodies", options),
  unitDetails: (ids) => request(`/api/unit-details${qs({ ids: (ids || []).join(",") })}`),
  timeline: (params = {}) => request(`/api/timeline${qs(params)}`), roadmap: (scope = "") => request(`/api/project/roadmap${scope ? qs({ scope }) : ""}`),
  activity: (limit = 40) => request(`/api/activity${qs({ limit })}`),

  createLink: (body) => request("/api/links", { method: "POST", body }),
  topics: ({ fresh = false } = {}) => request("/api/topics", { fresh }),
  // Ref "branch:<name>" (unit ids never hold ":"); exact = own units only; fresh skips cache.
  topic: (id, { full = false, exact = false, fresh = false } = {}) => (/^[^:\s]+:\S/.test(String(id))
    ? api.branchTopic(String(id).trim().split(/\s+/).map((tag) => tag.slice(tag.indexOf(":") + 1)), { full, exact, fresh })
    : request(`/api/units/${encodeURIComponent(id)}/members${full ? "?full=1" : ""}`, { fresh })),
  addTopicMembers: (id, members) => request(`/api/units/${encodeURIComponent(id)}/members`, { method: "POST", body: { add: members } }),
  designTopic: (id, body) => request(`/api/units/${encodeURIComponent(id)}/members`, { method: "PATCH", body }),
  updateLink: (id, body) => request(`/api/links/${encodeURIComponent(id)}`, { method: "PATCH", body }),
  deleteLink: (id) => request(`/api/links/${id}`, { method: "DELETE" }),
  addMedia: (body) => request("/api/media", { method: "POST", body }),
  uploadMedia: (body) => request("/api/media/upload", { method: "POST", body }),
  uploadMediaStream: (unit, file, caption = "", confirm = false) => {
    const form = new FormData(); if (unit) form.append("unit", unit);
    form.append("caption", caption || file.name || "upload"); form.append("confirm", confirm ? "1" : "0"); form.append("file", file, file.name || "upload.bin");
    return request("/api/media/upload/stream", { method: "POST", body: form });
  },
  // An image of the project, not of a unit (D-0062; Go only): {filename, data, caption?}.
  uploadProjectMedia: (body) => request("/api/media/project/upload", { method: "POST", body }),
  deleteMedia: (id) => request(`/api/media/${id}`, { method: "DELETE" }),
  // An attachment and the unit it belongs to ({..., unit, unit_title}).
  mediaInfo: (id) => request(`/api/media/${encodeURIComponent(id)}`),
  updateMedia: (id, body) => request(`/api/media/${id}`, { method: "PATCH", body }),
  openExternal: (body) => request("/api/open", { method: "POST", body }),

  insights: () => request("/api/assistant/insights"),
  applyInsight: (insight) => request("/api/assistant/apply", { method: "POST", body: { insight } }),
  extract: (body) => request("/api/assistant/extract", { method: "POST", body }),
  chat: (limit = 100) => request(`/api/chat?limit=${limit}`),
  assistantConfig: () => request("/api/assistant/config"),
  saveAssistantConfig: (body) => request("/api/assistant/config", { method: "POST", body }),
  testAssistantConfig: (body = {}) => request("/api/assistant/config/test", { method: "POST", body }),
  chatSend: (message, extra = {}) => request("/api/chat", { method: "POST", body: { message, ...extra } }),
  chatStream: (message, onEvent, extra = {}, options = {}) => chatStreamRequest(message, onEvent, extra, options),
  chatAttachStream: (streamId, onEvent, options = {}) => chatAttachStreamRequest(streamId, onEvent, options),
  chatStop: (streamId = "") => request("/api/chat/stop", { method: "POST", body: streamId ? { stream_id: streamId } : {} }),
  chatSteer: (message, streamId = "", extra = {}) => request("/api/chat/steer", { method: "POST", body: { message, ...(streamId ? { stream_id: streamId } : {}), ...(extra && typeof extra === "object" ? extra : {}) } }),
  clearChat: () => request("/api/chat", { method: "DELETE" }),
  dispatch: (task) => request(`/api/assistant/dispatch${qs({ task })}`),
  importSources: () => request("/api/import/infohub/sources"),
  previewImport: (path) => request(`/api/import/infohub/preview${qs({ path })}`),
  importInfoHub: (body) => request("/api/import/infohub", { method: "POST", body }),
  infoHubBrowse: (params = {}) => request(`/api/infohub/browse${qs(params)}`),
  infoHubGraph: (params = {}) => request(`/api/infohub/graph${qs(params)}`),
  infoHubUnit: (params = {}) => request(`/api/infohub/unit${qs(params)}`),
  infoHubImport: (body) => request("/api/infohub/import", { method: "POST", body }),
  // Go only (routes_importark.go): import from another ARK project.  Not
  // cached: the reply is about another project.
  importArkGraph: (params = {}) => request(`/api/import-ark/graph${qs(params)}`, { noCache: true }),
  importArkUnit: (project, uid) => request(`/api/import-ark/unit${qs({ project, uid })}`, { noCache: true }),
  importArkPreview: (body) => request("/api/import-ark/preview", { method: "POST", body, write: false }),
  importArkApply: (body) => request("/api/import-ark/apply", { method: "POST", body }),
  agentTokens: () => request("/api/personal/agent-tokens"),
  // Agent rules (Settings > Agents and Personal AI; the Home starter prompts).
  agentRules: () => request("/api/agent-rules"),
  saveAgentRules: (scope, settings) => request("/api/agent-rules", { method: "POST", body: { scope, settings } }),
  prompts: () => request("/api/prompts"),
  promptsPost: (body) => request("/api/prompts", { method: "POST", body }),
  previewAgentRules: (scope, settings) => request("/api/agent-rules", { method: "POST", body: { scope, settings, dry_run: true }, write: false }),
  // Experimental agent messages (agent-messages.js; docs/development/agent-messaging.md).
  agentMessages: (unit = "") => request(`/api/agent-messages${unit ? `?unit=${encodeURIComponent(unit)}` : ""}`),
  sendAgentMessage: (body) => request("/api/agent-messages", { method: "POST", body }),
  // Conversations with agents ARK did not start (agent-conversation.js; routes_agentconv.go).
  agentConversations: () => request("/api/agent-conversations", { noCache: true }),
  agentConversationThread: (target, { before = 0, known = "", seen = false, limit = 0 } = {}) => request(
    `/api/agent-conversations/thread${qs({ target, before: before || undefined, known: known || undefined,
      seen: seen ? 1 : undefined, limit: limit || undefined })}`, { noCache: true }),
  createAgentToken: (body) => request("/api/personal/agent-tokens", { method: "POST", body }),
  // Home starter-prompt token: mode copy | new | peek | cleanup (org/starter_tokens.go).
  starterToken: (body) => request("/api/personal/agent-tokens", { method: "POST", body: { purpose: "starter", ...body } }),
  revokeAgentToken: (id) => request(`/api/personal/agent-tokens/${encodeURIComponent(id)}`, { method: "DELETE" }),
  // The Inbox (inbox.js, views/inbox-tokens.js; server routes_inbox.go).
  inbox: (params = {}) => request(`/api/inbox${qs(params)}`, { noCache: true }),
  inboxCount: () => request("/api/inbox/count", { noCache: true }),
  inboxAdd: (body) => request("/api/inbox", { method: "POST", body }),
  // {ids}: the items the person read; without ids every item.
  inboxSeen: (ids) => request("/api/inbox/seen", { method: "POST", body: Array.isArray(ids) ? { ids } : {} }),
  inboxTriage: () => request("/api/inbox/triage", { method: "POST", body: {} }),
  inboxPrefs: (body) => request("/api/inbox/prefs", { method: "POST", body }),
  taskHandoffs: (arg = {}) => request(`/api/task-handoff${qs(typeof arg === "string" ? { unit: arg } : arg)}`),
  taskHandoff: (arg, session) => request("/api/task-handoff", { method: "POST", body: typeof arg === "object" && arg !== null ? arg : { unit: arg, session } }),
  inboxAcceptMany: (ids) => request("/api/inbox/accept", { method: "POST", body: { ids } }),
  inboxItem: (id, op, body = {}) => request(`/api/inbox/items/${encodeURIComponent(id)}/${op}`, { method: "POST", body }),
  inboxTokens: () => request("/api/personal/inbox-tokens", { noCache: true }),
  createInboxToken: (body) => request("/api/personal/inbox-tokens", { method: "POST", body }),
  revokeInboxToken: (id) => request(`/api/personal/inbox-tokens/${encodeURIComponent(id)}`, { method: "DELETE" }),

  gpuStatus: () => request("/api/gpu/status"),
  gpuServers: () => request("/api/gpu/servers"),
  gpuAdminServers: () => request("/api/gpu/admin/servers"),
  gpuServerUpsert: (body) => request("/api/gpu/servers/upsert", { method: "POST", body }),
  gpuServerToggle: (body) => request("/api/gpu/servers/toggle", { method: "POST", body }),
  gpuProbe: (body = {}) => request("/api/gpu/probe", { method: "POST", body }),
  gpuPrepareDispatch: (body) => request("/api/gpu/dispatch/prepare", { method: "POST", body }),
  gpuQueueStatus: () => request("/api/gpu/queue"),
  gpuDashboard: (options = {}) => request("/api/gpu/dashboard", options),
  resourcesGraph: (options = {}) => request("/api/resources/graph", options),
  resourceDevicePrivacy: (id, body) => request(`/api/resources/devices/${encodeURIComponent(id)}`, { method: "POST", body }),
  resourcesConnect: () => request("/api/resources/connect"),
  resourceConnectSave: (id, body) => request(`/api/resources/connect/${encodeURIComponent(id)}`, { method: "POST", body }),
  blackbox: () => request("/api/blackbox"),
  blackboxSnapshot: (reason = "manual") => request("/api/blackbox", {
    method: "POST", body: { reason },
  }),
  blackboxRestore: (id) => request(`/api/blackbox/${encodeURIComponent(id)}/restore`, {
    method: "POST", body: {},
  }),
  gpuJobs: (params = {}) => request(`/api/queue/jobs${params && Object.keys(params).length ? qs(params) : ""}`),
  gpuSubmit: (body) => request("/api/queue/jobs", { method: "POST", body }),
  gpuSubmitWorkflow: (body) => request("/api/queue/workflows", { method: "POST", body }),
  gpuCancel: (id, opts = {}) => request(`/api/queue/jobs/${encodeURIComponent(id)}/cancel`, { method: "POST", body: opts || {} }),
  gpuJobLogs: (id) => request(`/api/queue/jobs/${encodeURIComponent(id)}/logs`),
  queueWatchExternal: (body) => request("/api/queue/jobs/watch", { method: "POST", body }),

  // Session context (docs/agents/session-context.md): internal + uploaded sessions.
  sessionContext: (id) => request(`/api/session-contexts/${encodeURIComponent(id)}`),
  sessionContexts: (options = {}) => request("/api/session-contexts", options),
  sessionContextTranscript: (id) => request(`/api/session-contexts/${encodeURIComponent(id)}/transcript`),
  sessionContextSummary: (id) => request(`/api/session-contexts/${encodeURIComponent(id)}/context`),
  updateSessionContext: (id, body) => request(`/api/session-contexts/${encodeURIComponent(id)}`, { method: "PATCH", body }),
  deleteSessionContext: (id) => request(`/api/session-contexts/${encodeURIComponent(id)}`, { method: "DELETE" }),
  continueSessionContext: (id, body) => request(`/api/session-contexts/${encodeURIComponent(id)}/continue`, { method: "POST", body }),
  sessionContextRawUrl: (id) => authenticatedUrl(`/api/session-contexts/${encodeURIComponent(id)}/raw`),
  sessionPresets: (options = {}) => request("/api/agent-sessions/presets", options),
  sessionGroups: (options = {}) => request("/api/agent-sessions/groups", options),
  agentSessions: (options = {}) => {
    const { query = null, ...rest } = options;
    return request(`/api/agent-sessions${qs(query || {})}`, rest);
  },
  // Finished sessions the person has not opened yet, seen marks and the
  // notification switches (session-notices.js; Go only: session_notices.go).
  sessionNotices: () => request("/api/agent-sessions/notices", { noCache: true }),
  markSessionsSeen: (ids) => request("/api/agent-sessions/notices", { method: "POST", body: { seen: ids }, write: false }),
  setSessionNoticePrefs: (prefs) => request("/api/agent-sessions/notices", { method: "POST", body: { prefs }, write: false }),
  providers: () => request("/api/providers"),
  refreshProviders: () => request("/api/providers/refresh", { method: "POST", body: {} }),
  worktrees: (options = {}) => request("/api/worktrees", options),
  createWorktree: (body) => request("/api/worktrees/create", { method: "POST", body }),
  removeWorktree: (body) => request("/api/worktrees/remove", { method: "POST", body }),
  agentSession: (id, options = {}) => request(`/api/agent-sessions/${encodeURIComponent(id)}`, options),
  createSession: (body) => request("/api/agent-sessions", { method: "POST", body }),
  workers: () => request("/api/workers", { noCache: true }),
  devices: () => request("/api/devices", { noCache: true }),
  execDevice: (id, body) => request(`/api/devices/${encodeURIComponent(id)}/exec`, { method: "POST", body }),
  deleteDevice: (id) => request(`/api/devices/${encodeURIComponent(id)}`, { method: "DELETE" }),
  setSessionDevices: (id, preferred_devices) => request(`/api/agent-sessions/${encodeURIComponent(id)}/devices`, { method: "POST", body: { preferred_devices } }),
  workerToken: (body = {}) => request("/api/workers/token", { method: "POST", body }),
  workerJobs: (id) => request(`/api/workers/${encodeURIComponent(id)}/jobs`, { noCache: true }),
  workerJob: (id, jobId, offset = 0) => request(`/api/workers/${encodeURIComponent(id)}/jobs/${encodeURIComponent(jobId)}?offset=${encodeURIComponent(String(offset || 0))}`, { noCache: true }),
  startWorkerJob: (id, body) => request(`/api/workers/${encodeURIComponent(id)}/jobs`, { method: "POST", body }),
  killWorkerJob: (id, jobId) => request(`/api/workers/${encodeURIComponent(id)}/jobs/${encodeURIComponent(jobId)}/kill`, { method: "POST", body: {} }),
  syncWorker: (id) => request(`/api/workers/${encodeURIComponent(id)}/sync`, { method: "POST", body: {} }),
  sessionStart: (task = "") => request(`/api/agent-sessions/start${task ? `?task=${encodeURIComponent(task)}` : ""}`),
  sessionInput: (id, text, context = null) => request(`/api/agent-sessions/${encodeURIComponent(id)}/input`, { method: "POST", body: context ? { text, context } : { text } }),
  sessionSteer: (id, text, context = null, opts = false) => request(`/api/agent-sessions/${encodeURIComponent(id)}/steer`, { method: "POST", body: { text, ...(context ? { context } : {}), ...(opts?.now || opts === true ? { now: true } : {}), ...(opts?.queue ? { mode: "queue" } : {}) } }),
  sessionRemoveSteer: (id, steerId) => request(`/api/agent-sessions/${encodeURIComponent(id)}/steer/${encodeURIComponent(steerId)}`, { method: "DELETE" }),
  sessionUpdateSteer: (id, steerId, text) => request(`/api/agent-sessions/${encodeURIComponent(id)}/steer/${encodeURIComponent(steerId)}`,
    { method: "PATCH", body: { text } }),
  sessionReorderSteer: (id, order) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/steer/reorder`,
    { method: "POST", body: { order } }),
  sessionApprovals: (id) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/approvals`),
  sessionApproval: (id, requestId, decision, message = "") => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/approvals/${encodeURIComponent(requestId)}`,
    { method: "POST", body: { decision, message } }),
  forkSession: (id, body) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/fork`, { method: "POST", body }),
  sessionValidateContext: (id, context) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/context/validate`,
    { method: "POST", body: { context } }),
  continueSession: (id, text, extra = {}) => request(`/api/agent-sessions/${encodeURIComponent(id)}/continue`,
    { method: "POST", body: { text, ...extra } }),
  stopSession: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}/stop`,
    { method: "POST", body: {} }),
  archiveSession: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}/archive`,
    { method: "POST", body: {} }),
  relaunchSession: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}/relaunch`,
    { method: "POST", body: {} }),
  deleteSession: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}`, { method: "DELETE" }),
  renameSession: (id, title) => request(`/api/agent-sessions/${encodeURIComponent(id)}`, { method: "PATCH", body: { title } }),
  closeSession: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}`, { method: "PATCH", body: { closed: true } }),
  archiveSessionEnded: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}/archive`, { method: "POST", body: { end: true } }),
  deleteSessionEnded: (id) => request(`/api/agent-sessions/${encodeURIComponent(id)}?end=1`, { method: "DELETE" }),
  sessionLogs: (id, stream = "stdout", offset = 0, limit = 300) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/logs${qs({ stream, offset, limit })}`),
  // query: { tail, known, agent, item } (a page of items, an unchanged marker,
  // one sub-agent's transcript, one tool item).
  sessionTranscript: (id, options = {}) => {
    const { query = null, ...rest } = options;
    return request(`/api/agent-sessions/${encodeURIComponent(id)}/transcript${qs(query || {})}`, rest);
  },
  sessionSteerNow: (id, steerId) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/steer/${encodeURIComponent(steerId)}`,
    { method: "POST", body: { action: "send_now" } }),
  sessionMedia: (id) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/media`),
  sessionArtifacts: (id, path = "") => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/artifacts${qs({ path })}`),
  sessionArtifactRead: (id, path) => request(
    `/api/agent-sessions/${encodeURIComponent(id)}/artifacts/read${qs({ path })}`),
  sessionArtifactUrl: (id, path, download = false, opts = "") => authenticatedUrl(
    `/api/agent-sessions/${encodeURIComponent(id)}/artifacts/${download ? "download" : "read"}${qs({ path, ...(download && opts?.inline ? { inline: 1 } : {}) })}`,
    typeof opts === "string" ? (opts ? { project: opts } : {}) : (opts?.project ? { project: opts.project } : {})),

  // Project-scoped Files workspace (tree, editor, git review, terminals).
  workspaceInfo: () => request("/api/workspace/info"),
  workspaceTree: (path = "", depth = 1, options = {}) => request(`/api/workspace/tree${qs({ path, depth })}`, options),
  workspaceSearch: (q, limit = 100) => request(`/api/workspace/search${qs({ q, limit })}`),
  // Workbench Search: file contents and node text (title, body, tags, comments).
  workspaceGrep: (params = {}, options = {}) => request(`/api/workspace/grep${qs(params)}`, options),
  searchNodes: (params = {}, options = {}) => request(`/api/search/nodes${qs(params)}`, options),
  // Streaming variant (stream=1, NDJSON): onEvent gets {type: "node"|"file",
  // node|file}, then {type: "done", ...summary} or {type: "error", message}.
  // Abort with options.signal; the server then stops scanning.
  searchStream: async (kind, params = {}, onEvent = null, options = {}) => {
    const path = kind === "files" ? "/api/workspace/grep" : "/api/search/nodes";
    let response;
    try {
      response = await fetch(appUrl(`${path}${qs({ ...params, stream: 1 })}`), { signal: options.signal, headers: authHeaders() });
    } catch (error) {
      if (error.name === "AbortError") throw error;
      throw new Error(t("api.network_error"));
    }
    if (!response.ok) {
      let data = null;
      try { data = await response.json(); } catch { /* not JSON */ }
      const english = data?.error?.message || `HTTP ${response.status}`;
      const error = new Error(data?.error && typeof data.error === "object" ? serverErrorText(data.error, english) : english);
      error.status = response.status;
      throw error;
    }
    if (!response.body) throw new Error(t("api.streaming_unsupported"));
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    const dispatch = (line) => {
      if (!line.trim()) return;
      let event;
      try { event = JSON.parse(line); } catch { return; }
      onEvent?.(event);
    };
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let index;
      while ((index = buffer.indexOf("\n")) >= 0) {
        dispatch(buffer.slice(0, index));
        buffer = buffer.slice(index + 1);
      }
    }
    dispatch(buffer + decoder.decode());
  },
  workspaceFile: (path) => request(`/api/workspace/file${qs({ path })}`),
  workspaceSave: (body) => request("/api/workspace/file", { method: "POST", body }),
  workspaceCreate: (body) => request("/api/workspace/create", { method: "POST", body }),
  workspaceRename: (body) => request("/api/workspace/rename", { method: "POST", body }),
  workspaceDelete: (body) => request("/api/workspace/delete", { method: "POST", body }),
  workspaceChanges: (base = "HEAD", options = {}) => request(`/api/workspace/changes${qs({ base })}`, options),
  workspaceDiff: (path, base = "HEAD") => request(`/api/workspace/diff${qs({ path, base })}`),
  // Timeline: a file's git history and its text at one commit (read-only).
  workspaceTimeline: (path, limit = 100) => request(`/api/workspace/timeline${qs({ path, limit })}`),
  workspaceShow: (path, rev) => request(`/api/workspace/show${qs({ path, rev })}`),
  // Interactive HTML preview: a folder-scoped, expiring token (renewed while open).
  workspacePreviewToken: (path) => request(`/api/workspace/preview-token${qs({ path })}`),
  workspacePreviewRenew: (token) => request(`/api/workspace/preview-token${qs({ renew: token })}`),
  // The same for an HTML attachment (the attachment alone when it is an upload).
  mediaPreviewToken: (id) => request(`/api/media/${encodeURIComponent(id)}/preview-token`),
  // Search › Replace: preview (apply false) or apply the previewed files.
  workspaceReplace: (body) => request("/api/workspace/replace", { method: "POST", body }),
  // Interactive terminals (terminal-panel.js, routes_shells.go).
  shellList: () => request("/api/workspace/terminals/shells", { noCache: true }),
  shellCreate: (body) => request("/api/workspace/terminals/shells", { method: "POST", body, write: false }),
  shellTicket: (id) => request(`/api/workspace/terminals/shells/${encodeURIComponent(id)}/ticket`, { method: "POST", body: {}, write: false }),
  shellRename: (id, title) => request(`/api/workspace/terminals/shells/${encodeURIComponent(id)}/rename`, { method: "POST", body: { title }, write: false }),
  shellKill: (id) => request(`/api/workspace/terminals/shells/${encodeURIComponent(id)}/kill`, { method: "POST", body: {}, write: false }),
  workspaceTerminals: () => request("/api/workspace/terminals"),
  workspaceTerminal: (id, offset = 0, limit = 300) => request(
    `/api/workspace/terminals/${encodeURIComponent(id)}${qs({ offset, limit })}`),
  workspaceTerminalStart: (body) => request("/api/workspace/terminals", { method: "POST", body }),
  workspaceTerminalStdin: (id, text) => request(
    `/api/workspace/terminals/${encodeURIComponent(id)}/stdin`, { method: "POST", body: { text } }),
  workspaceTerminalCancel: (id) => request(
    `/api/workspace/terminals/${encodeURIComponent(id)}/cancel`, { method: "POST", body: {} }),
  workspaceTerminalResize: (id, cols, rows) => request(
    `/api/workspace/terminals/${encodeURIComponent(id)}/resize`,
    { method: "POST", body: { cols, rows } }),
  workspaceTerminalClose: (id) => request(
    `/api/workspace/terminals/${encodeURIComponent(id)}`, { method: "DELETE" }),
  workspaceTerminalStream: async (id, offset = 0, onEvent = null, signal = null) => {
    const response = await fetch(
      appUrl(`/api/workspace/terminals/${encodeURIComponent(id)}/stream${qs({ offset })}`),
      { signal, headers: authHeaders() });
    if (!response.ok) {
      let detail = t("api.terminal_stream_failed", { status: response.status });
      try {
        const data = await response.json();
        detail = data?.error?.message ? serverErrorText(data.error, data.error.message) : detail;
      } catch { /* plain error */ }
      throw new Error(detail);
    }
    if (!response.body) throw new Error(t("api.streaming_unsupported"));
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    let finished = false;
    while (!finished) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let index;
      while ((index = buffer.indexOf("\n\n")) >= 0) {
        const frame = buffer.slice(0, index);
        buffer = buffer.slice(index + 2);
        let event = "message";
        let data = "";
        for (const line of frame.split("\n")) {
          if (line.startsWith("event:")) event = line.slice(6).trim();
          else if (line.startsWith("data:")) data += line.slice(5).trim();
        }
        if (!data) continue;
        let payload;
        try { payload = JSON.parse(data); } catch { continue; }
        onEvent?.({ event, data: payload });
        if (event === "done") { finished = true; break; }
      }
    }
    try { await reader.cancel(); } catch { /* already closed */ }
  },
};

export function mediaUrl(media) {
  if (!media) return "";
  const url = String(media.url || "");
  if (/^(?:https?:\/\/|data:|blob:)/i.test(url)) {
    return authenticatedUrl(url);
  }
  if (media.raw_url) return authenticatedUrl(media.raw_url);
  if (/^[a-z][a-z0-9+.-]*:/i.test(url)) {
    return authenticatedUrl(url);
  }
  return "";
}

export function exportUrl(format, project = "") {
  const extra = project ? `&project=${encodeURIComponent(project)}` : "";
  return authenticatedUrl(`/api/export?format=${encodeURIComponent(format)}${extra}`);
}

/** ZIP of Markdown notes (with media) for the given node UIDs; depth = referenced-node hops. */
function bundleQuery(uids, { depth = 1, project = "" } = {}) {
  const units = [...new Set((uids || []).map((uid) => String(uid || "").trim()).filter(Boolean))];
  const params = new URLSearchParams({ format: "bundle", depth: String(Number(depth) || 0), units: units.join(",") });
  // Name the tab's project: the server's per-session project may differ.
  if (project) params.set("project", String(project));
  return `/api/export?${params}`;
}

export function bundleExportUrl(uids, options = {}) {
  return authenticatedUrl(bundleQuery(uids, options));
}

/** Validate a bundle export before downloading; resolves to {nodes, files, missing, bytes}. */
export function checkBundleExport(uids, options = {}) {
  return request(`${bundleQuery(uids, options)}&check=1`);
}

/**
 * Forget cached project data: IndexedDB entries of every account and the
 * service worker's media cache.  ``signOut`` also stops caching until the
 * next sign-in identifies the account again.
 */
export async function clearClientData({ signOut = true } = {}) {
  try { await clientCache.clearAll({ signOut }); } catch { /* storage unavailable */ }
  if (signOut) {
    try {
      localStorage.removeItem("ark.cache.identity");
      localStorage.removeItem("ark.cache.lastProject");
      // Starter token values older builds kept here (starter-token-store.js).
      clearStarterTokens(localStorage);
    } catch { /* storage disabled */ }
  }
  try {
    navigator.serviceWorker?.controller?.postMessage({ type: "ark-media-clear" });
  } catch { /* no worker */ }
}

/** Bind the cache (and the worker's media cache) to the signed-in account. */
export async function configureClientCache({ cacheId, schema, project }) {
  await clientCache.configure({ cacheId, schema, project });
  try {
    navigator.serviceWorker?.controller?.postMessage({ type: "ark-media-identity", id: cacheId || "" });
  } catch { /* no worker */ }
}

export { clientCache };
