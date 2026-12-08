// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Rename this device" and "Rename session" from wherever a device or a
// session is shown (Home, Board support deck, Resources graph, Settings ›
// Project › Resources).  A device name lives in the person's own setup
// layer (POST setup/host with the device's setup id); a session title is
// PATCH /api/agent-sessions/<id> (session-stream.js keeps open views in
// step).
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { openModal } from "./components.js";
import { renameAgentSession } from "./session-stream.js";

/** Fired on window after a device was renamed: { hostId, label }. */
export const DEVICE_RENAMED = "ark:device-renamed";

function toast(ctx, message, kind) {
  if (ctx?.toast) ctx.toast(message, kind);
}

/**
 * The rename dialog of Settings › Project › Resources "Rename machine".
 * `hostId` "" names the device asking.  `onDone(result)` gets the setup
 * reply.
 */
export function openRenameDevice(ctx, { hostId = "", label = "", title = "", onDone = null } = {}) {
  const input = h("input", { class: "input", maxlength: 60, value: label || "", "aria-label": t("setupres.host_label") });
  openModal({
    title: title || t("device.rename_title"),
    body: h("div", { class: "stack" }, h("p", { class: "settings-lead" }, t(hostId ? "device.rename_lead" : "setupres.host_lead")), input),
    enterConfirm: true,
    actions: [{ spacer: true }, { label: t("action.cancel"), ghost: true }, {
      label: t("setupres.save"), primary: true,
      onClick: async () => {
        const name = input.value.trim();
        if (!name) { input.focus(); return false; }
        try {
          const result = await api.setupAction("host", hostId ? { label: name, id: hostId } : { label: name });
          try { window.dispatchEvent(new CustomEvent(DEVICE_RENAMED, { detail: { hostId, label: name } })); } catch { /* no DOM */ }
          onDone?.(result);
        } catch (err) {
          toast(ctx, err.message, "err");
          return false;
        }
        return true;
      },
    }],
  });
  requestAnimationFrame(() => { input.focus(); input.select(); });
}

/** Context menu item "Rename this device" (null without a setup id). */
export function renameDeviceItem(ctx, { hostId = "", label = "", onDone = null } = {}) {
  if (!hostId) return null;
  return { label: t("device.rename_menu"), icon: "edit", onClick: () => openRenameDevice(ctx, { hostId, label, onDone }) };
}

/** The session rename as a dialog, for rows that have no inline title editor. */
export function openRenameSession(ctx, { id, title = "", project = "", onDone = null } = {}) {
  const input = h("input", { class: "input", maxlength: 200, value: title || "", "aria-label": t("session.menu.rename_session") });
  openModal({
    title: t("session.menu.rename_session"),
    body: h("div", { class: "stack" }, input),
    enterConfirm: true,
    actions: [{ spacer: true }, { label: t("action.cancel"), ghost: true }, {
      label: t("setupres.save"), primary: true,
      onClick: async () => {
        const name = input.value.trim();
        if (!name) { input.focus(); return false; }
        if (name === title) return true;
        try {
          const session = await renameAgentSession(id, name, { project: project || ctx?.S?.project?.id || "" });
          onDone?.(session);
        } catch (err) {
          toast(ctx, err.message, "err");
          return false;
        }
        return true;
      },
    }],
  });
  requestAnimationFrame(() => { input.focus(); input.select(); });
}

/** Context menu item "Rename session" (null without an id). */
export function renameSessionItem(ctx, { id = "", title = "", project = "", onDone = null } = {}) {
  if (!id) return null;
  return { label: t("session.menu.rename_session"), icon: "edit", onClick: () => openRenameSession(ctx, { id, title, project, onDone }) };
}
