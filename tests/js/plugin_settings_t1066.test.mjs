// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for T-1066 / D-0911: unified plugin settings sub-view, VS Code
// non-default override sync store, official plugin schemas, and static wiring.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import {
  GIT_GRAPH_PLUGIN_ID,
  OFFICIAL_PLUGIN_SCHEMAS,
  PLUGIN_CONFIGS_KEY,
  STICKY_NOTES_PLUGIN_ID,
  adoptPluginConfigs,
  canonicalPluginId,
  computeConfigOverrides,
  getOfficialPluginSchema,
  normalizeConfigPropValue,
  onPluginConfigsChange,
  parsePluginSettingsHash,
  pluginSettingsHash,
  readAllPluginConfigs,
  readPluginConfigOverrides,
  resetPluginConfig,
  resolvePluginConfig,
  writePluginConfigOverride,
} from "../../ark_studio/web/js/plugin-configs.js";

function memStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    _map: map,
  };
}

test("T-1066: hash route helpers parse and build #/settings/plugins/<pluginId>", () => {
  assert.equal(parsePluginSettingsHash("#/settings/plugins/sticky-notes"), "sticky-notes");
  assert.equal(parsePluginSettingsHash("#/settings/plugins/git-graph?from=list"), "git-graph");
  assert.equal(parsePluginSettingsHash("#/settings/plugins/gitgraph"), "git-graph");
  assert.equal(parsePluginSettingsHash("#/settings/plugins"), "");
  assert.equal(parsePluginSettingsHash("#/settings/display"), "");
  assert.equal(parsePluginSettingsHash("#/settings/plugins/%E0%A4%A"), "");
  assert.equal(pluginSettingsHash("sticky-notes"), "#/settings/plugins/sticky-notes");
  assert.equal(pluginSettingsHash("gitgraph"), "#/settings/plugins/git-graph");
  assert.equal(pluginSettingsHash(""), "#/settings/plugins");
  assert.equal(canonicalPluginId("gitgraph"), "git-graph");
});

test("T-1066: official plugin declarative schemas match D-0911 spec", () => {
  const sn = getOfficialPluginSchema(STICKY_NOTES_PLUGIN_ID);
  assert.ok(sn);
  assert.deepEqual(sn.properties.refreshIntervalSec.options.map((o) => o.value), [30, 60, 300, 0]);
  assert.equal(sn.properties.refreshIntervalSec.default, 60);
  assert.deepEqual(sn.properties.defaultColor.enum, ["neutral", "amber", "mint", "sky", "rose"]);
  assert.equal(sn.properties.defaultColor.default, "neutral");
  assert.deepEqual(sn.properties.maxDesktopCols.options.map((o) => o.value), [2, 3, 4]);
  assert.equal(sn.properties.maxDesktopCols.default, 4);

  const gg = getOfficialPluginSchema(GIT_GRAPH_PLUGIN_ID);
  assert.ok(gg);
  assert.deepEqual(gg.properties.defaultCommitLimit.options.map((o) => o.value), [50, 100, 200, 500]);
  assert.equal(gg.properties.defaultCommitLimit.default, 100);
  assert.equal(gg.properties.showRemoteBranches.type, "boolean");
  assert.equal(gg.properties.showRemoteBranches.default, true);
  assert.equal(OFFICIAL_PLUGIN_SCHEMAS["missing-plugin"], undefined);
});

test("T-1066: normalizeConfigPropValue handles boolean, number, string, enum, select, slider", () => {
  assert.equal(normalizeConfigPropValue({ type: "boolean", default: true }, "false"), false);
  assert.equal(normalizeConfigPropValue({ type: "boolean", default: false }, "1"), true);
  assert.equal(normalizeConfigPropValue({ type: "number", default: 10, min: 1, max: 20 }, 99), 20);
  assert.equal(normalizeConfigPropValue({ type: "number", default: 10, min: 1, max: 20 }, "bad"), 10);
  assert.equal(normalizeConfigPropValue({ type: "string", default: "a" }, 42), "42");
  assert.equal(normalizeConfigPropValue({ type: "enum", enum: ["x", "y"], default: "x" }, "z"), "x");
  assert.equal(normalizeConfigPropValue({ type: "select", options: [{ value: 30 }, { value: 0 }], default: 30 }, "0"), 0);
  assert.equal(normalizeConfigPropValue({ type: "slider", min: 0, max: 1, step: 0.05, default: 0.5 }, 0.33), 0.35);
  assert.equal(normalizeConfigPropValue({ type: "slider", min: 0, max: 1, step: 0.05, default: 0.5 }, 5), 1);
});

