// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings > This device > Plugins: official plugins (built-in views first,
// optional official plugins at the end), user view plugins (sandboxed in
// plugin-host.js / plugin-store.js), and `#/settings/plugins/<pluginId>` detail
// sub-view (T-1066 / D-0911 / T-1081).

import { h, clear } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { toast, openModal, confirmDialog } from "./components.js";
import { BUILTIN_MANIFESTS, PLUGIN_PERMISSIONS, pluginTitle, pluginViewId, confirmMode } from "./view-plugins.js";
import { BundleError, parseTextBundle, parseZipBundle, browserInflate } from "./plugin-bundle.js";
import { listPlugins, savePlugin, removePlugin, userPluginsEnabled, setUserPluginsEnabled, persistent } from "./plugin-store.js";
import { loadUserPlugins, unregisterViewPlugin, forgetPluginData, writeGrants, refreshOfficialPlugins, PLUGINS_CHANGED } from "./plugin-host.js";
import { pluginRegistry } from "./plugin-core.js";
import {
  AUTO_RESEARCH_PLUGIN_ID,
  FALLBACK_CHAIN_PLUGIN_ID,
  GIT_GRAPH_PLUGIN_ID,
  STICKY_NOTES_PLUGIN_ID,
  canonicalPluginId,
  getOfficialPluginSchema,
  parsePluginSettingsHash,
  pluginSettingsHash,
  readPluginConfigOverrides,
  setOfficialPluginEnabled,
} from "./plugin-configs.js";
import { renderPluginDetailView, renderPluginNotFoundView } from "./plugin-settings-ui.js";
import { GIT_GRAPH_VIEW_ID, isGitGraphEnabled } from "./git-graph-model.js";
import { setGitGraphPluginEnabled } from "./git-graph-plugin.js";
import { STICKY_PLUGIN_ID, isStickyNotesEnabled, setStickyNotesEnabled } from "./plugin-sticky-notes.js";
import { isAutoResearchEnabled, setAutoResearchEnabled } from "./plugin-auto-research.js";
import { isFallbackChainEnabled, setFallbackChainEnabled } from "./plugin-fallback-chain.js";

