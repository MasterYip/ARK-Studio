// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for the message board (Execute › Board) and the personal
// board across projects (#/myboard), dependency-free (tests/js/board_model.test.mjs).
// Data: GET /api/me/board (server: internal/server/myboard.go).

/** Message kinds in board order (assignments are a kind of their own). */
export const MESSAGE_KINDS = ["decision", "review", "assigned", "reply", "session"];
/** Kinds the board can show. */
export const ALL_KINDS = MESSAGE_KINDS;
/** Global MyBoard layout modes (Unified is the default). */
export const GLOBAL_BOARD_MODES = ["unified", "projects", "lanes"];
/** Grouping modes inside the unified Home-style view. */
export const UNIFIED_GROUP_MODES = ["project-line", "kind", "line"];

export function normalizeGlobalBoardMode(mode) {
  return GLOBAL_BOARD_MODES.includes(mode) ? mode : "unified";
}

export function normalizeUnifiedGroupMode(mode) {
  if (mode === "project") return "project-line";
  return UNIFIED_GROUP_MODES.includes(mode) ? mode : "project-line";
}

function time(value) {
  const t = Date.parse(value || "");
  return Number.isFinite(t) ? t : 0;
}

/** The time a message entered its state. */
export function messageAt(kind, item = {}) {
  if (kind === "session") return item.at || "";
  if (kind === "reply") return item.at || "";
  return item.since || "";
}

/**
 * One project's messages as a flat list, newest first with unseen ones
 * leading: `[{ kind, key, project, item, at, new, lines, title }]`.
 * Reply notices (replies and mentions) are listed only while unread, like
 * Needs you (2026-11-28).
 */
export function projectMessages(project = {}) {
  const groups = project.groups || {};
  const out = [];
  for (const kind of ALL_KINDS) {
    for (const item of Array.isArray(groups[kind]) ? groups[kind] : []) {
      if (!item || (kind === "reply" && !item.new)) continue;
      out.push({
        kind,
        source: kind,
        key: item.key || `${kind}:${item.id || item.uid}`,
        project: project.id || "",
        projectName: project.name || "",
        item,
        at: messageAt(kind, item),
        new: Boolean(item.new),
        lines: Array.isArray(item.lines) ? item.lines.filter(Boolean) : [],
        title: item.title || item.uid || (item.kind === "agent_reply" ? item.author_label || item.author_name || item.author : "") || item.id || "",
      });
    }
  }
  return sortMessages(out);
}

/** Unseen first, then newest first, then by key (stable). */
export function sortMessages(list = []) {
  return list.slice().sort((a, b) => (Number(b.new) - Number(a.new)) || (time(b.at) - time(a.at)) || String(a.key).localeCompare(String(b.key)));
}

/** `{ total, new, decision, review, reply, session }` of a message list. */
export function messageCounts(list = []) {
  const out = { total: list.length, new: 0 };
  for (const kind of MESSAGE_KINDS) out[kind] = 0;
  for (const m of list) {
    out[m.kind] = (out[m.kind] || 0) + 1;
    if (m.new) out.new += 1;
  }
  return out;
}

/** Only the messages of `kind` ("all" keeps every one). */
export function filterKind(list = [], kind = "all") {
  return kind && kind !== "all" ? list.filter((m) => m.kind === kind) : list;
}

/** Keeps only unread messages when `onlyUnread` is true. */
export function filterUnreadMessages(list = [], onlyUnread = false) {
  return onlyUnread ? list.filter((m) => Boolean(m?.new)) : list;
}

/** Keeps only projects with at least one unread message when `onlyUnread` is true. */
export function filterUnreadProjects(entries = [], onlyUnread = false) {
  return onlyUnread ? entries.filter((entry) => (entry?.messages || []).some((m) => Boolean(m?.new))) : entries;
}

/**
 * Normalizes a multi-select project filter against the currently available project IDs.
 * Returns `null` when all projects are selected (unfiltered), or a deduplicated `string[]`
 * subset (including `[]` when the user explicitly cleared every project).
 */
export function normalizeSelectedProjects(selected, availableIds = []) {
  const avail = Array.isArray(availableIds) ? [...new Set(availableIds.filter(Boolean))] : [];
  if (selected === null || selected === undefined || selected === "all") return null;
  const rawList = typeof selected === "string"
    ? (selected ? [selected] : [])
    : (Array.isArray(selected) ? selected : null);
  if (rawList === null) return null;
  const unique = [...new Set(rawList.filter((id) => typeof id === "string" && id))];
  if (!avail.length) return unique;
  const availSet = new Set(avail);
  const kept = unique.filter((id) => availSet.has(id));
  // If previously saved IDs are all gone (e.g. deleted/renamed projects), fall back to all.
  if (unique.length > 0 && kept.length === 0) return null;
  if (kept.length >= avail.length) return null;
  return kept;
}

