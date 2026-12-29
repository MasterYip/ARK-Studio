// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified plugin context-menu and title-action host bridge (T-1017).
//
// Evaluates `when` clauses against host + surface context, groups items with
// VS Code–style `group@order` sorting and separators, falls back to command
// metadata (title / icon), and invokes either a local handler or
// `pluginRegistry.executeCommand(command, payload)`.

import { h } from "./dom.js";
import { icon } from "./icons.js";
import { pluginRegistry } from "./plugin-core.js";

let baseContextProvider = null;

/** Register a host-level getter returning shared `when` globals (called by plugin-host.js). */
export function setPluginMenuContextProvider(fn) {
  baseContextProvider = typeof fn === "function" ? fn : null;
}

function mergeContext(contextObj = null) {
  const base = typeof baseContextProvider === "function" ? (baseContextProvider() || {}) : {};
  return contextObj && typeof contextObj === "object" ? { ...base, ...contextObj } : { ...base };
}

function parseGroupSpec(rawGroup = "") {
  const text = String(rawGroup || "").trim();
  if (!text) return { name: "", rank: Infinity };
  const at = text.lastIndexOf("@");
  if (at > 0) {
    const n = Number(text.slice(at + 1));
    if (Number.isFinite(n)) return { name: text.slice(0, at).trim(), rank: n };
  }
  return { name: text, rank: Infinity };
}

function orderGroupedMenus(menus) {
  if (menus.length <= 1) return menus.map((item) => ({ item, group: parseGroupSpec(item.group).name }));
  const groups = new Map();
  for (const item of menus) {
    const { name, rank } = parseGroupSpec(item.group);
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push({ item, group: name, rank });
  }
  const names = [...groups.keys()];
  const navIdx = names.indexOf("navigation");
  if (navIdx > 0) {
    names.splice(navIdx, 1);
    names.unshift("navigation");
  }
  const ordered = [];
  for (const name of names) {
    const list = groups.get(name);
    list.sort((a, b) => (a.rank - b.rank) || ((a.item.order || 0) - (b.item.order || 0)));
    ordered.push(...list);
  }
  return ordered;
}

function resolveMenuField(value, payload, ctxObj, fallback) {
  if (typeof value === "function") {
    try {
      const resolved = value(payload, ctxObj);
      return typeof resolved === "string" && resolved.trim() ? resolved : fallback;
    } catch {
      return fallback;
    }
  }
  return typeof value === "string" && value.trim() ? value : fallback;
}

/**
 * Resolve plugin-contributed menu items for a host menu location.
 * Returns items shaped for `openContextMenu` (`{ id, label, icon, onClick }`
 * plus `{ separator: true }` between distinct groups).
 */
export function pluginMenuItems(location, contextObj = null, payload = null, { registry = pluginRegistry } = {}) {
  if (!location || !registry?.hasActiveExtensions?.()) return [];
  const ctxObj = mergeContext(contextObj);
  const menus = registry.getMenus(location, ctxObj);
  if (!menus.length) return [];
  const ordered = orderGroupedMenus(menus);
  const out = [];
  let prevGroup = null;
  for (const { item, group } of ordered) {
    if (out.length && prevGroup !== null && group !== prevGroup) {
      out.push({ separator: true });
    }
    prevGroup = group;
    const cmd = registry.getCommand(item.command);
    const label = resolveMenuField(item.title, payload, ctxObj, cmd?.title || item.command);
    const iconName = resolveMenuField(item.icon, payload, ctxObj, cmd?.icon || "puzzle");
    out.push({
      id: item.id || `plugin-menu:${item.uid}`,
      command: item.command,
      label,
      icon: iconName,
      onClick: () => {
        if (typeof item.handler === "function") return item.handler(payload);
        return registry.executeCommand(item.command, payload);
      },
    });
  }
  return out;
}

/**
 * Resolve plugin-contributed title bar icon buttons (`inspector/title`, `editor/title`).
 */
export function pluginTitleActions(location, contextObj = null, payload = null, {
  registry = pluginRegistry,
  className = "icon-btn plugin-title-action",
} = {}) {
  if (!location || !registry?.hasActiveExtensions?.()) return [];
  const ctxObj = mergeContext(contextObj);
  const menus = registry.getMenus(location, ctxObj);
  if (!menus.length) return [];
  return orderGroupedMenus(menus).map(({ item }) => {
    const cmd = registry.getCommand(item.command);
    const label = resolveMenuField(item.title, payload, ctxObj, cmd?.title || item.command);
    const iconName = resolveMenuField(item.icon, payload, ctxObj, cmd?.icon || "puzzle");
    return h("button", {
      class: className,
      type: "button",
      title: label,
      "aria-label": label,
      dataset: { pluginId: item.pluginId, command: item.command, menuLocation: location },
      onclick: () => {
        if (typeof item.handler === "function") item.handler(payload);
        else registry.executeCommand(item.command, payload);
      },
    }, icon(iconName, "sm"));
  });
}