// Declarative descriptors for official optional plugins rendered in both the
// list view and `#/settings/plugins/<pluginId>` detail route (T-1127).
const OFFICIAL_OPTIONAL_PLUGINS = Object.freeze([
  Object.freeze({
    id: AUTO_RESEARCH_PLUGIN_ID,
    rawId: AUTO_RESEARCH_PLUGIN_ID,
    iconName: "activity",
    version: "1.0.0",
    title: () => t("plugins.auto_research.title"),
    location: () => t("plugins.auto_research.location"),
    description: () => t("plugins.auto_research.desc"),
    permissions: Object.freeze(["selection:read", "commands:register"]),
    isEnabled: () => isAutoResearchEnabled(),
    toggleAttrs: () => ({ "data-official-plugin-toggle": AUTO_RESEARCH_PLUGIN_ID }),
    onToggle: (_ctx, on) => {
      setAutoResearchEnabled(on);
      setOfficialPluginEnabled(AUTO_RESEARCH_PLUGIN_ID, on);
      refreshOfficialPlugins();
      toast(t(on ? "plugins.auto_research.enabled_toast" : "plugins.auto_research.disabled_toast"), "ok");
    },
  }),
  Object.freeze({
    id: GIT_GRAPH_PLUGIN_ID,
    rawId: GIT_GRAPH_PLUGIN_ID,
    available: ({ gitGraphManifest }) => Boolean(gitGraphManifest),
    iconName: ({ gitGraphManifest }) => gitGraphManifest?.icon || "git",
    version: ({ gitGraphManifest }) => gitGraphManifest?.version || "1",
    title: ({ gitGraphManifest }) => pluginTitle(gitGraphManifest, getLang(), t),
    location: ({ gitGraphManifest }) => locationLabel(gitGraphManifest.location),
    description: () => t("plugins.git_graph.desc"),
    permissions: ({ gitGraphManifest }) => gitGraphManifest?.permissions || [],
    isEnabled: () => isGitGraphEnabled(),
    toggleAttrs: ({ gitGraphManifest }) => ({
      "data-builtin-enable": gitGraphManifest.id,
      "data-official-plugin-toggle": gitGraphManifest.id,
    }),
    onToggle: (ctx, on) => {
      const next = setGitGraphPluginEnabled(ctx, on);
      setOfficialPluginEnabled(GIT_GRAPH_PLUGIN_ID, next);
      toast(t(next ? "gitgraph.enabled_toast" : "gitgraph.disabled_toast"), "ok");
    },
  }),
  Object.freeze({
    id: STICKY_NOTES_PLUGIN_ID,
    rawId: STICKY_PLUGIN_ID,
    iconName: "pin",
    version: "1.0.0",
    title: () => t("plugins.sticky_notes.title"),
    location: () => t("nav.home"),
    description: () => t("plugins.sticky_notes.desc"),
    permissions: Object.freeze(["selection:read", "graph:read", "commands:register"]),
    isEnabled: () => isStickyNotesEnabled(),
    toggleAttrs: () => ({ "data-official-plugin-toggle": STICKY_PLUGIN_ID }),
    onToggle: (_ctx, on) => {
      setStickyNotesEnabled(on);
      setOfficialPluginEnabled(STICKY_NOTES_PLUGIN_ID, on);
      refreshOfficialPlugins();
      toast(t(on ? "plugins.sticky_notes.enabled_toast" : "plugins.sticky_notes.disabled_toast"), "ok");
    },
  }),
  Object.freeze({
    id: FALLBACK_CHAIN_PLUGIN_ID,
    rawId: FALLBACK_CHAIN_PLUGIN_ID,
    iconName: "refresh",
    version: "1.0.0",
    title: () => t("plugins.fallback_chain.title"),
    location: () => t("plugins.fallback_chain.location"),
    description: () => t("plugins.fallback_chain.desc"),
    permissions: Object.freeze(["commands:register"]),
    isEnabled: () => isFallbackChainEnabled(),
    toggleAttrs: () => ({ "data-official-plugin-toggle": FALLBACK_CHAIN_PLUGIN_ID }),
    onToggle: (_ctx, on) => {
      setFallbackChainEnabled(on);
      setOfficialPluginEnabled(FALLBACK_CHAIN_PLUGIN_ID, on);
      refreshOfficialPlugins();
      toast(t(on ? "plugins.fallback_chain.enabled_toast" : "plugins.fallback_chain.disabled_toast"), "ok");
    },
  }),
]);

export const EXAMPLE_PLUGIN_URL = "plugins-examples/node-word-count.html";
// The examples the Plugins page can add in one click.
export const EXAMPLE_PLUGINS = [
  { url: EXAMPLE_PLUGIN_URL, label: "plugins.add_example", icon: "puzzle" },
  { url: "plugins-examples/assistant-plugin.html", label: "plugins.add_assistant_example", icon: "sparkles" },
];

const locationLabel = (name) => t(`workbench.container.${name}`);

function bundleError(err) {
  if (err instanceof BundleError) return t(err.key, { field: err.params?.field || "", entry: err.params?.entry || "" });
  return err?.message || String(err);
}

// Each permission in plain words; the ones that still ask (every time, or
// before the first write) are marked.
function permissionList(permissions) {
  if (!permissions.length) return h("p", { class: "muted" }, t("plugins.no_permissions"));
  const ordered = PLUGIN_PERMISSIONS.filter((permission) => permissions.includes(permission));
  return h("ul", { class: "plugin-permissions" },
    ...ordered.map((permission) => {
      const mode = confirmMode(permission);
      return h("li", { dataset: { permission } },
        h("b", null, t(`plugins.perm.${permission}`)),
        mode === "none" ? null : h("span", { class: `pill plugin-confirm ${mode}` }, icon("shield", "sm"), t(`plugins.confirm.${mode}`)),
        h("div", { class: "muted" }, t(`plugins.perm.${permission}.hint`)));
    }));
}

