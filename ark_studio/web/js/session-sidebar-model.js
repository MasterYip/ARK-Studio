// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for the Sessions sidebar view (session-sidebar.js): the
// remembered session and provider/model choice, the session switcher list,
// the "add context" candidates, transcript windowing and paint throttling.
// No DOM and no imports (tests load it in a bare VM).

export const SIDEBAR_STORE_KEY = "ark.sessionSidebar.v1";
export const SESSION_SIDEBAR_SCOPE_KEY = "ark.sessionSidebar.scope";
export const SCOPE_ALL = "all";
export const SCOPE_PROJECT = "project";
export const ALL_PROJECTS_BUCKET = "__all__";
export const NEW_SESSION = "";
export const RECENT_LIMIT = 30;
export const BLOCK_WINDOW = 80;
export const PAINT_INTERVAL_MS = 200;
export const MAX_CANDIDATES = 8;

const ACTIVE = ["starting", "running", "idle", "stopping"];
const isActive = (session) => Boolean(session) && ACTIVE.includes(session.status);
const text = (value, max) => String(value ?? "").trim().slice(0, max);

export const MAX_PROJECT_SESSIONS = 40;

/**
 * Stored sidebar state: the open session, the one open per project
 * (`byProject`, so switching projects and back reopens it) and the
 * provider/model for a new one.
 */
export function normalizeSidebarPrefs(raw) {
  const src = raw && typeof raw === "object" ? raw : {};
  const byProject = {};
  const stored = src.byProject && typeof src.byProject === "object" ? src.byProject : {};
  for (const [project, id] of Object.entries(stored).slice(-MAX_PROJECT_SESSIONS)) {
    if (project && project.length <= 80 && typeof id === "string") byProject[project] = text(id, 80);
  }
  return {
    sessionId: text(src.sessionId, 80),
    platform: text(src.platform, 60),
    model: text(src.model, 80),
    model_account: text(src.model_account, 80),
    byProject,
  };
}

/** Prefs after opening session `id` ("" = a new one) in `project`. */
export function withProjectSession(prefs, project, id) {
  const byProject = { ...(prefs?.byProject || {}) };
  if (project) {
    delete byProject[project];   // re-inserted last: the newest stays when capped
    byProject[project] = id || "";
  }
  return { sessionId: id || "", byProject };
}

/**
 * The session the sidebar shows for a fresh list: the one open before
 * while it exists; after a project switch, the one last open in that
 * project; else none (a new session).
 */
export function sessionForList(sessions = [], { selected = "", prefs = null, project = "", switched = false, scope = SCOPE_PROJECT } = {}) {
  const has = (id) => Boolean(id) && sessions.some((session) => session.id === id);
  if (!switched && has(selected)) return selected;
  const key = scope === SCOPE_ALL ? ALL_PROJECTS_BUCKET : project;
  const remembered = prefs?.byProject?.[key] || "";
  if (has(remembered)) return remembered;
  return switched ? NEW_SESSION : sidebarSelection(sessions, selected);
}

function storage() {
  try { return globalThis.localStorage || null; } catch { return null; }
}

export function loadSidebarPrefs(store = storage()) {
  try { return normalizeSidebarPrefs(JSON.parse(store?.getItem(SIDEBAR_STORE_KEY) || "{}")); } catch {
    return normalizeSidebarPrefs({});
  }
}

export function saveSidebarPrefs(patch, store = storage()) {
  const next = normalizeSidebarPrefs({ ...loadSidebarPrefs(store), ...patch });
  try { store?.setItem(SIDEBAR_STORE_KEY, JSON.stringify(next)); } catch { /* storage disabled */ }
  return next;
}

// The run panel (Execute > Launch) and the sidebar share the last provider
// and model, so a new session from either starts like the previous one.
export function rememberSessionChoice({ platform = "", model = "", model_account = "" } = {}, store = storage()) {
  if (!platform) return loadSidebarPrefs(store);
  return saveSidebarPrefs({ platform, model, model_account }, store);
}

