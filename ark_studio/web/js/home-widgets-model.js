// Pure, dependency-free widget registry and chart geometry helpers for Home
// and Global MyBoard live runtime panels (T-0237 / T-0239 / T-0240 / D-0099).

export const HOME_WIDGET_REGISTRY = [
  {
    id: "action",
    category: "needs",
    labelKey: "home.widget.action",
    defaultVariant: "action-strip",
    variants: [
      { id: "action-strip", labelKey: "home.widget.variant.action_strip" },
      { id: "health-grid", labelKey: "home.widget.variant.health_grid" },
    ],
  },
  {
    id: "agents",
    category: "runtime",
    labelKey: "home.widget.agents",
    defaultVariant: "list",
    variants: [
      { id: "list", labelKey: "home.widget.variant.agent_list" },
      { id: "token-curve", labelKey: "home.widget.variant.token_curve" },
      { id: "timeline", labelKey: "home.widget.variant.agent_timeline" },
    ],
  },
  {
    id: "gpu",
    category: "runtime",
    labelKey: "home.widget.gpu",
    defaultVariant: "queue-list",
    variants: [
      { id: "queue-list", labelKey: "home.widget.variant.gpu_list" },
      { id: "gpu-curve", labelKey: "home.widget.variant.gpu_curve" },
      { id: "gpu-slots", labelKey: "home.widget.variant.gpu_slots" },
    ],
  },
  {
    id: "devices",
    category: "runtime",
    labelKey: "home.widget.devices",
    defaultVariant: "device-list",
    variants: [
      { id: "device-list", labelKey: "home.widget.variant.device_list" },
      { id: "device-grid", labelKey: "home.widget.variant.device_grid" },
    ],
  },
];

const BY_ID = new Map(HOME_WIDGET_REGISTRY.map((w) => [w.id, w]));

export function widgetDef(id) {
  return BY_ID.get(id) || null;
}

export function normalizeVariant(widgetId, variant) {
  const def = BY_ID.get(widgetId);
  if (!def) return "";
  if (def.variants.some((v) => v.id === variant)) return variant;
  return def.defaultVariant;
}

export function loadWidgetVariants(storage, key) {
  let raw = {};
  try {
    raw = JSON.parse(storage?.getItem?.(key) || "{}") || {};
  } catch {
    raw = {};
  }
  const out = {};
  for (const w of HOME_WIDGET_REGISTRY) {
    out[w.id] = normalizeVariant(w.id, raw[w.id]);
  }
  return out;
}

export function saveWidgetVariant(storage, key, widgetId, variant) {
  const current = loadWidgetVariants(storage, key);
  const next = normalizeVariant(widgetId, variant);
  if (!next) return current;
  current[widgetId] = next;
  try {
    storage?.setItem?.(key, JSON.stringify(current));
  } catch { /* storage unavailable */ }
  return current;
}

export function healthMeta(health = "idle") {
  switch (String(health || "idle").toLowerCase()) {
    case "alert":
      return { id: "alert", tone: "bad", labelKey: "pulse.health.alert", icon: "alert" };
    case "attention":
      return { id: "attention", tone: "warn", labelKey: "pulse.health.attention", icon: "clock" };
    case "healthy":
      return { id: "healthy", tone: "ok", labelKey: "pulse.health.healthy", icon: "check" };
    default:
      return { id: "idle", tone: "idle", labelKey: "pulse.health.idle", icon: "spark" };
  }
}

