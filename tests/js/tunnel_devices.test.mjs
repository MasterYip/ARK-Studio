// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  buildDeployCommand,
  buildVerifyCommands,
  tunnelConnectCommand,
  normalizePreferredDevices,
} from "../../ark_studio/web/js/deploy-command-model.js";

test("T-0929: deploy-command-model supports general tunnel mode without mandatory --dir", () => {
  const res = buildDeployCommand(
    {
      mode: "tunnel",
      workerServer: "https://ark.example.com",
      workerToken: "arka_test_tok",
      workerName: "lab-4090",
      workerScope: "org",
      workerReadOnly: true,
    },
    { origin: "https://ark.example.com" },
  );
  assert.ok(res.command.startsWith("ark-server tunnel"));
  assert.ok(res.command.includes("--server https://ark.example.com"));
  assert.ok(res.command.includes("--token arka_test_tok"));
  assert.ok(res.command.includes("--name lab-4090"));
  assert.ok(res.command.includes("--scope org"));
  assert.ok(res.command.includes("--read-only"));
  assert.ok(!res.command.includes("--worker-dir"), "tunnel mode must not require --worker-dir");
  assert.deepEqual(res.warnings, []);
  const verify = buildVerifyCommands({ mode: "tunnel" });
  assert.ok(verify.includes("ark-server device list"));
});

test("T-0929: tunnelConnectCommand and normalizePreferredDevices helpers", () => {
  const cmd = tunnelConnectCommand("https://ark.example.com/", "arka_abc", { scope: "project", name: "mac-studio" });
  assert.equal(cmd, 'ark-server tunnel --server https://ark.example.com --token "arka_abc" --name mac-studio --scope project');
  const bare = tunnelConnectCommand("https://ark.example.com");
  assert.equal(bare, 'ark-server tunnel --server https://ark.example.com --token "$ARK_TOKEN" --name MyDevice');
  assert.deepEqual(normalizePreferredDevices(["dev-1", " dev-2 ", "dev-1", ""]), ["dev-1", "dev-2"]);
  assert.deepEqual(normalizePreferredDevices("a, b, a"), ["a", "b"]);
});