/** Provider for a new session: the remembered one if available, else the first available. */
export function pickPreset(presets = [], platform = "") {
  const available = presets.filter((preset) => preset.available);
  return available.find((preset) => preset.id === platform) || available[0] || null;
}

/** Sessions for the switcher: running first, then by last activity; archived ones left out. */
export function recentSessions(sessions = [], limit = RECENT_LIMIT, keep = "") {
  const rank = (session) => (isActive(session) ? 0 : 1);
  const byTime = (a, b) => rank(a) - rank(b)
    || String(b.last_activity_at || b.created_at || "").localeCompare(String(a.last_activity_at || a.created_at || ""));
  const byId = new Map((sessions || []).filter((s) => s && s.status !== "archived").map((s) => [s.id, s]));
  const parentOf = (session) => {
    const pid = session?.parent_id || session?.forked_from || "";
    return pid && byId.has(pid) && pid !== session.id ? pid : "";
  };
  const rootOf = (session) => {
    let cur = session;
    const seen = new Set([cur.id]);
    while (cur) {
      const pid = parentOf(cur);
      if (!pid || seen.has(pid)) break;
      seen.add(pid);
      cur = byId.get(pid);
    }
    return cur;
  };
  // Keep top-level main sessions plus actively running child/fork sessions
  // (placed right beneath their root so running long-horizon children like
  // T-0601 are always directly visible and selectable in the sidebar).
  // Stopped children stay folded out unless currently selected (`keep`).
  const roots = [];
  const activeChildrenByRoot = new Map();
  for (const session of byId.values()) {
    if (!parentOf(session)) {
      roots.push(session);
    } else if (isActive(session)) {
      const root = rootOf(session);
      if (!activeChildrenByRoot.has(root.id)) activeChildrenByRoot.set(root.id, []);
      activeChildrenByRoot.get(root.id).push(session);
    }
  }
  roots.sort((a, b) => {
    const aBusy = isActive(a) || activeChildrenByRoot.has(a.id) ? 0 : 1;
    const bBusy = isActive(b) || activeChildrenByRoot.has(b.id) ? 0 : 1;
    return aBusy - bBusy || byTime(a, b);
  });
  const ordered = [];
  for (const root of roots) {
    ordered.push(root);
    const kids = activeChildrenByRoot.get(root.id);
    if (kids?.length) {
      kids.sort(byTime);
      ordered.push(...kids);
    }
  }
  const out = ordered.slice(0, limit);
  if (keep && !out.some((session) => session.id === keep)) {
    const extra = sessions.find((session) => session?.id === keep);
    if (extra) out.push(extra);
  }
  return out;
}

/** The session to show: the remembered one while it exists, else none (a new session). */
export function sidebarSelection(sessions = [], remembered = "") {
  return remembered && sessions.some((session) => session.id === remembered) ? remembered : NEW_SESSION;
}

/**
 * Nodes the user is looking at, for one-click "add context": the node open in
 * Details or the Editor, then the map selection.  `units` resolves ids to
 * { uid, title, type }.
 */
export function contextCandidates({ detail = null, drawerOpen = false, selectedId = null, units = [],
  editorKey = "", tab = "", graphSelections = [] } = {}) {
  const byId = new Map();
  const byUid = new Map();
  for (const unit of units || []) {
    if (!unit) continue;
    if (unit.id != null) byId.set(String(unit.id), unit);
    if (unit.uid) byUid.set(String(unit.uid), unit);
  }
  const out = [];
  const add = (unit, source) => {
    if (!unit?.uid || unit.archived || out.some((item) => item.uid === unit.uid)) return;
    out.push({ uid: String(unit.uid), title: String(unit.title || ""), type: String(unit.type || ""), source });
  };
  if (detail?.uid && (drawerOpen || String(detail.id) === String(selectedId))) add(detail, "open");
  if (tab === "editor" && String(editorKey || "").startsWith("unit:")) {
    const uid = String(editorKey).slice(5);
    add(byUid.get(uid) || { uid, title: "" }, "open");
  }
  if (selectedId != null) add(byId.get(String(selectedId)) || byUid.get(String(selectedId)), "selected");
  for (const ids of graphSelections || []) {
    for (const id of ids || []) add(byId.get(String(id)) || byUid.get(String(id)), "selected");
  }
  return out.slice(0, MAX_CANDIDATES);
}

