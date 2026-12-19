// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for T-0727 assistant-models-model.js, asset wiring, and EN/ZH i18n parity.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const ROOT = new URL("../../", import.meta.url);
const readRepo = (rel) => readFile(new URL(rel, ROOT), "utf8");

const source = await readRepo("ark_studio/web/js/assistant-models-model.js");
const mod = new vm.SourceTextModule(source, { identifier: "assistant-models-model.js" });
await mod.link(() => { throw new Error("assistant-models-model.js must stay a zero-import leaf module"); });
await mod.evaluate();
const m = mod.namespace;

function memoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
  };
}

test("normalizeModelName and normalizeModelList validate, trim, dedupe, and prepend default", () => {
  assert.equal(m.normalizeModelName("  gpt-4o  "), "gpt-4o");
  assert.equal(m.normalizeModelName(""), "");
  assert.equal(m.normalizeModelName("bad model"), "");
  assert.equal(m.normalizeModelName("bad\nmodel"), "");
  assert.equal(m.normalizeModelName("a".repeat(121)), "");

  assert.deepEqual(
    m.normalizeModelList([" gpt-4o ", "bad space", "o3-mini", "gpt-4o"], "gpt-4.1"),
    ["gpt-4.1", "gpt-4o", "o3-mini"],
  );
  assert.deepEqual(m.normalizeModelList([], "gpt-4o", { includeDefaultWhenEmpty: false }), []);
  assert.deepEqual(m.normalizeModelList([], "gpt-4o", { includeDefaultWhenEmpty: true }), ["gpt-4o"]);

  const added = m.addModelToList(["gpt-4o"], "o3-mini");
  assert.equal(added.added, true);
  assert.deepEqual(added.list, ["gpt-4o", "o3-mini"]);
  assert.deepEqual(m.removeModelFromList(added.list, "gpt-4o"), ["o3-mini"]);
});

test("per-(user, base_url) localStorage persistence isolates users & endpoints and falls back safely", () => {
  const storage = memoryStorage();
  const k1 = m.modelSelectionStorageKey("alice", "https://API.OpenAI.com/v1/");
  const k2 = m.modelSelectionStorageKey("alice", "https://api.openai.com/v1");
  const k3 = m.modelSelectionStorageKey("bob", "https://api.openai.com/v1");
  const k4 = m.modelSelectionStorageKey("alice", "https://api.deepseek.com/v1");
  assert.equal(k1, k2);
  assert.notEqual(k1, k3);
  assert.notEqual(k1, k4);

  m.saveSelectedModel({ user: "alice", baseUrl: "https://api.openai.com/v1", model: "o3-mini", storage });
  assert.equal(
    m.loadSelectedModel({
      user: "alice",
      baseUrl: "https://api.openai.com/v1/",
      availableModels: ["gpt-4o", "o3-mini"],
      defaultModel: "gpt-4o",
      storage,
    }),
    "o3-mini",
  );
  // Different base_url falls back to defaultModel instead of leaking o3-mini.
  assert.equal(
    m.loadSelectedModel({
      user: "alice",
      baseUrl: "https://api.deepseek.com/v1",
      availableModels: ["deepseek-chat", "deepseek-reasoner"],
      defaultModel: "deepseek-chat",
      storage,
    }),
    "deepseek-chat",
  );
  // If stored model is removed from availableModels, falls back to defaultModel.
  assert.equal(
    m.loadSelectedModel({
      user: "alice",
      baseUrl: "https://api.openai.com/v1",
      availableModels: ["gpt-4o"],
      defaultModel: "gpt-4o",
      storage,
    }),
    "gpt-4o",
  );
});

test("filterModels and buildAutocompleteOptions rank exact/prefix/substring/fuzzy matches with detected priority", () => {
  const opts = m.buildAutocompleteOptions({
    detected: ["gpt-4.1-mini", "gpt-4o-mini"],
    enabled: ["gpt-4o-mini", "custom-model"],
    baseUrl: "https://api.openai.com/v1",
    query: "gpt-4o",
  });
  assert.equal(opts[0].id, "gpt-4o");
  assert.equal(opts[1].id, "gpt-4o-mini");
  assert.equal(opts[1].source, "detected");
  assert.equal(opts[1].selected, true);

  const fuzzy = m.filterModels(["claude-sonnet-4-6", "deepseek-chat", "qwen-plus"], "cs46");
  assert.deepEqual(fuzzy, ["claude-sonnet-4-6"]);
});

