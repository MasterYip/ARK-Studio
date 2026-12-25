// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/pm_wave2_ui.test.mjs
// Wave 2 PM UI helpers (T-0761 USD cost ledger & budget meters,
// T-0762 GitHub/Gitea PR/Issue badges & webhook rule form validation).
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import {
  formatUSD,
  formatCompactTokens,
  budgetMeterState,
  isSafeExternalHref,
  externalLinkChipModel,
  validateWebhookRuleForm,
  WEBHOOK_ACTION_MODES,
  WEBHOOK_PROVIDERS,
  WEBHOOK_EVENTS,
} from "../../ark_studio/web/js/pm-wave2-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

test("formatUSD formats zero, sub-cent, standard, and large amounts", () => {
  assert.equal(formatUSD(0), "$0.00");
  assert.equal(formatUSD(-3), "$0.00");
  assert.equal(formatUSD(NaN), "$0.00");
  assert.equal(formatUSD(0.0042), "$0.0042");
  assert.equal(formatUSD(1.25), "$1.25");
  assert.equal(formatUSD(1234.5), "$1,234.50");
});

test("formatCompactTokens scales raw, thousands, and millions", () => {
  assert.equal(formatCompactTokens(900), "900");
  assert.equal(formatCompactTokens(48500), "48.5k");
  assert.equal(formatCompactTokens(1_250_000), "1.25M");
});

test("budgetMeterState resolves ok, warn, blocked, and unlimited override states", () => {
  const ok = budgetMeterState({ cost_usd: 1.5, warn_usd: 5, hard_limit_usd: 10 });
  assert.equal(ok.state, "ok");
  assert.equal(ok.pct, 15);
  assert.equal(ok.hasCap, true);

  const warn = budgetMeterState({ spent_usd: 6, policy: { usd_warn: 5, usd_hard_limit: 10 } });
  assert.equal(warn.state, "warn");
  assert.equal(warn.pct, 60);

  const blocked = budgetMeterState({ spent_usd: 12.5, effective_limit_usd: 10, open_decision_uid: "D-0700" });
  assert.equal(blocked.state, "blocked");
  assert.equal(blocked.pct, 100);
  assert.equal(blocked.rawPct, 125);
  assert.equal(blocked.openDecisionUID, "D-0700");

  const unlim = budgetMeterState({ spent_usd: 50, effective_limit_usd: 10, warn_usd: 5, unlimited_override: true });
  assert.equal(unlim.state, "warn");
  assert.equal(unlim.unlimited, true);

  const uncapped = budgetMeterState({ spent_usd: 0.42 });
  assert.equal(uncapped.hasCap, false);
  assert.equal(uncapped.state, "ok");
});

test("isSafeExternalHref permits only http/https URLs", () => {
  assert.equal(isSafeExternalHref("https://github.com/org/repo/pull/12"), true);
  assert.equal(isSafeExternalHref("http://gitea.local/org/repo/issues/3"), true);
  assert.equal(isSafeExternalHref("javascript:alert(1)"), false);
  assert.equal(isSafeExternalHref("data:text/html,hi"), false);
  assert.equal(isSafeExternalHref(""), false);
  assert.equal(isSafeExternalHref("not-a-url"), false);
});

test("externalLinkChipModel normalizes PR and Issue badges safely", () => {
  const pr = externalLinkChipModel({
    provider: "github", kind: "pr", number: 42, state: "merged",
    repo: "org/repo", title: "feat: wave2", url: "https://github.com/org/repo/pull/42",
  });
  assert.equal(pr.label, "PR #42");
  assert.equal(pr.tone, "merged");
  assert.equal(pr.href, "https://github.com/org/repo/pull/42");

  const issue = externalLinkChipModel({
    provider: "gitea", kind: "issue", number: 7, state: "closed",
    url: "javascript:evil()",
  });
  assert.equal(issue.label, "#7");
  assert.equal(issue.tone, "closed");
  assert.equal(issue.href, "");
});

test("validateWebhookRuleForm enforces non-auto-done, required secret on create, and https outbound URL", () => {
  assert.deepEqual(WEBHOOK_PROVIDERS, ["github", "gitea"]);
  assert.ok(WEBHOOK_EVENTS.includes("pull_request"));
  assert.ok(!WEBHOOK_ACTION_MODES.includes("done"));
  assert.ok(!WEBHOOK_ACTION_MODES.includes("auto_done"));

  const bad = validateWebhookRuleForm({
    provider: "gitlab", event_type: "pull_request", action_mode: "done",
    secret: "", target_url: "http://127.0.0.1/hook",
  });
  assert.deepEqual(bad.errors, ["provider", "action_mode", "secret", "target_url"]);

  const okCreate = validateWebhookRuleForm({
    provider: "github", event_type: "pull_request", action_mode: "move_to_review",
    secret: "s3cr3t", repo_filter: "MasterYip/ARK-Studio-Dev",
    target_url: "https://hooks.example.com/ark",
  });
  assert.deepEqual(okCreate.errors, []);
  assert.equal(okCreate.payload.secret, "s3cr3t");
  assert.equal(okCreate.payload.action_mode, "move_to_review");

  // Updating an existing rule does not require re-entering the sealed secret.
  const okUpdate = validateWebhookRuleForm({
    id: "whr_abc123", provider: "gitea", event_type: "push", action_mode: "link_only", secret: "",
  });
  assert.deepEqual(okUpdate.errors, []);
  assert.equal("secret" in okUpdate.payload, false);
});

test("Wave 2 i18n keys exist in both EN and ZH with matching placeholders", () => {
  const wave2Keys = [
    "cost.panel.title", "cost.widget.title", "cost.badge_tooltip", "cost.cap_tooltip",
    "cost.overrides.detail", "cost.overrides.approved_toast", "cost.pricing.title",
    "cost.state.ok", "cost.state.warn", "cost.state.blocked",
    "webhooks.title", "webhooks.guard_notice", "webhooks.action.move_to_review",
    "webhooks.link_state.open", "webhooks.link_state.merged", "webhooks.link_state.closed",
    "schedule.target.assistant", "schedule.target.session", "schedule.queue.title",
    "schedule.guard.daily_runs", "schedule.guard.daily_usd", "schedule.skip_when_idle",
    "schedule.status.skipped", "schedule.status.queued",
  ];
  const vars = (s) => [...String(s).matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort();
  for (const key of wave2Keys) {
    assert.ok(key in EN, `missing EN key: ${key}`);
    assert.ok(key in ZH, `missing ZH key: ${key}`);
    assert.deepEqual(vars(EN[key]), vars(ZH[key]), `placeholder mismatch for ${key}`);
  }
});

test("Wave 2 assets are registered in sw.js and index.html", async () => {
  const sw = await readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  const html = await readFile(new URL("../../ark_studio/web/index.html", import.meta.url), "utf8");
  for (const asset of ["./js/pm-wave2-model.js", "./js/pm-wave2-ui.js", "./js/views/pm-wave2-panels.js", "./css/pm-wave2.css"]) {
    assert.ok(sw.includes(asset), `sw.js missing ${asset}`);
  }
  assert.ok(html.includes("./css/pm-wave2.css"), "index.html missing ./css/pm-wave2.css");
});
