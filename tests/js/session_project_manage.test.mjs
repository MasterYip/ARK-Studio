// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { hasNextTurnChanges } from "../../ark_studio/web/js/session-model.js";
import { getSessionChoices, sessionChoicesSource, accessSelectState, applyAccessSelectValue, FULL_ACCESS_MANAGE_VALUE } from "../../ark_studio/web/js/session-composer-store.js";

test("T-1107: hasNextTurnChanges detects project_manage toggle only under full_access", () => {
  const base = { id: "s_pm1", platform: "claude", model: "", effort: "", access_mode: "full_access", project_manage: false };
  assert.equal(hasNextTurnChanges(base, { access_mode: "full_access", project_manage: false }), false);
  assert.equal(hasNextTurnChanges(base, { access_mode: "full_access", project_manage: true }), true);
  assert.equal(hasNextTurnChanges({ ...base, project_manage: true }, { access_mode: "full_access", project_manage: false }), true);
  assert.equal(hasNextTurnChanges({ ...base, access_mode: "read_only", project_manage: true }, { access_mode: "read_only", project_manage: true }), false);
});

test("T-1107: composer store tracks project_manage and sidebar/workspace gate option via canCap", () => {
  const s = { id: "s_pm2", platform: "codex", access_mode: "full_access", project_manage: true };
  assert.notEqual(sessionChoicesSource(s), sessionChoicesSource({ ...s, project_manage: false }));
  const ch = getSessionChoices(s);
  assert.equal(ch.project_manage, true);
  const sRead = { id: "s_pm3", platform: "codex", access_mode: "read_only", project_manage: true };
  assert.equal(getSessionChoices(sRead).project_manage, false);

  const sidebar = fs.readFileSync("ark_studio/web/js/session-sidebar.js", "utf8");
  const workspace = fs.readFileSync("ark_studio/web/js/session-workspace.js", "utf8");
  const stream = fs.readFileSync("ark_studio/web/js/session-stream.js", "utf8");
  assert.match(sidebar, /canCap\(ctx\.S\.session, "manage_project"\)/);
  assert.match(workspace, /canCap\(ctx\.S\.session, "manage_project"\)/);
  assert.match(sidebar, /accessSelectState\(/);
  assert.match(workspace, /accessSelectState\(/);
  assert.match(stream, /opts\.project_manage = opts\.access_mode === "full_access" && Boolean\(choices\.project_manage\)/);

  const stAdmin = accessSelectState(["read_only", "full_access"], { access_mode: "full_access", project_manage: false }, true);
  assert.deepEqual(stAdmin.items.map((x) => x.value), ["read_only", "full_access", FULL_ACCESS_MANAGE_VALUE]);
  const stMember = accessSelectState(["read_only", "full_access"], { access_mode: "full_access", project_manage: false }, false);
  assert.deepEqual(stMember.items.map((x) => x.value), ["read_only", "full_access"]);
  const mut = { access_mode: "read_only", project_manage: false };
  applyAccessSelectValue(mut, FULL_ACCESS_MANAGE_VALUE);
  assert.deepEqual(mut, { access_mode: "full_access", project_manage: true });
  applyAccessSelectValue(mut, "read_only");
  assert.deepEqual(mut, { access_mode: "read_only", project_manage: false });
});
