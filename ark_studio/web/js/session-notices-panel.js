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
  const line = h("div", { class: "session-notice-browser" });
  const paint = () => {
    clear(line);
    const state = systemNotificationState();
    line.append(h("span", null, t("settings.notify.browser")));
    if (state === "default") {
      line.append(h("button", {
        class: "btn sm", type: "button",
        onclick: async () => { await requestSystemNotifications(); paint(); },
      }, t("settings.notify.browser_allow")));
    } else {
      line.append(h("span", { class: `pill ${state === "granted" ? "ok" : "warn"}` },
        t(`settings.notify.browser_${state}`)));
    }
    line.append(h("p", { class: "muted small" }, t("settings.notify.browser_hint")));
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
        input.disabled = true;
        try {
          const saved = await setSessionNoticePrefs(ctx, { [key]: on });
          Object.assign(prefs, saved);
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
    return h("div", null,
      h("label", { class: "display-toggle session-notice-toggle" }, input, h("span", null, t(`settings.notify.${key}`))),
      h("p", { class: "muted small" }, t(`settings.notify.${key}_hint`)));
  };
  // The switches as saved (another device may have changed them).  Without
  // an open project the server still answers them (the list is empty).
  const showSaved = (saved) => {
    for (const [key, input] of Object.entries(toggles)) input.checked = saved[key];
    Object.assign(prefs, saved);
  };
  const pending = refreshSessionNotices(ctx);
  if (pending) pending.then(() => showSaved(sessionNotices(ctx).prefs));
  else api.sessionNotices().then((data) => showSaved(noticePrefs(data))).catch(() => {});
  return h("section", { class: "panel settings-panel", "data-session-notices": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.notify.title"))),
    h("p", { class: "muted small" }, t("settings.notify.lead")),
    toggle("done"),
    toggle("error"),
    toggle("waiting"));
}
