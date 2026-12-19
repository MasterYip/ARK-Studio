// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Zero-intrusion Auto-Research / RRSI Web UI (T-0713):
//   - 4-element setup modal with preset templates
//   - compact live status strip & collapsible per-round cards (hidden 0px when off)
//   - inline SVG convergence curve for ```ark-metrics blocks with S* envelope

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import {
  AUTO_RESEARCH_PRESETS,
  buildConvergenceSeries,
  fmtScore,
  parseArkMetricsBlocks,
  statusTone,
  validateAutoResearchForm,
} from "./auto-research-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";

function svgEl(tag, attrs = {}, text = "") {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v != null) el.setAttribute(k, String(v));
  }
  if (text) el.textContent = text;
  return el;
}

function statusText(status) {
  const key = `auto_research.status.${String(status || "idle").toLowerCase()}`;
  const label = t(key);
  return label === key ? String(status || "idle") : label;
}

function verdictBadge(verdict) {
  const v = String(verdict || "pending").toLowerCase();
  if (v === "keep" || v === "accepted") return h("span", { class: "ar-verdict is-keep" }, t("auto_research.verdict.keep"));
  if (v === "discard" || v === "rejected") return h("span", { class: "ar-verdict is-discard" }, t("auto_research.verdict.discard"));
  if (v === "escalate" || v === "escalate_human") return h("span", { class: "ar-verdict is-escalate" }, t("auto_research.verdict.escalate"));
  if (v === "rolled_back") return h("span", { class: "ar-verdict is-muted" }, t("auto_research.verdict.rolled_back"));
  return h("span", { class: "ar-verdict is-muted" }, v);
}

/**
 * Render a lightweight inline SVG convergence chart with per-round Keep/Discard
 * markers, the best-so-far envelope S*, and optional target threshold line.
 */
export function renderConvergenceChart(entries, opts = {}) {
  const series = buildConvergenceSeries(entries, opts);
  if (!series) return null;

  const W = 440;
  const H = 148;
  const padL = 44;
  const padR = 16;
  const padT = 14;
  const padB = 24;
  const plotW = W - padL - padR;
  const plotH = H - padT - padB;
  const n = series.points.length;
  const xAt = (i) => (n <= 1 ? padL + plotW / 2 : padL + (i / (n - 1)) * plotW);
  const yAt = (v) => padT + ((series.maxY - v) / (series.maxY - series.minY || 1)) * plotH;

  const svg = svgEl("svg", {
    class: "ar-chart-svg",
    viewBox: `0 0 ${W} ${H}`,
    role: "img",
    "aria-label": t("auto_research.chart.aria", { metric: series.metric }),
  });

  // Grid & Y labels
  for (let i = 0; i <= 2; i++) {
    const val = series.minY + ((series.maxY - series.minY) * (2 - i)) / 2;
    const y = padT + (plotH * i) / 2;
    svg.appendChild(svgEl("line", { class: "ar-chart-grid", x1: padL, y1: y, x2: W - padR, y2: y }));
    svg.appendChild(svgEl("text", { class: "ar-chart-axis", x: padL - 6, y: y + 3, "text-anchor": "end" }, fmtScore(val)));
  }

  // Optional target threshold dashed line
  if (series.targetScore != null) {
    const ty = yAt(series.targetScore);
    svg.appendChild(svgEl("line", { class: "ar-chart-target", x1: padL, y1: ty, x2: W - padR, y2: ty }));
    svg.appendChild(svgEl("text", { class: "ar-chart-target-lbl", x: W - padR, y: Math.max(padT + 9, ty - 4), "text-anchor": "end" },
      `${t("auto_research.chart.target")} ${fmtScore(series.targetScore)}`));
  }

  // Raw score trajectory (faint) & Best envelope S* polyline (accent)
  if (n > 1) {
    const rawPts = series.points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.score).toFixed(1)}`).join(" ");
    const envPts = series.points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.best).toFixed(1)}`).join(" ");
    svg.appendChild(svgEl("polyline", { class: "ar-chart-raw", fill: "none", points: rawPts }));
    svg.appendChild(svgEl("polyline", { class: "ar-chart-env", fill: "none", points: envPts }));
  }

  // Round markers
  series.points.forEach((p, i) => {
    const cx = xAt(i);
    const cy = yAt(p.score);
    const cls = p.verdict === "keep" || p.verdict === "accepted"
      ? "ar-dot-keep"
      : p.verdict === "escalate" || p.verdict === "escalate_human"
        ? "ar-dot-escalate"
        : "ar-dot-discard";
    const dot = svgEl("circle", { class: `ar-chart-dot ${cls}`, cx: cx.toFixed(1), cy: cy.toFixed(1), r: 4 });
    dot.appendChild(svgEl("title", {}, `R${p.round}: ${fmtScore(p.score)} (${p.verdict})`));
    svg.appendChild(dot);
    if (n <= 12 || i === 0 || i === n - 1 || i % Math.ceil(n / 6) === 0) {
      svg.appendChild(svgEl("text", { class: "ar-chart-axis", x: cx.toFixed(1), y: H - 6, "text-anchor": "middle" }, `R${p.round}`));
    }
  });

  const dirLabel = t(series.direction === "lower_is_better" ? "auto_research.dir.lower" : "auto_research.dir.higher");
  return h("div", { class: "ar-chart-card", "data-ar-chart": "1" },
    h("div", { class: "ar-chart-head" },
      h("span", { class: "ar-chart-title" }, `${t("auto_research.chart.title")} · ${series.metric}`),
      h("span", { class: "ar-chart-meta" }, `${dirLabel} · S* ${fmtScore(series.bestScore)}`)),
    svg);
}

