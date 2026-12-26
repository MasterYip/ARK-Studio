// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Visual Quota Bar, Local Budget Cap form fields, section quota refresh button,
// and non-blocking low-quota composer notice (T-0631 / T-0632 / T-0633).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import {
  canRefreshQuota, formatCompactTokens, quotaBarModel, lowQuotaWarning, parseBudgetInput, quotaNotReported,
} from "./quota-bar-model.js";

export { canRefreshQuota, quotaBarModel, lowQuotaWarning, parseBudgetInput, quotaNotReported };

/**
 * Crisp visual Quota Bar for account rows (window progress bars, credit balance,
 * local token budget, source chip, last-checked relative time, reset countdown,
 * graceful unsupported hint, and optional inline refresh button).
 */
export function quotaBar(item = {}, { onRefresh = null, unsupportedHint = "model_accounts.quota.unsupported_hint" } = {}) {
  const model = quotaBarModel(item, { t });
  const refreshBtn = onRefresh ? h("button", {
    class: "btn xs ghost quota-refresh-btn",
    type: "button",
    title: t("model_accounts.quota.refresh"),
    "aria-label": t("model_accounts.quota.refresh"),
    "data-quota-refresh": item.id || "",
    onclick: async (event) => {
      event.stopPropagation();
      const btn = event.currentTarget;
      btn.disabled = true;
      btn.classList.add("is-spinning");
      try {
        await onRefresh();
      } finally {
        btn.disabled = false;
        btn.classList.remove("is-spinning");
      }
    },
  }, icon("refresh", "xs")) : null;

  if (!model.visible) {
    return null;
  }

  if ((model.unsupported || model.notReported) && !model.bars.length) {
    // T-0740: one small "relay doesn't report quota" line, never a bar.
    return h("div", { class: "quota-bar quota-bar-unsupported", "data-quota-bar": model.notReported ? "not-reported" : "unsupported" },
      h("span", { class: "quota-unsupported-hint", title: model.error || null },
        t(model.notReported ? "model_accounts.quota.not_reported" : unsupportedHint)),
      refreshBtn);
  }

  const rows = model.bars.map((bar) => h("div", {
    class: bar.meter === false ? "quota-bar-row is-no-meter" : "quota-bar-row",
    "data-quota-health": bar.health,
  },
    h("span", { class: "quota-bar-label" }, bar.label),
    bar.meter === false ? null : h("span", { class: "quota-bar-track", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(Math.round(bar.percent)) },
      h("span", { class: `quota-bar-fill ${bar.health}`, style: { width: `${Math.max(0, Math.min(100, bar.percent))}%` } })),
    h("span", { class: `quota-bar-detail ${bar.health}` }, bar.detail),
    bar.resetText ? h("span", { class: "quota-bar-reset" }, bar.resetText) : null));

  const metaParts = [];
  if (model.sourceKey) {
    metaParts.push(h("span", { class: `quota-source-chip ${model.stale ? "stale" : ""}`, "data-quota-source": model.sourceKey }, t(model.sourceKey)));
  }
  if (model.stale) {
    metaParts.push(h("span", { class: "quota-stale-chip", "data-quota-stale": "" }, t("model_accounts.quota.stale")));
  }
  if (model.checkedText) {
    metaParts.push(h("span", { class: "quota-checked-at" }, model.checkedText));
  }

  return h("div", { class: `quota-bar health-${model.health}`, "data-quota-bar": model.kind || "window" },
    h("div", { class: "quota-bar-rows" }, ...rows),
    (metaParts.length || refreshBtn)
      ? h("div", { class: "quota-bar-meta" }, ...metaParts, refreshBtn)
      : null);
}

/**
 * Subtle non-blocking composer notice when the selected account's quota is
 * low (<10%), exhausted, or cooling down.
 */
export function lowQuotaNotice(option = null) {
  const warn = lowQuotaWarning(option, t);
  if (!warn) return null;
  return h("div", {
    class: `sw-low-quota-notice ${warn.health}`,
    role: "status",
    "data-low-quota-notice": warn.health,
  }, icon("alert", "xs"), h("span", null, warn.text));
}

/**
 * Optional Local Budget Cap form fields embedded in the account Add/Edit modal.
 */
export function budgetFormFields(account = null) {
  const current = (account && account.budget) || null;
  const period = h("select", { class: "select", "data-model-account-budget-period": "" },
    h("option", { value: "" }, t("model_accounts.budget.off")),
    h("option", { value: "daily" }, t("model_accounts.budget.daily")),
    h("option", { value: "monthly" }, t("model_accounts.budget.monthly")));
  period.value = current && current.limit_tokens > 0 ? (current.period || "monthly") : "";

  const limit = h("input", {
    class: "input mono",
    value: current && current.limit_tokens > 0 ? formatCompactTokens(current.limit_tokens) : "",
    placeholder: t("model_accounts.budget.limit_placeholder"),
    autocomplete: "off",
    spellcheck: "false",
    "data-model-account-budget-limit": "",
  });

  const limitField = h("div", { class: "field" },
    h("label", null, t("model_accounts.budget.limit_label")),
    limit,
    h("div", { class: "session-hint" }, t("model_accounts.budget.limit_hint")));

  const sync = () => {
    limitField.hidden = !period.value;
  };
  period.addEventListener("change", sync);
  sync();

  const el = h("div", { class: "launch-form", "data-model-account-budget-fields": "" },
    h("div", { class: "field" },
      h("label", null, t("model_accounts.budget.period_label")),
      period,
      h("div", { class: "session-hint" }, t("model_accounts.budget.period_hint"))),
    limitField);

  return {
    el,
    read() {
      return parseBudgetInput({
        period: period.value,
        limitText: period.value ? limit.value : "",
        warnPercent: (current && current.warn_percent) || 20,
      });
    },
  };
}

/**
 * Section-level "Refresh quota" button for a provider harness header.
 * Hidden when no ready account in the section supports active quota probing.
 */
export function refreshHarnessQuotasButton(accounts = [], adapter = null, reload = () => {}) {
  if (!adapter || !adapter.refreshQuota) return null;
  const targets = (Array.isArray(accounts) ? accounts : []).filter((a) => a && a.id && a.signed_in && canRefreshQuota(a));
  if (!targets.length) return null;
  return h("button", {
    class: "btn sm ghost",
    type: "button",
    title: t("model_accounts.quota.refresh_all_title"),
    "data-quota-refresh-section": "",
    onclick: async (event) => {
      const btn = event.currentTarget;
      btn.disabled = true;
      try {
        let last = null;
        for (const acc of targets) {
          try {
            last = await adapter.refreshQuota(acc.id);
          } catch { /* continue refreshing remaining accounts */ }
        }
        reload(last || undefined);
      } finally {
        btn.disabled = false;
      }
    },
  }, icon("refresh", "sm"), t("model_accounts.quota.refresh_all"));
}
