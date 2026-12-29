// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Layer 2B GPU & Layer 2C Devices home widgets.
import { h, relativeTime } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import {
  filterDevicesList, filterGpuServers, resolveDeviceLabel,
} from "../home-widgets-model.js";
import {
  deviceKindLabel, deviceStateLabel, deviceStateTone, fmtCount, fmtGpuMemGb,
  gpuJobStateLabel, gpuLoadBarColor, openDeckMenu, renderDeckMoreButton,
  statusDotClass, variantSwitcher,
} from "./widget-shared.js";
import {
  buildDeviceItemMenuItems, buildDevicesBoardMenuItems, buildGpuBoardMenuItems, buildGpuServerMenuItems,
} from "./widget-menus.js";

// --------------------------------------------------------- Layer 2B: GPU
export function renderGpuQueueList(pulse, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  gpuFilter = "all",
  onSelectGpuFilter,
  onOpenGpu,
  onOpenUnit,
  gpuBoardMenuItems,
}) {
  const gp = pulse.gpu;
  const allItems = gp.items || [];
  let items = allItems;
  if (gpuFilter === "running") {
    items = allItems.filter((j) => {
      const st = String(j.status || "").toLowerCase();
      return st === "running" || st === "starting";
    });
  } else if (gpuFilter === "free") {
    const freeServerNames = new Set(
      filterGpuServers(gp.servers || [], "free").map((s) => String(s.name || s.id || "").toLowerCase())
    );
    if (freeServerNames.size > 0) {
      items = allItems.filter((j) => !j.server_name || freeServerNames.has(String(j.server_name).toLowerCase()));
    } else if ((gp.servers || []).length > 0) {
      items = [];
    }
  }

  if (!items.length) {
    if (gpuFilter !== "all" && allItems.length > 0) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_idle") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const srvByName = new Map((gp.servers || []).map((s) => [String(s.name || s.id || "").toLowerCase(), s]));
  const limit = rowLimit || (compact ? 3 : 8);
  return h("div", { class: "hw-list" },
    ...items.slice(0, limit).map((job) => {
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
      const matchedSrv = job.server_name
        ? (srvByName.get(String(job.server_name).toLowerCase()) || { id: job.server_name, name: job.server_name, slots: [], free_gpus: 0, total_gpus: job.gpus || 0 })
        : null;
      return h("div", {
        class: `hw-row hw-gpu-row state-${dotCls}`,
        role: "button",
        tabindex: "0",
        dataset: { jobId: job.id, status: job.status, serverName: job.server_name || "" },
        title: [primaryTitle, job.command_summary, placeParts.join(" · ")].filter(Boolean).join("\n"),
        onclick: () => onOpenGpu?.(job),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenGpu?.(job); } },
        oncontextmenu: matchedSrv
          ? (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, matchedSrv, gpuBoardMenuItems(), { onOpenGpu }))
          : undefined,
      },
        h("span", { class: `hw-dot ${dotCls}`, title: gpuJobStateLabel(job.status) }),
        h("div", { class: "hw-row-main" },
          h("div", { class: "hw-row-top" },
            h("span", { class: "hw-row-title", title: primaryTitle }, primaryTitle),
            job.project_name ? h("span", { class: "hw-proj-chip", title: job.project_name }, job.project_name) : null,
            job.task_ref ? h("button", {
              class: "hw-uid-chip", type: "button",
              title: job.task_title ? `${job.task_ref} · ${job.task_title}` : job.task_ref,
              onclick: (e) => { e.stopPropagation(); onOpenUnit?.(job.task_ref, job); },
            }, job.task_ref) : null),
          h("div", { class: "hw-row-meta muted" },
            h("span", { class: `hw-state-tag tone-${dotCls}` }, gpuJobStateLabel(job.status)),
            metaText ? h("span", null, ` · ${metaText}`) : null)),
        job.updated_at ? h("span", { class: "hw-row-time muted" }, relativeTime(job.updated_at)) : null);
    }),
    mobileDeck ? renderDeckMoreButton(items.length, limit, onOpenGpu) : null);
}