/**
 * Render an inline convergence chart directly from a unit's markdown body when
 * it contains fenced ```ark-metrics JSON blocks (zero extra network requests).
 */
export function buildBodyMetricsChart(unit) {
  if (!unit?.body) return null;
  const entries = parseArkMetricsBlocks(unit.body);
  if (!entries.length) return null;
  return renderConvergenceChart(entries);
}

/**
 * Open the 4-element Auto-Research setup modal on a task or experiment unit.
 */
export function openAutoResearchSetupModal(ctx, unit, existingRun = null, onSaved = null) {
  const uid = String(unit?.uid || unit?.id || "");
  if (!uid) return;
  const initCfg = existingRun?.config || AUTO_RESEARCH_PRESETS[0].config;

  const field = (label, input, hintText = "") => h("div", { class: "ar-field" },
    h("label", null, label),
    input,
    hintText ? h("div", { class: "ar-hint" }, hintText) : null);

  const metricIn = h("input", { class: "input", value: initCfg.metric || "val_bpb", placeholder: "val_bpb" }); // i18n-ignore: technical metric name example
  const dirSel = h("select", { class: "select" },
    h("option", { value: "lower_is_better", selected: initCfg.direction === "lower_is_better" }, t("auto_research.dir.lower")),
    h("option", { value: "higher_is_better", selected: initCfg.direction !== "lower_is_better" }, t("auto_research.dir.higher")));
  const evalIn = h("input", { class: "input mono", value: initCfg.eval_command || "", placeholder: "bash autoresearch/eval.sh" }); // i18n-ignore: shell command example
  const baseIn = h("input", { class: "input", type: "number", step: "any", value: String(initCfg.baseline_score ?? 0) });
  const targetIn = h("input", { class: "input", type: "number", step: "any", value: initCfg.target_score != null ? String(initCfg.target_score) : "", placeholder: t("auto_research.setup.optional") });

  const editableIn = h("input", { class: "input mono", value: (initCfg.editable_paths || []).join(", "), placeholder: "train.py, model/" }); // i18n-ignore: repo path example
  const readonlyIn = h("input", { class: "input mono", value: (initCfg.readonly_paths || []).join(", "), placeholder: "autoresearch/eval.sh, data/heldout/" }); // i18n-ignore: repo path example

  const b = initCfg.budget || {};
  const maxRoundsIn = h("input", { class: "input", type: "number", min: "1", value: String(b.max_rounds ?? 10) });
  const maxGPUIn = h("input", { class: "input", type: "number", step: "0.5", min: "0.5", value: String(b.max_gpu_hours ?? 8) });
  const maxTokIn = h("input", { class: "input", type: "number", min: "10000", step: "100000", value: String(b.max_tokens ?? 2000000) });
  const deltaIn = h("input", { class: "input", type: "number", step: "any", min: "0", value: String(b.delta ?? 0.005) });

  const autoApproveChk = h("input", { type: "checkbox", checked: initCfg.auto_approve_rounds !== false });
  const launchChk = h("input", { type: "checkbox", checked: false });
  const worktreeChk = h("input", { type: "checkbox", checked: true });
  const errBox = h("div", { class: "ar-form-error", hidden: true });

  const applyPreset = (preset) => {
    const c = preset.config;
    metricIn.value = c.metric;
    dirSel.value = c.direction;
    evalIn.value = c.eval_command;
    baseIn.value = String(c.baseline_score ?? 0);
    targetIn.value = c.target_score != null ? String(c.target_score) : "";
    editableIn.value = (c.editable_paths || []).join(", ");
    readonlyIn.value = (c.readonly_paths || []).join(", ");
    maxRoundsIn.value = String(c.budget?.max_rounds ?? 10);
    maxGPUIn.value = String(c.budget?.max_gpu_hours ?? 8);
    maxTokIn.value = String(c.budget?.max_tokens ?? 2000000);
    deltaIn.value = String(c.budget?.delta ?? 0.005);
  };

  const presetRow = h("div", { class: "ar-preset-row" },
    h("span", { class: "ar-preset-lbl" }, t("auto_research.setup.presets")),
    ...AUTO_RESEARCH_PRESETS.map((p) => h("button", {
      class: "btn sm ghost", type: "button", onclick: () => applyPreset(p),
    }, t(p.labelKey))));

  const body = h("div", { class: "ar-modal-body" },
    h("p", { class: "ar-lead" }, t("auto_research.setup.lead", { uid })),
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
      field(t("auto_research.setup.max_tokens"), maxTokIn),
      field(t("auto_research.setup.delta"), deltaIn)),
    h("div", { class: "ar-checks" },
      h("label", { class: "ar-check" }, autoApproveChk, h("span", null, t("auto_research.setup.auto_approve_rounds"))),
      h("label", { class: "ar-check" }, worktreeChk, h("span", null, t("auto_research.setup.create_worktree"))),
      h("label", { class: "ar-check" }, launchChk, h("span", null, t("auto_research.setup.launch_session")))),
    errBox);

  const modal = openModal({
    title: t("auto_research.setup.title"),
    wide: true,
    body,
    actions: [
      { label: t("action.cancel"), onClick: () => modal.close() },
      {
        label: existingRun ? t("auto_research.setup.save") : t("auto_research.setup.enable"),
        primary: true,
        onClick: async () => {
          const check = validateAutoResearchForm({
            metric: metricIn.value,
            direction: dirSel.value,
            eval_command: evalIn.value,
            baseline_score: baseIn.value,
            target_score: targetIn.value,
            editable_paths: editableIn.value,
            readonly_paths: readonlyIn.value,
            max_rounds: maxRoundsIn.value,
            max_gpu_hours: maxGPUIn.value,
            max_tokens: maxTokIn.value,
            delta: deltaIn.value,
            auto_approve_rounds: autoApproveChk.checked,
            create_worktree: worktreeChk.checked,
            launch_session: launchChk.checked,
          });
          if (!check.ok) {
            errBox.textContent = t("auto_research.setup.invalid", { fields: check.errors.join(", ") });
            errBox.hidden = false;
            return;
          }
          errBox.hidden = true;
          try {
            const res = await api.autoResearchStart(uid, check.payload);
            toast(t("auto_research.toast.started"), "ok");
            modal.close();
            if (typeof onSaved === "function") onSaved(res);
            if (res?.session?.id) ctx?.openSessionInSidebar?.(res.session.id, { unit: uid });
          } catch (err) {
            errBox.textContent = err?.message || t("auto_research.toast.error");
            errBox.hidden = false;
          }
        },
      },
    ],
  });
}

