// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The app's shared session streams (session-stream-model.js wired to api.js)
// and the session actions both the Sessions page and the Sessions sidebar
// view use: attach context, send a message, stop, start a new session.
//
// `sessionStream` is always scoped to the tab's current project (Execute › Runs
// depends on it staying strictly single-project).
// `allSessionStream` fetches `GET /api/agent-sessions?scope=all` across all
// readable non-archived projects and routes cross-project session operations
// with `X-ARK-Project: <session.project_id>` via `projectApi`.

import { api, projectApi, tabProjectId } from "./api.js";
import { t } from "./i18n.js";
import { createSessionStream, splitTranscriptKey } from "./session-stream-model.js";
import { sessionProjectId } from "./session-sidebar-model.js";

// Remember which project owns each session ID seen in all-projects listings or actions.
const sessionProjects = new Map();

export function rememberSessionProject(sessionOrId, projectId = "") {
  if (sessionOrId && typeof sessionOrId === "object") {
    const id = String(sessionOrId.id || "").trim();
    const pid = String(projectId || sessionProjectId(sessionOrId) || "").trim();
    if (id && pid) sessionProjects.set(id, pid);
    return pid;
  }
  const id = String(sessionOrId || "").trim();
  const pid = String(projectId || "").trim();
  if (id && pid) sessionProjects.set(id, pid);
  return pid;
}

export function resolveSessionProject(sessionOrId, explicitProject = "") {
  const direct = String(explicitProject || "").trim();
  if (direct) return direct;
  if (sessionOrId && typeof sessionOrId === "object") {
    const fromObj = sessionProjectId(sessionOrId);
    if (fromObj) return fromObj;
    const id = String(sessionOrId.id || "").trim();
    if (id && sessionProjects.has(id)) return sessionProjects.get(id);
    return "";
  }
  const id = String(sessionOrId || "").trim();
  return (id && sessionProjects.get(id)) || "";
}

export function sessionApiFor(project = "") {
  const pid = String(project || "").trim();
  return pid && pid !== tabProjectId() ? projectApi(pid) : api;
}

export const sessionStream = createSessionStream({
  // The list names the project it was read for (a switch may be on its way).
  listSessions: () => {
    const project = tabProjectId();
    return api.agentSessions({ fresh: true }).then((data) => {
      if (data?.sessions && project) {
        for (const s of data.sessions) rememberSessionProject(s, project);
      }
      return data && project ? { ...data, project } : data;
    });
  },
  fetchTranscript: (key, { tail, known } = {}) => {
    const { id, agent } = splitTranscriptKey(key);
    return api.sessionTranscript(id, { fresh: true, query: { tail, known, agent } });
  },
});

export const allSessionStream = createSessionStream({
  listSessions: () => api.agentSessions({ fresh: true, query: { scope: "all" } }).then((data) => {
    if (data?.sessions) {
      for (const s of data.sessions) rememberSessionProject(s);
    }
    return data ? { ...data, scope: "all", project: "" } : data;
  }),
  fetchTranscript: (key, { tail, known } = {}) => {
    const { id, agent } = splitTranscriptKey(key);
    const pid = resolveSessionProject(id);
    return sessionApiFor(pid).sessionTranscript(id, { fresh: true, query: { tail, known, agent } });
  },
});

function patchStreams(session, project = "") {
  if (!session?.id) return;
  const pid = rememberSessionProject(session, project);
  if (!pid || pid === tabProjectId()) sessionStream.patchSession(session);
  allSessionStream.patchSession(pid && !session.project_id ? { ...session, project_id: pid } : session);
}

function refreshStreams(project = "") {
  const pid = String(project || "").trim();
  if (!pid || pid === tabProjectId()) sessionStream.refreshSessions().catch(() => {});
  if (allSessionStream.latestSessions()) allSessionStream.refreshSessions().catch(() => {});
}

export function contextItems(sessionId) {
  return sessionStream.contexts.get(sessionId) || [];
}

export function contextPayload(sessionId) {
  return contextItems(sessionId).map((item) => ({ ...item.attachment }));
}

// Validate `attachment` against the session and add it to the context of the
// next message (replacing an entry with the same kind and label).
export async function attachSessionContext(sessionId, attachment, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).sessionValidateContext(sessionId, [attachment]);
  const item = data.items?.[0];
  if (!item) throw new Error(t("session.context.rejected"));
  const list = contextItems(sessionId).filter((entry) => entry.label !== item.label || entry.kind !== item.kind);
  list.push({ ...item, attachment });
  sessionStream.contexts.set(sessionId, list);
  return item;
}

export function removeSessionContext(sessionId, itemId) {
  const list = contextItems(sessionId).filter((entry) => entry.id !== itemId);
  if (list.length) sessionStream.contexts.set(sessionId, list);
  else sessionStream.contexts.delete(sessionId);
}

