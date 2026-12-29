// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0325: Self-contained local phone pairing flow in Personal › Mobile.
// Run: node --experimental-vm-modules --test tests/js/mobile_pairing_flow.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import {
  SETTINGS_TABS,
  SIMPLE_SETTINGS_TAB_IDS,
  isTabVisibleInMode,
  visibleScopes,
} from "../../ark_studio/web/js/settings-tabs.js";

const readWeb = (rel) => readFile(new URL(`../../ark_studio/web/${rel}`, import.meta.url), "utf8");

async function loadPureModule(rel) {
  const source = await readWeb(rel);
  const mod = new vm.SourceTextModule(source, { identifier: rel });
  await mod.link(() => { throw new Error(`${rel} must stay dependency-free`); });
  await mod.evaluate();
  return mod.namespace;
}

test("(a) Personal › Mobile tunnel section is read-only with Admin quick jump; profile.js opens Mobile", async () => {
  const [settingsSrc, profileSrc] = await Promise.all([
    readWeb("js/views/settings.js"),
    readWeb("js/profile.js"),
  ]);

  // Extract mobilePanel section from settings.js
  const mobileStart = settingsSrc.indexOf("// ------------------------------------------------------ mobile / pair phone");
  const tunnelSectionStart = settingsSrc.indexOf("const tunnelElsewhere =", mobileStart);
  assert.ok(mobileStart > 0 && tunnelSectionStart > mobileStart, "located mobilePanel block");
  const mobileBlock = settingsSrc.slice(mobileStart, tunnelSectionStart);

  // T-0594 (F-05): Personal › Mobile never directly mutates server-wide Cloudflare Tunnel;
  // it shows read-only status summary + Admin quick jump to Admin › Remote access › Cloudflare tunnel.
  assert.doesNotMatch(mobileBlock, /api\.setMobileTunnel\(/, "mobilePanel must not mutate server-wide tunnel directly");
  assert.match(mobileBlock, /data-mobile-open-tunnel/, "mobilePanel provides Admin quick jump button");

  // Extract goToMobile from profile.js
  const goStart = profileSrc.indexOf("async function goToMobile(");
  const goEnd = profileSrc.indexOf("\n}\n", goStart);
  assert.ok(goStart > 0 && goEnd > goStart, "located goToMobile in profile.js");
  const goBody = profileSrc.slice(goStart, goEnd);

  assert.doesNotMatch(goBody, /openSettingsTab\([^)]*["']tunnel["']/, "goToMobile never opens tunnel tab");
  assert.match(goBody, /openSettingsTab\(\s*ctx,\s*["']mobile["'],\s*["']personal["']\s*\)/, "goToMobile opens Personal › Mobile");
});

test("(b) Simple mode hides Admin scope; Full mode consolidates tunnel under Admin › Remote access", () => {
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("remoteAccess"), false);
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("mobile"), true);
  assert.equal(isTabVisibleInMode("remoteAccess", true), false);
  assert.equal(isTabVisibleInMode("remoteAccess", false), true);

  // Full mode consolidates Cloudflare Tunnel inside Admin › Remote access.
  const raTab = SETTINGS_TABS.find((tab) => tab.id === "remoteAccess");
  assert.equal(raTab?.scope, "admin");
  assert.ok(raTab?.sections.includes("tunnel"), "remoteAccess tab includes tunnel section");
  assert.equal(SETTINGS_TABS.find((tab) => tab.id === "tunnel"), undefined, "duplicate standalone tunnel tab removed");

  // Simple mode has zero admin tabs, so visibleScopes must omit admin even in local mode.
  const simpleAdminTabs = SETTINGS_TABS.filter((tab) => tab.scope === "admin" && isTabVisibleInMode(tab.id, true));
  assert.equal(simpleAdminTabs.length, 0);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true, local: true }), ["personal", "project", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true, local: false }), ["personal", "project", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: false, local: true }), ["personal", "project", "admin", "device"]);
});

