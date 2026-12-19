// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Disk space guard notice (T-0722 / D-0568): polls /api/system/disk-guard and
// displays a persistent amber (warn) or red (critical) top banner with free GiB
// headroom. Warn can be hidden for this browser session; escalation to critical
// always re-displays the banner, and recovery to ok removes it.
import { h } from "./dom-core.js";
import { t } from "./i18n.js";

const DISMISSED_WARN_KEY = "ark.diskGuardWarnDismissed";
const DEFAULT_POLL_MS = 60_000;
const GIB = 1024 ** 3;
const MIB = 1024 ** 2;

let lastStatus = null;
let pollTimer = null;
let activeDoc = null;
let activeStorage = null;

export function formatFreeGiB(bytes) {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes < 0) return "";
  if (bytes >= GIB) return `${(bytes / GIB).toFixed(1)} GiB`;
  return `${Math.max(0, Math.round(bytes / MIB))} MiB`;
}

export function diskGuardText(status, { short = false } = {}) {
  const level = status?.level === "critical" ? "critical" : status?.level === "warn" ? "warn" : "ok";
  if (level === "ok") return "";
  const free = formatFreeGiB(status?.min_free_bytes);
  if (level === "critical") {
    if (short) return free ? t("disk_guard.critical_short", { free }) : t("disk_guard.critical_short_no_free");
    return free ? t("disk_guard.critical", { free }) : t("disk_guard.critical_no_free");
  }
  if (short) return free ? t("disk_guard.warn_short", { free }) : t("disk_guard.warn_short_no_free");
  return free ? t("disk_guard.warn", { free }) : t("disk_guard.warn_no_free");
}

function getStorage(storage) {
  if (storage) return storage;
  try { return globalThis.sessionStorage || null; } catch { return null; }
}

function isWarnDismissed(storage) {
  try { return getStorage(storage)?.getItem?.(DISMISSED_WARN_KEY) === "1"; } catch { return false; }
}

function setWarnDismissed(hidden, storage) {
  try {
    const s = getStorage(storage);
    if (!s) return;
    if (hidden) s.setItem(DISMISSED_WARN_KEY, "1");
    else s.removeItem(DISMISSED_WARN_KEY);
  } catch { /* private browsing */ }
}

export function applyDiskGuardStatus(status, { doc = globalThis.document, storage = activeStorage } = {}) {
  lastStatus = status || null;
  if (doc) activeDoc = doc;
  if (storage) activeStorage = storage;
  if (!doc?.documentElement || !doc.body) return false;

  const root = doc.documentElement;
  const level = !status || status.disabled ? "ok" : status.level;
  doc.getElementById("ark-disk-guard-banner")?.remove();

  if (level !== "warn" && level !== "critical") {
    setWarnDismissed(false, storage);
    root.classList.remove("ark-disk-guard-banner", "ark-disk-guard-warn", "ark-disk-guard-critical");
    return false;
  }

  if (level === "warn" && isWarnDismissed(storage)) {
    root.classList.remove("ark-disk-guard-banner", "ark-disk-guard-warn", "ark-disk-guard-critical");
    return false;
  }

  // Escalating to critical clears any prior warn dismissal so the user always sees it.
  if (level === "critical") setWarnDismissed(false, storage);

  root.classList.add("ark-disk-guard-banner");
  root.classList.toggle("ark-disk-guard-warn", level === "warn");
  root.classList.toggle("ark-disk-guard-critical", level === "critical");

  const children = [
    h("span", { class: "disk-guard-banner-text" }, diskGuardText(status)),
    h("span", { class: "disk-guard-banner-text short" }, diskGuardText(status, { short: true })),
  ];
  if (level === "warn") {
    children.push(h("button", {
      class: "disk-guard-banner-close",
      type: "button",
      title: t("disk_guard.dismiss"),
      "aria-label": t("disk_guard.dismiss"),
      onclick: () => {
        setWarnDismissed(true, storage);
        applyDiskGuardStatus(lastStatus, { doc, storage });
      },
    }, "×")); // i18n-ignore: close glyph
  }

  const banner = h("div", {
    id: "ark-disk-guard-banner",
    role: level === "critical" ? "alert" : "status",
    "data-level": level,
  }, ...children);
  doc.body.prepend(banner);
  return true;
}

export async function pollDiskGuard({ fetcher = globalThis.fetch, doc = activeDoc || globalThis.document, storage = activeStorage } = {}) {
  if (typeof fetcher !== "function") return null;
  try {
    const resp = await fetcher("./api/system/disk-guard", { credentials: "same-origin", cache: "no-store" });
    if (!resp || !resp.ok) return null;
    const data = await resp.json();
    if (!data || data.ok === false) return null;
    applyDiskGuardStatus(data, { doc, storage });
    return data;
  } catch {
    return null;
  }
}

export function installDiskGuard({ pollMs = DEFAULT_POLL_MS, fetcher = globalThis.fetch, doc = globalThis.document, storage = null } = {}) {
  activeDoc = doc;
  activeStorage = storage;
  if (pollTimer) clearInterval(pollTimer);
  pollDiskGuard({ fetcher, doc, storage });
  if (pollMs > 0) {
    pollTimer = setInterval(() => { pollDiskGuard({ fetcher, doc, storage }); }, pollMs);
  }
  return () => {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  };
}

export function refreshDiskGuard({ doc = activeDoc || globalThis.document, storage = activeStorage } = {}) {
  if (lastStatus) applyDiskGuardStatus(lastStatus, { doc, storage });
}

export function resetDiskGuardState() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
  lastStatus = null;
  activeDoc = null;
  activeStorage = null;
}
