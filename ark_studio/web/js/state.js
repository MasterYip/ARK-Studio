// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { getLang, setLang } from "./i18n.js";
import { createFilterStore, normalizeAssigneeValues } from "./filter-store.js";
import { applyAppearance, readThemePref, resolveTheme } from "./appearance.js";

const queryTheme = new URLSearchParams(location.search).get("theme");
const theme = queryTheme ? (queryTheme === "dark" ? "dark" : "light")
  : resolveTheme(readThemePref(globalThis.localStorage));
export const FILTER_MODEL_VERSION = 3;

document.documentElement.dataset.theme = theme;
applyAppearance();
document.documentElement.lang = getLang() === "zh" ? "zh-CN" : "en";
document.documentElement.dataset.lang = getLang();

// The "recent" time filter's choices (days); 14 matches Home's 14-day chart.
export const RECENT_DAYS = [1, 3, 7, 14, 30];

/** Time filter modes of the rail (components.js timeFilterControl). */
export const TIME_MODES = ["all", "timeline", "recent", "overdue", "activity"];
// Same values as graph-activity-model.js ACTIVITY_FILTER (state.js stays
// free of that import for the filter tests' module fixture).
const ACTIVITY_MIN_INITIAL = 0.3;

export const S = {
  booted: false,
  loading: false,
  error: "",
  project: null,
  projects: [],
  vocab: null,
  stats: null,
  activity: [],
  nextActions: [],
  needsYou: [],
  needsAssigned: [], // GET /api/needs/assigned (needs-ui.js refreshAssigned)
  needsReplies: [], // GET /api/needs/replies (needs-ui.js refreshReplies)
  dueTasks: [],
  sort: "updated",
  updatedAt: null,
  tab: "overview",
  workspace: "home",
  sub: "story",
  pluginTab: { pluginId: "", tabId: "" },
  view: "list",
  taskView: "sessions",
  reviewView: "waiting", // Research › Review: "waiting" | "history"
  taskSessions: [],
  sessionGroups: [],
  sessionsLoaded: false,
  selectedSessionId: null,
  sessionQuery: "",
  sessionFilter: "all",
  sessionGroupBy: "status",
  sessionRailTab: "overview",
  sessionThreadMode: "thread",
  filters: emptyFilters(),
  filterTab: "ark",
  infoHubFilters: { q: "", kinds: ["topic"], tags: [], status: "", days: 3, mine: false, roots: false, context: false, connected: false, order: "activity" },
  infoHubPath: localStorage.getItem("ark.infoHubPath") || "",
  infoHubData: null,
  infoHubGraphVisible: localStorage.getItem("ark.infoHubGraph") === "1",
  infoHubMaxDays: 365,
  units: [],
  total: 0,
  facets: { types: {}, statuses: {}, importance: {}, namespaces: {} },
  graph: { nodes: [], edges: [] },
  graphIndex: null,
  graphLimit: (() => {
    const raw = Number(new URLSearchParams(location.search).get("graphLimit"));
    return Number.isFinite(raw) && raw > 0 ? Math.min(Math.floor(raw), 100000) : 0;
  })(),
  graphBase: null,
  graphBaseKey: "",
  unitsBase: null,
  unitsBaseKey: "",
  timeline: [],
  selectedId: null,
  detail: null,
  drawerOpen: false,
  drawerAnchor: null,
  filtersVisible: localStorage.getItem("ark.filtersVisible") === "1",
  inspectorPane: localStorage.getItem("ark.inspectorPane") === "1",
  sessionDock: localStorage.getItem("ark.sessionDock") === "1",
  railWidth: Number(localStorage.getItem("ark.railWidth")) || 288,
  inspectorWidth: Number(localStorage.getItem("ark.inspectorWidth")) || 430,
  sessionHeight: Number(localStorage.getItem("ark.sessionHeight")) || 260,
  inspectorPinned: false,
  assistantOpen: false,
  railOpen: false,
  paletteOpen: false,
  stale: true,
  theme,
  lang: getLang(),
  ganttGroup: "type",
  ganttZoom: 1,
  mapScope: "",
  lastRoute: "",
};