// Ask the user to install `bundle` with the permissions it declares.
function confirmInstall(bundle, existing) {
  const { manifest } = bundle;
  return new Promise((resolve) => {
    let done = false;
    const finish = (value) => { if (!done) { done = true; resolve(value); } };
    openModal({
      title: t(existing ? "plugins.update_title" : "plugins.install_title", { name: manifest.name }),
      body: h("div", { class: "plugin-install" },
        h("div", { class: "plugin-install-head" }, icon(manifest.icon, "sm"),
          h("b", null, pluginTitle(manifest, getLang(), t)),
          h("span", { class: "pill" }, `v${manifest.version}`),
          h("code", null, manifest.id)),
        manifest.description ? h("p", null, manifest.description) : null,
        existing ? h("p", { class: "muted" }, t("plugins.update_from", { version: existing.manifest.version })) : null,
        h("p", null, t("plugins.install_location", { place: locationLabel(manifest.location) })),
        Array.isArray(manifest.hide_sections) && manifest.hide_sections.length
          ? h("p", { class: "muted" }, t("plugins.install_hide_sections", { sections: manifest.hide_sections.join(", ") }))
          : null,
        h("h4", null, t("plugins.install_permissions")),
        permissionList(manifest.permissions),
        h("div", { class: "settings-note" }, icon("shield", "sm"), h("div", null, t("plugins.sandbox_note")))),
      onClose: () => finish(false),
      actions: [
        { label: t("action.cancel"), ghost: true, onClick: () => finish(false) },
        { label: t(existing ? "plugins.update" : "plugins.install"), primary: true, onClick: () => finish(true) },
      ],
    });
  });
}

async function readSource(source) {
  if (source.file) {
    const file = source.file;
    if (/\.zip$/i.test(file.name)) return { kind: "zip", bytes: new Uint8Array(await file.arrayBuffer()), name: file.name };
    return { kind: "text", text: await file.text(), name: file.name };
  }
  let url;
  try { url = new URL(source.url, location.href); } catch { throw new BundleError("plugins.err.url"); }
  if (url.origin !== location.origin) throw new BundleError("plugins.err.url_origin");
  const response = await fetch(url.href, { credentials: "same-origin" });
  if (!response.ok) throw new BundleError("plugins.err.url_fetch", { field: String(response.status) });
  if (/\.zip$/i.test(url.pathname)) return { kind: "zip", bytes: new Uint8Array(await response.arrayBuffer()), name: url.pathname };
  return { kind: "text", text: await response.text(), name: url.pathname };
}

async function importPlugin(ctx, source, onDone) {
  const user = String(ctx.S.session?.user || "");
  try {
    const installed = await listPlugins(user);
    const raw = await readSource(source);
    const bundle = raw.kind === "zip" ? await parseZipBundle(raw.bytes, browserInflate) : parseTextBundle(raw.text, raw.name);
    const existing = installed.find((item) => item.id === bundle.manifest.id) || null;
    if (!(await confirmInstall(bundle, existing))) return;
    await savePlugin(user, {
      id: bundle.manifest.id, manifest: bundle.manifest, html: bundle.html,
      ...(bundle.entries ? { entries: bundle.entries } : {}),
      enabled: true,
      granted: bundle.manifest.permissions.slice(), source: source.file ? source.file.name : source.url,
      installedAt: existing?.installedAt || Date.now(), updatedAt: Date.now(),
    });
    await loadUserPlugins();
    toast(t("plugins.installed", { name: bundle.manifest.name }), "ok");
    onDone?.();
  } catch (err) {
    toast(t("plugins.import_failed", { error: bundleError(err) }), "err");
  }
}

