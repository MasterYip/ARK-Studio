// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The view plugin host: registers plugins with the workbench, runs their
// lifecycle (mount / update / unmount) and, for user plugins, the sandboxed
// iframe and its postMessage bridge.
//
//   registerViewPlugin(manifest, impl, options)  first-party (built-in) views
//   loadUserPlugins(ctx)                         the user's enabled plugins
//
// Built-ins get the trusted host `api` ({ ctx }); user plugins never run in
// this page: their adapter mounts <iframe sandbox="allow-scripts"
// src="plugin-frame.html"> and answers only the calls gateRequest allows
// (view-plugins.js; docs/development/plugin-api.md).

import { h } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { api, apiFor, pluginRequest, authenticatedUrl } from "./api.js";
import { toast, openModal } from "./components.js";
import { icon } from "./icons.js";
import { CONTAINERS } from "./workbench-model.js";
import { registerView, unregisterView, setViewCatalog, isViewDisplayed, splitViewInWorkbench, shellActive, WORKBENCH_CHANGED } from "./workbench.js";
import { refreshNeeds } from "./needs-ui.js";
import { reviewAcceptStatus, reviewSendBackStatus } from "./review-model.js";
import {
  createRegistry, BUILTIN_MANIFESTS, pluginTitle, pluginViewId, gateRequest, pluginState, publicNode, publicGraph,
  hiddenInspectorSections, sanitizeCommandArgs, normalizePluginEntryPath,
} from "./view-plugins.js";
import {
  createWriteGrants, authorizeWrite, applyWriteOps, summarizeWriteOps, createEventHub, createPluginStorage,
  createRateLimits, publicNodeDetail, readPublicTheme, publicComments, publicReview, MAX_MEDIA_BYTES,
} from "./plugin-api.js";
import { listPlugins, userPluginsEnabled, pluginDataBackend } from "./plugin-store.js";
import {
  pluginRegistry, matchesKeybinding, hasModifierShortcut,
  loadPluginConfig, getPluginConfigValue, setPluginConfigValue, clearPluginConfig,
} from "./plugin-core.js";
import { PLUGIN_CONFIG_CHANGED, OFFICIAL_PLUGINS_CHANGED } from "./plugin-configs.js";
import { validateSplitTree } from "./split-layout-model.js";
import { openSplitWorkspace, closeSplitWorkspace, closeAllSplitWorkspacesForPlugin } from "./split-layout-ui.js";
import { syncStickyNotesPlugin } from "./plugin-sticky-notes.js";
import { syncAutoResearchPlugin } from "./plugin-auto-research.js"; import { syncFallbackChainPlugin } from "./plugin-fallback-chain.js";
import { registerPluginHomeWidgets } from "./plugin-home-widgets.js";
import { setPluginMenuContextProvider, pluginMenuItems, pluginTitleActions, pluginUnitMenuItems } from "./plugin-menus.js";

export { pluginMenuItems, pluginTitleActions, pluginUnitMenuItems };

export const registry = createRegistry();
export const PLUGINS_CHANGED = "ark:plugins-changed";
export { PLUGIN_CONFIG_CHANGED };
let hostCtx = null;
const contributedCatalog = new Map(); // viewId -> { id, container, icon, plugin }

function syncViewCatalog() {
  setViewCatalog([...registry.viewDefaults(), ...contributedCatalog.values()]);
}

function hostState(record) {
  const S = hostCtx?.S || {};
  const selection = S.detail && (S.drawerOpen || S.detail.id === S.selectedId) ? S.detail
    : (S.units || []).find((unit) => unit.id === S.selectedId) || null;
  return {
    visible: isViewDisplayed(record.viewId),
    theme: document.documentElement.dataset.theme === "dark" ? "dark" : "light",
    lang: getLang(),
    location: record.manifest.location,
    tab: S.tab || "",
    selection,
    themeVars: readPublicTheme().vars,
  };
}

function safely(fn) {
  try { return fn(); } catch (err) { console.error("[ark plugin]", err); return undefined; }
}

function mount(record) {
  if (record.mounted || !record.el) return;
  record.mounted = true;
  safely(() => record.impl.mount?.(record.el, record.api));
}

// `reason`: "show" (the view just became visible), "selection", "theme",
// "layout".  Built-ins keep their former onShow behaviour on "show".
function update(record, reason) {
  if (!record.mounted) return;
  safely(() => record.impl.update?.({ ...hostState(record), reason }));
}

function shown(viewId) {
  const record = registry.get(viewId);
  if (!record) return;
  mount(record);
  update(record, "show");
}

// Register a plugin with the registry and the workbench.  `options`: the
// workbench extras of first-party views (applies, badge, tooltip, actions,
// menu).  Built-ins mount at once; user plugins when first shown.
export function registerViewPlugin(manifest, impl = {}, options = {}) {
  const record = registry.register(manifest, impl);
  record.api = manifest.builtin ? { ctx: hostCtx } : null;
  record.el = registerView({
    ...options,
    id: record.viewId,
    icon: manifest.icon,
    ...(manifest.builtin ? {} : { title: () => pluginTitle(manifest, getLang()), tooltip: () => manifest.name }),
    onShow: () => shown(record.viewId),
  });
  if (manifest.builtin) mount(record);
  syncViewCatalog();
  return record.el;
}

export function unregisterViewPlugin(viewId, { forget = false, manifest = null } = {}) {
  const record = registry.unregister(viewId);
  const forgetViewsFromManifest = (pid, m) => {
    if (!forget || !pid) return;
    const list = Array.isArray(m?.contributes?.views) ? m.contributes.views : [];
    for (const v of list) {
      if (v?.id) unregisterView(`u-${pid}:${v.id}`, { forget: true });
    }
  };
  if (!record) {
    if (String(viewId || "").startsWith("u-")) {
      const pid = String(viewId).slice(2);
      const storedManifest = manifest || userPluginItems.get(pid)?.manifest || null;
      userPluginItems.delete(pid);
      disposePluginScope(pid, { forget });
      forgetViewsFromManifest(pid, storedManifest);
      if (forget) clearPluginConfig(pid);
    }
    return;
  }
  if (record.mounted) safely(() => record.impl.unmount?.());
  if (!record.manifest?.builtin) {
    const pid = record.manifest.id;
    userPluginItems.delete(pid);
    disposePluginScope(pid, { forget });
    forgetViewsFromManifest(pid, manifest || record.manifest);
    if (forget) clearPluginConfig(pid);
  }
  unregisterView(viewId, { forget });
  syncViewCatalog();
}

// First-party view: the built-in manifest for `id` plus its implementation.
export function registerBuiltinView(id, impl = {}, options = {}) {
  const manifest = BUILTIN_MANIFESTS.find((item) => item.id === id);
  if (!manifest) throw new Error(`unknown built-in view ${id}`);
  return registerViewPlugin(manifest, impl, options);
}

