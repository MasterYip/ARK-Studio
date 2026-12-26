// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// View plugins: the manifest format, the registry and the permission gate of
// the postMessage bridge.  Built-in workbench views are first-party plugins
// registered through the same registry (plugin-host.js wires them to the
// workbench); user plugins run in a sandboxed iframe and reach ARK only
// through `gateRequest` (docs/development/plugin-api.md).
//
// Pure and DOM-free so Node's test runner can import it
// (tests/js/view_plugins.test.mjs).
//
// Lifecycle of a plugin implementation (built-in or the sandbox adapter):
//   mount(container, api)  once, with the view's element
//   update(state)          when the view is shown and when the host state
//                          changes while it is shown
//   unmount()              when the plugin is disabled or removed

import { VIEW_DEFAULTS, CONTAINERS } from "./workbench-model.js";
import {
  isUid, nodeRefParams, searchParams, openParams, clipboardParams, linkParams, chatParams, mediaParams,
  eventsParams, storageKeyParams, storageSetParams, validateWriteOps,
  commentAddParams, commentResolveParams, reviewDecideParams,
  commandRegisterParams, commandExecuteParams, statusBarSetParams,
  configGetParams, configSetParams, splitOpenParams, splitCloseParams, viewsSplitParams,
  PLUGIN_HOME_WIDGET_SCOPES, PLUGIN_HOME_WIDGET_HEIGHT_MODES, parseHomeWidgetsContrib,
} from "./plugin-api.js";

export { isUid, PLUGIN_HOME_WIDGET_SCOPES, PLUGIN_HOME_WIDGET_HEIGHT_MODES };

export const PLUGIN_API_VERSION = 1;
export const PLUGIN_LOCATIONS = [...CONTAINERS, "main", "top"];   // left | right | bottom | main | top

// What a user plugin may ask for.  The manifest declares them; the user
// confirms them on install; the bridge refuses anything else
// (docs/development/plugin-api.md, decisions D-0003 & D-0116).
export const PLUGIN_PERMISSIONS = [
  "selection:read", "graph:read", "events", "project:read", "storage", "node:open", "notify",
  "clipboard:write", "comment:write", "node:write", "link:open", "ai:chat",
  "comments:read", "comments:write", "comments:resolve", "review:read", "review:decide",
  "commands:register", "ui:split", "ui:statusbar", "config:write",
];

// Native inspector sections an enabled plugin may ask to hide via manifest
// `hide_sections` (or `inspector.hide_sections`) to avoid duplicating UI.
export const INSPECTOR_HIDE_SECTIONS = [
  "body", "comments", "review", "metadata", "media", "links", "activity",
];

// Manifest v2 extension point allow-lists (mirrors server/internal/plugins/manifest.go).
export const PLUGIN_MENU_LOCATIONS = [
  "node/context", "inspector/title", "editor/title", "statusBar/menu",
  "resource/context", "session/context", "explorer/context", "topic/context", "home/widget/context",
];
export const PLUGIN_SLOT_TARGETS = [
  "inspector.header", "inspector.body", "inspector.comments", "inspector.media",
  "inspector.footer", "workbench.status", "workbench.panel",
  "main.top", "main.bottom", "home.top", "home.hero",
];
export const PLUGIN_SLOT_MODES = ["before", "after", "replace"];
export const PLUGIN_CONFIG_TYPES = ["string", "boolean", "number", "enum"];
export const PLUGIN_STATUSBAR_ALIGNMENTS = ["left", "right"];

// Permissions that still ask the user after install: "each" every call,
// "session" before the first write (allow once, or for this session).
export const PERMISSION_CONFIRM = Object.freeze({ "comment:write": "each", "link:open": "each", "node:write": "session" });
export const confirmMode = (permission) => PERMISSION_CONFIRM[permission] || "none";

// Icons a user plugin may pick (names from icons.js); anything else shows
// the plugin icon.
export const PLUGIN_ICONS = [
  "puzzle", "file", "folder", "search", "graph", "info", "list", "layers", "sparkles", "terminal",
  "message", "check", "clock", "link", "pen", "filter", "eye", "columns",
];
export const DEFAULT_PLUGIN_ICON = "puzzle";

export const PLUGIN_ID_RE = /^[a-z][a-z0-9-]{1,28}[a-z0-9]$/;
const VERSION_RE = /^\d{1,4}\.\d{1,4}\.\d{1,4}(?:[-+][0-9A-Za-z.-]{1,32})?$/;
// Workbench view ids of user plugins: "u-" + plugin id (32 chars at most,
// the profile's view id limit).
export const USER_VIEW_PREFIX = "u-";
export const MAX_BUNDLE_BYTES = 2 * 1024 * 1024;
export const MAX_NAME = 60;
export const MAX_TITLE = 40;
export const MAX_DESCRIPTION = 300;