/** A context entry for a unit that is not validated yet (a new session). */
export function pendingUnitContext(candidate) {
  return {
    id: `unit:${candidate.uid}`, kind: "unit", uid: candidate.uid,
    label: candidate.title ? `${candidate.uid} · ${candidate.title}` : candidate.uid,
    attachment: { kind: "unit", uid: candidate.uid },
  };
}

/** Long transcripts: only the last `limit` blocks are drawn; `hidden` older ones wait behind "Show earlier". */
export function windowBlocks(blocks = [], limit = BLOCK_WINDOW) {
  const size = Math.max(1, Number(limit) || BLOCK_WINDOW);
  if (blocks.length <= size) return { blocks, hidden: 0 };
  let start = blocks.length - size;
  // Do not start on a bare time separator.
  while (start < blocks.length - 1 && blocks[start]?.kind === "separator") start += 1;
  return { blocks: blocks.slice(start), hidden: start };
}

// Drawing many blocks at once blocks the page: the newest DRAW_CHUNK blocks
// are drawn first, older ones a chunk per frame.
export const DRAW_CHUNK = 30;

/** Blocks to draw now: `drawn` so far grows by DRAW_CHUNK up to `limit`. */
export function drawLimit(drawn, limit, chunk = DRAW_CHUNK) {
  return Math.min(limit, Math.max(chunk, drawn + chunk));
}

/** What the composer's main button does. */
export function composerAction(session, { hasContent = false } = {}) {
  if (!session) return "create";            // a new session may start empty
  if (turnRunning(session)) return hasContent ? "steer" : "stop";
  if (isActive(session)) return hasContent ? "steer" : "none";   // a waiting process takes the message
  return hasContent ? "continue" : "none";
}

/** A new session's title: the first line of the prompt, shortened. */
export function newSessionTitle(prompt = "", max = 60) {
  const line = String(prompt || "").split(/\r?\n/).map((part) => part.trim()).find(Boolean) || "";
  return line.length > max ? `${line.slice(0, max - 1).trimEnd()}…` : line;
}

/**
 * Coalesce repaint requests: at most one paint per frame and per
 * `interval` ms, and none while `visible()` is false (the paint waits until
 * `flush()` after the view is shown again).
 */
export function createPaintScheduler({ paint, visible = () => true, interval = PAINT_INTERVAL_MS,
  now = () => Date.now(), frame = (fn) => setTimeout(fn, 16), delay = (fn, ms) => setTimeout(fn, ms) } = {}) {
  let pending = false;
  let scheduled = false;
  let last = -Infinity;
  const stats = { paints: 0, requests: 0 };

  function run() {
    scheduled = false;
    if (!pending) return;
    if (!visible()) return;          // stays pending until flush()
    const wait = interval - (now() - last);
    if (wait > 0) {
      scheduled = true;
      delay(() => frame(run), wait);
      return;
    }
    pending = false;
    last = now();
    stats.paints += 1;
    paint();
  }

  return {
    request() {
      stats.requests += 1;
      pending = true;
      if (scheduled) return;
      scheduled = true;
      frame(run);
    },
    flush() {
      if (!pending) return;
      if (!scheduled) {
        scheduled = true;
        frame(run);
      }
    },
    pending: () => pending,
    stats,
  };
}