// Host events that plugins hear through update().
let wired = false;
function wireEvents() {
  if (wired) return;
  wired = true;
  const all = (reason) => {
    for (const record of registry.list()) if (!record.manifest.builtin) update(record, reason);
    for (const frameCtl of frames.values()) {
      if (frameCtl.isStandalone) frameCtl.refreshState(reason);
    }
  };
  window.addEventListener("ark:selection", () => { all("selection"); pluginEvents.emit("selection"); });
  window.addEventListener("ark:theme-applied", () => all("theme"));
  window.addEventListener(WORKBENCH_CHANGED, () => all("layout"));
  // Live sync (app.js): touched unit ids, or null when anything may have changed.
  window.addEventListener("ark:units-touched", (event) => pluginEvents.emit("graph", { uids: touchedUids(event.detail?.ids) }));
  window.addEventListener("ark:comments-changed", (event) => {
    pluginEvents.emit("comments:changed", {
      uid: event.detail?.uid || null,
      comments: publicComments(event.detail?.comments),
    });
  });
  window.addEventListener("ark:review-changed", (event) => {
    pluginEvents.emit("review:changed", {
      uid: event.detail?.uid || null,
      action: String(event.detail?.action || ""),
      status: String(event.detail?.status || ""),
    });
  });
  window.addEventListener("ark:project-switched", (event) => {
    writeGrants.projectChanged(event.detail?.id || "");
    pluginEvents.emit("project");
  });
  window.addEventListener(PLUGIN_CONFIG_CHANGED, (event) => {
    const detail = event.detail || {};
    const pid = String(detail.pluginId || "");
    if (!pid) return;
    const payload = { key: detail.key || "", value: detail.value, all: detail.all || {} };
    for (const frameCtl of pluginFramesFor(pid)) {
      frameCtl.event("config:changed", payload, { force: true });
    }
  });
  window.addEventListener(OFFICIAL_PLUGINS_CHANGED, refreshOfficialPlugins);
}

function touchedUids(ids) {
  if (!Array.isArray(ids)) return null;
  const byId = new Map((hostCtx?.S?.units || []).map((unit) => [unit.id, unit.uid]));
  const uids = ids.map((id) => byId.get(id));
  return uids.every(Boolean) ? uids : null;
}

export function initPluginHost(ctx) {
  hostCtx = ctx;
  wireEvents();
  syncAutoResearchPlugin(ctx); syncFallbackChainPlugin(ctx);
  for (const record of registry.list()) if (record.api) record.api.ctx = ctx;
}

export function hiddenInspectorSectionsForActivePlugins() {
  const manifests = [
    ...registry.list().map((record) => record.manifest),
    ...[...userPluginItems.values()].map((item) => item.manifest),
  ];
  return hiddenInspectorSections(manifests);
}

// ------------------------------------------------------------ user plugins
const MAX_PENDING_COMMANDS = 20;
const BG_ACTIVATION_TIMEOUT_MS = 10000;
const SLOT_MIN_HEIGHT = 28;
const SLOT_MAX_HEIGHT = 800;

const userViews = new Set();
const userPluginItems = new Map();  // pluginId -> stored plugin record
const pluginScopes = new Map();     // pluginId -> Cordis PluginScope
const pendingCommands = new Map();  // pluginId -> [{ id, args }]
const bgHosts = new Map();          // pluginId -> { hostEl, timer, unmount }
const forgetPluginViews = new Set(); // pluginIds currently being uninstalled
let activeMainWorkspace = null;     // { pluginId, tabId, unmount }
let slotMountSeq = 0;
let loadPluginsSeq = 0;
let initialPluginsLoaded = false;

export function userPluginsLoaded() {
  return initialPluginsLoaded;
}

export function cleanupPluginSlots(root) {
  if (!root) return 0;
  let count = 0;
  const hosts = [];
  if (typeof root.matches === "function" && root.matches(".plugin-slot-frame-host")) {
    hosts.push(root);
  }
  if (typeof root.querySelectorAll === "function") {
    hosts.push(...root.querySelectorAll(".plugin-slot-frame-host"));
  }
  for (const el of hosts) {
    const fn = el?._arkPluginCleanup;
    if (typeof fn === "function") {
      delete el._arkPluginCleanup;
      safely(fn);
      count += 1;
    }
  }
  return count;
}

function clampSlotHeight(height) {
  const n = Number(height);
  if (!Number.isFinite(n)) return 76;
  return Math.max(SLOT_MIN_HEIGHT, Math.min(SLOT_MAX_HEIGHT, Math.round(n)));
}

function pluginFramesFor(pluginId) {
  const pid = String(pluginId || "");
  const out = [];
  for (const ctl of frames.values()) {
    if (ctl.pluginId === pid) out.push(ctl);
  }
  return out;
}

function mainFramesFor(pluginId) {
  return pluginFramesFor(pluginId).filter((ctl) => !ctl.isSlot);
}

function grantedPermissionsFor(item) {
  const declared = Array.isArray(item?.manifest?.permissions) ? item.manifest.permissions : [];
  return (Array.isArray(item?.granted) ? item.granted : []).filter((p) => declared.includes(p));
}

function flushPendingCommands(pluginId) {
  const pid = String(pluginId || "");
  const queue = pendingCommands.get(pid);
  if (!queue || !queue.length) return;
  const readyFrame = mainFramesFor(pid).find((ctl) => ctl.ready);
  if (!readyFrame) return;
  pendingCommands.delete(pid);
  for (const item of queue) {
    safely(() => readyFrame.command(item.id, item.args));
  }
}

function cleanupBgHost(pluginId) {
  const pid = String(pluginId || "");
  const bg = bgHosts.get(pid);
  if (!bg) return;
  bgHosts.delete(pid);
  if (bg.timer) clearTimeout(bg.timer);
  safely(() => bg.unmount());
  bg.hostEl?.remove();
}

function activatePluginInBackground(item) {
  const pid = item?.manifest?.id;
  if (!pid) return false;
  if (mainFramesFor(pid).length > 0) return true;
  if (bgHosts.has(pid)) return true;
  const hostEl = h("div", {
    class: "plugin-bg-host",
    "aria-hidden": "true",
    dataset: { pluginBg: pid },
  });
  document.body.appendChild(hostEl);
  let bgEntry = null;
  let ctl = null;
  const abortBg = () => {
    if (bgHosts.get(pid) !== bgEntry) return;
    pendingCommands.delete(pid);
    cleanupBgHost(pid);
  };
  const timer = setTimeout(() => {
    if (bgHosts.get(pid) === bgEntry && !ctl?.ready) abortBg();
  }, BG_ACTIVATION_TIMEOUT_MS);
  ctl = mountPluginFrame(hostEl, item, {
    frameKey: `bg:${pid}`,
    html: item.html,
    location: item.manifest.location || "main",
    showGrantBar: false,
    isStandalone: true,
    extraState: { background: true },
    onReady: () => {
      if (bgEntry?.timer) {
        clearTimeout(bgEntry.timer);
        bgEntry.timer = null;
      }
    },
    onError: () => abortBg(),
  });
  bgEntry = { hostEl, timer, unmount: () => ctl.unmount() };
  bgHosts.set(pid, bgEntry);
  return true;
}