const BUILTIN_IDS = VIEW_DEFAULTS.map((view) => view.id);

export function pluginViewId(manifest) {
  return manifest.builtin ? manifest.id : `${USER_VIEW_PREFIX}${manifest.id}`;
}

// The first-party manifests of the built-in views (placement, icon and
// title key from workbench-model's VIEW_DEFAULTS, the one list of built-in
// views).
export const BUILTIN_MANIFESTS = VIEW_DEFAULTS.map((view) => Object.freeze({
  id: view.id, name: view.id, version: String(PLUGIN_API_VERSION), icon: view.icon, location: view.container,
  titleKey: view.titleKey, entry: `builtin:${view.id}`, permissions: [], builtin: true,
  enabled: view.enabled !== false,
}));

const str = (value) => (typeof value === "string" ? value.trim() : "");

function parseIntField(val, fallback = 0) {
  if (val === undefined || val === null) return { ok: true, value: fallback };
  if (typeof val !== "number" || !Number.isInteger(val)) return { ok: false, value: 0 };
  return { ok: true, value: val };
}

export function normalizePluginEntryPath(entryPath = "") {
  return String(entryPath || "").trim().replace(/\\/g, "/").replace(/^(?:\.\/)+/, "");
}

const CONTRIB_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,80}$/;
const CONFIG_KEY_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,80}$/;
const ACTIVATION_EVENT_RE = /^(?:\*|onStartupFinished|onCommand:[A-Za-z0-9._:/-]{1,80}|onView:[A-Za-z0-9._-]{1,80}|onUnitType:[a-z][a-z0-9_]{0,31})$/;
const ENTRY_PATH_RE = /^[A-Za-z0-9._/-]{1,120}$/;
const ENTRY_EXT_RE = /\.(html?|js)$/i;
const MAX_CONTRIB_ITEMS = 100;
const MAX_WHEN_LEN = 200;

function validEntryPath(entry) {
  return ENTRY_PATH_RE.test(entry) && !entry.includes("..") && !entry.startsWith("/") && ENTRY_EXT_RE.test(entry);
}

function optionalIcon(raw) {
  const s = str(raw);
  if (!s) return "";
  return PLUGIN_ICONS.includes(s) ? s : DEFAULT_PLUGIN_ICON;
}

function validConfigDefault(type, val, enumVals) {
  if (type === "string") return typeof val === "string";
  if (type === "boolean") return typeof val === "boolean";
  if (type === "number") return typeof val === "number" && Number.isFinite(val);
  if (type === "enum") return typeof val === "string" && Array.isArray(enumVals) && enumVals.includes(val);
  return false;
}

