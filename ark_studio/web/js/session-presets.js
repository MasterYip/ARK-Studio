// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Session providers (GET /api/agent-sessions/presets) shared by the session
// composer (session-workspace.js) and the Sessions sidebar: one copy per
// project in S, replaced when the cached reply is revalidated and dropped
// when the project changes, so both list what the launch dialog lists.
import { api } from "./api.js";
import { t } from "./i18n.js";
import { presetsForProject, composerProviders } from "./launch-dialog-model.js";

export const PRESETS_ROUTE = "/api/agent-sessions/presets";
/** Fired on window when the providers of the shown project changed. */
export const SESSION_PRESETS_CHANGED = "ark:session-presets";

let watching = null;
let forceFreshPresets = false;

function projectOf(S) {
  return String(S?.project?.id || "");
}

function announce(project) {
  try { window.dispatchEvent(new CustomEvent(SESSION_PRESETS_CHANGED, { detail: { project } })); } catch { /* no DOM */ }
}

function store(S, project, data) {
  const presets = (data && data.presets) || [];
  S.sessionPresetsCache = { project, presets };
  S.sessionPresets = presets;
  S.sessionLaunch = (data && data.launch) || null;
  announce(project);
}

function watch(S) {
  if (watching || typeof window === "undefined") return;
  watching = S;
  // A cached reply shown first and revalidated afterwards (api.js cachedGet).
  window.addEventListener("ark:cache-updated", (event) => {
    const detail = event.detail || {};
    if (detail.route !== PRESETS_ROUTE || !detail.data) return;
    const project = projectOf(watching);
    if (detail.project && project && detail.project !== project) return;
    store(watching, project, detail.data);
  });
  const invalidate = (fresh = false) => {
    watching.sessionPresetsCache = null;
    watching.sessionPresets = null;
    watching.sessionLaunch = null;
    if (fresh) forceFreshPresets = true;
    announce(projectOf(watching));
  };
  window.addEventListener("ark:project-switched", () => invalidate(false));
  window.addEventListener("ark:model-accounts-changed", () => invalidate(true));
}

/** The providers already read for the shown project, or null. */
export function cachedSessionPresets(S) {
  watch(S);
  return presetsForProject(S.sessionPresetsCache, projectOf(S));
}

/**
 * Read the providers of the shown project.  ``refresh`` re-probes the
 * provider CLIs first and skips the client cache.  Null when the project
 * changed while the request ran (the caller reloads on the change event).
 */
export async function loadSessionPresets(S, { refresh = false } = {}) {
  watch(S);
  const project = projectOf(S);
  let probeError = null;
  if (refresh) {
    try { await api.refreshProviders(); } catch (err) { probeError = err; }
  }
  const fresh = refresh || forceFreshPresets;
  forceFreshPresets = false;
  const data = await api.sessionPresets(fresh ? { fresh: true } : {});
  if (projectOf(S) !== project) return null;
  store(S, project, data);
  if (probeError && !(data.presets || []).length) throw probeError;
  return data;
}

/** Call ``onChange`` whenever the shown project's providers change; returns the unsubscribe. */
export function onSessionPresetsChanged(S, onChange) {
  watch(S);
  const handler = (event) => {
    if ((event.detail?.project || "") !== projectOf(S)) return;
    onChange();
  };
  window.addEventListener(SESSION_PRESETS_CHANGED, handler);
  return () => window.removeEventListener(SESSION_PRESETS_CHANGED, handler);
}

/** Provider name as the launch dialog shows it. */
export function presetLabel(preset) {
  const id = preset?.id || "";
  const key = `tasks.platform.${id}`;
  const translated = t(key);
  return translated === key ? (preset?.label || preset?.platform_label || id) : translated;
}

/** The launch dialog's line naming providers switched off in settings ("" when none). */
export function switchedOffNote(presets = []) {
  const { off, offByProject } = composerProviders(presets);
  if (!off.length) return "";
  return t(offByProject ? "tasks.launcher.disabled_project" : "tasks.launcher.disabled_providers",
    { names: off.map(presetLabel).join(t("tasks.launcher.list_sep")) });
}
