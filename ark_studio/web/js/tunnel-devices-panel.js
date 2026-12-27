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
import { tunnelConnectCommand, normalizePreferredDevices, visibleWorkerOptions } from "./deploy-command-model.js";

export { tunnelConnectCommand, normalizePreferredDevices, visibleWorkerOptions };

/**
 * Render a soft multi-select preferred device picker (chip toggles).
 * Works cleanly even when devices are offline or empty, and clarifies that
 * unattached agents can still access all authorized devices.
 */
export function renderPreferredDevicesPicker({ devices = [], selected = [], onChange = null, busy = false } = {}) {
  const selectedSet = new Set(normalizePreferredDevices(selected));
  const list = Array.isArray(devices) ? devices : [];
  const chips = list.map((d) => {
    const on = selectedSet.has(d.id);
    const gpuCount = d.telemetry?.gpus?.length || (d.capabilities?.has_gpu ? 1 : 0);
    const meta = [d.os || "?", d.arch || "", gpuCount ? `GPU×${gpuCount}` : "", d.scope && d.scope !== "personal" ? d.scope : ""]
      .filter(Boolean).join(" · ");
    return h("button", {
      type: "button",
      class: `btn sm ${on ? "primary" : "ghost"} device-pref-chip`,
      "aria-pressed": String(on),
      "data-preferred-device": d.id,
      disabled: busy,
      title: `${d.id} (${d.online ? t("tasks.launcher.worker_state_online") : t("tasks.launcher.worker_state_offline")})`,
      onclick: () => {
        const next = new Set(selectedSet);
        if (next.has(d.id)) next.delete(d.id);
        else next.add(d.id);
        onChange?.([...next]);
      },
    },
    h("span", { class: `device-dot ${d.online ? "is-online" : "is-offline"}` }),
    h("span", null, d.name || d.id),
    meta ? h("span", { class: "muted small" }, ` (${meta})`) : null);
  });

  return h("div", { class: "device-pref-box", "data-preferred-devices-picker": "1" },
    h("div", { class: "row tight wrap" },
      ...(chips.length ? chips : [h("span", { class: "muted small" }, t("devices.none_connected"))])),
    h("div", { class: "muted small device-pref-hint" }, t("devices.preferred_hint")));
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
    for (const d of devices) {
      const caps = Array.isArray(d.capabilities_list) ? d.capabilities_list : [];
      const gpuCount = d.telemetry?.gpus?.length || 0;
      const metaParts = [
        `${d.os || "?"}/${d.arch || "?"}`,
        d.root_name ? d.root_name : "",
        d.client_version ? `v${String(d.client_version).replace(/^v/, "")}` : "",
        typeof d.synced_files === "number" ? t("devices.meta_files", { n: d.synced_files }) : "",
        d.last_seen_at ? t("devices.meta_last_seen", { when: relativeTime(d.last_seen_at) }) : "",
        gpuCount ? `${gpuCount} GPU` : "",
        !compact && caps.length ? caps.join(", ") : "",
      ].filter(Boolean);
      const forgetBtn = !d.online ? h("button", {
        class: "ghost-btn sm",
        type: "button",
        "data-forget-device": d.id,
        onclick: async () => {
          try {
            await api.deleteDevice(d.id);
            devices = devices.filter((x) => x.id !== d.id);
            renderRows();
            toast(t("devices.forgotten"), "ok");
          } catch (err) {
            toast(err?.message || String(err), "err");
          }
        },
      }, t("devices.forget")) : null;

      listHost.appendChild(h("div", { class: "tunnel-device-row", "data-device-id": d.id },
        h("div", { class: "tunnel-device-main" },
          h("div", { class: "tunnel-device-title" },
            h("span", { class: `device-dot ${d.online ? "is-online" : "is-offline"}`, "aria-hidden": "true" }),
            h("strong", null, d.name || d.id),
            h("span", { class: `pill ${d.online ? "ok" : ""}`.trim() },
              t(d.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")),
            h("code", { class: "small muted" }, d.id)),
          h("div", { class: "tunnel-device-meta" }, metaParts.join(" · "))),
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