function parseContributes(raw, fail) {
  const out = {};
  if (raw.commands !== undefined) {
    if (!Array.isArray(raw.commands) || raw.commands.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.commands");
    } else {
      const cmds = [];
      const seen = new Set();
      for (const item of raw.commands) {
        if (!item || typeof item !== "object" || Array.isArray(item)) {
          fail("plugins.err.contributes", "contributes.commands"); continue;
        }
        const id = str(item.id);
        const title = str(item.title);
        if (!CONTRIB_ID_RE.test(id) || seen.has(id)) { fail("plugins.err.contributes", "contributes.commands.id"); continue; }
        if (!title || title.length > 80) { fail("plugins.err.contributes", "contributes.commands.title"); continue; }
        seen.add(id);
        const entry = { id, title };
        const ic = optionalIcon(item.icon);
        if (ic) entry.icon = ic;
        const cat = str(item.category).slice(0, MAX_TITLE);
        if (cat) entry.category = cat;
        cmds.push(entry);
      }
      if (cmds.length) out.commands = cmds;
    }
  }
  if (raw.menus !== undefined) {
    if (!raw.menus || typeof raw.menus !== "object" || Array.isArray(raw.menus)) {
      fail("plugins.err.contributes", "contributes.menus");
    } else {
      const menus = {};
      for (const [loc, list] of Object.entries(raw.menus)) {
        if (!PLUGIN_MENU_LOCATIONS.includes(loc)) { fail("plugins.err.contributes", `contributes.menus.${loc}`); continue; }
        if (!Array.isArray(list) || list.length > MAX_CONTRIB_ITEMS) { fail("plugins.err.contributes", `contributes.menus.${loc}`); continue; }
        const items = [];
        for (const item of list) {
          if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", `contributes.menus.${loc}`); continue; }
          const command = str(item.command);
          const when = str(item.when);
          if (!CONTRIB_ID_RE.test(command)) { fail("plugins.err.contributes", "contributes.menus.command"); continue; }
          if (when.length > MAX_WHEN_LEN) { fail("plugins.err.contributes", "contributes.menus.when"); continue; }
          const entry = { command };
          if (when) entry.when = when;
          const group = str(item.group).slice(0, 40);
          if (group) entry.group = group;
          const title = str(item.title).slice(0, 80);
          if (title) entry.title = title;
          const ic = optionalIcon(item.icon);
          if (ic) entry.icon = ic;
          items.push(entry);
        }
        if (items.length) menus[loc] = items;
      }
      if (Object.keys(menus).length) out.menus = menus;
    }
  }
  if (raw.keybindings !== undefined) {
    if (!Array.isArray(raw.keybindings) || raw.keybindings.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.keybindings");
    } else {
      const kbs = [];
      for (const item of raw.keybindings) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.keybindings"); continue; }
        const command = str(item.command);
        const key = str(item.key);
        const mac = str(item.mac);
        const when = str(item.when);
        if (!CONTRIB_ID_RE.test(command) || !key || key.length > 60 || mac.length > 60 || when.length > MAX_WHEN_LEN) {
          fail("plugins.err.contributes", "contributes.keybindings"); continue;
        }
        const entry = { command, key };
        if (mac) entry.mac = mac;
        if (when) entry.when = when;
        kbs.push(entry);
      }
      if (kbs.length) out.keybindings = kbs;
    }
  }
  if (raw.viewsContainers !== undefined) {
    if (!Array.isArray(raw.viewsContainers) || raw.viewsContainers.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.viewsContainers");
    } else {
      const vcs = [];
      const seen = new Set();
      for (const item of raw.viewsContainers) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.viewsContainers"); continue; }
        const id = str(item.id);
        const title = str(item.title);
        const location = str(item.location || "right");
        if (!CONTRIB_ID_RE.test(id) || seen.has(id) || !title || title.length > 60 || !PLUGIN_LOCATIONS.includes(location)) {
          fail("plugins.err.contributes", "contributes.viewsContainers"); continue;
        }
        seen.add(id);
        const entry = { id, title, location };
        const ic = optionalIcon(item.icon);
        if (ic) entry.icon = ic;
        vcs.push(entry);
      }
      if (vcs.length) out.viewsContainers = vcs;
    }
  }
  if (raw.views !== undefined) {
    if (!Array.isArray(raw.views) || raw.views.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.views");
    } else {
      const views = [];
      const seen = new Set();
      for (const item of raw.views) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.views"); continue; }
        const id = str(item.id);
        const name = str(item.name);
        const entry = str(item.entry);
        const slot = str(item.slot);
        const when = str(item.when);
        if (!CONTRIB_ID_RE.test(id) || seen.has(id) || !name || name.length > 60 || when.length > MAX_WHEN_LEN) {
          fail("plugins.err.contributes", "contributes.views"); continue;
        }
        if (entry && !validEntryPath(entry)) { fail("plugins.err.contributes", "contributes.views.entry"); continue; }
        if (slot && !PLUGIN_SLOT_TARGETS.includes(slot)) { fail("plugins.err.contributes", "contributes.views.slot"); continue; }
        seen.add(id);
        const v = { id, name };
        const container = str(item.container).slice(0, 60);
        if (container) v.container = container;
        if (slot) v.slot = slot;
        if (entry) v.entry = entry;
        if (when) v.when = when;
        views.push(v);
      }
      if (views.length) out.views = views;
    }
  }
  if (raw.statusBar !== undefined) {
    if (!Array.isArray(raw.statusBar) || raw.statusBar.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.statusBar");
    } else {
      const items = [];
      const seen = new Set();
      for (const item of raw.statusBar) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.statusBar"); continue; }
        const id = str(item.id);
        const label = str(item.text);
        const alignment = str(item.alignment || "right");
        const command = str(item.command);
        const when = str(item.when);
        const pri = parseIntField(item.priority, 0);
        const priority = pri.value;
        if (!CONTRIB_ID_RE.test(id) || seen.has(id) || !label || label.length > 60
          || !PLUGIN_STATUSBAR_ALIGNMENTS.includes(alignment) || !pri.ok
          || when.length > MAX_WHEN_LEN || (command && !CONTRIB_ID_RE.test(command))) {
          fail("plugins.err.contributes", "contributes.statusBar"); continue;
        }
        seen.add(id);
        const sb = { id, text: label, alignment, priority };
        const tooltip = str(item.tooltip).slice(0, 160);
        if (tooltip) sb.tooltip = tooltip;
        if (command) sb.command = command;
        if (when) sb.when = when;
        items.push(sb);
      }
      if (items.length) out.statusBar = items;
    }
  }
  if (raw.configuration !== undefined) {
    const cfg = raw.configuration;
    if (!cfg || typeof cfg !== "object" || Array.isArray(cfg)
      || !cfg.properties || typeof cfg.properties !== "object" || Array.isArray(cfg.properties)
      || !Object.keys(cfg.properties).length || Object.keys(cfg.properties).length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.configuration");
    } else {
      const properties = {};
      for (const [key, prop] of Object.entries(cfg.properties)) {
        if (!CONFIG_KEY_RE.test(key) || !prop || typeof prop !== "object" || Array.isArray(prop)) {
          fail("plugins.err.contributes", `contributes.configuration.${key}`); continue;
        }
        const type = str(prop.type);
        if (!PLUGIN_CONFIG_TYPES.includes(type)) { fail("plugins.err.contributes", `contributes.configuration.${key}`); continue; }
        const clean = { type };
        const label = str(prop.label).slice(0, 80);
        if (label) clean.label = label;
        const desc = str(prop.description).slice(0, 240);
        if (desc) clean.description = desc;
        if (type === "enum") {
          if (!Array.isArray(prop.enum) || !prop.enum.length || prop.enum.length > 50 || prop.enum.some((e) => !str(e))) {
            fail("plugins.err.contributes", `contributes.configuration.${key}.enum`); continue;
          }
          clean.enum = prop.enum.map((e) => str(e));
        }
        if (prop.default !== undefined && prop.default !== null) {
          if (!validConfigDefault(type, prop.default, clean.enum)) {
            fail("plugins.err.contributes", `contributes.configuration.${key}.default`); continue;
          }
          clean.default = prop.default;
        }
        properties[key] = clean;
      }
      if (Object.keys(properties).length) {
        out.configuration = {
          ...(str(cfg.title) ? { title: str(cfg.title).slice(0, 80) } : {}),
          properties,
        };
      }
    }
  }
  if (raw.slots !== undefined) {
    if (!Array.isArray(raw.slots) || raw.slots.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.slots");
    } else {
      const slots = [];
      for (const item of raw.slots) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.slots"); continue; }
        const target = str(item.target);
        const mode = str(item.mode);
        const entry = str(item.entry);
        const component = str(item.component).slice(0, 80);
        const when = str(item.when);
        const hParsed = parseIntField(item.height, 0);
        const height = hParsed.value;
        if (!PLUGIN_SLOT_TARGETS.includes(target) || !PLUGIN_SLOT_MODES.includes(mode) || when.length > MAX_WHEN_LEN) {
          fail("plugins.err.contributes", "contributes.slots"); continue;
        }
        if (entry && !validEntryPath(entry)) { fail("plugins.err.contributes", "contributes.slots.entry"); continue; }
        if (!hParsed.ok || height < 0 || height > 800) { fail("plugins.err.contributes", "contributes.slots.height"); continue; }
        const sl = { target, mode };
        if (entry) sl.entry = entry;
        if (component) sl.component = component;
        if (height > 0) sl.height = height;
        if (when) sl.when = when;
        slots.push(sl);
      }
      if (slots.length) out.slots = slots;
    }
  }
  if (raw.navTabs !== undefined) {
    if (!Array.isArray(raw.navTabs) || raw.navTabs.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.contributes", "contributes.navTabs");
    } else {
      const tabs = [];
      const seen = new Set();
      for (const item of raw.navTabs) {
        if (!item || typeof item !== "object" || Array.isArray(item)) { fail("plugins.err.contributes", "contributes.navTabs"); continue; }
        const id = str(item.id);
        const title = str(item.title);
        const entry = str(item.entry);
        const when = str(item.when);
        const ordParsed = parseIntField(item.order, 0);
        const order = ordParsed.value;
        const titles = {};
        if (item.titles && typeof item.titles === "object" && !Array.isArray(item.titles)) {
          for (const [lang, val] of Object.entries(item.titles)) {
            if (!/^[a-z]{2}(?:-[A-Za-z]{2,4})?$/.test(lang)) continue;
            const s = str(val);
            if (s && s.length <= MAX_TITLE) titles[lang] = s;
          }
        }
        if (title && title.length > MAX_TITLE) { fail("plugins.err.contributes", "contributes.navTabs.title"); continue; }
        if (!CONTRIB_ID_RE.test(id) || seen.has(id) || (!title && !Object.keys(titles).length)
          || !ordParsed.ok || when.length > MAX_WHEN_LEN) {
          fail("plugins.err.contributes", "contributes.navTabs"); continue;
        }
        if (entry && !validEntryPath(entry)) { fail("plugins.err.contributes", "contributes.navTabs.entry"); continue; }
        seen.add(id);
        const tab = { id, order };
        if (title) tab.title = title;
        if (Object.keys(titles).length) tab.titles = titles;
        const ic = optionalIcon(item.icon);
        if (ic) tab.icon = ic;
        if (entry) tab.entry = entry;
        if (when) tab.when = when;
        tabs.push(tab);
      }
      if (tabs.length) out.navTabs = tabs;
    }
  }
  if (raw.homeWidgets !== undefined) {
    const hw = parseHomeWidgetsContrib(raw.homeWidgets, {
      fail, validEntryPath, optionalIcon, parseIntField, maxItems: MAX_CONTRIB_ITEMS, maxTitle: MAX_TITLE, maxWhen: MAX_WHEN_LEN,
    });
    if (hw.length) out.homeWidgets = hw;
  }
  return Object.keys(out).length ? out : null;
}

