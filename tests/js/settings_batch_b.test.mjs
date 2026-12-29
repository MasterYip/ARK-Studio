// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0594 (Settings governance Batch B):
// - F-02 / F-04: personalAgentRules & homeFilter freed from projectOnly; about.js
//   reuses createLocalWorkerSettingsPanel; single Local Worker per environment.
// - F-05: Cloudflare Tunnel consolidated under Admin › Remote access; Personal ›
//   Mobile downgraded to read-only status + Admin jump; remoteAccessPanel polling
//   gated on isActive() with zero eager mount fetch.
// - F-06 / F-02: Inline-save panels register dirty state via setInlineDirty so
//   ctx.settingsPage.dirty() protects unsaved drafts; sessionUploads saves
//   immediately; Personal Assistant Test dry-runs without saving; Global Assistant
//   Clear key confirms via confirmDialog.
// - F-07 / F-08 / F-10: Display has Language switcher + UI Mode "This device only"
//   badge; dead themeSelect removed from profile.js; Plugins moved to This device;
//   Terminal toggle moved to Admin › Server status; retired API methods removed;
//   Desktop local_root vs Web Project storage copy differentiated.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { SETTINGS_TABS, sectionScope, settingsTarget } from "../../ark_studio/web/js/settings-tabs.js";

const web = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");
const desktop = (p) => readFileSync(new URL(`../../ark_studio/desktop/${p}`, import.meta.url), "utf8");

