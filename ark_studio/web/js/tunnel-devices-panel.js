// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified external tunnel device list & soft session affinity picker (T-0929).
// Agents can access all authorized external devices by default without explicit
// attachment; choosing preferred devices only tells the agent the task is
// closely related to those device(s).

import { h, clear, copyText, relativeTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { toast } from "./components.js";
import { tunnelConnectCommand, normalizePreferredDevices, visibleWorkerOptions, groupTunnelDevices } from "./deploy-command-model.js";
import { hasUnrestrictedFS, renderLocalWorkerCard } from "./remote-worker-card.js";

export { tunnelConnectCommand, normalizePreferredDevices, visibleWorkerOptions, groupTunnelDevices, hasUnrestrictedFS };

/**
 * Render a soft multi-select preferred device picker (chip toggles).
 * Works cleanly even when devices are offline or empty, and clarifies that
 * unattached agents can still access all authorized devices.
 */
export function renderPreferredDevicesPicker({ devices = [], selected = [], mountedWorkerId = "", onChange = null, busy = false, compact = false, hideHintIcon = false } = {}) {
  const selectedSet = new Set(normalizePreferredDevices(selected));
  const list = groupTunnelDevices(Array.isArray(devices) ? devices : []);
  const hint = t("devices.preferred_hint");
  const chips = list.map((d) => {
    const memberIds = Array.isArray(d.member_ids) && d.member_ids.length ? d.member_ids : [d.id];
    const on = memberIds.some((id) => selectedSet.has(id));
    const isMounted = Boolean(mountedWorkerId && memberIds.includes(mountedWorkerId));
    const subClass = on ? "small" : "muted small";
    const subStyle = on ? { color: "inherit", opacity: "0.88" } : undefined;
    const gpuCount = d.telemetry?.gpus?.length || (d.capabilities?.has_gpu ? 1 : 0);
    const meta = [d.os || "?", d.arch || "", gpuCount ? `GPU×${gpuCount}` : "", d.scope && d.scope !== "personal" ? d.scope : ""]
      .filter(Boolean).join(" · ");
    const roots = (Array.isArray(d.paths) ? d.paths : []).map((p) => p?.label || p?.root_name).filter(Boolean);
    const rootList = roots.length ? roots : (Array.isArray(d.roots) ? d.roots.filter(Boolean) : []);
    const title = [
      `${d.id} (${d.online ? t("tasks.launcher.worker_state_online") : t("tasks.launcher.worker_state_offline")})`,
      isMounted ? t("session.worker.mounted_badge") : "",
      rootList.length > 1 ? rootList.join(" · ") : "",
    ].filter(Boolean).join(" — ");
    return h("button", {
      type: "button",
      class: `btn sm ${on ? "primary" : "ghost"} device-pref-chip`,
      "aria-pressed": String(on),
      "data-preferred-device": d.id,
      ...(isMounted ? { "data-mounted-worker": "1" } : {}),
      disabled: busy,
      title,
      ...(compact ? { style: { maxWidth: "100%", minWidth: "0", overflow: "hidden", justifyContent: "flex-start" } } : {}),
      onclick: () => {
        const next = new Set(selectedSet);
        if (on) {
          for (const id of memberIds) next.delete(id);
        } else {
          for (const id of memberIds) next.delete(id);
          next.add(d.id);
        }
        onChange?.([...next]);
      },
    },
    h("span", { class: `device-dot ${d.online ? "is-online" : "is-offline"}`, ...(compact ? { style: { flex: "none" } } : {}) }),
    h("span", compact ? { style: { flex: "0 1 auto", minWidth: "0", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" } } : null, d.name || d.id),
    meta ? h("span", { class: subClass, style: compact ? { ...(subStyle || {}), flex: "0 2 auto", minWidth: "0", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" } : subStyle }, ` (${meta})`) : null,
    isMounted ? h("span", { class: subClass, style: compact ? { ...(subStyle || {}), flex: "none" } : subStyle }, ` · ${t("session.worker.mounted_badge")}`) : null);
  });

  return h("div", {
    class: "device-pref-box",
    "data-preferred-devices-picker": "1",
    ...(compact ? { title: hint, "data-preferred-hint-title": hint, style: { minWidth: "0", maxWidth: "100%" } } : {}),
  },
    h("div", {
      class: "row tight wrap",
      style: compact ? { gap: "4px 6px", alignItems: "center", minWidth: "0", maxWidth: "100%" } : undefined,
    },
      ...(chips.length ? chips : [h("span", { class: "muted small" }, t("devices.none_connected"))]),
      compact && !hideHintIcon ? h("span", {
        class: "muted small",
        title: hint,
        "aria-label": hint,
        "data-preferred-hint-icon": "",
        style: { display: "inline-flex", alignItems: "center", cursor: "help", opacity: "0.75" },
      }, icon("info", "sm")) : null),
    compact ? null : h("div", { class: "muted small device-pref-hint" }, hint));
}

/**
 * Render a default-collapsed "Seamless device link" section for the active
 * session sidebar drawer (T-1158 / RG-428 #2377): preferred device chips,
 * single-line local device checkbox, and legacy mirror-mount <details>.
 */
export function renderSidebarDeviceAccessDetails({
  workers = [],
  selected = [],
  mountedWorkerId = "",
  bridge = null,
  localBridge = null,
  localBridgeBusy = false,
  open = false,
  onToggle = null,
  onPreferredChange = null,
  onOpenSettings = null,
  onToggleAllow = null,
  legacyDetails = null,
} = {}) {
  const list = Array.isArray(workers) ? workers : [];
  const onlineWorkers = list.filter((w) => w && w.online);
  const onlinePcCount = groupTunnelDevices(onlineWorkers).length;
  const selectedCount = normalizePreferredDevices(selected).length;
  const preferredBox = renderPreferredDevicesPicker({
    devices: list,
    selected,
    mountedWorkerId,
    compact: true,
    hideHintIcon: true,
    onChange: onPreferredChange,
  });
  const desktopBox = renderLocalWorkerCard({
    bridge,
    info: localBridge,
    busy: localBridgeBusy,
    onlineWorkers,
    compact: true,
    stacked: true,
    onOpenSettings,
    onToggleAllow,
  });
  const chevronEl = h("span", {
    "data-ssb-device-access-chevron": "",
    style: { display: "inline-flex", flex: "none", color: "var(--mute)" },
  }, icon(open ? "chevron" : "chevronRight", "sm"));
  return h("details", {
    class: "my-devices-adv",
    "data-ssb-device-access": "",
    open: Boolean(open),
    style: { borderTop: "1px solid var(--line-soft)", paddingTop: "5px", marginTop: "0", minWidth: "0" },
    ontoggle: (event) => {
      const next = Boolean(event?.currentTarget?.open);
      clear(chevronEl);
      chevronEl.appendChild(icon(next ? "chevron" : "chevronRight", "sm"));
      onToggle?.(next);
    },
  },
  h("summary", {
    title: t("devices.preferred_hint"),
    style: { display: "flex", alignItems: "center", gap: "5px", fontSize: "var(--fs-sm)", fontWeight: "600", cursor: "pointer", minWidth: "0", whiteSpace: "nowrap" },
  },
  chevronEl,
  h("span", null, t("session.sidebar.worker_drawer_title")),
  onlinePcCount ? h("span", { class: "ssb-worker-dot", style: { flex: "none" }, title: t("tasks.launcher.worker_online_n", { n: onlinePcCount }) }, String(onlinePcCount)) : null,
  selectedCount ? h("span", {
    class: "muted",
    "data-ssb-device-access-selected": "",
    style: { marginLeft: "auto", fontSize: "var(--fs-xs)", fontWeight: "400", flex: "none" },
  }, t("devices.preferred_selected_n", { n: selectedCount })) : null),
  h("div", {
    class: "ssb-worker-drawer",
    style: { display: "flex", flexDirection: "column", gap: "5px", paddingTop: "5px", minWidth: "0", overflow: "hidden" },
  },
  preferredBox,
  desktopBox,
  legacyDetails));
}

/**
 * Render a live management panel showing all authorized external tunnel devices
 * (online & offline persisted entries) with one-click connect command & forget action.
 */
export function tunnelDevicesListPanel(ctx, { compact = false } = {}) {
  const host = h("section", { class: compact ? "panel settings-panel my-devices-section" : "panel settings-panel", "data-tunnel-devices-panel": "1" });
  const listHost = h("div", { class: "tunnel-devices-list" });
  const origin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "https://ark.example.com";
  let devices = [];
  let loading = false;
  let mintedToken = "";

  const cmdPre = h("pre", { class: "launch-worker-cmd" });
  const syncCmd = () => { cmdPre.textContent = tunnelConnectCommand(origin, mintedToken); };
  syncCmd();

  const renderRows = () => {
    clear(listHost);
    if (loading && !devices.length) {
      listHost.appendChild(h("p", { class: "muted small" }, t("action.loading")));
      return;
    }
    if (!devices.length) {
      listHost.appendChild(h("p", { class: "muted small" }, t("devices.none_connected")));
      return;
    }
    const grouped = groupTunnelDevices(devices);
    for (const d of grouped) {
      const caps = Array.isArray(d.capabilities_list) ? d.capabilities_list : [];
      const unrestricted = hasUnrestrictedFS(d);
      const gpuCount = d.telemetry?.gpus?.length || 0;
      const metaParts = [
        `${d.os || "?"}/${d.arch || "?"}`,
        d.client_version ? `v${String(d.client_version).replace(/^v/, "")}` : "",
        typeof d.synced_files === "number" ? t("devices.meta_files", { n: d.synced_files }) : "",
        d.last_seen_at ? t("devices.meta_last_seen", { when: relativeTime(d.last_seen_at) }) : "",
        gpuCount ? `${gpuCount} GPU` : "",
        !compact && caps.length ? caps.join(", ") : "",
      ].filter(Boolean);
      const offlineIds = Array.isArray(d.offline_ids) ? d.offline_ids : [];
      const forgetLabel = offlineIds.length > 1
        ? t("devices.forget_offline_n", { n: offlineIds.length })
        : t("devices.forget");
      const forgetBtn = offlineIds.length ? h("button", {
        class: "ghost-btn sm",
        type: "button",
        "data-forget-device": offlineIds.join(","),
        onclick: async () => {
          const removed = new Set();
          let firstErr = null;
          for (const id of offlineIds) {
            try {
              await api.deleteDevice(id);
              removed.add(id);
            } catch (err) {
              if (!firstErr) firstErr = err;
            }
          }
          if (removed.size) {
            devices = devices.filter((x) => !removed.has(x.id));
            renderRows();
            toast(t("devices.forgotten"), "ok");
          }
          if (firstErr) toast(firstErr?.message || String(firstErr), "err");
        },
      }, forgetLabel) : null;

      const paths = Array.isArray(d.paths) ? d.paths : [];
      const pathChips = paths.length ? h("div", { class: "tunnel-device-paths" },
        ...paths.map((p) => {
          const stateLabel = t(p.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline");
          const tip = [p.full_path || p.label, p.ids?.join(", "), stateLabel].filter(Boolean).join(" · ");
          return h("span", {
            class: `tunnel-path-chip ${p.online ? "is-online" : "is-offline"}`,
            title: tip,
          },
          h("span", { class: `device-dot ${p.online ? "is-online" : "is-offline"}`, "aria-hidden": "true" }),
          h("span", null, p.label),
          typeof p.files === "number" ? h("span", { class: "tunnel-path-count" }, `(${p.files})`) : null);
        })) : null;

      listHost.appendChild(h("div", { class: "tunnel-device-row", "data-device-id": d.id },
        h("div", { class: "tunnel-device-main" },
          h("div", { class: "tunnel-device-title" },
            h("span", { class: `device-dot ${d.online ? "is-online" : "is-offline"}`, "aria-hidden": "true" }),
            h("strong", null, d.name || d.id),
            h("span", { class: `pill ${d.online ? "ok" : ""}`.trim() },
              t(d.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")),
            unrestricted
              ? h("span", {
                class: "pill warn device-badge-unrestricted",
                "data-unrestricted-badge": "1",
                title: t("devices.unrestricted_title"),
              }, t("devices.unrestricted_badge"))
              : null,
            d.allow_exec
              ? h("span", {
                class: "pill",
                title: t("devices.exec_ssh_title"),
              }, t("tasks.launcher.worker_exec_on"))
              : null,
            h("code", { class: "small muted" }, d.id)),
          h("div", { class: "tunnel-device-meta" }, metaParts.join(" · ")),
          pathChips),
        forgetBtn ? h("div", { class: "row tight" }, forgetBtn) : null));
    }
  };

  const refresh = async () => {
    loading = true;
    renderRows();
    try {
      const res = await api.devices();
      devices = Array.isArray(res?.devices) ? res.devices : [];
    } catch (err) {
      toast(err?.message || String(err), "err");
    } finally {
      loading = false;
      renderRows();
    }
  };

  const mintBtn = h("button", {
    class: "ghost-btn sm", type: "button",
    onclick: async () => {
      try {
        const res = await api.workerToken({ name: "tunnel" });
        mintedToken = res?.token || "";
        syncCmd();
        toast(t("session.sidebar.worker_token_ready"), "ok");
      } catch (err) {
        toast(err?.message || String(err), "err");
      }
    },
  }, t("session.sidebar.worker_mint_cmd"));
  const copyBtn = h("button", {
    class: "ghost-btn sm", type: "button",
    onclick: async () => {
      const ok = await copyText(cmdPre.textContent || "");
      toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
    },
  }, icon("copy", "sm"), t("action.copy"));
  const refreshBtn = h("button", { class: "ghost-btn sm", type: "button", onclick: refresh }, icon("refresh", "sm"), t("action.refresh"));

  host.appendChild(h("div", { class: "panel-head" },
    h("h3", null, t("devices.panel_title")),
    h("div", { class: "row tight" }, compact ? null : mintBtn, compact ? null : copyBtn, refreshBtn)));
  host.appendChild(h("p", { class: "settings-lead" }, t("devices.panel_lead")));
  host.appendChild(listHost);
  if (compact) {
    host.appendChild(h("details", { class: "my-devices-adv" },
      h("summary", null, t("devices.add_new_computer")),
      h("div", { class: "my-devices-adv-actions" }, mintBtn, copyBtn),
      cmdPre));
  } else {
    host.appendChild(cmdPre);
  }
  refresh();
  return host;
}