// Validate a user plugin manifest.  Returns { ok, manifest, errors } where
// `manifest` is a clean copy (only known fields) and `errors` lists message
// keys with their parameters ({ key, field }).  `reserved`: plugin ids that
// are taken (installed plugins when importing a new one).
export function validateManifest(raw, { reserved = [] } = {}) {
  const errors = [];
  const fail = (key, field) => errors.push({ key, field });
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return { ok: false, manifest: null, errors: [{ key: "plugins.err.manifest", field: "" }] };
  }
  const hasMV = raw.manifest_version !== undefined && raw.manifest_version !== null;
  const manifestVersion = hasMV ? Number(raw.manifest_version) : 1;
  if (!Number.isInteger(manifestVersion) || (manifestVersion !== 1 && manifestVersion !== 2)) {
    fail("plugins.err.manifest_version", "manifest_version");
  }
  const id = str(raw.id);
  if (!PLUGIN_ID_RE.test(id)) fail("plugins.err.id", "id");
  else if (BUILTIN_IDS.includes(id) || id.startsWith(USER_VIEW_PREFIX)) fail("plugins.err.id_reserved", "id");
  else if (reserved.includes(id)) fail("plugins.err.id_taken", "id");
  const name = str(raw.name);
  if (!name || name.length > MAX_NAME) fail("plugins.err.name", "name");
  const version = str(raw.version);
  if (!VERSION_RE.test(version)) fail("plugins.err.version", "version");
  const location = str(raw.location || "right");
  if (!PLUGIN_LOCATIONS.includes(location)) fail("plugins.err.location", "location");
  const icon = PLUGIN_ICONS.includes(str(raw.icon)) ? str(raw.icon) : DEFAULT_PLUGIN_ICON;
  // titles: { en, zh, ... } (at least one); a plain string counts as "en".
  const titles = {};
  const rawTitles = typeof raw.titles === "string" ? { en: raw.titles } : raw.titles;
  if (rawTitles && typeof rawTitles === "object" && !Array.isArray(rawTitles)) {
    for (const [lang, value] of Object.entries(rawTitles)) {
      if (!/^[a-z]{2}(?:-[A-Za-z]{2,4})?$/.test(lang)) continue;
      const title = str(value);
      if (title && title.length <= MAX_TITLE) titles[lang] = title;
    }
  }
  if (!Object.keys(titles).length) fail("plugins.err.titles", "titles");
  const entry = str(raw.entry || "index.html");
  if (!validEntryPath(entry)) {
    fail("plugins.err.entry", "entry");
  }
  const permissions = [];
  for (const item of Array.isArray(raw.permissions) ? raw.permissions : []) {
    const permission = str(item);
    if (!PLUGIN_PERMISSIONS.includes(permission)) { fail("plugins.err.permission", permission); continue; }
    if (!permissions.includes(permission)) permissions.push(permission);
  }
  if (raw.permissions !== undefined && !Array.isArray(raw.permissions)) fail("plugins.err.permission", "permissions");
  const description = str(raw.description).slice(0, MAX_DESCRIPTION);
  const apiVersion = raw.apiVersion === undefined ? PLUGIN_API_VERSION : Number(raw.apiVersion);
  if (apiVersion !== PLUGIN_API_VERSION) fail("plugins.err.api_version", "apiVersion");
  // Optional inspector section hiding (`hide_sections` or `inspector.hide_sections`).
  const hideSections = [];
  const rawHide = raw.hide_sections !== undefined
    ? raw.hide_sections
    : (raw.inspector && typeof raw.inspector === "object" && !Array.isArray(raw.inspector) ? raw.inspector.hide_sections : undefined);
  if (rawHide !== undefined) {
    if (!Array.isArray(rawHide)) {
      fail("plugins.err.hide_sections", "hide_sections");
    } else {
      for (const item of rawHide) {
        const section = str(item);
        if (!INSPECTOR_HIDE_SECTIONS.includes(section)) { fail("plugins.err.hide_sections", section); continue; }
        if (!hideSections.includes(section)) hideSections.push(section);
      }
    }
  }
  // Optional Manifest v2 activationEvents.
  const activationEvents = [];
  if (raw.activationEvents !== undefined && raw.activationEvents !== null) {
    if (!Array.isArray(raw.activationEvents) || raw.activationEvents.length > MAX_CONTRIB_ITEMS) {
      fail("plugins.err.activation_events", "activationEvents");
    } else {
      for (const item of raw.activationEvents) {
        const ev = str(item);
        if (!ACTIVATION_EVENT_RE.test(ev)) { fail("plugins.err.activation_events", ev); continue; }
        if (!activationEvents.includes(ev)) activationEvents.push(ev);
      }
    }
  }
  // Optional Manifest v2 contributes.
  let contributes = null;
  if (raw.contributes !== undefined && raw.contributes !== null) {
    if (typeof raw.contributes !== "object" || Array.isArray(raw.contributes)) {
      fail("plugins.err.contributes", "contributes");
    } else {
      contributes = parseContributes(raw.contributes, fail);
    }
  }
  const effectiveMV = hasMV ? manifestVersion : ((activationEvents.length || contributes) ? 2 : 0);
  const manifest = {
    ...(effectiveMV ? { manifest_version: effectiveMV } : {}),
    id, name, version, icon, location, titles, entry, permissions, description, apiVersion: PLUGIN_API_VERSION,
    ...(hideSections.length ? { hide_sections: hideSections } : {}),
    ...(activationEvents.length ? { activationEvents } : {}),
    ...(contributes ? { contributes } : {}),
  };
  return { ok: errors.length === 0, manifest: errors.length ? null : manifest, errors };
}