test("(c) mobilePanel implements read-only tunnel summary, install/QR/confirm steps, and leak-free polling", async () => {
  const [settingsSrc, tunnelPanelSrc, remoteAccessSrc, model] = await Promise.all([
    readWeb("js/views/settings.js"),
    readWeb("js/views/mobile-tunnel-panel.js"),
    readWeb("js/views/remote-access-panel.js"),
    loadPureModule("js/mobile-tunnel-model.js"),
  ]);

  const mobileStart = settingsSrc.indexOf("// ------------------------------------------------------ mobile / pair phone");
  const tunnelSectionStart = settingsSrc.indexOf("const tunnelElsewhere =", mobileStart);
  const mobileBlock = settingsSrc.slice(mobileStart, tunnelSectionStart);

  // 1. No isOrgAdmin gate around api.mobileTunnel() in loadMobile (read-only status)
  const loadStart = mobileBlock.indexOf("async function loadMobile()");
  const loadEnd = mobileBlock.indexOf("\n  }\n", loadStart);
  const loadBody = mobileBlock.slice(loadStart, loadEnd);
  assert.match(loadBody, /api\.mobileTunnel\(\)/, "loadMobile fetches tunnel status");
  assert.doesNotMatch(loadBody, /isOrgAdmin/, "loadMobile does not gate api.mobileTunnel on isOrgAdmin");
  assert.match(loadBody, /api\.pendingClaims\(\)/, "loadMobile loads pending pairing claims");

  // 2. Step 1 read-only tunnel summary + Admin quick jump + auto reload when tunnel becomes running
  assert.match(mobileBlock, /"data-mobile-step":\s*"tunnel"/);
  assert.match(mobileBlock, /"data-mobile-open-tunnel":\s*"1"/);
  assert.doesNotMatch(mobileBlock, /api\.setMobileTunnel\(/, "Personal › Mobile does not mutate server tunnel");
  assert.match(mobileBlock, /nextTunnel\?\.state === "running"/, "detects tunnel reaching running state");
  assert.match(mobileBlock, /api\.connectionInfo\(\)/, "reloads connection info once tunnel is running");
  assert.match(mobileBlock, /maybeAutoPair\(\)/, "triggers auto QR generation when ready");

  // 3. Step 2 install flow (Android APK + PWA) appears BEFORE Step 3 QR code
  const installStepIdx = mobileBlock.indexOf('const mobileStepInstall =');
  const qrStepIdx = mobileBlock.indexOf('const mobileStepQr =');
  const confirmStepIdx = mobileBlock.indexOf('const mobileStepConfirm =');
  assert.ok(installStepIdx > 0 && qrStepIdx > installStepIdx && confirmStepIdx > qrStepIdx, "step order is tunnel -> install -> qr -> confirm");
  assert.match(mobileBlock, /mobileStepInstall[\s\S]*?mobileAppsBox/, "Step 2 hosts flat mobileAppsBox without extra fold frame");
  assert.match(mobileBlock, /androidAppsBox\(/, "Android APK box present in install flow");
  assert.match(mobileBlock, /pwaStatusRow\(/, "PWA status row present in install flow");
  const stepsRenderIdx = mobileBlock.indexOf('class: "mobile-pair-steps"');
  const stepsSnippet = mobileBlock.slice(stepsRenderIdx, stepsRenderIdx + 300);
  assert.ok(
    stepsSnippet.indexOf("mobileStepTunnel") < stepsSnippet.indexOf("mobileStepInstall")
    && stepsSnippet.indexOf("mobileStepInstall") < stepsSnippet.indexOf("mobileStepQr")
    && stepsSnippet.indexOf("mobileStepQr") < stepsSnippet.indexOf("mobileStepConfirm"),
    "mobile-pair-steps mounts steps in exact 1->2->3->4 order",
  );

  // 4. Step 3 surfaces relinkNotice in-place
  assert.match(mobileBlock, /relinkNotice\(mobileState\.tunnel\)/);
  assert.match(mobileBlock, /"data-mobile-relink"/);

  // 5. Step 4 polls pendingClaims & approves/declines in-place + refreshes pairs
  assert.match(mobileBlock, /"data-mobile-pending"/);
  assert.match(mobileBlock, /api\.confirmClaim\(id,\s*approve\)/);
  assert.match(mobileBlock, /"data-mobile-confirm-approve"/);
  assert.match(mobileBlock, /"data-mobile-confirm-reject"/);
  const confirmStart = mobileBlock.indexOf("async function confirmPendingClaim(");
  const confirmEnd = mobileBlock.indexOf("\n  }\n", confirmStart);
  const confirmBody = mobileBlock.slice(confirmStart, confirmEnd);
  assert.match(confirmBody, /api\.pairings\(\)/, "approving immediately refreshes paired devices list");
  assert.match(confirmBody, /renderMobilePairs\(\)/, "approving re-renders paired devices list");

  // 6. Polling stops when leaving mobile/remoteAccess tabs or unmounting
  assert.match(mobileBlock, /function isMobileTabActive\(\)[\s\S]*?page\.isConnected[\s\S]*?activeTab === tabOfSection\("mobile"\)/);
  assert.match(mobileBlock, /function stopMobilePolling\(\)/);
  assert.match(settingsSrc, /if \(activeTab === tabOfSection\("mobile"\)\)[\s\S]*?else\s*\{\s*stopMobilePolling\(\);/);
  assert.match(settingsSrc, /isActive:\s*\(\)\s*=>\s*page\.isConnected && activeTab === tabOfSection\("tunnel"\)/);
  assert.match(settingsSrc, /remoteAccessCtrl\?\.stop\(\);/);
  assert.match(settingsSrc, /tunnelPanel\.stop\(\);/);
  assert.match(tunnelPanelSrc, /if \(!el\.isConnected \|\| !isActive\(\)\) return;/);
  assert.match(remoteAccessSrc, /if \(!el\.isConnected \|\| !isActive\(\)\) return;/);
  assert.match(remoteAccessSrc, /return \{ el, refresh, stop \};/);

  // 7. Pure model confirms Step 1 skip on running / remote / LAN
  const lan = { mode: "lan", loopback_only: false, public_url: null, pairing_auto: true };
  assert.equal(model.mobilePairingFlowState(lan, { available: true, enabled: false, state: "off" }, [], { local: true }).showTunnelStep, false);
});

test("(d) EN and ZH i18n dictionaries stay symmetric with updated mobile pairing copy", async () => {
  const [en, zh] = await Promise.all([
    loadPureModule("js/i18n-en.js"),
    loadPureModule("js/i18n-zh.js"),
  ]);
  const enKeys = Object.keys(en.EN || en.default || {}).sort();
  const zhKeys = Object.keys(zh.ZH || zh.default || {}).sort();
  assert.ok(enKeys.length > 1000, "loaded EN keys");
  assert.deepEqual(enKeys, zhKeys, "EN and ZH have 0 key diff");

  const enMap = en.EN || en.default;
  const zhMap = zh.ZH || zh.default;
  // Updated copy must not direct users to Server/Admin/Settings › Cloudflare tunnel
  assert.doesNotMatch(enMap["tour.loop.connect_phone.body_local"], /Cloudflare Tunnel in the left menu/i);
  assert.doesNotMatch(zhMap["tour.loop.connect_phone.body_local"], /管理 › Cloudflare 隧道/);
  assert.doesNotMatch(enMap["profile.connect_phone_tunnel_hint"], /Settings › Cloudflare tunnel/i);
  assert.doesNotMatch(zhMap["profile.connect_phone_tunnel_hint"], /设置 › Cloudflare 隧道/);

  // New step keys exist in both languages
  for (const key of [
    "settings.mobile.step_tunnel_title",
    "settings.mobile.step_install_title",
    "settings.mobile.step_install_desc",
    "settings.mobile.step_qr_title",
    "settings.mobile.step_qr_desc",
    "settings.mobile.step_confirm_title",
    "settings.mobile.step_confirm_waiting",
    "settings.mobile.confirm_approved_note",
    "settings.mobile.tunnel_callout_retry",
    "settings.mobile.qr_needs_tunnel",
    "settings.mobile.qr_waiting_tunnel",
  ]) {
    assert.ok(enMap[key], `EN missing ${key}`);
    assert.ok(zhMap[key], `ZH missing ${key}`);
  }
});