function disposePluginScope(pluginId, { forget = false } = {}) {
  const pid = String(pluginId || "");
  if (forget) forgetPluginViews.add(pid);
  pendingCommands.delete(pid);
  cleanupBgHost(pid);
  if (activeMainWorkspace?.pluginId === pid) {
    const prev = activeMainWorkspace;
    activeMainWorkspace = null;
    safely(() => prev.unmount());
  }
  const scope = pluginScopes.get(pid);
  if (scope) {
    pluginScopes.delete(pid);
    scope.dispose();
  }
  if (forget) {
    for (const [vid, meta] of [...contributedCatalog.entries()]) {
      if (meta.plugin === pid) {
        contributedCatalog.delete(vid);
        unregisterView(vid, { forget: true });
      }
    }
    forgetPluginViews.delete(pid);
    syncViewCatalog();
  }
  closeAllSplitWorkspacesForPlugin(pid);
}

function ensurePluginScope(pluginId) {
  const pid = String(pluginId || "");
  let scope = pluginScopes.get(pid);
  if (!scope || scope.disposed) {
    scope = pluginRegistry.createScope(pid);
    pluginScopes.set(pid, scope);
  }
  return scope;
}

function dispatchCommandToFrame(viewId, commandId, args = [], pluginIdOverride = "") {
  const direct = frames.get(viewId);
  const pid = pluginIdOverride || direct?.pluginId || (String(viewId || "").startsWith("u-") ? String(viewId).slice(2).split(":")[0] : "");
  const item = userPluginItems.get(pid);
  const safeArgs = sanitizeCommandArgs(args, item ? grantedPermissionsFor(item) : (direct?.granted || []));
  // 1. Prefer any already-ready visible main/sidebar frame over background host (never send commands to slot iframes).
  const allMain = mainFramesFor(pid);
  const ready = (direct?.ready && !direct.isBackground && !direct.isSlot ? direct : null)
    || allMain.find((ctl) => ctl.ready && !ctl.isBackground)
    || allMain.find((ctl) => ctl.ready);
  if (ready) {
    safely(() => ready.command(commandId, safeArgs));
    return true;
  }
  // 2. Otherwise queue the command and auto-activate the plugin so first-click ALWAYS works!
  if (!item) return false;
  const queue = pendingCommands.get(pid) || [];
  while (queue.length >= MAX_PENDING_COMMANDS) queue.shift();
  queue.push({ id: commandId, args: safeArgs });
  pendingCommands.set(pid, queue);

  // If no main frame is booting yet, mount its workbench view if connected or spin up a lightweight bg host.
  if (allMain.length === 0) {
    const rec = registry.get(viewId);
    if (rec && rec.el && rec.el.isConnected) {
      mount(rec);
    } else {
      activatePluginInBackground(item);
    }
  }
  return true;
}

export function resolvePluginEntryHtml(item, entryPath = "") {
  const raw = String(entryPath || "").trim();
  const clean = normalizePluginEntryPath(raw);
  if (clean && item?.entries) {
    if (Object.prototype.hasOwnProperty.call(item.entries, clean)) return item.entries[clean];
    if (raw && raw !== clean && Object.prototype.hasOwnProperty.call(item.entries, raw)) return item.entries[raw];
  }
  return item?.html || "";
}

function createSlotRenderer(item, scope) {
  return (slot, slotCtx = {}) => {
    const html = resolvePluginEntryHtml(item, slot.entry);
    if (!html) return null;
    const mountId = ++slotMountSeq;
    const frameKey = `slot:${item.manifest.id}:${slot.target}:${mountId}`;
    const host = h("div", {
      class: "plugin-slot-frame-host",
      dataset: { pluginId: item.manifest.id, slotTarget: slot.target, slotMode: slot.mode },
    });
    const initialHeight = slot.height > 0 ? clampSlotHeight(slot.height) : 76;
    const ctl = mountPluginFrame(host, item, {
      frameKey,
      html,
      location: item.manifest.location || "main",
      showGrantBar: false,
      isStandalone: true,
      extraState: {
        slot: {
          target: slot.target,
          mode: slot.mode,
          component: slot.component || "",
          unitUid: slotCtx?.unit?.uid || "",
        },
      },
      onResize: (height) => {
        ctl.frame.style.height = `${clampSlotHeight(height)}px`;
      },
    });
    ctl.frame.classList.add("plugin-slot-frame");
    ctl.frame.style.height = `${initialHeight}px`;
    const cleanup = () => {
      delete host._arkPluginCleanup;
      ctl.unmount();
      host.remove();
    };
    scope.onDispose(cleanup);
    // Automatically release frame listeners if parent view re-renders and detaches the slot DOM.
    host._arkPluginCleanup = cleanup;
    return host;
  };
}

function registerContributedViews(item, scope) {
  const contrib = item.manifest?.contributes;
  const viewList = Array.isArray(contrib?.views) ? contrib.views : [];
  if (!viewList.length) return;
  const containers = Array.isArray(contrib?.viewsContainers) ? contrib.viewsContainers : [];
  const fallbackLoc = CONTAINERS.includes(item.manifest.location) ? item.manifest.location : "right";
  for (const v of viewList) {
    const vc = containers.find((c) => c.id === v.container) || null;
    const loc = vc && CONTAINERS.includes(vc.location) ? vc.location : fallbackLoc;
    const fullViewId = `u-${item.manifest.id}:${v.id}`;
    const html = resolvePluginEntryHtml(item, v.entry);
    let mountedCtl = null;
    const el = registerView({
      id: fullViewId,
      icon: vc?.icon || item.manifest.icon || "puzzle",
      title: () => v.name || v.id,
      tooltip: () => (vc?.title ? `${vc.title} · ${item.manifest.name}` : item.manifest.name),
      onShow: () => {
        if (!mountedCtl) {
          mountedCtl = mountPluginFrame(el, item, {
            frameKey: fullViewId,
            html,
            location: loc,
            showGrantBar: true,
            isStandalone: true,
            extraState: { view: v.id, container: v.container || "" },
          });
        } else {
          mountedCtl.refreshState("show");
        }
      },
    });
    contributedCatalog.set(fullViewId, {
      id: fullViewId,
      container: loc,
      icon: vc?.icon || item.manifest.icon || "puzzle",
      plugin: item.manifest.id,
    });
    scope.onDispose(() => {
      if (mountedCtl) {
        safely(() => mountedCtl.unmount());
        mountedCtl = null;
      }
      contributedCatalog.delete(fullViewId);
      unregisterView(fullViewId, { forget: forgetPluginViews.has(item.manifest.id) });
      syncViewCatalog();
    });
  }
  syncViewCatalog();
}

export function refreshOfficialPlugins() {
  syncStickyNotesPlugin(hostCtx);
  syncAutoResearchPlugin(hostCtx); syncFallbackChainPlugin(hostCtx);
  window.dispatchEvent(new CustomEvent(PLUGINS_CHANGED));
}

function currentUser() {
  return String(hostCtx?.S?.session?.user || "");
}