/** Toggles one project ID inside a multi-select filter, collapsing back to `null` when all are selected. */
export function toggleSelectedProject(selected, projectId, availableIds = []) {
  const avail = Array.isArray(availableIds) ? [...new Set(availableIds.filter(Boolean))] : [];
  if (!projectId) return normalizeSelectedProjects(selected, avail);
  const current = normalizeSelectedProjects(selected, avail);
  const set = new Set(current === null ? avail : current);
  if (set.has(projectId)) set.delete(projectId);
  else set.add(projectId);
  return normalizeSelectedProjects([...set], avail);
}

/** Filters `{ project, messages }` entries to the selected project IDs (`null` = keep all). */
export function filterEntriesByProjects(entries = [], selected = null) {
  if (selected === null || selected === undefined) return entries;
  const set = new Set(Array.isArray(selected) ? selected : []);
  return entries.filter((entry) => set.has(entry?.project?.id));
}

/** Flattens every project's messages into one sorted list, optionally scoped to project(s) / unread only. */
export function allBoardMessages(data = {}, { onlyUnread = false, project = "all", projects = null } = {}) {
  const allProjects = Array.isArray(data?.projects) ? data.projects : [];
  const allowSet = Array.isArray(projects) ? new Set(projects) : null;
  let list = [];
  for (const p of allProjects) {
    if (allowSet !== null) {
      if (!allowSet.has(p.id)) continue;
    } else if (project && project !== "all" && p.id !== project) {
      continue;
    }
    list.push(...projectMessages(p));
  }
  if (onlyUnread) list = filterUnreadMessages(list, true);
  return sortMessages(list);
}

/**
 * Counts shaped for home-center.js `kindChip`:
 * `{ all, new, decision, decision_new, review, review_new, assigned, assigned_new, reply, reply_new, mention, session, session_new }`.
 */
export function unifiedKindCounts(list = []) {
  const out = { all: list.length, new: 0, mention: 0 };
  for (const k of MESSAGE_KINDS) { out[k] = 0; out[`${k}_new`] = 0; }
  for (const m of list) {
    out[m.kind] = (out[m.kind] || 0) + 1;
    if (m.new) {
      out.new += 1;
      out[`${m.kind}_new`] = (out[`${m.kind}_new`] || 0) + 1;
    }
    if (m.kind === "reply" && m.item?.kind === "mention") out.mention += 1;
  }
  return out;
}

/** `[{ project, projectName, items }]` sorted unseen-first, newest-first, then by name. */
export function groupByProject(list = []) {
  const map = new Map();
  for (const m of list) {
    const id = m.project || "";
    if (!map.has(id)) map.set(id, { project: id, projectName: m.projectName || id, items: [] });
    map.get(id).items.push(m);
  }
  return [...map.values()].sort((a, b) => {
    const an = a.items.filter((m) => m.new).length;
    const bn = b.items.filter((m) => m.new).length;
    return (bn - an) || (time(b.items[0]?.at) - time(a.items[0]?.at)) || a.projectName.localeCompare(b.projectName);
  });
}

/**
 * Two-level Home-style Needs You grouping across projects:
 * outer level = project (`groupByProject`), inner level = that project's research lines (`groupByLine`).
 * Returns `[{ project, projectName, items, lines: [{ line, items }] }]`.
 */
export function groupByProjectLine(list = []) {
  return groupByProject(list).map((pg) => ({
    ...pg,
    lines: groupByLine(pg.items),
  }));
}

const HEALTH_PRIORITY = { alert: 3, attention: 2, healthy: 1, idle: 0 };
const AGENT_STATE_PRIORITY = { running: 4, error: 3, errored: 3, waiting: 2, done: 1, idle: 0 };
const DEVICE_STATE_PRIORITY = { online: 3, stale: 2, offline: 1, unknown: 0 };

/**
 * Merges multiple projects' `runtime_pulse` payloads into a single Home-shaped
 * `runtime_pulse` for the unified MyBoard view:
 *  - sums needs breakdown & agent/GPU counters
 *  - combines all agents & guarantees every running session across all projects
 *    appears in `token_series.sessions` alongside summed 5-minute token buckets
 *  - deduplicates shared GPU servers (merging per-GPU slot ownership & tasks)
 *  - deduplicates connected devices by id/label while summing running_jobs
 */
