// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Official optional Fallback Chain light plugin (T-0937 / D-1000, Plan B).
//
// DISABLED by default (zero behavior change for existing users). When enabled
// in Settings › Plugins, exposes a compact per-session override selector
// (`follow global` / `on` / `off`) in a reversible Cordis `PluginScope`. All
// runtime switching runs via the thin Go hook reading account-synced
// `prefs.official_plugins["fallback-chain"]` and `prefs.plugin_configs["fallback-chain"]`.

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { toast } from "./components.js";
import { pluginRegistry } from "./plugin-core.js";
import {
  FALLBACK_CHAIN_PLUGIN_ID,
  getOfficialPluginSchema,
  resolvePluginConfig,
} from "./plugin-configs.js";

export { FALLBACK_CHAIN_PLUGIN_ID };
export const FALLBACK_CHAIN_ENABLED_KEY = "ark.plugins.official.fallback-chain";
export const FALLBACK_CHAIN_MODES = Object.freeze(["", "on", "off"]);

let activeScope = null;
let fallbackHostCtx = null;

function storageOf(storage) {
  if (storage) return storage;
  try { return typeof localStorage !== "undefined" ? localStorage : null; } catch { return null; }
}

/** Whether the official Fallback Chain plugin is enabled in this browser (default false). */
export function isFallbackChainEnabled(storage = null) {
  const store = storageOf(storage);
  if (!store) return false;
  try {
    const raw = store.getItem(FALLBACK_CHAIN_ENABLED_KEY);
    return raw === "1" || raw === "true";
  } catch {
    return false;
  }
}

/** Persist the per-browser enable flag (default false; removes key when disabled). */
export function setFallbackChainEnabled(on, storage = null) {
  const enabled = Boolean(on);
  const store = storageOf(storage);
  if (!store) return enabled;
  try {
    if (enabled) store.setItem(FALLBACK_CHAIN_ENABLED_KEY, "1");
    else store.removeItem(FALLBACK_CHAIN_ENABLED_KEY);
  } catch { /* storage disabled */ }
  return enabled;
}

/** Parse and validate a JSON fallback chain string into clean entries (pure). */
export function parseFallbackChain(raw) {
  const text = typeof raw === "string" ? raw.trim() : "";
  if (!text) return [];
  let list = null;
  try { list = JSON.parse(text); } catch { return []; }
  if (!Array.isArray(list)) return [];
  const out = [];
  for (const item of list) {
    if (out.length >= 16 || !item || typeof item !== "object" || Array.isArray(item)) continue;
    const platform = String(item.platform || "").trim().toLowerCase();
    if (!platform || platform === "shell") continue;
    const entry = { platform };
    for (const [k, max] of [["model", 80], ["effort", 40], ["model_account", 40], ["access_mode", 20]]) {
      const v = String(item[k] || "").trim();
      if (v) entry[k] = k === "access_mode" ? v.toLowerCase().slice(0, max) : v.slice(0, max);
    }
    out.push(entry);
  }
  return out;
}

/** Resolve account-synced Fallback Chain configuration. */
export function getFallbackChainConfig(storage = undefined) {
  const cfg = resolvePluginConfig(
    FALLBACK_CHAIN_PLUGIN_ID,
    getOfficialPluginSchema(FALLBACK_CHAIN_PLUGIN_ID),
    storage,
  );
  return { ...cfg, entries: parseFallbackChain(cfg.chain) };
}

/** Compact per-session override selector (`follow global` / `on` / `off`). */
export function buildSessionFallbackSelect(_ctx, session) {
  const sid = String(session?.id || "").trim();
  if (!sid) return null;
  const curMode = FALLBACK_CHAIN_MODES.includes(session?.fallback_chain_mode) ? session.fallback_chain_mode : "";
  const select = h("select", {
    class: "select sm",
    title: t("plugins.fallback_chain.session_select_title"),
    "aria-label": t("plugins.fallback_chain.session_select_title"),
    dataset: { fallbackChainMode: sid },
  },
    h("option", { value: "", selected: curMode === "" }, t("plugins.fallback_chain.mode.default")),
    h("option", { value: "on", selected: curMode === "on" }, t("plugins.fallback_chain.mode.on")),
    h("option", { value: "off", selected: curMode === "off" }, t("plugins.fallback_chain.mode.off")),
  );
  let lastVal = curMode;
  select.addEventListener("change", async () => {
    const next = select.value;
    try {
      await api(`/api/agent-sessions/${encodeURIComponent(sid)}`, {
        method: "PATCH",
        body: { fallback_chain_mode: next },
      });
      lastVal = next;
      if (session && typeof session === "object") session.fallback_chain_mode = next;
      toast(t("plugins.fallback_chain.session_saved"), "ok");
    } catch (err) {
      select.value = lastVal;
      toast(err?.message || t("plugins.fallback_chain.session_save_failed"), "err");
    }
  });
  return select;
}

/** Register or dispose the Fallback Chain session control in a Cordis PluginScope. */
export function syncFallbackChainPlugin(ctx, { registry = pluginRegistry, storage = null } = {}) {
  const isDefault = registry === pluginRegistry;
  if (isDefault) {
    fallbackHostCtx = ctx || fallbackHostCtx;
    if (activeScope) {
      activeScope.dispose();
      activeScope = null;
    }
  }
  if (!isFallbackChainEnabled(storage)) return null;

  const hostCtx = () => ctx || fallbackHostCtx;
  const scope = registry.createScope(FALLBACK_CHAIN_PLUGIN_ID);
  scope.registerSlot({
    id: "fallback-chain.composerMode",
    target: "session/composerMode",
    mode: "after",
    bare: true,
    render: ({ ctx: renderCtx, session }) => buildSessionFallbackSelect(renderCtx || hostCtx(), session),
  });
  if (isDefault) activeScope = scope;
  return scope;
}
