// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free Wave 2 PM helpers (T-0761 USD cost ledger & budget meters,
// T-0762 external PR/Issue badges & webhook rule validation).
// Dependency-free; unit-tested in tests/js/pm_wave2_ui.test.mjs.

/** Format a USD numeric amount compactly (e.g. $0.0042, $1.25, $142.50). */
export function formatUSD(amount) {
  const n = Number(amount);
  if (!Number.isFinite(n) || n <= 0) return "$0.00";
  if (n < 0.01) return `$${n.toFixed(4)}`;
  if (n < 1000) return `$${n.toFixed(2)}`;
  return `$${n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

/** Format a token count compactly (e.g. 1.2M, 48.5k, 900). */
export function formatCompactTokens(tokens) {
  const n = Number(tokens) || 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

/**
 * Compute normalized meter state for a unit cost summary or budget policy status.
 * Returns { spent, limit, warn, pct, state: "ok"|"warn"|"blocked", hasCap }.
 */
export function budgetMeterState(item = {}) {
  const spent = Math.max(0, Number(item?.spent_usd ?? item?.cost_usd) || 0);
  const limit = Math.max(0, Number(item?.effective_limit_usd ?? item?.hard_limit_usd ?? item?.policy?.usd_hard_limit) || 0);
  const warn = Math.max(0, Number(item?.warn_usd ?? item?.policy?.usd_warn) || 0);
  const unlimited = Boolean(item?.unlimited_override);
  let state = String(item?.state || "").toLowerCase();
  if (!["ok", "warn", "blocked"].includes(state)) {
    if (limit > 0 && !unlimited && spent >= limit) state = "blocked";
    else if (warn > 0 && spent >= warn) state = "warn";
    else state = "ok";
  }
  let pct = Number(item?.utilization_pct);
  if (!Number.isFinite(pct) || pct < 0) {
    if (limit > 0) pct = (spent / limit) * 100;
    else if (warn > 0) pct = (spent / warn) * 100;
    else pct = 0;
  }
  return {
    spent,
    limit,
    warn,
    unlimited,
    hasCap: limit > 0 || warn > 0,
    pct: Math.max(0, Math.min(100, Math.round(pct * 10) / 10)),
    rawPct: Math.round(Math.max(0, pct) * 10) / 10,
    state,
    openDecisionUID: String(item?.open_decision_uid || ""),
  };
}

/** Return true only for safe http/https external URLs (prevents javascript: links). */
export function isSafeExternalHref(url) {
  const raw = String(url || "").trim();
  if (!raw) return false;
  try {
    const parsed = new URL(raw);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

/** Normalize an external_link record into a renderable PR/Issue badge descriptor. */
export function externalLinkChipModel(link = {}) {
  const kind = String(link?.kind || "pr").toLowerCase();
  const state = String(link?.state || "open").toLowerCase();
  const provider = String(link?.provider || "github").toLowerCase();
  const number = Number(link?.number) || 0;
  const prefix = kind === "issue" ? "#" : "PR #";
  const label = number > 0 ? `${prefix}${number}` : (link?.repo || kind.toUpperCase());
  const href = isSafeExternalHref(link?.url) ? String(link.url).trim() : "";
  const tone = state === "merged" ? "merged" : (state === "closed" ? "closed" : "open");
  return {
    provider,
    kind,
    state,
    tone,
    number,
    label,
    repo: String(link?.repo || ""),
    title: String(link?.title || ""),
    href,
  };
}

export const WEBHOOK_PROVIDERS = ["github", "gitea"];
export const WEBHOOK_EVENTS = ["pull_request", "push", "issues", "issue_comment", "*"];
export const WEBHOOK_ACTION_MODES = ["link_only", "move_to_active", "move_to_review"];

/** Validate a webhook rule creation/update form client-side before POST. */
export function validateWebhookRuleForm(form = {}) {
  const errors = [];
  const provider = String(form.provider || "").toLowerCase().trim();
  const eventType = String(form.event_type || "").toLowerCase().trim();
  const actionMode = String(form.action_mode || "link_only").toLowerCase().trim();
  const secret = String(form.secret || "").trim();
  const targetURL = String(form.target_url || "").trim();

  if (!WEBHOOK_PROVIDERS.includes(provider)) errors.push("provider");
  if (!WEBHOOK_EVENTS.includes(eventType)) errors.push("event_type");
  if (!WEBHOOK_ACTION_MODES.includes(actionMode)) errors.push("action_mode");
  if (!form.id && !secret) errors.push("secret");
  if (targetURL) {
    try {
      const u = new URL(targetURL);
      if (u.protocol !== "https:") errors.push("target_url");
    } catch {
      errors.push("target_url");
    }
  }
  return {
    errors,
    payload: {
      ...(form.id ? { id: String(form.id) } : {}),
      provider,
      event_type: eventType,
      action_mode: actionMode,
      repo_filter: String(form.repo_filter || "").trim(),
      target_url: targetURL,
      ...(secret ? { secret } : {}),
      enabled: form.enabled !== false,
    },
  };
}