test("resolveLayerModelsState mirrors 3-layer cascade and blocks cross-base_url leakage", () => {
  const globalAssistant = { base_url: "https://global.example/v1", models: ["g-1", "g-2"] };
  const projectAssistant = { base_url: "https://proj.example/v1", models: ["p-1", "p-2"] };

  // Personal without own base_url inherits project models.
  const inheritProj = m.resolveLayerModelsState({
    layer: "personal",
    ownModels: [],
    ownBaseUrl: "",
    projectAssistant,
    globalAssistant,
    defaultModel: "p-1",
  });
  assert.equal(inheritProj.activeSource, "project");
  assert.equal(inheritProj.blockedByBaseUrl, false);
  assert.deepEqual(inheritProj.activeModels, ["p-1", "p-2"]);

  // Personal overrides base_url without own models -> parent models blocked!
  const isolated = m.resolveLayerModelsState({
    layer: "personal",
    ownModels: [],
    ownBaseUrl: "https://custom.example/v1",
    projectAssistant,
    globalAssistant,
    defaultModel: "custom-default",
  });
  assert.equal(isolated.blockedByBaseUrl, true);
  assert.equal(isolated.activeSource, "none");
  assert.deepEqual(isolated.activeModels, ["custom-default"]);

  // Project overrides base_url without own models -> global models blocked!
  const projIsolated = m.resolveLayerModelsState({
    layer: "project",
    ownModels: [],
    ownBaseUrl: "https://proj.example/v1",
    globalAssistant,
    defaultModel: "proj-m",
  });
  assert.equal(projIsolated.blockedByBaseUrl, true);
  assert.deepEqual(projIsolated.activeModels, ["proj-m"]);
});

test("T-0727 web assets, sw.js precache, CSS rules, and EN/ZH i18n parity are wired", async () => {
  const [sw, html, css, enMod, zhMod] = await Promise.all([
    readRepo("ark_studio/web/sw.js"),
    readRepo("ark_studio/web/index.html"),
    readRepo("ark_studio/web/css/assistant-models.css"),
    import(new URL("ark_studio/web/js/i18n-en.js", ROOT)),
    import(new URL("ark_studio/web/js/i18n-zh.js", ROOT)),
  ]);

  assert.ok(html.includes("./css/assistant-models.css"), "index.html must preload assistant-models.css");
  for (const asset of [
    "./css/assistant-models.css",
    "./js/assistant-models-model.js",
    "./js/assistant-models-ui.js",
    "./js/assistant-models-modal.js",
    "./js/views/assistant-settings-panel.js",
  ]) {
    assert.ok(sw.includes(`"${asset}"`), `sw.js must precache ${asset}`);
  }
  const cacheMatch = sw.match(/ark-shell-v(\d+)/);
  assert.ok(cacheMatch && Number(cacheMatch[1]) >= 747, "sw.js CACHE_VERSION must be bumped >= ark-shell-v747");

  const strippedCss = css.replace(/\/\*[\s\S]*?\*\//g, "");
  assert.doesNotMatch(strippedCss, /#[0-9a-fA-F]{3,8}\b/, "assistant-models.css must use CSS variables, no bare hex");
  assert.doesNotMatch(strippedCss, /backdrop-filter\s*:\s*blur/i, "assistant-models.css must not use backdrop-filter blur");

  const keys = [
    "settings.api.hierarchy_label",
    "settings.api.layer_global",
    "settings.api.layer_project",
    "settings.api.layer_personal",
    "settings.api.detect_models",
    "settings.api.detecting_models",
    "settings.api.detect_ok",
    "settings.api.detect_manual_fallback",
    "settings.api.models_list_title",
    "settings.api.models_isolated_hint",
    "settings.api.edit_config",
    "settings.api.configure_cta",
    "settings.api.set_default",
    "settings.api.default_badge",
    "settings.api.add_model_btn",
    "settings.api.add_model_placeholder",
    "composer.model_search_placeholder",
    "composer.configure_models",
  ];
  for (const k of keys) {
    assert.equal(typeof enMod.EN[k], "string", `EN missing ${k}`);
    assert.ok(enMod.EN[k].trim().length > 0, `EN empty ${k}`);
    assert.equal(typeof zhMod.ZH[k], "string", `ZH missing ${k}`);
    assert.ok(zhMod.ZH[k].trim().length > 0, `ZH empty ${k}`);
  }
});
