// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0593 (Settings governance Batch A - Web):
// - F-01: Admin › Accounts project grants show capability badges, confirm revoke,
//   and jump to Project › Members for fine-grained capability editing.
// - F-02: projectAssistant discard reads live ctx.S.project?.settings?.assistant
//   instead of a stale render closure.
// - F-06: settingsViewKey tracks project.description and project.archived.
// - F-11: settings-lines prefix preview updates live on input; no raw
//   window.confirm / window.prompt remain in Settings or Admin; EN/ZH i18n paths
//   align with the current Settings menu hierarchy.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { SERVER_EN } from "../../ark_studio/web/js/i18n_server.js";
import { SERVER_ZH } from "../../ark_studio/web/js/i18n_server_zh.js";
import { settingsViewKey } from "../../ark_studio/web/js/settings-sync-model.js";

const web = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("F-01: admin-panel renders capability badges, confirms revokes, and links to Project › Members", () => {
  const src = web("js/admin-panel.js");
  assert.match(src, /import\s+\{\s*capabilityBadges\s*\}\s+from\s+"\.\/invites-model\.js"/);
  assert.match(src, /renderCapBadges\(grant\.permission,\s*grant\.capabilities\)/);
  assert.match(src, /data-open-project-members/);
  assert.match(src, /openProjectMembers\(detail\)/);
  assert.match(src, /admin\.grants_caps_note/);
  assert.match(src, /confirmDialog\(t\("members\.grant\.revoke_confirm"/);
  assert.match(src, /confirmDialog\(t\("admin\.delete_team_confirm"/);
  assert.doesNotMatch(src, /\bwindow\.(confirm|prompt)\(/, "admin-panel must not use raw window.confirm/prompt");
});

test("F-02 & F-11: settings.js reads live projectAssistant on discard and replaces all window.confirm calls", () => {
  const src = web("js/views/settings.js");
  assert.match(src, /const currentProjectAssistant = \(\) => ctx\.S\.project\?\.settings\?\.assistant \|\| \{\};/);
  assert.match(src, /const cur = currentProjectAssistant\(\);/);
  assert.match(src, /if \(data\?\.settings && ctx\.S\.project\) ctx\.S\.project = \{ \.\.\.ctx\.S\.project, settings: data\.settings \};/);
  assert.doesNotMatch(src, /\bwindow\.(confirm|prompt)\(/, "settings.js must not use raw window.confirm/prompt");
});

test("F-06: settingsViewKey includes project.description and project.archived", () => {
  const base = {
    project: { id: "prj_1", name: "Demo", description: "Old", archived: false, path: "/p", settings: {} },
    session: { user: "u", role: "member", project_permission: "admin" },
    theme: "light",
    palettePresets: {},
  };
  const k0 = settingsViewKey(base);
  const kDesc = settingsViewKey({ ...base, project: { ...base.project, description: "New" } });
  const kArch = settingsViewKey({ ...base, project: { ...base.project, archived: true } });
  assert.notEqual(kDesc, k0, "changing project.description must invalidate settingsViewKey");
  assert.notEqual(kArch, k0, "changing project.archived must invalidate settingsViewKey");
});

test("F-11: settings-lines prefix input updates preview live on input", () => {
  const src = web("js/views/settings-lines.js");
  assert.match(src, /data-lines-prefix-preview/);
  assert.match(src, /input\.addEventListener\("input",\s*updatePreview\)/);
  assert.match(src, /preview\.textContent = `\$\{input\.value\.trim\(\) \|\| "branch"\}:<\$\{t\("lines\.name"\)\}>`/);
});

test("F-11: new admin i18n keys and updated Settings paths match in EN and ZH", () => {
  for (const key of ["admin.reset_password_placeholder", "admin.delete_team_confirm", "admin.open_project_members", "admin.grants_caps_note"]) {
    assert.ok(EN[key], `EN missing ${key}`);
    assert.ok(ZH[key], `ZH missing ${key}`);
  }
  assert.match(EN["graph.edge_filter.reverse_note"], /Settings › Personal › Graphs › Arrowheads/);
  assert.match(ZH["graph.edge_filter.reverse_note"], /设置 › 个人 › 图谱 › 箭头/);
  assert.match(EN["schedule.lead"], /Settings › Project › Agents & AI › Assistant \(project\)/);
  assert.match(ZH["schedule.lead"], /设置 › 项目 › 智能体与 AI › ARK 助手（项目）/);
  assert.match(SERVER_EN["server.error.PERSONAL_CONFIG_REQUIRED"], /Settings › Personal › My coding agents › My Assistant/);
  assert.match(SERVER_ZH["server.error.PERSONAL_CONFIG_REQUIRED"], /设置 › 个人 › 我的编码智能体 › 我的助手/);
});
