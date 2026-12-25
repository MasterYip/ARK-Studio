// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// How much of one GPU belongs to this project's running ARK jobs.
//
// Attribution comes from the probe: every GPU process carries the
// ARK_GPU_JOB_ID it inherited from the queue launcher (job_id), its memory from
// `nvidia-smi --query-compute-apps` (memory_mb, null when the driver reports
// [N/A]) and its compute share from `nvidia-smi pmon -s u` (sm_pct, null when
// pmon is unavailable).  The queue's running state decides ownership; task
// filters or task status never hide a live job's usage.

const clampPct = (value) => Math.max(0, Math.min(100, Number(value) || 0));
const normServerName = (value) => String(value || "").trim().toLowerCase();

export function gpuOwnership(gpu, processes, jobs, { processUtilAvailable = false } = {}) {
  const index = gpu?.index;
  const total = Number(gpu?.memory_total_mb) || 0;
  const used = Number(gpu?.memory_used_mb) || 0;
  const util = clampPct(gpu?.utilization_pct);
  const active = (jobs || []).filter((job) => ["starting", "running"].includes(job.status));
  const allocatedById = new Map(active
    .filter((job) => (job.gpu_indices || []).map(Number).includes(Number(index)))
    .map((job) => [String(job.id), job]));
  // Dual-key lookup: match process job_id against canonical job.id first, then
  // non-empty job.external_id (e.g. external_script scheduler IDs even before
  // gpu_indices is populated), always normalizing back to canonical job.id.
  const lookupByKey = new Map();
  for (const job of active) {
    const id = job.id != null ? String(job.id) : "";
    if (id) lookupByKey.set(id, job);
  }
  for (const job of active) {
    const ext = job.external_id != null ? String(job.external_id).trim() : "";
    if (ext && !lookupByKey.has(ext)) lookupByKey.set(ext, job);
  }
  const owned = [];
  const matchedJobsById = new Map();
  for (const proc of (processes || [])) {
    if (Number(proc.gpu_index) !== Number(index)) continue;
    const rawKey = proc.job_id != null ? String(proc.job_id).trim() : "";
    const job = rawKey ? lookupByKey.get(rawKey) : null;
    if (!job) continue;
    const canonicalId = String(job.id);
    owned.push({ proc, canonicalId });
    matchedJobsById.set(canonicalId, job);
  }

  let memMb = 0;
  let unknownMemory = 0;
  const memByJob = {};
  for (const { proc, canonicalId } of owned) {
    if (proc.memory_mb == null) { unknownMemory += 1; continue; }
    memMb += Number(proc.memory_mb) || 0;
    memByJob[canonicalId] = (memByJob[canonicalId] || 0) + (Number(proc.memory_mb) || 0);
  }

  let ownedUtil = 0;
  let utilEstimated = false;
  const measured = processUtilAvailable && owned.length && owned.every(({ proc }) => proc.sm_pct != null);
  if (measured) {
    ownedUtil = clampPct(owned.reduce((sum, { proc }) => sum + (Number(proc.sm_pct) || 0), 0));
  } else if (owned.length) {
    // No per-process sampler: split utilization by share of *used* memory.
    utilEstimated = true;
    ownedUtil = used > 0 ? clampPct(util * Math.min(1, memMb / used)) : 0;
  }

  // Align ownership with Home GPU pulse (runtime_pulse_gpu.go): a GPU allocated
  // to an active project job belongs to us even when child processes run inside
  // Docker/Ray/containers without host-visible ARK_GPU_JOB_ID in /proc environ,
  // and a GPU running processes matching job.id or job.external_id belongs to
  // us even when external schedulers have not yet populated gpu_indices.
  const matchedIds = [...matchedJobsById.keys()];
  const allocatedIds = [...allocatedById.keys()];
  const jobIds = [...new Set([...matchedIds, ...allocatedIds])];

  return {
    jobIds,
    jobs: jobIds.map((id) => matchedJobsById.get(id) || allocatedById.get(id)),
    processAttributed: owned.length > 0,
    allocatedOnly: owned.length === 0 && allocatedIds.length > 0,
    memMb,
    memByJob,
    memPct: total ? clampPct(memMb / total * 100) : 0,
    unknownMemory,
    utilPct: ownedUtil,
    utilEstimated,
    // pmon and utilization.gpu are separate samples; keep the total bar >= owned.
    totalUtilPct: Math.max(util, ownedUtil),
    totalMemPct: total ? clampPct(used / total * 100) : 0,
  };
}