export function aggregateRuntimePulse(projects = [], { tokenSeries: topLevelTS = null } = {}) {
  const list = (Array.isArray(projects) ? projects : []).filter((p) => p && typeof p === "object");
  let health = "idle";
  let healthReason = "idle";
  let generatedAt = "";

  const nb = {
    approval: 0, approval_unread: 0,
    acceptance: 0, acceptance_unread: 0,
    decision: 0, decision_unread: 0,
    replies: 0, replies_unread: 0, replies_total: 0,
    agent: 0, agent_unread: 0,
    assigned: 0, assigned_unread: 0,
    blocked: 0, overdue: 0,
    unread: 0, total: 0,
  };

  let agRunning = 0, agWaiting = 0, agErrored = 0, agStalled = 0, agTotal = 0;
  let agSubRunning = 0, agBgRunning = 0;
  const agentMap = new Map();

  let tokWindowMin = 60, tokBucketMin = 1, tokWindowLabel = "";
  const tokBucketMap = new Map();
  let tokBucketLen = 0;
  const tokSessionMap = new Map();

  let gpuConfigured = false, gpuEnabled = false, gpuQueueEnabled = false;
  let gpuRunning = 0, gpuQueued = 0, gpuFailed = 0;
  let gpuProbedAt = "";
  const gpuItemMap = new Map();
  const gpuServerMap = new Map();
  let gpuSeriesWindow = 60;
  const gpuSeriesMap = new Map();

  const deviceMap = new Map(), deviceAliases = {};
  const hasTopTS = Boolean(topLevelTS && typeof topLevelTS === "object" && (Array.isArray(topLevelTS.buckets) || Array.isArray(topLevelTS.sessions)));
  const ingestTS = (ts, pid = "", pname = "") => {
    if (!ts || typeof ts !== "object") return;
    if (ts.window_label) tokWindowLabel = ts.window_label;
    if (ts.window_min || ts.window_minutes) tokWindowMin = Number(ts.window_min ?? ts.window_minutes) || tokWindowMin;
    if (ts.bucket_min) tokBucketMin = Number(ts.bucket_min) || tokBucketMin;
    const pBuckets = Array.isArray(ts.buckets) ? ts.buckets : [];
    if (pBuckets.length > tokBucketLen) tokBucketLen = pBuckets.length;
    pBuckets.forEach((b, idx) => {
      const bKey = b?.at || `idx:${idx}`;
      const acc = tokBucketMap.get(bKey) || { at: b?.at || "", idx, input: 0, output: 0, cache_read: 0, total: 0, events: 0 };
      acc.input += Number(b?.input) || 0;
      acc.output += Number(b?.output) || 0;
      acc.cache_read += Number(b?.cache_read) || 0;
      acc.total += Number(b?.total) || 0;
      acc.events += Number(b?.events) || 0;
      tokBucketMap.set(bKey, acc);
    });
    for (const s of Array.isArray(ts.sessions) ? ts.sessions : []) {
      if (!s?.id) continue;
      const bVals = Array.isArray(s.buckets) ? s.buckets.map((v) => Math.max(0, Number(v) || 0)) : [];
      if (bVals.length > tokBucketLen) tokBucketLen = bVals.length;
      const tokWin = s.tokens_1h != null ? Math.max(0, Number(s.tokens_1h) || 0) : bVals.reduce((a, v) => a + v, 0);
      const next = { ...s, session_id: s.session_id || s.id || "", project_id: s.project_id || pid, project_name: s.project_name || pname, buckets: bVals, tokens_1h: tokWin, total_tokens: Number(s.total_tokens) || tokWin };
      const prev = tokSessionMap.get(s.id);
      if (!prev || next.tokens_1h > prev.tokens_1h || (next.tokens_1h === prev.tokens_1h && next.state === "running" && prev.state !== "running")) tokSessionMap.set(s.id, next);
    }
  };
  if (hasTopTS) ingestTS(topLevelTS);

  for (const proj of list) {
    const p = proj.pulse;
    if (!p || typeof p !== "object") continue;
    const pid = proj.id || "";
    const pname = proj.name || pid;

    const ph = String(p.health || "idle").toLowerCase();
    if ((HEALTH_PRIORITY[ph] ?? 0) > (HEALTH_PRIORITY[health] ?? 0)) {
      health = ph;
      healthReason = p.health_reason || ph;
    }
    if (p.generated_at && (!generatedAt || time(p.generated_at) > time(generatedAt))) {
      generatedAt = p.generated_at;
    }

    const pnb = p.needs_breakdown || {};
    for (const k of Object.keys(nb)) {
      nb[k] += Number(pnb[k]) || 0;
    }

    const ag = p.agents || {};
    agRunning += Number(ag.running) || 0;
    agWaiting += Number(ag.waiting) || 0;
    agErrored += Number(ag.errored) || 0;
    agStalled += Number(ag.stalled) || 0;
    agTotal += Number(ag.total) || 0;
    agSubRunning += Number(ag.subagents_running) || 0;
    agBgRunning += Number(ag.bg_tasks_running) || 0;
    for (const it of Array.isArray(ag.items) ? ag.items : []) {
      if (!it?.id) continue;
      const prev = agentMap.get(it.id);
      const next = { ...it, project_id: it.project_id || pid, project_name: it.project_name || pname };
      if (!prev || (AGENT_STATE_PRIORITY[String(next.state || "").toLowerCase()] ?? 0) > (AGENT_STATE_PRIORITY[String(prev.state || "").toLowerCase()] ?? 0)) {
        agentMap.set(it.id, next);
      }
    }

    if (!hasTopTS) ingestTS(p.token_series, pid, pname);

    const gp = p.gpu || {};
    if (gp.configured) gpuConfigured = true;
    if (gp.enabled) gpuEnabled = true;
    if (gp.queue_enabled) gpuQueueEnabled = true;
    gpuRunning += Number(gp.running) || 0;
    gpuQueued += Number(gp.queued) || 0;
    gpuFailed += Number(gp.failed) || 0;
    if (gp.probed_at && (!gpuProbedAt || time(gp.probed_at) > time(gpuProbedAt))) gpuProbedAt = gp.probed_at;

    for (const job of Array.isArray(gp.items) ? gp.items : []) {
      if (!job) continue;
      const jKey = job.id || job.job_id || `${pid}:${job.name || ""}:${job.server_name || job.server || ""}`;
      if (!gpuItemMap.has(jKey)) {
        gpuItemMap.set(jKey, { ...job, project_id: job.project_id || pid, project_name: job.project_name || pname });
      }
    }

    for (const srv of Array.isArray(gp.servers) ? gp.servers : []) {
      if (!srv) continue;
      const sName = srv.name || srv.server || srv.id || "GPU";
      let acc = gpuServerMap.get(sName);
      const rawSlots = Array.isArray(srv.slots) ? srv.slots : (Array.isArray(srv.gpus) ? srv.gpus : []);
      if (!acc) {
        acc = {
          ...srv,
          name: sName,
          occupied_by_us: Boolean(srv.occupied_by_us),
          slotMap: new Map(),
        };
        gpuServerMap.set(sName, acc);
      } else if (srv.occupied_by_us) {
        acc.occupied_by_us = true;
      }
      rawSlots.forEach((slot, idx) => {
        const sIdx = slot.index ?? idx;
        const prev = acc.slotMap.get(sIdx);
        const util = Number(slot.util_pct ?? slot.utilization_pct ?? slot.utilization) || 0;
        const ownUtil = Number(slot.own_util_pct) || 0;
        const mem = Number(slot.mem_pct ?? slot.occupancy_pct) || 0;
        const ownMem = Number(slot.own_mem_pct) || 0;
        const memUsed = Number(slot.mem_used_mb ?? slot.memory_used_mb) || 0;
        const memTotal = Number(slot.mem_total_mb ?? slot.memory_total_mb) || 0;
        const ownMemMb = Number(slot.own_mem_mb) || 0;
        const ours = Boolean(slot.ours || slot.state === "ours");
        const tasks = Array.isArray(slot.tasks) ? slot.tasks.filter(Boolean) : [];
        if (!prev) {
          acc.slotMap.set(sIdx, {
            ...slot,
            index: sIdx,
            util_pct: Math.max(util, ownUtil),
            own_util_pct: ownUtil,
            mem_pct: Math.max(mem, ownMem),
            own_mem_pct: ownMem,
            mem_used_mb: memUsed,
            mem_total_mb: memTotal,
            own_mem_mb: ownMemMb,
            ours,
            tasks: [...new Set(tasks)],
          });
        } else {
          prev.util_pct = Math.max(prev.util_pct, util, ownUtil);
          prev.own_util_pct = Math.min(100, prev.own_util_pct + ownUtil);
          prev.mem_pct = Math.max(prev.mem_pct, mem, ownMem);
          prev.own_mem_pct = Math.min(100, prev.own_mem_pct + ownMem);
          prev.mem_used_mb = Math.max(prev.mem_used_mb, memUsed);
          prev.mem_total_mb = Math.max(prev.mem_total_mb, memTotal);
          prev.own_mem_mb = Math.min(prev.mem_total_mb || Infinity, prev.own_mem_mb + ownMemMb);
          prev.ours = prev.ours || ours;
          for (const tk of tasks) if (!prev.tasks.includes(tk)) prev.tasks.push(tk);
        }
      });
    }

    const gs = p.gpu_series || {};
    if (gs.window_min) gpuSeriesWindow = Number(gs.window_min) || gpuSeriesWindow;
    (Array.isArray(gs.buckets) ? gs.buckets : []).forEach((b, idx) => {
      const bKey = b?.at || `idx:${idx}`;
      const acc = gpuSeriesMap.get(bKey) || { at: b?.at || "", idx, util_pct: 0, own_util_pct: 0, mem_pct: 0, running: 0, queued: 0 };
      acc.util_pct = Math.max(acc.util_pct, Number(b?.util_pct) || 0);
      acc.own_util_pct = Math.min(100, acc.own_util_pct + (Number(b?.own_util_pct) || 0));
      acc.mem_pct = Math.max(acc.mem_pct, Number(b?.mem_pct) || 0);
      acc.running += Number(b?.running) || 0;
      acc.queued += Number(b?.queued) || 0;
      gpuSeriesMap.set(bKey, acc);
    });

    const dev = p.devices || {};
    if (dev.aliases && typeof dev.aliases === "object") Object.assign(deviceAliases, dev.aliases);
    for (const d of Array.isArray(dev.items) ? dev.items : []) {
      if (!d) continue;
      const dKey = d.id || d.label || d.name;
      if (!dKey) continue;
      const prev = deviceMap.get(dKey);
      if (!prev) {
        deviceMap.set(dKey, { ...d, running_jobs: Number(d.running_jobs) || 0 });
      } else {
        const nextPri = DEVICE_STATE_PRIORITY[String(d.state || "").toLowerCase()] ?? 0;
        const prevPri = DEVICE_STATE_PRIORITY[String(prev.state || "").toLowerCase()] ?? 0;
        const mergedJobs = (Number(prev.running_jobs) || 0) + (Number(d.running_jobs) || 0);
        if (nextPri > prevPri || (nextPri === prevPri && time(d.last_seen_at) > time(prev.last_seen_at))) {
          deviceMap.set(dKey, { ...d, running_jobs: mergedJobs });
        } else {
          prev.running_jobs = mergedJobs;
        }
      }
    }
  }

  // Sort merged agents: running -> error -> waiting -> done -> idle, then newest activity.
  const agentItems = [...agentMap.values()].sort((a, b) => {
    const pa = AGENT_STATE_PRIORITY[String(a.state || "").toLowerCase()] ?? 0;
    const pb = AGENT_STATE_PRIORITY[String(b.state || "").toLowerCase()] ?? 0;
    return (pb - pa) || (time(b.last_at) - time(a.last_at)) || String(a.id).localeCompare(String(b.id));
  });

  // Include every running session and enrich provider/state metadata; keep each
  // per-model series' own model attribution (never overwrite unknown with current model).
  const bucketCount = Math.max(tokBucketLen, tokBucketMap.size, 12);
  const seriesBySession = new Map();
  for (const s of tokSessionMap.values()) { const sid = (typeof s.session_id === "string" && s.session_id) || String(s.id || ""); if (sid) seriesBySession.set(sid, [...(seriesBySession.get(sid) || []), s]); }
  for (const it of agentItems) {
    const existing = seriesBySession.get(it.id);
    if (existing && existing.length) {
      for (const s of existing) { if (String(it.state || "").toLowerCase() === "running") s.state = "running"; if (!s.project_id && it.project_id) s.project_id = it.project_id; if (!s.project_name && it.project_name) s.project_name = it.project_name; if (!s.provider && (it.provider || it.platform)) s.provider = it.provider || it.platform; if (!s.platform && it.platform) s.platform = it.platform; }
      continue;
    }
    if (String(it.state || "").toLowerCase() !== "running") continue;
    tokSessionMap.set(it.id, {
      id: it.id, session_id: it.id,
      title: it.title || it.id,
      provider: it.provider || it.platform || it.agent || "",
      platform: it.platform || "",
      model: it.model || "",
      state: "running",
      stalled: Boolean(it.stalled),
      child_sessions: Number(it.child_sessions) || 0,
      total_tokens: Number(it.tokens) || 0,
      tokens_1h: 0,
      project_id: it.project_id || "",
      project_name: it.project_name || "",
      buckets: Array(bucketCount).fill(0),
    });
  }

  const tokSessions = [...tokSessionMap.values()].sort((a, b) => {
    const ra = String(a.state || "").toLowerCase() === "running" ? 1 : 0;
    const rb = String(b.state || "").toLowerCase() === "running" ? 1 : 0;
    return ((Number(b.tokens_1h) || 0) - (Number(a.tokens_1h) || 0))
      || (rb - ra)
      || ((Number(b.total_tokens) || 0) - (Number(a.total_tokens) || 0))
      || String(a.id).localeCompare(String(b.id));
  });

  // Assign consistent color_index across agentItems & tokSessions by session id.
  const colorById = new Map();
  let nextColor = 0;
  for (const s of tokSessions) {
    if (!colorById.has(s.id)) colorById.set(s.id, nextColor++ % 8);
    s.color_index = colorById.get(s.id);
  }
  for (const it of agentItems) {
    if (!colorById.has(it.id)) colorById.set(it.id, nextColor++ % 8);
    it.color_index = colorById.get(it.id);
  }

  const tokBuckets = [...tokBucketMap.values()]
    .sort((a, b) => (a.at && b.at ? time(a.at) - time(b.at) : a.idx - b.idx))
    .map(({ at, input, output, cache_read, total, events }) => ({ at, input, output, cache_read, total, events }));

  // Finalize deduplicated GPU servers & totals.
  const gpuServers = [...gpuServerMap.values()].map((srv) => {
    const slots = [...srv.slotMap.values()].sort((a, b) => a.index - b.index).map((sl) => {
      const free = !sl.ours && sl.util_pct < 15 && sl.mem_pct < 20;
      return { ...sl, free, state: sl.ours ? "ours" : (free ? "free" : "busy") };
    });
    const totalG = slots.length || Number(srv.total_gpus) || 0;
    const oursG = slots.filter((s) => s.ours).length;
    const freeG = slots.filter((s) => s.free).length;
    const avgUtil = slots.length ? Math.round(slots.reduce((s, x) => s + x.util_pct, 0) / slots.length) : (Number(srv.avg_util_pct) || 0);
    const ownUtil = slots.length ? Math.round(slots.reduce((s, x) => s + x.own_util_pct, 0) / slots.length) : (Number(srv.own_util_pct) || 0);
    const avgMem = slots.length ? Math.round(slots.reduce((s, x) => s + x.mem_pct, 0) / slots.length) : (Number(srv.avg_mem_pct) || 0);
    const ownMem = slots.length ? Math.round(slots.reduce((s, x) => s + x.own_mem_pct, 0) / slots.length) : (Number(srv.own_mem_pct) || 0);
    const { slotMap, ...rest } = srv;
    return {
      ...rest,
      occupied_by_us: Boolean(srv.occupied_by_us || oursG > 0),
      total_gpus: totalG,
      ours_gpus: oursG,
      free_gpus: freeG,
      avg_util_pct: avgUtil,
      own_util_pct: ownUtil,
      avg_mem_pct: avgMem,
      own_mem_pct: ownMem,
      slots,
    };
  });
  const allSlots = gpuServers.flatMap((s) => s.slots);
  const totalGpus = gpuServers.length ? gpuServers.reduce((s, x) => s + x.total_gpus, 0) : null;
  const freeGpus = gpuServers.length ? gpuServers.reduce((s, x) => s + x.free_gpus, 0) : null;
  const oursGpus = gpuServers.reduce((s, x) => s + x.ours_gpus, 0);
  const gpuAvgUtil = allSlots.length ? Math.round(allSlots.reduce((s, x) => s + x.util_pct, 0) / allSlots.length) : 0;
  const gpuOwnUtil = allSlots.length ? Math.round(allSlots.reduce((s, x) => s + x.own_util_pct, 0) / allSlots.length) : 0;
  const gpuAvgMem = allSlots.length ? Math.round(allSlots.reduce((s, x) => s + x.mem_pct, 0) / allSlots.length) : 0;
  const gpuOwnMem = allSlots.length ? Math.round(allSlots.reduce((s, x) => s + x.own_mem_pct, 0) / allSlots.length) : 0;

  const gpuSeriesBuckets = [...gpuSeriesMap.values()]
    .sort((a, b) => (a.at && b.at ? time(a.at) - time(b.at) : a.idx - b.idx))
    .map(({ at, util_pct, own_util_pct, mem_pct, running, queued }) => ({ at, util_pct, own_util_pct, mem_pct, running, queued }));

  const deviceItems = [...deviceMap.values()].sort((a, b) => {
    const pa = DEVICE_STATE_PRIORITY[String(a.state || "").toLowerCase()] ?? 0;
    const pb = DEVICE_STATE_PRIORITY[String(b.state || "").toLowerCase()] ?? 0;
    return (pb - pa) || String(a.label || a.id).localeCompare(String(b.label || b.id));
  });
  let devOnline = 0, devStale = 0, devOffline = 0, devUnknown = 0, devWorkers = 0;
  for (const d of deviceItems) {
    const st = String(d.state || "").toLowerCase();
    if (st === "online") devOnline += 1;
    else if (st === "stale") devStale += 1;
    else if (st === "offline") devOffline += 1;
    else devUnknown += 1;
    if (String(d.kind || "").toLowerCase() === "worker") devWorkers += 1;
  }

  return {
    health,
    health_reason: healthReason,
    generated_at: generatedAt,
    needs_breakdown: nb,
    agents: {
      running: agRunning,
      waiting: agWaiting,
      errored: agErrored,
      stalled: agStalled,
      subagents_running: agSubRunning,
      bg_tasks_running: agBgRunning,
      total: Math.max(agTotal, agentItems.length),
      items: agentItems,
    },
    token_series: {
      ...(tokWindowLabel ? { window_label: tokWindowLabel } : {}),
      window_min: tokWindowMin,
      bucket_min: tokBucketMin,
      buckets: tokBuckets,
      sessions: tokSessions,
    },
    gpu: {
      configured: gpuConfigured,
      enabled: gpuEnabled,
      queue_enabled: gpuQueueEnabled,
      scoped_servers: gpuServers.length,
      occupied_servers: gpuServers.filter((s) => s.occupied_by_us).length,
      ours_gpus: oursGpus,
      running: gpuRunning,
      queued: gpuQueued,
      failed: gpuFailed,
      free_gpus: freeGpus,
      total_gpus: totalGpus,
      avg_util_pct: gpuAvgUtil,
      own_util_pct: gpuOwnUtil,
      avg_mem_pct: gpuAvgMem,
      own_mem_pct: gpuOwnMem,
      probed_at: gpuProbedAt || null,
      servers: gpuServers,
      items: [...gpuItemMap.values()],
    },
    gpu_series: {
      window_min: gpuSeriesWindow,
      buckets: gpuSeriesBuckets,
    },
    devices: {
      online: devOnline, stale: devStale, offline: devOffline, unknown: devUnknown,
      workers: devWorkers, total: deviceItems.length, aliases: deviceAliases, items: deviceItems,
    },
  };
}

