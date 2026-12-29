// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import test from "node:test";

import {
  buildDeployCommand,
  buildVerifyCommands,
  tunnelConnectCommand,
  normalizePreferredDevices,
  groupTunnelDevices,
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

test("T-1083: groupTunnelDevices merges workstation-a derived paths and keeps workstation-b-backup separate", () => {
  const input = [
    {
      id: "pc-a1b2c3d4e503",
      name: "workstation-b",
      owner: "alice",
      os: "windows",
      arch: "amd64",
      root_name: "projects",
      client_version: "v2.5.0",
      synced_files: 202,
      last_seen_at: "2026-12-27T13:40:00Z",
      online: true,
    },
    {
      id: "pc-a1b2c3d4e501",
      name: "workstation-a",
      owner: "alice",
      os: "windows",
      arch: "amd64",
      root_name: "projects",
      client_version: "v2.5.0",
      synced_files: 364,
      last_seen_at: "2026-12-27T13:40:00Z",
      online: true,
    },
    {
      id: "pc-a1b2c3d4e501-a3c3d8",
      name: "workstation-a",
      owner: "alice",
      os: "windows",
      arch: "amd64",
      root_name: "ARK Studio",
      client_version: "v2.5.2",
      synced_files: 520,
      last_seen_at: "2026-12-27T13:41:00Z",
      online: true,
      allow_exec: true,
    },
    {
      id: "pc-a1b2c3d4e501-e720ec",
      name: "workstation-a",
      owner: "alice",
      os: "windows",
      arch: "amd64",
      root_name: "Downloads",
      client_version: "v2.5.2",
      synced_files: 0,
      last_seen_at: "2026-12-27T13:46:00Z",
      online: true,
      allow_unrestricted_fs: true,
    },
    {
      id: "pc-a1b2c3d4e503-backup",
      name: "workstation-b-backup",
      owner: "alice",
      os: "windows",
      arch: "amd64",
      root_name: "ws",
      client_version: "v2.3.3",
      synced_files: 0,
      last_seen_at: "2026-12-26T10:00:00Z",
      online: false,
    },
  ];

  const grouped = groupTunnelDevices(input);
  assert.equal(grouped.length, 3);
  assert.deepEqual(grouped.map((d) => d.id), ["pc-a1b2c3d4e503", "pc-a1b2c3d4e501", "pc-a1b2c3d4e503-backup"]);

  const wsA = grouped[1];
  assert.equal(wsA.name, "workstation-a");
  assert.equal(wsA.online, true);
  assert.equal(wsA.client_version, "v2.5.2");
  assert.equal(wsA.synced_files, 884);
  assert.equal(wsA.last_seen_at, "2026-12-27T13:46:00Z");
  assert.equal(wsA.allow_exec, true);
  assert.equal(wsA.allow_unrestricted_fs, true);
  assert.deepEqual(wsA.member_ids, ["pc-a1b2c3d4e501", "pc-a1b2c3d4e501-a3c3d8", "pc-a1b2c3d4e501-e720ec"]);
  assert.deepEqual(wsA.offline_ids, []);
  assert.deepEqual(
    wsA.paths.map((p) => [p.label, p.files, p.online]),
    [
      ["projects", 364, true],
      ["ARK Studio", 520, true],
      ["Downloads", 0, true],
    ],
  );
  assert.deepEqual(grouped[2].offline_ids, ["pc-a1b2c3d4e503-backup"]);
});

test("T-1083: groupTunnelDevices guards owner/os/name boundaries and dedupes work_roots", () => {
  const grouped = groupTunnelDevices([
    {
      id: "pc-abc123-111111",
      name: "Workstation",
      owner: "alice",
      os: "windows",
      root_name: "ARK Studio",
      synced_files: 10,
      online: false,
      capabilities: { work_roots: ["C:\\Users\\alice\\ARK Studio\\", "C:\\Users\\alice\\Docs"] },
    },
    {
      id: "pc-abc123",
      name: "Workstation",
      owner: "alice",
      os: "windows",
      root_name: "projects",
      synced_files: 20,
      online: true,
      capabilities: { work_roots: ["c:/users/alice/docs", "C:\\Users\\alice\\projects"] },
    },
    {
      id: "pc-abc123-222222",
      name: "Workstation",
      owner: "bob",
      os: "windows",
      root_name: "projects",
      online: true,
    },
    {
      id: "pc-abc123-333333",
      name: "Workstation",
      owner: "alice",
      os: "linux",
      root_name: "repo",
      online: true,
    },
    {
      id: "pc-abc123-444444",
      name: "Workstation-Alt",
      owner: "alice",
      os: "windows",
      root_name: "other",
      online: false,
    },
    {
      id: "pc-abc123-backup",
      name: "Workstation",
      owner: "alice",
      os: "windows",
      root_name: "bak",
      online: false,
    },
    {
      id: "legacy-old-ws",
      name: "OldWS",
      owner: "alice",
      os: "windows",
      root_name: "LegacyDir",
      synced_files: 5,
      online: false,
    },
  ]);
  // Add explicit legacy_ids check in a second call
  const withLegacy = groupTunnelDevices([
    {
      id: "pc-main",
      name: "MainBox",
      owner: "alice",
      os: "linux",
      legacy_ids: ["pc-old-a", "pc-other-owner"],
      online: false,
      capabilities: { work_roots: ["/home/alice/work", "/home/alice/work/"] },
    },
    {
      id: "pc-old-a",
      name: "MainBox Legacy",
      owner: "alice",
      os: "linux",
      root_name: "data",
      synced_files: 7,
      online: true,
      capabilities_list: ["fs_unrestricted"],
    },
    {
      id: "pc-other-owner",
      name: "MainBox",
      owner: "bob",
      os: "linux",
      online: false,
    },
    {
      id: "pc-child-p",
      name: "MainBox Child",
      owner: "alice",
      os: "linux",
      primaryID: "pc-main",
      root_name: "work",
      synced_files: 3,
      online: false,
    },
  ]);

  assert.equal(grouped.length, 6);
  const aliceMain = grouped.find((d) => d.id === "pc-abc123");
  assert.ok(aliceMain);
  assert.equal(aliceMain.online, true);
  assert.equal(aliceMain.synced_files, 30);
  assert.deepEqual(aliceMain.offline_ids, ["pc-abc123-111111"]);
  assert.deepEqual(
    aliceMain.paths.map((p) => [p.label, p.files]),
    [
      ["projects", 20],
      ["ARK Studio", 10],
      ["docs", null],
    ],
  );

  assert.equal(withLegacy.length, 2);
  const mainDev = withLegacy.find((d) => d.id === "pc-main");
  assert.ok(mainDev);
  assert.equal(mainDev.online, true);
  assert.equal(mainDev.allow_unrestricted_fs, true);
  assert.equal(mainDev.synced_files, 10);
  assert.deepEqual(mainDev.offline_ids, ["pc-main", "pc-child-p"]);
  assert.deepEqual(mainDev.paths.map((p) => p.label), ["data", "work"]);
});

test("T-1083: groupTunnelDevices merges sibling derived IDs without bare base ID and handles empty input", () => {
  assert.deepEqual(groupTunnelDevices(null), []);
  assert.deepEqual(groupTunnelDevices([]), []);
  const res = groupTunnelDevices([
    { id: "pc-999-aaaaaa", name: "Mini", owner: "u1", os: "darwin", root_name: "src", synced_files: 4, online: false },
    { id: "pc-999-bbbbbb", name: "Mini", owner: "u1", os: "darwin", root_name: "docs", synced_files: 6, online: true },
  ]);
  assert.equal(res.length, 1);
  assert.equal(res[0].id, "pc-999-bbbbbb");
  assert.equal(res[0].online, true);
  assert.equal(res[0].synced_files, 10);
  assert.deepEqual(res[0].offline_ids, ["pc-999-aaaaaa"]);
});

test("T-1099: preferred picker, badges, and local worker card all group multi-root workers", () => {
  const tunnelSrc = fs.readFileSync("ark_studio/web/js/tunnel-devices-panel.js", "utf8");
  const wsSrc = fs.readFileSync("ark_studio/web/js/session-workspace.js", "utf8");
  const sbSrc = fs.readFileSync("ark_studio/web/js/session-sidebar.js", "utf8");
  const tasksSrc = fs.readFileSync("ark_studio/web/js/views/tasks.js", "utf8");
  const cardSrc = fs.readFileSync("ark_studio/web/js/remote-worker-card.js", "utf8");
  assert.match(tunnelSrc, /const list = groupTunnelDevices\(/);
  assert.match(tunnelSrc, /memberIds\.some\(\(id\) => selectedSet\.has\(id\)\)/);
  assert.match(wsSrc, /onlinePcCount = groupTunnelDevices\(onlineWorkers\)\.length/);
  assert.match(sbSrc, /groupTunnelDevices\(onlineWorkers\)\.length/);
  assert.match(tasksSrc, /onlinePcCount = groupTunnelDevices\(online\)\.length/);
  assert.match(cardSrc, /const groupedOnline = groupTunnelDevices\(onlineWorkers\)/);
});

test("T-1099: groupTunnelDevices is idempotent on server-grouped GET /api/devices payloads", () => {
  const serverGrouped = [{
    id: "pc-a1b2c3d4e501",
    name: "workstation-a",
    owner: "alice",
    os: "windows",
    root_name: "projects",
    roots: ["projects", "ARK Studio", "Downloads"],
    root_count: 3,
    member_ids: ["pc-a1b2c3d4e501", "pc-a1b2c3d4e501-a3c3d8", "pc-a1b2c3d4e501-e720ec"],
    offline_ids: ["pc-a1b2c3d4e501-e720ec"],
    synced_files: 884,
    online: true,
    paths: [
      { id: "pc-a1b2c3d4e501", root_name: "projects", online: true, synced_files: 364 },
      { id: "pc-a1b2c3d4e501-a3c3d8", root_name: "ARK Studio", online: true, synced_files: 520 },
      { id: "pc-a1b2c3d4e501-e720ec", root_name: "Downloads", online: false, synced_files: 0 },
    ],
  }];
  const once = groupTunnelDevices(serverGrouped);
  const twice = groupTunnelDevices(once);
  for (const out of [once, twice]) {
    assert.equal(out.length, 1);
    assert.deepEqual(out[0].member_ids, ["pc-a1b2c3d4e501", "pc-a1b2c3d4e501-a3c3d8", "pc-a1b2c3d4e501-e720ec"]);
    assert.deepEqual(out[0].offline_ids, ["pc-a1b2c3d4e501-e720ec"]);
    assert.equal(out[0].synced_files, 884);
    assert.deepEqual(
      out[0].paths.map((p) => [p.label, p.files, p.online]),
      [
        ["projects", 364, true],
        ["ARK Studio", 520, true],
        ["Downloads", 0, false],
      ],
    );
  }
});