export async function loadUserPlugins() {
  const seq = ++loadPluginsSeq;
  for (const viewId of [...userViews]) unregisterViewPlugin(viewId);
  userViews.clear();
  for (const pid of [...pluginScopes.keys()]) {
    if (userPluginItems.has(pid)) disposePluginScope(pid);
  }
  userPluginItems.clear();
  syncStickyNotesPlugin(hostCtx);
  syncAutoResearchPlugin(hostCtx); syncFallbackChainPlugin(hostCtx);
  if (!userPluginsEnabled()) {
    if (seq !== loadPluginsSeq) return [];
    initialPluginsLoaded = true;
    window.dispatchEvent(new CustomEvent(PLUGINS_CHANGED));
    return [];
  }
  let records = [];
  try { records = await listPlugins(currentUser()); } catch { records = []; }
  if (seq !== loadPluginsSeq) return [];
  for (const item of records) {
    if (!item.enabled) continue;
    try {
      const pid = item.manifest.id;
      const viewId = pluginViewId(item.manifest);
      userPluginItems.set(pid, item);
      const scope = ensurePluginScope(pid);
      const renderSlot = createSlotRenderer(item, scope);
      scope.registerContributions(item.manifest, {
        executeCommand: (cmdId, ...args) => dispatchCommandToFrame(viewId, cmdId, args, pid),
        renderSlot,
      });
      registerPluginHomeWidgets(item, scope, { mountPluginFrame, resolvePluginEntryHtml, safely });
      if ((item.manifest.location === "main" || item.manifest.location === "top") && !(item.manifest.contributes?.navTabs?.length)) {
        scope.registerNavTab({ id: "main", title: pluginTitle(item.manifest, "en"), titles: item.manifest.titles, icon: item.manifest.icon, entry: item.manifest.entry });
      }
      if (CONTAINERS.includes(item.manifest.location)) {
        registerViewPlugin(item.manifest, sandboxAdapter(item));
        userViews.add(viewId);
      }
      registerContributedViews(item, scope);
      const act = Array.isArray(item.manifest.activationEvents) ? item.manifest.activationEvents : [];
      if (act.includes("onStartupFinished") || act.includes("*")) activatePluginInBackground(item);
    } catch (err) {
      console.error("[ark plugin]", item.manifest?.id, err);
    }
  }
  initialPluginsLoaded = true;
  window.dispatchEvent(new CustomEvent(PLUGINS_CHANGED));
  return records;
}

// ------------------------------------------------ P1 host extension queries

export function getPluginWhenContext(unitOverride = null) {
  const S = hostCtx?.S || {};
  const unit = unitOverride || S.detail || (S.units || []).find((u) => u.id === S.selectedId) || null;
  return {
    inspectorOpen: Boolean(S.drawerOpen),
    unitType: String(unit?.type || ""),
    unitStatus: String(unit?.status || ""),
    unitUid: String(unit?.uid || ""),
    view: String(S.tab || ""),
    tab: String(S.tab || ""),
    layoutMode: shellActive() ? "workbench" : "classic",
    theme: document.documentElement.dataset.theme === "dark" ? "dark" : "light",
    lang: getLang(),
  };
}
setPluginMenuContextProvider(() => getPluginWhenContext());

export function pluginPaletteCommands() {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const ctxObj = getPluginWhenContext();
  return pluginRegistry.getCommands(ctxObj).map((cmd) => ({
    id: `plugin:${cmd.id}`,
    label: cmd.title,
    cat: cmd.category || t("plugins.title"),
    run: () => pluginRegistry.executeCommand(cmd.id),
  }));
}

export function pluginInspectorTitleActions(unit) {
  return pluginTitleActions("inspector/title", unit ? {
    unitType: String(unit.type || ""),
    unitStatus: String(unit.status || ""),
    unitUid: String(unit.uid || ""),
  } : null, unit, { className: "icon-btn plugin-inspector-action" });
}

export function pluginInspectorSlots(target, unit) {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const ctxObj = getPluginWhenContext(unit);
  const matching = pluginRegistry.getSlots(target, ctxObj);
  if (!matching.length) return [];
  const out = [];
  for (const slot of matching) {
    let el = null;
    if (typeof slot.render === "function") {
      el = safely(() => slot.render({ ctx: hostCtx, unit, target }));
    }
    if (!el) continue;
    if (slot.bare) {
      out.push({ mode: slot.mode, el });
      continue;
    }
    const wrap = h("div", {
      class: "plugin-slot-mount",
      dataset: { pluginId: slot.pluginId, slotTarget: target, slotMode: slot.mode },
    }, el);
    out.push({ mode: slot.mode, el: wrap });
  }
  return out;
}

export function pluginSessionComposerModeControl(session, opts = {}, ctxOverride = null) {
  if (!pluginRegistry.hasActiveExtensions()) return null;
  const matching = pluginRegistry.getSlots("session/composerMode", getPluginWhenContext());
  for (const slot of matching) {
    if (typeof slot.render !== "function") continue;
    const el = safely(() => slot.render({ ctx: ctxOverride || hostCtx, session, opts, target: "session/composerMode" }));
    if (el) return el;
  }
  return null;
}

export function pluginSessionDetailsSlots(session, ctxOverride = null) {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const matching = pluginRegistry.getSlots("session/details", getPluginWhenContext());
  const out = [];
  for (const slot of matching) {
    if (typeof slot.render !== "function") continue;
    const el = safely(() => slot.render({ ctx: ctxOverride || hostCtx, session, target: "session/details" }));
    if (el) out.push(el);
  }
  return out;
}

export function pluginTaskLaunchActions(getTask, ctxOverride = null) {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const matching = pluginRegistry.getSlots("tasks/launchAction", getPluginWhenContext());
  const out = [];
  for (const slot of matching) {
    if (typeof slot.render !== "function") continue;
    const action = safely(() => slot.render({ ctx: ctxOverride || hostCtx, getTask, target: "tasks/launchAction" }));
    if (action) out.push(action);
  }
  return out;
}

export function pluginMainSlots(target, ctxOverride = null) {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const ctxObj = getPluginWhenContext();
  const matching = pluginRegistry.getSlots(target, ctxObj);
  if (!matching.length) return [];
  const out = [];
  for (const slot of matching) {
    let el = null;
    if (typeof slot.render === "function") {
      el = safely(() => slot.render({ ctx: ctxOverride || hostCtx, unit: hostCtx?.S?.detail || null, target }));
    }
    if (!el) continue;
    const wrap = h("div", {
      class: "plugin-slot-mount plugin-main-slot",
      dataset: { pluginId: slot.pluginId, slotTarget: target, slotMode: slot.mode },
    }, el);
    out.push({ mode: slot.mode, el: wrap });
  }
  return out;
}

export function pluginNavTabTitle(tab, lang = getLang()) {
  if (!tab) return "";
  const titles = tab.titles || {};
  const base = String(lang || "en").split("-")[0];
  return titles[lang] || titles[base] || titles.en || tab.title || Object.values(titles)[0] || tab.id || "";
}

export function pluginNavTabs() {
  if (!pluginRegistry.hasActiveExtensions()) return [];
  const ctxObj = getPluginWhenContext();
  return pluginRegistry.getNavTabs(ctxObj);
}

export function resolvePluginNavTab(pluginId, tabId = "") {
  const pid = String(pluginId || "");
  if (!pid) return null;
  const tabs = pluginRegistry.getNavTabs().filter((item) => item.pluginId === pid);
  if (!tabs.length) return null;
  if (tabId) return tabs.find((item) => item.id === tabId) || null;
  return tabs[0];
}

export function unmountPluginMainWorkspace() {
  if (!activeMainWorkspace) return;
  const prev = activeMainWorkspace;
  activeMainWorkspace = null;
  safely(() => prev.unmount());
}

