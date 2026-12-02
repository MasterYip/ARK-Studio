// Home & MyBoard live runtime command widgets (T-0237 / T-0239 / T-0240 / D-0099).
// Renders pluggable, multi-variant widgets backed by HOME_WIDGET_REGISTRY:
//   - Action / Health widget: action-strip | health-grid
//   - Agent Activity widget:  list | token-curve | timeline
//   - GPU Queue widget:       queue-list | gpu-curve | gpu-slots
// Designed so every widget can be swapped in place today and re-arranged into
// custom dashboards later.
import { h, clear, relativeTime } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import {
  HOME_WIDGET_REGISTRY,
  buildCurvePath,
  fmtTokens,
  healthMeta,
  loadWidgetVariants,
  normalizePulse,
  saveWidgetVariant,
  widgetDef,
} from "./home-widgets-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";

function svgEl(tag, attrs = {}, ...children) {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v != null) el.setAttribute(k, String(v));
  }
  for (const child of children.flat()) {
    if (child != null) el.appendChild(child);
  }
  return el;
}

function fmtCount(n) {
  return Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
}

function storageKey(ctx, projectId, compact) {
  const user = ctx?.S?.session?.user || "local";
  const scope = compact ? `myboard:${projectId || "all"}` : (projectId || ctx?.S?.project?.id || "default");
  return `ark.homeWidgets:${user}:${scope}`;
}

function rhythmKey(ctx, projectId) {
  const user = ctx?.S?.session?.user || "local";
  return `ark.homeRhythmOpen:${user}:${projectId || ctx?.S?.project?.id || "default"}`;
}

function variantSwitcher(widgetId, activeVariant, onChange) {
  const def = widgetDef(widgetId);
  if (!def || def.variants.length < 2) return null;
  return h("div", { class: "hw-variants", role: "group", "aria-label": t(def.labelKey) },
    def.variants.map((v) => h("button", {
      class: `hw-var-btn ${v.id === activeVariant ? "is-active" : ""}`.trim(),
      type: "button",
      "aria-pressed": String(v.id === activeVariant),
      dataset: { widget: widgetId, variant: v.id },
      onclick: (e) => { e.stopPropagation(); if (v.id !== activeVariant) onChange(v.id); },
    }, t(v.labelKey))));
}

function statusDotClass(state, stalled = false) {
  if (stalled) return "warn";
  switch (String(state || "").toLowerCase()) {
    case "running":
    case "working":
    case "active":
      return "ok";
    case "waiting":
    case "queued":
      return "warn";
    case "error":
    case "failed":
      return "bad";
    default:
      return "idle";
  }
}

function agentStateLabel(item) {
  if (item.stalled) return t("home.widget.state.stalled");
  switch (String(item.state || "").toLowerCase()) {
    case "running": return t("home.widget.state.running");
    case "waiting": return t("home.widget.state.waiting");
    case "error": return t("home.widget.state.error");
    case "done": return t("home.widget.state.done");
    default: return t("home.widget.state.idle");
  }
}

function gpuJobStateLabel(status) {
  switch (String(status || "").toLowerCase()) {
    case "running": return t("home.widget.state.running");
    case "starting": return t("home.widget.state.starting");
    case "queued":
    case "pending": return t("home.widget.state.queued");
    case "failed":
    case "error": return t("home.widget.state.failed");
    default: return status || t("home.widget.state.idle");
  }
}

function deviceKindLabel(kind) {
  switch (String(kind || "").toLowerCase()) {
    case "worker": return t("home.widget.device.kind.worker");
    case "gpu-server": return t("home.widget.device.kind.gpu");
    case "ark": return t("home.widget.device.kind.ark");
    case "phone": return t("home.widget.device.kind.phone");
    case "compute": return t("home.widget.device.kind.compute");
    default: return t("home.widget.device.kind.host");
  }
}

function deviceStateLabel(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return t("home.widget.device.state.online");
    case "stale": return t("home.widget.device.state.stale");
    case "offline": return t("home.widget.device.state.offline");
    default: return t("home.widget.device.state.unknown");
  }
}

function deviceStateTone(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return "ok";
    case "stale": return "warn";
    case "offline": return "bad";
    default: return "idle";
  }
}

function gpuLoadBarColor(pct) {
  const n = Number(pct) || 0;
  if (n >= 85) return "danger";
  if (n >= 55) return "warn";
  return "ok";
}

function fmtGpuMemGb(usedMb, totalMb) {
  if (!totalMb) return "";
  return `${(usedMb / 1024).toFixed(1)}/${(totalMb / 1024).toFixed(0)}G`;
}

