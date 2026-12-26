// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/quota_bar.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPure(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  await mod.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await mod.evaluate();
  return mod.namespace;
}

const Q = await loadPure("quota-bar-model.js");
const M = await loadPure("model-accounts-model.js");
const t = (key, vars = {}) => `${key}${Object.keys(vars).length ? JSON.stringify(vars) : ""}`;

test("canRefreshQuota uses quota_capabilities and removes Antigravity-only hardcoding", () => {
  assert.equal(Q.canRefreshQuota({ harness: "claude", method: "subscription", quota_capabilities: { can_refresh: true, mode: "upstream" } }), true);
  assert.equal(Q.canRefreshQuota({ harness: "codex", method: "api_key", quota_capabilities: { can_refresh: true, mode: "upstream" } }), true);
  assert.equal(Q.canRefreshQuota({ harness: "gemini", method: "subscription", quota_capabilities: { can_refresh: false, mode: "passive" } }), false);
  // Fallback when server omits quota_capabilities:
  assert.equal(Q.canRefreshQuota({ harness: "antigravity", method: "subscription" }), true);
  assert.equal(Q.canRefreshQuota({ harness: "codex", method: "api_key" }), false);
});

test("quotaBarModel builds window, credit, budget, and unsupported models with health thresholds", () => {
  const now = Date.parse("2026-12-13T12:00:00Z");

  // 1. Multi-window (Claude / Codex / Antigravity)
  const win = Q.quotaBarModel({
    quota: {
      kind: "window",
      probe_state: "ok",
      source: "poll_api",
      checked_at: "2026-12-13T11:57:00Z",
      limits: {
        status: "allowed",
        windows: [
          { name: "five_hour", window_minutes: 300, remaining_percent: 72, resets_at: "2026-12-13T14:15:00Z" },
          { name: "seven_day", window_minutes: 10080, remaining_percent: 18, resets_at: "2026-12-16T12:00:00Z" },
        ],
      },
      summary: { health: "warn", short_label: "18%", min_remaining_percent: 18 },
    },
  }, { t, now });
  assert.equal(win.visible, true);
  assert.equal(win.health, "warn");
  assert.equal(win.sourceKey, "model_accounts.quota.source.upstream");
  assert.equal(win.checkedText, 'model_accounts.quota.checked_m{"m":3}');
  assert.equal(win.bars.length, 2);
  assert.equal(win.bars[0].label, "5h");
  assert.equal(win.bars[0].health, "ok");
  assert.equal(win.bars[0].detail, "72%");
  assert.equal(win.bars[0].resetText, 'model_accounts.quota.resets_in_h{"h":2,"m":15}');
  assert.equal(win.bars[1].label, "7d");
  assert.equal(win.bars[1].health, "warn");

  // 2. Credit balance (OpenRouter / DeepSeek / Relay)
  const credit = Q.quotaBarModel({
    quota: {
      kind: "credit",
      probe_state: "stale",
      source: "poll_api",
      checked_at: "2026-12-13T10:00:00Z",
      credit: { currency: "USD", remaining: 3.5, total: 50, used: 46.5 },
      summary: { health: "low", short_label: "$3.50", min_remaining_percent: 7 },
    },
  }, { t, now });
  assert.equal(credit.visible, true);
  assert.equal(credit.stale, true);
  assert.equal(credit.health, "low");
  assert.equal(credit.bars[0].detail, "$3.50 / $50.00");
  assert.equal(credit.bars[0].health, "low");

  // 3. Local token budget fallback
  const bud = Q.quotaBarModel({
    quota: {
      kind: "budget",
      probe_state: "ok",
      source: "local_budget",
      budget: { period: "monthly", used_tokens: 1_200_000, limit_tokens: 5_000_000, warn_percent: 20, remaining_percent: 76 },
      summary: { health: "ok", short_label: "76%", min_remaining_percent: 76 },
    },
  }, { t, now });
  assert.equal(bud.visible, true);
  assert.equal(bud.sourceKey, "model_accounts.quota.source.budget");
  assert.equal(bud.bars[0].detail, "1.2M / 5M");
  assert.equal(bud.bars[0].health, "ok");

  // 4. Unsupported custom relay
  const unsup = Q.quotaBarModel({
    quota: { kind: "unsupported", probe_state: "unsupported", source: "poll_api" },
  }, { t, now });
  assert.equal(unsup.visible, true);
  assert.equal(unsup.unsupported, true);
  assert.equal(unsup.bars.length, 0);

  // 5. Antigravity multi-group partial exhaustion (T-0651):
  // Claude/GPT 7d is 0% (red) while Gemini 7d (86%), Gemini 5h (92%), Claude/GPT 5h (100%)
  // must stay green even if a stale cache carried status: "rejected" or cooldown_until.
  const agy = Q.quotaBarModel({
    cooldown_until: "2026-12-20T06:32:00Z",
    quota: {
      kind: "window",
      probe_state: "ok",
      source: "poll_cli",
      checked_at: "2026-12-13T11:59:00Z",
      limits: {
        status: "rejected",
        windows: [
          { name: "Gemini weekly", group: "Gemini", window_minutes: 10080, remaining_percent: 86, resets_at: "2026-12-20T06:32:00Z" },
          { name: "Gemini 5h", group: "Gemini", window_minutes: 300, remaining_percent: 92, resets_at: "2026-12-13T15:37:00Z" },
          { name: "Claude/GPT weekly", group: "Claude/GPT", window_minutes: 10080, remaining_percent: 0, resets_at: "2026-12-16T00:00:00Z" },
          { name: "Claude/GPT 5h", group: "Claude/GPT", window_minutes: 300, remaining_percent: 100 },
        ],
      },
      summary: { health: "warn", short_label: "86%", min_remaining_percent: 86 },
    },
  }, { t, now });
  assert.equal(agy.bars.length, 4);
  assert.equal(agy.bars[0].label, "Gemini 7d");
  assert.equal(agy.bars[0].health, "ok");
  assert.equal(agy.bars[1].label, "Gemini 5h");
  assert.equal(agy.bars[1].health, "ok");
  assert.equal(agy.bars[2].label, "Claude/GPT 7d");
  assert.equal(agy.bars[2].health, "exhausted");
  assert.equal(agy.bars[3].label, "Claude/GPT 5h");
  assert.equal(agy.bars[3].health, "ok");
});