export function mountPluginMainWorkspace(container, pluginId, tabId = "") {
  unmountPluginMainWorkspace();
  const tab = resolvePluginNavTab(pluginId, tabId);
  const item = tab ? userPluginItems.get(tab.pluginId) : null;
  if (!tab || !item) return null;
  const html = resolvePluginEntryHtml(item, tab.entry);
  const stage = h("div", {
    class: "plugin-main-stage",
    dataset: { pluginId: item.manifest.id, pluginTab: tab.id },
  });
  container.appendChild(stage);
  const ctl = mountPluginFrame(stage, item, {
    frameKey: `main:${item.manifest.id}:${tab.id}`,
    html,
    location: item.manifest.location || "main",
    showGrantBar: true,
    isStandalone: true,
    extraState: {
      visible: true,
      navTab: { id: tab.id, title: pluginNavTabTitle(tab, getLang()) },
    },
  });
  const unmount = () => {
    ctl.unmount();
    stage.remove();
  };
  activeMainWorkspace = { pluginId: item.manifest.id, tabId: tab.id, unmount };
  return { unmount, tab, item };
}

export function pluginKeyDown(event) {
  if (!pluginRegistry.hasActiveExtensions()) return false;
  const target = event?.target;
  const typing = Boolean(target && (["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable));
  const isMac = /mac/i.test(String(globalThis.navigator?.platform || globalThis.navigator?.userAgent || ""));
  const ctxObj = getPluginWhenContext();
  const bindings = pluginRegistry.getKeybindings(ctxObj);
  for (const kb of bindings) {
    const rawCombo = isMac && kb.mac ? kb.mac : kb.key;
    if (typing && !hasModifierShortcut(rawCombo)) continue;
    if (matchesKeybinding(event, kb, { isMac })) {
      event.preventDefault();
      pluginRegistry.executeCommand(kb.command);
      return true;
    }
  }
  return false;
}

// ----------------------------------------------------- the sandbox adapter
const FRAME_PATH = "plugin-frame.html";

function randomChannel() {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// node:write session grants (until reload or project switch; revocable from
// the bar above the plugin's view), the plugins' key/value data, and event
// subscriptions per plugin frame (keyed by view id).
export const writeGrants = createWriteGrants();
const pluginStorage = createPluginStorage(pluginDataBackend);
const frames = new Map();
const pluginEvents = createEventHub({ deliver: (key, event, data) => frames.get(key)?.event(event, data) });

// Removing a plugin drops what it stored (every project).
export function forgetPluginData(user, pluginId) {
  return pluginStorage.forget(String(user || ""), pluginId);
}

const projectId = () => String(hostCtx?.S?.project?.id || "");
const fail = (code, reason = "") => Object.assign(new Error(code), { code, ...(reason ? { reason } : {}) });

// Errors the frame may see: a fixed code and, for server refusals, the
// server's short message (never headers, tokens or stack traces).
const REPLY_CODES = ["declined", "busy", "quota_exceeded", "not_found", "forbidden", "not_configured", "rate_limited", "too_large", "bad_params", "failed"];
function replyError(err) {
  let code = REPLY_CODES.includes(err?.code) ? err.code : "failed";
  if (err?.status === 404) code = "not_found";
  else if (err?.status === 403 || err?.status === 401) code = "forbidden";
  else if (err?.status === 429) code = "rate_limited";
  else if (err?.code === "AI_NOT_CONFIGURED") code = "not_configured";
  const message = String(err?.reason || (err?.status ? err.serverMessage || err.message : "") || "").slice(0, 300);
  return { code, message };
}

// A confirmation must not be clicked by accident when it appears under the
// pointer: its buttons (other than Cancel) wait a moment.
function armDialog() {
  const foot = document.querySelector("#overlay-root .modal-backdrop:last-child .modal-foot");
  const buttons = [...(foot?.querySelectorAll("button:not(.ghost)") || [])];
  for (const button of buttons) button.disabled = true;
  setTimeout(() => { for (const button of buttons) button.disabled = false; }, 600);
}

// A plugin never replaces a dialog that is already open (the user's own
// work, or the plugin's previous question): the call is refused as "busy".
function askDialog({ title, body, actions }) {
  if (document.querySelector("#overlay-root .modal-backdrop")) return Promise.reject(fail("busy"));
  return new Promise((resolve) => {
    let done = false;
    const finish = (value) => { if (!done) { done = true; resolve(value); } };
    openModal({
      title, body, onClose: () => finish(null),
      actions: [{ label: t("action.cancel"), ghost: true, onClick: () => finish(null) },
        ...actions.map((action) => ({ label: action.label, primary: action.primary, onClick: () => finish(action.value) }))],
    });
    armDialog();
  });
}

const askedBy = (plugin) => h("p", { class: "plugin-ask-by" }, icon("puzzle", "sm"),
  h("span", null, t("plugins.ask_by", { name: plugin.name, version: plugin.version })));

function askComment(plugin, params) {
  return askDialog({
    title: t("plugins.comment_confirm_title"),
    body: h("div", { class: "plugin-ask" }, askedBy(plugin),
      h("p", null, t("plugins.comment_confirm_to", { uid: params.uid })),
      h("pre", { class: "plugin-ask-text" }, params.body.slice(0, 1200))),
    actions: [{ label: t("plugins.comment_post"), primary: true, value: true }],
  });
}

function askWrite(plugin, ops) {
  const summary = summarizeWriteOps(ops);
  const lines = summary.lines.slice(0, 30);
  return askDialog({
    title: t("plugins.write.title", { name: plugin.name }),
    body: h("div", { class: "plugin-ask" }, askedBy(plugin),
      h("p", { class: "plugin-ask-headline" }, summary.headline.map((item) => t(item.key, item.vars)).join(" · ")),
      h("ul", { class: "plugin-ask-lines" }, ...lines.map((item) => h("li", null, t(item.key, item.vars))),
        summary.lines.length > lines.length ? h("li", { class: "muted" }, t("plugins.write.more", { n: summary.lines.length - lines.length })) : null),
      h("div", { class: "settings-note" }, icon("shield", "sm"), h("div", null, t("plugins.write.note")))),
    actions: [
      { label: t("plugins.write.allow_session"), value: "session" },
      { label: t("plugins.write.allow_once"), primary: true, value: "once" },
    ],
  });
}

function askLink(plugin, params) {
  return askDialog({
    title: t("plugins.link.title"),
    body: h("div", { class: "plugin-ask" }, askedBy(plugin),
      h("p", null, t("plugins.link.lead")),
      h("p", { class: "plugin-ask-host" }, params.host),
      h("pre", { class: "plugin-ask-text" }, params.url)),
    actions: [{ label: t("plugins.link.open"), primary: true, value: true }],
  });
}

async function copyText(value) {
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch { /* the frame has the focus: fall back to a hidden textarea */ }
  const active = document.activeElement;
  const area = h("textarea", { readonly: true, style: { position: "fixed", left: "-9999px", top: "0", opacity: "0" } });
  area.value = value;
  document.body.appendChild(area);
  area.select();
  let ok = false;
  try { ok = document.execCommand("copy"); } catch { ok = false; }
  area.remove();
  active?.focus?.();
  if (!ok) throw fail("failed", "clipboard");
  return true;
}

// The selected node with body, media and links (the inspector's detail has
// them; a list row is completed from GET /api/units/{uid}).
async function selectedDetail(record) {
  const unit = hostState(record).selection;
  if (!unit?.uid) return null;
  if (unit.body !== undefined && Array.isArray(unit.links_in) && Array.isArray(unit.media)) return unit;
  try { const data = await api.unit(unit.uid); return data.unit || data; } catch { return unit; }
}

// The host side of the bridge: what each allowed method does.
// handler(record, params, plugin): plugin = { id, name, version, granted, viewId, storage() }.
const HANDLERS = {
  "selection.get": async (record) => publicNodeDetail(await selectedDetail(record), publicNode),
  "media.get": async (record, params, plugin) => {
    // Without graph:read only the selected node's media.
    if (!plugin.granted.includes("graph:read")) {
      const unit = await selectedDetail(record);
      if (!(unit?.media || []).some((item) => Number(item.id) === params.id)) throw fail("not_found");
    }
    const response = await fetch(authenticatedUrl(`/api/media/${params.id}/raw`), { credentials: "same-origin" });
    if (!response.ok) throw fail(response.status === 404 ? "not_found" : "failed");
    if (Number(response.headers.get("Content-Length") || 0) > MAX_MEDIA_BYTES) throw fail("too_large");
    const blob = await response.blob();
    if (blob.size > MAX_MEDIA_BYTES) throw fail("too_large");
    // A Blob is copied into the frame; the SDK makes a blob: URL in the
    // frame's own (opaque) origin.  No ARK URL or cookie is handed over.
    return { blob, type: blob.type, size: blob.size };
  },
  "graph.snapshot": () => api.graphSnapshot().then((data) => publicGraph(data)),
  "node.get": async (record, params) => {
    const data = await api.unit(params.uid || params.id);
    return publicNodeDetail(data.unit || data, publicNode);
  },
  "nodes.search": async (record, params) => {
    const data = await api.searchNodes({ q: params.q, limit: params.limit, ...(params.type ? { types: params.type } : {}) });
    return {
      query: params.q,
      nodes: (data?.nodes || []).slice(0, params.limit).map((node) => ({
        ...publicNode(node), match: String(node.matches?.[0]?.text || "").slice(0, 300),
      })),
    };
  },
  "topics.list": async () => {
    const data = await api.topics();
    return { topics: (data?.items || []).map((topic) => publicNode(topic)) };
  },
  "topic.members": async (record, params) => {
    const data = await api.topic(params.uid);
    return { topic: publicNode(data?.topic), members: (data?.members || []).slice(0, 5000).map((unit) => publicNode(unit)) };
  },
  "events.subscribe": (record, params, plugin) => ({ events: pluginEvents.subscribe(plugin.viewId, params.events) }),
  "events.unsubscribe": (record, params, plugin) => ({ events: pluginEvents.unsubscribe(plugin.viewId, params.events) }),
  "project.get": () => {
    const S = hostCtx?.S || {};
    return {
      project: { id: projectId(), name: String(S.project?.name || "") },
      user: { name: String(S.session?.user || ""), role: String(S.session?.role || ""), permission: String(S.session?.project_permission || "") },
      theme: readPublicTheme(),
      lang: getLang(),
    };
  },
  "storage.get": (record, params, plugin) => plugin.storage().get(params.key),
  "storage.set": (record, params, plugin) => plugin.storage().set(params.key, params.json),
  "storage.remove": (record, params, plugin) => plugin.storage().remove(params.key),
  "storage.keys": (record, params, plugin) => plugin.storage().keys(),
  "storage.clear": (record, params, plugin) => plugin.storage().clear(),
  "node.open": (record, params) => {
    if (params.target === "map") hostCtx?.showOnMap?.(params.uid);
    else if (params.target === "editor") hostCtx?.openUnitInEditor?.({ uid: params.uid });
    else hostCtx?.openUnit?.(params.uid);
    return true;
  },
  notify: (record, params, plugin) => {
    toast(t("plugins.notify", { name: plugin.name, message: params.message }), params.kind === "info" ? "" : params.kind);
    return true;
  },
  "clipboard.write": (record, params) => copyText(params.text),
  "comment.create": async (record, params, plugin) => {
    if (!(await askComment(plugin, params))) throw fail("declined");
    const body = `${params.body}\n\n${t("plugins.comment_via", { name: plugin.name })}`;
    const data = await pluginRequest(plugin.id, `/api/units/${encodeURIComponent(params.uid)}/comments`, { method: "POST", body: { body, kind: "comment" } });
    return { id: data?.comment?.id ?? data?.id ?? null };
  },
  "nodes.write": async (record, params, plugin) => {
    const grant = await authorizeWrite({ grants: writeGrants, pluginId: plugin.id, project: projectId(), ask: () => askWrite(plugin, params.ops) });
    const result = await applyWriteOps(params.ops, (kind, payload) => {
      if (kind === "create") return pluginRequest(plugin.id, "/api/units", { method: "POST", body: payload });
      if (kind === "update") return pluginRequest(plugin.id, `/api/units/${encodeURIComponent(payload.uid)}`, { method: "PATCH", body: payload.fields });
      if (kind === "link") return pluginRequest(plugin.id, "/api/links", { method: "POST", body: payload });
      return pluginRequest(plugin.id, `/api/links/${encodeURIComponent(payload.id)}`, { method: "DELETE" });
    });
    const applied = result.results.filter((item) => item.ok).length;
    if (applied) {
      toast(t(result.ok ? "plugins.write.done" : "plugins.write.partial", { name: plugin.name, n: applied }), result.ok ? "ok" : "err");
      hostCtx?.refresh?.();
    }
    return { ...result, grant };
  },
  "link.open": async (record, params, plugin) => {
    if (!(await askLink(plugin, params))) throw fail("declined");
    window.open(params.url, "_blank", "noopener,noreferrer");
    return true;
  },
  "ai.chat": async (record, params, plugin) => {
    const data = await pluginRequest(plugin.id, "/api/plugins/ai/chat", { method: "POST", body: { plugin: plugin.id, ...params } });
    return { message: String(data?.message || ""), proposals: data?.proposals || [], reads: data?.reads || [], model: String(data?.model || "") };
  },
  // Plugin Platform v2 (P0 / D-0116): install-time granted comments & review APIs (no runtime confirmation popups).
  "comments:list": async (record, params) => {
    const data = await apiFor(hostCtx).unit(params.uid || params.id);
    const unit = data?.unit || data;
    return { uid: String(unit?.uid || params.uid || ""), comments: publicComments(unit?.comments) };
  },
  "comments:add": async (record, params, plugin) => {
    const client = apiFor(hostCtx);
    const payload = { body: params.body, kind: params.kind };
    if (params.reply_to !== undefined) payload.reply_to = params.reply_to;
    const data = await client.addComment(params.uid, payload);
    const fresh = Array.isArray(data?.comments) ? data.comments : [];
    if (hostCtx?.S?.detail?.uid === params.uid && fresh.length) hostCtx.S.detail.comments = fresh;
    window.dispatchEvent(new CustomEvent("ark:comments-changed", {
      detail: { uid: params.uid, comments: fresh, origin: "plugin", pluginId: plugin.id },
    }));
    if (hostCtx?.applyProject && (hostCtx.S?.needsYou || []).some((item) => item.uid === params.uid)) {
      client.project().then((proj) => hostCtx.applyProject(proj, { render: false })).catch(() => {});
    }
    return { id: data?.comment?.id ?? data?.id ?? null, comments: publicComments(fresh) };
  },
  "comments:resolve": async (record, params, plugin) => {
    const client = apiFor(hostCtx);
    const data = await client.resolveComment(params.uid, params.commentId, params.resolved);
    const fresh = Array.isArray(data?.comments) ? data.comments : [];
    if (hostCtx?.S?.detail?.uid === params.uid && fresh.length) hostCtx.S.detail.comments = fresh;
    window.dispatchEvent(new CustomEvent("ark:comments-changed", {
      detail: { uid: params.uid, comments: fresh, origin: "plugin", pluginId: plugin.id },
    }));
    return { id: params.commentId, resolved: params.resolved, comments: publicComments(fresh) };
  },
  "review:get": async (record, params) => {
    const data = await apiFor(hostCtx).unitReview(params.uid || params.id);
    return publicReview(data);
  },
  "review:decide": async (record, params, plugin) => {
    const client = apiFor(hostCtx);
    const unitResp = await client.unit(params.uid);
    const unit = unitResp?.unit || unitResp || {};
    const commentKind = params.action === "accept" ? "accepted"
      : params.action === "send_back" ? "sent_back" : "decided";
    const nextStatus = params.action === "accept" ? reviewAcceptStatus(unit)
      : params.action === "send_back" ? reviewSendBackStatus(unit) : "done";
    let comments = null;
    if (params.note) {
      const added = await client.addComment(params.uid, { body: params.note, kind: commentKind });
      comments = Array.isArray(added?.comments) ? added.comments : null;
    }
    await client.updateUnit(params.uid, { status: nextStatus });
    if (hostCtx?.S?.detail?.uid === params.uid) {
      hostCtx.S.detail.status = nextStatus;
      if (comments) hostCtx.S.detail.comments = comments;
    }
    if (comments) {
      window.dispatchEvent(new CustomEvent("ark:comments-changed", {
        detail: { uid: params.uid, comments, origin: "plugin", pluginId: plugin.id },
      }));
    }
    if (hostCtx) refreshNeeds(hostCtx).catch(() => {});
    window.dispatchEvent(new CustomEvent("ark:review-changed", {
      detail: { uid: params.uid, action: params.action, status: nextStatus, origin: "plugin", pluginId: plugin.id },
    }));
    return { uid: params.uid, action: params.action, status: nextStatus, ok: true };
  },
  // Plugin Platform v2 (P1 / T-0289, D-0121): commands, statusBar, config, split layout & view split.
  "commands.register": (record, params, plugin) => {
    const scope = ensurePluginScope(plugin.id);
    scope.registerCommand({
      id: params.id,
      title: params.title,
      icon: params.icon || "",
      category: params.category || plugin.name,
      when: params.when || "",
      handler: (...args) => dispatchCommandToFrame(plugin.viewId, params.id, args, plugin.id),
    });
    return { id: params.id, ok: true };
  },
  "commands.execute": (record, params) => {
    const ran = pluginRegistry.executeCommand(params.id, ...(params.args || []));
    return { id: params.id, ok: Boolean(ran) };
  },
  "statusbar.set": (record, params, plugin) => {
    const scope = ensurePluginScope(plugin.id);
    if (params.remove) {
      // Disposing only this statusBar item by re-registering/removing via registry snapshot is handled cleanly:
      const existing = pluginRegistry.getStatusBarItems().find((s) => s.pluginId === plugin.id && s.id === params.id);
      if (existing) scope.registerStatusBar({ ...existing, text: "", when: "false" });
      return { id: params.id, removed: true };
    }
    scope.registerStatusBar({
      id: params.id,
      text: params.text,
      tooltip: params.tooltip || "",
      command: params.command || "",
      alignment: params.alignment || "right",
      priority: params.priority || 0,
      when: params.when || "",
    });
    return { id: params.id, ok: true };
  },
  "config.get": (record, params, plugin) => {
    const schema = pluginRegistry.getConfigSchema(plugin.id);
    return params.key ? getPluginConfigValue(plugin.id, params.key, schema) : loadPluginConfig(plugin.id, schema);
  },
  "config.set": (record, params, plugin) => {
    const schema = pluginRegistry.getConfigSchema(plugin.id);
    const value = setPluginConfigValue(plugin.id, params.key, params.value, schema);
    const all = loadPluginConfig(plugin.id, schema);
    window.dispatchEvent(new CustomEvent(PLUGIN_CONFIG_CHANGED, {
      detail: { pluginId: plugin.id, key: params.key, value, all },
    }));
    return { key: params.key, value, ok: true };
  },
  "ui.split.open": async (record, params, plugin) => {
    const valid = validateSplitTree(params.tree);
    if (!valid.ok) throw fail("bad_params", valid.errors[0] || "invalid split tree");
    let unit = hostCtx?.S?.detail || null;
    if (params.unit && params.unit !== unit?.uid) {
      try { const data = await apiFor(hostCtx).unit(params.unit); unit = data?.unit || data || unit; } catch { /* fallback */ }
    }
    const ws = openSplitWorkspace({
      id: `${plugin.id}:${params.id}`,
      title: params.title || plugin.name,
      tree: params.tree,
      defaultTree: params.tree,
      unit,
      ctx: hostCtx,
      pluginId: plugin.id,
    });
    return { id: ws.id, ok: true };
  },
  "ui.split.close": (record, params, plugin) => {
    const opts = { pluginId: plugin.id };
    const ok = params.id
      ? (closeSplitWorkspace(`${plugin.id}:${params.id}`, opts) || closeSplitWorkspace(params.id, opts))
      : closeSplitWorkspace("", opts);
    return { ok: Boolean(ok) };
  },
  "views.split": (record, params, plugin) => {
    const targetViewId = params.viewId || plugin.viewId;
    const ok = splitViewInWorkbench(targetViewId, { direction: params.direction });
    return { viewId: targetViewId, ok };
  },
};

// The bar above a plugin's view while it may write without asking (drawn by
// ARK, outside the frame, so the plugin cannot hide or fake it).
function grantBar(plugin) {
  const bar = h("div", { class: "plugin-grant-bar", hidden: true, role: "status" },
    icon("pen", "sm"), h("span", null, t("plugins.write.session_on")),
    h("button", { class: "ghost-btn sm", type: "button", onclick: () => {
      writeGrants.revoke(plugin.id);
      toast(t("plugins.write.revoked", { name: plugin.name }), "ok");
    } }, t("plugins.write.revoke")));
  const sync = () => { bar.hidden = !writeGrants.has(plugin.id, projectId()); };
  return { bar, sync };
}

function mountPluginFrame(container, item, {
  frameKey,
  html,
  location = "",
  showGrantBar = true,
  isStandalone = false,
  extraState = {},
  onResize = null,
  onReady = null,
  onError = null,
} = {}) {
  const granted = grantedPermissionsFor(item);
  const viewId = pluginViewId(item.manifest);
  const key = frameKey || viewId;
  const isBackground = Boolean(extraState?.background);
  const isSlot = Boolean(extraState?.slot || extraState?.homeWidget);
  if (!isBackground && !isSlot && (!extraState?.view || !html || html === item.html)) cleanupBgHost(item.manifest.id);
  const plugin = {
    id: item.manifest.id, name: item.manifest.name, version: item.manifest.version, granted, viewId: key,
    storage: () => pluginStorage.scope(currentUser(), item.manifest.id, projectId()),
  };
  let channel = "";
  let loaded = false;
  let ready = false;
  let unmounted = false;
  const allow = createRateLimits();
  const syntheticRecord = () => registry.get(viewId) || { viewId: key, manifest: { ...item.manifest, location: location || item.manifest.location } };
  const buildState = (override = null) => {
    const rec = syntheticRecord();
    const base = override || hostState(rec);
    const filtered = pluginState({ ...base, ...(extraState.visible !== undefined ? { visible: extraState.visible } : {}) }, granted);
    if (extraState && Object.keys(extraState).length) {
      if (extraState.slot) filtered.slot = extraState.slot;
      if (extraState.homeWidget) filtered.homeWidget = extraState.homeWidget;
      if (extraState.navTab) filtered.navTab = extraState.navTab;
      if (extraState.view) filtered.view = extraState.view;
      if (extraState.container) filtered.container = extraState.container;
      if (extraState.background) filtered.background = true;
    }
    return filtered;
  };
  const send = (message) => frame?.contentWindow?.postMessage({ ...message, channel }, "*");
  const eventData = (event, data) => {
    if (event === "config:changed") return data || {};
    if (event === "graph") return granted.includes("graph:read") ? data : {};
    if (event === "comments:changed") {
      return granted.includes("comments:read")
        ? { uid: data?.uid || null, comments: Array.isArray(data?.comments) ? data.comments : [] }
        : {};
    }
    if (event === "review:changed") {
      return granted.includes("review:read")
        ? { uid: data?.uid || null, action: String(data?.action || ""), status: String(data?.status || "") }
        : {};
    }
    if (event === "selection") {
      const unit = hostState(syntheticRecord()).selection;
      return granted.includes("selection:read") ? { uid: unit?.uid || null } : {};
    }
    return granted.includes("project:read") ? { id: projectId(), name: String(hostCtx?.S?.project?.name || "") } : {};
  };

  let bar = null;
  let stopGrants = null;
  if (showGrantBar) {
    const grant = grantBar(plugin);
    bar = grant.bar;
    stopGrants = writeGrants.onChange((id) => { if (id === plugin.id) grant.sync(); });
    grant.sync();
  }
  const frame = h("iframe", {
    class: "plugin-frame", title: item.manifest.name, src: FRAME_PATH,
    sandbox: "allow-scripts", referrerpolicy: "no-referrer",
  });
  const ctl = {
    pluginId: plugin.id,
    granted,
    frame,
    isStandalone,
    isBackground,
    isSlot,
    get ready() { return ready; },
    event(event, data, { force = false } = {}) {
      if (loaded && (force || ready)) safely(() => send({ type: "ark-plugin-event", event, data: eventData(event, data) }));
    },
    command(id, args = []) {
      if (!loaded) return;
      const safeArgs = sanitizeCommandArgs(args, granted);
      safely(() => send({ type: "ark-plugin-command", id, args: safeArgs }));
    },
    refreshState(reason = "") {
      if (!loaded) return;
      safely(() => send({ type: "ark-plugin-update", state: { ...buildState(), ...(reason ? { reason } : {}) } }));
    },
    update(state) {
      if (!loaded) return;
      safely(() => send({ type: "ark-plugin-update", state: buildState(state) }));
    },
    unmount() {
      if (unmounted) return;
      unmounted = true;
      safely(() => send({ type: "ark-plugin-unmount" }));
      window.removeEventListener("message", listener);
      frame.removeEventListener("error", onFrameError);
      pluginEvents.drop(key);
      if (frames.get(key) === ctl) frames.delete(key);
      stopGrants?.();
      bar?.remove();
      frame.remove();
    },
  };
  frames.set(key, ctl);

  const onFrameError = () => {
    if (unmounted) return;
    if (typeof onError === "function") safely(onError);
    else if (!isSlot && mainFramesFor(plugin.id).every((f) => !f.ready)) pendingCommands.delete(plugin.id);
  };
  frame.addEventListener("error", onFrameError);

  const listener = async (event) => {
    if (unmounted || !frame || event.source !== frame.contentWindow) return;
    const data = event.data;
    if (data?.type === "ark-plugin-frame") {
      channel = randomChannel();
      loaded = true;
      ready = false;
      pluginEvents.drop(key);
      frame.contentWindow.postMessage({
        type: "ark-plugin-load", channel, html: html || item.html, granted,
        manifest: {
          id: item.manifest.id, name: item.manifest.name, version: item.manifest.version,
          ...(Array.isArray(item.manifest.hide_sections) && item.manifest.hide_sections.length
            ? { hide_sections: item.manifest.hide_sections.slice() } : {}),
        },
        state: buildState(),
      }, "*");
      return;
    }
    if (data?.channel !== channel) return;
    if (data.type === "ark-plugin-ready") {
      ready = true;
      if (typeof onReady === "function") safely(onReady);
      safely(() => send({ type: "ark-plugin-update", state: buildState() }));
      if (!ctl.isSlot) flushPendingCommands(plugin.id);
      return;
    }
    if (data.type === "ark-plugin-escape") {
      if (!ctl.isBackground && document.activeElement === frame) {
        window.dispatchEvent(new CustomEvent("ark:split-escape", { detail: { pluginId: plugin.id } }));
      }
      return;
    }
    if (data.type === "ark-plugin-resize") {
      if (typeof onResize === "function" && Number.isFinite(Number(data.height))) {
        onResize(Number(data.height));
      }
      return;
    }
    if (data.type !== "ark-plugin-call") return;
    let size = 0;
    try { size = JSON.stringify(data).length; } catch { size = Infinity; }
    const gate = allow("calls") ? gateRequest(data, { granted, channel, size }) : { ok: false, id: Number.isInteger(data.id) ? data.id : null, code: "rate_limited" };
    if (gate.ok && gate.bucket && !allow(gate.bucket)) Object.assign(gate, { ok: false, code: "rate_limited" });
    if (!gate.ok) { if (gate.id !== null) send({ type: "ark-plugin-reply", id: gate.id, ok: false, error: gate.code }); return; }
    try {
      const result = await HANDLERS[gate.method](syntheticRecord(), gate.params, plugin);
      send({ type: "ark-plugin-reply", id: gate.id, ok: true, result: result ?? null });
    } catch (err) {
      const { code, message } = replyError(err);
      send({ type: "ark-plugin-reply", id: gate.id, ok: false, error: code, message });
    }
  };
  window.addEventListener("message", listener);
  container.classList.add("plugin-view");
  if (bar) container.append(bar, frame);
  else container.append(frame);
  return ctl;
}

function sandboxAdapter(item) {
  const viewId = pluginViewId(item.manifest);
  let ctl = null;
  return {
    mount(container) {
      ctl = mountPluginFrame(container, item, {
        frameKey: viewId,
        html: item.html,
        location: item.manifest.location,
        showGrantBar: true,
        isStandalone: false,
      });
    },
    update(state) {
      ctl?.update(state);
    },
    unmount() {
      ctl?.unmount();
      ctl = null;
    },
  };
}
