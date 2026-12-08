// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Personal › Session alerts: the person's switches for "a session
// finished", "a session stopped with an error" and "a session waits on your
// answer" (saved on the server per
// person, so the web page, the desktop app and the phone app follow them).
// The browser's permission for system notifications belongs to this device:
// Settings › This device › This browser (systemNotificationsPanel).
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { toast } from "./components.js";
import { noticePrefs } from "./session-notices-model.js";
import {
  refreshSessionNotices, requestSystemNotifications, sessionNotices, setSessionNoticePrefs, systemNotificationState,
} from "./session-notices.js";

/** The browser's permission for system notifications (this device). */
export function systemNotificationsPanel() {
  const line = h("div", { class: "settings-list session-notice-browser" });
  const paint = () => {
    clear(line);
    const state = systemNotificationState();
    const control = state === "default"
      ? h("button", {
        class: "btn sm primary", type: "button",
        onclick: async () => { await requestSystemNotifications(); paint(); },
      }, t("settings.notify.browser_allow"))
      : h("span", { class: `pill ${state === "granted" ? "ok" : "warn"}` },
        t(`settings.notify.browser_${state}`));
    line.append(h("div", { class: "settings-row" },
      h("div", { class: "settings-row-main" },
        h("div", { class: "settings-row-title" }, t("settings.notify.browser")),
        h("div", { class: "settings-row-desc" }, t("settings.notify.browser_hint"))),
      h("div", { class: "settings-row-control" }, control)));
  };
  paint();
  return h("section", { class: "panel settings-panel", "data-notify-permission": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.notify.browser_title"))),
    line);
}

export function sessionNoticesPanel(ctx) {
  const prefs = { ...sessionNotices(ctx).prefs };
  const toggles = {};
  const toggle = (key) => {
    const input = h("input", {
      type: "checkbox", checked: prefs[key], "data-session-notice": key,
      onchange: async (event) => {
        const on = event.target.checked;
        const patch = { [key]: on };
        if (key === "show_done_unread" && on) patch.done_unread = true;
        if (key === "done_unread" && !on) patch.show_done_unread = false;
        input.disabled = true;
        try {
          const saved = await setSessionNoticePrefs(ctx, patch);
          showSaved(saved);
          window.dispatchEvent(new CustomEvent("ark:session-prefs-changed", { detail: saved }));
          ctx.syncNeedsBadge?.();
          toast(t("settings.pref_saved"), "ok");
        } catch (err) {
          event.target.checked = !on;
          toast(err.message, "err");
        } finally {
          input.disabled = false;
        }
      },
    });
    toggles[key] = input;
    return h("label", { class: "settings-toggle-row session-notice-toggle" }, input,
      h("div", { class: "settings-toggle-copy" },
        h("span", { class: "settings-toggle-title" }, t(`settings.notify.${key}`)),
        h("span", { class: "settings-toggle-desc" }, t(`settings.notify.${key}_hint`))));
  };
  // The switches as saved (another device may have changed them).  Without
  // an open project the server still answers them (the list is empty).
  const showSaved = (saved) => {
    for (const [key, input] of Object.entries(toggles)) input.checked = Boolean(saved[key]);
    Object.assign(prefs, saved);
  };
  const pending = refreshSessionNotices(ctx);
  if (pending) pending.then(() => showSaved(sessionNotices(ctx).prefs));
  else api.sessionNotices().then((data) => showSaved(noticePrefs(data))).catch(() => {});
  return h("section", { class: "panel settings-panel", "data-session-notices": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.notify.title"))),
    h("p", { class: "settings-lead" }, t("settings.notify.lead")),
    h("div", { class: "settings-list" },
      toggle("done_unread"),
      toggle("show_done_unread"),
      toggle("done"),
      toggle("error"),
      toggle("waiting")));
}