export function selectGpuDisplayServers(gp, { activeFallback = false, gpuFilter = "all" } = {}) {
  const activeServerNames = new Set(
    (gp.items || [])
      .filter((j) => {
        const st = String(j.status || "").toLowerCase();
        return st === "running" || st === "starting";
      })
      .map((j) => String(j.server_name || j.server || "").toLowerCase())
      .filter(Boolean)
  );
  const rawServers = gp.servers || [];
  const servers = filterGpuServers(rawServers, gpuFilter, { activeServerNames });
  const filteredOut = gpuFilter !== "all" && rawServers.length > 0 && servers.length === 0;
  if (gpuFilter === "free") {
    const entries = servers.map((srv) => ({
      srv,
      slots: (srv.slots || []).length ? srv.slots : [],
      isOurs: Boolean(srv.occupied_by_us || (srv.ours_gpus || 0) > 0),
    })).filter((x) => x.slots.length > 0);
    return { entries, showingOurs: entries.some((x) => x.isOurs), filteredOut };
  }
  const ours = [];
  for (const srv of servers) {
    const oursSlots = (srv.slots || []).filter((s) => s.ours);
    if (oursSlots.length) ours.push({ srv, slots: oursSlots, isOurs: true });
  }
  if (ours.length) return { entries: ours, showingOurs: true, filteredOut };
  if (activeFallback) {
    const busy = [];
    for (const srv of servers) {
      const busySlots = (srv.slots || []).filter((s) => !s.free);
      if (busySlots.length) busy.push({ srv, slots: busySlots, isOurs: false });
    }
    if (busy.length) return { entries: busy, showingOurs: false, filteredOut };
  }
  const all = [];
  for (const srv of servers) {
    const slots = srv.slots || [];
    if (slots.length) all.push({ srv, slots, isOurs: false });
  }
  return { entries: all, showingOurs: false, filteredOut };
}

export function gpuSlotTileClass(slot) {
  if (slot.ours) return "ours";
  if (slot.state === "busy") return "hot";
  return slot.free ? "free" : "busy";
}

export function renderGpuLoadBars(pulse, { ctx, compact, gpuFilter = "all", onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems }) {
  const gp = pulse.gpu;
  const { entries, showingOurs, filteredOut } = selectGpuDisplayServers(gp, { activeFallback: true, gpuFilter });
  if (!entries.length) {
    if (filteredOut) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_no_probe") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const flatSlots = entries.flatMap((x) => x.slots);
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
        showingOurs ? h("span", { class: "hw-swatch-item" }, h("i", { class: "hw-swatch ours" }), t("home.widget.gpu_ours")) : null)),
    h("div", { class: "hw-gpu-bar-servers" }, entries.slice(0, compact ? 2 : 6).map(({ srv, slots, isOurs }) => h("div", {
      class: `hw-gpu-bar-srv ${isOurs ? "is-ours" : ""}`.trim(),
      dataset: { serverName: srv.name || srv.id },
      oncontextmenu: (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, srv, gpuBoardMenuItems(), { onOpenGpu })),
    },
      h("div", { class: "hw-slot-srv-head" },
        h("span", { class: "hw-slot-srv-name" },
          srv.name || srv.id,
          isOurs ? h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length })) : null),
        h("span", { class: "muted" }, isOurs
          ? t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length })
          : t("home.widget.gpu_free_ratio", { f: srv.free_gpus ?? slots.filter((s) => s.free).length, t: srv.total_gpus || slots.length }))),
      h("div", { class: `hw-gpu-chip-grid ${slots.length === 1 ? "is-single" : ""}`.trim() }, slots.map((slot) => {
        const memTxt = fmtGpuMemGb(slot.mem_used_mb, slot.mem_total_mb) || `${slot.mem_pct}%`;
        const taskLabel = slot.tasks?.[0] || "";
        const tip = [
          `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""}`,
          `UTIL ${slot.util_pct}%${slot.own_util_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%)` : ""}`,
          `MEM ${slot.mem_pct}% (${memTxt})${slot.own_mem_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_mem_pct}%)` : ""}`,
          taskLabel ? `${t("home.widget.gpu_ours")}: ${slot.tasks.join(", ")}` : "",
        ].filter(Boolean).join(" · ");
        return h("div", { class: `hw-gpu-mini-card ${slot.ours ? "is-ours" : ""}`.trim(), title: tip },
          h("div", { class: "hw-gpu-mini-head" },
            h("b", null, `G${slot.index}`),
            h("span", { class: "muted" }, `${slot.util_pct}% · ${memTxt}`)),
          meter(slot.util_estimated ? "U~" : "U", slot.util_pct, slot.own_util_pct),
          meter("M", slot.mem_pct, slot.own_mem_pct),
          taskLabel ? h("div", { class: "hw-gpu-mini-task", title: taskLabel }, taskLabel) : null);
      }))))));
}

