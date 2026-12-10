// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { aggregateRuntimePulse } from "../../ark_studio/web/js/board-model.js";

test("monitor deck widgets import their board context-menu builders (regression for T-0455 split)", async () => {
  const [agentsSrc, gpuDevSrc, homeWidgetsSrc, boardUiSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/widgets/widget-agents.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/widgets/widget-gpu-devices.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/home-widgets.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/board-ui.js", import.meta.url), "utf8"),
  ]);
  assert.match(agentsSrc, /import\s*\{[^}]*\bbuildAgentBoardMenuItems\b[^}]*\}\s*from\s*"\.\/widget-menus\.js"/);
  assert.match(gpuDevSrc, /import\s*\{[^}]*\bbuildGpuBoardMenuItems\b[^}]*\}\s*from\s*"\.\/widget-menus\.js"/);
  assert.match(gpuDevSrc, /import\s*\{[^}]*\bbuildDevicesBoardMenuItems\b[^}]*\}\s*from\s*"\.\/widget-menus\.js"/);
  assert.match(homeWidgetsSrc, /import\s*\{[^}]*\bserverJSON\b[^}]*\}\s*from\s*"\.\/widgets\/widget-shared\.js"/);
  assert.match(boardUiSrc, /onOpenDeviceSettings:\s*\(\)\s*=>/);
});

test("aggregateRuntimePulse preserves per-user devices.aliases on MyBoard", () => {
  const agg = aggregateRuntimePulse([
    {
      id: "p1",
      name: "P1",
      pulse: {
        devices: {
          aliases: { "worker:w1": "My Laptop" },
          items: [{ id: "worker:w1", label: "My Laptop", default_label: "Dev Laptop", kind: "worker", state: "online" }],
        },
      },
    },
  ]);
  assert.deepEqual(agg.devices.aliases, { "worker:w1": "My Laptop" });
});