// --------------------------------------------------------- Layer 1: Action
function renderActionWidget(pulse, variant, { ov, stats, compact, onOpenReview, onOpenMap, onSwitchVariant }) {
  const nb = pulse.needs_breakdown;
  const hm = healthMeta(pulse.health);
  const needsSummary = nb.total > 0
    ? (nb.unread !== nb.total
      ? t("home.widget.needs_unread_total", { u: fmtCount(nb.unread), t: fmtCount(nb.total) })
      : t("home.widget.needs_total", { n: fmtCount(nb.total) }))
    : t("home.widget.needs_clear");
  const head = h("div", { class: "hw-head hw-head-action" },
    h("div", { class: "hw-title-row" },
      h("span", { class: `hw-health-badge tone-${hm.tone}`, dataset: { health: hm.id } },
        h("span", { class: `hw-dot ${hm.tone}` }),
        t(hm.labelKey)),
      h("span", { class: "hw-sub muted" }, needsSummary)),
    !compact ? variantSwitcher("action", variant, onSwitchVariant) : null);

  if (!compact && variant === "health-grid" && ov?.kpis) {
    const k = ov.kpis || {};
    const tiles = [
      { key: "active", ic: "play", val: k.active?.now ?? 0, delta: k.active?.delta, tone: "", onclick: () => onOpenMap?.({ statuses: ["active"] }) },
      { key: "review", ic: "check", val: k.review?.now ?? (nb.approval + nb.acceptance), delta: k.review?.delta, tone: (nb.approval + nb.acceptance) ? "info" : "", onclick: () => onOpenReview?.("acceptance") },
      { key: "blocked", ic: "alert", val: k.blocked?.now ?? nb.blocked, delta: k.blocked?.delta, tone: (k.blocked?.now ?? nb.blocked) ? "warn" : "", onclick: () => onOpenMap?.({ statuses: ["blocked"] }) },
      { key: "overdue", ic: "clock", val: k.overdue?.now ?? nb.overdue, delta: k.overdue?.delta, tone: (k.overdue?.now ?? nb.overdue) ? "bad" : "", onclick: () => onOpenMap?.({ timeMode: "overdue" }) },
      { key: "open", ic: "tasks", val: k.open?.now ?? 0, tone: "", onclick: () => onOpenMap?.({ statuses: ["inbox", "open", "active", "review", "blocked"] }) },
      { key: "nodes", ic: "node", val: stats?.total ?? 0, tone: "", onclick: () => onOpenMap?.(null) },
    ];
    return h("div", { class: "hw-card hw-action-card", dataset: { widget: "action", variant } },
      head,
      h("div", { class: "hw-health-grid" }, tiles.map((tile) => h("button", {
        class: `hw-mini-tile ${tile.tone}`.trim(),
        type: "button",
        dataset: { kpi: tile.key, count: String(tile.val) },
        onclick: tile.onclick,
      },
        h("span", { class: "hw-mini-k" }, icon(tile.ic, "sm"), t(`home.kpi.${tile.key}`)),
        h("span", { class: "hw-mini-v" }, fmtCount(tile.val),
          tile.delta != null && tile.delta !== 0
            ? h("small", { class: "hw-mini-d" }, `${tile.delta > 0 ? "+" : "−"}${Math.abs(tile.delta)}`)
            : null)))));
  }

  const pills = [
    { key: "approval", ic: "route", unread: nb.approval_unread, total: nb.approval, tone: nb.approval_unread ? "info" : "", onclick: () => onOpenReview?.("approval") },
    { key: "acceptance", ic: "check", unread: nb.acceptance_unread, total: nb.acceptance, tone: nb.acceptance_unread ? "info" : "", onclick: () => onOpenReview?.("acceptance") },
    { key: "decision", ic: "target", unread: nb.decision_unread, total: nb.decision, tone: nb.decision_unread ? "warn" : "", onclick: () => onOpenReview?.("decision") },
    { key: "replies", ic: "message", unread: nb.replies_unread, total: nb.replies_total, tone: nb.replies_unread ? "info" : "", onclick: () => onOpenReview?.("replies") },
    { key: "agent", ic: "cpu", unread: nb.agent_unread, total: nb.agent, tone: nb.agent_unread ? "warn" : "", onclick: () => onOpenReview?.("session") },
    { key: "assigned", ic: "user", unread: nb.assigned_unread, total: nb.assigned, tone: nb.assigned_unread ? "info" : "", onclick: () => onOpenReview?.("assigned") },
  ];
  const pillCountEl = (p) => {
    const u = Number(p.unread) || 0;
    const tot = Number(p.total) || 0;
    if (tot === 0 && u === 0) return h("b", { class: "hw-pill-num" }, "0");
    if (u === tot) return h("b", { class: "hw-pill-num" }, fmtCount(tot));
    return h("span", { class: "hw-pill-ratio", title: t("home.widget.unread_of_total", { u: fmtCount(u), t: fmtCount(tot) }) },
      h("b", { class: "hw-pill-num" }, fmtCount(u)),
      h("span", { class: "hw-pill-sep" }, "/"),
      h("span", { class: "hw-pill-tot" }, fmtCount(tot)));
  };
  return h("div", { class: "hw-card hw-action-card", dataset: { widget: "action", variant: "action-strip" } },
    head,
    h("div", { class: "hw-action-strip" }, pills.map((p) => {
      const hasAny = (Number(p.total) || 0) > 0 || (Number(p.unread) || 0) > 0;
      const hasUnread = (Number(p.unread) || 0) > 0;
      return h("button", {
        class: `hw-action-pill ${p.tone} ${hasUnread ? "has-unread has-count" : (hasAny ? "has-count" : "is-zero")}`.trim(),
        type: "button",
        dataset: { actionKind: p.key, unread: String(p.unread || 0), count: String(p.total || 0) },
        onclick: p.onclick,
      },
        icon(p.ic, "sm"),
        h("span", { class: "hw-pill-label" }, t(`home.widget.pill.${p.key}`)),
        pillCountEl(p));
    })));
}