// Collect the union of inspector sections hidden by enabled user plugins.
export function hiddenInspectorSections(manifests = []) {
  const hidden = new Set();
  for (const item of Array.isArray(manifests) ? manifests : []) {
    const manifest = item?.manifest || item;
    if (!manifest || manifest.builtin) continue;
    const list = Array.isArray(manifest.hide_sections) ? manifest.hide_sections : [];
    for (const section of list) {
      if (INSPECTOR_HIDE_SECTIONS.includes(section)) hidden.add(section);
    }
  }
  return hidden;
}

// The title shown for a plugin in `lang` (user plugins: their titles, with
// English and then any title as fallback; built-ins: their i18n key).
export function pluginTitle(manifest, lang = "en", translate = (key) => key) {
  if (manifest?.titleKey) return translate(manifest.titleKey);
  const titles = manifest?.titles || {};
  const base = String(lang || "en").split("-")[0];
  return titles[lang] || titles[base] || titles.en || Object.values(titles)[0] || manifest?.name || manifest?.id || "";
}

// ------------------------------------------------------------------ registry
// One record per plugin: { manifest, impl, viewId, mounted }.  The registry
// only keeps the records; plugin-host.js mounts and updates them.
export function createRegistry() {
  const records = new Map();
  const listeners = new Set();
  const emit = (type, record) => { for (const fn of listeners) { try { fn(type, record); } catch { /* listener errors stay local */ } } };
  return {
    register(manifest, impl = {}) {
      if (!manifest?.id) throw new Error("plugin manifest needs an id");
      const viewId = pluginViewId(manifest);
      if (records.has(viewId)) throw new Error(`plugin view already registered: ${viewId}`);
      for (const hook of ["mount", "update", "unmount"]) {
        if (impl[hook] !== undefined && typeof impl[hook] !== "function") throw new Error(`plugin ${hook} must be a function`);
      }
      const record = { manifest, impl, viewId, mounted: false };
      records.set(viewId, record);
      emit("register", record);
      return record;
    },
    unregister(viewId) {
      const record = records.get(viewId);
      if (!record) return null;
      records.delete(viewId);
      emit("unregister", record);
      return record;
    },
    get: (viewId) => records.get(viewId) || null,
    has: (viewId) => records.has(viewId),
    list: () => [...records.values()],
    // Placement entries for workbench-model (built-ins first, in their
    // default order, then user plugins in registration order).
    viewDefaults() {
      // A built-in that ships off has no workbench view until it is enabled,
      // but its catalog entry stays so its stored layout slot survives a
      // disable.  `enabled` tells workbench-model whether to place it in a
      // default layout.
      const out = VIEW_DEFAULTS
        .filter((view) => records.has(view.id) || view.enabled === false)
        .map((view) => (view.enabled === false ? { ...view, enabled: records.has(view.id) } : view));
      for (const record of records.values()) {
        if (record.manifest.builtin) continue;
        if (!CONTAINERS.includes(record.manifest.location)) continue;
        out.push({ id: record.viewId, container: record.manifest.location, icon: record.manifest.icon, plugin: record.manifest.id });
      }
      return out;
    },
    onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); },
  };
}

