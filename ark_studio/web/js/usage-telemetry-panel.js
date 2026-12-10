// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Personal Settings › Input & Onboarding › Debug Usage Trajectory panel (T-0272).
import { h, clear, copyText, download } from "./dom.js";
import { t, getLang, hasKey } from "./i18n.js";
import { icon } from "./icons.js";
import { confirmDialog, openModal, toast } from "./components.js";
import {
  KNOWN_UI_SURFACES,
  analyzeTelemetry,
  formatDurationMs,
  formatSpanMs,
  formatTelemetryJsonl,
  formatTelemetryMarkdown,
} from "./usage-telemetry-model.js";
import {
  TELEMETRY_CHANGED,
  clearTelemetryEvents,
  flushCurrentRouteDwell,
  getTelemetryEvents,
  isTelemetryEnabled,
  setTelemetryEnabled,
} from "./usage-telemetry.js";

const SURFACE_LABEL_MAP = new Map(KNOWN_UI_SURFACES.map((s) => [s.target, s.labelKey]));

function resolveSurfaceLabel(target) {
  const key = SURFACE_LABEL_MAP.get(target)
    || (!target.startsWith("route:") ? SURFACE_LABEL_MAP.get(`route:${target}`) : "");
  if (key && hasKey(key)) return t(key);
  return target;
}

function dateStamp(now = new Date()) {
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, "0");
  const d = String(now.getDate()).padStart(2, "0");
  return `${y}${m}${d}`;
}

function formatPct(ratio) {
  return `${Math.round(Math.max(0, Number(ratio) || 0) * 100)}%`;
}

function renderBarList(rows, { emptyText }) {
  if (!rows.length) {
    return h("p", { class: "muted small ut-empty" }, emptyText);
  }
  return h("div", { class: "ut-bars" }, ...rows.map((row) => h("div", { class: "ut-bar-row" },
    h("div", { class: "ut-bar-head" },
      h("span", { class: "ut-bar-label", title: row.target }, row.label),
      h("span", { class: "ut-bar-meta mono" }, row.meta)),
    h("div", { class: "ut-bar-track", "aria-hidden": "true" },
      h("div", {
        class: "ut-bar-fill",
        style: { width: `${Math.max(row.pct > 0 ? 3 : 0, Math.min(100, Math.round(row.pct * 100)))}%` },
      })))));
}

/**
 * Renders the Usage Trajectory Debug Mode toggle + embedded Analytics Panel
 * for Personal Settings › Input & Onboarding (`experimentalPanel`).
 */