/**
 * Merges multiple projects' lightweight `overview` summaries (from GET /api/me/board)
 * into a single Home-shaped `{ stats, kpis, days, updated, projectCount }` object
 * for the unified MyBoard Hero, KPI grid, and 14-day rhythm bar chart.
 */
export function aggregateOverview(projects = []) {
  const list = (Array.isArray(projects) ? projects : []).filter((p) => p && typeof p === "object");
  const stats = { total: 0, links: 0, by_type: { claim: 0, task: 0 } };
  const kpis = {
    active: { now: 0 },
    review: { now: 0 },
    blocked: { now: 0 },
    overdue: { now: 0 },
    open: { now: 0 },
  };
  const dayMap = new Map();
  let updated = "";
  let hasData = false;

  for (const proj of list) {
    const ov = proj.overview;
    if (!ov || typeof ov !== "object") continue;
    hasData = true;
    const st = ov.stats || {};
    stats.total += Number(st.total) || 0;
    stats.links += Number(st.links) || 0;
    stats.by_type.claim += Number(st.by_type?.claim) || 0;
    stats.by_type.task += Number(st.by_type?.task) || 0;

    const kp = ov.kpis || {};
    for (const k of Object.keys(kpis)) {
      kpis[k].now += Number(kp[k]?.now) || 0;
    }
    if (ov.updated && (!updated || time(ov.updated) > time(updated))) {
      updated = ov.updated;
    }
    for (const d of Array.isArray(ov.days) ? ov.days : []) {
      if (!d?.date) continue;
      const acc = dayMap.get(d.date) || { date: d.date, created: 0, completed: 0 };
      acc.created += Number(d.created) || 0;
      acc.completed += Number(d.completed) || 0;
      dayMap.set(d.date, acc);
    }
  }

  const days = [...dayMap.values()].sort((a, b) => String(a.date).localeCompare(String(b.date)));
  return { hasData, projectCount: list.length, stats, kpis, days, updated };
}

