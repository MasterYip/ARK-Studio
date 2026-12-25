// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Wave 2 PM UI components (T-0761 unit USD cost badge & MyBoard cost/budget
// strip; T-0762 clickable GitHub/Gitea PR/Issue badges on cards & unit editor).

import { h, clear } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { serverJSON } from "./widgets/widget-shared.js";
import {
  budgetMeterState,
  externalLinkChipModel,
  formatCompactTokens,
  formatUSD,
} from "./pm-wave2-model.js";

/**
 * Render a compact USD cost + budget meter badge for a task card or unit editor header.
 * Returns null if the unit has zero spend and no unit-level budget policy.
 */
export function unitCostBadge(unit, { compact = false, variant = "card", onOpenDecision = null } = {}) {
  const c = unit?.cost;
  if (!c) return null;
  const meter = budgetMeterState(c);
  if (meter.spent <= 0 && !meter.hasCap && !(Number(c.unpriced_tokens) > 0)) return null;

  const src = String(c.pricing_source || "estimated");
  const spendText = meter.hasCap && meter.limit > 0
    ? `${formatUSD(meter.spent)} / ${formatUSD(meter.limit)}`
    : formatUSD(meter.spent);
  const tipParts = [
    t("cost.badge_tooltip", {
      spent: formatUSD(meter.spent),
      source: t(`cost.source.${src}`),
      tokens: formatCompactTokens(c.total_tokens || 0),
    }),
  ];
  if (meter.limit > 0) tipParts.push(t("cost.cap_tooltip", { limit: formatUSD(meter.limit), pct: meter.rawPct }));

  const decisionBtn = meter.openDecisionUID && onOpenDecision
    ? h("button", {
      type: "button",
      class: "cost-badge-override-btn",
      "data-budget-override-link": meter.openDecisionUID,
      onclick: (e) => { e.preventDefault(); e.stopPropagation(); onOpenDecision(meter.openDecisionUID); },
    }, t("cost.override_open", { uid: meter.openDecisionUID }))
    : null;

  return h("div", {
    class: `cost-badge cost-variant-${variant} state-${meter.state}${compact ? " compact" : ""}`,
    "data-unit-cost-badge": unit.uid,
    "data-cost-state": meter.state,
    title: tipParts.join("\n"),
  },
    h("span", { class: "cost-badge-main" },
      icon("activity", "sm"),
      h("span", { class: "cost-badge-val mono" }, spendText),
      meter.state === "blocked" ? h("span", { class: "cost-state-tag blocked" }, t("cost.state.blocked")) : null,
      meter.state === "warn" ? h("span", { class: "cost-state-tag warn" }, t("cost.state.warn")) : null),
    meter.hasCap ? h("span", { class: "cost-mini-track", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(Math.round(meter.pct)) },
      h("span", { class: `cost-mini-fill state-${meter.state}`, style: { width: `${meter.pct}%` } })) : null,
    decisionBtn);
}

/**
 * Render clickable PR #N (open/merged) and Issue #N badges for Kanban cards and
 * the unit editor header. Calling e.stopPropagation() ensures clicking a PR link
 * opens the PR without opening the unit editor underneath.
 */
export function externalLinkBadges(unit, { compact = false, variant = "card" } = {}) {
  const raw = Array.isArray(unit?.external_links) ? unit.external_links : [];
  if (!raw.length) return null;
  const shown = compact ? raw.slice(0, 2) : raw.slice(0, 6);
  const chips = shown.map((link) => {
    const m = externalLinkChipModel(link);
    const stateText = t(`webhooks.link_state.${m.tone}`);
    const tip = `${m.provider.toUpperCase()} ${m.repo} ${m.label} (${stateText})${m.title ? ` — ${m.title}` : ""}`;
    const inner = [
      icon("git", "sm"),
      h("span", { class: "ext-link-num mono" }, m.label),
      h("span", { class: "ext-link-state" }, stateText),
    ];
    if (m.href) {
      return h("a", {
        class: `ext-link-chip tone-${m.tone}`,
        href: m.href,
        target: "_blank",
        rel: "noopener noreferrer",
        title: tip,
        "data-ext-link": `${m.provider}:${m.kind}:${m.number}`,
        "data-ext-state": m.tone,
        onclick: (e) => { e.stopPropagation(); },
      }, ...inner);
    }
    return h("span", {
      class: `ext-link-chip tone-${m.tone}`,
      title: tip,
      "data-ext-link": `${m.provider}:${m.kind}:${m.number}`,
      "data-ext-state": m.tone,
    }, ...inner);
  });
  if (raw.length > shown.length) {
    chips.push(h("span", { class: "ext-link-more muted mono" }, `+${raw.length - shown.length}`));
  }
  return h("div", {
    class: `ext-link-badges ext-variant-${variant}${compact ? " compact" : ""}`,
    "data-external-links": unit.uid,
  }, ...chips);
}

/**
 * Compact USD Cost Ledger & Budget Health strip mounted in Home Overview and MyBoard.
 */