// ------------------------------------------------------------ composer keys
/**
 * What a key press in a session composer does. While a turn runs:
 *   - For live-steer sessions with steerMode="immediate" (default), Enter and
 *     Ctrl/Cmd+Enter both send immediately ("now").
 *   - With steerMode="queue" (or for non-live-steer sessions), Enter queues
 *     ("queue") and Ctrl/Cmd+Enter sends now ("now").
 * When no turn is running, both send ("send"). Shift+Enter is a new line; IME
 * composition is left alone. Returns "newline" | "queue" | "now" | "send" | null.
 */
export function composerKeyAction(event = {}, { running = false, liveSteer = false, steerMode = "immediate", imeState = null, now = null } = {}) {
  const ts = typeof now === "function" ? now() : (typeof performance !== "undefined" && typeof performance.now === "function" ? performance.now() : Date.now());
  const ime = Boolean(event.isComposing || event.keyCode === 229 || event.which === 229 || imeState?.composing || (imeState?.endedAt > 0 && ts - imeState.endedAt < 60));
  if (event.key !== "Enter" || ime) return null;
  if (event.shiftKey) return "newline";
  const mod = Boolean(event.ctrlKey || event.metaKey);
  if (!running) return "send";
  if (mod) return "now";
  return liveSteer && steerMode !== "queue" ? "now" : "queue";
}

/**
 * Composer hint key: "steer" (Enter sends directly into the running turn),
 * "running" (Enter queues, Ctrl+Enter sends now), or "idle".
 */
export function composerHintKey(running, session = null, steerMode = "immediate") {
  if (running && session?.capabilities?.live_steer && steerMode !== "queue") return "session.composer.keys_steer";
  return running ? "session.composer.keys_running" : "session.composer.keys_idle";
}

/** Composer placeholder key for the session workspace composer. */
export function composerPlaceholderKey(mode, session = null, steerMode = "immediate") {
  if (mode?.mode !== "steer") return "tasks.thread.work_with";
  if (turnRunning(session) && session?.capabilities?.live_steer && steerMode === "queue") return "tasks.thread.queue_placeholder";
  return mode.channel === "stdin" ? "tasks.thread.steer_placeholder" : "tasks.thread.queue_placeholder";
}

/** How "send now" reaches a running agent: "inject" into its input, or "interrupt" the turn. */
export function sendNowMode(session) {
  return session?.capabilities?.stream_input || session?.capabilities?.followup || session?.followup ? "inject" : "interrupt";
}

const LIVE = ["starting", "running", "idle", "stopping"];

/**
 * Is a turn running (Enter queues, Ctrl+Enter sends now)?  A long-lived
 * Claude Code session that waits for its next message ("idle") is not.
 */
export function turnRunning(session) {
  if (!session || !LIVE.includes(session.status)) return false;
  return !(session.capabilities?.stream_input && session.status === "idle");
}

/**
 * Between turns with sub-agents or background tasks running (busy), the
 * empty composer's button is "Stop background tasks…": a choice to stop
 * them or end the session.  Enter still sends at once.
 */
export function stopBackgroundMode(session, busy = null, { hasContent = false } = {}) {
  if (hasContent || !session || turnRunning(session) || !LIVE.includes(session.status)) return false;
  return Boolean(busy && (busy.subagents || busy.background));
}

/** Label key of the Stop button: stop the turn, end a waiting session, or stop. */
export function stopLabelKey(session) {
  if (!session?.capabilities?.stream_input) return "tasks.stop";
  return session.status === "idle" ? "session.stop_end" : "session.stop_turn";
}

// ------------------------------------------------------------------ images & files
export const MAX_IMAGE_BYTES = 20 * 1024 * 1024;
export const MAX_IMAGES = 12;
const IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/svg+xml"]);
const IMAGE_EXT = { "image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp", "image/bmp": "bmp", "image/svg+xml": "svg" };
const BLOCKED_FILE_EXTS = new Set([".exe", ".bat", ".cmd", ".com", ".msi", ".scr", ".vbs", ".dll", ".ps1"]);