export function emptyFilters() {
  return {
    v: FILTER_MODEL_VERSION,
    q: "",
    types: [],
    typesNone: false,
    tags: [],
    tagsUnset: [],
    statuses: [],
    statusesNone: false,
    importanceLevels: [],
    importanceNone: false,
    time: "",
    timeMode: "all",
    recentDays: 7,
    from: "",
    to: "",
    minLinks: 0,
    // Time > Activity: hide nodes whose activity score (0..1) is below this.
    activityMin: ACTIVITY_MIN_INITIAL,
    roots: false,
    context: false,
    assignees: [],
  };
}

/**
 * Normalize a filter object from an older tab/session or an API-shaped payload.
 * The v1 model had no tagMode; it inherited SQL's AND semantics.  New UI filters
 * default to "any", while the backend keeps "all" as the legacy default.
 */
export function normalizeFilters(raw = {}) {
  const out = emptyFilters();
  if (!raw || typeof raw !== "object") return out;
  out.q = String(raw.q || "").trim();
  out.types = Array.isArray(raw.types) ? [...new Set(raw.types.map(String).filter(Boolean))] : [];
  out.typesNone = Boolean(raw.typesNone ?? raw.types_none);
  out.tags = Array.isArray(raw.tags) ? [...new Set(raw.tags.map(String).filter(Boolean))] : [];
  out.tagsUnset = Array.isArray(raw.tagsUnset ?? raw.tags_unset)
    ? [...new Set((raw.tagsUnset ?? raw.tags_unset).map(String).filter(Boolean))]
    : [];
  const legacyStatus = raw.status ? [String(raw.status)] : [];
  out.statuses = Array.isArray(raw.statuses) ? [...new Set(raw.statuses.map(String).filter(Boolean))] : legacyStatus;
  out.statusesNone = Boolean(raw.statusesNone ?? raw.statuses_none);
  const legacyImportance = raw.importance && typeof raw.importance === "string" ? [raw.importance] : [];
  out.importanceLevels = Array.isArray(raw.importanceLevels)
    ? [...new Set(raw.importanceLevels.map(String).filter(Boolean))]
    : Array.isArray(raw.importance)
      ? [...new Set(raw.importance.map(String).filter(Boolean))]
      : legacyImportance;
  out.importanceNone = Boolean(raw.importanceNone ?? raw.importance_none);
  out.time = ["week", "month", "dates"].includes(raw.time) ? raw.time : "";
  const dateTime = (value) => {
    const text = String(value || "").trim();
    return /^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?$/.test(text)
      && !Number.isNaN(Date.parse(text)) ? text : "";
  };
  out.from = dateTime(raw.from);
  out.to = dateTime(raw.to);
  const timeMode = String(raw.timeMode ?? raw.time_mode ?? "").toLowerCase();
  out.timeMode = TIME_MODES.includes(timeMode)
    ? timeMode
    : (out.from || out.to ? "timeline" : "all");
  const recentDays = Number(raw.recentDays ?? raw.recent_days ?? 7);
  out.recentDays = RECENT_DAYS.includes(recentDays) ? recentDays : 7;
  out.minLinks = minLinksValue(raw.minLinks ?? raw.min_links);
  const activityMin = raw.activityMin ?? raw.activity_min;
  out.activityMin = activityMin === undefined || activityMin === null || activityMin === ""
    ? ACTIVITY_MIN_INITIAL : activityMinValue(activityMin);
  out.roots = Boolean(raw.roots ?? raw.top_level ?? raw.topLevel);
  out.context = Boolean(raw.context ?? raw.linked_context ?? raw.linkedContext);
  out.assignees = normalizeAssigneeValues(raw.assignees ?? raw.assignee);
  return out;
}

/** Activity threshold: 0..1 in 0.05 steps, 0 = off. */
export function activityMinValue(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? Math.round(Math.min(1, n) * 20) / 20 : 0;
}

