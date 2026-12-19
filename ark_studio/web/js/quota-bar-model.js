// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure view-model helpers for the unified provider quota bar, session picker
// quota badges, low-quota composer warnings, and local budget cap inputs
// (T-0631 / T-0632 / T-0633).  No DOM and no imports (loaded directly in VM tests).

const str = (v) => (v === null || v === undefined ? "" : String(v)).trim();

const num = (v) => {
  if (v === null || v === undefined || v === "") return null;
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
};

/** Whether an account supports active manual/cached quota probing. */
export function canRefreshQuota(account = {}) {
  if (!account || typeof account !== "object") return false;
  if (account.quota_capabilities && typeof account.quota_capabilities.can_refresh === "boolean") {
    return account.quota_capabilities.can_refresh;
  }
  if (account.quota && account.quota.capabilities && typeof account.quota.capabilities.can_refresh === "boolean") {
    return account.quota.capabilities.can_refresh;
  }
  return str(account.harness) === "antigravity" && str(account.method) === "subscription";
}

/** The quota summary of an account row (quota.summary, else quota_summary). */
function summaryOf(item = {}) {
  const sum = (item && item.quota && item.quota.summary) || (item && item.quota_summary) || null;
  return sum && typeof sum === "object" ? sum : null;
}

/**
 * T-0740: whether ARK knows a real remaining value for the account (server
 * quota_summary.show_remaining). Missing flag (older server) keeps old behaviour.
 */
export function showsRemaining(item = {}) {
  const sum = summaryOf(item);
  return !(sum && sum.show_remaining === false);
}

/** T-0740: the API-type account's relay reports no quota (details line only). */
export function quotaNotReported(item = {}) {
  const sum = summaryOf(item);
  return str(sum && sum.remaining_note) === "not_reported";
}

/** Format compact token numbers: 12500 -> "12.5k", 5000000 -> "5M". */
export function formatCompactTokens(n) {
  const value = Number(n) || 0;
  if (value >= 1e9) return `${(value / 1e9).toFixed(1).replace(/\.0$/, "")}B`;
  if (value >= 1e6) return `${(value / 1e6).toFixed(1).replace(/\.0$/, "")}M`;
  if (value >= 1e3) return `${(value / 1e3).toFixed(1).replace(/\.0$/, "")}k`;
  return String(Math.round(value));
}

/** Format currency amount: ("USD", 12.4) -> "$12.40", ("CNY", 42.5) -> "¥42.50". */
export function formatCurrency(currency = "USD", amount = 0) {
  const val = Number(amount);
  if (!Number.isFinite(val)) return "";
  const cur = str(currency).toUpperCase();
  const formatted = val >= 100 ? val.toFixed(0) : val.toFixed(2);
  if (!cur || cur === "USD") return `$${formatted}`;
  if (cur === "CNY" || cur === "RMB") return `¥${formatted}`;
  if (cur === "EUR") return `€${formatted}`;
  return `${formatted} ${cur}`;
}

/** Short window span label from minutes: 300 -> "5h", 10080 -> "7d". */
export function windowSpanLabel(minutes) {
  const m = Number(minutes) || 0;
  if (m <= 0) return "";
  if (m % 1440 === 0) return `${m / 1440}d`;
  if (m % 60 === 0) return `${m / 60}h`;
  return `${m}m`;
}

/** Countdown string until an ISO reset timestamp ("" when missing or past). */
export function formatResetCountdown(iso, t = (k) => k, { now = Date.now() } = {}) {
  const raw = str(iso);
  if (!raw) return "";
  const at = Date.parse(raw);
  if (!Number.isFinite(at) || at <= now) return "";
  const mins = Math.max(1, Math.round((at - now) / 60000));
  if (mins >= 1440) {
    const d = Math.floor(mins / 1440);
    const h = Math.floor((mins % 1440) / 60);
    return t("model_accounts.quota.resets_in_d", { d, h });
  }
  if (mins >= 60) {
    const h = Math.floor(mins / 60);
    const m = mins % 60;
    return t("model_accounts.quota.resets_in_h", { h, m });
  }
  return t("model_accounts.quota.resets_in_m", { m: mins });
}

/** Relative time string for last-checked timestamp ("" when invalid). */
export function formatRelativeChecked(iso, t = (k) => k, { now = Date.now() } = {}) {
  const raw = str(iso);
  if (!raw) return "";
  const at = Date.parse(raw);
  if (!Number.isFinite(at)) return "";
  const diffSec = Math.max(0, Math.floor((now - at) / 1000));
  if (diffSec < 60) return t("model_accounts.quota.checked_just_now");
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return t("model_accounts.quota.checked_m", { m: diffMin });
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return t("model_accounts.quota.checked_h", { h: diffHr });
  const diffDay = Math.floor(diffHr / 24);
  return t("model_accounts.quota.checked_d", { d: diffDay });
}