function safeUploadName(rawName, fallback = "attachment.bin") {
  let name = String(rawName || "").trim().replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^[-.]+|[-.]+$/g, "");
  if (!name) name = fallback;
  return name.slice(0, 80);
}

/** Can this image file be attached?  { ok, reason: "" | "type" | "size" | "count", name } */
export function acceptImage(file = {}, current = 0) {
  const type = String(file.type || "").toLowerCase();
  if (!IMAGE_TYPES.has(type)) return { ok: false, reason: "type" };
  if (current >= MAX_IMAGES) return { ok: false, reason: "count" };
  if (!(Number(file.size) > 0) || Number(file.size) > MAX_IMAGE_BYTES) return { ok: false, reason: "size" };
  let name = safeUploadName(file.name, `pasted.${IMAGE_EXT[type]}`);
  if (!/\.[a-z0-9]+$/i.test(name)) name = `${name}.${IMAGE_EXT[type]}`;
  return { ok: true, reason: "", name: name.slice(0, 80) };
}

/** Can this image or general file be attached to a session turn? */
export function acceptAttachment(file = {}, current = 0) {
  const type = String(file.type || "").toLowerCase();
  const isImage = IMAGE_TYPES.has(type) || /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(String(file.name || ""));
  if (isImage) {
    if (current >= MAX_IMAGES) return { ok: false, reason: "count" };
    if (!(Number(file.size) > 0) || Number(file.size) > MAX_IMAGE_BYTES) return { ok: false, reason: "size" };
    const ext = IMAGE_EXT[type] || (String(file.name || "").split(".").pop() || "png").toLowerCase();
    let name = safeUploadName(file.name, `pasted.${ext}`);
    if (!/\.[a-z0-9]+$/i.test(name)) name = `${name}.${ext}`;
    return { ok: true, reason: "", name: name.slice(0, 80), isImage: true };
  }
  if (current >= MAX_IMAGES) return { ok: false, reason: "count" };
  if (!(Number(file.size) > 0) || Number(file.size) > MAX_IMAGE_BYTES) return { ok: false, reason: "size" };
  const name = safeUploadName(file.name, "attachment.txt");
  const dot = name.lastIndexOf(".");
  const ext = dot >= 0 ? name.slice(dot).toLowerCase() : "";
  if (BLOCKED_FILE_EXTS.has(ext)) return { ok: false, reason: "type" };
  return { ok: true, reason: "", name, isImage: false };
}

/** Context attachments for images and files read as data URLs. */
export function imageContext(images = []) {
  return images.map((item) => ({
    kind: item.isImage === false ? "file_data" : "image_data",
    name: item.name,
    data: item.data,
  }));
}

// ---------------------------------------------------------- sub-agent tabs
export const TABS_STORE_KEY = "ark.session.agentTabs.v1";
export const MAX_AGENT_TABS = 12;

/**
 * Tabs of a session's conversation pane: { [sessionId]: { tabs: [{ id,
 * label, kind }], active } }.  kind "agent": a sub-agent of the session (its
 * Task call id, read-only); kind "session": another ARK session opened next
 * to it (a fork, with its own composer).  active "" is the main conversation.
 */
export function normalizeAgentTabs(raw) {
  const out = {};
  const src = raw && typeof raw === "object" ? raw : {};
  for (const [sessionId, value] of Object.entries(src).slice(-40)) {
    const tabs = (Array.isArray(value?.tabs) ? value.tabs : [])
      .filter((tab) => tab && typeof tab.id === "string" && /^[A-Za-z0-9_.:-]{1,120}$/.test(tab.id))
      .slice(-MAX_AGENT_TABS)
      .map((tab) => ({ id: tab.id, label: String(tab.label || "").slice(0, 80), kind: tab.kind === "session" ? "session" : "agent" }));
    const active = tabs.some((tab) => tab.id === value?.active) ? value.active : "";
    if (tabs.length) out[sessionId] = { tabs, active };
  }
  return out;
}