function askUrl() {
  return new Promise((resolve) => {
    let done = false;
    const finish = (value) => { if (!done) { done = true; resolve(value); } };
    const input = h("input", { class: "input", type: "url", placeholder: EXAMPLE_PLUGIN_URL, "aria-label": t("plugins.url") });
    openModal({
      title: t("plugins.import_url"),
      body: h("div", { class: "stack" },
        h("label", { class: "field" }, h("label", null, t("plugins.url")), input),
        h("p", { class: "muted" }, t("plugins.url_hint"))),
      enterConfirm: true,
      onClose: () => finish(null),
      actions: [
        { label: t("action.cancel"), ghost: true, onClick: () => finish(null) },
        { label: t("plugins.import"), primary: true, onClick: () => {
          const value = input.value.trim();
          if (!value) { input.focus(); return false; }
          finish(value);
          return true;
        } },
      ],
    });
  });
}

function customCountBadge(pluginId) {
  const n = Object.keys(readPluginConfigOverrides(pluginId)).length;
  if (!n) return null;
  return h("span", { class: "pill", dataset: { pluginOverrideBadge: canonicalPluginId(pluginId) } },
    t("plugins.detail.custom_count", { n }));
}

function renderPluginRow({
  id, iconName, title, location = "", badge = "", description = "", enabled = true,
  toggle = null, extra = null, onOpen = null, removeBtn = null,
}) {
  const openBtn = onOpen
    ? h("button", {
      class: "icon-btn plugin-open-btn",
      type: "button",
      title: t("plugins.detail.configure"),
      "aria-label": t("plugins.detail.configure"),
      dataset: { pluginOpen: canonicalPluginId(id) },
      onclick: (event) => { event.stopPropagation(); onOpen(); },
    }, icon("chevronRight", "sm"))
    : null;
  const row = h("div", {
    class: `plugin-item${enabled ? "" : " off"}${onOpen ? " is-clickable" : ""}`,
    dataset: { pluginId: id },
    onclick: (event) => {
      if (!onOpen) return;
      if (event.target instanceof Element && event.target.closest("label,input,button,a,select")) return;
      onOpen();
    },
  },
    icon(iconName, "sm"),
    h("div", { class: "plugin-main" },
      h("div", { style: { display: "flex", alignItems: "center", gap: "6px", flexWrap: "wrap" } },
        h("b", null, title),
        location ? h("span", { class: "muted" }, `· ${location}`) : null,
        badge && toggle ? h("span", { class: "pill" }, badge) : null,
        customCountBadge(id)),
      description ? h("div", { class: "muted" }, description) : null,
      extra),
    h("div", { class: "plugin-row-actions" },
      badge && !toggle ? h("span", { class: "pill", style: { flex: "none" } }, badge) : null,
      toggle ? h("label", { class: "plugin-toggle" }, toggle, h("span", null, t("plugins.enabled"))) : null,
      removeBtn,
      openBtn));
  return row;
}

function navigatePluginRoute(pluginId = "") {
  const target = pluginSettingsHash(pluginId);
  if (typeof location === "undefined" || location.hash === target) return;
  if (typeof history !== "undefined" && typeof history.pushState === "function") {
    history.pushState(null, "", target);
  } else {
    location.hash = target;
  }
}

