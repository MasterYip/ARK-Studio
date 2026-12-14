// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Compact Quota Health home widget mounted inside runtimeCommandPanel (T-0634).
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { serverJSON } from "./widget-shared.js";
import {
  isQuotaCooling, quotaHealthTone, quotaSettingsTarget,
  quotaWidgetVisible, selectQuotaWidgetItems,
} from "./widget-quota-model.js";

const CACHE_TTL_MS = 20_000;
const summaryCache = new Map();

export function clearQuotaWidgetCache() {
  summaryCache.clear();
}

function getCachedSummary(cacheKey, now = Date.now()) {
  const entry = summaryCache.get(cacheKey);
  if (!entry) return null;
  if (now - entry.ts > CACHE_TTL_MS) {
    summaryCache.delete(cacheKey);
    return null;
  }
  return entry.payload;
}

function setCachedSummary(cacheKey, payload, now = Date.now()) {
  summaryCache.set(cacheKey, { ts: now, payload });
}

function openSettingsTarget(ctx, target) {
  if (typeof ctx?.openSettingsAt === "function") {
    ctx.openSettingsAt(target);
    return;
  }
  if (typeof window !== "undefined" && window.location) {
    window.location.hash = `#/settings/${target}`;
  }
}

function summaryPillData(summary, totalMonitored) {
  const monitored = Number(summary?.monitored) || totalMonitored || 0;
  const rawIssues = (Number(summary?.exhausted) || 0)
    + (Number(summary?.low) || 0)
    + (Number(summary?.cooling) || 0);
  const issues = monitored > 0 ? Math.min(monitored, rawIssues) : rawIssues;
  const warn = Number(summary?.warn) || 0;
  const ok = Number(summary?.ok) || monitored;
  if (issues > 0) return { tone: "err", text: t("quota_widget.summary.issues", { n: issues }) };
  if (warn > 0) return { tone: "warn", text: t("quota_widget.summary.warn", { n: warn }) };
  return { tone: "ok", text: t("quota_widget.summary.ok", { n: ok }) };
}

function renderQuotaChip(account, ctx) {
  const cooling = isQuotaCooling(account);
  const health = account?.quota_summary?.health || "unknown";
  const tone = quotaHealthTone(health, cooling);
  const labelText = String(account?.label || account?.harness || account?.id || "").trim();
  const shortText = cooling
    ? t("model_accounts.quota.badge_cooldown")
    : String(account?.quota_summary?.short_label || "").trim();
  const pctRaw = account?.quota_summary?.min_remaining_percent;
  const hasPct = typeof pctRaw === "number" && Number.isFinite(pctRaw);
  const pct = hasPct ? Math.max(0, Math.min(100, pctRaw)) : 0;
  const titleParts = [labelText];
  if (account?.harness && account.harness !== labelText) titleParts.push(account.harness);
  if (shortText) titleParts.push(shortText);

  return h("button", {
    type: "button",
    class: `hw-quota-item is-${tone}`,
    title: titleParts.join(" · "),
    "data-quota-account": account?.id || "",
    onclick: () => openSettingsTarget(ctx, quotaSettingsTarget(account)),
  },
    h("span", { class: "hw-quota-item-top" },
      h("span", { class: `hw-quota-dot is-${tone}`, "aria-hidden": "true" }),
      h("span", { class: "hw-quota-label" }, labelText),
      shortText ? h("span", { class: "hw-quota-val" }, shortText) : null),
    hasPct ? h("span", { class: "hw-quota-meter", "aria-hidden": "true" },
      h("span", { class: `hw-quota-fill is-${tone}`, style: { width: `${pct}%` } })) : null);
}

/**
 * Compact quota health strip for Project Home Overview and Global MyBoard Runtime.
 * Stays hidden via the `hidden` attribute when no monitored accounts exist or on error.
 */
export function renderQuotaHealthWidget(ctx, opts = {}) {
  const rawPid = String(opts.projectId || ctx?.S?.project?.id || "").trim();
  const projectId = rawPid.startsWith("prj_") ? rawPid : "";
  const cacheKey = projectId || "__global__";
  const maxItems = Number.isFinite(Number(opts.maxItems)) ? Number(opts.maxItems) : 6;
  const manageTarget = projectId ? "agents" : "personalAgents";
  const fetchSummary = typeof opts.fetcher === "function"
    ? opts.fetcher
    : typeof ctx?.api?.modelAccountsQuotaSummary === "function"
      ? ((pid) => ctx.api.modelAccountsQuotaSummary(pid))
      : ((pid) => serverJSON(`/api/model-accounts/quota-summary${pid ? `?project=${encodeURIComponent(pid)}` : ""}`));

  const el = h("div", {
    class: `hw-quota-strip${opts.compact ? " is-compact" : ""}`,
    "data-quota-health-widget": "",
  });
  el.hidden = true;

  const paint = (payload) => {
    if (!quotaWidgetVisible(payload)) {
      clear(el);
      el.hidden = true;
      return;
    }
    const { items, overflowCount, summary } = selectQuotaWidgetItems(payload, maxItems);
    if (!items.length) {
      clear(el);
      el.hidden = true;
      return;
    }
    const pill = summaryPillData(summary, items.length + overflowCount);
    clear(el);
    el.hidden = false;
    el.appendChild(
      h("div", { class: "hw-quota-head" },
        h("div", { class: "hw-quota-title-row" },
          icon("activity", "sm"),
          h("b", { class: "hw-quota-title" }, t("quota_widget.title")),
          h("span", { class: `hw-quota-pill is-${pill.tone}`, "data-quota-summary-pill": pill.tone }, pill.text)),
        h("button", {
          type: "button",
          class: "link hw-quota-manage",
          "data-quota-manage": manageTarget,
          onclick: () => openSettingsTarget(ctx, manageTarget),
        }, t("quota_widget.manage"))));
    el.appendChild(
      h("div", { class: "hw-quota-items" },
        ...items.map((account) => renderQuotaChip(account, ctx)),
        overflowCount > 0 ? h("button", {
          type: "button",
          class: "hw-quota-overflow",
          title: t("quota_widget.more_title", { n: overflowCount }),
          "data-quota-overflow": String(overflowCount),
          onclick: () => openSettingsTarget(ctx, manageTarget),
        }, `+${overflowCount}`) : null));
  };

  let reqSeq = 0;
  const load = (force = false) => {
    if (!force) {
      const cached = getCachedSummary(cacheKey);
      if (cached) {
        paint(cached);
        return;
      }
    }
    if (typeof opts.fetcher !== "function" && typeof fetch !== "function") return;
    const seq = ++reqSeq;
    Promise.resolve()
      .then(() => fetchSummary(projectId))
      .then((payload) => {
        if (seq !== reqSeq) return;
        if (payload && Array.isArray(payload.accounts)) {
          setCachedSummary(cacheKey, payload);
          paint(payload);
        } else if (!getCachedSummary(cacheKey)) {
          el.hidden = true;
        }
      })
      .catch(() => {
        if (seq !== reqSeq) return;
        if (!getCachedSummary(cacheKey)) el.hidden = true;
      });
  };

  if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
    const onAccountsChanged = () => {
      if (el.isConnected === false) {
        window.removeEventListener?.("ark:model-accounts-changed", onAccountsChanged);
        return;
      }
      clearQuotaWidgetCache();
      load(true);
    };
    window.addEventListener("ark:model-accounts-changed", onAccountsChanged);
  }

  load(false);
  return el;
}
