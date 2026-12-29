// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_presets.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPresets({ sessionPresetsImpl }) {
  const target = new EventTarget();
  const win = {
    addEventListener: (...args) => target.addEventListener(...args),
    removeEventListener: (...args) => target.removeEventListener(...args),
    dispatchEvent: (event) => target.dispatchEvent(event),
  };
  const context = vm.createContext({ window: win, CustomEvent });
  const source = await readFile(new URL("../../ark_studio/web/js/session-presets.js", import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: "session-presets.js", context });
  await mod.link(async (specifier) => {
    if (specifier === "./api.js") {
      const m = new vm.SyntheticModule(["api"], function () {
        this.setExport("api", {
          refreshProviders: async () => ({}),
          sessionPresets: sessionPresetsImpl,
        });
      }, { context });
      return m;
    }
    if (specifier === "./i18n.js") {
      return new vm.SyntheticModule(["t"], function () {
        this.setExport("t", (k) => k);
      }, { context });
    }
    if (specifier === "./launch-dialog-model.js") {
      return new vm.SyntheticModule(["presetsForProject", "composerProviders"], function () {
        this.setExport("presetsForProject", (cache, project = "") =>
          cache && Array.isArray(cache.presets) && String(cache.project || "") === String(project || "")
            ? cache.presets
            : null);
        this.setExport("composerProviders", (presets = []) => ({ providers: presets, off: [], offByProject: false }));
      }, { context });
    }
    throw new Error(`unexpected import ${specifier}`);
  });
  await mod.evaluate();
  return { mod: mod.namespace, win };
}

test("session-presets buckets per project across project switches and clears only on accounts changed", async () => {
  const calls = [];
  const pAData = { presets: [{ id: "codex" }], launch: { can_launch: true, project: "pA" } };
  const pBData = { presets: [{ id: "claude" }], launch: { can_launch: false, project: "pB" } };
  const { mod, win } = await loadPresets({
    sessionPresetsImpl: async (opts) => {
      calls.push(opts || {});
      if (S.project.id === "pA") return pAData;
      return pBData;
    },
  });

  const S = { project: { id: "pA" } };
  const events = [];
  const off = mod.onSessionPresetsChanged(S, (detail) => events.push(detail));
  try {
    await mod.loadSessionPresets(S);
    assert.deepEqual(mod.cachedSessionPresets(S).map((p) => p.id), ["codex"]);
    assert.equal(S.sessionPresetsByProject.size, 1);
    assert.equal(S.sessionLaunch.project, "pA");
    assert.equal(events.at(-1).reason, "loaded");

    // Switch to uncached project pB: keeps pA bucket, clears active view.
    S.project = { id: "pB" };
    win.dispatchEvent(new CustomEvent("ark:project-switched"));
    assert.equal(mod.cachedSessionPresets(S), null);
    assert.equal(S.sessionPresetsCache, null);
    assert.equal(S.sessionLaunch, null);
    assert.equal(S.sessionPresetsByProject.has("pA"), true);
    assert.equal(events.at(-1).reason, "project");

    await mod.loadSessionPresets(S);
    assert.deepEqual(mod.cachedSessionPresets(S).map((p) => p.id), ["claude"]);
    assert.equal(S.sessionPresetsByProject.size, 2);

    // Switch back to pA: served directly from bucket!
    S.project = { id: "pA" };
    win.dispatchEvent(new CustomEvent("ark:project-switched"));
    assert.deepEqual(mod.cachedSessionPresets(S).map((p) => p.id), ["codex"]);
    assert.equal(S.sessionLaunch.project, "pA");
    assert.equal(events.at(-1).reason, "project");

    // Model accounts changed: clears ALL buckets and forces fresh load.
    win.dispatchEvent(new CustomEvent("ark:model-accounts-changed"));
    assert.equal(S.sessionPresetsByProject.size, 0);
    assert.equal(mod.cachedSessionPresets(S), null);
    assert.equal(events.at(-1).reason, "accounts");

    await mod.loadSessionPresets(S);
    assert.deepEqual(JSON.parse(JSON.stringify(calls.at(-1))), { fresh: true });
  } finally {
    off();
  }
});

test("cachedSessionPresets falls back to legacy S.sessionPresetsCache when bucket is absent", async () => {
  const { mod } = await loadPresets({ sessionPresetsImpl: async () => ({ presets: [] }) });
  const S = {
    project: { id: "p_legacy" },
    sessionPresetsCache: { project: "p_legacy", presets: [{ id: "gemini" }] },
  };
  assert.deepEqual(mod.cachedSessionPresets(S).map((p) => p.id), ["gemini"]);
});