test("T-1066: VS Code Settings Sync model stores ONLY non-default overrides and notifies sync listener", () => {
  const store = memStorage();
  const events = [];
  onPluginConfigsChange((all) => events.push(all));
  try {
    const sn = getOfficialPluginSchema(STICKY_NOTES_PLUGIN_ID);
    const gg = getOfficialPluginSchema(GIT_GRAPH_PLUGIN_ID);

    // Defaults start empty.
    assert.deepEqual(readAllPluginConfigs(store), {});
    assert.deepEqual(resolvePluginConfig(STICKY_NOTES_PLUGIN_ID, sn, store), {
      refreshIntervalSec: 60,
      defaultColor: "neutral",
      maxDesktopCols: 4,
    });

    // Non-default overrides are recorded; string "300" coerces to number 300.
    writePluginConfigOverride(STICKY_NOTES_PLUGIN_ID, "refreshIntervalSec", "300", sn, store);
    writePluginConfigOverride(STICKY_NOTES_PLUGIN_ID, "defaultColor", "amber", sn, store);
    writePluginConfigOverride(GIT_GRAPH_PLUGIN_ID, "showRemoteBranches", false, gg, store);
    assert.deepEqual(readAllPluginConfigs(store), {
      "sticky-notes": { refreshIntervalSec: 300, defaultColor: "amber" },
      "git-graph": { showRemoteBranches: false },
    });

    // Writing default value deletes that override key.
    writePluginConfigOverride(STICKY_NOTES_PLUGIN_ID, "refreshIntervalSec", 60, sn, store);
    assert.deepEqual(readPluginConfigOverrides(STICKY_NOTES_PLUGIN_ID, store), { defaultColor: "amber" });

    // Writing last override back to default deletes the plugin object cleanly.
    writePluginConfigOverride(STICKY_NOTES_PLUGIN_ID, "defaultColor", "neutral", sn, store);
    assert.deepEqual(readAllPluginConfigs(store), {
      "git-graph": { showRemoteBranches: false },
    });

    // Scope hook layers project overrides cleanly without mutating user overrides.
    assert.deepEqual(
      resolvePluginConfig(GIT_GRAPH_PLUGIN_ID, gg, store, {
        scope: "project",
        projectOverrides: { defaultCommitLimit: 500 },
      }),
      { defaultCommitLimit: 500, showRemoteBranches: false },
    );
    assert.deepEqual(readPluginConfigOverrides(GIT_GRAPH_PLUGIN_ID, store), { showRemoteBranches: false });

    // Reset clears plugin overrides and emits explicit empty map for account sync.
    const resetRes = resetPluginConfig(GIT_GRAPH_PLUGIN_ID, gg, store);
    assert.equal(resetRes.hadOverrides, true);
    assert.deepEqual(readAllPluginConfigs(store), {});
    assert.deepEqual(events.at(-1), {});

    // computeConfigOverrides omits defaults.
    assert.deepEqual(computeConfigOverrides({
      refreshIntervalSec: 60,
      defaultColor: "sky",
      maxDesktopCols: 3,
    }, sn), { defaultColor: "sky", maxDesktopCols: 3 });
  } finally {
    onPluginConfigsChange(null);
  }
});

test("T-1066: adoptPluginConfigs handles server wins, null clear, explicit empty, and offline upload", () => {
  const store = memStorage();
  // Local override uploaded once when account has never stored plugin_configs.
  store.setItem(PLUGIN_CONFIGS_KEY, JSON.stringify({ "sticky-notes": { maxDesktopCols: 2 } }));
  assert.deepEqual(adoptPluginConfigs({}, store), { "sticky-notes": { maxDesktopCols: 2 } });

  // Server value wins and replaces local cache.
  assert.equal(adoptPluginConfigs({ plugin_configs: { "git-graph": { defaultCommitLimit: 200 } } }, store), null);
  assert.deepEqual(readAllPluginConfigs(store), { "git-graph": { defaultCommitLimit: 200 } });

  // Server explicit empty object clears local overrides (does not re-upload).
  assert.equal(adoptPluginConfigs({ plugin_configs: {} }, store), null);
  assert.deepEqual(readAllPluginConfigs(store), {});

  // Server null removes localStorage key.
  assert.equal(adoptPluginConfigs({ plugin_configs: null }, store), null);
  assert.equal(store.getItem(PLUGIN_CONFIGS_KEY), null);
});

test("T-1066: static wiring checks (index.html, sw.js, plugin-settings.css, profile, panels)", async () => {
  const read = (p) => readFile(new URL(`../../${p}`, import.meta.url), "utf8");
  const [indexHtml, swJs, css, profileJs, panelJs, uiJs, stickyJs, ggJs] = await Promise.all([
    read("ark_studio/web/index.html"),
    read("ark_studio/web/sw.js"),
    read("ark_studio/web/css/plugin-settings.css"),
    read("ark_studio/web/js/profile.js"),
    read("ark_studio/web/js/plugins-panel.js"),
    read("ark_studio/web/js/plugin-settings-ui.js"),
    read("ark_studio/web/js/plugin-sticky-notes.js"),
    read("ark_studio/web/js/git-graph-plugin.js"),
  ]);

  assert.match(indexHtml, /\.\/css\/plugin-settings\.css/);
  for (const asset of ["./css/plugin-settings.css", "./js/plugin-configs.js", "./js/plugin-settings-ui.js"]) {
    assert.ok(swJs.includes(`"${asset}"`), `sw.js precaches ${asset}`);
  }
  assert.doesNotMatch(css, /backdrop-filter\s*:\s*blur/i);
  assert.doesNotMatch(css, /font-size\s*:\s*[\d.]+(?:px|rem)/i);

  assert.match(profileJs, /onPluginConfigsChange/);
  assert.match(profileJs, /adoptPluginConfigs/);
  assert.match(panelJs, /parsePluginSettingsHash/);
  assert.match(panelJs, /renderPluginDetailView/);
  assert.match(uiJs, /renderPluginConfigForm/);
  assert.match(uiJs, /data-plugin-detail-toggle/);
  assert.match(stickyJs, /getOfficialPluginSchema/);
  assert.match(ggJs, /getOfficialPluginSchema/);

  // T-1081: every pluginTitle() call passes `t`, rows use chevronRight, built-ins
  // sit right-aligned inside the single Official plugins section before optionals.
  assert.doesNotMatch(panelJs, /pluginTitle\([^)]*getLang\(\)\s*\)/);
  assert.match(panelJs, /icon\("chevronRight"/);
  assert.match(panelJs, /badge\s*&&\s*!toggle/);
  assert.doesNotMatch(panelJs, /plugins-builtin/);
  assert.ok(panelJs.indexOf("for (const manifest of coreBuiltins)") < panelJs.indexOf("for (const spec of officialOptionalPlugins)"));
});
