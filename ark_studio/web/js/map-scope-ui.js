// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Map scope selector pill, empty-roadmap guidance card, and dense full-graph
// banner (T-0915, D-0769 Option A).
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openContextMenu } from "./context-menu.js";

export const DENSE_GRAPH_THRESHOLD = 120;
export const DENSE_BANNER_DISMISSED_KEY = "ark.mapDenseBannerDismissed.v1";

function defaultStorage() {
  try { return typeof localStorage !== "undefined" ? localStorage : null; } catch { return null; }
}

export function formatLineLabel(name = "") {
  return String(name || "").split("/").filter(Boolean).join(" › ");
}

/** Parse a Map scope string ("", "line:branch:x", "line:x", "topic:TP-1"). */
export function parseMapScope(scope = "", prefix = "branch") {
  const raw = String(scope || "").trim();
  if (!raw) return { kind: "all", scope: "", tag: "", name: "", uid: "" };
  if (raw.startsWith("line:")) {
    const rest = raw.slice(5).trim();
    if (!rest) return { kind: "all", scope: "", tag: "", name: "", uid: "" };
    const idx = rest.indexOf(":");
    const tag = idx > 0 ? rest : `${prefix}:${rest}`;
    const name = idx > 0 ? rest.slice(idx + 1) : rest;
    return { kind: "line", scope: `line:${tag}`, tag, name, uid: "" };
  }
  if (raw.startsWith("topic:")) {
    const uid = raw.slice(6).trim();
    return uid ? { kind: "topic", scope: `topic:${uid}`, tag: "", name: "", uid } : { kind: "all", scope: "", tag: "", name: "", uid: "" };
  }
  return { kind: "all", scope: "", tag: "", name: "", uid: "" };
}

/** Convert a topic UID or branch/line ref (including combined multi-line refs) into a Map scope string. */
export function topicRefToMapScope(ref = "", prefix = "branch") {
  const raw = String(ref || "").trim();
  if (!raw) return "";
  if (raw.startsWith("topic:") || raw.startsWith("line:")) return parseMapScope(raw, prefix).scope;
  const first = raw.split(/\s+/).find(Boolean) || "";
  if (!first) return "";
  const colon = first.indexOf(":");
  if (colon >= 0) {
    return colon > 0 && colon < first.length - 1 ? parseMapScope(`line:${first}`, prefix).scope : "";
  }
  return `topic:${first}`;
}

/** Convert a Map scope string back to the topic UID or line tag highlighted in topicsExplorer. */
export function mapScopeToTopicRef(scope = "", prefix = "branch") {
  const parsed = parseMapScope(scope, prefix);
  if (parsed.kind === "topic") return parsed.uid;
  if (parsed.kind === "line") return parsed.tag;
  return "";
}

/** Toggle a target Map scope: clicking the already-active scope returns "" (Whole Project). */
export function toggleMapScope(currentScope = "", targetScope = "", prefix = "branch") {
  const cur = parseMapScope(currentScope, prefix).scope;
  const next = topicRefToMapScope(targetScope, prefix);
  if (!next) return "";
  return cur === next ? "" : next;
}

/** Collect normalized research lines from API branches (or fallback to unit tags). */
export function collectScopeLines(branches = [], units = [], prefix = "branch") {
  const items = Array.isArray(branches) ? branches : [];
  if (items.length) {
    return items.filter((b) => b && (b.name || b.tag)).map((b) => {
      const tag = String(b.tag || b.ref || (b.name ? `${prefix}:${b.name}` : "")).trim();
      const name = String(b.name || (tag.includes(":") ? tag.slice(tag.indexOf(":") + 1) : tag)).trim();
      return { name, tag, units: Number(b.units) || 0, scope: `line:${tag}` };
    }).filter((b) => b.name && b.tag);
  }
  const counts = new Map();
  const tagPrefix = `${prefix}:`;
  for (const unit of units || []) {
    for (const tag of unit?.tags || []) {
      const text = String(tag || "").trim();
      if (text.startsWith(tagPrefix)) counts.set(text, (counts.get(text) || 0) + 1);
    }
  }
  return [...counts.entries()]
    .map(([tag, count]) => ({ name: tag.slice(tagPrefix.length), tag, units: count, scope: `line:${tag}` }))
    .sort((a, b) => b.units - a.units || a.name.localeCompare(b.name));
}