/**
 * Menu entry for unit-menu.js (only for task & experiment units).
 */
export function autoResearchLaunchAction(ctx, getTask) {
  return {
    label: t("auto_research.launch.toggle"),
    ghost: true,
    close: false,
    onClick: () => {
      const u = getTask?.();
      if (!u) { ctx?.toast?.(t("auto_research.setup.invalid", { fields: "task" }), "err"); return; }
      openAutoResearchSetupModal(ctx, u);
    },
  };
}

export function autoResearchMenuItem(ctx, unit) {
  if (!unit || ctx?.crossProject) return null;
  if (unit.type !== "task" && unit.type !== "experiment") return null;
  return {
    id: "auto-research-setup",
    label: t("auto_research.menu.enable"),
    icon: "activity",
    onClick: () => openAutoResearchSetupModal(ctx, unit, null, () => {
      window.dispatchEvent(new CustomEvent("ark:auto-research-changed", { detail: { uid: unit.uid } }));
    }),
  };
}

/**
 * Zero-intrusion live Auto-Research status strip + round cards + convergence
 * SVG chart mounted inside inspector.js. Stays hidden (0px) whenever the unit
 * has neither an active/persisted Auto-Research run nor ark-metrics entries.
 */
export function buildAutoResearchStrip(ctx, unit) {
  const uid = String(unit?.uid || unit?.id || "");
  const host = h("div", { class: "ar-strip-host", "data-ar-host": uid, hidden: true });
  if (!uid || (unit?.type !== "task" && unit?.type !== "experiment")) return host;

  let expanded = false;

  const paint = (data) => {
    const run = data?.run || null;
    const rounds = Array.isArray(data?.rounds) ? data.rounds : [];
    const metrics = Array.isArray(data?.metrics) ? data.metrics : [];
    if (!run && !metrics.length) {
      host.hidden = true;
      host.replaceChildren();
      return;
    }
    host.hidden = false;
    const nodes = [];

    if (run) {
      const cfg = run.config || {};
      const maxR = cfg.budget?.max_rounds || 10;
      const tone = statusTone(run.status);
      const isPaused = run.status === "paused" || run.status === "waiting_human";
      const isTerminal = run.status === "stopped" || run.status === "completed";

      const act = async (action, msgKey) => {
        try {
          await api.autoResearchAction(uid, action, {});
          toast(t(msgKey), "ok");
          load();
        } catch (err) {
          toast(err?.message || t("auto_research.toast.error"), "err");
        }
      };

      const scoreSummary = cfg.target_score != null
        ? `${fmtScore(run.incumbent_score)} → ${fmtScore(cfg.target_score)}`
        : `${fmtScore(run.incumbent_score)} (S* ${fmtScore(run.best_score)})`;

      const controls = h("div", { class: "ar-strip-actions" },
        !isTerminal && !isPaused ? h("button", { class: "btn sm ghost", type: "button", onclick: () => act("pause", "auto_research.toast.paused") }, t("auto_research.action.pause")) : null,
        isPaused ? h("button", { class: "btn sm primary", type: "button", onclick: () => act("resume", "auto_research.toast.resumed") }, t("auto_research.action.resume")) : null,
        !isTerminal ? h("button", { class: "btn sm ghost is-danger", type: "button", onclick: () => act("stop", "auto_research.toast.stopped") }, t("auto_research.action.stop")) : null,
        rounds.some((r) => r.verdict === "keep")
          ? h("button", { class: "btn sm ghost", type: "button", onclick: () => act("rollback", "auto_research.toast.rolled_back") }, t("auto_research.action.rollback"))
          : null,
        h("button", {
          class: "btn sm ghost", type: "button",
          onclick: () => openAutoResearchSetupModal(ctx, unit, run, () => load()),
        }, t("auto_research.action.config")));

      const strip = h("div", { class: `ar-strip is-${tone}`, "data-ar-strip": run.run_id },
        h("div", { class: "ar-strip-main" },
          h("span", { class: `ar-status-dot is-${tone}` }),
          h("strong", null, t("auto_research.strip.round", { cur: run.current_round || 0, max: maxR })),
          h("span", { class: "ar-sep" }, "·"),
          h("span", { class: "mono ar-score" }, `${cfg.metric || t("auto_research.setup.metric")} ${scoreSummary}`),
          h("span", { class: "ar-sep" }, "·"),
          h("span", { class: `ar-phase is-${tone}` }, statusText(run.status)),
          run.worktree_branch ? h("span", { class: "ar-branch mono" }, run.worktree_branch) : null),
        controls);
      nodes.push(strip);

      if (run.stop_reason) {
        nodes.push(h("div", { class: "ar-stop-note" },
          run.decision_uid
            ? h("button", { class: "link", type: "button", onclick: () => ctx?.openUnit?.(run.decision_uid) }, `${run.decision_uid}: `)
            : null,
          run.stop_reason));
      }

      if (rounds.length) {
        const toggleBtn = h("button", {
          class: "link ar-rounds-toggle", type: "button",
          onclick: () => { expanded = !expanded; paint(data); },
        }, icon("chevron", "sm"), t(expanded ? "auto_research.rounds.hide" : "auto_research.rounds.show", { n: rounds.length }));
        nodes.push(toggleBtn);

        if (expanded) {
          const list = h("div", { class: "ar-rounds-list" },
            ...rounds.slice().reverse().map((rd) => h("div", { class: "ar-round-card" },
              h("div", { class: "ar-round-head" },
                h("strong", null, `R${rd.round_index}`),
                h("span", { class: "mono" }, rd.variant || ""),
                verdictBadge(rd.verdict),
                rd.score != null ? h("span", { class: "mono ar-round-score" }, `${fmtScore(rd.prev_score)} → ${fmtScore(rd.score)}`) : null,
                rd.auto_approved ? h("span", { class: "ar-auto-chip" }, t("auto_research.rounds.auto_approved")) : null,
                rd.session_id ? h("button", {
                  class: "link ar-session-link", type: "button",
                  onclick: () => ctx?.openSessionInSidebar?.(rd.session_id, { unit: uid }),
                }, t("auto_research.rounds.open_session")) : null),
              rd.hypothesis || rd.diff_summary
                ? h("div", { class: "ar-round-desc" }, rd.hypothesis || rd.diff_summary)
                : null)));
          nodes.push(list);
        }
      }
    }

    // Convergence chart from structured metrics or rounds
    const chartEntries = metrics.length ? metrics : rounds.filter((r) => r.score != null);
    if (chartEntries.length) {
      const chart = renderConvergenceChart(chartEntries, {
        direction: run?.config?.direction || "",
        baselineScore: run?.config?.baseline_score,
        targetScore: run?.config?.target_score,
      });
      if (chart) nodes.push(chart);
    }

    host.replaceChildren(...nodes);
  };

  const load = async () => {
    try {
      const data = await api.autoResearchGet(uid);
      if (host.isConnected || data?.enabled || (data?.metrics || []).length) paint(data);
    } catch {
      // Older server or network hiccup: keep zero-intrusion hidden state.
    }
  };

  const onChanged = (ev) => {
    if (!host.isConnected) {
      window.removeEventListener("ark:auto-research-changed", onChanged);
      return;
    }
    if (!ev?.detail?.uid || ev.detail.uid === uid) load();
  };
  window.addEventListener("ark:auto-research-changed", onChanged);
  load();
  return host;
}