test("accountOptionLabel appends compact quota badges and lowQuotaWarning fires only for low/exhausted/cooldown", () => {
  const now = Date.parse("2026-12-13T12:00:00Z");
  const lowOpt = {
    id: "ma_a", label: "Claude Pro", harness: "claude", method: "subscription", ready: true,
    email: "a@example.com", quota_summary: { health: "low", short_label: "8%", min_remaining_percent: 8 },
  };
  assert.equal(M.accountOptionLabel(lowOpt, t),
    'Claude Pro — model_accounts.kind_short.claude_ai · a@example.com · model_accounts.quota.badge_left{"pct":"8%"}');
  const warnLow = Q.lowQuotaWarning(lowOpt, t, { now });
  assert.equal(warnLow.health, "low");
  assert.match(warnLow.text, /quota_warn_low/);

  const creditOpt = {
    id: "ma_b", label: "OpenRouter", harness: "codex", method: "api_key", ready: true,
    base_url: "https://openrouter.ai/api/v1", quota_summary: { health: "ok", short_label: "$12.40" },
  };
  assert.equal(M.accountOptionLabel(creditOpt, t),
    "OpenRouter — model_accounts.kind_short.api_key · openrouter.ai · $12.40");
  assert.equal(Q.lowQuotaWarning(creditOpt, t, { now }), null);

  const coolOpt = {
    id: "ma_c", label: "Team Codex", harness: "codex", method: "subscription", ready: true,
    cooldown_until: "2099-01-01T00:00:00Z",
  };
  assert.match(M.accountOptionLabel(coolOpt, t), /model_accounts\.quota\.badge_cooldown/);
  assert.equal(Q.lowQuotaWarning(coolOpt, t, { now }).health, "exhausted");
});

test("parseBudgetInput handles k/M/B shorthands, clearing, and invalid values", () => {
  assert.deepEqual(Q.parseBudgetInput({ period: "", limitText: "" }), { budget: null });
  assert.deepEqual(Q.parseBudgetInput({ period: "monthly", limitText: "5M" }),
    { budget: { period: "monthly", limit_tokens: 5_000_000, warn_percent: 20 } });
  assert.deepEqual(Q.parseBudgetInput({ period: "daily", limitText: "500k", warnPercent: 15 }),
    { budget: { period: "daily", limit_tokens: 500_000, warn_percent: 15 } });
  assert.deepEqual(Q.parseBudgetInput({ period: "monthly", limitText: "abc" }),
    { error: "model_accounts.budget.invalid" });
  assert.deepEqual(Q.parseBudgetInput({ period: "", limitText: "5M" }),
    { error: "model_accounts.budget.period_required" });
});

test("static wiring across sw.js, index.html, model-account-manager.js, and EN/ZH i18n", async () => {
  const [sw, html, mgr, en, zh] = await Promise.all([
    readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/index.html", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/model-account-manager.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/i18n-en.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/i18n-zh.js", import.meta.url), "utf8"),
  ]);
  assert.match(sw, /CACHE_VERSION\s*=\s*"ark-shell-v\d+"/);
  assert.ok(sw.includes('"./js/quota-bar-model.js"'));
  assert.ok(sw.includes('"./js/quota-bar.js"'));
  assert.ok(sw.includes('"./css/quota-bar.css"'));
  assert.ok(html.includes('./css/quota-bar.css'));
  assert.ok(mgr.includes("canRefreshQuota(account)"));
  assert.ok(!mgr.includes('harness === "antigravity" && account.method === "subscription"'));
  for (const key of [
    "model_accounts.quota.refresh_all",
    "model_accounts.quota.source.upstream",
    "model_accounts.quota.unsupported_hint",
    "model_accounts.budget.period_label",
    "session.composer.quota_warn_low",
  ]) {
    assert.ok(en.includes(`"${key}"`), `EN missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `ZH missing ${key}`);
  }
});

test("T-1009: quota-bar rows share aligned 4-column grid/subgrid, visible track contrast, and no-meter fallback", async () => {
  const [css, js] = await Promise.all([
    readFile(new URL("../../ark_studio/web/css/quota-bar.css", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/quota-bar.js", import.meta.url), "utf8"),
  ]);
  assert.match(css, /\.quota-bar-rows\s*\{[^}]*display:\s*grid;[^}]*grid-template-columns:\s*minmax\(48px,\s*max-content\)\s+minmax\(96px,\s*148px\)\s+minmax\(38px,\s*max-content\)\s+minmax\(0,\s*1fr\);/s);
  assert.match(css, /@supports\s*\(grid-template-columns:\s*subgrid\)\s*\{[^}]*\.quota-bar-row\s*\{[^}]*grid-template-columns:\s*subgrid;/s);
  assert.match(css, /\.quota-bar-detail\s*\{[^}]*text-align:\s*right;/s);
  assert.match(css, /\.quota-bar-track\s*\{[^}]*color-mix\(in srgb,\s*var\(--ink/s);
  assert.match(css, /\.quota-bar-row\.is-no-meter\s*\{/);
  assert.match(js, /quota-bar-row is-no-meter/);
});