export function renderCostBudgetWidget(ctx, { projectId = "", compact = false } = {}) {
  const root = h("section", {
    class: `cost-widget-card${compact ? " compact" : ""}`,
    "data-cost-budget-widget": projectId || "all",
  });

  const paint = (data) => {
    clear(root);
    if (!data) return;
    const total = Number(data.total_usd) || 0;
    const policies = Array.isArray(data.policies) ? data.policies : [];
    const overrides = Array.isArray(data.open_overrides) ? data.open_overrides : [];
    const rows = Array.isArray(data.rows) ? data.rows : [];
    const showEmpty = total <= 0 && policies.length === 0 && overrides.length === 0 && !(Number(data.unpriced_tokens) > 0);
    if (showEmpty) {
      root.classList.toggle("is-empty", true);
      root.appendChild(h("div", { class: "cost-widget-empty" },
        h("span", { class: "cost-widget-title" }, icon("activity", "sm"), h("span", null, t("cost.widget.title"))),
        h("span", { class: "muted small" }, t("cost.widget.empty")),
        h("button", {
          type: "button",
          class: "btn sm ghost",
          "data-open-cost-settings": "",
          onclick: () => ctx?.openSettingsAt?.("budgets"),
        }, t("cost.widget.configure"))));
      return;
    }
    root.classList.toggle("is-empty", false);
    const head = h("div", { class: "cost-widget-head" },
      h("div", { class: "cost-widget-title-wrap" },
        h("span", { class: "cost-widget-title" }, icon("activity", "sm"), h("span", null, t("cost.widget.title"))),
        h("strong", { class: "cost-widget-total mono", "data-cost-total": "" }, formatUSD(total)),
        h("span", { class: "cost-widget-window muted small" }, t("cost.window.30d"))),
      h("div", { class: "cost-widget-head-actions" },
        h("span", { class: "cost-pill reported" }, `${t("cost.source.reported")}: ${formatUSD(data.reported_usd || 0)}`),
        h("span", { class: "cost-pill estimated" }, `${t("cost.source.estimated")}: ${formatUSD(data.estimated_usd || 0)}`),
        Number(data.unpriced_tokens) > 0
          ? h("span", { class: "cost-pill unpriced" }, `${t("cost.source.unpriced")}: ${formatCompactTokens(data.unpriced_tokens)}`)
          : null,
        h("button", {
          type: "button",
          class: "btn sm ghost",
          "data-open-cost-settings": "",
          onclick: () => ctx?.openSettingsAt?.("budgets"),
        }, t("cost.widget.manage"))));

    const policyBars = policies.length
      ? h("div", { class: "cost-widget-policies" }, ...policies.slice(0, 4).map((ps) => {
        const m = budgetMeterState(ps);
        const label = ps.policy?.unit_uid
          ? `${ps.policy.unit_uid} (${t(`cost.period.${ps.policy.period || "total"}`)})`
          : `${t(`cost.scope.${ps.policy?.scope || "project"}`)} (${t(`cost.period.${ps.policy?.period || "monthly"}`)})`;
        return h("div", { class: `cost-policy-meter state-${m.state}`, "data-budget-meter": ps.policy?.id || "" },
          h("div", { class: "cost-policy-meter-head" },
            h("span", { class: "cost-policy-label" }, label),
            h("span", { class: "cost-policy-vals mono" },
              m.limit > 0 ? `${formatUSD(m.spent)} / ${formatUSD(m.limit)}` : formatUSD(m.spent),
              m.state !== "ok" ? h("span", { class: `cost-state-tag ${m.state}` }, t(`cost.state.${m.state}`)) : null)),
          h("div", { class: "cost-meter-track", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(Math.round(m.pct)) },
            h("div", { class: `cost-meter-fill state-${m.state}`, style: { width: `${m.pct}%` } })));
      }))
      : null;

    const overrideBanner = overrides.length
      ? h("div", { class: "cost-override-alert", role: "alert", "data-cost-override-alert": "" },
        icon("alert", "sm"),
        h("span", null, t("cost.widget.override_alert", { n: overrides.length })),
        ...overrides.slice(0, 3).map((ov) => h("button", {
          type: "button",
          class: "btn sm danger",
          onclick: () => ctx?.openUnit?.(ov.decision_uid),
        }, `${ov.decision_uid} (${formatUSD(ov.spent_usd_at_trip)}/${formatUSD(ov.limit_usd_at_trip)})`)))
      : null;

    const topSpenders = rows.length
      ? h("div", { class: "cost-widget-top" },
        h("span", { class: "muted small" }, t("cost.widget.top_units")),
        ...rows.slice(0, 4).map((r) => h("span", { class: "cost-top-chip mono" },
          `${r.key}: ${formatUSD(r.cost_usd)}`)))
      : null;

    root.append(head, overrideBanner, policyBars, topSpenders);
  };

  const load = async () => {
    const pid = projectId || ctx?.S?.project?.id || "all";
    const groupBy = pid === "all" ? "project" : "unit";
    try {
      const data = await serverJSON(`/api/cost/summary?project=${encodeURIComponent(pid)}&window=30d&group_by=${encodeURIComponent(groupBy)}`);
      if (data) paint(data);
    } catch {
      // Non-fatal: widget silently stays collapsed if offline.
    }
  };
  load();
  return root;
}