// --------------------------------------------------------- bridge: requests
// A request from a plugin frame: { type: "ark-plugin-call", channel, id, method, params }.
// `gateRequest` decides whether the host may run it.  It never runs anything.
export const BRIDGE_METHODS = {
  // selection:read
  "selection.get": { permission: "selection:read", params: () => ({}) },
  "media.get": { permission: "selection:read", bucket: "media", params: mediaParams },
  // graph:read
  "graph.snapshot": { permission: "graph:read", params: () => ({}) },
  "node.get": { permission: "graph:read", params: nodeRefParams },
  "nodes.search": { permission: "graph:read", params: searchParams },
  "topics.list": { permission: "graph:read", params: () => ({}) },
  "topic.members": { permission: "graph:read", params: (p) => (isUid(p?.uid) ? { uid: p.uid } : null) },
  // events
  "events.subscribe": { permission: "events", params: (p) => eventsParams(p) },
  "events.unsubscribe": { permission: "events", params: (p) => eventsParams(p, { optional: true }) },
  // project:read
  "project.get": { permission: "project:read", params: () => ({}) },
  // storage
  "storage.get": { permission: "storage", bucket: "storage", params: storageKeyParams },
  "storage.set": { permission: "storage", bucket: "storage", params: storageSetParams },
  "storage.remove": { permission: "storage", bucket: "storage", params: storageKeyParams },
  "storage.keys": { permission: "storage", bucket: "storage", params: () => ({}) },
  "storage.clear": { permission: "storage", bucket: "storage", params: () => ({}) },
  // node:open, notify, clipboard:write
  "node.open": { permission: "node:open", params: openParams },
  notify: {
    permission: "notify",
    params: (p) => {
      const message = typeof p?.message === "string" ? p.message.trim().slice(0, 200) : "";
      if (!message) return null;
      return { message, kind: ["ok", "err", "info"].includes(p?.kind) ? p.kind : "info" };
    },
  },
  "clipboard.write": { permission: "clipboard:write", bucket: "clipboard", params: clipboardParams },
  // Writes and the outside world: confirmed (PERMISSION_CONFIRM) and rate-limited.
  "comment.create": {
    permission: "comment:write",
    bucket: "comment",
    params: (p) => {
      const body = typeof p?.body === "string" ? p.body.trim() : "";
      if (!isUid(p?.uid) || !body || body.length > 4000) return null;
      return { uid: p.uid, body };
    },
  },
  "nodes.write": { permission: "node:write", bucket: "write", params: (p) => { const ops = validateWriteOps(p?.ops); return ops ? { ops } : null; } },
  "link.open": { permission: "link:open", bucket: "link", params: linkParams },
  "ai.chat": { permission: "ai:chat", bucket: "ai", params: chatParams },
  // Plugin Platform v2 (P0 / D-0116): install-time granted comments & review APIs.
  "comments:list": { permission: "comments:read", params: nodeRefParams },
  "comments:add": { permission: "comments:write", bucket: "comments", params: commentAddParams },
  "comments:resolve": { permission: "comments:resolve", bucket: "comments", params: commentResolveParams },
  "review:get": { permission: "review:read", params: nodeRefParams },
  "review:decide": { permission: "review:decide", bucket: "write", params: reviewDecideParams },
  // Plugin Platform v2 (P1 / T-0289, D-0121): commands, statusBar, config, split workspace.
  "commands.register": { permission: "commands:register", params: commandRegisterParams },
  "commands.execute": { permission: "commands:register", params: commandExecuteParams },
  "statusbar.set": { permission: "ui:statusbar", params: statusBarSetParams },
  "config.get": { permission: null, params: configGetParams },
  "config.set": { permission: "config:write", params: configSetParams },
  "ui.split.open": { permission: "ui:split", params: splitOpenParams },
  "ui.split.close": { permission: "ui:split", params: splitCloseParams },
  "views.split": { permission: "ui:split", params: viewsSplitParams },
};

