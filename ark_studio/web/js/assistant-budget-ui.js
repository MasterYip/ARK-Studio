// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Built-in Assistant background-task budget tier selector (T-1141 / D-0976).
// Shown only in Full/Advanced Mode (SIMPLE_HIDDEN_SECTION_IDS in settings-tabs.js).
// Syncs directly via api.updateMe({ prefs: { assistant_task_budget: { tier } } })
// so profile.js stays untouched under its arch-ratchet line limit.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";

export const ASSISTANT_BUDGET_STORAGE_KEY = "ark.assistantTaskBudget";
export const DEFAULT_ASSISTANT_TASK_BUDGET_TIER = "unlimited";
export const ASSISTANT_TASK_BUDGET_TIERS = Object.freeze(["economy", "balanced", "high", "unlimited"]);

export const ASSISTANT_TASK_BUDGET_SPECS = Object.freeze({
  economy: Object.freeze({ tier: "economy", max_output: 1500, timeout_secs: 20, answer_runes: 3000 }),
  balanced: Object.freeze({ tier: "balanced", max_output: 4000, timeout_secs: 30, answer_runes: 6000 }),
  high: Object.freeze({ tier: "high", max_output: 8000, timeout_secs: 45, answer_runes: 8000 }),
  unlimited: Object.freeze({ tier: "unlimited", max_output: 0, timeout_secs: 60, answer_runes: 10000 }),
});

const defaultStorage = () => (typeof localStorage === "undefined" ? null : localStorage);

/** Normalize a raw tier string or object to one of the four valid tiers. */
export function normalizeAssistantBudgetTier(raw) {
  const val = raw && typeof raw === "object" ? raw.tier : raw;
  const s = String(val || "").trim().toLowerCase();
  return ASSISTANT_TASK_BUDGET_TIERS.includes(s) ? s : DEFAULT_ASSISTANT_TASK_BUDGET_TIER;
}

/** Read current budget tier from profile prefs, localStorage fallback, or default "unlimited". */
export function readAssistantBudgetTier(profile, storage = defaultStorage()) {
  const remote = profile?.prefs?.assistant_task_budget;
  if (remote !== undefined && remote !== null) {
    return normalizeAssistantBudgetTier(remote);
  }
  try {
    const stored = storage?.getItem(ASSISTANT_BUDGET_STORAGE_KEY);
    if (stored) return normalizeAssistantBudgetTier(stored);
  } catch { /* storage unavailable */ }
  return DEFAULT_ASSISTANT_TASK_BUDGET_TIER;
}

function tierSummaryText(tier) {
  const spec = ASSISTANT_TASK_BUDGET_SPECS[normalizeAssistantBudgetTier(tier)];
  const limit = spec.max_output > 0
    ? t("settings.assistant_budget.capped_tokens", { n: spec.max_output.toLocaleString() })
    : t("settings.assistant_budget.unlimited_tokens");
  return t("settings.assistant_budget.detail", {
    limit,
    timeout: spec.timeout_secs,
    runes: spec.answer_runes.toLocaleString(),
  });
}

/** Render the Full-Mode settings panel for built-in Assistant task budget tiers. */
export function assistantBudgetPanel(ctx, { apiClient = api, storage = defaultStorage() } = {}) {
  const status = h("span", { class: "settings-status" });
  let current = readAssistantBudgetTier(ctx?.S?.profile, storage);
  const detail = h("div", { class: "sw-config-note", dataset: { assistantBudgetDetail: "" } }, tierSummaryText(current));
  const select = h("select", {
    class: "sw-select",
    "aria-label": t("settings.assistant_budget.tier_label"),
    "data-assistant-budget-tier": "1",
    onchange: async () => {
      const prev = current;
      const next = normalizeAssistantBudgetTier(select.value);
      current = next;
      detail.textContent = tierSummaryText(next);
      status.textContent = "";
      select.disabled = true;
      try {
        await apiClient.updateMe({ prefs: { assistant_task_budget: { tier: next } } });
        if (ctx?.S?.profile) {
          ctx.S.profile.prefs = { ...(ctx.S.profile.prefs || {}), assistant_task_budget: { tier: next } };
        }
        try { storage?.setItem(ASSISTANT_BUDGET_STORAGE_KEY, next); } catch { /* storage unavailable */ }
        status.textContent = t("toast.saved");
      } catch (err) {
        current = prev;
        select.value = prev;
        detail.textContent = tierSummaryText(prev);
        status.textContent = err?.message || String(err);
      } finally {
        select.disabled = false;
      }
    },
  }, ...ASSISTANT_TASK_BUDGET_TIERS.map((tier) => h("option", {
    value: tier,
    selected: tier === current,
  }, t(`settings.assistant_budget.tier.${tier}`))));
  select.value = current;

  return h("section", { class: "panel settings-panel", "data-assistant-task-budget": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.assistant_budget.title")),
      status),
    h("p", { class: "settings-lead" }, t("settings.assistant_budget.lead")),
    h("div", { class: "settings-row" },
      h("label", { class: "field", style: { minWidth: "260px", maxWidth: "420px", flex: "1 1 280px" } },
        h("span", null, t("settings.assistant_budget.tier_label")),
        select)),
    detail,
    h("p", { class: "settings-note" }, t("settings.assistant_budget.note")));
}