/** `[{ kind, items }]` in MESSAGE_KINDS order, empty kinds kept (columns stay put). */
export function groupByKind(list = []) {
  return MESSAGE_KINDS.map((kind) => ({ kind, items: list.filter((m) => m.kind === kind) }));
}

/**
 * `[{ line, items }]` by the first line of each message ("" = no line, last).
 * Replies and sessions have no line of their own: they join the line of a
 * decision or review on the same unit when there is one.
 */
export function groupByLine(list = []) {
  const lineOfUid = new Map();
  for (const m of list) {
    const uid = m.item?.uid;
    if (uid && m.lines.length && !lineOfUid.has(uid)) lineOfUid.set(uid, m.lines[0]);
  }
  const lanes = new Map();
  for (const m of list) {
    const line = m.lines[0] || lineOfUid.get(m.item?.uid || m.item?.task_ref || "") || "";
    if (!lanes.has(line)) lanes.set(line, []);
    lanes.get(line).push(m);
  }
  return [...lanes.entries()]
    .map(([line, items]) => ({ line, items }))
    .sort((a, b) => {
      if (!a.line !== !b.line) return a.line ? -1 : 1;
      const an = a.items.filter((m) => m.new).length, bn = b.items.filter((m) => m.new).length;
      return (bn - an) || (time(b.items[0]?.at) - time(a.items[0]?.at)) || a.line.localeCompare(b.line);
    });
}