export function normalizePulse(pulse, fallback = {}) {
  const p = pulse && typeof pulse === "object" ? pulse : {};
  const nb = p.needs_breakdown || {};
  const ag = p.agents || {};
  const gp = p.gpu || {};
  const rawAgentItems = Array.isArray(ag.items) ? ag.items : [];
  const agentItems = rawAgentItems.map((it) => {
    const tokensTotal = Number(it.tokens) || ((Number(it.tokens_in) || 0) + (Number(it.tokens_out) || 0));
    const tokensIn = Number(it.tokens_in) || (tokensTotal > 0 ? Math.round(tokensTotal * 0.75) : 0);
    const tokensOut = Number(it.tokens_out) || Math.max(0, tokensTotal - tokensIn);
    return {
      ...it,
      state: it.state || it.status || "idle",
      provider: it.provider || it.platform || it.agent || "",
      last_at: it.last_at || it.last_activity_at || it.created_at || "",
      subagents_running: Number(it.subagents_running ?? it.subagents) || 0,
      bg_tasks_running: Number(it.bg_tasks_running ?? it.bg_tasks) || 0,
      tokens_in: tokensIn,
      tokens_out: tokensOut,
      tokens: tokensTotal,
    };
  });
  const rawGpuServers = Array.isArray(gp.servers) ? gp.servers : [];
  const gpuServers = rawGpuServers.map((srv) => {
    const rawSlots = Array.isArray(srv.slots) ? srv.slots : (Array.isArray(srv.gpus) ? srv.gpus : []);
    const slots = rawSlots.map((slot, idx) => {
      const util = Number(slot.util_pct ?? slot.utilization_pct ?? slot.utilization) || 0;
      const ownUtil = Number(slot.own_util_pct) || 0;
      const mem = Number(slot.mem_pct ?? slot.occupancy_pct) || 0;
      const ownMem = Number(slot.own_mem_pct) || 0;
      const ours = Boolean(slot.ours || slot.state === "ours");
      const free = slot.free != null ? Boolean(slot.free) : (!ours && (slot.state ? slot.state === "free" : (util < 15 && mem < 20)));
      return {
        ...slot,
        index: slot.index ?? idx,
        util_pct: Math.max(util, ownUtil),
        own_util_pct: ownUtil,
        util_estimated: Boolean(slot.util_estimated),
        mem_pct: Math.max(mem, ownMem),
        own_mem_pct: ownMem,
        mem_used_mb: Number(slot.mem_used_mb ?? slot.memory_used_mb) || 0,
        mem_total_mb: Number(slot.mem_total_mb ?? slot.memory_total_mb) || 0,
        own_mem_mb: Number(slot.own_mem_mb) || 0,
        ours,
        free,
        tasks: Array.isArray(slot.tasks) ? slot.tasks.filter(Boolean) : [],
      };
    });
    const total = srv.total_gpus != null ? Number(srv.total_gpus) : slots.length;
    const freeN = srv.free_gpus != null ? Number(srv.free_gpus) : slots.filter((s) => s.free).length;
    const oursN = srv.ours_gpus != null ? Number(srv.ours_gpus) : slots.filter((s) => s.ours).length;
    return {
      ...srv,
      name: srv.name || srv.server || srv.id || "GPU",
      occupied_by_us: Boolean(srv.occupied_by_us || oursN > 0),
      ours_gpus: oursN,
      free_gpus: freeN,
      total_gpus: total,
      avg_util_pct: Number(srv.avg_util_pct) || 0,
      own_util_pct: Number(srv.own_util_pct) || 0,
      avg_mem_pct: Number(srv.avg_mem_pct) || 0,
      own_mem_pct: Number(srv.own_mem_pct) || 0,
      slots,
    };
  });
  const rawGpuItems = Array.isArray(gp.items) ? gp.items : [];
  const gpuItems = rawGpuItems.map((job) => ({
    ...job,
    name: job.name || job.job || "",
    task_ref: job.task_ref || job.task || "",
    task_title: job.task_title || "",
    command_summary: job.command_summary || "",
    server_name: job.server_name || job.server || "",
    gpus: Number(job.gpus ?? job.gpu_count) || (Array.isArray(job.gpu_indices) ? job.gpu_indices.length : 0),
    gpu_indices: Array.isArray(job.gpu_indices) ? job.gpu_indices : [],
    updated_at: job.updated_at || job.started_at || job.created_at || "",
  }));
  const dev = p.devices || {};
  const rawDevItems = Array.isArray(dev.items) ? dev.items : [];
  const devItems = rawDevItems.map((d) => ({
    ...d,
    id: d.id || "",
    label: d.label || d.name || d.id || "Device", // i18n-ignore: model fallback identifier
    kind: d.kind || "host",
    state: d.state || "unknown",
    owner: typeof d.owner === "string" ? d.owner : (d.owner?.display_name || d.owner?.username || ""),
    reason: d.reason || "",
    running_jobs: Number(d.running_jobs) || 0,
    cpu_pct: d.cpu_pct != null ? Number(d.cpu_pct) : null,
    ram_pct: d.ram_pct != null ? Number(d.ram_pct) : null,
    disk_pct: d.disk_pct != null ? Number(d.disk_pct) : null,
    load1: d.load1 != null ? Number(d.load1) : null,
    platform: d.platform || d.os || "",
    last_seen_at: d.last_seen_at || "",
  }));
  return {
    health: p.health || "idle",
    health_reason: p.health_reason || "idle",
    generated_at: p.generated_at || "",
    needs_breakdown: {
      approval: Number(nb.approval) || 0,
      approval_unread: Number(nb.approval_unread ?? nb.approval) || 0,
      acceptance: Number(nb.acceptance ?? fallback.review) || 0,
      acceptance_unread: Number(nb.acceptance_unread ?? nb.acceptance ?? fallback.review) || 0,
      decision: Number(nb.decision ?? fallback.decision) || 0,
      decision_unread: Number(nb.decision_unread ?? nb.decision ?? fallback.decision) || 0,
      replies: Number(nb.replies ?? fallback.replies) || 0,
      replies_unread: Number(nb.replies_unread ?? nb.replies ?? fallback.replies) || 0,
      replies_total: Number(nb.replies_total ?? nb.replies ?? fallback.replies) || 0,
      agent: Number(nb.agent ?? 0) || 0,
      agent_unread: Number(nb.agent_unread ?? nb.agent ?? 0) || 0,
      assigned: Number(nb.assigned) || 0,
      assigned_unread: Number(nb.assigned_unread ?? nb.assigned) || 0,
      blocked: Number(nb.blocked ?? fallback.blocked) || 0,
      overdue: Number(nb.overdue ?? fallback.overdue) || 0,
      unread: Number(nb.unread ?? nb.total) || 0,
      total: Number(nb.total) || 0,
    },
    agents: {
      running: Number(ag.running) || 0,
      waiting: Number(ag.waiting) || 0,
      errored: Number(ag.errored) || 0,
      stalled: Number(ag.stalled) || 0,
      total: Number(ag.total) || agentItems.length,
      items: agentItems,
    },
    token_series: {
      window_min: Number(p.token_series?.window_min) || 60,
      bucket_min: Number(p.token_series?.bucket_min) || 5,
      buckets: Array.isArray(p.token_series?.buckets) ? p.token_series.buckets : [],
    },
    gpu: {
      configured: Boolean(gp.configured),
      enabled: Boolean(gp.enabled),
      queue_enabled: Boolean(gp.queue_enabled),
      scoped_servers: Number(gp.scoped_servers) || gpuServers.length,
      occupied_servers: Number(gp.occupied_servers) || gpuServers.filter((s) => s.occupied_by_us).length,
      ours_gpus: Number(gp.ours_gpus) || gpuServers.reduce((s, x) => s + (x.ours_gpus || 0), 0),
      running: Number(gp.running) || 0,
      queued: Number(gp.queued) || 0,
      failed: Number(gp.failed) || 0,
      free_gpus: gp.free_gpus ?? null,
      total_gpus: gp.total_gpus ?? null,
      avg_util_pct: Number(gp.avg_util_pct) || 0,
      own_util_pct: Number(gp.own_util_pct) || 0,
      avg_mem_pct: Number(gp.avg_mem_pct) || 0,
      own_mem_pct: Number(gp.own_mem_pct) || 0,
      probed_at: gp.probed_at || null,
      servers: gpuServers,
      items: gpuItems,
    },
    gpu_series: {
      window_min: Number(p.gpu_series?.window_min) || 60,
      buckets: Array.isArray(p.gpu_series?.buckets) ? p.gpu_series.buckets : [],
    },
    devices: {
      online: Number(dev.online) || 0,
      stale: Number(dev.stale) || 0,
      offline: Number(dev.offline) || 0,
      unknown: Number(dev.unknown) || 0,
      workers: Number(dev.workers) || 0,
      total: Number(dev.total) || devItems.length,
      items: devItems,
    },
  };
}