/** Collect non-virtual topics for the scope selector and quick chips. */
export function collectScopeTopics(topics = []) {
  return (Array.isArray(topics) ? topics : [])
    .filter((tp) => tp && tp.uid && !tp.virtual)
    .map((tp) => ({ uid: String(tp.uid), title: String(tp.title || tp.uid), count: Number(tp.member_count) || 0, scope: `topic:${tp.uid}` }));
}

/** Human-readable label for the currently selected Map scope. */
export function scopeDisplayLabel(scope = "", { lines = [], topics = [], prefix = "branch" } = {}) {
  const parsed = parseMapScope(scope, prefix);
  if (parsed.kind === "line") {
    const hit = lines.find((l) => l.tag === parsed.tag || l.name === parsed.name);
    return formatLineLabel(hit?.name || parsed.name);
  }
  if (parsed.kind === "topic") {
    return topics.find((tp) => tp.uid === parsed.uid)?.title || parsed.uid;
  }
  return t("map.scope.all");
}

/** Filters graph nodes & edges to the active Map scope (keeping `revealed` nodes). */
export function filterGraphByScope(nodes = [], edges = [], scope = "", { prefix = "branch", topicMemberIds = null } = {}) {
  const parsed = parseMapScope(scope, prefix);
  if (parsed.kind === "all") return { nodes, edges, scoped: false };
  const kept = [];
  const keptIds = new Set();
  const subPrefix = parsed.kind === "line" ? `${parsed.tag}/` : "";
  for (const node of nodes || []) {
    if (!node) continue;
    let match = Boolean(node.revealed);
    if (!match && parsed.kind === "line") {
      match = (node.tags || []).some((tg) => tg === parsed.tag || String(tg).startsWith(subPrefix));
    } else if (!match && parsed.kind === "topic") {
      match = node.uid === parsed.uid || (typeof topicMemberIds?.has === "function"
        && (topicMemberIds.has(node.id) || topicMemberIds.has(String(node.id)) || topicMemberIds.has(node.uid)));
    }
    if (match) { kept.push(node); keptIds.add(node.id); }
  }
  return { nodes: kept, edges: (edges || []).filter((e) => keptIds.has(e.source) && keptIds.has(e.target)), scoped: true };
}

/** Prefilled prompt for one-click Agent roadmap generation. */
export function buildRoadmapGeneratePrompt({ projectName = "", scope = "", scopeLabel = "" } = {}) {
  const project = String(projectName || "").trim() || t("map.scope.current_project");
  return scope
    ? t("graph.roadmap.generate_prompt_scoped", { project, scope: scopeLabel || scope })
    : t("graph.roadmap.generate_prompt", { project });
}