/** Map backend quota source to its i18n chip key. */
export function quotaSourceKey(source = "") {
  switch (str(source).toLowerCase()) {
    case "poll":
    case "poll_cli":
    case "poll_api":
      return "model_accounts.quota.source.upstream";
    case "stream":
      return "model_accounts.quota.source.stream";
    case "rollout":
      return "model_accounts.quota.source.rollout";
    case "local_budget":
      return "model_accounts.quota.source.budget";
    default:
      return "";
  }
}

/** Compute semantic health state from remaining percentage. */
export function healthFromPercent(pct, { warnAt = 30, lowAt = 10, cooling = false } = {}) {
  if (cooling) return "exhausted";
  const p = num(pct);
  if (p === null) return "unknown";
  if (p <= 0) return "exhausted";
  if (p < lowAt) return "low";
  if (p <= warnAt) return "warn";
  return "ok";
}

function isCoolingDown(item = {}, now = Date.now()) {
  const until = str(item && item.cooldown_until);
  if (!until) return false;
  const at = Date.parse(until);
  return Number.isFinite(at) && at > now;
}

/**
 * Normalize an account's quota, rate_limits, budget, and cooldown into a
 * single view model consumed by the visual Quota Bar component.
 */
export function quotaBarModel(item = {}, { t = (k) => k, now = Date.now() } = {}) {
  const quota = (item && item.quota) || null;
  const limits = (quota && quota.limits) || (item && item.rate_limits) || null;
  const credit = (quota && quota.credit) || null;
  const budget = (quota && quota.budget) || null;
  const probeState = str(quota && quota.probe_state);
  const coolingDown = isCoolingDown(item, now);
  const error = str(quota && quota.error);
  const kind = str(quota && quota.kind)
    || (limits ? "window" : credit ? "credit" : budget ? "budget" : probeState === "unsupported" ? "unsupported" : "");
  const unsupported = kind === "unsupported" || probeState === "unsupported";
  const stale = probeState === "stale";
  const source = str(quota && quota.source) || (limits && limits.live_stream ? "stream" : limits ? "rollout" : budget ? "local_budget" : "");
  const checkedAt = str(quota && (quota.checked_at || quota.at)) || str(limits && limits.at);
  const checkedText = formatRelativeChecked(checkedAt, t, { now });

  const bars = [];
  if (limits && Array.isArray(limits.windows)) {
    const rejected = str(limits.status).toLowerCase() === "rejected";
    const parsedWindows = [];
    const distinctGroups = new Set();
    let hasExhaustedWindow = false;
    for (const w of limits.windows) {
      if (!w) continue;
      const group = str(w.group);
      const span = windowSpanLabel(w.window_minutes);
      const label = (group ? `${group} ${span}`.trim() : span)
        || str(w.name).replace(/_/g, " ")
        || t("model_accounts.limits.window");
      let rem = num(w.remaining_percent);
      if (rem === null) {
        const used = num(w.used_percent);
        if (used !== null) rem = Math.max(0, Math.min(100, 100 - used));
      }
      if (rem === null) continue;
      const pct = Math.max(0, Math.min(100, rem));
      if (group) distinctGroups.add(group);
      if (pct <= 0) hasExhaustedWindow = true;
      parsedWindows.push({ w, label, pct });
    }
    const multiGroup = distinctGroups.size > 1;
    // Color each window bar strictly by its own remaining percentage so a single
    // exhausted bucket (e.g. Antigravity Claude/GPT 7d at 0%) never paints healthy
    // buckets (Gemini 7d 86%, Gemini 5h 92%, Claude/GPT 5h 100%) red. Only apply an
    // account-wide cooling/rejected override when a single-group account has no
    // individually exhausted window yet (e.g. a runtime 429 before percentages drop).
    const forceCoolingOnBars = !multiGroup && !hasExhaustedWindow && (coolingDown || rejected);
    for (const { w, label, pct } of parsedWindows) {
      const barHealth = healthFromPercent(pct, { cooling: forceCoolingOnBars });
      bars.push({
        label,
        percent: Math.round(pct * 10) / 10,
        detail: `${Math.round(pct)}%`,
        resetText: formatResetCountdown(w.resets_at, t, { now }),
        health: barHealth,
      });
    }
  }

  if (!bars.length && credit) {
    if (credit.unlimited) {
      bars.push({
        label: t("model_accounts.quota.credit_label"),
        percent: 100,
        detail: t("model_accounts.quota.unlimited"),
        resetText: "",
        health: coolingDown ? "exhausted" : "ok",
      });
    } else {
      const rem = num(credit.remaining);
      const tot = num(credit.total);
      const cur = str(credit.currency) || "USD";
      if (rem !== null) {
        // T-0740: without a total the balance is a number, not a fill level.
        const pct = tot && tot > 0 ? Math.max(0, Math.min(100, (rem / tot) * 100)) : null;
        const detail = tot && tot > 0
          ? `${formatCurrency(cur, rem)} / ${formatCurrency(cur, tot)}`
          : formatCurrency(cur, rem);
        const barHealth = tot && tot > 0
          ? healthFromPercent(pct, { cooling: coolingDown })
          : (coolingDown || rem <= 0 ? "exhausted" : rem < 1 ? "low" : rem < 5 ? "warn" : "ok");
        bars.push({
          label: t("model_accounts.quota.credit_label"),
          percent: pct === null ? null : Math.round(pct * 10) / 10,
          meter: pct !== null,
          detail,
          resetText: formatResetCountdown(credit.expires_at, t, { now }),
          health: barHealth,
        });
      }
    }
  }

  if (budget && num(budget.limit_tokens) > 0) {
    const pct = Math.max(0, Math.min(100, num(budget.remaining_percent) ?? 100));
    const warnAt = num(budget.warn_percent) || 20;
    const periodKey = str(budget.period) === "daily" ? "model_accounts.budget.daily_short" : "model_accounts.budget.monthly_short";
    bars.push({
      label: t(periodKey),
      percent: Math.round(pct * 10) / 10,
      detail: `${formatCompactTokens(budget.used_tokens)} / ${formatCompactTokens(budget.limit_tokens)}`,
      resetText: "",
      health: healthFromPercent(pct, { warnAt, cooling: coolingDown }),
    });
  }

  const summaryHealth = str(quota && quota.summary && quota.summary.health)
    || str(item && item.quota_summary && item.quota_summary.health);
  const health = coolingDown
    ? "exhausted"
    : (summaryHealth && summaryHealth !== "unknown" ? summaryHealth : (bars[0]?.health || "unknown"));

  // T-0740: no remaining bar unless the server knows a real remaining value.
  if (!showsRemaining(item)) bars.length = 0;
  const notReported = quotaNotReported(item);
  const visible = bars.length > 0 || unsupported || notReported;
  return {
    visible,
    notReported,
    kind,
    health,
    bars,
    sourceKey: quotaSourceKey(source),
    checkedText,
    probeState,
    stale,
    unsupported,
    error,
    coolingDown,
  };
}

