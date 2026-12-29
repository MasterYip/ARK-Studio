// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_fallback_chain.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";

import {
  FALLBACK_CHAIN_PLUGIN_ID,
  OFFICIAL_PLUGIN_STATE_SPECS,
  getOfficialPluginSchema,
} from "../../ark_studio/web/js/plugin-configs.js";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);

function memStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
}

function synth(context, exportsObj) {
  const names = Object.keys(exportsObj);
  return new vm.SyntheticModule(names, function init() {
    for (const k of names) this.setExport(k, exportsObj[k]);
  }, { context });
}

function makeFakeElement(tag, attrs = {}, children = []) {
  const listeners = new Map();
  const el = {
    tagName: String(tag || "div").toUpperCase(),
    attrs: { ...attrs },
    dataset: { ...(attrs?.dataset || {}) },
    value: "",
    children: children.flat().filter(Boolean),
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    async dispatchEvent(ev) {
      for (const fn of listeners.get(ev.type) || []) await fn(ev);
    },
  };
  if (attrs?.selected) el.selected = true;
  if (attrs?.value !== undefined) el.value = String(attrs.value);
  const selectedOpt = el.children.find((c) => c && c.selected);
  if (tag === "select" && selectedOpt) el.value = selectedOpt.value;
  return el;
}

async function loadFallbackModule({ apiImpl = async () => ({}), toastImpl = () => {} } = {}) {
  const context = vm.createContext({
    console,
    encodeURIComponent,
    JSON,
    Object,
    Array,
    String,
    Boolean,
    Number,
    Math,
    Promise,
  });
  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", WEB), "utf8"), { context });
  await cfgMod.link(() => { throw new Error("unexpected plugin-configs import"); });
  await cfgMod.evaluate();

  const stubs = {
    "./dom.js": { h: (tag, attrs, ...children) => makeFakeElement(tag, attrs, children) },
    "./i18n.js": { t: (k) => k },
    "./api.js": { api: apiImpl },
    "./components.js": { toast: toastImpl },
    "./plugin-core.js": { pluginRegistry: { createScope: () => ({ registerSlot() {}, dispose() {} }) } },
  };
  const fbMod = new vm.SourceTextModule(await readFile(new URL("plugin-fallback-chain.js", WEB), "utf8"), { context });
  await fbMod.link((spec) => {
    if (spec === "./plugin-configs.js") return cfgMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected plugin-fallback-chain import ${spec}`);
  });
  await fbMod.evaluate();
  return fbMod.namespace;
}

test("fallback-chain plugin defaults OFF and has declarative schema", async () => {
  const { isFallbackChainEnabled, setFallbackChainEnabled } = await loadFallbackModule();
  const store = memStorage();
  assert.equal(OFFICIAL_PLUGIN_STATE_SPECS[FALLBACK_CHAIN_PLUGIN_ID].defaultEnabled, false);
  assert.equal(isFallbackChainEnabled(store), false);
  setFallbackChainEnabled(true, store);
  assert.equal(isFallbackChainEnabled(store), true);
  setFallbackChainEnabled(false, store);
  assert.equal(isFallbackChainEnabled(store), false);

  const schema = getOfficialPluginSchema(FALLBACK_CHAIN_PLUGIN_ID);
  assert.ok(schema?.properties?.apply_all);
  assert.ok(schema?.properties?.trigger_quota);
  assert.ok(schema?.properties?.trigger_error);
  assert.ok(schema?.properties?.chain);
  assert.equal(schema.properties.chain.type, "fallback_chain");
});

test("parseFallbackChain strips shell, invalid entries, and caps at 16", async () => {
  const { parseFallbackChain } = await loadFallbackModule();
  const raw = JSON.stringify([
    { platform: "shell" },
    { platform: "Codex", model: "gpt-6.3-astra", effort: "high", model_account: "ma_abc", access_mode: "PLAN" },
    null,
    { platform: "" },
    ...Array.from({ length: 20 }, (_, i) => ({ platform: "claude", model: `m-${i}` })),
  ]);
  const parsed = parseFallbackChain(raw);
  assert.equal(parsed.length, 16);
  assert.deepEqual(JSON.parse(JSON.stringify(parsed[0])), {
    platform: "codex",
    model: "gpt-6.3-astra",
    effort: "high",
    model_account: "ma_abc",
    access_mode: "plan",
  });
  assert.deepEqual(JSON.parse(JSON.stringify(parseFallbackChain("not json"))), []);
  assert.deepEqual(JSON.parse(JSON.stringify(parseFallbackChain(""))), []);
});

test("syncFallbackChainPlugin registers slot only when enabled and disposes cleanly", async () => {
  const { setFallbackChainEnabled, syncFallbackChainPlugin } = await loadFallbackModule();
  const store = memStorage();
  let slots = 0;
  let disposed = false;
  const fakeRegistry = {
    createScope: () => ({
      registerSlot: () => { slots += 1; },
      dispose: () => { disposed = true; },
    }),
  };
  assert.equal(syncFallbackChainPlugin({}, { registry: fakeRegistry, storage: store }), null);
  assert.equal(slots, 0);
  setFallbackChainEnabled(true, store);
  const scope = syncFallbackChainPlugin({}, { registry: fakeRegistry, storage: store });
  assert.ok(scope);
  assert.equal(slots, 1);
  scope.dispose();
  assert.equal(disposed, true);
});

test("buildSessionFallbackSelect patches mode and rolls back on failure", async () => {
  const calls = [];
  const toasts = [];
  let failNext = false;
  const { buildSessionFallbackSelect } = await loadFallbackModule({
    apiImpl: async (url, opts) => {
      calls.push({ url, opts });
      if (failNext) throw new Error("boom");
      return { ok: true };
    },
    toastImpl: (msg, kind) => toasts.push({ msg, kind }),
  });

  const session = { id: "s_20261229123456abcdef", fallback_chain_mode: "on" };
  const sel = buildSessionFallbackSelect({}, session);
  assert.equal(sel.value, "on");

  sel.value = "off";
  await sel.dispatchEvent({ type: "change" });
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, "/api/agent-sessions/s_20261229123456abcdef");
  assert.deepEqual(JSON.parse(JSON.stringify(calls[0].opts)), { method: "PATCH", body: { fallback_chain_mode: "off" } });
  assert.equal(session.fallback_chain_mode, "off");
  assert.equal(toasts[0].kind, "ok");

  failNext = true;
  sel.value = "";
  await sel.dispatchEvent({ type: "change" });
  assert.equal(sel.value, "off");
  assert.equal(session.fallback_chain_mode, "off");
  assert.equal(toasts[1].kind, "err");
});