/** Scope Selector Pill shown in the Map toolbar (Whole Project / Research Lines / Topics). */
export function mapScopePill(ctx, { scope = "", lines = [], topics = [], onSelect = null, openMenu = openContextMenu } = {}) {
  const prefix = ctx?.S?.project?.settings?.branches?.prefix || "branch";
  const parsed = parseMapScope(scope, prefix);
  const label = scopeDisplayLabel(scope, { lines, topics, prefix });
  const leadIcon = parsed.kind === "line" ? "git" : parsed.kind === "topic" ? "book" : "layers";

  const openScopeMenu = (anchorEl) => {
    const rect = anchorEl?.getBoundingClientRect?.() || { left: 16, bottom: 80 };
    const items = [{ id: "scope-all", label: t("map.scope.all"), checked: parsed.kind === "all", onClick: () => onSelect?.("") }];
    if (lines.length) {
      items.push({ heading: t("map.scope.lines_heading") });
      for (const line of lines) {
        const lineScope = line.scope || `line:${line.tag}`;
        items.push({
          id: lineScope, label: formatLineLabel(line.name), hint: line.units ? `${line.units}` : "",
          checked: parsed.kind === "line" && (parsed.tag === line.tag || parsed.name === line.name),
          onClick: () => onSelect?.(lineScope),
        });
      }
    }
    if (topics.length) {
      if (lines.length) items.push({ separator: true });
      items.push({ heading: t("map.scope.topics_heading") });
      for (const topic of topics) {
        const topicScope = topic.scope || `topic:${topic.uid}`;
        items.push({
          id: topicScope, label: topic.title || topic.uid, hint: topic.count ? `${topic.count}` : "",
          checked: parsed.kind === "topic" && parsed.uid === topic.uid,
          onClick: () => onSelect?.(topicScope),
        });
      }
    }
    if (!lines.length && !topics.length) {
      items.push({ separator: true }, { id: "scope-none", label: t("map.scope.none_available"), disabled: true });
    }
    openMenu({ x: rect.left, y: rect.bottom + 4, items, className: "map-scope-menu", returnFocus: anchorEl, target: anchorEl });
  };

  const btn = h("button", {
    type: "button",
    class: `map-scope-pill${parsed.kind !== "all" ? " is-scoped" : ""}`,
    "data-map-scope-pill": "1",
    "data-scope": parsed.scope,
    title: t("map.scope.button_title"),
    "aria-haspopup": "menu",
    onclick: (event) => { event.stopPropagation(); openScopeMenu(btn); },
  }, icon(leadIcon, "sm"), h("span", { class: "map-scope-kicker" }, t("map.scope.label")),
  h("span", { class: "map-scope-value" }, label), icon("chevron", "sm"));
  btn._openScopeMenu = () => openScopeMenu(btn);
  return btn;
}

/** Empty-roadmap guidance card with one-click Agent generation, chips, graph fallback, and schedule settings. */
export function emptyRoadmapCard({
  scope = "", scopeLabel = "", isDemo = false, readOnly = false, lines = [], topics = [],
  onGenerate = null, onSelectScope = null, onSwitchGraph = null, onOpenSettings = null,
  onRunSchedule = null, runScheduleLabel = "", runScheduleDisabled = false, runScheduleTitle = "", runScheduleEl = null,
} = {}) {
  const canWrite = !isDemo && !readOnly;
  const chips = [
    ...(lines || []).map((l) => ({ kind: "line", scope: l.scope || `line:${l.tag}`, label: formatLineLabel(l.name), count: l.units || 0 })),
    ...(topics || []).map((tp) => ({ kind: "topic", scope: tp.scope || `topic:${tp.uid}`, label: tp.title || tp.uid, count: tp.count || 0 })),
  ].filter((c) => c.scope && c.scope !== scope).slice(0, 8);

  const actions = [];
  if (canWrite && runScheduleEl) {
    actions.push(runScheduleEl);
  } else if (canWrite && typeof onRunSchedule === "function") {
    actions.push(h("button", {
      type: "button",
      class: "btn sm primary roadmap-run-btn",
      "data-empty-roadmap-run": "1",
      disabled: runScheduleDisabled ? true : undefined,
      title: runScheduleTitle || undefined,
      onclick: (event) => onRunSchedule(event),
    }, icon("refresh", "sm"), runScheduleLabel || t("schedule.roadmap_update_btn")));
  }
  if (canWrite && typeof onGenerate === "function") {
    actions.push(h("button", {
      type: "button", class: "btn sm primary", "data-empty-roadmap-generate": "1", onclick: () => onGenerate(),
    }, icon("sparkles", "sm"), t("graph.roadmap.empty_generate")));
  }
  const hasPrimaryAction = canWrite && (typeof onGenerate === "function" || typeof onRunSchedule === "function");
  if (typeof onSwitchGraph === "function") {
    actions.push(h("button", {
      type: "button", class: `btn sm ${hasPrimaryAction ? "ghost" : "primary"}`, "data-empty-roadmap-graph": "1", onclick: () => onSwitchGraph(),
    }, icon("graph", "sm"), t("graph.roadmap.empty_view_graph")));
  }
  if (canWrite && typeof onOpenSettings === "function") {
    actions.push(h("button", {
      type: "button", class: "btn sm ghost graph-roadmap-settings", "data-empty-roadmap-settings": "1", onclick: () => onOpenSettings(),
    }, icon("clock", "sm"), t("graph.roadmap.empty_schedule")));
  }

  return h("div", { class: "graph-roadmap-empty map-empty-roadmap-card", "data-empty-roadmap-card": "1" },
    h("div", { class: "map-empty-icon", "aria-hidden": "true" }, icon("route", "md")),
    h("strong", { class: "map-empty-title" },
      scope ? t("graph.roadmap.empty_scoped_title", { scope: scopeLabel || scope }) : t("graph.roadmap.empty_title")),
    h("p", { class: "map-empty-desc" },
      scope ? t("graph.roadmap.empty_scoped_desc") : t("graph.roadmap.empty_desc")),
    actions.length ? h("div", { class: "map-empty-actions" }, ...actions) : null,
    chips.length && typeof onSelectScope === "function"
      ? h("div", { class: "map-empty-chips-wrap", "data-empty-roadmap-chips": "1" },
        h("span", { class: "map-empty-chips-label" }, t("graph.roadmap.empty_chips_label")),
        h("div", { class: "map-empty-chips" }, ...chips.map((chip) => h("button", {
          type: "button", class: "map-empty-chip", "data-scope-chip": chip.scope, onclick: () => onSelectScope(chip.scope),
        }, icon(chip.kind === "line" ? "git" : "book", "sm"), h("span", null, chip.label),
        chip.count ? h("em", { class: "map-empty-chip-count" }, String(chip.count)) : null))))
      : null);
}