// --------------------------------------------------------- Layer 2A: Agents
function renderAgentList(pulse, { compact, onOpenSession, onOpenUnit, onLaunchSession }) {
  const items = pulse.agents.items || [];
  if (!items.length) {
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, t("home.widget.agents_empty")),
      onLaunchSession ? h("button", {
        class: "btn sm ghost", type: "button",
        onclick: () => onLaunchSession(),
      }, icon("plus", "sm"), t("home.widget.launch_session")) : null);
  }
  const limit = compact ? 3 : 8;
  return h("div", { class: "hw-list" }, items.slice(0, limit).map((item) => {
    const dotCls = statusDotClass(item.state, item.stalled);
    const tokTotal = Number(item.tokens) || ((Number(item.tokens_in) || 0) + (Number(item.tokens_out) || 0));
    const metaParts = [];
    if (item.model) metaParts.push(item.model);
    else if (item.provider) metaParts.push(item.provider);
    if (item.subagents_running > 0) metaParts.push(t("home.widget.subagents_n", { n: item.subagents_running }));
    if (item.bg_tasks_running > 0) metaParts.push(t("home.widget.bg_tasks_n", { n: item.bg_tasks_running }));
    if (tokTotal > 0) metaParts.push(`${fmtTokens(tokTotal)} tok`);
    return h("div", {
      class: `hw-row hw-agent-row state-${dotCls}`,
      role: "button",
      tabindex: "0",
      dataset: { sessionId: item.id, state: item.state },
      onclick: () => onOpenSession?.(item.id),
      onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenSession?.(item.id); } },
    },
      h("span", { class: `hw-dot ${dotCls}`, title: agentStateLabel(item) }),
      h("div", { class: "hw-row-main" },
        h("div", { class: "hw-row-top" },
          h("span", { class: "hw-row-title", title: item.title || item.id }, item.title || item.id),
          item.remote_worker?.name ? h("span", { class: "hw-uid-chip", title: item.remote_worker.mirror_dir || "" }, item.remote_worker.name) : null,
          item.task_ref ? h("button", {
            class: "hw-uid-chip", type: "button",
            title: item.task_ref,
            onclick: (e) => { e.stopPropagation(); onOpenUnit?.(item.task_ref); },
          }, item.task_ref) : null),
        h("div", { class: "hw-row-meta muted" },
          h("span", { class: `hw-state-tag tone-${dotCls}` }, agentStateLabel(item)),
          metaParts.length ? h("span", null, ` · ${metaParts.join(" · ")}`) : null)),
      item.last_at ? h("span", { class: "hw-row-time muted" }, relativeTime(item.last_at)) : null);
  }));
}