// ---------------------------------------------------------------- occupied-only
// "Occupied" = a server where at least one GPU has a process of this project's
// running job: exactly the cards that carry the blue highlight (gpuOwnership
// above, same probe and job data; no extra probe).

const ACTIVE_JOB = ["starting", "running"];

/**
 * Determine honest telemetry display mode for a probed compute server:
 * - "rich": per-GPU nvidia-smi telemetry + host CPU/RAM
 * - "process": host CPU/RAM + process tracking (ssh_exec, local_exec, gpu:false)
 * - "external": external scheduler (Slurm / external_script with probe metadata)
 * - "none": external scheduler with telemetry disabled
 */
export function serverTelemetryMode(server) {
  const tl = String(server?.telemetry_level || "").toLowerCase();
  if (tl === "rich" || tl === "process" || tl === "external" || tl === "none") return tl;
  const backend = String(server?.backend || "ssh_gpu").toLowerCase();
  if (backend === "slurm" || backend === "external_script") return "external";
  if (backend === "ssh_exec" || backend === "local_exec" || server?.gpu === false) return "process";
  return "rich";
}

/** True when an active job on a server represents non-GPU / direct / external occupancy. */
function isNonGPUOccupiedJob(server, job) {
  if (String(job?.execution_mode || "") === "external_watch") return false;
  const mode = serverTelemetryMode(server);
  if (mode !== "rich") return true;
  if (!(server?.gpus || []).length) return true;
  if (String(job?.execution_mode || "") === "direct") return true;
  const hasIndices = Array.isArray(job?.gpu_indices) && job.gpu_indices.length > 0;
  if (!hasIndices && job?.gpu_count === 0) return true;
  if (!hasIndices && job?.backend && job.backend !== "ssh_gpu") return true;
  return false;
}

/**
 * True when one of `jobs` (this project's) owns a process on any GPU of the
 * server, or runs an active CPU / direct / external job on the server.
 */
export function serverOccupied(server, jobs) {
  const system = server?.system || {};
  const srvKey = normServerName(server?.server);
  const mine = (jobs || []).filter((job) => ACTIVE_JOB.includes(job.status) && srvKey && normServerName(job.server) === srvKey);
  if (!mine.length) return false;
  if (mine.some((job) => isNonGPUOccupiedJob(server, job))) return true;
  return (server?.gpus || []).some((gpu) => gpuOwnership(gpu, system.processes || [], mine).jobs.length > 0);
}

/** Format a third-party provider slug into a concise badge label. */
export function formatProviderLabel(provider) {
  const p = String(provider || "").trim();
  if (!p) return "";
  const lower = p.toLowerCase();
  if (lower === "k8s") return "K8s"; // i18n-ignore: provider brand
  if (lower === "slurm") return "Slurm"; // i18n-ignore: provider brand
  if (lower === "inspire") return "Inspire"; // i18n-ignore: provider brand
  if (lower === "webhook") return "Webhook"; // i18n-ignore: provider brand
  return p.charAt(0).toUpperCase() + p.slice(1);
}

/** Filter unified queue jobs by source ("all" | "local" | "external"). */
export function filterQueueJobs(jobs, filter = "all") {
  const list = Array.isArray(jobs) ? jobs : [];
  if (filter === "external") return list.filter((j) => String(j?.execution_mode || "") === "external_watch");
  if (filter === "local") return list.filter((j) => String(j?.execution_mode || "") !== "external_watch");
  return list;
}