/** True when Time > Activity hides something (applied in the browser). */
export function activityFilterOn(filters) {
  return filters?.timeMode === "activity" && activityMinValue(filters.activityMin) > 0;
}

/** Min. links (in + out edges per node): a whole number >= 0, 0 = off. */
export function minLinksValue(value) {
  const n = Math.floor(Number(value));
  return Number.isFinite(n) && n > 0 ? Math.min(n, 1_000_000) : 0;
}

export const VIEW_BY_TAB = {
  overview: "list",
  ideas: "graph",
  "plan/story": "outline",
  "plan/related": "list",
  "plan/method": "list",
  "plan/experiment": "list",
  "plan/topic": "canvas",
  review: "list",
  map: "roadmap",
  tasks: "sessions",
  production: "list",
  distribution: "gantt",
  chat: "chat",
  settings: "settings",
};

// Every node type the server knows (store.KnownTypes, in its order).
export const ALL_TYPES = ["idea", "question", "claim", "evidence", "story", "related_work", "topic", "method", "experiment",
  "run", "task", "milestone", "artifact", "resource", "agent", "host", "production", "outreach", "decision", "source", "note"];

export const TAB_TYPES = {
  overview: [],
  ideas: ["idea", "source", "question"],
  "plan/story": ALL_TYPES,
  "plan/related": ALL_TYPES,
  "plan/method": ALL_TYPES,
  "plan/experiment": ALL_TYPES,
  "plan/topic": ALL_TYPES,
  review: [],
  // The Map is the whole project graph: every type, nothing hidden by
  // default, so its total matches Home's node count.  (A shorter list here
  // hid agents, hosts, notes, outputs, ... while the TYPES filter said "All".)
  map: ALL_TYPES,
  tasks: ["task", "milestone", "agent", "host", "artifact", "resource"],
  production: ["production", "artifact", "resource"],
  distribution: ["outreach", "milestone", "production"],
  chat: [],
  settings: [],
};

export const PLAN_SUBS = ["story", "related", "method", "experiment", "topic"];

export function routeKey(tab = S.tab, sub = S.sub) {
  return tab === "plan" ? `plan/${sub}` : tab;
}

export function baseTypes(tab = S.tab, sub = S.sub) {
  return TAB_TYPES[routeKey(tab, sub)] || [];
}

export function selectedTypes(filters = S.filters, base = baseTypes()) {
  if (filters.typesNone) return [];
  return filters.types.length ? filters.types : base;
}

/**
 * The TYPES chips to draw.  With `presentOnly` (the Map, whose scope is every
 * type) a type with no nodes is left out unless it is switched off, so the
 * list is "every type in the project" and an excluded type stays visible as
 * an unchecked chip.  Before the counts arrive every type is drawn.
 */
export function typeChips(base, counts, selected, presentOnly = true) {
  if (!counts || !Object.keys(counts).length) return [...base];
  // Most nodes first (ties keep the type order); a type with none is left
  // out unless it is switched off, so it can be switched back on.
  const n = (type) => Number(counts[type]) || 0;
  const shown = presentOnly ? base.filter((type) => n(type) > 0 || !selected.includes(type)) : [...base];
  return shown.map((type, i) => [type, i]).sort((a, b) => n(b[0]) - n(a[0]) || a[1] - b[1]).map(([type]) => type);
}

export function toggleTypeFilter(filters, type, base = baseTypes()) {
  const selected = selectedTypes(filters, base);
  const next = selected.includes(type) ? selected.filter((value) => value !== type) : [...selected, type];
  filters.typesNone = next.length === 0;
  // Keep [] as the legacy unrestricted scope, including imported context in Ideas.
  filters.types = base.every((value) => next.includes(value)) ? [] : next;
}

// Filters are remembered per project and tab (see filter-store.js for the
// localStorage layout).  `filterScope` records which project/tab the live
// S.filters belong to, so a project switch never saves them under the new one.
function browserStorage() {
  try { return typeof localStorage === "undefined" ? null : localStorage; } catch { return null; }
}
const filterStore = createFilterStore({
  storage: browserStorage(), empty: emptyFilters, normalize: normalizeFilters, version: FILTER_MODEL_VERSION,
});
let filterScope = null;

