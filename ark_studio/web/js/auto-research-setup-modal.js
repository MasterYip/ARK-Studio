// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// 4-element Auto-Research / RRSI setup & hot-update modal (T-1125):
//   - creates new runs via POST /api/units/{uid}/auto-research
//   - hot-updates existing runs via POST /api/units/{uid}/auto-research/config
//   - exposes stall_window, collapsible advanced parameters, and human-only agent_permissions

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import {
  AUTO_RESEARCH_PRESETS,
  millionsToTokens,
  tokensToMillions,
  validateAutoResearchForm,
} from "./auto-research-model.js";
import {
  AUTO_RESEARCH_PLUGIN_ID,
  getOfficialPluginSchema,
  resolvePluginConfig,
} from "./plugin-configs.js";

function emitChanged(detail = {}) {
  if (typeof window !== "undefined" && typeof window.dispatchEvent === "function" && typeof CustomEvent === "function") {
    window.dispatchEvent(new CustomEvent("ark:auto-research-changed", { detail }));
  }
}

/**
 * Open the 4-element Auto-Research setup or hot-update modal on a task or experiment unit.
 */
export function openAutoResearchSetupModal(ctx, unit, existingRun = null, onSaved = null, opts = {}) {
  const uid = String(unit?.uid || unit?.id || "");
  if (!uid) return;
  const sessionId = String(opts?.sessionId || "").trim();
  const isUpdate = Boolean(existingRun);
  const presetCfg = AUTO_RESEARCH_PRESETS[0].config;
  const pluginDefaults = !isUpdate
    ? resolvePluginConfig(AUTO_RESEARCH_PLUGIN_ID, getOfficialPluginSchema(AUTO_RESEARCH_PLUGIN_ID))
    : null;
  const rawDefaultMaxTokensM = Number(pluginDefaults?.defaultMaxTokensM);
  const defaultMaxTokens = Number.isFinite(rawDefaultMaxTokensM) && rawDefaultMaxTokensM > 0
    ? Math.round(rawDefaultMaxTokensM * 1_000_000)
    : 0;
  const initCfg = isUpdate
    ? (existingRun.config || {})
    : {
        ...presetCfg,
        auto_approve_rounds: pluginDefaults.defaultAutoApproveRounds,
        budget: {
          ...presetCfg.budget,
          max_rounds: pluginDefaults.defaultMaxRounds,
          max_gpu_hours: pluginDefaults.defaultMaxGPUHours,
          max_tokens: defaultMaxTokens,
          delta: pluginDefaults.defaultDelta,
          stall_window: pluginDefaults.defaultStallWindow,
        },
        agent_permissions: {
          allow_stall_and_tuning: Boolean(pluginDefaults.defaultAllowStallAndTuning),
          allow_budget_and_target: Boolean(pluginDefaults.defaultAllowBudgetAndTarget),
        },
      };
  const b = initCfg.budget || {};
  const perms = initCfg.agent_permissions || {};

  const field = (label, input, hintText = "") => h("div", { class: "ar-field" },
    h("label", null, label),
    input,
    hintText ? h("div", { class: "ar-hint" }, hintText) : null);

  const metricIn = h("input", { class: "input", value: initCfg.metric || "val_bpb", placeholder: "val_bpb", disabled: isUpdate }); // i18n-ignore: technical metric name example
  const dirSel = h("select", { class: "select", disabled: isUpdate },
    h("option", { value: "lower_is_better", selected: initCfg.direction === "lower_is_better" }, t("auto_research.dir.lower")),
    h("option", { value: "higher_is_better", selected: initCfg.direction !== "lower_is_better" }, t("auto_research.dir.higher")));
  dirSel.value = initCfg.direction === "lower_is_better" ? "lower_is_better" : "higher_is_better";
  const evalIn = h("input", { class: "input mono", value: initCfg.eval_command || "", placeholder: "bash autoresearch/eval.sh" }); // i18n-ignore: shell command example
  const baseIn = h("input", { class: "input", type: "number", step: "any", value: String(initCfg.baseline_score ?? 0) });
  const targetIn = h("input", { class: "input", type: "number", step: "any", value: initCfg.target_score != null ? String(initCfg.target_score) : "", placeholder: t("auto_research.setup.optional") });

  const editableIn = h("input", { class: "input mono", value: (initCfg.editable_paths || []).join(", "), placeholder: "train.py, model/", disabled: isUpdate }); // i18n-ignore: repo path example
  const readonlyIn = h("input", { class: "input mono", value: (initCfg.readonly_paths || []).join(", "), placeholder: "autoresearch/eval.sh, data/heldout/" }); // i18n-ignore: repo path example

  const maxRoundsIn = h("input", { class: "input", type: "number", min: "1", step: "1", value: String(b.max_rounds ?? 10) });
  const maxGPUIn = h("input", { class: "input", type: "number", step: "0.5", min: "0.5", value: String(b.max_gpu_hours ?? 8) });
  const maxTokIn = h("input", { class: "input", type: "number", min: "0", step: "0.5", value: tokensToMillions(b.max_tokens ?? 0) });
  const deltaIn = h("input", { class: "input", type: "number", step: "any", min: "0", value: String(b.delta ?? 0.005) });
  const stallWindowIn = h("input", { class: "input", type: "number", min: "0", step: "1", value: String(b.stall_window ?? 3), "data-ar-field": "stall_window" });

  // Advanced parameters inside collapsible <details>.
  const maxUSDIn = h("input", { class: "input", type: "number", min: "0", step: "any", value: String(b.max_usd ?? 0), "data-ar-field": "max_usd" });
  const beta0In = h("input", { class: "input", type: "number", min: "0", step: "any", value: String(b.beta0 ?? 0), "data-ar-field": "beta0" });
  const beta1In = h("input", { class: "input", type: "number", min: "0", step: "any", value: String(b.beta1 ?? 0.5), "data-ar-field": "beta1" });
  const bMinIn = h("input", { class: "input", type: "number", min: "1", step: "1", value: String(b.b_min ?? 1), "data-ar-field": "b_min" });
  const bMaxIn = h("input", { class: "input", type: "number", min: "1", step: "1", value: String(b.b_max ?? 3), "data-ar-field": "b_max" });
  const baselineCostIn = h("input", { class: "input", type: "number", min: "0", step: "any", value: String(initCfg.baseline_cost ?? 0), "data-ar-field": "baseline_cost" });
  const evalTimeoutIn = h("input", { class: "input", type: "number", min: "1", max: "600", step: "1", value: initCfg.eval_timeout_sec ? String(initCfg.eval_timeout_sec) : "", placeholder: "60", "data-ar-field": "eval_timeout_sec" }); // i18n-ignore: numeric default placeholder
  const evalCwdIn = h("input", { class: "input mono", type: "text", value: initCfg.eval_cwd || "", placeholder: "exp/", "data-ar-field": "eval_cwd" }); // i18n-ignore: repo path example
  const serverEvalChk = h("input", { type: "checkbox", checked: Boolean(initCfg.server_eval_enabled), "data-ar-field": "server_eval_enabled" });
  const platformIn = h("input", { class: "input", type: "text", value: initCfg.platform || "", placeholder: "claude / codex / gemini", "data-ar-field": "platform" }); // i18n-ignore: provider names example
  const modelIn = h("input", { class: "input mono", type: "text", value: initCfg.model || "", "data-ar-field": "model" });
  const gpuServerIn = h("input", { class: "input mono", type: "text", value: initCfg.gpu_server || "", "data-ar-field": "gpu_server" });
  const gpuCountIn = h("input", { class: "input", type: "number", min: "0", step: "1", value: String(initCfg.gpu_count ?? 0), "data-ar-field": "gpu_count" });

  // Agent permissions (default false; human-only to toggle).
  const allowTuningChk = h("input", { type: "checkbox", checked: Boolean(perms.allow_stall_and_tuning), "data-ar-field": "allow_stall_and_tuning" });
  const allowBudgetChk = h("input", { type: "checkbox", checked: Boolean(perms.allow_budget_and_target), "data-ar-field": "allow_budget_and_target" });

  const autoApproveChk = h("input", { type: "checkbox", checked: initCfg.auto_approve_rounds !== false });
  const launchChk = h("input", { type: "checkbox", checked: false });
  const worktreeChk = h("input", { type: "checkbox", checked: true });
  const errBox = h("div", { class: "ar-form-error", hidden: true });

  const applyPreset = (preset) => {
    const c = preset.config;
    if (!isUpdate) {
      metricIn.value = c.metric;
      dirSel.value = c.direction;
      editableIn.value = (c.editable_paths || []).join(", ");
    }
    evalIn.value = c.eval_command;
    baseIn.value = String(c.baseline_score ?? 0);
    baselineCostIn.value = String(c.baseline_cost ?? 0);
    targetIn.value = c.target_score != null ? String(c.target_score) : "";
    readonlyIn.value = (c.readonly_paths || []).join(", ");
    maxRoundsIn.value = String(c.budget?.max_rounds ?? 10);
    maxGPUIn.value = String(c.budget?.max_gpu_hours ?? 8);
    maxTokIn.value = tokensToMillions(c.budget?.max_tokens ?? 0);
    maxUSDIn.value = String(c.budget?.max_usd ?? 0);
    stallWindowIn.value = String(c.budget?.stall_window ?? 3);
    deltaIn.value = String(c.budget?.delta ?? 0.005);
    beta0In.value = String(c.budget?.beta0 ?? 0);
    beta1In.value = String(c.budget?.beta1 ?? 0.5);
    bMinIn.value = String(c.budget?.b_min ?? 1);
    bMaxIn.value = String(c.budget?.b_max ?? 3);
    // Preserve allowTuningChk / allowBudgetChk (presets never alter agent_permissions).
  };

  const presetRow = h("div", { class: "ar-preset-row" },
    h("span", { class: "ar-preset-lbl" }, t("auto_research.setup.presets")),
    ...AUTO_RESEARCH_PRESETS.map((p) => h("button", {
      class: "btn sm ghost", type: "button", onclick: () => applyPreset(p),
    }, t(p.labelKey))));

  const advancedDetails = h("details", { "data-ar-advanced": "1" },
    h("summary", { class: "ar-group-title" }, t("auto_research.setup.group_advanced")),
    h("div", { class: "ar-grid-2" },
      field(t("auto_research.setup.max_usd"), maxUSDIn),
      field(t("auto_research.setup.baseline_cost"), baselineCostIn),
      field(t("auto_research.setup.beta0"), beta0In),
      field(t("auto_research.setup.beta1"), beta1In),
      field(t("auto_research.setup.b_min"), bMinIn),
      field(t("auto_research.setup.b_max"), bMaxIn),
      field(t("auto_research.setup.eval_timeout_sec"), evalTimeoutIn),
      field(t("auto_research.setup.eval_cwd"), evalCwdIn),
      field(t("auto_research.setup.platform"), platformIn),
      field(t("auto_research.setup.model"), modelIn),
      field(t("auto_research.setup.gpu_server"), gpuServerIn),
      field(t("auto_research.setup.gpu_count"), gpuCountIn)),
    h("div", { class: "ar-checks" },
      h("label", { class: "ar-check" }, serverEvalChk, h("span", null, t("auto_research.setup.server_eval_enabled")))));

  const permsSection = h("div", { "data-ar-agent-perms": "1" },
    h("div", { class: "ar-group-title" }, t("auto_research.setup.group_agent_perms")),
    h("div", { class: "ar-checks" },
      h("label", { class: "ar-check" }, allowTuningChk, h("span", null, t("auto_research.setup.perm_stall_tuning"))),
      h("label", { class: "ar-check" }, allowBudgetChk, h("span", null, t("auto_research.setup.perm_budget_target")))),
    h("div", { class: "ar-hint" }, t("auto_research.setup.perm_human_only_hint")));

  const checkItems = [
    h("label", { class: "ar-check" }, autoApproveChk, h("span", null, t("auto_research.setup.auto_approve_rounds"))),
  ];
  if (!isUpdate) {
    checkItems.push(
      h("label", { class: "ar-check" }, worktreeChk, h("span", null, t("auto_research.setup.create_worktree"))),
      h("label", { class: "ar-check" }, launchChk, h("span", null, t("auto_research.setup.launch_session"))),
    );
  }

  const body = h("div", { class: "ar-modal-body" },
    h("p", { class: "ar-lead" }, t("auto_research.setup.lead", { uid })),
    isUpdate ? h("div", { class: "ar-stop-note", "data-ar-update-note": existingRun.run_id },
      t("auto_research.setup.update_note", { run_id: existingRun.run_id, round: existingRun.current_round ?? 0 })) : null,
    presetRow,
    h("div", { class: "ar-group-title" }, t("auto_research.setup.group_metric")),
    h("div", { class: "ar-grid-2" },
      field(t("auto_research.setup.metric"), metricIn),
      field(t("auto_research.setup.direction"), dirSel),
      field(t("auto_research.setup.baseline"), baseIn),
      field(t("auto_research.setup.target"), targetIn)),
    field(t("auto_research.setup.eval_command"), evalIn),
    h("div", { class: "ar-group-title" }, t("auto_research.setup.group_redlines")),
    field(t("auto_research.setup.editable_paths"), editableIn, t("auto_research.setup.paths_hint")),
    field(t("auto_research.setup.readonly_paths"), readonlyIn, t("auto_research.setup.readonly_hint")),
    h("div", { class: "ar-group-title" }, t("auto_research.setup.group_budget")),
    h("div", { class: "ar-grid-2" },
      field(t("auto_research.setup.max_rounds"), maxRoundsIn),
      field(t("auto_research.setup.max_gpu_hours"), maxGPUIn),
      field(t("auto_research.setup.max_tokens"), maxTokIn, t("auto_research.setup.max_tokens_hint")),
      field(t("auto_research.setup.delta"), deltaIn),
      field(t("auto_research.setup.stall_window"), stallWindowIn, t("auto_research.setup.stall_window_hint"))),
    advancedDetails,
    permsSection,
    h("div", { class: "ar-checks" }, ...checkItems),
    errBox);

  const modal = openModal({
    title: t("auto_research.setup.title"),
    wide: true,
    body,
    actions: [
      { label: t("action.cancel"), onClick: () => modal.close() },
      {
        label: isUpdate ? t("auto_research.setup.save") : t("auto_research.setup.enable"),
        primary: true,
        onClick: async () => {
          const check = validateAutoResearchForm({
            metric: metricIn.value,
            direction: dirSel.value,
            eval_command: evalIn.value,
            baseline_score: baseIn.value,
            baseline_cost: baselineCostIn.value,
            target_score: targetIn.value,
            editable_paths: editableIn.value,
            readonly_paths: readonlyIn.value,
            max_rounds: maxRoundsIn.value,
            max_gpu_hours: maxGPUIn.value,
            max_tokens: millionsToTokens(maxTokIn.value),
            max_usd: maxUSDIn.value,
            stall_window: stallWindowIn.value,
            delta: deltaIn.value,
            beta0: beta0In.value,
            beta1: beta1In.value,
            b_min: bMinIn.value,
            b_max: bMaxIn.value,
            eval_timeout_sec: evalTimeoutIn.value,
            eval_cwd: evalCwdIn.value,
            server_eval_enabled: serverEvalChk.checked,
            platform: platformIn.value,
            model: modelIn.value,
            gpu_server: gpuServerIn.value,
            gpu_count: gpuCountIn.value,
            agent_permissions: {
              allow_stall_and_tuning: allowTuningChk.checked,
              allow_budget_and_target: allowBudgetChk.checked,
            },
            auto_approve_rounds: autoApproveChk.checked,
            create_worktree: worktreeChk.checked,
            launch_session: launchChk.checked,
          }, { existingConfig: existingRun?.config || null, isUpdate });
          if (!check.ok) {
            errBox.textContent = t("auto_research.setup.invalid", { fields: check.errors.join(", ") });
            errBox.hidden = false;
            return;
          }
          errBox.hidden = true;
          try {
            const res = isUpdate
              ? await api.autoResearchUpdateConfig(uid, { run_id: existingRun.run_id, ...check.payload })
              : await api.autoResearchStart(uid, sessionId ? { ...check.payload, session_id: sessionId } : check.payload);
            toast(t(isUpdate ? "auto_research.toast.updated" : "auto_research.toast.started"), "ok");
            modal.close();
            if (typeof onSaved === "function") onSaved(res);
            emitChanged({ uid, sessionId });
            if (!isUpdate && res?.session?.id) ctx?.openSessionInSidebar?.(res.session.id, { unit: uid });
          } catch (err) {
            errBox.textContent = err?.message || t("auto_research.toast.error");
            errBox.hidden = false;
          }
        },
      },
    ],
  });
}
