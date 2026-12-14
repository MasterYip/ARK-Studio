// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free view model for the compact Quota Health home widget (T-0634).

const HEALTH_RANK = { exhausted: 0, low: 1, warn: 2, ok: 3, unknown: 4 };
const str = (value) => (value === null || value === undefined ? "" : String(value)).trim();

/** Lower number = more urgent. */
export function quotaHealthRank(health) {
  const key = str(health).toLowerCase();
  return Object.prototype.hasOwnProperty.call(HEALTH_RANK, key) ? HEALTH_RANK[key] : 4;
}

/** True when the account currently has an active cooldown_until timestamp. */
export function isQuotaCooling(account = null, now = Date.now()) {
  const until = str(account && account.cooldown_until);
  if (!until) return false;
  const at = Date.parse(until);
  return Number.isFinite(at) ? at > now : true;
}

function accountHealth(account) {
  return str(account && account.quota_summary && account.quota_summary.health).toLowerCase() || "unknown";
}

function isMonitoredAccount(account, now = Date.now()) {
  if (!account || typeof account !== "object") return false;
  const health = accountHealth(account);
  return (Boolean(health) && health !== "unknown") || isQuotaCooling(account, now);
}

/** Visible iff payload has at least one monitored account (known health or active cooldown). */
export function quotaWidgetVisible(payload = null, { now = Date.now() } = {}) {
  return Boolean(payload && Array.isArray(payload.accounts) && payload.accounts.some((a) => isMonitoredAccount(a, now)));
}

function deriveSummary(accounts = [], now = Date.now()) {
  const out = { total: accounts.length, monitored: 0, ok: 0, warn: 0, low: 0, exhausted: 0, unknown: 0, cooling: 0, worst_health: "unknown" };
  let worstRank = 4;
  for (const account of accounts) {
    if (!account || typeof account !== "object") continue;
    const health = accountHealth(account);
    const cooling = isQuotaCooling(account, now);
    if (cooling) out.cooling += 1;
    if (health === "ok" || health === "warn" || health === "low" || health === "exhausted") out[health] += 1;
    else out.unknown += 1;
    if (health !== "unknown" || cooling) out.monitored += 1;
    const effective = cooling ? "exhausted" : health;
    const rank = quotaHealthRank(effective);
    if (rank < worstRank) {
      worstRank = rank;
      out.worst_health = effective;
    }
  }
  return out;
}

function normalizeSummary(payload, accounts, now) {
  const derived = deriveSummary(accounts, now);
  const raw = payload && payload.summary && typeof payload.summary === "object" ? payload.summary : null;
  if (!raw) return derived;
  const pick = (key) => (typeof raw[key] === "number" && Number.isFinite(raw[key]) ? raw[key] : derived[key]);
  return {
    total: pick("total"),
    monitored: pick("monitored"),
    ok: pick("ok"),
    warn: pick("warn"),
    low: pick("low"),
    exhausted: pick("exhausted"),
    unknown: pick("unknown"),
    cooling: pick("cooling"),
    worst_health: str(raw.worst_health).toLowerCase() || derived.worst_health,
  };
}

/**
 * Filter to monitored accounts, sort by urgency (active cooldown first, then
 * quotaHealthRank, then lowest min_remaining_percent, then label), and slice
 * to maxItems with overflowCount + summary.
 */
export function selectQuotaWidgetItems(payload = null, maxItems = 6, { now = Date.now() } = {}) {
  const accounts = payload && Array.isArray(payload.accounts) ? payload.accounts : [];
  const limit = Number.isFinite(Number(maxItems)) ? Math.max(0, Math.floor(Number(maxItems))) : 6;
  const monitored = accounts.filter((account) => isMonitoredAccount(account, now));
  const sorted = monitored.slice().sort((a, b) => {
    const aCool = isQuotaCooling(a, now) ? 0 : 1;
    const bCool = isQuotaCooling(b, now) ? 0 : 1;
    if (aCool !== bCool) return aCool - bCool;
    const aRank = quotaHealthRank(accountHealth(a));
    const bRank = quotaHealthRank(accountHealth(b));
    if (aRank !== bRank) return aRank - bRank;
    const aPctRaw = a && a.quota_summary ? a.quota_summary.min_remaining_percent : null;
    const bPctRaw = b && b.quota_summary ? b.quota_summary.min_remaining_percent : null;
    const aPct = typeof aPctRaw === "number" && Number.isFinite(aPctRaw) ? aPctRaw : Infinity;
    const bPct = typeof bPctRaw === "number" && Number.isFinite(bPctRaw) ? bPctRaw : Infinity;
    if (aPct !== bPct) return aPct - bPct;
    const aLabel = str(a && (a.label || a.id)).toLowerCase();
    const bLabel = str(b && (b.label || b.id)).toLowerCase();
    return aLabel.localeCompare(bLabel);
  });
  const items = sorted.slice(0, limit);
  return {
    items,
    overflowCount: Math.max(0, sorted.length - items.length),
    summary: normalizeSummary(payload, accounts, now),
  };
}

/** Settings tab target for clicking an account chip in the widget. */
export function quotaSettingsTarget(account = null) {
  const scope = str(account && account.scope).toLowerCase();
  if (scope === "personal") return "personalAgents";
  if (scope === "project") return "agents";
  return "providers";
}

/** Visual semantic tone for a quota health state + cooldown flag. */
export function quotaHealthTone(health, cooling = false) {
  if (cooling) return "err";
  const key = str(health).toLowerCase();
  if (key === "exhausted") return "err";
  if (key === "low" || key === "warn") return "warn";
  if (key === "ok") return "ok";
  return "muted";
}