/** The inbox without one message (after an inline action), same shape. */
export function dropMessage(data = {}, projectId = "", source = "", key = "") {
  const projects = (data.projects || []).map((p) => {
    if (p.id !== projectId) return p;
    const groups = { ...(p.groups || {}) };
    groups[source] = (groups[source] || []).filter((item) => (item.key || `${source}:${item.id || item.uid}`) !== key);
    return { ...p, groups };
  });
  return { ...data, projects };
}

function hasActiveRuntime(p) {
  const pulse = p?.pulse;
  if (!pulse) return false;
  return Boolean(
    pulse.agents?.running || pulse.agents?.waiting || pulse.agents?.errored
    || pulse.gpu?.running || pulse.gpu?.queued || pulse.gpu?.failed,
  );
}

function healthRank(p) {
  switch (String(p?.pulse?.health || "").toLowerCase()) {
    case "alert": return 3;
    case "attention": return 2;
    case "healthy": return 1;
    default: return 0;
  }
}

/** Projects with messages or live runtime activity, unseen/alerts first (the global board). */
export function boardProjects(data = {}) {
  return (data.projects || [])
    .map((p) => ({ project: p, messages: projectMessages(p) }))
    .filter((entry) => entry.messages.length || hasActiveRuntime(entry.project))
    .sort((a, b) => (Number(b.messages.some((m) => m.new)) - Number(a.messages.some((m) => m.new)))
      || (healthRank(b.project) - healthRank(a.project))
      || (time(b.messages[0]?.at) - time(a.messages[0]?.at)));
}