/**
 * Subtle non-blocking low-quota composer warning when the selected account
 * is low (<10%), exhausted, or actively cooling down.
 */
export function lowQuotaWarning(option = null, t = (k) => k, { now = Date.now() } = {}) {
  if (!option || typeof option !== "object") return null;
  const label = str(option.label) || str(option.id);
  if (isCoolingDown(option, now)) {
    return { health: "exhausted", text: t("session.composer.quota_warn_cooldown", { label }) };
  }
  const sum = option.quota_summary;
  if (!sum || typeof sum !== "object") return null;
  const health = str(sum.health);
  if (health === "exhausted") {
    return { health: "exhausted", text: t("session.composer.quota_warn_exhausted", { label }) };
  }
  if (health === "low") {
    const detail = str(sum.short_label);
    return { health: "low", text: t("session.composer.quota_warn_low", { label, remaining: detail }) };
  }
  return null;
}

/**
 * Parse local budget form inputs ({ period, limitText, warnPercent }).
 * Accepts human shorthands like "5M", "500k", "1.5B", or plain integers.
 */
export function parseBudgetInput({ period = "", limitText = "", warnPercent = 20 } = {}) {
  const p = str(period).toLowerCase();
  const raw = str(limitText).replace(/[,_\s]/g, "");
  if (!p && !raw) return { budget: null };
  if (!p && raw) return { error: "model_accounts.budget.period_required" };
  if (p !== "daily" && p !== "monthly") return { error: "model_accounts.budget.invalid" };
  if (!raw) return { budget: null };
  const match = /^(\d+(?:\.\d+)?)([kmb])?$/i.exec(raw);
  if (!match) return { error: "model_accounts.budget.invalid" };
  const base = Number(match[1]);
  const mult = { "": 1, k: 1e3, m: 1e6, b: 1e9 }[(match[2] || "").toLowerCase()] || 1;
  const tokens = Math.round(base * mult);
  if (!Number.isFinite(tokens) || tokens <= 0 || tokens > 1e15) {
    return { error: "model_accounts.budget.invalid" };
  }
  const warn = Math.max(1, Math.min(90, Math.round(Number(warnPercent) || 20)));
  return { budget: { period: p, limit_tokens: tokens, warn_percent: warn } };
}
