// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Context menu item builders for Agents, GPU, and Devices home widgets.
import { t } from "../i18n.js";
import {
  CURVE_WINDOWS, normalizeTokenCurveGroup, widgetDef,
} from "../home-widgets-model.js";
import { tokenSeriesSessionId } from "../token-series-session.js";
import { copyWithToast } from "./widget-shared.js";

// --------------------------------------------------------- Context Menu Builders
export function buildAgentBoardMenuItems({
  variant,
  curveWindow,
  curveGroup,
  allowProject,
  showGrid,
  smoothCurve = true,
  onSelectWindow,
  onSwitchCurveGroup,
  onSwitchVariant,
  onToggleGrid,
  onToggleSmooth,
  onRefresh,
}) {
  const groupModes = allowProject ? ["all", "provider", "model", "project"] : ["all", "provider", "model"];
  const def = widgetDef("agents");
  return [
    { heading: t("home.widget.menu.curve_window") },
    ...CURVE_WINDOWS.map((win) => ({
      id: `curve-window:${win}`,
      label: t(`home.widget.curve_window.${win}`),
      checked: curveWindow === win,
      onClick: () => onSelectWindow?.(win),
    })),
    { separator: true },
    { heading: t("home.widget.menu.curve_group") },
    ...groupModes.map((g) => ({
      id: `curve-group:${g}`,
      label: t(`home.widget.curve_group.${g}`),
      checked: curveGroup === g,
      onClick: () => {
        if (variant !== "token-curve") onSwitchVariant?.("token-curve");
        onSwitchCurveGroup?.(g);
      },
    })),
    { separator: true },
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `agent-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    {
      id: "curve-grid-toggle",
      label: t("home.widget.menu.show_grid"),
      checked: Boolean(showGrid),
      onClick: () => onToggleGrid?.(!showGrid),
    },
    {
      id: "curve-smooth-toggle",
      label: t("home.widget.menu.smooth_curve"),
      checked: Boolean(smoothCurve),
      onClick: () => onToggleSmooth?.(!smoothCurve),
    },
    {
      id: "agents-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ];
}

export function buildAgentItemMenuItems(ctx, item, boardMenuItems, { onOpenSession }) {
  const sessionId = tokenSeriesSessionId(item);
  return [
    {
      id: "agent-open-session",
      label: t("home.widget.menu.open_session"),
      icon: "external",
      onClick: () => onOpenSession?.(sessionId, item),
    },
    {
      id: "agent-copy-id",
      label: t("home.widget.menu.copy_session_id"),
      icon: "copy",
      hint: sessionId,
      onClick: () => copyWithToast(ctx, sessionId, t("home.widget.toast.copied_session_id")),
    },
    { separator: true },
    ...boardMenuItems,
  ];
}

export function buildGpuBoardMenuItems({ variant, gpuFilter, onSwitchVariant, onSelectGpuFilter, onOpenGpu, onRefresh }) {
  const def = widgetDef("gpu");
  return [
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `gpu-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    { heading: t("home.widget.menu.gpu_filter") },
    {
      id: "gpu-filter:all",
      label: t("home.widget.menu.gpu_filter_all"),
      checked: gpuFilter === "all",
      onClick: () => onSelectGpuFilter?.("all"),
    },
    {
      id: "gpu-filter:free",
      label: t("home.widget.menu.gpu_filter_free"),
      checked: gpuFilter === "free",
      onClick: () => onSelectGpuFilter?.("free"),
    },
    {
      id: "gpu-filter:running",
      label: t("home.widget.menu.gpu_filter_running"),
      checked: gpuFilter === "running",
      onClick: () => onSelectGpuFilter?.("running"),
    },
    { separator: true },
    onOpenGpu ? {
      id: "gpu-open-page",
      label: t("home.widget.menu.open_gpu_page"),
      icon: "cpu",
      onClick: () => onOpenGpu?.(),
    } : null,
    {
      id: "gpu-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ].filter(Boolean);
}

export function buildGpuServerMenuItems(ctx, srv, boardMenuItems, { onOpenGpu }) {
  const srvName = srv.name || srv.id || "GPU";
  const slots = srv.slots || [];
  const total = srv.total_gpus || slots.length;
  const freeN = srv.free_gpus ?? slots.filter((s) => s.free).length;
  const statusSummary = `${srvName}: ${freeN}/${total} free (util ${srv.avg_util_pct || 0}%, mem ${srv.avg_mem_pct || 0}%)`;
  return [
    {
      id: "gpu-copy-server",
      label: t("home.widget.menu.copy_server_name"),
      icon: "copy",
      hint: srvName,
      onClick: () => copyWithToast(ctx, srvName, t("home.widget.toast.copied_server_name")),
    },
    {
      id: "gpu-copy-status",
      label: t("home.widget.menu.copy_gpu_status"),
      icon: "copy",
      onClick: () => copyWithToast(ctx, statusSummary, t("home.widget.toast.copied_gpu_status")),
    },
    onOpenGpu ? {
      id: "gpu-item-open-page",
      label: t("home.widget.menu.open_gpu_page"),
      icon: "cpu",
      onClick: () => onOpenGpu?.(),
    } : null,
    { separator: true },
    ...boardMenuItems,
  ].filter(Boolean);
}

export function buildDevicesBoardMenuItems({ variant, hideOffline, onSwitchVariant, onToggleHideOffline, onOpenDeviceSettings, onRefresh }) {
  const def = widgetDef("devices");
  return [
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `devices-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    {
      id: "devices-hide-offline",
      label: t("home.widget.menu.hide_offline_devices"),
      checked: Boolean(hideOffline),
      onClick: () => onToggleHideOffline?.(!hideOffline),
    },
    { separator: true },
    onOpenDeviceSettings ? {
      id: "devices-open-settings",
      label: t("home.widget.menu.open_device_settings"),
      icon: "globe",
      onClick: () => onOpenDeviceSettings?.(),
    } : null,
    {
      id: "devices-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ].filter(Boolean);
}

export function buildDeviceItemMenuItems(ctx, device, resolved, boardMenuItems, { onRenameDevice, onRestoreDevice, onOpenDeviceSettings }) {
  const copyVal = resolved.label && device.id && resolved.label !== device.id
    ? `${resolved.label} (${device.id})`
    : (resolved.label || device.id);
  return [
    {
      id: "device-rename",
      label: t("home.widget.menu.rename_device"),
      icon: "edit",
      onClick: () => onRenameDevice?.(device, resolved),
    },
    resolved.hasAlias ? {
      id: "device-restore-name",
      label: t("home.widget.menu.restore_device_name"),
      icon: "refresh",
      hint: resolved.defaultLabel,
      onClick: () => onRestoreDevice?.(device, resolved),
    } : null,
    {
      id: "device-copy-info",
      label: t("home.widget.menu.copy_device_info"),
      icon: "copy",
      onClick: () => copyWithToast(ctx, copyVal, t("home.widget.toast.copied_device_info")),
    },
    onOpenDeviceSettings ? {
      id: "device-open-settings",
      label: t("home.widget.menu.open_device_settings"),
      icon: "globe",
      onClick: () => onOpenDeviceSettings?.(),
    } : null,
    { separator: true },
    ...boardMenuItems,
  ].filter(Boolean);
}