export function openAgentTab(store, sessionId, tab) {
  const next = normalizeAgentTabs(store);
  const entry = next[sessionId] || { tabs: [], active: "" };
  if (!entry.tabs.some((item) => item.id === tab.id)) {
    entry.tabs = [...entry.tabs, { id: tab.id, label: String(tab.label || "").slice(0, 80), kind: tab.kind === "session" ? "session" : "agent" }].slice(-MAX_AGENT_TABS);
  }
  entry.active = tab.id;
  next[sessionId] = entry;
  return next;
}

export function closeAgentTab(store, sessionId, tabId) {
  const next = normalizeAgentTabs(store);
  const entry = next[sessionId];
  if (!entry) return next;
  const index = entry.tabs.findIndex((tab) => tab.id === tabId);
  entry.tabs = entry.tabs.filter((tab) => tab.id !== tabId);
  if (entry.active === tabId) entry.active = entry.tabs[Math.min(index, entry.tabs.length - 1)]?.id || "";
  if (!entry.tabs.length) delete next[sessionId];
  return next;
}

export function activateAgentTab(store, sessionId, tabId) {
  const next = normalizeAgentTabs(store);
  const entry = next[sessionId];
  if (entry) entry.active = entry.tabs.some((tab) => tab.id === tabId) ? tabId : "";
  return next;
}

export function loadAgentTabs(store = storage()) {
  try { return normalizeAgentTabs(JSON.parse(store?.getItem(TABS_STORE_KEY) || "{}")); } catch { return {}; }
}

export function saveAgentTabs(value, store = storage()) {
  try { store?.setItem(TABS_STORE_KEY, JSON.stringify(normalizeAgentTabs(value))); } catch { /* storage disabled */ }
}

// ------------------------------------------------------------------ layout
/** On Execute › Runs (wide window) the Sessions view shows the session list. */
export function onRunsPage(state = {}) {
  return state.tab === "tasks" && state.taskView === "sessions";
}

/** What the Sessions view shows: "list" on Execute › Runs (wide window), else "conversation". */
export function sessionViewMode(state = {}, { shell = true } = {}) {
  return shell && onRunsPage(state) ? "list" : "conversation";
}

/** Session properties apply on Execute › Runs only (the node inspector elsewhere). */
export function sessionPropsApplies(state = {}) {
  return onRunsPage(state);
}

// --------------------------------------------------------- session contexts
/**
 * The stored-contexts section under the session list: rows not already in
 * the list (external uploads, copies, sessions no longer listed), their
 * count, and the stored total (ARK transcripts and uploads).
 */
export function contextSection(items = [], listedIds = []) {
  const listed = new Set(listedIds);
  const rows = items.filter((item) => item.source === "external" || !listed.has(item.id));
  const total = items.reduce((sum, item) => sum + (Number(item.bytes) || 0), 0);
  const sizes = {};
  for (const item of items) if (listed.has(item.id)) sizes[item.id] = Number(item.bytes) || 0;
  const listedItems = items.filter((item) => item.source !== "external" && listed.has(item.id));
  return { rows, count: rows.length, total, sizes, listed: listedItems };
}

// ------------------------------------------------------- collapsible blocks
export const BLOCKS_STORE_KEY = "ark.sessionList.blocks.v1";
export const BLOCK_DEFAULTS = { list: true, groups: false, contexts: true };

export function loadBlocks(store = storage()) {
  try {
    const raw = JSON.parse(store?.getItem(BLOCKS_STORE_KEY) || "{}");
    const out = { ...BLOCK_DEFAULTS };
    for (const key of Object.keys(BLOCK_DEFAULTS)) if (typeof raw[key] === "boolean") out[key] = raw[key];
    return out;
  } catch { return { ...BLOCK_DEFAULTS }; }
}

export function toggleBlock(key, store = storage()) {
  const next = { ...loadBlocks(store), [key]: !loadBlocks(store)[key] };
  try { store?.setItem(BLOCKS_STORE_KEY, JSON.stringify(next)); } catch { /* storage disabled */ }
  return next;
}