/** Concise resource/mode tags for a unified queue job row. */
export function jobBadges(job) {
  if (!job) return [];
  const badges = [];
  const mode = String(job.execution_mode || "managed");
  if (mode === "external_watch") {
    const prov = formatProviderLabel(job.provider);
    if (prov) badges.push({ kind: "provider", rawLabel: prov });
    badges.push({ kind: "external_watch", labelKey: "tasks.gpu.badge_external_watch" });
    if (job.callback_enabled) badges.push({ kind: "webhook", labelKey: "tasks.gpu.badge_webhook" });
    if (job.group_id || (Array.isArray(job.depends_on) && job.depends_on.length > 0)) {
      badges.push({ kind: "dag", labelKey: "tasks.gpu.badge_dag" });
    }
    return badges;
  }
  const gpuCount = job.gpu_count != null ? Number(job.gpu_count) : (job.gpu_indices?.length || 0);
  if (mode === "direct") {
    badges.push({ kind: "direct", labelKey: "tasks.gpu.badge_direct" });
  } else if (gpuCount === 0) {
    badges.push({ kind: "cpu", labelKey: "tasks.gpu.badge_cpu" });
  } else if (Number(job.cpu_cores) > 0 || Number(job.min_free_ram_mb) > 0) {
    badges.push({ kind: "mixed", labelKey: "tasks.gpu.badge_mixed" });
  }
  if (job.group_id || (Array.isArray(job.depends_on) && job.depends_on.length > 0)) {
    badges.push({ kind: "dag", labelKey: "tasks.gpu.badge_dag" });
  }
  const backend = String(job.backend || "");
  if (backend === "slurm") badges.push({ kind: "backend", labelKey: "tasks.gpu.backend_slurm" });
  else if (backend === "external_script") badges.push({ kind: "backend", labelKey: "tasks.gpu.backend_external" });
  else if (backend === "local_exec") badges.push({ kind: "backend", labelKey: "tasks.gpu.backend_local" });
  return badges;
}

/**
 * The cards to draw.  Off: every server in probe order.  On: only occupied
 * servers, occupied first, probe order kept among them.  `count` feeds the
 * toggle label; `empty` asks for the "not using any server" line.
 */
export function occupiedView(servers, jobs, occupiedOnly = false) {
  const list = (servers || []).map((server) => ({ server, occupied: serverOccupied(server, jobs) }));
  const count = list.filter((item) => item.occupied).length;
  const ordered = occupiedOnly
    ? [...list.filter((item) => item.occupied), ...list.filter((item) => !item.occupied)]
    : list;
  const shown = occupiedOnly ? ordered.filter((item) => item.occupied) : ordered;
  return { shown, count, empty: Boolean(occupiedOnly && list.length && !shown.length) };
}

// The toggle is remembered per account and project on this browser.
export const OCCUPIED_PREFIX = "ark.gpuOccupiedOnly.v1";

export function occupiedKey(user = "", projectId = "") {
  const part = (value) => encodeURIComponent(String(value || "_")).replaceAll(".", "%2E");
  return `${OCCUPIED_PREFIX}.${part(user)}.${part(projectId)}`;
}

export function loadOccupiedOnly(storage, user, projectId) {
  try { return storage?.getItem(occupiedKey(user, projectId)) === "1"; } catch { return false; }
}

export function saveOccupiedOnly(storage, user, projectId, on) {
  try {
    if (on) storage?.setItem(occupiedKey(user, projectId), "1");
    else storage?.removeItem(occupiedKey(user, projectId));
  } catch { /* storage full or disabled */ }
}

/** Effective GPU server scope, honoring multi-user default-private ("owner"). */
export function resolveGpuServerScope(server, { defaultScope = "", authRequired = false } = {}) {
  if (server?.effective_scope) return server.effective_scope;
  if (server?.scope) return server.scope;
  if (Array.isArray(server?.projects) && server.projects.length) return "projects";
  if ((Array.isArray(server?.allowed_users) && server.allowed_users.length)
    || (Array.isArray(server?.allowed_teams) && server.allowed_teams.length)) return "users";
  if (defaultScope) return defaultScope;
  return authRequired ? "owner" : "all";
}
