// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Notices at the top of Home:
// * "ARK Studio was updated to 2.x.y" with the key changes, after the
//   desktop app's first start of a new version (local page of the app).
// * "This server was updated to 2.x.y", once per person and version, when
//   the server reports a new release version (any page but the app's local one).
// * "ARK Studio 2.x.y is available · Update / Later" on the app's local
//   Home, only when the app window does not show this notice itself (older
//   apps; newer ones show it on every page: desktop shell).
// * On a server's Home in an app that shows no notices itself (2.1.1 and
//   older), when the server's release version is newer than the app: "ARK
//   Studio 2.x.y is available" with the steps to update and the GitHub
//   release page.
// Also the download progress of "Update and restart" (watchUpdateProgress,
// updateProgressBar; used by Settings › About in about.js).
// Models: desktop-update-model.js; shared update state: update-state.js.
import { h } from "./dom-core.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { toast } from "./components.js";
import {
  loadDismissed, OLD_APP_DISMISS_KEY, oldAppNotice, progressThrottle, releaseUrl, saveDismissed, serverNotice,
  shellShowsUpdates, updateBanner, updateProgress, updatedNotice,
} from "./desktop-update-model.js";
import { appUpdateHub, latestUpdate, onUpdate, publishUpdate, refreshUpdate, watchUpdates } from "./update-state.js";
import { saveSeenServerVersion, seenServerVersion } from "./profile.js";

/** The release version the ARK server put in this page (empty for development builds). */
export function serverVersion(doc = globalThis.document) {
  return doc?.querySelector?.('meta[name="ark-version"]')?.content?.trim() || "";
}

/** The card after the app's first start of a new version (local Home, About); null when there is none. */
export function updatedNoticeCard(info, hub, { onClose = null } = {}) {
  const notice = updatedNotice(info);
  if (!notice) return null;
  const card = h("section", { class: "panel app-updated", "data-app-updated": notice.version,
    "aria-label": t("app.updated.title", { version: notice.version }) },
  h("div", { class: "app-updated-head" },
    icon("sparkles", "sm"),
    h("b", null, t("app.updated.title", { version: notice.version })),
    notice.previous ? h("span", { class: "muted small" }, t("app.updated.from", { version: notice.previous })) : null,
    h("button", { class: "btn sm ghost app-updated-close", type: "button", "data-app-updated-close": "",
      onclick: async () => {
        card.remove();
        onClose?.();
        try { publishUpdate(await hub.dismissUpdateNotice()); } catch { /* older app */ }
      } }, t("app.updated.close"))),
  notice.changes.length ? h("ul", { class: "app-updated-list" }, notice.changes.map((item) => h("li", null, item))) : null,
  h("a", { class: "app-updated-link", href: notice.url, target: "_blank", rel: "noopener noreferrer" },
    icon("external", "sm"), t("app.updated.all")));
  return card;
}

/** A placeholder that fills with the notices that apply. */
export function desktopUpdateBanner() {
  const slot = h("div", { class: "desktop-update-slot" });
  const parts = { updated: null, server: null, available: null, oldApp: null };
  const draw = () => {
    slot.replaceChildren(...Object.values(parts).filter(Boolean));
  };
  appUpdateHub().then((found) => {
    if (found?.role !== "local") showServerNotice(parts, draw);
    if (found?.role === "remote") showOldAppNotice(parts, draw);
    if (!found) return;
    const { hub, role } = found;
    const show = (info) => {
      if (role === "local" && !parts.updated) {
        parts.updated = updatedNoticeCard(info, hub, { onClose: () => { parts.updated = null; } }) || null;
      }
      if (role === "local" && !parts.available && !shellShowsUpdates()) {
        const banner = updateBanner(info, loadDismissed());
        if (banner) parts.available = availableBanner(hub, banner, () => { parts.available = null; draw(); });
      }
      draw();
    };
    // Home is re-rendered often: stop listening once this slot was shown and is gone.
    let seen = false;
    let misses = 0;
    const off = onUpdate((info) => {
      if (slot.isConnected) { seen = true; show(info); } else if (seen || ++misses > 2) off();
    });
    show(latestUpdate());
    watchUpdates({ hub });
    refreshUpdate(hub);
  }).catch(() => { /* no notices */ });
  return slot;
}

function showServerNotice(parts, draw) {
  const version = serverVersion();
  const step = serverNotice(version, seenServerVersion());
  if (step === "store") { saveSeenServerVersion(version); return; }
  if (step !== "show") return;
  const close = () => { parts.server = null; draw(); saveSeenServerVersion(version); };
  parts.server = h("section", { class: "panel server-updated", "data-server-updated": version,
    "aria-label": t("server.updated.title", { version }) },
  icon("info", "sm"),
  h("b", null, t("server.updated.title", { version })),
  h("a", { class: "server-updated-link", href: releaseUrl(version), target: "_blank", rel: "noopener noreferrer" },
    t("server.updated.changes")),
  h("button", { class: "btn sm ghost", type: "button", "data-server-updated-close": "", onclick: close }, t("app.updated.close")));
  draw();
}