export function pluginsPanel(ctx) {
  const user = String(ctx.S.session?.user || "");
  const gitGraphManifest = BUILTIN_MANIFESTS.find((m) => m.id === GIT_GRAPH_VIEW_ID) || null;
  const coreBuiltins = BUILTIN_MANIFESTS.filter((m) => m.id !== GIT_GRAPH_VIEW_ID);
  const root = h("section", { class: "panel settings-panel plugins-panel" });
  const listWrap = h("div", { class: "stack" });
  const detailWrap = h("div", { class: "plugin-detail-host", hidden: true });
  const officialHost = h("div", { class: "plugin-official" });
  const mine = h("div", { class: "plugin-user" });
  const optIn = h("input", { type: "checkbox", checked: userPluginsEnabled() });
  const file = h("input", { type: "file", accept: ".zip,.html,.htm,.js", hidden: true });

  let activePluginId = parsePluginSettingsHash(typeof location !== "undefined" ? location.hash : "");
  let cachedUserItems = [];
  let detailSeq = 0;

  const openDetail = (pluginId, { push = true } = {}) => {
    activePluginId = canonicalPluginId(pluginId);
    if (push) navigatePluginRoute(activePluginId);
    syncRouteView();
  };

  const closeDetail = ({ push = true } = {}) => {
    activePluginId = "";
    if (push) navigatePluginRoute("");
    syncRouteView();
  };

  const officialOptionalPlugins = OFFICIAL_OPTIONAL_PLUGINS.filter((spec) => (
    typeof spec.available === "function" ? spec.available({ gitGraphManifest }) : true
  ));
  const fieldVal = (v) => (typeof v === "function" ? v({ gitGraphManifest }) : v);

  const renderOfficial = () => {
    clear(officialHost);
    const rows = [];
    // Built-in official views first (exact localized titles & original row layout).
    for (const manifest of coreBuiltins) {
      rows.push(renderPluginRow({
        id: manifest.id,
        iconName: manifest.icon,
        title: pluginTitle(manifest, getLang(), t),
        location: locationLabel(manifest.location),
        badge: t("plugins.builtin"),
        enabled: true,
        onOpen: () => openDetail(manifest.id),
      }));
    }
    // Optional official plugins at the end of the Official plugins section.
    for (const spec of officialOptionalPlugins) {
      const enabled = spec.isEnabled();
      const toggle = h("input", {
        type: "checkbox",
        checked: enabled,
        "aria-label": t("plugins.enabled"),
        ...spec.toggleAttrs({ gitGraphManifest }),
        onchange: (event) => {
          spec.onToggle(ctx, event.target.checked);
          renderOfficial();
        },
      });
      rows.push(renderPluginRow({
        id: spec.id,
        iconName: fieldVal(spec.iconName),
        title: spec.title({ gitGraphManifest }),
        location: spec.location({ gitGraphManifest }),
        badge: t("plugins.official_badge"),
        description: spec.description({ gitGraphManifest }),
        enabled,
        toggle,
        onOpen: () => openDetail(spec.id),
      }));
    }
    officialHost.appendChild(h("div", { class: "plugin-list" }, ...rows));
  };

  async function setEnabled(item, enabled) {
    await savePlugin(user, { ...item, enabled });
    await loadUserPlugins();
    await renderUserList();
  }

  async function remove(item, { returnToList = false } = {}) {
    const ok = await confirmDialog(t("plugins.remove_confirm", { name: item.manifest.name }), { danger: true, confirmLabel: t("plugins.remove") });
    if (!ok) return;
    await removePlugin(user, item.id);
    writeGrants.revoke(item.id);
    try { await forgetPluginData(user, item.id); } catch { /* its data stays until the browser clears it */ }
    unregisterViewPlugin(pluginViewId(item.manifest), { forget: true, manifest: item.manifest });
    await loadUserPlugins();
    if (returnToList && canonicalPluginId(item.id) === activePluginId) {
      closeDetail();
    } else {
      await renderUserList();
    }
  }

  // Renders can overlap (a change event during a load): only the latest fills the list.
  let renderSeq = 0;
  async function renderUserList() {
    const seq = ++renderSeq;
    const out = [];
    const show = () => { if (seq === renderSeq) { clear(mine); mine.append(...out); } };
    if (!userPluginsEnabled()) {
      cachedUserItems = [];
      out.push(h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("plugins.off_note"))));
      show();
      return;
    }
    out.push(h("div", { class: "plugin-actions" },
      h("button", { class: "primary-btn", type: "button", onclick: () => file.click() }, icon("upload", "sm"), t("plugins.import_file")),
      h("button", { class: "ghost-btn", type: "button", onclick: async () => {
        const url = await askUrl();
        if (url) importPlugin(ctx, { url }, renderUserList);
      } }, icon("link", "sm"), t("plugins.import_url")),
      ...EXAMPLE_PLUGINS.map((example) => h("button", { class: "ghost-btn", type: "button", dataset: { example: example.url },
        onclick: () => importPlugin(ctx, { url: example.url }, renderUserList) }, icon(example.icon, "sm"), t(example.label))),
      file));
    let items = [];
    try { items = await listPlugins(user); } catch (err) { toast(err.message, "err"); }
    if (seq === renderSeq) cachedUserItems = items;
    if (!items.length) out.push(h("div", { class: "empty sm" }, t("plugins.empty")));
    const list = h("div", { class: "plugin-list" });
    for (const item of items) {
      const toggle = h("input", {
        type: "checkbox",
        checked: item.enabled,
        "aria-label": t("plugins.enabled"),
        "data-plugin-enable": item.id,
      });
      toggle.addEventListener("change", () => setEnabled(item, toggle.checked));
      list.appendChild(renderPluginRow({
        id: item.id,
        iconName: item.manifest.icon,
        title: pluginTitle(item.manifest, getLang(), t),
        location: locationLabel(item.manifest.location),
        badge: item.manifest.version ? `v${item.manifest.version}` : "",
        enabled: item.enabled,
        toggle,
        removeBtn: h("button", {
          class: "ghost-btn danger sm",
          type: "button",
          onclick: (event) => { event.stopPropagation(); remove(item); },
        }, icon("trash", "sm"), t("plugins.remove")),
        extra: h("div", { class: "plugin-perms" },
          ...(item.granted.length ? item.granted : ["none"]).map((permission) => h("span", {
            class: `pill ${confirmMode(permission) === "none" ? "" : "plugin-confirm"}`.trim(),
            title: PLUGIN_PERMISSIONS.includes(permission) ? t(`plugins.perm.${permission}.hint`) : "",
          }, PLUGIN_PERMISSIONS.includes(permission) ? t(`plugins.perm.${permission}`) : t("plugins.no_permissions")))),
        onOpen: () => openDetail(item.id),
      }));
    }
    if (items.length) out.push(list);
    if (!(await persistent())) out.push(h("div", { class: "notice" }, icon("alert"), h("div", null, t("plugins.memory_only"))));
    show();
  }

  function resolveDescriptor(pluginId, userItems) {
    const cid = canonicalPluginId(pluginId);
    const optional = officialOptionalPlugins.find((spec) => canonicalPluginId(spec.id) === cid);
    if (optional) {
      return {
        id: optional.id,
        rawId: optional.rawId,
        title: optional.title({ gitGraphManifest }),
        version: fieldVal(optional.version),
        iconName: fieldVal(optional.iconName),
        source: "official",
        locationLabel: optional.location({ gitGraphManifest }),
        description: optional.description({ gitGraphManifest }),
        permissions: fieldVal(optional.permissions),
        schema: getOfficialPluginSchema(optional.id),
        canToggle: true,
        enabled: optional.isEnabled(),
        onToggle: (on) => optional.onToggle(ctx, on),
      };
    }
    const builtin = coreBuiltins.find((m) => canonicalPluginId(m.id) === cid);
    if (builtin) {
      return {
        id: builtin.id,
        rawId: builtin.id,
        title: pluginTitle(builtin, getLang(), t),
        version: builtin.version || "1",
        iconName: builtin.icon || "puzzle",
        source: "builtin",
        locationLabel: locationLabel(builtin.location),
        description: "",
        permissions: builtin.permissions || [],
        schema: null,
        canToggle: false,
        enabled: true,
      };
    }
    const userItem = (userItems || []).find((item) => canonicalPluginId(item.id) === cid);
    if (userItem) {
      return {
        id: userItem.id,
        rawId: userItem.id,
        title: pluginTitle(userItem.manifest, getLang(), t),
        version: userItem.manifest.version || "",
        iconName: userItem.manifest.icon || "puzzle",
        source: "user",
        locationLabel: locationLabel(userItem.manifest.location),
        description: userItem.manifest.description || "",
        permissions: userItem.granted || [],
        schema: userItem.manifest?.contributes?.configuration || pluginRegistry.getConfigSchema(userItem.id),
        canToggle: true,
        enabled: Boolean(userItem.enabled),
        userItem,
      };
    }
    return null;
  }

  async function renderDetail(pluginId) {
    const seq = ++detailSeq;
    clear(detailWrap);
    let userItems = cachedUserItems;
    if (userPluginsEnabled() && !userItems.some((item) => canonicalPluginId(item.id) === canonicalPluginId(pluginId))) {
      try {
        userItems = await listPlugins(user);
        cachedUserItems = userItems;
      } catch { /* fallback to cached list */ }
    }
    if (seq !== detailSeq || canonicalPluginId(activePluginId) !== canonicalPluginId(pluginId)) return;
    const descriptor = resolveDescriptor(pluginId, userItems);
    if (!descriptor) {
      detailWrap.appendChild(renderPluginNotFoundView({ pluginId, onBack: () => closeDetail() }));
      return;
    }
    detailWrap.appendChild(renderPluginDetailView({
      descriptor,
      onBack: () => closeDetail(),
      onToggleEnabled: async (on) => {
        if (descriptor.userItem) {
          await setEnabled(descriptor.userItem, on);
          renderDetail(pluginId);
        } else if (descriptor.onToggle) {
          descriptor.onToggle(on);
          renderOfficial();
        }
      },
      onRemove: descriptor.userItem ? () => remove(descriptor.userItem, { returnToList: true }) : null,
      onResetDone: () => {
        renderOfficial();
        renderUserList();
        renderDetail(pluginId);
      },
    }));
  }

  function syncRouteView() {
    if (activePluginId) {
      listWrap.hidden = true;
      detailWrap.hidden = false;
      renderDetail(activePluginId);
    } else {
      detailWrap.hidden = true;
      clear(detailWrap);
      listWrap.hidden = false;
      renderOfficial();
      renderUserList();
    }
  }

  file.addEventListener("change", () => {
    const picked = file.files?.[0];
    file.value = "";
    if (picked) importPlugin(ctx, { file: picked }, renderUserList);
  });

  optIn.addEventListener("change", async () => {
    if (optIn.checked) {
      const ok = await confirmDialog(t("plugins.opt_in_confirm"), { title: t("plugins.opt_in"), confirmLabel: t("plugins.opt_in_yes") });
      if (!ok) { optIn.checked = false; return; }
    }
    setUserPluginsEnabled(optIn.checked);
    await loadUserPlugins();
    renderUserList();
  });

  const onRouteChange = () => {
    if (!root.isConnected) {
      window.removeEventListener("hashchange", onRouteChange);
      window.removeEventListener("popstate", onRouteChange);
      return;
    }
    const nextId = parsePluginSettingsHash(location.hash);
    if (nextId !== activePluginId) {
      activePluginId = nextId;
      syncRouteView();
    }
  };

  const onPluginsChanged = () => {
    if (!root.isConnected) {
      window.removeEventListener(PLUGINS_CHANGED, onPluginsChanged);
      return;
    }
    renderOfficial();
    renderUserList();
  };

  window.addEventListener("hashchange", onRouteChange);
  window.addEventListener("popstate", onRouteChange);
  window.addEventListener(PLUGINS_CHANGED, onPluginsChanged);

  listWrap.append(
    h("div", { class: "panel-head" }, h("p", { class: "settings-lead", style: { margin: 0 } }, t("plugins.lead"))),
    h("div", { class: "settings-sub" }, t("plugins.official_title")),
    officialHost,
    h("div", { class: "settings-sub", style: { display: "flex", alignItems: "center", gap: "8px", flexWrap: "wrap" } },
      h("span", null, t("plugins.mine_title")),
      h("span", { class: "pill scope-badge local-only", "data-on-device": "", title: t("settings.on_device.hint") },
        icon("monitor", "sm"), t("settings.on_device.installed"))),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row plugin-opt-in" }, optIn,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("plugins.opt_in"))))),
    mine,
    h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("plugins.storage_note"))));

  root.append(listWrap, detailWrap);
  syncRouteView();
  return root;
}