function renderTokenCurve(pulse, { compact, onOpenSession }) {
  const buckets = pulse.token_series.buckets || [];
  const totals = buckets.map((b) => Number(b.total) || 0);
  const cached = buckets.map((b) => Number(b.cache_read) || 0);
  const sumTokens = totals.reduce((a, b) => a + b, 0);
  const sumEvents = buckets.reduce((a, b) => a + (Number(b.events) || 0), 0);
  const w = 260;
  const hgt = compact ? 64 : 78;
  const peak = Math.max(1, ...totals, ...cached);
  const totalPath = buildCurvePath(totals, { width: w, height: hgt, padX: 6, padY: 8, maxValue: peak });
  const cachePath = buildCurvePath(cached, { width: w, height: hgt, padX: 6, padY: 8, maxValue: peak });

  const svg = svgEl("svg", { class: "hw-svg-chart", viewBox: `0 0 ${w} ${hgt}`, preserveAspectRatio: "none", role: "img", "aria-label": t("home.widget.token_curve_aria") },
    svgEl("line", { class: "hw-grid-line", x1: 6, y1: hgt / 2, x2: w - 6, y2: hgt / 2 }),
    svgEl("line", { class: "hw-grid-line", x1: 6, y1: hgt - 8, x2: w - 6, y2: hgt - 8 }),
    totalPath.area ? svgEl("path", { class: "hw-curve-area primary", d: totalPath.area }) : null,
    cachePath.line ? svgEl("path", { class: "hw-curve-line secondary", d: cachePath.line }) : null,
    totalPath.line ? svgEl("path", { class: "hw-curve-line primary", d: totalPath.line }) : null,
    ...totalPath.points.filter((p) => p.value > 0).map((p) => svgEl("circle", { class: "hw-curve-dot primary", cx: p.x, cy: p.y, r: 2.2 })));

  const topSessions = (pulse.agents.items || []).slice(0, compact ? 2 : 3);
  return h("div", { class: "hw-chart-wrap" },
    h("div", { class: "hw-chart-stats" },
      h("span", { class: "hw-chart-stat" }, h("b", null, fmtTokens(sumTokens)), " ", t("home.widget.tokens_1h")),
      h("span", { class: "hw-chart-stat muted" }, t("home.widget.events_n", { n: fmtCount(sumEvents) })),
      h("span", { class: "hw-chart-stat muted" }, `${t("home.widget.peak")} ${fmtTokens(peak)}`)),
    svg,
    topSessions.length ? h("div", { class: "hw-chart-legend" }, topSessions.map((s) => h("button", {
      class: "hw-legend-chip", type: "button",
      onclick: () => onOpenSession?.(s.id),
    }, h("span", { class: `hw-dot ${statusDotClass(s.state, s.stalled)}` }), s.title || s.id))) : null);
}

function renderAgentTimeline(pulse, { compact, onOpenSession }) {
  const items = (pulse.agents.items || []).slice(0, compact ? 3 : 5);
  if (!items.length) return h("div", { class: "hw-empty muted" }, t("home.widget.agents_empty"));
  const maxTok = Math.max(1, ...items.map((i) => (Number(i.tokens_in) || 0) + (Number(i.tokens_out) || 0)));
  return h("div", { class: "hw-timeline" }, items.map((item) => {
    const dotCls = statusDotClass(item.state, item.stalled);
    const tok = (Number(item.tokens_in) || 0) + (Number(item.tokens_out) || 0);
    const widthPct = item.state === "running"
      ? Math.max(38, Math.round((tok / maxTok) * 100))
      : Math.max(16, Math.round((tok / maxTok) * 85));
    return h("button", {
      class: "hw-lane", type: "button",
      onclick: () => onOpenSession?.(item.id),
    },
      h("span", { class: "hw-lane-label", title: item.title || item.id },
        h("span", { class: `hw-dot ${dotCls}` }),
        h("span", { class: "hw-lane-name" }, item.title || item.id)),
      h("span", { class: "hw-lane-track" },
        h("span", { class: `hw-lane-bar tone-${dotCls} ${item.state === "running" ? "is-live" : ""}`.trim(), style: { width: `${Math.min(100, widthPct)}%` } })),
      h("span", { class: "hw-lane-val muted" }, tok > 0 ? fmtTokens(tok) : agentStateLabel(item)));
  }));
}

