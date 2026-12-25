// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, relativeTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { gpuRegistrationNote, openSetupResources } from "./gpu-note.js";
import { api, cachedThenFresh } from "./api.js";
import { gpuOwnership, occupiedView, loadOccupiedOnly, saveOccupiedOnly, serverTelemetryMode, jobBadges, filterQueueJobs } from "./gpu-model.js";
import { openServer, connectionStore } from "./resource-open.js";
import { canCap } from "./capabilities.js";

let gpuTimer = null;
export function stopGpuMonitor() {
  if (gpuTimer) clearInterval(gpuTimer);
  gpuTimer = null;
}

export function gpuResourcesPanel(ctx, S, tasks) {
  const host = ctx.gpuHost;
  const body = h("div", { class: "task-gpu-body" },
    h("div", { class: "empty sm" }, t("tasks.gpu.loading")));
  const stamp = h("span", { class: "physics-hint" }, t("tasks.gpu.probe"));
  // Occupied only: servers where this project's running jobs hold a GPU (the
  // blue-highlighted cards), remembered per account and project.
  const store = (() => { try { return localStorage; } catch { return null; } })();
  const prefUser = S.session?.user || "";
  const prefProject = S.project?.id || "";
  let occupiedOnly = host ? host.occupiedOnly : loadOccupiedOnly(store, prefUser, prefProject);
  let occupiedCount = null;
  const occupiedBtn = h("button", {
    class: "ghost-btn sm task-gpu-occupied", type: "button", "data-gpu-occupied": "",
    onclick: () => setOccupiedOnly(!occupiedOnly),
  });
  function paintOccupiedBtn() {
    occupiedBtn.classList.toggle("on", occupiedOnly);
    occupiedBtn.setAttribute("aria-pressed", String(occupiedOnly));
    occupiedBtn.textContent = occupiedCount == null
      ? t("tasks.gpu.occupied_only")
      : t("tasks.gpu.occupied_only_n", { n: occupiedCount });
  }
  function setOccupiedOnly(on) {
    occupiedOnly = Boolean(on);
    if (host) host.setOccupied(occupiedOnly);
    else saveOccupiedOnly(store, prefUser, prefProject, occupiedOnly);
    paintOccupiedBtn();
    if (lastData) render(lastData);
  }
  paintOccupiedBtn();
  const panel = h("section", { class: "panel task-gpu-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, icon("cpu", "sm"), ` ${t("tasks.gpu.title")}`),
      h("div", { class: "row tight" }, stamp, occupiedBtn,
        h("button", {
          class: "ghost-btn sm", type: "button",
          onclick: () => refresh(true),
        }, icon("refresh", "sm"), t("action.refresh")))),
    h("p", { class: "settings-lead" }, t("tasks.gpu.lead")),
    h("div", { class: "physics-hint", style: { marginTop: "-4px", marginBottom: "8px" } },
      t("tasks.gpu.legend")),
    body);
  let busy = false;
  let queueFilter = "all";
  // SSH connections: the project's shared machine records and the viewer's
  // own entries (resource-open.js), the same ones the Resources graph uses.
  const connections = host ? host.connections : connectionStore();
  let lastData = null;
  let connectionsLoaded = false;
  async function refresh(manual = false, first = false) {
    if (busy) return;
    if (!panel.isConnected) { if (!host) stopGpuMonitor(); return; }
    busy = true;
    if (!host && !connectionsLoaded) {
      connectionsLoaded = true;
      connections.refresh([]).then(() => { if (lastData && panel.isConnected) render(lastData); }).catch(() => {});
    }
    const show = (data) => {
      render(data);
      lastData = data;
      host?.painted?.();
      stamp.textContent = data.checked_at
        ? t("tasks.gpu.checked", { time: relativeTime(data.checked_at) }) : t("tasks.gpu.probe");
    };
    try {
      // First paint from the last probe this account saw (its time is shown);
      // manual Refresh forces a fresh probe before reading the dashboard so
      // SWR cache is refreshed on demand while tab opens remain instant.
      if (host) show(await host.read());
      else if (manual) {
        await api.gpuProbe({ fresh: true }).catch(() => null);
        show(await api.gpuDashboard({ fresh: true }));
      } else if (first) await cachedThenFresh("/api/gpu/dashboard", (options) => api.gpuDashboard(options), show);
      else show(await api.gpuDashboard({ fresh: true }));
    } catch (err) {
      if (!lastData) {
        clear(body);
        body.appendChild(h("div", { class: "settings-note" }, icon("info", "sm"),
          h("div", null, err.message)));
      }
      stamp.textContent = t("tasks.gpu.unavailable");
      if (manual) ctx.toast?.(err.message, "err");
    } finally { busy = false; }
  }
  function taskFor(job) {
    if (!job.task) return null;
    return tasks.find((task) => String(task.uid || task.id) === String(job.task)
      || String(task.id) === String(job.task) || String(task.uid) === String(job.task)) || null;
  }
  function activeJobs(jobs) {
    return jobs.filter((job) => ["starting", "running"].includes(job.status));
  }
  function render(data) {
    clear(body);
    const barColor = (pct) => pct >= 85 ? "#ef4444" : pct >= 60 ? "#f59e0b" : "#22c55e";
    const trackBg = "rgba(148,163,184,0.28)";
    const probe = data.probe || {};
    const reports = Array.isArray(probe.servers) ? probe.servers : [];
    const servers = reports.filter((server) => server && server.ok);
    const jobs = Array.isArray(data.jobs) ? data.jobs : [];
    const active = activeJobs(jobs);
    const queued = jobs.filter((job) => job.status === "queued");
    if (!reports.length) {
      const noGpuCap = !S.session?.local && S.session?.project_capabilities?.use_gpu === false;
      body.appendChild(noGpuCap
        ? h("div", { class: "settings-note" }, icon("shield", "sm"), h("div", null, t("tasks.gpu.cap_disabled")))
        : (gpuRegistrationNote(data.registration, () => openSetupResources(ctx))
          || h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, t("tasks.gpu.no_server")))));
    }
    if (!occupiedOnly) for (const server of reports.filter(item => item && !item.ok)) {
      const name = server.server || server.name || server.host || "";
      const errText = typeof server.error === "string"
        ? server.error
        : (server.error?.message || server.error?.kind || "");
      body.appendChild(h("div", {class:"settings-note task-gpu-probe-error"}, icon("alert","sm"),
        h("div", null, h("b", null, name), " · ", errText || t("tasks.gpu.unavailable"))));
    }
    const view = occupiedView(servers, active, occupiedOnly);
    occupiedCount = view.count;
    paintOccupiedBtn();
    if (occupiedOnly && reports.length && !view.shown.length) {
      body.appendChild(h("div", { class: "empty sm task-gpu-occupied-empty" },
        h("span", null, t("tasks.gpu.occupied_none")), " ",
        h("button", { type: "button", class: "task-gpu-link", onclick: () => setOccupiedOnly(false) },
          t("tasks.gpu.show_all"))));
    }
    const grid = h("div", { class: "task-gpu-grid" });
    const backendLabel = (backend, mode) => {
      switch (backend) {
        case "slurm": return t("tasks.gpu.backend_slurm");
        case "external_script": return t("tasks.gpu.backend_external");
        case "local_exec": return t("tasks.gpu.backend_local");
        case "ssh_exec": return t("tasks.gpu.backend_process");
        default: return mode === "process" ? t("tasks.gpu.backend_process") : "";
      }
    };
    for (const { server } of view.shown) {
      const system = server.system || {};
      const backend = String(server.backend || "ssh_gpu");
      const mode = serverTelemetryMode(server);
      const badgeText = backendLabel(backend, mode);
      const isLocalOrExt = backend === "local_exec" || backend === "external_script" || (backend === "slurm" && server.host === "localhost");
      const rawCpu = system.cpu_percent ?? system.cpu_load_pct;
      const cpu = rawCpu != null && Number.isFinite(Number(rawCpu)) ? Math.max(0, Math.min(100, Number(rawCpu))) : null;
      const memTotal = Number(system.memory_total_mb) || 0;
      const memUsed = Number(system.memory_used_mb) || 0;
      const memPct = memTotal > 0 ? Math.max(0, Math.min(100, memUsed / memTotal * 100)) : null;
      const srvKey = String(server.server || "").trim().toLowerCase();
      const serverJobs = active.filter((job) => srvKey && String(job.server || "").trim().toLowerCase() === srvKey);
      // The shared machine record and the viewer's own entry first; the
      // server list's address only reaches admins (T-0018).
      const conn = isLocalOrExt ? null : (connections.gpuConnection(server.server)
        || (server.host ? { host: server.host, user: server.user, port: server.port } : null));
      const shown = !isLocalOrExt && (conn?.host ? conn : (server.host ? server : null));
      const scopeKey = server.effective_scope || server.scope || "";
      const scopeTag = scopeKey === "owner" ? t("tasks.gpu.scope_owner")
        : scopeKey === "users" ? t("tasks.gpu.scope_users")
        : scopeKey === "projects" || scopeKey === "project" ? t("tasks.gpu.scope_project")
        : scopeKey === "all" ? t("tasks.gpu.scope_all") : "";
      const headMeta = h("div", null,
        h("div", { class: "row tight" },
          h("b", null, server.server),
          badgeText ? h("span", { class: "pill task-gpu-backend-pill" }, badgeText) : null,
          scopeTag ? h("span", { class: `pill ${scopeKey === "owner" ? "accent" : ""}`.trim() }, scopeTag) : null),
        shown ? h("div", { class: "physics-hint" },
          `${shown.user ? shown.user + "@" : ""}${shown.host}:${shown.port || 22}`) : null);
      const meters = (mode === "external" || mode === "none") ? [] : [
        h("div", { class: "task-gpu-meter", style: { display: "flex", alignItems: "center", gap: "7px", margin: "5px 0" } },
          h("span", { style: { color: "var(--sub)", fontSize: "var(--fs-2xs)", fontWeight: "600", width: "26px" } }, "CPU"),
          h("div", { style: { position: "relative", flex: "1", minWidth: "0", height: "8px", borderRadius: "4px", background: trackBg, overflow: "hidden" } },
            h("i", { style: { position: "absolute", left: "0", top: "0", height: "100%", borderRadius: "4px", background: barColor(cpu == null ? 0 : cpu), width: `${cpu == null ? 0 : cpu}%` } })),
          h("b", { style: { fontSize: "var(--fs-2xs)", minWidth: "32px", textAlign: "right" } }, cpu == null ? "—" : `${Math.round(cpu)}%`)),
        h("div", { class: "task-gpu-meter", style: { display: "flex", alignItems: "center", gap: "7px", margin: "5px 0" } },
          h("span", { style: { color: "var(--sub)", fontSize: "var(--fs-2xs)", fontWeight: "600", width: "26px" } }, "RAM"), // i18n-ignore: unit abbreviation
          h("div", { style: { position: "relative", flex: "1", minWidth: "0", height: "8px", borderRadius: "4px", background: trackBg, overflow: "hidden" } },
            h("i", { style: { position: "absolute", left: "0", top: "0", height: "100%", borderRadius: "4px", background: barColor(memPct == null ? 0 : memPct), width: `${memPct == null ? 0 : memPct}%` } })),
          h("b", { style: { fontSize: "var(--fs-2xs)", whiteSpace: "nowrap", textAlign: "right" } }, memTotal ? `${(memUsed / 1024).toFixed(1)} / ${(memTotal / 1024).toFixed(1)}G` : "—")),
      ];
      let bodySection = null;
      if (mode === "external" || mode === "none") {
        const partitions = Array.isArray(server.slurm_partitions) ? server.slurm_partitions : [];
        bodySection = h("div", { class: "task-gpu-backend-note" },
          h("div", { class: "physics-hint" }, server.telemetry_note || t("tasks.gpu.external_telemetry_note")),
          partitions.length ? h("div", { class: "task-gpu-partitions" },
            ...partitions.slice(0, 6).map((p) => h("span", { class: "pill" },
              `${p.partition} · ${p.nodes} ${p.state}`))) : null,
          serverJobs.length ? h("div", { class: "physics-hint" },
            t("tasks.gpu.active_jobs_n", { n: serverJobs.length })) : null);
      } else if (mode === "process") {
        bodySection = h("div", { class: "task-gpu-backend-note" },
          h("div", { class: "physics-hint" },
            serverJobs.length
              ? t("tasks.gpu.active_jobs_n", { n: serverJobs.length })
              : t("tasks.gpu.process_telemetry_note")));
      } else {
        bodySection = h("div", { class: "task-gpu-chips", style: { display: "grid", gridTemplateColumns: "repeat(2, minmax(0, 1fr))", gap: "6px", marginTop: "8px" } },
          ...(server.gpus || []).map((gpu) => {
            const used = gpu.memory_used_mb || 0;
            const total = gpu.memory_total_mb || 0;
            const own = gpuOwnership(gpu, system.processes || [], serverJobs,
              { processUtilAvailable: Boolean(system.process_util_available) });
            const memPct = own.totalMemPct;
            const util = own.totalUtilPct;
            const ownedMemPct = own.memPct;
            const ownedGpuPct = own.utilPct;
            const live = own.jobs.map((job) => taskFor(job)?.title || job?.task || job?.job).filter(Boolean);
            const ownNote = live.length ? (own.allocatedOnly
              ? t("tasks.gpu.own_allocated_only")
              : [
                t("tasks.gpu.own_mem", { gb: Math.round(own.memMb / 1024 * 10) / 10 }),
                t(own.utilEstimated ? "tasks.gpu.own_util_estimated" : "tasks.gpu.own_util_measured",
                  { pct: Math.round(own.utilPct) }),
                own.unknownMemory ? t("tasks.gpu.own_unknown_mem", { n: own.unknownMemory }) : "",
              ].filter(Boolean).join(" · ")) : "";
            const metric = (label, pct, owned, className = "") =>
              h("div", {
                class: `task-gpu-metric ${className}`.trim(),
                style: { display: "grid", gridTemplateColumns: "28px 1fr", gap: "6px", alignItems: "center", marginTop: "6px" },
              },
                h("span", { style: { color: "var(--sub)", fontWeight: "600", fontSize: "var(--fs-2xs)" } }, label),
                h("div", { style: { position: "relative", minWidth: "0", height: "8px", borderRadius: "4px", background: trackBg, overflow: "hidden" } },
                  h("i", { style: { position: "absolute", left: "0", top: "0", height: "100%", borderRadius: "4px", background: barColor(pct), width: `${Math.max(0, Math.min(100, pct))}%` } }),
                  h("i", { style: { position: "absolute", left: "0", top: "0", height: "100%", borderRadius: "4px", background: "var(--blue)", zIndex: 2, width: `${Math.max(0, Math.min(100, owned))}%` } })));
            const memText = total ? `${(used / 1024).toFixed(1)}/${(total / 1024).toFixed(0)}G` : "—";
            return h("div", {
              class: `task-gpu-chip ${live.length ? "active" : ""}`.trim(),
              title: live.length
                ? t("tasks.gpu.in_use", { tasks: live.join(", "), note: ownNote })
                : t("tasks.gpu.free", { name: gpu.name || "GPU", mb: Math.round(gpu.free_memory_mb || 0) }),
            },
              h("div", { class: "task-gpu-chip-head", style: { display: "flex", alignItems: "baseline", justifyContent: "space-between", gap: "6px", marginBottom: "2px" } },
                h("b", { style: { fontSize: "var(--fs-2xs)", whiteSpace: "nowrap" } }, `GPU ${gpu.index}`),
                h("span", { style: { color: "var(--sub)", fontSize: "var(--fs-2xs)", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" } },
                  `${Math.round(util)}% · ${memText}`)),
              metric(own.utilEstimated ? "UTIL~" : "UTIL", util, ownedGpuPct, "gpu"),
              metric("MEM", memPct, ownedMemPct, "mem"),
              live.length ? h("div", { class: "task-gpu-owner" }, icon("tasks", "sm"), live[0]) : null);
          }));
      }
      const card = h("div", { class: "task-gpu-server" },
        h("div", { class: "task-gpu-server-head" },
          headMeta,
          !conn ? null : h("div", { class: "row tight" },
            // Through an ~/.ssh/config entry so the person's key is used
            // (resource-open.js openServer); a browser copies the command.
            h("button", {
              type: "button", class: "task-gpu-link",
              title: t("tasks.gpu.open_ssh"),
              onclick: () => host ? host.connection("ssh", server.server) : openServer("ssh", conn, { name: server.server }),
            }, icon("command", "sm"), t("tasks.gpu.terminal")),
            h("button", {
              type: "button", class: "task-gpu-link",
              title: t("tasks.gpu.open_vscode"),
              onclick: () => host ? host.connection("editor", server.server) : openServer("editor", conn, { name: server.server }),
            }, icon("external", "sm"), "VS Code"))),
        ...meters,
        bodySection);
      grid.appendChild(card);
    }
    if (view.shown.length) body.appendChild(grid);
    const activeAll = [...active, ...queued];
    if (data.queue_enabled || activeAll.length > 0) {
      const hasExternal = activeAll.some((job) => job.execution_mode === "external_watch");
      const filterDefs = [
        ["all", "tasks.gpu.filter_all"], // i18n-ignore: filter key
        ["local", "tasks.gpu.filter_local"], // i18n-ignore: filter key
        ["external", "tasks.gpu.filter_external"], // i18n-ignore: filter key
      ];
      const filterRow = hasExternal ? h("div", { class: "row tight" },
        ...filterDefs.map(([fk, labelKey]) => h("button", {
          type: "button",
          class: `ghost-btn sm ${queueFilter === fk ? "on" : ""}`.trim(),
          "data-queue-filter": fk,
          onclick: () => { queueFilter = fk; render(data); },
        }, t(labelKey)))) : null;
      body.appendChild(h("div", { class: "task-gpu-queue-head" },
        h("div", { class: "row tight" },
          h("h4", null, t("tasks.gpu.queue")),
          h("span", { class: "pill" }, t("tasks.gpu.queue_counts", { running: active.length, queued: queued.length }))),
        filterRow));
      const shownJobs = hasExternal ? filterQueueJobs(activeAll, queueFilter) : activeAll;
      if (!shownJobs.length) {
        body.appendChild(h("div", { class: "empty sm" }, t("tasks.gpu.no_jobs")));
      } else {
        const list = h("div", { class: "stack" });
        for (const job of shownJobs) {
          const task = taskFor(job);
          const done = task && ["done", "abandoned", "archived"].includes(task.status);
          const badges = jobBadges(job);
          const isExternalWatch = job.execution_mode === "external_watch";
          const sinceTime = job.status === "running"
            ? (job.started_at ? t("tasks.gpu.running_for", { time: relativeTime(job.started_at) }) : "")
            : (job.created_at ? t("tasks.gpu.queued_for", { time: relativeTime(job.created_at) }) : "");
          const metaParts = [
            job.server || (isExternalWatch ? "" : t("tasks.gpu.job_queued")),
            job.gpu_indices?.length ? `GPU ${job.gpu_indices.join(",")}` : "",
            Number(job.cpu_cores) > 0 ? `${job.cpu_cores} CPU` : "",
            Number(job.min_free_ram_mb) > 0 ? `${Math.round(Number(job.min_free_ram_mb) / 1024 * 10) / 10}G RAM` : "", // i18n-ignore: unit abbreviation
            job.external_id ? `#${job.external_id}${job.external_state ? ` (${job.external_state})` : ""}` : (job.external_state || ""),
            sinceTime,
            Array.isArray(job.waiting_on) && job.waiting_on.length
              ? t("tasks.gpu.waiting_on_n", { n: job.waiting_on.length }) : "",
            job.owner || t("tasks.gpu.job_agent"),
            job.pid ? `pid ${job.pid}` : "", // i18n-ignore: pid
          ].filter(Boolean);
          const sess = ctx.S.session || {};
          const me = String(sess.user || "").toLowerCase();
          const owner = String(job.owner || "").toLowerCase();
          const canCancel = Boolean(sess.authenticated
            && (sess.local || sess.is_admin || sess.role === "owner" || canCap(sess, "manage_project") || (me && owner && me === owner))
            && ["queued", "starting", "running"].includes(job.status)); // i18n-ignore: API values
          const actionBtns = [];
          if (canCancel) {
            if (isExternalWatch) {
              actionBtns.push(h("button", {
                class: "ghost-btn sm", type: "button",
                title: t("tasks.gpu.unwatch_hint"),
                "data-queue-unwatch": job.id,
                onclick: async () => {
                  try { await api.gpuCancel(job.id, { unwatch_only: true }); await refresh(false); }
                  catch (err) { ctx.toast?.(err.message, "err"); }
                },
              }, icon("x", "sm"), t("tasks.gpu.unwatch")));
              if (job.server) {
                actionBtns.push(h("button", {
                  class: "ghost-btn sm danger", type: "button",
                  onclick: async () => {
                    try { await api.gpuCancel(job.id, { unwatch_only: false }); await refresh(true); }
                    catch (err) { ctx.toast?.(err.message, "err"); }
                  },
                }, icon("ban", "sm"), t("tasks.gpu.cancel_remote")));
              }
            } else {
              actionBtns.push(h("button", {
                class: "ghost-btn sm danger", type: "button",
                onclick: async () => {
                  try { await api.gpuCancel(job.id); await refresh(true); }
                  catch (err) { ctx.toast?.(err.message, "err"); }
                },
              }, icon("ban", "sm"), t("action.cancel")));
            }
          }
          list.appendChild(h("div", { class: "task-gpu-job", "data-queue-job": job.id, "data-execution-mode": job.execution_mode || "managed" },
            h("div", null,
              h("div", { class: "task-gpu-job-title" },
                h("b", null, task?.title || job.task || job.job),
                ...badges.map((b) => h("span", { class: `pill task-gpu-job-badge ${b.kind === "provider" ? "accent" : ""}`.trim() }, b.rawLabel || t(b.labelKey)))),
              h("div", { class: "physics-hint" }, metaParts.join(" · ")),
              job.status_detail ? h("div", { class: "physics-hint task-gpu-job-detail" }, job.status_detail) : null),
            h("div", { class: "row tight" },
              h("span", { class: `pill ${job.status === "running" ? "ok" : "warn"}` }, gpuJobStatus(job.status)),
              done ? h("span", { class: "pill warn" }, t("tasks.gpu.task_done")) : null,
              ...actionBtns)));
        }
        body.appendChild(list);
      }
    }
  }
  if (host) host.update = data => {
    if (host.occupiedOnly != null) occupiedOnly = Boolean(host.occupiedOnly);
    render(data);
    lastData = data;
    host.painted?.();
    stamp.textContent = data.checked_at ? t("tasks.gpu.checked", { time: relativeTime(data.checked_at) }) : t("tasks.gpu.probe");
  };
  else if (!gpuTimer) gpuTimer = setInterval(() => refresh(false), 15000);
  setTimeout(() => { if (!host || !lastData) refresh(false, true); }, 0);
  return panel;
}

function gpuJobStatus(status) {
  const key = `tasks.gpu.status.${status}`;
  const label = t(key);
  return label === key ? status : label;
}