export function isDenseBannerDismissed(storage = defaultStorage()) {
  try { return storage?.getItem?.(DENSE_BANNER_DISMISSED_KEY) === "1"; } catch { return false; }
}

export function dismissDenseBanner(storage = defaultStorage()) {
  try { storage?.setItem?.(DENSE_BANNER_DISMISSED_KEY, "1"); } catch { /* storage unavailable */ }
}

/** Dismissible guidance banner shown above an unfiltered full-project graph when nodeCount > 120. */
export function denseGraphBanner({
  nodeCount = 0, scope = "", hasFilters = false, storage = defaultStorage(),
  onSwitchRoadmap = null, onOpenScope = null, onDismiss = null,
} = {}) {
  if (scope || hasFilters || Number(nodeCount) <= DENSE_GRAPH_THRESHOLD || isDenseBannerDismissed(storage)) return null;
  let el = null;
  el = h("div", { class: "banner map-dense-banner", "data-dense-graph-banner": "1", role: "status" },
    icon("info", "sm"),
    h("div", { class: "map-dense-copy" }, t("map.dense.banner_body", { n: Number(nodeCount) })),
    h("div", { class: "map-dense-actions" },
      typeof onSwitchRoadmap === "function" ? h("button", {
        type: "button", class: "btn sm primary", "data-dense-action": "roadmap", onclick: () => onSwitchRoadmap(),
      }, icon("route", "sm"), t("map.dense.to_roadmap")) : null,
      typeof onOpenScope === "function" ? h("button", {
        type: "button", class: "btn sm ghost", "data-dense-action": "scope", onclick: (event) => onOpenScope(event),
      }, icon("layers", "sm"), t("map.dense.pick_scope")) : null,
      h("button", {
        type: "button", class: "btn sm ghost", "data-dense-action": "dismiss",
        onclick: () => { dismissDenseBanner(storage); el?.remove?.(); onDismiss?.(); },
      }, t("map.dense.dismiss"))));
  return el;
}