export const MAX_MESSAGE_BYTES = 64 * 1024;

// Returns { ok: true, id, method, params } or { ok: false, id, code }.
// `granted`: the permissions the user confirmed; `channel`: the per-load
// secret the frame must echo; `size`: the message's serialized size.
export function gateRequest(message, { granted = [], channel = "", size = 0 } = {}) {
  const id = Number.isInteger(message?.id) && message.id >= 0 && message.id < 2 ** 31 ? message.id : null;
  const deny = (code) => ({ ok: false, id, code });
  if (!message || typeof message !== "object" || message.type !== "ark-plugin-call") return deny("bad_message");
  if (!channel || message.channel !== channel) return deny("bad_channel");
  if (id === null) return deny("bad_id");
  if (size > MAX_MESSAGE_BYTES) return deny("too_large");
  const spec = Object.prototype.hasOwnProperty.call(BRIDGE_METHODS, message.method) ? BRIDGE_METHODS[message.method] : null;
  if (!spec) return deny("unknown_method");
  if (spec.permission && !granted.includes(spec.permission)) return deny("permission_denied");
  const params = spec.params(message.params && typeof message.params === "object" && !Array.isArray(message.params) ? message.params : {});
  if (!params) return deny("bad_params");
  return { ok: true, id, method: message.method, params, bucket: spec.bucket || "" };
}

