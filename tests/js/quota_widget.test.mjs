// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/quota_widget.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPure(relPath) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${relPath}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: relPath });
  await mod.link(() => { throw new Error(`${relPath} must stay dependency-free`); });
  await mod.evaluate();
  return mod.namespace;
}

const W = await loadPure("widgets/widget-quota-model.js");
const M = await loadPure("model-accounts-model.js");

test("widget-quota-model ranks health states, checks visibility, and maps tones/routes", () => {
  const now = Date.parse("2026-12-14T12:00:00Z");

  assert.equal(W.quotaHealthRank("exhausted"), 0);
  assert.equal(W.quotaHealthRank("low"), 1);
  assert.equal(W.quotaHealthRank("warn"), 2);
  assert.equal(W.quotaHealthRank("ok"), 3);
  assert.equal(W.quotaHealthRank("unknown"), 4);
  assert.equal(W.quotaHealthRank("other"), 4);

  assert.equal(W.quotaWidgetVisible(null, { now }), false);
  assert.equal(W.quotaWidgetVisible({ accounts: [] }, { now }), false);
  assert.equal(W.quotaWidgetVisible({
    accounts: [
      { id: "ma_u1", quota_summary: { health: "unknown" }, cooldown_until: "" },
      { id: "ma_u2", quota_summary: { health: "unknown" }, cooldown_until: "2026-12-14T11:00:00Z" },
    ],
  }, { now }), false);
  assert.equal(W.quotaWidgetVisible({
    accounts: [{ id: "ma_ok", quota_summary: { health: "ok", short_label: "90%", min_remaining_percent: 90 } }],
  }, { now }), true);
  assert.equal(W.quotaWidgetVisible({
    accounts: [{ id: "ma_cool", quota_summary: { health: "unknown" }, cooldown_until: "2026-12-14T13:00:00Z" }],
  }, { now }), true);

  assert.equal(W.quotaSettingsTarget({ scope: "personal" }), "personalAgents");
  assert.equal(W.quotaSettingsTarget({ scope: "project" }), "agents");
  assert.equal(W.quotaSettingsTarget({ scope: "server" }), "providers");

  assert.equal(W.quotaHealthTone("exhausted", false), "err");
  assert.equal(W.quotaHealthTone("ok", true), "err");
  assert.equal(W.quotaHealthTone("low", false), "warn");
  assert.equal(W.quotaHealthTone("warn", false), "warn");
  assert.equal(W.quotaHealthTone("ok", false), "ok");
  assert.equal(W.quotaHealthTone("unknown", false), "muted");
});

test("selectQuotaWidgetItems filters unmonitored accounts, sorts by urgency, and tracks overflow", () => {
  const now = Date.parse("2026-12-14T12:00:00Z");
  const payload = {
    ok: true,
    summary: { total: 9, monitored: 8, ok: 3, warn: 2, low: 1, exhausted: 1, unknown: 1, cooling: 1, worst_health: "exhausted" },
    accounts: [
      { id: "ma_unk", label: "Unmonitored", quota_summary: { health: "unknown" } },
      { id: "ma_ok_b", label: "Zeta OK", quota_summary: { health: "ok", short_label: "80%", min_remaining_percent: 80 } },
      { id: "ma_ok_a", label: "Alpha OK", quota_summary: { health: "ok", short_label: "80%", min_remaining_percent: 80 } },
      { id: "ma_ok_c", label: "Mid OK", quota_summary: { health: "ok", short_label: "65%", min_remaining_percent: 65 } },
      { id: "ma_warn_2", label: "Warn 25", quota_summary: { health: "warn", short_label: "25%", min_remaining_percent: 25 } },
      { id: "ma_warn_1", label: "Warn 15", quota_summary: { health: "warn", short_label: "15%", min_remaining_percent: 15 } },
      { id: "ma_low", label: "Low 6", quota_summary: { health: "low", short_label: "6%", min_remaining_percent: 6 } },
      { id: "ma_ex", label: "Exhausted", quota_summary: { health: "exhausted", short_label: "0%", min_remaining_percent: 0 } },
      { id: "ma_cool", label: "Cooling", cooldown_until: "2026-12-14T13:30:00Z", quota_summary: { health: "warn", short_label: "20%", min_remaining_percent: 20 } },
    ],
  };

  const res = W.selectQuotaWidgetItems(payload, 6, { now });
  assert.deepEqual(res.items.map((a) => a.id), [
    "ma_cool",
    "ma_ex",
    "ma_low",
    "ma_warn_1",
    "ma_warn_2",
    "ma_ok_c",
  ]);
  assert.equal(res.overflowCount, 2);
  assert.equal(res.summary.monitored, 8);
  assert.equal(res.summary.cooling, 1);

  const all = W.selectQuotaWidgetItems(payload, 20, { now });
  assert.deepEqual(all.items.slice(6).map((a) => a.id), ["ma_ok_a", "ma_ok_b"]);
  assert.equal(all.overflowCount, 0);
});