function currentScope(tab = S.tab, sub = S.sub) {
  return { project: S.project?.id ?? S.project?.slug ?? "", tab: routeKey(tab, sub) };
}

/** Save the live filters for the tab they belong to (call after every change). */
export function persistFilters() {
  if (filterScope) filterStore.save(filterScope.project, filterScope.tab, S.filters);
}

export function setTab(tab, sub = null) {
  persistFilters();
  S.tab = tab;
  // Nodes revealed by "Locate in research map" are shown only while on the Map.
  if (tab !== "map") S.mapReveal = [];
  if (tab === "plan") S.sub = PLAN_SUBS.includes(sub) ? sub : S.sub || "story";
  S.view = VIEW_BY_TAB[routeKey(tab, S.sub)] || "list";
  filterScope = currentScope();
  S.filters = filterStore.load(filterScope.project, filterScope.tab);
  S.railOpen = false;
}

const scopeNow = () => filterScope || currentScope();

/** Reset this tab's filters to its default: saved user default, else built-in. */
export function resetFilters() {
  const scope = scopeNow();
  S.filters = filterStore.resolveDefault(scope.project, scope.tab);
  persistFilters();
  return S.filters;
}

export function saveFiltersAsDefault() {
  const scope = scopeNow();
  filterStore.setDefault(scope.project, scope.tab, S.filters);
}

/** Forget the saved default; the built-in emptyFilters() applies again. */
export function clearFilterDefault() {
  const scope = scopeNow();
  filterStore.clearDefault(scope.project, scope.tab);
}

export function hasFilterDefault() {
  const scope = scopeNow();
  return filterStore.hasSavedDefault(scope.project, scope.tab);
}

/** Filter keys that differ from this tab's default (empty = at default). */
export function filterDiffFromDefault(filters = S.filters) {
  const scope = scopeNow();
  return filterStore.diffFromDefault(scope.project, scope.tab, filters);
}

export function filtersDifferFromDefault(filters = S.filters) {
  return filterDiffFromDefault(filters).length > 0;
}

export function syncAndroidTheme() {
  try {
    const bridge = window.ARKAndroidTheme;
    if (!bridge?.setTheme) return;
    const bg = getComputedStyle(document.documentElement)
      .getPropertyValue("--bg").trim();
    bridge.setTheme(S.theme, bg);
  } catch { /* browser / bridge unavailable */ }
}

if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
  window.addEventListener("ark:theme-applied", () => syncAndroidTheme());
}

// Theme/language changes are announced so profile.js can persist them to the
// signed-in account and keep this browser's copy (appearance.js readThemePref).
function announcePref(detail) {
  try { window.dispatchEvent(new CustomEvent("ark:pref-change", { detail })); } catch { /* non-browser */ }
}

export function setTheme(theme, { announce = true } = {}) {
  S.theme = theme === "light" ? "light" : "dark";
  document.documentElement.dataset.theme = S.theme;
  applyAppearance({ emit: false });
  syncAndroidTheme();
  if (announce) announcePref({ theme: S.theme });
  window.dispatchEvent(new CustomEvent("ark:theme-applied"));
}

export function toggleTheme() {
  setTheme(S.theme === "dark" ? "light" : "dark");
}

export function setLanguage(lang, { announce = true } = {}) {
  S.lang = setLang(lang);
  // A choice in ARK (or the account's saved one): stop following the Android system language.
  try { localStorage.removeItem("ark.langAuto"); } catch { /* storage unavailable */ }
  if (announce) announcePref({ lang: S.lang });
}

export function selectedStatuses(filters = S.filters, base = []) {
  if (filters.statusesNone) return [];
  return filters.statuses?.length ? filters.statuses : base;
}

export function selectedImportance(filters = S.filters, base = []) {
  if (filters.importanceNone) return [];
  return filters.importanceLevels?.length ? filters.importanceLevels : base;
}

