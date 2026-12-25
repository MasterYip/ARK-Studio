// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Project Settings panels for Wave 2:
//   - costBudgetsPanel (T-0761): USD cost ledger, synchronous budget policies,
//     Needs-You budget_override approvals, and model pricing table.
//   - webhooksPanel (T-0762): signed GitHub/Gitea webhook rules (encrypted
//     secrets, unique rule key, non-auto-done guardrail) and delivery retry log.

import { h, clear, copyText } from "../dom.js";
import { icon } from "../icons.js";
import { t } from "../i18n.js";
import { appUrl, projectRequest, tabProjectId } from "../api.js";
import { confirmDialog, toast } from "../components.js";
import {
  WEBHOOK_ACTION_MODES,
  WEBHOOK_EVENTS,
  WEBHOOK_PROVIDERS,
  budgetMeterState,
  formatCompactTokens,
  formatUSD,
  validateWebhookRuleForm,
} from "../pm-wave2-model.js";

function jsonReq(ctx, url, { method = "GET", body = null } = {}) {
  const pid = ctx?.S?.project?.id || tabProjectId() || "";
  return projectRequest(pid, url, { method, ...(body !== null ? { body } : {}) });
}

// ============================================================ T-0761 Budgets & Costs

export function costBudgetsPanel(ctx) {
  const host = h("div", { class: "cost-panel-body", "data-cost-budgets-panel": "" },
    h("div", { class: "muted" }, t("topic.loading")));
  const panel = h("section", { class: "panel settings-panel cost-budgets-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("cost.panel.title"))),
    h("p", { class: "settings-lead" }, t("cost.panel.lead")),
    host);

  let win = "30d";
  let groupBy = "unit";
  const form = { scope: "project", unit_uid: "", period: "monthly", usd_warn: "5", usd_hard_limit: "10" };
  const priceForm = { model: "", input_per_m: "", output_per_m: "", cache_read_per_m: "", cache_write_per_m: "" };

  const load = async () => {
    const pid = ctx?.S?.project?.id || "";
    try {
      const [summary, budgets, pricing] = await Promise.all([
        jsonReq(ctx, `/api/cost/summary?project=${encodeURIComponent(pid)}&window=${encodeURIComponent(win)}&group_by=${encodeURIComponent(groupBy)}`),
        jsonReq(ctx, `/api/cost/budgets?project=${encodeURIComponent(pid)}`),
        jsonReq(ctx, "/api/cost/pricing"),
      ]);
      paint(summary, budgets, pricing?.pricing || []);
    } catch (err) {
      clear(host);
      host.appendChild(h("div", { class: "muted" }, err.message));
    }
  };

  const paint = (summary, budgets, pricing) => {
    clear(host);
    const canEdit = Boolean(budgets?.can_edit);
    const policies = budgets?.policies || summary?.policies || [];
    const overrides = budgets?.open_overrides || summary?.open_overrides || [];
    const rows = summary?.rows || [];

    // Filter controls
    const winSel = h("select", { class: "input sm", "data-cost-window": "" },
      ["24h", "7d", "30d", "month", "all"].map((w) => h("option", { value: w, selected: win === w ? true : undefined }, t(`cost.window.${w}`)))); // i18n-ignore: enum ids
    winSel.addEventListener("change", () => { win = winSel.value; load(); });
    const grpSel = h("select", { class: "input sm", "data-cost-groupby": "" },
      ["unit", "session", "model", "account", "project"].map((g) => h("option", { value: g, selected: groupBy === g ? true : undefined }, t(`cost.group.${g}`)))); // i18n-ignore: enum ids
    grpSel.addEventListener("change", () => { groupBy = grpSel.value; load(); });

    host.appendChild(h("div", { class: "cost-toolbar" },
      h("div", { class: "row tight" },
        h("label", { class: "muted small" }, t("cost.panel.window")), winSel,
        h("label", { class: "muted small" }, t("cost.panel.group_by")), grpSel),
      h("button", { type: "button", class: "btn sm ghost", onclick: load }, icon("refresh", "sm"), t("action.refresh"))));

    // 4 KPI summary cards
    host.appendChild(h("div", { class: "cost-kpi-grid" },
      kpiCard(t("cost.kpi.total"), formatUSD(summary.total_usd || 0), `${summary.events || 0} ${t("cost.kpi.events")}`),
      kpiCard(t("cost.source.reported"), formatUSD(summary.reported_usd || 0), t("cost.kpi.reported_hint")),
      kpiCard(t("cost.source.estimated"), formatUSD(summary.estimated_usd || 0), t("cost.kpi.estimated_hint")),
      kpiCard(t("cost.kpi.tokens"), formatCompactTokens((summary.input_tokens || 0) + (summary.output_tokens || 0) + (summary.cache_read_tokens || 0)),
        t("cost.kpi.cache_read", { n: formatCompactTokens(summary.cache_read_tokens || 0) }))));

    // Open Needs-You budget_override cards
    if (overrides.length) {
      host.appendChild(h("div", { class: "cost-section" },
        h("h4", null, t("cost.overrides.title")),
        ...overrides.map((ov) => h("div", { class: "cost-override-row", "data-override-uid": ov.decision_uid },
          h("div", { class: "cost-override-copy" },
            h("strong", null, `${ov.decision_uid} · ${t(`cost.scope.${ov.scope}`)} (${ov.scope_id})`),
            h("span", { class: "muted small" }, t("cost.overrides.detail", {
              spent: formatUSD(ov.spent_usd_at_trip),
              limit: formatUSD(ov.limit_usd_at_trip),
              n: (ov.paused_sessions || []).length,
            }))),
          h("div", { class: "row tight" },
            h("button", { type: "button", class: "btn sm ghost", onclick: () => ctx?.openUnit?.(ov.decision_uid) }, t("cost.overrides.open")),
            canEdit ? h("button", {
              type: "button", class: "btn sm primary", "data-approve-override": ov.decision_uid,
              onclick: async () => {
                try {
                  await jsonReq(ctx, `/api/cost/overrides/${encodeURIComponent(ov.decision_uid)}/resolve`, {
                    method: "POST", body: { decision: "approve", note: "Approve +50% override and resume" },
                  });
                  toast(t("cost.overrides.approved_toast", { uid: ov.decision_uid }), "ok");
                  load();
                } catch (err) { toast(err.message, "err"); }
              },
            }, t("cost.overrides.approve_50")) : null)))));
    }

    // Active policies + upsert form
    const polList = policies.length
      ? h("div", { class: "cost-policy-list" }, ...policies.map((ps) => {
        const m = budgetMeterState(ps);
        const pol = ps.policy || {};
        return h("div", { class: `cost-policy-row state-${m.state}`, "data-policy-row": pol.id || "" },
          h("div", { class: "cost-policy-main" },
            h("div", { class: "cost-policy-meter-head" },
              h("strong", null, pol.unit_uid ? `${t("cost.scope.unit")} ${pol.unit_uid}` : `${t(`cost.scope.${pol.scope}`)} (${pol.scope_id})`),
              h("span", { class: "cost-pill" }, t(`cost.period.${pol.period || "monthly"}`)),
              h("span", { class: `cost-state-tag ${m.state}` }, t(`cost.state.${m.state}`))),
            h("div", { class: "cost-meter-track" },
              h("div", { class: `cost-meter-fill state-${m.state}`, style: { width: `${m.pct}%` } })),
            h("div", { class: "muted small mono" },
              `${formatUSD(m.spent)} / ${formatUSD(m.limit)} (${t("cost.warn_label")}: ${formatUSD(m.warn)})`)),
          canEdit ? h("button", {
            type: "button", class: "btn sm ghost", title: t("action.delete"),
            onclick: async () => {
              if (!await confirmDialog(t("cost.policy.delete_confirm"), { danger: true })) return;
              try {
                await jsonReq(ctx, "/api/cost/budgets", { method: "POST", body: { action: "delete", scope: pol.scope, scope_id: pol.scope_id } });
                toast(t("cost.policy.deleted"), "ok");
                load();
              } catch (err) { toast(err.message, "err"); }
            },
          }, icon("trash", "sm")) : null);
      }))
      : h("p", { class: "muted small" }, t("cost.policy.none"));

    const policySection = h("div", { class: "cost-section" },
      h("h4", null, t("cost.policy.title")),
      polList);

    if (canEdit) {
      const scopeSel = h("select", { class: "input sm", "data-budget-scope": "" },
        [["project", t("cost.scope.project")], ["unit", t("cost.scope.unit")]].map(([v, l]) =>
          h("option", { value: v, selected: form.scope === v ? true : undefined }, l)));
      const unitIn = h("input", { class: "input sm", placeholder: "T-0001", value: form.unit_uid, "data-budget-unit": "" });
      const periodSel = h("select", { class: "input sm", "data-budget-period": "" },
        ["daily", "monthly", "total"].map((p) => h("option", { value: p, selected: form.period === p ? true : undefined }, t(`cost.period.${p}`)))); // i18n-ignore: enum ids
      const warnIn = h("input", { class: "input sm", type: "number", step: "0.01", min: "0", value: form.usd_warn, "data-budget-warn": "" });
      const hardIn = h("input", { class: "input sm", type: "number", step: "0.01", min: "0", value: form.usd_hard_limit, "data-budget-hard": "" });
      const unitField = fieldWrap(t("cost.policy.unit_uid"), unitIn);
      const syncUnitVis = () => { unitField.hidden = scopeSel.value !== "unit"; };
      scopeSel.addEventListener("change", () => { form.scope = scopeSel.value; syncUnitVis(); });
      unitIn.addEventListener("input", () => { form.unit_uid = unitIn.value; });
      periodSel.addEventListener("change", () => { form.period = periodSel.value; });
      warnIn.addEventListener("input", () => { form.usd_warn = warnIn.value; });
      hardIn.addEventListener("input", () => { form.usd_hard_limit = hardIn.value; });
      syncUnitVis();

      policySection.appendChild(h("div", { class: "cost-form-grid" },
        fieldWrap(t("cost.policy.scope"), scopeSel),
        unitField,
        fieldWrap(t("cost.policy.period"), periodSel),
        fieldWrap(t("cost.policy.warn_usd"), warnIn),
        fieldWrap(t("cost.policy.hard_usd"), hardIn),
        h("button", {
          type: "button", class: "btn sm primary", "data-budget-save": "",
          onclick: async () => {
            try {
              await jsonReq(ctx, "/api/cost/budgets", {
                method: "POST",
                body: {
                  action: "upsert", scope: form.scope, unit_uid: form.unit_uid.trim(),
                  period: form.period, usd_warn: Number(form.usd_warn) || 0,
                  usd_hard_limit: Number(form.usd_hard_limit) || 0, enabled: true,
                },
              });
              toast(t("cost.policy.saved"), "ok");
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, t("cost.policy.save"))));
    }
    host.appendChild(policySection);

    // Breakdown table
    host.appendChild(h("div", { class: "cost-section" },
      h("h4", null, t("cost.breakdown.title")),
      rows.length ? h("div", { class: "wave2-table-wrap" }, h("table", { class: "wave2-table" },
        h("thead", null, h("tr", null,
          h("th", null, t(`cost.group.${groupBy}`)),
          h("th", null, t("cost.col.total_usd")),
          h("th", null, t("cost.col.in_out")),
          h("th", null, t("cost.col.cache_read")),
          h("th", null, t("cost.col.events")))),
        h("tbody", null, ...rows.slice(0, 25).map((r) => h("tr", null,
          h("td", { class: "mono" }, r.key),
          h("td", { class: "mono" }, formatUSD(r.cost_usd)),
          h("td", { class: "mono muted" }, `${formatCompactTokens(r.input_tokens)} / ${formatCompactTokens(r.output_tokens)}`),
          h("td", { class: "mono muted" }, formatCompactTokens(r.cache_read_tokens)),
          h("td", { class: "mono muted" }, String(r.events || 0)))))))
        : h("p", { class: "muted small" }, t("cost.breakdown.empty"))));

    // Model pricing catalog (collapsible)
    const priceBody = h("div", { class: "wave2-table-wrap" }, h("table", { class: "wave2-table" },
      h("thead", null, h("tr", null,
        h("th", null, t("cost.pricing.model")),
        h("th", null, t("cost.pricing.in_m")),
        h("th", null, t("cost.pricing.out_m")),
        h("th", null, t("cost.pricing.cache_read_m")),
        h("th", null, t("cost.pricing.cache_write_m")))),
      h("tbody", null, ...pricing.slice(0, 30).map((mp) => h("tr", null,
        h("td", { class: "mono" }, mp.model, mp.custom ? h("span", { class: "cost-pill" }, t("cost.pricing.custom")) : null),
        h("td", { class: "mono" }, formatUSD(mp.input_per_m)),
        h("td", { class: "mono" }, formatUSD(mp.output_per_m)),
        h("td", { class: "mono" }, formatUSD(mp.cache_read_per_m)),
        h("td", { class: "mono" }, formatUSD(mp.cache_write_per_m)))))));

    const priceDetails = h("details", { class: "cost-pricing-details" },
      h("summary", null, t("cost.pricing.title", { n: pricing.length })),
      priceBody);
    if (canEdit) {
      const mIn = h("input", { class: "input sm", placeholder: "my-custom-model", value: priceForm.model });
      const iIn = h("input", { class: "input sm", type: "number", step: "0.01", placeholder: "1.00", value: priceForm.input_per_m });
      const oIn = h("input", { class: "input sm", type: "number", step: "0.01", placeholder: "5.00", value: priceForm.output_per_m });
      const cIn = h("input", { class: "input sm", type: "number", step: "0.01", placeholder: "0.10", value: priceForm.cache_read_per_m });
      mIn.addEventListener("input", () => { priceForm.model = mIn.value; });
      iIn.addEventListener("input", () => { priceForm.input_per_m = iIn.value; });
      oIn.addEventListener("input", () => { priceForm.output_per_m = oIn.value; });
      cIn.addEventListener("input", () => { priceForm.cache_read_per_m = cIn.value; });
      priceDetails.appendChild(h("div", { class: "cost-form-grid" },
        fieldWrap(t("cost.pricing.model"), mIn),
        fieldWrap(t("cost.pricing.in_m"), iIn),
        fieldWrap(t("cost.pricing.out_m"), oIn),
        fieldWrap(t("cost.pricing.cache_read_m"), cIn),
        h("button", {
          type: "button", class: "btn sm",
          onclick: async () => {
            try {
              await jsonReq(ctx, "/api/cost/pricing", {
                method: "POST",
                body: {
                  action: "set", model: priceForm.model.trim(),
                  input_per_m: Number(priceForm.input_per_m) || 0,
                  output_per_m: Number(priceForm.output_per_m) || 0,
                  cache_read_per_m: Number(priceForm.cache_read_per_m) || 0,
                  cache_write_per_m: Number(priceForm.input_per_m) || 0,
                },
              });
              toast(t("cost.pricing.saved"), "ok");
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, t("cost.pricing.save"))));
    }
    host.appendChild(priceDetails);
  };

  load();
  return panel;
}

// ============================================================ T-0762 Webhooks

export function webhooksPanel(ctx) {
  const host = h("div", { class: "webhooks-panel-body", "data-webhooks-panel": "" },
    h("div", { class: "muted" }, t("topic.loading")));
  const panel = h("section", { class: "panel settings-panel webhooks-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("webhooks.title"))),
    h("p", { class: "settings-lead" }, t("webhooks.lead")),
    host);

  const form = { provider: "github", event_type: "pull_request", action_mode: "move_to_review", repo_filter: "", target_url: "", secret: "" };

  const load = async () => {
    try {
      const data = await jsonReq(ctx, "/api/project/webhooks");
      paint(data);
    } catch (err) {
      clear(host);
      host.appendChild(h("div", { class: "muted" }, err.message));
    }
  };

  const paint = (data) => {
    clear(host);
    const canEdit = Boolean(data?.can_edit);
    const rules = data?.rules || [];
    const deliveries = data?.deliveries || [];
    const ghURL = data?.inbound_urls?.github ? appUrl(data.inbound_urls.github) : "";
    const gtURL = data?.inbound_urls?.gitea ? appUrl(data.inbound_urls.gitea) : "";

    // Red-line safety notice + copyable inbound URLs
    host.appendChild(h("div", { class: "webhook-guard-notice" },
      icon("shield", "sm"),
      h("span", null, t("webhooks.guard_notice"))));

    host.appendChild(h("div", { class: "webhook-endpoints" },
      endpointRow("GitHub", ghURL),
      endpointRow("Gitea", gtURL))); // i18n-ignore: brand name

    // Rules list + create form
    const rulesList = rules.length
      ? h("div", { class: "webhook-rules-list" }, ...rules.map((r) => h("div", { class: "webhook-rule-row", "data-webhook-rule": r.id },
        h("div", { class: "webhook-rule-main" },
          h("div", { class: "row tight" },
            h("strong", { class: "mono" }, `${r.provider.toUpperCase()} · ${r.event_type}`),
            h("span", { class: "cost-pill" }, t(`webhooks.action.${r.action_mode}`)),
            r.has_secret ? h("span", { class: "cost-pill reported" }, `${t("webhooks.secret_sealed")}: ${r.secret_hint || "••••"}`) : null),
          h("div", { class: "muted small" },
            r.repo_filter ? `${t("webhooks.repo_filter")}: ${r.repo_filter}` : t("webhooks.all_repos"),
            r.target_url ? ` · ${t("webhooks.outbound")}: ${r.target_url}` : "")),
        canEdit ? h("button", {
          type: "button", class: "btn sm ghost", title: t("action.delete"),
          onclick: async () => {
            if (!await confirmDialog(t("webhooks.delete_confirm"), { danger: true })) return;
            try {
              await jsonReq(ctx, `/api/project/webhooks/rules/${encodeURIComponent(r.id)}`, { method: "DELETE" });
              toast(t("webhooks.deleted"), "ok");
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, icon("trash", "sm")) : null)))
      : h("p", { class: "muted small" }, t("webhooks.rules_empty"));

    const ruleSection = h("div", { class: "cost-section" }, h("h4", null, t("webhooks.rules_title")), rulesList);
    if (canEdit) {
      const provSel = h("select", { class: "input sm", "data-webhook-provider": "" },
        WEBHOOK_PROVIDERS.map((p) => h("option", { value: p, selected: form.provider === p ? true : undefined }, p.toUpperCase())));
      const evSel = h("select", { class: "input sm", "data-webhook-event": "" },
        WEBHOOK_EVENTS.map((ev) => h("option", { value: ev, selected: form.event_type === ev ? true : undefined }, ev)));
      const modeSel = h("select", { class: "input sm", "data-webhook-mode": "" },
        WEBHOOK_ACTION_MODES.map((m) => h("option", { value: m, selected: form.action_mode === m ? true : undefined }, t(`webhooks.action.${m}`))));
      const secIn = h("input", { class: "input sm", type: "password", autocomplete: "new-password", placeholder: t("webhooks.secret_placeholder"), value: form.secret, "data-webhook-secret": "" });
      const repoIn = h("input", { class: "input sm", placeholder: "org/repo", value: form.repo_filter, "data-webhook-repo": "" });
      const outIn = h("input", { class: "input sm", placeholder: "https://hooks.example.com/ark", value: form.target_url, "data-webhook-target": "" });
      provSel.addEventListener("change", () => { form.provider = provSel.value; });
      evSel.addEventListener("change", () => { form.event_type = evSel.value; });
      modeSel.addEventListener("change", () => { form.action_mode = modeSel.value; });
      secIn.addEventListener("input", () => { form.secret = secIn.value; });
      repoIn.addEventListener("input", () => { form.repo_filter = repoIn.value; });
      outIn.addEventListener("input", () => { form.target_url = outIn.value; });

      ruleSection.appendChild(h("div", { class: "cost-form-grid" },
        fieldWrap(t("webhooks.provider"), provSel),
        fieldWrap(t("webhooks.event_type"), evSel),
        fieldWrap(t("webhooks.action_mode"), modeSel),
        fieldWrap(t("webhooks.secret"), secIn),
        fieldWrap(t("webhooks.repo_filter"), repoIn),
        fieldWrap(t("webhooks.outbound_url"), outIn),
        h("button", {
          type: "button", class: "btn sm primary", "data-webhook-save": "",
          onclick: async () => {
            const { errors, payload } = validateWebhookRuleForm(form);
            if (errors.length) { toast(t("webhooks.form_invalid", { fields: errors.join(", ") }), "err"); return; }
            try {
              await jsonReq(ctx, "/api/project/webhooks/rules", { method: "POST", body: payload });
              form.secret = "";
              toast(t("webhooks.saved"), "ok");
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, t("webhooks.add_rule"))));
    }
    host.appendChild(ruleSection);

    // Persistent delivery log & retry table
    host.appendChild(h("div", { class: "cost-section" },
      h("h4", null, t("webhooks.deliveries_title")),
      deliveries.length ? h("div", { class: "wave2-table-wrap" }, h("table", { class: "wave2-table" },
        h("thead", null, h("tr", null,
          h("th", null, t("webhooks.col.dir")),
          h("th", null, t("webhooks.col.event")),
          h("th", null, t("webhooks.col.status")),
          h("th", null, t("webhooks.col.unit")),
          h("th", null, t("webhooks.col.summary")),
          h("th", null, ""))),
        h("tbody", null, ...deliveries.slice(0, 30).map((d) => h("tr", { "data-webhook-delivery": d.id },
          h("td", { class: "mono" }, d.direction),
          h("td", { class: "mono" }, `${d.provider}/${d.event_type}`),
          h("td", null, h("span", { class: `cost-pill wh-status-${d.status}` }, d.status)),
          h("td", null, d.unit_uid ? h("button", { type: "button", class: "linklike mono", onclick: () => ctx?.openUnit?.(d.unit_uid) }, d.unit_uid) : "—"),
          h("td", { class: "small" }, d.summary || d.error_text || "—"),
          h("td", null, canEdit && d.direction === "outbound" && d.status !== "ok"
            ? h("button", {
              type: "button", class: "btn sm ghost",
              onclick: async () => {
                try {
                  await jsonReq(ctx, `/api/project/webhooks/deliveries/${encodeURIComponent(d.id)}/retry`, { method: "POST", body: {} });
                  toast(t("webhooks.retried"), "ok");
                  load();
                } catch (err) { toast(err.message, "err"); }
              },
            }, t("webhooks.retry"))
            : null))))))
        : h("p", { class: "muted small" }, t("webhooks.deliveries_empty"))));
  };

  load();
  return panel;
}

function endpointRow(label, url) {
  return h("div", { class: "webhook-endpoint-row" },
    h("span", { class: "webhook-endpoint-label" }, label),
    h("code", { class: "webhook-endpoint-url mono" }, url),
    h("button", {
      type: "button", class: "btn sm ghost",
      onclick: async () => {
        const ok = await copyText(url);
        toast(t(ok ? "webhooks.copied" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
      },
    }, icon("copy", "sm"), t("action.copy")));
}

function kpiCard(label, val, sub) {
  return h("div", { class: "cost-kpi-card" },
    h("span", { class: "muted small" }, label),
    h("strong", { class: "mono cost-kpi-val" }, val),
    h("span", { class: "muted small" }, sub));
}

function fieldWrap(label, control) {
  return h("label", { class: "cost-field" }, h("span", { class: "small muted" }, label), control);
}
