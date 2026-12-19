// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0740: API-type accounts show a remaining bar only when ARK knows a real
// remaining value (server quota_summary.show_remaining); otherwise one small
// "relay doesn't report quota" line in the account details and no bar.
// Run: node --experimental-vm-modules --test tests/js/quota_remaining_t0740.test.mjs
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
const now = Date.parse("2026-12-17T12:00:00Z");

test("API relay with no quota endpoint: no bar, not-reported line only", () => {
  const row = {
    method: "api_key",
    quota: { kind: "unsupported", probe_state: "unsupported", source: "poll_api" },
    quota_summary: { health: "unknown", short_label: "", show_remaining: false, remaining_note: "not_reported" },
  };
  const m = Q.quotaBarModel(row, { t, now });
  assert.equal(m.bars.length, 0);
  assert.equal(m.notReported, true);
  assert.equal(m.visible, true, "the details line is still rendered");
  assert.equal(Q.showsRemaining(row), false);
  assert.equal(Q.quotaNotReported(row), true);
});

test("API key never probed (no quota object) still gets the not-reported line", () => {
  const row = { method: "api_key", quota: null, quota_summary: { health: "unknown", short_label: "", show_remaining: false, remaining_note: "not_reported" } };
  const m = Q.quotaBarModel(row, { t, now });
  assert.equal(m.bars.length, 0);
  assert.equal(m.notReported, true);
});

test("probe error with no data hides any bar derived from stale fields", () => {
  const row = {
    method: "api_key",
    quota: { kind: "credit", probe_state: "error", error: "HTTP 502", summary: { health: "unknown", short_label: "", show_remaining: false, remaining_note: "not_reported" } },
    rate_limits: { windows: [{ name: "x", remaining_percent: 40 }] },
  };
  const m = Q.quotaBarModel(row, { t, now });
  assert.equal(m.bars.length, 0);
  assert.equal(m.notReported, true);
  assert.equal(m.error, "HTTP 502");
});

test("relay with a credit endpoint: balance shown; bar only when a total is known", () => {
  const withTotal = Q.quotaBarModel({
    quota: { kind: "credit", probe_state: "ok", credit: { currency: "USD", remaining: 12, total: 50 } },
    quota_summary: { health: "warn", short_label: "$12.00", min_remaining_percent: 24, show_remaining: true },
  }, { t, now });
  assert.equal(withTotal.bars.length, 1);
  assert.equal(withTotal.bars[0].meter, true);
  assert.equal(withTotal.bars[0].percent, 24);
  assert.equal(withTotal.notReported, false);

  const balanceOnly = Q.quotaBarModel({
    quota: { kind: "credit", probe_state: "ok", credit: { currency: "CNY", remaining: 42.5 } },
    quota_summary: { health: "ok", short_label: "¥42.50", show_remaining: true },
  }, { t, now });
  assert.equal(balanceOnly.bars.length, 1);
  assert.equal(balanceOnly.bars[0].detail, "¥42.50");
  assert.equal(balanceOnly.bars[0].meter, false, "no fake 100% fill without a total");
  assert.equal(balanceOnly.bars[0].percent, null);
});

test("subscription with usage windows: bars shown", () => {
  const m = Q.quotaBarModel({
    method: "subscription",
    quota: {
      kind: "window", probe_state: "ok",
      limits: { windows: [{ name: "5h", window_minutes: 300, used_percent: 30 }] },
      summary: { health: "ok", short_label: "70%", min_remaining_percent: 70, show_remaining: true },
    },
  }, { t, now });
  assert.equal(m.bars.length, 1);
  assert.equal(m.bars[0].percent, 70);
});

test("older server without show_remaining keeps the previous behaviour", () => {
  const row = { quota: { kind: "credit", probe_state: "ok", credit: { remaining: 3, total: 10 } }, quota_summary: { health: "warn", short_label: "$3.00" } };
  assert.equal(Q.showsRemaining(row), true);
  assert.equal(Q.quotaBarModel(row, { t, now }).bars.length, 1);
});

test("cooldown on a not-reported account: no remaining badge, cooldown kept", () => {
  const option = {
    id: "ma_1", label: "Relay", ready: true, method: "api_key", kind: "api_key", base_url: "https://relay.example/v1",
    cooldown_until: "2099-01-01T00:00:00Z",
    quota_summary: { health: "exhausted", short_label: "", show_remaining: false },
  };
  const label = M.accountOptionLabel(option, t);
  assert.match(label, /badge_cooldown/);
  assert.doesNotMatch(label, /badge_left/);
  const noCool = M.accountOptionLabel({ ...option, cooldown_until: "", quota_summary: { health: "unknown", short_label: "", show_remaining: false } }, t);
  assert.doesNotMatch(noCool, /badge_left|%/);
});

test("wiring and EN/ZH copy", async () => {
  const [bar, mgr, en, zh, sw] = await Promise.all(["js/quota-bar.js", "js/model-account-manager.js", "js/i18n-en.js", "js/i18n-zh.js", "sw.js"]
    .map((p) => readFile(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8")));
  assert.ok(bar.includes("model.notReported"));
  assert.ok(bar.includes("bar.meter === false"));
  assert.ok(mgr.includes("quotaNotReported(item)"));
  assert.ok(en.includes(`"model_accounts.quota.not_reported": "This relay doesn't report quota"`));
  assert.ok(zh.includes(`"model_accounts.quota.not_reported": "该中转站不报告额度"`));
  assert.match(en, /"model_accounts\.usage_line": "Usage: /);
  assert.match(zh, /"model_accounts\.usage_line": "用量：/);
  const shell = Number((sw.match(/CACHE_VERSION = "ark-shell-v(\d+)"/) || [])[1]);
  assert.ok(shell >= 752, `shell cache must be bumped for T-0740 (got v${shell})`);
});