/** Total and unseen messages of the inbox (topbar badge). */
export function boardTotals(data = {}) {
  let total = 0, fresh = 0;
  for (const p of data.projects || []) {
    const c = messageCounts(projectMessages(p));
    total += c.total;
    fresh += c.new;
  }
  return { total, new: fresh };
}

// ------------------------------------------------------------ task board
// Execute › Board: task columns with counts, progress and the latest update.

/** Board columns: statuses merged into five, in order. */
export const TASK_COLUMNS = [
  { id: "todo", statuses: ["inbox", "open"] },
  { id: "active", statuses: ["active"] },
  { id: "review", statuses: ["review"] },
  { id: "blocked", statuses: ["blocked"] },
  { id: "done", statuses: ["done"] },
];
export const DONE_RECENT_DAYS = 14;

/** The first line of a unit ("branch:" tag without the prefix), or "". */
export function unitLine(unit = {}) {
  const tag = (unit.tags || []).find((t) => typeof t === "string" && t.startsWith("branch:"));
  return tag ? tag.slice(7) : "";
}

/**
 * Progress of a task: its child units (`parents` names it) done of all, or,
 * with no children, the step its status stands for (todo 0, active 1,
 * review 2, done 3 of 3; blocked keeps the step it would have).
 */
export function taskProgress(unit = {}, childrenOf = new Map()) {
  const kids = childrenOf.get(unit.uid) || [];
  if (kids.length) {
    const done = kids.filter((k) => k.status === "done").length;
    return { mode: "children", done, total: kids.length, ratio: done / kids.length };
  }
  const step = { inbox: 0, open: 0, active: 1, blocked: 1, review: 2, done: 3 }[unit.status] ?? 0;
  return { mode: "steps", done: step, total: 3, ratio: step / 3 };
}