/**
 * Generates smooth SVG polyline & area paths for time-series monitoring curves.
 * Handles 0, 1, or N numeric samples gracefully without NaN coordinates.
 */
export function buildCurvePath(values = [], { width = 240, height = 74, padX = 6, padY = 8, maxValue = null } = {}) {
  const nums = (Array.isArray(values) ? values : []).map((v) => Math.max(0, Number(v) || 0));
  const innerW = Math.max(1, width - padX * 2);
  const innerH = Math.max(1, height - padY * 2);
  const bottom = height - padY;
  if (!nums.length) return { line: "", area: "", points: [], max: 0 };
  const peak = Math.max(1, maxValue != null ? Number(maxValue) || 1 : Math.max(...nums, 1));
  const step = nums.length > 1 ? innerW / (nums.length - 1) : 0;
  const points = nums.map((v, i) => ({
    x: Number((nums.length === 1 ? width / 2 : padX + i * step).toFixed(1)),
    y: Number((bottom - (v / peak) * innerH).toFixed(1)),
    value: v,
  }));
  if (points.length === 1) {
    const p = points[0];
    return {
      line: `M${padX},${p.y} L${width - padX},${p.y}`,
      area: `M${padX},${bottom} L${padX},${p.y} L${width - padX},${p.y} L${width - padX},${bottom} Z`,
      points,
      max: peak,
    };
  }
  const line = points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x},${p.y}`).join(" ");
  const area = `${line} L${points[points.length - 1].x},${bottom} L${points[0].x},${bottom} Z`;
  return { line, area, points, max: peak };
}

/** Compact human token formatter (e.g. 12450 -> "12.5k", 1420000 -> "1.4M"). */
export function fmtTokens(n) {
  const v = Number(n) || 0;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}