export function clearSessionContext(sessionId) {
  sessionStream.contexts.delete(sessionId);
}

// Send `text` (and the attached context) to a session: a steer while it runs,
// otherwise the next turn with `choices` ({ platform, model_account, model,
// effort, access_mode }).  When a long-lived session waits between turns and
// the user changed next-turn settings (`nextTurnOverride`), route to continue
// so the backend recycles the parked process with the new settings.
export async function sendSessionMessage(session, text, { mode, context = [], choices = {}, now = false, queue = false, nextTurnOverride = false, project = "" } = {}) {
  const pid = resolveSessionProject(session, project);
  const client = sessionApiFor(pid);
  const useContinue = mode !== "steer" || nextTurnOverride;
  if (!useContinue) {
    const data = await client.sessionSteer(session.id, text, context, { now, queue });
    if (data.session) patchStreams(data.session, pid);
    if (data.mode) refreshStreams(pid);
    return { session: data.session || null, steer: data.steer || null, mode: data.mode || "" };
  }
  const opts = {
    context,
    platform: choices.platform ?? session.platform,
    model: choices.model ?? session.model ?? "",
    effort: choices.effort ?? session.effort ?? "",
    access_mode: choices.access_mode ?? session.access_mode ?? "read_only",
  };
  if (choices.project_manage !== undefined) {
    opts.project_manage = opts.access_mode === "full_access" && Boolean(choices.project_manage);
  }
  if (choices.model_account !== undefined) {
    opts.model_account = choices.model_account;
  }
  if (choices.worker_explicit) {
    opts.worker_id = String(choices.worker_id || "").trim();
  }
  const data = await client.continueSession(session.id, text, opts);
  if (data.session) patchStreams(data.session, pid);
  return { session: data.session || null, steer: null };
}

export async function stopAgentSession(sessionId, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).stopSession(sessionId);
  patchStreams(data?.session?.id ? data.session : { id: sessionId, status: "stopping" }, pid);
  setTimeout(() => refreshStreams(pid), 350);
  return data;
}

export async function startAgentSession(body, { project = "" } = {}) {
  const pid = String(project || "").trim();
  const data = await sessionApiFor(pid).createSession(body);
  if (data.session) patchStreams(data.session, pid);
  refreshStreams(pid);
  return data.session;
}

// Send a queued message now (inject it, or stop the turn and start the next
// with it); the other queued messages stay queued.
export async function sendQueuedNow(sessionId, steerId, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).sessionSteerNow(sessionId, steerId);
  if (data.session) patchStreams(data.session, pid);
  refreshStreams(pid);
  return data;
}

export async function removeQueuedSteer(sessionId, steerId, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).sessionRemoveSteer(sessionId, steerId);
  if (data.session) patchStreams(data.session, pid);
  return data;
}

// A tool item with its whole kept output (a page holds a preview); `agent`:
// the item is in that sub-agent's transcript (its tab).
export async function fullToolItem(sessionId, itemId, agent = "", { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).sessionTranscript(sessionId, { fresh: true, query: agent ? { item: itemId, agent } : { item: itemId } });
  return data.item || null;
}

// One image of a tool result, as a data URL (fetched when its row opens).
export async function toolImage(sessionId, itemId, n, agent = "", { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const query = { item: itemId, image: n };
  if (agent) query.agent = agent;
  const data = await sessionApiFor(pid).sessionTranscript(sessionId, { fresh: true, query });
  return data.image || "";
}

// Rename a session (an empty title returns to the default); both views see it.
export async function renameAgentSession(sessionId, title, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).renameSession(sessionId, title);
  if (data.session) patchStreams(data.session, pid);
  return data.session;
}

// 关闭 / End: stop the process; ARK leaves the session alone afterwards.
export async function closeAgentSession(sessionId, { project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const data = await sessionApiFor(pid).closeSession(sessionId);
  if (data.session) patchStreams(data.session, pid);
  refreshStreams(pid);
  return data.session;
}

// 删除 / Delete: off the list; the transcript stays in the sessions folder
// unless `withFiles`.
export async function deleteAgentSession(sessionId, { withFiles = false, project = "" } = {}) {
  const pid = resolveSessionProject(sessionId, project);
  const client = sessionApiFor(pid);
  const data = withFiles ? await client.deleteSessionEnded(sessionId) : await client.archiveSessionEnded(sessionId);
  const waits = [];
  if (!pid || pid === tabProjectId()) waits.push(sessionStream.refreshSessions().catch(() => {}));
  if (allSessionStream.latestSessions()) waits.push(allSessionStream.refreshSessions().catch(() => {}));
  await Promise.all(waits);
  return data;
}

export const sessionImages = new Map();   // session id ("" = new session) -> [{ id, name, size, data, url }]