/** uid -> children, from every unit's `parents` list. */
export function childrenIndex(units = []) {
  const out = new Map();
  for (const u of units) {
    for (const p of Array.isArray(u.parents) ? u.parents : []) {
      const uid = typeof p === "string" ? p : p?.uid;
      if (!uid) continue;
      if (!out.has(uid)) out.set(uid, []);
      out.get(uid).push(u);
    }
  }
  return out;
}

/**
 * The board: `{ columns: [{ id, items, count }], hiddenDone, total, byStatus }`.
 * Done keeps the last DONE_RECENT_DAYS (`hiddenDone` older ones); items
 * are newest update first, high importance first within a day.
 */
export function taskBoard(tasks = [], { now = Date.now(), doneDays = DONE_RECENT_DAYS } = {}) {
  const imp = { p0: 0, p1: 1, p2: 2, p3: 3 };
  const order = (a, b) => (time(b.updated_at) - time(a.updated_at)) || ((imp[a.importance] ?? 2) - (imp[b.importance] ?? 2));
  let hiddenDone = 0;
  const columns = TASK_COLUMNS.map((col) => {
    let items = tasks.filter((u) => col.statuses.includes(u.status));
    if (col.id === "done") {
      const recent = items.filter((u) => now - time(u.updated_at) <= doneDays * 86400000);
      hiddenDone = items.length - recent.length;
      items = recent;
    }
    return { id: col.id, items: items.slice().sort(order), count: items.length };
  });
  const byStatus = {};
  for (const col of TASK_COLUMNS) byStatus[col.id] = tasks.filter((u) => col.statuses.includes(u.status)).length;
  return { columns, hiddenDone, total: tasks.length, byStatus };
}

/** Swimlanes: `[{ line, columns: [{ id, items }], total, done }]`, lines A-Z, no line last. */
export function taskLanes(board) {
  const lanes = new Map();
  for (const col of board.columns) {
    for (const u of col.items) {
      const line = unitLine(u);
      if (!lanes.has(line)) lanes.set(line, Object.fromEntries(TASK_COLUMNS.map((c) => [c.id, []])));
      lanes.get(line)[col.id].push(u);
    }
  }
  return [...lanes.entries()].map(([line, cols]) => {
    const columns = TASK_COLUMNS.map((c) => ({ id: c.id, items: cols[c.id] }));
    const total = columns.reduce((n, c) => n + c.items.length, 0);
    return { line, columns, total, done: cols.done.length };
  }).sort((a, b) => (!a.line !== !b.line ? (a.line ? -1 : 1) : a.line.localeCompare(b.line)));
}

/** The first meaningful line of a unit's excerpt (its latest note when it has dated lines). */
export function latestNote(unit = {}) {
  const text = String(unit.excerpt || "");
  const dated = text.match(/(?:^|\s)(20\d\d-\d\d-\d\d)[^\n]*$/);
  const source = dated ? text.slice(dated.index).trim() : text;
  return source.replace(/[#*_`>]+/g, "").replace(/\s+/g, " ").trim().slice(0, 140);
}

/**
 * Who put an item in its state, as a name: "agent:ana/codex" -> "codex",
 * "human:web:ana" -> "ana"; the browser's own actor ("human:ui") says
 * nothing, so the unit's assignee stands in.
 */
export function actorName(by = "", fallback = "") {
  let name = String(by || "");
  if (name.startsWith("agent:")) return name.slice(6).split("/").pop() || fallback;
  if (name.startsWith("human:")) name = name.split(":").pop();
  return name && name !== "ui" && name !== "web" ? name : fallback;
}