function renderAgentsWidget(pulse, variant, { compact, onOpenSession, onOpenUnit, onLaunchSession, onSwitchVariant }) {
  const ag = pulse.agents;
  const summary = ag.errored > 0
    ? t("home.widget.agents_sum_err", { r: ag.running, e: ag.errored })
    : t("home.widget.agents_sum", { r: ag.running, w: ag.waiting });
  const body = variant === "token-curve"
    ? renderTokenCurve(pulse, { compact, onOpenSession })
    : variant === "timeline"
      ? renderAgentTimeline(pulse, { compact, onOpenSession })
      : renderAgentList(pulse, { compact, onOpenSession, onOpenUnit, onLaunchSession });

  return h("div", { class: "hw-card hw-agents-card", dataset: { widget: "agents", variant } },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("spark", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.agents")),
        h("span", { class: `hw-count-pill ${ag.errored ? "bad" : ag.running ? "ok" : ""}`.trim() }, summary)),
      variantSwitcher("agents", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Layer 2B: GPU
function renderGpuQueueList(pulse, { compact, onOpenGpu, onOpenUnit }) {
  const gp = pulse.gpu;
  const items = gp.items || [];
  if (!items.length) {
    const msg = gp.configured ? t("home.widget.gpu_idle") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const limit = compact ? 3 : 8;
  return h("div", { class: "hw-list" }, items.slice(0, limit).map((job) => {
    const dotCls = statusDotClass(job.status);
    const primaryTitle = job.task_title || job.name || job.command_summary || job.id;
    const descParts = [];
    if (job.task_title && job.name && job.name.toLowerCase() !== job.task_title.toLowerCase()) {
      descParts.push(job.name);
    }
    if (job.command_summary && job.command_summary !== primaryTitle) {
      descParts.push(job.command_summary);
    }
    const placeParts = [];
    if (job.server_name) placeParts.push(job.server_name);
    else if (job.status === "queued" || job.status === "pending") placeParts.push(t("home.widget.gpu_waiting_slot"));
    if (job.gpu_indices?.length) placeParts.push(`GPU ${job.gpu_indices.join(",")}`);
    else if (job.gpus > 0) placeParts.push(`${job.gpus} GPU`);
    const metaText = [descParts[0], ...placeParts].filter(Boolean).join(" · ");
    return h("div", {
      class: `hw-row hw-gpu-row state-${dotCls}`,
      role: "button",
      tabindex: "0",
      dataset: { jobId: job.id, status: job.status },
      title: [primaryTitle, job.command_summary, placeParts.join(" · ")].filter(Boolean).join("\n"),
      onclick: () => onOpenGpu?.(),
      onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenGpu?.(); } },
    },
      h("span", { class: `hw-dot ${dotCls}`, title: gpuJobStateLabel(job.status) }),
      h("div", { class: "hw-row-main" },
        h("div", { class: "hw-row-top" },
          h("span", { class: "hw-row-title", title: primaryTitle }, primaryTitle),
          job.task_ref ? h("button", {
            class: "hw-uid-chip", type: "button",
            title: job.task_title ? `${job.task_ref} · ${job.task_title}` : job.task_ref,
            onclick: (e) => { e.stopPropagation(); onOpenUnit?.(job.task_ref); },
          }, job.task_ref) : null),
        h("div", { class: "hw-row-meta muted" },
          h("span", { class: `hw-state-tag tone-${dotCls}` }, gpuJobStateLabel(job.status)),
          metaText ? h("span", null, ` · ${metaText}`) : null)),
      job.updated_at ? h("span", { class: "hw-row-time muted" }, relativeTime(job.updated_at)) : null);
  }));
}

function renderGpuLoadBars(pulse, { compact, onOpenGpu }) {
  const gp = pulse.gpu;
  const occupied = [];
  for (const srv of (gp.servers || [])) {
    const oursSlots = (srv.slots || []).filter((s) => s.ours);
    if (oursSlots.length) occupied.push({ srv, slots: oursSlots });
  }
  if (!occupied.length) {
    const msg = gp.configured ? t("home.widget.gpu_no_occupied") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const flatSlots = occupied.flatMap((x) => x.slots);
  const avgUtil = Math.round(flatSlots.reduce((s, x) => s + (x.util_pct || 0), 0) / flatSlots.length);
  const avgOwnUtil = Math.round(flatSlots.reduce((s, x) => s + (x.own_util_pct || 0), 0) / flatSlots.length);
  const avgMem = Math.round(flatSlots.reduce((s, x) => s + (x.mem_pct || 0), 0) / flatSlots.length);
  const avgOwnMem = Math.round(flatSlots.reduce((s, x) => s + (x.own_mem_pct || 0), 0) / flatSlots.length);

  const meter = (label, totalPct, ownPct) => h("div", { class: "hw-gpu-bar-row" },
    h("span", { class: "hw-gpu-bar-lbl" }, label),
    h("div", { class: "hw-gpu-bar-track" },
      h("i", { class: `hw-gpu-bar-total tone-${gpuLoadBarColor(totalPct)}`, style: { width: `${Math.max(0, Math.min(100, totalPct))}%` } }),
      ownPct > 0 ? h("i", { class: "hw-gpu-bar-ours", style: { width: `${Math.max(0, Math.min(100, ownPct))}%` } }) : null));

  return h("div", {
    class: "hw-gpu-bars-wrap",
    role: "button",
    tabindex: "0",
    "aria-label": t("home.widget.gpu_curve_aria"),
    onclick: () => onOpenGpu?.(),
    onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenGpu?.(); } },
  },
    h("div", { class: "hw-gpu-legend-bar" },
      h("span", { class: "hw-chart-stat" },
        `${t("home.widget.gpu_util")} `, h("b", null, `${avgUtil}%`),
        avgOwnUtil > 0 ? h("span", { class: "hw-ours-val" }, ` (${t("home.widget.gpu_ours")} ${avgOwnUtil}%)`) : null),
      h("span", { class: "hw-chart-stat muted" },
        `${t("home.widget.gpu_mem")} ${avgMem}%`,
        avgOwnMem > 0 ? h("span", { class: "hw-ours-val" }, ` (${avgOwnMem}%)`) : null),
      h("span", { class: "hw-gpu-swatches" },
        h("span", { class: "hw-swatch-item" }, h("i", { class: "hw-swatch total" }), t("home.widget.gpu_total")),
        h("span", { class: "hw-swatch-item" }, h("i", { class: "hw-swatch ours" }), t("home.widget.gpu_ours")))),
    h("div", { class: "hw-gpu-bar-servers" }, occupied.slice(0, compact ? 2 : 6).map(({ srv, slots }) => h("div", { class: "hw-gpu-bar-srv is-ours" },
      h("div", { class: "hw-slot-srv-head" },
        h("span", { class: "hw-slot-srv-name" },
          srv.name || srv.id,
          h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length }))),
        h("span", { class: "muted" }, t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length }))),
      h("div", { class: `hw-gpu-chip-grid ${slots.length === 1 ? "is-single" : ""}`.trim() }, slots.map((slot) => {
        const memTxt = fmtGpuMemGb(slot.mem_used_mb, slot.mem_total_mb) || `${slot.mem_pct}%`;
        const taskLabel = slot.tasks?.[0] || "";
        const tip = [
          `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""}`,
          `UTIL ${slot.util_pct}%${slot.own_util_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%)` : ""}`,
          `MEM ${slot.mem_pct}% (${memTxt})${slot.own_mem_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_mem_pct}%)` : ""}`,
          taskLabel ? `${t("home.widget.gpu_ours")}: ${slot.tasks.join(", ")}` : "",
        ].filter(Boolean).join(" · ");
        return h("div", { class: "hw-gpu-mini-card is-ours", title: tip },
          h("div", { class: "hw-gpu-mini-head" },
            h("b", null, `G${slot.index}`),
            h("span", { class: "muted" }, `${slot.util_pct}% · ${memTxt}`)),
          meter(slot.util_estimated ? "U~" : "U", slot.util_pct, slot.own_util_pct),
          meter("M", slot.mem_pct, slot.own_mem_pct),
          taskLabel ? h("div", { class: "hw-gpu-mini-task", title: taskLabel }, taskLabel) : null);
      }))))));
}

