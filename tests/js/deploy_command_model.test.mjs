// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  INSTALL_SCRIPT_URL,
  shellQuote,
  buildDeployCommand,
  buildVerifyCommands,
  saveDeployDraft,
  loadDeployDraft,
} from "../../ark_studio/web/js/deploy-command-model.js";

test("shellQuote keeps safe tokens bare and safely quotes spaces and single quotes", () => {
  assert.equal(shellQuote("/data/workspace"), "/data/workspace");
  assert.equal(shellQuote("https://ark.example.com"), "https://ark.example.com");
  assert.equal(shellQuote("/data/my project"), "'/data/my project'");
  assert.equal(shellQuote("it's"), "'it'\\''s'");
  assert.equal(shellQuote(""), "''");
});

test("buildDeployCommand generates worker mode with multi-dir, origin fallback, and token placeholder", () => {
  const res = buildDeployCommand(
    {
      mode: "worker",
      workerName: "gpu-box-1",
      workerDirs: ["/data/repo-a", "/data/my repo b"],
      workerReadOnly: true,
      workerNoExec: true,
    },
    { origin: "https://ark.example.com/" },
  );
  assert.ok(res.command.startsWith("curl -fsSL https://ark.example.com/install.sh | bash -s --"));
  assert.ok(res.command.includes("--mode worker"));
  assert.ok(res.command.includes("--worker-server https://ark.example.com"));
  assert.ok(res.command.includes('--worker-token "$ARK_TOKEN"'));
  assert.ok(res.command.includes("--worker-dir /data/repo-a"));
  assert.ok(res.command.includes("--worker-dir '/data/my repo b'"));
  assert.ok(res.command.includes("--worker-name gpu-box-1"));
  assert.ok(res.command.includes("--worker-read-only"));
  assert.ok(res.command.includes("--worker-no-exec"));
  assert.deepEqual(res.warnings, ["missing_token"]);
  assert.equal(res.docsAnchor, "#remote-worker");

  const rootWarn = buildDeployCommand({ mode: "worker", workerServer: "https://ark.example.com", workerToken: "arka_x", workerDirs: ["/"] });
  assert.ok(rootWarn.warnings.includes("root_dir"));
});

test("buildDeployCommand generates both mode in single-line with real token and server flags", () => {
  const res = buildDeployCommand({
    mode: "both",
    port: "9090",
    root: "/srv/ark/projects",
    publicUrl: "https://new-ark.example.com/",
    trustProxy: false,
    workerServer: "https://ark.example.com",
    workerToken: "arka_test_secret_123",
    workerDirs: ["/data/ws"],
    workerName: "node-9",
    dryRun: true,
    singleLine: true,
  });
  assert.ok(!res.command.includes("\n"), "singleLine must produce a single line");
  assert.ok(res.command.includes("--mode both"));
  assert.ok(res.command.includes("--port 9090"));
  assert.ok(res.command.includes("--root /srv/ark/projects"));
  assert.ok(res.command.includes("--public-url https://new-ark.example.com"));
  assert.ok(res.command.includes("--no-trust-proxy"));
  assert.ok(res.command.includes("--worker-token arka_test_secret_123"));
  assert.ok(res.command.includes("--dry-run"));
  assert.deepEqual(res.warnings, []);
  assert.equal(res.docsAnchor, "#server-setup");
});

test("buildDeployCommand handles minimal binary mode cleanly", () => {
  const res = buildDeployCommand({ mode: "binary" });
  assert.equal(res.command, `curl -fsSL ${INSTALL_SCRIPT_URL} | bash`);
  assert.deepEqual(res.warnings, []);
});

test("buildVerifyCommands returns health and systemd commands matching mode", () => {
  const both = buildVerifyCommands({ mode: "both", port: "8890", workerName: "gpu-box", workerDirs: ["/data/ws"] });
  assert.ok(both.some((c) => c.includes("http://127.0.0.1:8890/api/health")));
  assert.ok(both.some((c) => c.includes("ark-server@main")));
  assert.ok(both.some((c) => c.includes('list-units "ark-worker@*"')));
  assert.ok(both.some((c) => c.includes("ark-worker@gpu-box")));

  const bin = buildVerifyCommands({ mode: "binary" });
  assert.ok(bin.some((c) => c.includes("ark-server version")));
});

test("buildDeployCommand switches cleanly between server and GitHub install sources", () => {
  const fromServer = buildDeployCommand(
    { mode: "worker", installSource: "server", workerToken: "arka_1", workerDirs: ["/code"] },
    { origin: "https://ark.example.com" },
  );
  assert.ok(fromServer.command.startsWith("curl -fsSL https://ark.example.com/install.sh | bash -s --"));
  assert.ok(!fromServer.command.includes("--from-github"));

  const fromGitHub = buildDeployCommand(
    { mode: "worker", installSource: "github", workerToken: "arka_1", workerDirs: ["/code"] },
    { origin: "https://ark.example.com" },
  );
  assert.ok(fromGitHub.command.startsWith(`curl -fsSL ${INSTALL_SCRIPT_URL} | bash -s --`));
  assert.ok(fromGitHub.command.includes("--from-github"));
  assert.ok(!fromGitHub.command.includes("--download-from"));

  const binServer = buildDeployCommand(
    { mode: "binary", installSource: "server" },
    { origin: "https://ark.example.com" },
  );
  assert.ok(binServer.command.startsWith("curl -fsSL https://ark.example.com/install.sh | bash -s --"));
  assert.ok(binServer.command.includes("--download-from https://ark.example.com"));

  const binGitHub = buildDeployCommand(
    { mode: "binary", installSource: "github" },
    { origin: "https://ark.example.com" },
  );
  assert.equal(binGitHub.command, `curl -fsSL ${INSTALL_SCRIPT_URL} | bash`);

  const localWarn = buildDeployCommand(
    { mode: "server", installSource: "server" },
    { origin: "http://127.0.0.1:8890" },
  );
  assert.ok(localWarn.warnings.includes("localhost_source"));
});

test("saveDeployDraft never persists workerToken into storage", () => {
  const store = new Map();
  const storage = {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => store.set(k, String(v)),
  };
  saveDeployDraft(storage, "prj_1", {
    mode: "both",
    workerName: "node-1",
    workerToken: "arka_super_secret",
    workerDirs: ["/data/a"],
  });
  const loaded = loadDeployDraft(storage, "prj_1");
  assert.equal(loaded.mode, "both");
  assert.equal(loaded.workerName, "node-1");
  assert.equal(loaded.workerToken, undefined);
  assert.ok(!JSON.stringify([...store.values()]).includes("arka_super_secret"));
});
