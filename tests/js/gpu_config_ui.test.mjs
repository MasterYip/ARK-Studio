// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import { ZH as zh } from "../../ark_studio/web/js/i18n-zh.js";
import { EN as en } from "../../ark_studio/web/js/i18n-en.js";

test("openGpuAdminSettings sets admin/gpu tab and navigates to settings", async () => {
  const store = new Map();
  globalThis.location = { search: "", href: "http://127.0.0.1:8890/" };
  globalThis.document = { documentElement: { lang: "", dataset: {} }, baseURI: "http://127.0.0.1:8890/" };
  globalThis.localStorage = {
    setItem(k, v) { store.set(k, v); },
    getItem(k) { return store.get(k); },
  };
  const { openGpuAdminSettings } = await import("../../ark_studio/web/js/gpu-note.js");
  let navigated = null;
  openGpuAdminSettings({ navigateWorkspace: (p) => { navigated = p; } });
  assert.equal(store.get("ark.settingsTab"), "gpu");
  assert.equal(store.get("ark.settingsScope"), "admin");
  assert.equal(navigated, "settings");
});

test("GPU admin config and Setup auto-compute i18n keys exist in zh and en", () => {
  const requiredKeys = [
    "settings.gpu.add_server",
    "settings.gpu.edit_server",
    "settings.gpu.manage_lead",
    "settings.gpu.scope_all",
    "settings.gpu.scope_projects",
    "settings.gpu.scope_project",
    "settings.gpu.field_name",
    "settings.gpu.field_backend",
    "settings.gpu.field_scope",
    "settings.gpu.field_script",
    "settings.gpu.field_inject_env",
    "settings.gpu.save_server",
    "settings.gpu.saved_toast",
    "settings.gpu.toggled_on",
    "settings.gpu.toggled_off",
    "setupres.auto_compute_title",
    "setupres.auto_compute_hint",
    "setupres.auto_compute_manage",
  ];
  for (const k of requiredKeys) {
    assert.ok(typeof zh[k] === "string" && zh[k].length > 0, `missing zh key: ${k}`);
    assert.ok(typeof en[k] === "string" && en[k].length > 0, `missing en key: ${k}`);
  }
});

test("api.js wires GPU admin config endpoints and settings/setup views reference them", () => {
  const root = path.resolve(import.meta.dirname, "../..");
  const apiSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/api.js"), "utf8");
  assert.match(apiSrc, /gpuAdminServers:\s*\(\)\s*=>\s*request\("\/api\/gpu\/admin\/servers"\)/);
  assert.match(apiSrc, /gpuServerUpsert:\s*\(body\)\s*=>\s*request\("\/api\/gpu\/servers\/upsert"/);
  assert.match(apiSrc, /gpuServerToggle:\s*\(body\)\s*=>\s*request\("\/api\/gpu\/servers\/toggle"/);

  const settingsSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/settings.js"), "utf8");
  const gpuModalSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/gpu-admin-modal.js"), "utf8");
  assert.match(settingsSrc, /api\.gpuAdminServers\(\)/);
  assert.match(gpuModalSrc, /api\.gpuServerUpsert\(payload\)/);
  assert.match(settingsSrc, /api\.gpuServerToggle\(/);

  const setupSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/setup-resources.js"), "utf8");
  const computeCardSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/setup-compute-card.js"), "utf8");
  assert.match(setupSrc, /splitComputeServersByScope/);
  assert.match(setupSrc, /renderAutoComputeCard/);
  assert.match(computeCardSrc, /data-setup-auto-compute/);
  assert.match(setupSrc, /openGpuAdminSettings\(ctx\)/);
});