function renderGpuSlots(pulse, { compact, onOpenGpu }) {
  const gp = pulse.gpu;
  const occupied = [];
  for (const srv of (gp.servers || [])) {
    const oursSlots = (srv.slots || []).filter((s) => s.ours);
    if (oursSlots.length) occupied.push({ srv, slots: oursSlots });
  }
  if (!occupied.length) {
    const msg = gp.configured ? t("home.widget.gpu_no_occupied") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  return h("div", { class: "hw-slot-servers" }, occupied.slice(0, compact ? 2 : 6).map(({ srv, slots }) => h("button", {
    class: "hw-slot-server is-ours",
    type: "button",
    onclick: () => onOpenGpu?.(),
  },
    h("div", { class: "hw-slot-srv-head" },
      h("span", { class: "hw-slot-srv-name" },
        srv.name || srv.id,
        h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length }))),
      h("span", { class: "muted" }, t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length }))),
    h("div", { class: "hw-slot-grid" }, slots.map((slot) => {
      const taskLabel = slot.tasks?.[0] || "";
      const ownInfo = slot.own_util_pct > 0 || slot.own_mem_pct > 0
        ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%/${slot.own_mem_pct}%)`
        : "";
      return h("span", {
        class: "hw-slot-tile ours",
        title: `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""} · ${slot.util_pct}% util · ${slot.mem_pct}% mem${ownInfo}${taskLabel ? ` · ${slot.tasks.join(", ")}` : ""}`, // i18n-ignore: technical GPU telemetry tooltip
      },
        `G${slot.index}`,
        h("small", { class: "hw-slot-pct" }, `${slot.util_pct}%`),
        taskLabel ? h("small", { class: "hw-slot-task" }, taskLabel) : null);
    })))));
}

function renderGpuWidget(pulse, variant, { compact, onOpenGpu, onOpenUnit, onSwitchVariant }) {
  const gp = pulse.gpu;
  const badgeText = gp.ours_gpus > 0
    ? t("home.widget.gpu_sum_ours", { r: gp.running, q: gp.queued, n: gp.ours_gpus })
    : t("home.widget.gpu_sum", { r: gp.running, q: gp.queued });
  const body = variant === "gpu-curve"
    ? renderGpuLoadBars(pulse, { compact, onOpenGpu })
    : variant === "gpu-slots"
      ? renderGpuSlots(pulse, { compact, onOpenGpu })
      : renderGpuQueueList(pulse, { compact, onOpenGpu, onOpenUnit });

  return h("div", { class: "hw-card hw-gpu-card", dataset: { widget: "gpu", variant } },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("cpu", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.gpu")),
        h("span", { class: `hw-count-pill ${gp.failed ? "bad" : gp.running ? "ok" : ""}`.trim() }, badgeText)),
      variantSwitcher("gpu", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Layer 2C: Devices
function renderDevicesWidget(pulse, variant, { compact, onOpenDevices, onSwitchVariant }) {
  const dev = pulse.devices || { online: 0, stale: 0, offline: 0, unknown: 0, workers: 0, total: 0, items: [] };
  const items = dev.items || [];
  const badgeText = dev.workers > 0
    ? t("home.widget.devices_sum_workers", { on: dev.online, tot: dev.total, w: dev.workers })
    : t("home.widget.devices_sum", { on: dev.online, tot: dev.total });

  let body;
  if (!items.length) {
    body = h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, t("home.widget.devices_empty")),
      onOpenDevices ? h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenDevices() }, t("home.widget.open_devices")) : null);
  } else if (variant === "device-grid") {
    const tiles = [
      { key: "online", tone: dev.online ? "ok" : "", val: dev.online },
      { key: "workers", tone: dev.workers ? "info" : "", val: dev.workers },
      { key: "stale", tone: dev.stale ? "warn" : "", val: dev.stale },
      { key: "offline", tone: dev.offline ? "bad" : "", val: dev.offline },
    ];
    body = h("div", { class: "hw-dev-grid-wrap", role: "button", tabindex: "0", onclick: () => onOpenDevices?.() },
      h("div", { class: "hw-dev-stats" }, tiles.map((tl) => h("div", { class: `hw-dev-stat ${tl.tone}`.trim() },
        h("span", { class: "muted" }, t(`home.widget.device.stat.${tl.key}`)),
        h("b", null, fmtCount(tl.val))))),
      h("div", { class: "hw-dev-chips" }, items.slice(0, compact ? 6 : 12).map((d) => {
        const tone = deviceStateTone(d.state);
        return h("span", {
          class: `hw-dev-chip tone-${tone}`,
          title: [d.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), d.reason].filter(Boolean).join(" · "),
        },
          h("span", { class: `hw-dot ${tone}` }),
          h("span", { class: "hw-dev-chip-name" }, d.label));
      })));
  } else {
    const limit = compact ? 4 : 12;
    body = h("div", { class: "hw-list" }, items.slice(0, limit).map((d) => {
      const tone = deviceStateTone(d.state);
      const metrics = [];
      if (d.running_jobs > 0) metrics.push(t("home.widget.device.jobs_n", { n: d.running_jobs }));
      if (d.load1 != null) metrics.push(`${t("home.widget.device.load")} ${d.load1}`);
      if (d.disk_pct != null) metrics.push(`${t("home.widget.device.disk")} ${Math.round(d.disk_pct)}%`);
      if (d.cpu_pct != null) metrics.push(`CPU ${Math.round(d.cpu_pct)}%`);
      if (d.ram_pct != null) metrics.push(`RAM ${Math.round(d.ram_pct)}%`);
      if (!metrics.length && d.owner) metrics.push(d.owner);
      if (!metrics.length && d.platform) metrics.push(d.platform);
      if (!metrics.length && d.reason) metrics.push(d.reason);
      return h("div", {
        class: `hw-row hw-dev-row state-${tone}`,
        role: "button",
        tabindex: "0",
        dataset: { deviceId: d.id, state: d.state, kind: d.kind },
        title: [d.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), d.owner, d.reason].filter(Boolean).join(" · "),
        onclick: () => onOpenDevices?.(),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenDevices?.(); } },
      },
        h("span", { class: `hw-dot ${tone}`, title: deviceStateLabel(d.state) }),
        h("div", { class: "hw-row-main" },
          h("div", { class: "hw-row-top" },
            h("span", { class: "hw-row-title", title: d.label }, d.label),
            h("span", { class: `hw-uid-chip hw-dev-kind kind-${d.kind}` }, deviceKindLabel(d.kind))),
          h("div", { class: "hw-row-meta muted" },
            h("span", { class: `hw-state-tag tone-${tone}` }, deviceStateLabel(d.state)),
            metrics.length ? h("span", null, ` · ${metrics.join(" · ")}`) : null)),
        d.last_seen_at ? h("span", { class: "hw-row-time muted" }, relativeTime(d.last_seen_at)) : null);
    }));
  }

  return h("div", { class: "hw-card hw-devices-card", dataset: { widget: "devices", variant } },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("globe", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.devices")),
        h("span", { class: `hw-count-pill ${dev.offline ? "bad" : dev.online ? "ok" : ""}`.trim() }, badgeText)),
      variantSwitcher("devices", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Main Container
export function runtimeCommandPanel(ctx, {
  pulse: rawPulse,
  ov = null,
  projectId = "",
  compact = false,
  layout = "stacked",
  trendEl = null,
  onOpenSession = null,
  onOpenUnit = null,
  onOpenGpu = null,
  onOpenDevices = null,
  onOpenReview = null,
  onOpenMap = null,
  onLaunchSession = null,
} = {}) {
  const pulse = normalizePulse(rawPulse, {
    review: ov?.kpis?.review?.now,
    blocked: ov?.kpis?.blocked?.now,
    overdue: ov?.kpis?.overdue?.now,
  });
  const key = storageKey(ctx, projectId, compact);
  const storage = typeof localStorage !== "undefined" ? localStorage : null;
  let variants = loadWidgetVariants(storage, key);
  const rKey = rhythmKey(ctx, projectId);
  let rhythmOpen = true;
  try {
    const saved = storage?.getItem?.(rKey);
    if (saved === "0") rhythmOpen = false;
  } catch { /* noop */ }

  const showSummary = layout === "stacked" || layout === "summary";
  const showMonitors = layout === "stacked" || layout === "monitors";
  const showDevices = !compact && showMonitors;

  const root = h("section", {
    class: `ov-cmd ${compact ? "is-compact" : ""} ${layout === "summary" ? "is-summary" : ""} ${layout === "monitors" ? "is-monitors" : ""}`.trim(),
    "aria-label": layout === "monitors" ? t("home.widget.agents") : t("home.pulse"),
    dataset: { health: pulse.health, layout },
  });

  const switchVariant = (widgetId, nextVariant) => {
    variants = saveWidgetVariant(storage, key, widgetId, nextVariant);
    render();
  };

  const render = () => {
    clear(root);
    const stats = ctx?.S?.stats || {};
    if (showSummary) {
      root.appendChild(renderActionWidget(pulse, variants.action, {
        ov, stats, compact, onOpenReview, onOpenMap,
        onSwitchVariant: (v) => switchVariant("action", v),
      }));
    }
    if (showMonitors) {
      root.appendChild(h("div", { class: `hw-runtime-grid ${showDevices ? "has-devices" : ""}`.trim() },
        renderAgentsWidget(pulse, variants.agents, {
          compact, onOpenSession, onOpenUnit, onLaunchSession,
          onSwitchVariant: (v) => switchVariant("agents", v),
        }),
        renderGpuWidget(pulse, variants.gpu, {
          compact, onOpenGpu, onOpenUnit,
          onSwitchVariant: (v) => switchVariant("gpu", v),
        }),
        showDevices ? renderDevicesWidget(pulse, variants.devices, {
          compact, onOpenDevices,
          onSwitchVariant: (v) => switchVariant("devices", v),
        }) : null));
    }

    if (showSummary && !compact && ov) {
      const days = ov.days || [];
      const created14 = days.reduce((s, d) => s + (Number(d.created) || 0), 0);
      const done14 = days.reduce((s, d) => s + (Number(d.completed) || 0), 0);
      const activeNow = ov.kpis?.active?.now ?? 0;
      const openNow = ov.kpis?.open?.now ?? 0;
      const footer = h("div", { class: `hw-rhythm ${rhythmOpen ? "is-open" : ""}`.trim() },
        h("div", { class: "hw-rhythm-bar" },
          h("div", { class: "hw-rhythm-metrics muted" },
            h("button", { class: "hw-rhythm-link", type: "button", onclick: () => onOpenMap?.({ statuses: ["active"] }) },
              `${t("home.kpi.active")} `, h("b", null, fmtCount(activeNow))),
            h("span", { class: "dot-sep" }, "·"),
            h("button", { class: "hw-rhythm-link", type: "button", onclick: () => onOpenMap?.({ statuses: ["inbox", "open", "active", "review", "blocked"] }) },
              `${t("home.kpi.open")} `, h("b", null, fmtCount(openNow))),
            h("span", { class: "dot-sep" }, "·"),
            h("span", null, t("home.rhythm.delta_14", { c: fmtCount(created14), d: fmtCount(done14) }))),
          trendEl ? h("button", {
            class: "link hw-rhythm-toggle", type: "button", "aria-expanded": String(rhythmOpen),
            onclick: () => {
              rhythmOpen = !rhythmOpen;
              try { storage?.setItem?.(rKey, rhythmOpen ? "1" : "0"); } catch { /* noop */ }
              render();
            },
          }, rhythmOpen ? t("home.rhythm.hide") : t("home.rhythm.show")) : null));
      if (rhythmOpen && trendEl) footer.appendChild(h("div", { class: "hw-rhythm-body" }, trendEl));
      root.appendChild(footer);
    }
  };

  render();
  return root;
}

export { HOME_WIDGET_REGISTRY };
