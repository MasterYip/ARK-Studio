// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for Settings > Personal > My devices (T-1067).
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import { visibleWorkerOptions } from "../../ark_studio/web/js/deploy-command-model.js";

const ROOT = path.resolve(import.meta.dirname, "../..");

test("T-1067: visibleWorkerOptions hides stale offline devices unless selected", () => {
  const workers = [
    { id: "pc-a", name: "node-a", online: true },
    { id: "pc-b", name: "node-b", online: true },
    { id: "pc-backup", name: "node-backup", online: false },
  ];
  assert.deepEqual(
    visibleWorkerOptions(workers, "").map((w) => w.id),
    ["pc-a", "pc-b"],
  );
  assert.deepEqual(
    visibleWorkerOptions(workers, "pc-backup").map((w) => w.id),
    ["pc-a", "pc-b", "pc-backup"],
  );
  assert.deepEqual(visibleWorkerOptions(null, ""), []);
});

test("T-1067: Settings Personal My devices mounts remote computers above flattened phone panel", () => {
  const settingsSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/settings.js"), "utf8");
  assert.match(settingsSrc, /mobile:\s*pairedDevice\s*\?\s*\[mobilePanel\]\s*:\s*\[tunnelDevicesListPanel\(ctx,\s*\{\s*compact:\s*true\s*\}\),\s*mobilePanel\]/);
  assert.match(settingsSrc, /const mobileAppsBox = h\("div",\s*\{\s*class:\s*"mobile-apps-flat"\s*\},\s*mobilePwaRow,\s*androidAppsBox\(\)\);/);
  assert.doesNotMatch(settingsSrc, /id:\s*"mobile-apps"/);
  assert.match(settingsSrc, /class:\s*"my-devices-adv mobile-pair-adv"/);
  const tunnelSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/tunnel-devices-panel.js"), "utf8");
  assert.match(tunnelSrc, /groupTunnelDevices/);
  assert.match(tunnelSrc, /devices\.add_new_computer/);
  assert.match(tunnelSrc, /data-forget-device/);
  assert.match(fs.readFileSync(path.join(ROOT, "ark_studio/web/index.html"), "utf8"), /css\/my-devices\.css/);
  assert.match(fs.readFileSync(path.join(ROOT, "ark_studio/web/sw.js"), "utf8"), /"\.\/css\/my-devices\.css"/);
});