/** The open tab of a session: { kind: "main" | "agent" | "session", id }. */
export function activeTabOf(store, sessionId) {
  const entry = normalizeAgentTabs(store)[sessionId];
  const tab = entry?.tabs.find((item) => item.id === entry.active);
  return tab ? { kind: tab.kind, id: tab.id } : { kind: "main", id: "" };
}

// ------------------------------------------------- tab groups (forks)
/**
 * A fork opens as a tab of the session it came from.  The strip belongs to
 * the group's root: the session itself, or for a fork the session it was
 * forked from when that one has the fork as a tab.
 */
export function tabRoot(store, sessionId) {
  const tabs = normalizeAgentTabs(store);
  for (const [root, entry] of Object.entries(tabs)) {
    if (root !== sessionId && entry.tabs.some((tab) => tab.kind === "session" && tab.id === sessionId)) return root;
  }
  return sessionId;
}

/** Open (or focus) a fork tab in `root`'s strip. */
export function openForkTab(store, root, fork) {
  return openAgentTab(store, root, { id: fork.id, label: fork.label, kind: "session" });
}

// ------------------------------------------------- remote-PC worker list
/**
 * The composer's remote-PC list (GET /api/workers).  Painting asks for it
 * with `ensure()`, which reads at most once per sidebar whether the read
 * answers or fails; `refresh()` is an explicit read (open the drawer,
 * Refresh).  `onSettled` runs after every read and may repaint.
 *
 * A failed read must still count as a read: a paired phone is refused
 * /api/workers before any request goes out, so a paint that started the read
 * again from `onSettled` would loop in microtasks and freeze the page.
 */
export function createWorkerListLoader({ load, onError = () => {}, onSettled = () => {} }) {
  let loading = false;
  let tried = false;
  async function read(options = {}) {
    if (loading) return;
    loading = true;
    tried = true;
    try {
      await load();
    } catch (error) {
      onError(error, options);
    } finally {
      loading = false;
      onSettled();
    }
  }
  return {
    get loading() { return loading; },
    get tried() { return tried; },
    ensure() { return tried || loading ? Promise.resolve() : read(); },
    refresh: read,
  };
}

// ----------------------------------------- all-projects scope & cross-project
export function normalizeSidebarScope(raw) {
  const value = String(raw || "").trim().toLowerCase();
  if (value === SCOPE_ALL) return SCOPE_ALL;
  if (value === SCOPE_PROJECT) return SCOPE_PROJECT;
  return "";
}

export function routeScopeBucket(tab = "") {
  return String(tab || "").trim().toLowerCase() === "myboard" ? "myboard" : "project";
}

export function defaultSidebarScope(tab = "") {
  return routeScopeBucket(tab) === "myboard" ? SCOPE_ALL : SCOPE_PROJECT;
}

export function loadSidebarScopeStore(store = storage()) {
  try {
    const raw = store?.getItem(SESSION_SIDEBAR_SCOPE_KEY);
    if (!raw) return {};
    const direct = normalizeSidebarScope(raw);
    if (direct) return { myboard: direct, project: direct };
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return {};
    const out = {};
    const mb = normalizeSidebarScope(parsed.myboard);
    const prj = normalizeSidebarScope(parsed.project);
    if (mb) out.myboard = mb;
    if (prj) out.project = prj;
    return out;
  } catch {
    return {};
  }
}

export function resolveSidebarScope({ tab = "", store = storage(), stored = null } = {}) {
  const bucket = routeScopeBucket(tab);
  const direct = typeof stored === "string" ? normalizeSidebarScope(stored) : "";
  if (direct) return direct;
  const map = stored && typeof stored === "object" ? stored : loadSidebarScopeStore(store);
  return normalizeSidebarScope(map?.[bucket]) || defaultSidebarScope(tab);
}