function showOldAppNotice(parts, draw) {
  let dismissed = null;
  try { dismissed = localStorage.getItem(OLD_APP_DISMISS_KEY); } catch { /* storage unavailable */ }
  const notice = oldAppNotice(globalThis.window?.__ARK_DESKTOP__, serverVersion(), dismissed);
  if (!notice) return;
  const close = () => {
    parts.oldApp = null;
    draw();
    try { localStorage.setItem(OLD_APP_DISMISS_KEY, notice.version); } catch { /* storage unavailable */ }
  };
  parts.oldApp = h("section", { class: "panel desktop-update-banner", "data-desktop-old-app": notice.version,
    "aria-label": t("desktop.update.available", { version: notice.version }) },
  icon("download", "sm"),
  h("b", { class: "desktop-update-title" }, t("desktop.update.available", { version: notice.version })),
  h("span", { class: "muted desktop-update-status" }, t("desktop.update.old_app_steps", { current: notice.current })),
  h("span", { class: "desktop-update-actions" },
    h("a", { class: "btn sm primary", href: notice.url, target: "_blank", rel: "noopener noreferrer" },
      t("desktop.update.release_page")),
    h("button", { class: "btn sm ghost", type: "button", onclick: close }, t("app.updated.close"))));
  draw();
}

function availableBanner(hub, banner, onClose) {
  const status = h("span", { class: "muted desktop-update-status", role: "status" });
  const primary = h("button", { class: "btn sm primary", type: "button" },
    t(banner.action === "install" ? "desktop.update.install" : "desktop.update.download"));
  const later = h("button", { class: "btn sm ghost", type: "button" }, t("desktop.update.later"));
  const box = h("section", { class: "panel desktop-update-banner", "aria-label": t("desktop.update.available", { version: banner.version }) },
    icon("download", "sm"),
    h("b", { class: "desktop-update-title" }, t("desktop.update.available", { version: banner.version })),
    status,
    h("span", { class: "desktop-update-actions" }, primary, later));
  later.onclick = () => {
    saveDismissed(banner.version);
    Promise.resolve(hub.dismissUpdate?.(banner.version)).catch(() => {});
    onClose();
  };
  primary.onclick = async () => {
    if (banner.action === "download") {
      Promise.resolve(hub.openReleases(banner.version)).catch((err) => toast(String(err?.message || err), "err"));
      return;
    }
    primary.disabled = true;
    later.disabled = true;
    status.textContent = t("desktop.update.installing");
    try {
      // Installs and restarts the app; returning means nothing was installed.
      await hub.installUpdate();
      status.textContent = "";
    } catch (err) {
      status.textContent = "";
      toast(t("desktop.update.failed", { error: String(err?.message || err) }), "err");
    }
    primary.disabled = false;
    later.disabled = false;
  };
  return box;
}

// ------------------------------------------------ update download progress

export const PROGRESS_EVENT = "ark:desktop-update-progress";

/**
 * Calls `fn(progress)` (updateProgress() shape) with the app's update
 * download now and on every report; returns the stop function.  Does
 * nothing in a browser or in an app that does not report progress.
 */
export function watchUpdateProgress(hub, fn, win = globalThis.window) {
  if (!win?.addEventListener || typeof hub?.updateProgress !== "function") return () => {};
  const throttle = progressThrottle();
  let stopped = false;
  const deliver = (raw) => {
    if (!stopped && throttle.due(raw)) fn(updateProgress(raw));
  };
  const onEvent = (event) => deliver(event?.detail);
  win.addEventListener(PROGRESS_EVENT, onEvent);
  // A page opened mid-download: the state so far.
  Promise.resolve().then(() => hub.updateProgress()).then(deliver, () => {});
  return () => {
    stopped = true;
    win.removeEventListener(PROGRESS_EVENT, onEvent);
  };
}

/** The bar for a progressView(); null when there is nothing to show. */
export function updateProgressBar(view) {
  if (!view || view.phase === "failed") return null;
  const known = view.percent !== null;
  const bar = h("div", {
    class: `update-progress-bar${known ? "" : " is-indeterminate"}`, role: "progressbar",
    "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": known ? String(view.percent) : undefined,
    "aria-label": t(view.label[0], view.label[1]),
  }, h("span", { class: "update-progress-fill", style: known ? { width: `${view.percent}%` } : undefined }));
  const meta = view.size || view.speed
    ? h("div", { class: "update-progress-meta" },
      h("span", { "data-update-progress-size": "" }, view.size),
      view.speed ? h("span", { "data-update-progress-speed": "" }, view.speed) : null)
    : null;
  return h("div", { class: "update-progress", "data-update-progress": view.phase }, bar, meta);
}