test("model-accounts-model switchState and switchRequest round-trip avoid_low_quota and clamp threshold 1..50", () => {
  const baseData = {
    accounts: [{ id: "ma_1", harness: "claude", label: "Claude Main" }],
    switching: {
      default: { mode: "auto", new_sessions: "least_used", avoid_low_quota: true, low_quota_threshold: 18 },
      claude: { mode: "auto", avoid_low_quota: true, low_quota_threshold: 25 },
      codex: { mode: "ask", avoid_low_quota: false, low_quota_threshold: 99 },
    },
  };

  const claude = M.switchState(baseData, "claude");
  assert.equal(claude.avoidLowQuota, true);
  assert.equal(claude.lowQuotaThreshold, 25);

  const codex = M.switchState(baseData, "codex");
  assert.equal(codex.avoidLowQuota, false);
  assert.equal(codex.lowQuotaThreshold, 50);

  // Inherits from switching.default when harness-specific values are absent.
  const gemini = M.switchState(baseData, "gemini");
  assert.equal(gemini.avoidLowQuota, true);
  assert.equal(gemini.lowQuotaThreshold, 18);

  // Defaults cleanly to false / 10 when absent.
  const empty = M.switchState({}, "claude");
  assert.equal(empty.avoidLowQuota, false);
  assert.equal(empty.lowQuotaThreshold, 10);

  // switchRequest serialization and clamping (1..50, default 10 for 0/unset).
  const reqOn = M.switchRequest("claude", {
    mode: "auto",
    newSessions: "round_robin",
    rows: [{ id: "ma_1", excluded: false }],
    avoidLowQuota: true,
    lowQuotaThreshold: 0,
  });
  assert.equal(reqOn.switching.claude.avoid_low_quota, true);
  assert.equal(reqOn.switching.claude.low_quota_threshold, 10);

  const reqHi = M.switchRequest("claude", {
    rows: [],
    avoidLowQuota: true,
    lowQuotaThreshold: 80,
  });
  assert.equal(reqHi.switching.claude.low_quota_threshold, 50);

  const reqLo = M.switchRequest("claude", {
    rows: [],
    avoidLowQuota: true,
    lowQuotaThreshold: -4,
  });
  assert.equal(reqLo.switching.claude.low_quota_threshold, 1);

  const reqOff = M.switchRequest("claude", {
    rows: [],
    avoidLowQuota: false,
    lowQuotaThreshold: 15,
  });
  assert.equal(reqOff.switching.claude.avoid_low_quota, false);
  assert.equal(reqOff.switching.claude.low_quota_threshold, 15);
});

test("source wiring: home-widgets mounts quota widget, sw.js precaches widget files, and EN/ZH i18n keys match", async () => {
  const [homeWidgets, apiSrc, panelSrc, swSrc, { EN }, { ZH }] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/home-widgets.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/api.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/model-accounts-panel.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"),
    loadPure("i18n-en.js"),
    loadPure("i18n-zh.js"),
  ]);

  assert.ok(homeWidgets.includes('import { renderQuotaHealthWidget } from "./widgets/widget-quota.js"'));
  assert.ok(homeWidgets.includes("renderQuotaHealthWidget(ctx,"));
  assert.ok(apiSrc.includes("modelAccountsQuotaSummary:"));
  assert.ok(apiSrc.includes("/api/model-accounts/quota-summary"));
  assert.ok(panelSrc.includes("data-switch-avoid-low-quota"));
  assert.ok(panelSrc.includes("data-switch-low-quota-threshold"));
  const swVer = swSrc.match(/CACHE_VERSION\s*=\s*"ark-shell-v(\d+)"/);
  assert.ok(swVer && Number(swVer[1]) >= 739, `expected CACHE_VERSION >= v739, got ${swVer?.[0]}`);
  assert.ok(swSrc.includes('"./js/widgets/widget-quota-model.js"'));
  assert.ok(swSrc.includes('"./js/widgets/widget-quota.js"'));

  const newKeys = [
    "model_accounts.switch.avoid_low_quota",
    "model_accounts.switch.avoid_low_quota_hint",
    "model_accounts.switch.low_quota_threshold",
    "quota_widget.title",
    "quota_widget.manage",
    "quota_widget.summary.ok",
    "quota_widget.summary.warn",
    "quota_widget.summary.issues",
    "quota_widget.more_title",
  ];
  for (const key of newKeys) {
    assert.ok(typeof EN[key] === "string" && EN[key].length > 0, `EN missing ${key}`);
    assert.ok(typeof ZH[key] === "string" && ZH[key].length > 0, `ZH missing ${key}`);
    const enVars = [...EN[key].matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
    const zhVars = [...ZH[key].matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
    assert.deepEqual(enVars, zhVars, `Placeholder mismatch for ${key}`);
  }
});
