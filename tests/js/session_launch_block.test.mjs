// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// D-0043 / D-0044: the Run button and the composer are disabled up front for
// viewers and for members the server will not run sessions for.
import { test } from "node:test";
import assert from "node:assert/strict";
import { sessionLaunchBlock } from "../../ark_studio/web/js/session-model.js";

test("writers and local mode may launch", () => {
  assert.equal(sessionLaunchBlock({ permission: "write" }), null);
  assert.equal(sessionLaunchBlock({ permission: "admin", launch: { allowed: true } }), null);
  assert.equal(sessionLaunchBlock({ permission: "read", local: true }), null);
  assert.equal(sessionLaunchBlock(), null);
});

test("a viewer is blocked before the presets load", () => {
  const block = sessionLaunchBlock({ permission: "read" });
  assert.equal(block.code, "SESSION_WRITE_REQUIRED");
  assert.match(block.message, /write access/);
});

test("the server's launch block wins, with its own reason", () => {
  const launch = { allowed: false, code: "LINUX_ACCOUNT_REQUIRED", message: "Ask an admin for a Linux account." };
  assert.deepEqual(sessionLaunchBlock({ permission: "write", launch }), { code: "LINUX_ACCOUNT_REQUIRED", message: launch.message });
  const t = (key) => `zh:${key}`;
  assert.deepEqual(sessionLaunchBlock({ launch: { allowed: false, code: "SESSION_WRITE_REQUIRED" } }, { t }),
    { code: "SESSION_WRITE_REQUIRED", message: "zh:session.launch.read_only" });
});