export function usageTelemetryBlock(ctx = null) {
  const notify = (msg, kind = "ok") => (ctx?.toast ? ctx.toast(msg, kind) : toast(msg, kind));
  const root = h("div", { class: "ut-block", "data-usage-telemetry": "" });

  const toggleInput = h("input", {
    type: "checkbox",
    checked: isTelemetryEnabled(),
    "data-telemetry-toggle": "1",
    onchange: () => {
      const next = setTelemetryEnabled(toggleInput.checked);
      notify(t(next ? "telemetry.toast.enabled" : "telemetry.toast.disabled"), "ok");
      renderPanel();
    },
  });

  const toggleRow = h("label", { class: "settings-toggle-row ut-toggle" },
    toggleInput,
    h("div", { class: "settings-toggle-copy" },
      h("span", { class: "settings-toggle-title" },
        t("telemetry.toggle_label"),
        h("span", { class: "ut-rec-chip", hidden: !isTelemetryEnabled() },
          h("span", { class: "ut-rec-dot", "aria-hidden": "true" }),
          t("telemetry.rec_badge"))),
      h("span", { class: "settings-toggle-desc" }, t("telemetry.privacy_note"))));

  const panelHost = h("div", { class: "ut-panel-host" });

  let lowFreqOpen = false;

  function renderPanel() {
    const enabled = isTelemetryEnabled();
    toggleInput.checked = enabled;
    const recChip = toggleRow.querySelector(".ut-rec-chip");
    if (recChip) recChip.hidden = !enabled;

    if (enabled) flushCurrentRouteDwell({ finalize: false });
    const events = getTelemetryEvents();
    clear(panelHost);

    if (!enabled && events.length === 0) return;

    const lang = getLang();
    const report = analyzeTelemetry(events);
    const { summary, topRoutes, topActions, topTransitions, lowFreqCandidates } = report;

    // 4 compact KPI cards
    const kpiGrid = h("div", { class: "ut-kpi-grid" },
      h("div", { class: "ut-kpi" },
        h("span", { class: "ut-kpi-label" }, t("telemetry.kpi.events")),
        h("strong", { class: "ut-kpi-val mono" }, String(summary.totalEvents)),
        h("span", { class: "ut-kpi-sub muted" }, t("telemetry.kpi.events_split", {
          routes: summary.routeViews,
          actions: summary.uiActions,
        }))),
      h("div", { class: "ut-kpi" },
        h("span", { class: "ut-kpi-label" }, t("telemetry.kpi.sessions")),
        h("strong", { class: "ut-kpi-val mono" }, String(summary.sessionCount)),
        h("span", { class: "ut-kpi-sub muted" }, t("telemetry.kpi.sessions_hint"))),
      h("div", { class: "ut-kpi" },
        h("span", { class: "ut-kpi-label" }, t("telemetry.kpi.dwell")),
        h("strong", { class: "ut-kpi-val mono" }, formatDurationMs(summary.totalDwellMs, lang)),
        h("span", { class: "ut-kpi-sub muted" }, t("telemetry.kpi.mode_mix", {
          full: summary.uiModeMix.full || 0,
          simple: summary.uiModeMix.simple || 0,
        }))),
      h("div", { class: "ut-kpi" },
        h("span", { class: "ut-kpi-label" }, t("telemetry.kpi.span")),
        h("strong", { class: "ut-kpi-val mono" }, summary.firstTs ? formatSpanMs(summary.spanMs, lang) : "—"),
        h("span", { class: "ut-kpi-sub muted" }, t("telemetry.kpi.viewport_mix", {
          desktop: summary.viewportMix.desktop || 0,
          mobile: (summary.viewportMix.mobile || 0) + (summary.viewportMix.tablet || 0),
        }))));

    // Top routes
    const routeRows = topRoutes.slice(0, 8).map((r) => ({
      target: r.target,
      label: resolveSurfaceLabel(r.target),
      meta: `${formatDurationMs(r.totalDwellMs, lang)} · ${formatPct(r.dwellShare)} (${r.visits})`,
      pct: r.dwellShare || (summary.routeViews > 0 ? r.visits / summary.routeViews : 0),
    }));

    // Top actions
    const actionRows = topActions.slice(0, 8).map((a) => ({
      target: a.target,
      label: resolveSurfaceLabel(a.target),
      meta: `${a.count} · ${formatPct(a.share)}`,
      pct: a.share,
    }));

    const cols = h("div", { class: "ut-grid-2" },
      h("div", { class: "ut-subcard" },
        h("h4", { class: "ut-subhead" }, t("telemetry.section.top_routes")),
        renderBarList(routeRows, { emptyText: t("telemetry.empty.routes") })),
      h("div", { class: "ut-subcard" },
        h("h4", { class: "ut-subhead" }, t("telemetry.section.top_actions")),
        renderBarList(actionRows, { emptyText: t("telemetry.empty.actions") })));

    // Top transitions
    const transEl = h("div", { class: "ut-subcard" },
      h("h4", { class: "ut-subhead" }, t("telemetry.section.transitions")),
      topTransitions.length
        ? h("div", { class: "ut-transitions" }, ...topTransitions.slice(0, 8).map((tr) => h("div", { class: "ut-trans-row" },
          h("span", { class: "ut-trans-path" },
            ...tr.steps.flatMap((step, idx) => (idx > 0
              ? [h("span", { class: "ut-trans-arrow", "aria-hidden": "true" }, "→"),
                h("span", { class: "ut-trans-node", title: step }, resolveSurfaceLabel(step))]
              : [h("span", { class: "ut-trans-node", title: step }, resolveSurfaceLabel(step))]))),
          h("span", { class: "ut-trans-count mono" }, `×${tr.count}`))))
        : h("p", { class: "muted small ut-empty" }, t("telemetry.empty.transitions")));

    // Low-frequency / zero-hit candidates (collapsible chips)
    const lowDetails = h("details", {
      class: "ut-lowfreq",
      open: lowFreqOpen || undefined,
      ontoggle: () => { lowFreqOpen = lowDetails.open; },
    },
      h("summary", { class: "ut-lowfreq-summary" },
        h("span", null, t("telemetry.section.low_freq")),
        h("span", { class: "ut-lowfreq-badge mono" }, String(lowFreqCandidates.length))),
      lowFreqCandidates.length
        ? h("div", { class: "ut-chip-list" }, ...lowFreqCandidates.map((c) => h("span", {
          class: `ut-chip${c.count === 0 ? " is-zero" : ""}`,
          title: c.target,
        },
          h("span", null, resolveSurfaceLabel(c.target)),
          h("span", { class: "ut-chip-cnt mono" }, String(c.count)))))
        : h("p", { class: "muted small ut-empty" }, t("telemetry.empty.low_freq")));

    // Action bar: Copy Markdown, Export JSONL, Refresh, Clear
    const actionBar = h("div", { class: "ut-actions" },
      h("button", {
        class: "btn sm primary",
        type: "button",
        "data-telemetry-copy-md": "",
        onclick: async () => {
          if (isTelemetryEnabled()) flushCurrentRouteDwell({ finalize: false });
          const latestReport = analyzeTelemetry(getTelemetryEvents());
          const md = formatTelemetryMarkdown(latestReport, {
            lang: getLang(),
            resolveLabel: resolveSurfaceLabel,
          });
          const ok = await copyText(md);
          notify(t(ok ? "telemetry.toast.copied_md" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
        },
      }, icon("copy", "sm"), t("telemetry.action.copy_md")),
      h("button", {
        class: "btn sm",
        type: "button",
        "data-telemetry-export-jsonl": "",
        disabled: events.length === 0,
        onclick: () => {
          if (isTelemetryEnabled()) flushCurrentRouteDwell({ finalize: false });
          const jsonl = formatTelemetryJsonl(getTelemetryEvents());
          if (!jsonl) {
            notify(t("telemetry.toast.empty_export"), "err");
            return;
          }
          download(`ark-usage-trajectory-${dateStamp()}.jsonl`, jsonl, "application/x-ndjson;charset=utf-8");
          notify(t("telemetry.toast.exported_jsonl"), "ok");
        },
      }, icon("download", "sm"), t("telemetry.action.export_jsonl")),
      h("button", {
        class: "btn sm ghost",
        type: "button",
        "data-telemetry-refresh": "",
        onclick: () => {
          renderPanel();
          notify(t("telemetry.toast.refreshed"), "ok");
        },
      }, icon("refresh", "sm"), t("telemetry.action.refresh")),
      h("button", {
        class: "btn sm ghost ut-clear-btn",
        type: "button",
        "data-telemetry-clear": "",
        disabled: events.length === 0,
        onclick: async () => {
          const ok = await confirmDialog(t("telemetry.clear_confirm_body", { n: events.length }), {
            title: t("telemetry.clear_confirm_title"),
            confirmLabel: t("telemetry.action.clear"),
            danger: true,
          });
          if (!ok) return;
          clearTelemetryEvents();
          notify(t("telemetry.toast.cleared"), "ok");
          renderPanel();
        },
      }, icon("trash", "sm"), t("telemetry.action.clear")));

    panelHost.appendChild(h("div", { class: "ut-panel", "data-telemetry-panel": "" },
      h("div", { class: "ut-panel-head" },
        h("div", { class: "ut-panel-title" },
          icon("activity", "sm"),
          h("span", null, t("telemetry.panel_title"))),
        h("span", { class: `ut-status-pill${enabled ? " is-on" : ""}` },
          t(enabled ? "telemetry.status.recording" : "telemetry.status.paused"))),
      kpiGrid,
      cols,
      transEl,
      lowDetails,
      actionBar));
  }

  root.append(toggleRow, panelHost);
  renderPanel();

  // Keep panel toggle & badge synchronized when state changes elsewhere (e.g. clear/toggle)
  const onChanged = (event) => {
    if (!root.isConnected) {
      window.removeEventListener(TELEMETRY_CHANGED, onChanged);
      return;
    }
    const reason = event?.detail?.reason;
    if (reason === "toggle" || reason === "clear") {
      renderPanel();
    }
  };
  window.addEventListener(TELEMETRY_CHANGED, onChanged);

  return root;
}

/**
 * Opens the local Usage Trajectory analytics & export panel in a modal dialog.
 * Used as a safe fallback in Simple Mode where Settings › Experimental is hidden.
 */
export function openUsageTelemetryModal(ctx = null) {
  return openModal({
    title: t("telemetry.panel_title"),
    wide: true,
    body: usageTelemetryBlock(ctx),
    actions: [
      { spacer: true },
      { label: t("action.close"), ghost: true },
    ],
  });
}