export function saveSidebarScope(scope, { tab = "", store = storage() } = {}) {
  const clean = normalizeSidebarScope(scope);
  if (!clean) return resolveSidebarScope({ tab, store });
  const bucket = routeScopeBucket(tab);
  const next = { ...loadSidebarScopeStore(store), [bucket]: clean };
  try { store?.setItem(SESSION_SIDEBAR_SCOPE_KEY, JSON.stringify(next)); } catch { /* storage disabled */ }
  return clean;
}

export function sessionProjectId(session) {
  return String(session?.project_id || session?.project?.id || "").trim();
}

export function sessionProjectName(session, projectMap = null) {
  const direct = String(session?.project_name || session?.project?.name || "").trim();
  if (direct) return direct;
  const pid = sessionProjectId(session);
  if (!pid) return "";
  if (projectMap instanceof Map) {
    const found = projectMap.get(pid);
    if (typeof found === "string" && found.trim()) return found.trim();
    if (found && typeof found === "object" && found.name) return String(found.name).trim();
  } else if (projectMap && typeof projectMap === "object") {
    const found = projectMap[pid];
    if (typeof found === "string" && found.trim()) return found.trim();
    if (found && typeof found === "object" && found.name) return String(found.name).trim();
  }
  return pid;
}

export function isCrossProjectSession(session, currentProjectId = "") {
  const pid = sessionProjectId(session);
  const cur = String(currentProjectId || "").trim();
  return Boolean(pid && cur && pid !== cur);
}

export function filterSessionsByProject(sessions = [], projectFilter = "") {
  const pid = String(projectFilter || "").trim();
  if (!pid) return Array.isArray(sessions) ? sessions : [];
  return (sessions || []).filter((s) => sessionProjectId(s) === pid);
}

export function sessionProjectOptions(sessions = [], projects = []) {
  const byId = new Map();
  const nameMap = new Map();
  for (const p of projects || []) {
    if (p?.id) nameMap.set(String(p.id), String(p.name || p.id));
  }
  for (const s of sessions || []) {
    if (!s || s.status === "archived") continue;
    const pid = sessionProjectId(s);
    if (!pid) continue;
    const existing = byId.get(pid);
    const active = isActive(s) ? 1 : 0;
    if (existing) {
      existing.count += 1;
      existing.active += active;
    } else {
      byId.set(pid, {
        id: pid,
        name: sessionProjectName(s, nameMap) || pid,
        count: 1,
        active,
      });
    }
  }
  return [...byId.values()].sort((a, b) => (b.active - a.active) || (b.count - a.count) || a.name.localeCompare(b.name));
}

export function formatSessionOptionLabel(session, title, { scope = SCOPE_PROJECT, activeMark = "", projectMap = null } = {}) {
  const childMark = session?.parent_id || session?.forked_from ? "↳ " : "";
  const base = `${childMark}${activeMark}${title}`;
  if (scope !== SCOPE_ALL) return base;
  const pname = sessionProjectName(session, projectMap);
  return pname ? `${childMark}${activeMark}[${pname}] ${title}` : base;
}

export function launchableProjects(projects = []) {
  return (projects || []).filter((p) => p && p.id && !p.archived && !p.demo && p.id !== "demo" && p.permission !== "read");
}

export function resolveTargetProjectId({
  scope = SCOPE_PROJECT,
  selectedProjectId = "",
  currentSession = null,
  tabProjectId = "",
  projects = [],
} = {}) {
  const curTab = String(tabProjectId || "").trim();
  if (scope !== SCOPE_ALL) return curTab;
  const list = launchableProjects(projects);
  const valid = (pid) => {
    const id = String(pid || "").trim();
    if (!id) return "";
    if (!list.length) return id;
    return list.some((p) => p.id === id) ? id : "";
  };
  return valid(selectedProjectId)
    || valid(sessionProjectId(currentSession))
    || valid(curTab)
    || (list[0]?.id || curTab);
}