// The state pushed to a plugin with update(): only what its permissions
// allow.  `host`: { selection, theme, lang, visible, location }.
export function pluginState(host, granted = []) {
  const state = {
    visible: Boolean(host?.visible),
    theme: host?.theme === "dark" ? "dark" : "light",
    lang: String(host?.lang || "en"),
    location: PLUGIN_LOCATIONS.includes(host?.location) ? host.location : "right",
  };
  if (granted.includes("selection:read")) state.selection = host?.selection ? publicNode(host.selection) : null;
  if (host?.themeVars && typeof host.themeVars === "object") state.themeVars = host.themeVars;
  return state;
}

// What a plugin sees of a node (no internal ids, paths or secrets).
export function publicNode(unit, { body = false } = {}) {
  if (!unit || typeof unit !== "object") return null;
  const out = {
    uid: String(unit.uid || ""),
    title: String(unit.title || ""),
    type: String(unit.type || ""),
    status: String(unit.status || ""),
    importance: String(unit.importance || ""),
    tags: Array.isArray(unit.tags) ? unit.tags.map(String).slice(0, 50) : [],
  };
  if (body) out.body = String(unit.body || "").slice(0, 200000);
  return out;
}

// Sanitize command args before crossing the postMessage boundary into a
// sandboxed plugin iframe: raw host unit objects are replaced with
// `publicNode(arg)` only when the plugin holds `selection:read` or
// `graph:read`, otherwise redacted to `{ uid }` (never leaking body, internal
// DB id, media, comments, links, or source_ref).
export function sanitizeCommandArgs(args, granted = []) {
  if (!Array.isArray(args)) return [];
  const perms = Array.isArray(granted) ? granted : [];
  const canReadNode = perms.includes("selection:read") || perms.includes("graph:read");
  const seen = new WeakSet();
  const clean = (val, depth = 0) => {
    if (val === null || val === undefined) return val;
    const kind = typeof val;
    if (kind === "string" || kind === "number" || kind === "boolean") return val;
    if (kind !== "object") return undefined;
    if (depth > 4 || seen.has(val)) return null;
    if (typeof val.nodeType === "number") return undefined;
    if (Array.isArray(val)) {
      seen.add(val);
      return val.slice(0, 100).map((item) => clean(item, depth + 1));
    }
    if (typeof val.uid === "string") {
      return canReadNode ? publicNode(val) : { uid: val.uid };
    }
    seen.add(val);
    const out = {};
    for (const [k, v] of Object.entries(val)) {
      const next = clean(v, depth + 1);
      if (next !== undefined) out[k] = next;
    }
    return out;
  };
  return args.slice(0, 20).map((arg) => clean(arg, 0));
}

// The graph snapshot a plugin gets: nodes by uid, links between uids.
export function publicGraph(snapshot, { maxNodes = 20000 } = {}) {
  const nodes = (snapshot?.nodes || []).slice(0, maxNodes);
  const uidOf = new Map(nodes.map((node) => [node.id, String(node.uid || "")]));
  return {
    nodes: nodes.map((node) => publicNode(node)),
    links: (snapshot?.edges || []).filter((edge) => uidOf.has(edge.source) && uidOf.has(edge.target))
      .map((edge) => ({ source: uidOf.get(edge.source), target: uidOf.get(edge.target), relation: String(edge.relation || "") })),
    truncated: (snapshot?.nodes || []).length > maxNodes,
  };
}

// A simple per-plugin rate limit: at most `limit` calls per `windowMs`.
export function createRateLimit(limit = 20, windowMs = 1000, now = () => Date.now()) {
  let start = 0;
  let count = 0;
  return () => {
    const time = now();
    if (time - start >= windowMs) { start = time; count = 0; }
    count += 1;
    return count <= limit;
  };
}