export function toggleStatusFilter(filters, status, base = []) {
  const selected = selectedStatuses(filters, base);
  const next = selected.includes(status) ? selected.filter((value) => value !== status) : [...selected, status];
  filters.statusesNone = next.length === 0;
  filters.statuses = base.every((value) => next.includes(value)) ? [] : next;
}

export function toggleImportanceFilter(filters, importance, base = []) {
  const selected = selectedImportance(filters, base);
  const next = selected.includes(importance) ? selected.filter((value) => value !== importance) : [...selected, importance];
  filters.importanceNone = next.length === 0;
  filters.importanceLevels = base.every((value) => next.includes(value)) ? [] : next;
}

export function activeFilterCount(filters = S.filters) {
  return (filters.q ? 1 : 0) + (filters.typesNone ? 1 : filters.types.length)
    + filters.tags.length + (filters.tagsUnset?.length || 0)
    + (filters.statusesNone ? 1 : (filters.statuses?.length || 0))
    + (filters.importanceNone ? 1 : (filters.importanceLevels?.length || 0))
    + (filters.timeMode === "timeline" && (filters.from || filters.to) ? 1 : 0)
    + (filters.timeMode === "recent" ? 1 : 0)
    + (filters.timeMode === "overdue" ? 1 : 0)
    + (filters.time && filters.timeMode === "all" ? 1 : 0)
    + (minLinksValue(filters.minLinks) ? 1 : 0)
    + (activityFilterOn(filters) ? 1 : 0)
    + (filters.roots ? 1 : 0) + (filters.context ? 1 : 0)
    + (filters.assignees?.length || 0);
}

export function filtersToParams(filters = S.filters, extra = {}) {
  const params = { ...extra };
  if (filters.q) params.q = filters.q;
  if (filters.types?.length) params.types = filters.types;
  if (filters.typesNone) params.types_none = "1";
  if (filters.tags?.length) params.tags = filters.tags;
  if (filters.tagsUnset?.length) params.tags_unset = filters.tagsUnset;
  if (filters.statusesNone) params.statuses = "__none__";
  else if (filters.statuses?.length) params.statuses = filters.statuses;
  if (filters.importanceNone) params.importance = "__none__";
  else if (filters.importanceLevels?.length) params.importance = filters.importanceLevels;
  if (filters.roots) params.roots = "1";
  // Applied in the browser (GraphFilterIndex); the server ignores it.
  if (minLinksValue(filters.minLinks)) params.min_links = minLinksValue(filters.minLinks);
  if (activityFilterOn(filters)) params.activity_min = activityMinValue(filters.activityMin);
  if (filters.assignees?.length) params.assignee = filters.assignees;
  if (filters.timeMode === "timeline") {
    if (filters.from) params.from = filters.from;
    if (filters.to) params.to = filters.to;
  }
  if (filters.timeMode === "recent") {
    const days = RECENT_DAYS.includes(Number(filters.recentDays)) ? Number(filters.recentDays) : 7;
    const since = new Date(Date.now() - days * 86400000).toISOString();
    // Recent is based on when the unit entered ARK.  updated_at is bumped by
    // imports/migrations and made "last 1 day" return the whole project.
    params.created_since = since;
  }
  // Past its end date and not done (Home's Overdue count).
  if (filters.timeMode === "overdue") params.overdue = "1";
  if (filters.time && filters.timeMode === "all") {
    const today = new Date();
    const fmt = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    if (filters.time === "week") {
      const start = new Date(today); start.setDate(today.getDate() - 7); params.from = fmt(start);
    } else if (filters.time === "month") {
      const start = new Date(today); start.setMonth(today.getMonth() - 1); params.from = fmt(start);
    } else if (filters.time === "dates") {
      params.has_dates = "1";
    }
  }
  return params;
}

export function filtersActive(filters = S.filters) {
  return activeFilterCount(filters) > 0;
}

// Keep the Android status/navigation bars in step with the web theme.  The
// interface is provided by MainActivity; in a normal browser this is a no-op.
if (typeof window !== "undefined") {
  window.addEventListener?.("load", syncAndroidTheme, { once: true });
  setTimeout(syncAndroidTheme, 0);
}