export function renderGpuSlots(pulse, { ctx, compact, gpuFilter = "all", onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems }) {
  const gp = pulse.gpu;
  const { entries, filteredOut } = selectGpuDisplayServers(gp, { activeFallback: false, gpuFilter });
  if (!entries.length) {
    if (filteredOut) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_no_probe") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  return h("div", { class: "hw-slot-servers" }, entries.slice(0, compact ? 2 : 6).map(({ srv, slots, isOurs }) => h("button", {
    class: `hw-slot-server ${isOurs ? "is-ours" : ""}`.trim(),
    type: "button",
    dataset: { serverName: srv.name || srv.id },
    onclick: () => onOpenGpu?.(),
    oncontextmenu: (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, srv, gpuBoardMenuItems(), { onOpenGpu })),
  },
    h("div", { class: "hw-slot-srv-head" },
      h("span", { class: "hw-slot-srv-name" },
        srv.name || srv.id,
        isOurs ? h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length })) : null),
      h("span", { class: "muted" }, isOurs
        ? t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length })
        : t("home.widget.gpu_free_ratio", { f: srv.free_gpus ?? slots.filter((s) => s.free).length, t: srv.total_gpus || slots.length }))),
    h("div", { class: "hw-slot-grid" }, slots.map((slot) => {
      const taskLabel = slot.tasks?.[0] || "";
      const ownInfo = slot.own_util_pct > 0 || slot.own_mem_pct > 0
        ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%/${slot.own_mem_pct}%)`
        : "";
      return h("span", {
        class: `hw-slot-tile ${gpuSlotTileClass(slot)}`,
        title: `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""} · ${slot.util_pct}% util · ${slot.mem_pct}% mem${ownInfo}${taskLabel ? ` · ${slot.tasks.join(", ")}` : ""}`, // i18n-ignore: technical GPU telemetry tooltip
      },
        `G${slot.index}`,
        h("small", { class: "hw-slot-pct" }, `${slot.util_pct}%`),
        taskLabel ? h("small", { class: "hw-slot-task" }, taskLabel) : null);
    })))));
}

export function renderGpuWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  gpuFilter = "all",
  onSelectGpuFilter,
  onOpenGpu,
  onOpenUnit,
  onSwitchVariant,
  onRefresh,
}) {
  const gp = pulse.gpu;
  const gpuBoardMenuItems = () => buildGpuBoardMenuItems({
    variant,
    gpuFilter,
    onSwitchVariant,
    onSelectGpuFilter,
    onOpenGpu,
    onRefresh,
  });
  const badgeText = gp.ours_gpus > 0
    ? t("home.widget.gpu_sum_ours", { r: gp.running, q: gp.queued, n: gp.ours_gpus })
    : (gp.total_gpus != null && gp.total_gpus > 0 && gp.free_gpus != null)
      ? t("home.widget.gpu_sum_slots", { r: gp.running, q: gp.queued, f: gp.free_gpus, t: gp.total_gpus })
      : t("home.widget.gpu_sum", { r: gp.running, q: gp.queued });
  const body = variant === "gpu-curve"
    ? renderGpuLoadBars(pulse, { ctx, compact, gpuFilter, onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems })
    : variant === "gpu-slots"
      ? renderGpuSlots(pulse, { ctx, compact, gpuFilter, onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems })
      : renderGpuQueueList(pulse, { ctx, compact, rowLimit, mobileDeck, gpuFilter, onSelectGpuFilter, onOpenGpu, onOpenUnit, gpuBoardMenuItems });

  return h("div", {
    class: "hw-card hw-gpu-card",
    dataset: { widget: "gpu", variant, gpuFilter },
    oncontextmenu: (e) => openDeckMenu(e, gpuBoardMenuItems()),
  },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("cpu", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.gpu")),
        h("span", { class: `hw-count-pill ${gp.failed ? "bad" : gp.running ? "ok" : ""}`.trim(), title: badgeText }, badgeText)),
      variantSwitcher("gpu", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Layer 2C: Devices
export function renderDevicesWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  deviceAliases = {},
  hideOffline = false,
  onToggleHideOffline,
  onRenameDevice,
  onRestoreDevice,
  onOpenDevices,
  onOpenDeviceSettings,
  onSwitchVariant,
  onRefresh,
}) {
  const dev = pulse.devices || { online: 0, stale: 0, offline: 0, unknown: 0, workers: 0, total: 0, items: [] };
  const allItems = dev.items || [];
  const items = filterDevicesList(allItems, { hideOffline });
  const openSettings = onOpenDeviceSettings || onOpenDevices;
  const devicesBoardMenuItems = () => buildDevicesBoardMenuItems({
    variant,
    hideOffline,
    onSwitchVariant,
    onToggleHideOffline,
    onOpenDeviceSettings: openSettings,
    onRefresh,
  });
  const badgeText = dev.workers > 0
    ? t("home.widget.devices_sum_workers", { on: dev.online, tot: dev.total, w: dev.workers })
    : t("home.widget.devices_sum", { on: dev.online, tot: dev.total });

  let body;
  if (!items.length) {
    if (hideOffline && allItems.length > 0) {
      body = h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.devices_all_hidden")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onToggleHideOffline?.(false) }, t("home.widget.devices_show_all")));
    } else {
      body = h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.devices_empty")),
        openSettings ? h("button", { class: "btn sm ghost", type: "button", onclick: () => openSettings() }, t("home.widget.open_devices")) : null);
    }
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
        const resolved = resolveDeviceLabel(d, deviceAliases);
        return h("span", {
          class: `hw-dev-chip tone-${tone}`,
          dataset: { deviceId: d.id, aliased: resolved.hasAlias ? "1" : "0" },
          title: [resolved.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), Array.isArray(d.roots) && d.roots.length > 1 ? d.roots.join(", ") : "", d.reason].filter(Boolean).join(" · "),
          oncontextmenu: (e) => openDeckMenu(e, buildDeviceItemMenuItems(ctx, d, resolved, devicesBoardMenuItems(), {
            onRenameDevice, onRestoreDevice, onOpenDeviceSettings: openSettings,
          })),
        },
          h("span", { class: `hw-dot ${tone}` }),
          h("span", { class: "hw-dev-chip-name" }, resolved.label));
      })));
  } else {
    const limit = rowLimit || (compact ? 4 : 12);
    body = h("div", { class: "hw-list" },
      ...items.slice(0, limit).map((d) => {
        const tone = deviceStateTone(d.state);
        const resolved = resolveDeviceLabel(d, deviceAliases);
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
          dataset: { deviceId: d.id, state: d.state, kind: d.kind, aliased: resolved.hasAlias ? "1" : "0" },
          title: [resolved.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), d.owner, Array.isArray(d.roots) && d.roots.length > 1 ? d.roots.join(", ") : "", d.reason].filter(Boolean).join(" · "),
          onclick: () => onOpenDevices?.(),
          onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenDevices?.(); } },
          oncontextmenu: (e) => openDeckMenu(e, buildDeviceItemMenuItems(ctx, d, resolved, devicesBoardMenuItems(), {
            onRenameDevice, onRestoreDevice, onOpenDeviceSettings: openSettings,
          })),
        },
          h("span", { class: `hw-dot ${tone}`, title: deviceStateLabel(d.state) }),
          h("div", { class: "hw-row-main" },
            h("div", { class: "hw-row-top" },
              h("span", { class: "hw-row-title", title: resolved.label }, resolved.label),
              h("span", { class: `hw-uid-chip hw-dev-kind kind-${d.kind}` }, deviceKindLabel(d.kind))),
            h("div", { class: "hw-row-meta muted" },
              h("span", { class: `hw-state-tag tone-${tone}` }, deviceStateLabel(d.state)),
              metrics.length ? h("span", null, ` · ${metrics.join(" · ")}`) : null)),
          d.last_seen_at ? h("span", { class: "hw-row-time muted" }, relativeTime(d.last_seen_at)) : null);
      }),
      mobileDeck ? renderDeckMoreButton(items.length, limit, onOpenDevices) : null);
  }

  return h("div", {
    class: "hw-card hw-devices-card",
    dataset: { widget: "devices", variant, hideOffline: hideOffline ? "1" : "0" },
    oncontextmenu: (e) => openDeckMenu(e, devicesBoardMenuItems()),
  },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("globe", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.devices")),
        h("span", { class: `hw-count-pill ${dev.offline ? "bad" : dev.online ? "ok" : ""}`.trim(), title: badgeText }, badgeText)),
      variantSwitcher("devices", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