test("F-02 & F-04: personalAgentRules/homeFilter drop projectOnly and about.js reuses createLocalWorkerSettingsPanel", () => {
  const settingsSrc = web("js/views/settings.js");
  assert.doesNotMatch(settingsSrc, /personalAgentRules\s*:\s*projectOnly\(/, "personalAgentRules must not require an open project");
  assert.doesNotMatch(settingsSrc, /homeFilter\s*:\s*projectOnly\(/, "homeFilter must not require an open project");
  assert.match(settingsSrc, /remote:\s*\[remotePanel\]/, "This device › Browser remote section must not duplicate Local Worker");

  const aboutSrc = web("js/about.js");
  assert.match(aboutSrc, /createLocalWorkerSettingsPanel\(\{ api, copyText, toast, bridge: desktopWorker \}\)/);
  assert.doesNotMatch(aboutSrc, /renderLocalWorkerCard\(/, "about.js must not maintain a second hand-written worker bridge");
});

test("F-05: remote-access-panel gates polling on isActive() and never fetches eagerly on mount", () => {
  const settingsSrc = web("js/views/settings.js");
  const raSrc = web("js/views/remote-access-panel.js");
  const tunnelSrc = web("js/views/mobile-tunnel-panel.js");

  // settings.js must not call panel.refresh() inside remoteAccessSection().
  const raSecIdx = settingsSrc.indexOf("function remoteAccessSection()");
  const raSecEnd = settingsSrc.indexOf("\n  }", raSecIdx);
  assert.ok(raSecIdx > 0 && raSecEnd > raSecIdx);
  const raSecBody = settingsSrc.slice(raSecIdx, raSecEnd);
  assert.doesNotMatch(raSecBody, /\.refresh\(\)/, "remoteAccessSection must not eagerly fetch on Settings mount");
  assert.match(raSecBody, /isActive:\s*\(\)\s*=>\s*page\.isConnected && activeTab === tabOfSection\("remoteAccess"\)/);

  // remote-access-panel.js gates schedule & refresh on isActive() and exports stop().
  assert.match(raSrc, /if \(view\.step !== "on" \|\| !isActive\(\) \|\| !el\.isConnected\) return;/);
  assert.match(raSrc, /if \(busy \|\| !isActive\(\)\) return;/);
  assert.match(raSrc, /return \{ el, refresh, stop \};/);
  // Duplicate start/stop tunnel form removed from remote-access-panel.js.
  assert.doesNotMatch(raSrc, /data-ra-start/, "duplicate tunnel start form must be removed from remote-access-panel.js");
  assert.doesNotMatch(raSrc, /data-ra-hostname/, "duplicate tunnel hostname input must be removed from remote-access-panel.js");

  // mobile-tunnel-panel.js gates refresh on isActive() and tracks advanced form dirty state.
  assert.match(tunnelSrc, /if \(!isActive\(\)\) return;/);
  assert.match(tunnelSrc, /onDirtyChange\?\.\(/);
});

test("F-06 & F-02: inline-save panels wire setInlineDirty into ctx.settingsPage.dirty() and align save/test UX", () => {
  const settingsSrc = web("js/views/settings.js");
  const appSrc = web("js/app.js");
  const rulesSrc = web("js/views/agent-rules-panel.js");
  const infoSrc = web("js/views/project-info-panel.js");
  const linesSrc = web("js/views/settings-lines.js");
  const srvSrc = web("js/views/server-settings.js");
  const profileSrc = web("js/profile.js");

  for (const id of ["agentRules", "personalAgentRules", "globalAssistant", "projectInfo", "lines", "mobileTunnel.advanced", "password"]) {
    assert.match(settingsSrc, new RegExp(`setInlineDirty\\("${id.replace(".", "\\.")}"`), `settings.js must register inline dirty tracker for ${id}`);
  }
  assert.match(settingsSrc, /dirty:\s*\(\)\s*=>\s*hasAnyDirty\(\)/);
  assert.match(appSrc, /ctx\.settingsPage\?\.mounted\(\) && ctx\.settingsPage\.dirty\(\)/, "app.js must guard navigation and beforeunload when settings are dirty");

  assert.match(rulesSrc, /onDirtyChange\?\.\(/);
  assert.match(infoSrc, /onDirtyChange\?\.\(/);
  assert.match(linesSrc, /onDirtyChange\?\.\(/);
  assert.match(srvSrc, /onDirtyChange\?\.\(/);
  assert.match(profileSrc, /onPasswordDirtyChange/);

  // sessionUploads uses immediate save instead of sticky save bar.
  assert.doesNotMatch(settingsSrc, /registerSave\("sessionUploads"/);

  // Personal Assistant Test dry-runs without auto-saving dirty edits.
  const assistantPanelSrc = web("js/views/assistant-settings-panel.js");
  const testStart = assistantPanelSrc.indexOf("async function testPersonalDraft");
  const testEnd = assistantPanelSrc.indexOf("function openPersonalModal", testStart);
  assert.ok(testStart > 0 && testEnd > testStart);
  const testBody = assistantPanelSrc.slice(testStart, testEnd);
  assert.doesNotMatch(testBody, /savePersonalPatch\(|saveAssistantConfig\(/, "Personal Assistant Test must not mutate saved config");
  assert.match(testBody, /api\.testAssistantConfig\(body\)/);

  // Global Assistant Clear key confirms via confirmDialog.
  assert.match(srvSrc, /confirmDialog\(t\("settings\.api\.confirm_clear"\)/);
});

test("F-07, F-08 & F-10: Display language + device-only UI mode badge, dead code removed, scope ownership aligned", () => {
  const appearanceSrc = web("js/appearance-panel.js");
  const profileSrc = web("js/profile.js");
  const adminSrc = web("js/admin-panel.js");
  const apiSrc = web("js/api.js");
  const desktopI18n = desktop("ui/i18n.js");

  assert.match(appearanceSrc, /data-display-lang/, "Display panel must provide a Language switcher");
  assert.match(appearanceSrc, /data-ui-mode-device-badge/, "UI Mode picker must show a This device only badge");
  assert.doesNotMatch(profileSrc, /const themeSelect\b/, "dead unmounted themeSelect must be removed from profile.js");

  // Plugins live under Personal (T-1136 / D-0971: official plugin states & configs sync with account; locally imported plugins stay on device).
  assert.equal(sectionScope("plugins"), "personal");
  assert.deepEqual(settingsTarget("plugins"), { tab: "plugins", section: "", view: "", scope: "personal" });
  assert.equal(sectionScope("serverTerminal"), "admin");
  assert.deepEqual(settingsTarget("serverTerminal"), { tab: "health", section: "serverTerminal", view: "", scope: "admin" });
  assert.deepEqual(settingsTarget("tunnel"), { tab: "remoteAccess", section: "tunnel", view: "", scope: "admin" });
  assert.equal(SETTINGS_TABS.some((tab) => tab.id === "tunnel"), false);

  // Retired personalEnvironment and linux-account isolation methods removed.
  assert.doesNotMatch(adminSrc, /personalEnvironment/, "unused api.personalEnvironment() call removed from admin-panel.js");
  for (const retired of ["linuxAccounts:", "assignLinuxAccount:", "revokeLinuxAccount:", "sessionIsolation:", "saveSessionIsolation:", "personalEnvironment:", "savePersonalEnvironment:"]) {
    assert.ok(!apiSrc.includes(retired), `retired api.js method ${retired} must be removed`);
  }

  // New i18n keys exist in both EN and ZH; Desktop vs Web storage copy clearly distinguished.
  for (const key of [
    "settings.unsaved_leave_confirm",
    "settings.unsaved_leave",
    "settings.mobile.tunnel_readonly_body",
    "settings.mobile.tunnel_manage_in_admin",
    "settings.mobile.tunnel_admin_only",
    "settings.remote_access.tunnel_managed_below",
    "ui_mode.device_only_hint",
  ]) {
    assert.ok(EN[key], `EN missing ${key}`);
    assert.ok(ZH[key], `ZH missing ${key}`);
  }
  assert.match(desktopI18n, /organization database/i);
  assert.match(desktopI18n, /组织数据库/);
  assert.match(EN["storage.lead"], /takes effect immediately/i);
  assert.match(ZH["storage.lead"], /热生效/);
});