/** Backward-compatible helper for unit right-click menus (`node/context`). */
export function pluginUnitMenuItems(unit, options = {}) {
  const unitCtx = unit && typeof unit === "object" ? {
    unitType: String(unit.type || ""),
    unitStatus: String(unit.status || ""),
    unitUid: String(unit.uid || ""),
    crossProject: Boolean(options?.crossProject || options?.ctx?.crossProject),
  } : null;
  return pluginMenuItems("node/context", unitCtx, unit, options);
}

/** Append plugin menu items to an existing menu list with a leading separator when needed. */
export function appendPluginMenuItems(items, location, contextObj = null, payload = null, options = {}) {
  const base = Array.isArray(items) ? items.filter(Boolean) : [];
  const extra = pluginMenuItems(location, contextObj, payload, options);
  if (!extra.length) return base;
  if (base.length && !base[base.length - 1]?.separator) base.push({ separator: true });
  return [...base, ...extra];
}

// ------------------------------------------------ surface context builders

function extractHostId(device) {
  const id = String(device?.id || "");
  if (!id || id === "ark") return "";
  return id.startsWith("host:") ? id.slice(5) : id;
}

function extFromPath(filePath) {
  const base = String(filePath || "").replace(/\\/g, "/").split("/").pop()?.toLowerCase() || "";
  if (base.startsWith(".") && base.indexOf(".", 1) < 0) return base.slice(1);
  const m = /\.([a-z0-9]+)$/.exec(base);
  return m ? m[1] : "";
}

/** Context & payload for `resource/context` (Resources graph nodes & detail cards). */
export function resourceMenuContext(device, resource = null) {
  const hostId = extractHostId(device);
  const state = String(device?.status?.state || "");
  const deviceOnline = state === "online";
  const path = resource && !resource.redacted && typeof resource.path === "string" ? resource.path : "";
  const resourceKind = String(resource?.kind || "");
  const resourceReachable = Boolean(
    resource && !resource.redacted && !resource.last_known && state !== "offline" && resource?.size?.kind !== "missing",
  );
  const repoKey = String(resource?.setup_key || resource?.repo_key || resource?.resource || path || "");
  return {
    context: {
      resourceKind,
      resourceReachable,
      deviceOnline,
      deviceKind: String(device?.kind || ""),
      deviceId: String(device?.id || ""),
      resourceHasPath: Boolean(path),
    },
    payload: {
      device: device || null,
      resource: resource || null,
      repoKey,
      path,
      hostId,
      hostLabel: String(device?.label || ""),
      kind: resourceKind,
    },
  };
}

/** Context & payload for `session/context`. */
export function sessionMenuContext(session) {
  const platform = String(session?.platform || session?.provider || session?.kind || "");
  const sessionId = String(session?.id || "");
  return {
    context: {
      sessionPlatform: platform,
      sessionStatus: String(session?.status || ""),
      sessionClosed: Boolean(session?.closed),
      sessionId,
      sessionHasTask: Boolean(session?.task_ref),
    },
    payload: {
      session: session || null,
      sessionId,
      platform,
    },
  };
}

/** Context & payload for `explorer/context`. */
export function explorerMenuContext(entry) {
  const isDir = Boolean(entry?.type === "dir" || entry?.isDir);
  const filePath = String(entry?.path || "");
  const fileName = String(entry?.name || filePath.replace(/\\/g, "/").split("/").pop() || "");
  const fileExt = isDir ? "" : extFromPath(filePath || fileName);
  return {
    context: { isDir, fileExt, filePath, fileName },
    payload: { entry: entry || null, path: filePath, name: fileName, isDir },
  };
}

/** Context & payload for `editor/title`. */
export function editorTitleContext(tab, groupId = "") {
  const filePath = String(tab?.path || tab?.title || "");
  const fileExt = tab?.kind === "unit" ? "" : extFromPath(filePath);
  return {
    context: {
      isDir: false,
      fileExt,
      filePath,
      editorKind: String(tab?.kind || ""),
    },
    payload: { tab: tab || null, path: filePath, groupId: String(groupId || "") },
  };
}

/** Context & payload for `topic/context`. */
export function topicMenuContext({ topic = null, line = null, ref = "" } = {}) {
  const resolvedRef = String(ref || line?.ref || topic?.uid || "");
  const topicId = String(topic?.uid || topic?.id || line?.key || resolvedRef);
  const topicKind = line && !topic ? "line" : "topic";
  return {
    context: { topicId, topicKind, topicRef: resolvedRef },
    payload: { topic: topic || null, line: line || null, topicId, ref: resolvedRef },
  };
}

/** Context & payload for `home/widget/context`. */
export function homeWidgetMenuContext(widgetId, def = null, zone = "") {
  const id = String(widgetId || def?.id || "");
  return {
    context: {
      widgetId: id,
      widgetZone: String(zone || ""),
      widgetSource: String(def?.source || "builtin"),
      widgetPluginId: String(def?.pluginId || ""),
    },
    payload: { widgetId: id, def: def || null, zone: String(zone || "") },
  };
}
