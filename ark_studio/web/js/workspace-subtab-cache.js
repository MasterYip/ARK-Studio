// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Remembers the last visited sub-tab for each primary workspace tab
// ("research", "execute", "output") in localStorage so clicking a primary
// workspace tab returns to where the person left off instead of resetting
// to the default first sub-tab.

const STORAGE_KEY = "ark.workspaceSubtabs.v1";
const MAP_VIEW_KEY = "ark.mapView.v1";
const VALID_EXECUTE = new Set(["board", "sessions", "gpu", "resources"]);
const VALID_OUTPUT = new Set(["assets", "distribution"]);
const VALID_MAP_VIEWS = new Set(["roadmap", "graph", "gantt"]);

function defaultStorage() {
  try {
    return typeof localStorage !== "undefined" ? localStorage : null;
  } catch {
    return null;
  }
}

export function loadWorkspaceSubtabs(storage = defaultStorage()) {
  if (!storage) return {};
  try {
    const parsed = JSON.parse(storage.getItem(STORAGE_KEY) || "{}");
    return parsed && typeof parsed === "object" ? parsed : {};
  } catch {
    return {};
  }
}

function saveWorkspaceSubtabs(map, storage = defaultStorage()) {
  if (!storage) return;
  try {
    storage.setItem(STORAGE_KEY, JSON.stringify(map));
  } catch { /* storage unavailable */ }
}

export function rememberWorkspaceSubtab(workspace, detail, storage = defaultStorage()) {
  if (!workspace || !detail) return;
  const clean = String(detail).trim();
  if (!clean) return;
  if (workspace === "execute" && !VALID_EXECUTE.has(clean)) return;
  if (workspace === "output" && !VALID_OUTPUT.has(clean)) return;
  if (workspace !== "research" && workspace !== "execute" && workspace !== "output") return;
  const map = loadWorkspaceSubtabs(storage);
  if (map[workspace] === clean) return;
  map[workspace] = clean;
  saveWorkspaceSubtabs(map, storage);
}

/** Records the current route's sub-tab for its primary workspace. */
export function rememberRouteSubtab(state, storage = defaultStorage()) {
  if (!state) return;
  const tab = state.tab || "";
  if (tab === "ideas") rememberWorkspaceSubtab("research", "idea", storage);
  else if (tab === "plan") rememberWorkspaceSubtab("research", state.sub || "topic", storage);
  else if (tab === "review") rememberWorkspaceSubtab("research", state.reviewView === "history" ? "review/history" : "review", storage);
  else if (tab === "tasks") rememberWorkspaceSubtab("execute", state.taskView || "sessions", storage);
  else if (tab === "production") rememberWorkspaceSubtab("output", "assets", storage);
  else if (tab === "distribution") rememberWorkspaceSubtab("output", "distribution", storage);
}

/** Returns the remembered sub-tab detail for `workspace`, or null if none. */
export function savedWorkspaceSubtab(workspace, { simpleMode = false } = {}, storage = defaultStorage()) {
  if (workspace === "execute" && simpleMode) return "sessions";
  const map = loadWorkspaceSubtabs(storage);
  const saved = map[workspace];
  if (typeof saved !== "string" || !saved.trim()) return null;
  if (workspace === "execute" && !VALID_EXECUTE.has(saved)) return null;
  if (workspace === "output" && !VALID_OUTPUT.has(saved)) return null;
  return saved;
}

function loadMapViews(storage = defaultStorage()) {
  if (!storage) return {};
  try {
    const parsed = JSON.parse(storage.getItem(MAP_VIEW_KEY) || "{}");
    return parsed && typeof parsed === "object" ? parsed : {};
  } catch {
    return {};
  }
}

/** Remembers the user's preferred Map view ("roadmap" | "graph" | "gantt") per project. */
export function rememberMapView(projectId, view, storage = defaultStorage()) {
  const clean = String(view || "").trim();
  if (!VALID_MAP_VIEWS.has(clean) || !storage) return;
  const key = String(projectId || "__default__");
  const map = loadMapViews(storage);
  if (map[key] === clean) return;
  map[key] = clean;
  try {
    storage.setItem(MAP_VIEW_KEY, JSON.stringify(map));
  } catch { /* storage unavailable */ }
}

/** Recalls the persisted Map view for `projectId`, defaulting to "roadmap". */
export function recallMapView(projectId, storage = defaultStorage()) {
  const key = String(projectId || "__default__");
  const saved = loadMapViews(storage)[key];
  return VALID_MAP_VIEWS.has(saved) ? saved : "roadmap";
}
