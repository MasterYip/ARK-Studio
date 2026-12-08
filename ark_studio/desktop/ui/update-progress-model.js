// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › About (no DOM): the download progress of "Update and restart"
// as the app reports it (the update_progress command, then the shell's
// "ark:desktop-update-progress" events, src-tauri/src/update_progress.rs).
// The same model as web/js/desktop-update-model.js with this page's strings
// (tests/js/update_progress.test.mjs runs both).

const cleanVersion = (value) => (typeof value === "string" ? value.trim().replace(/^v/, "") : "");
const PHASES = new Set(["idle", "downloading", "installing", "failed"]);
const count = (value) => (Number.isFinite(Number(value)) && Number(value) > 0 ? Math.floor(Number(value)) : 0);

/**
 * The app's progress report, cleaned up.
 * @returns {{phase: "idle"|"downloading"|"installing"|"failed", version: string,
 *   downloaded: number, total: number|null, speed: number, error: string}}
 */
export function updateProgress(raw) {
  const p = raw && typeof raw === "object" ? raw : {};
  const phase = PHASES.has(p.phase) ? p.phase : "idle";
  const total = count(p.total) || null;
  return {
    phase,
    version: cleanVersion(p.version),
    downloaded: count(p.downloaded),
    total,
    speed: phase === "downloading" ? count(p.speed) : 0,
    error: typeof p.error === "string" ? p.error : "",
  };
}

/** Whether the app is downloading or installing an update. */
export function progressBusy(raw) {
  const { phase } = updateProgress(raw);
  return phase === "downloading" || phase === "installing";
}

const UNITS = [["GB", 1024 ** 3, 2], ["MB", 1024 ** 2, 1], ["KB", 1024, 0]];
const unitFor = (bytes) => UNITS.find(([, size]) => bytes >= size) || UNITS[2];
const inUnit = (bytes, [, size, digits]) => (bytes / size).toFixed(digits);

/** A size such as "12.3 MB" ("0 KB" for nothing). */
export function formatBytes(bytes) {
  const n = count(bytes);
  const unit = unitFor(n);
  return `${inUnit(n, unit)} ${unit[0]}`;
}

/**
 * The progress bar as data, or null when nothing runs.
 * percent: 0-100, or null while the total is unknown (indeterminate bar);
 * size: "12.3 / 48.0 MB · 26%" ("12.3 MB" without a total); speed: "2.4 MB/s" or "";
 * label: [i18n key, params] for the line above the bar.
 */
export function progressView(raw) {
  const p = updateProgress(raw);
  if (p.phase === "idle") return null;
  if (p.phase === "failed") {
    return { phase: p.phase, percent: null, size: "", speed: "", error: p.error,
      label: ["about.install_failed", { error: p.error }] };
  }
  if (p.phase === "installing") {
    return { phase: p.phase, percent: 100, size: p.total ? formatBytes(p.total) : "", speed: "", error: "",
      label: ["about.installing_now", {}] };
  }
  let percent = null;
  let size = p.downloaded ? formatBytes(p.downloaded) : "";
  if (p.total) {
    percent = Math.min(100, Math.floor((p.downloaded / p.total) * 100));
    const unit = unitFor(p.total);
    size = `${inUnit(Math.min(p.downloaded, p.total), unit)} / ${inUnit(p.total, unit)} ${unit[0]} · ${percent}%`;
  }
  return { phase: p.phase, percent, size, speed: p.speed ? `${formatBytes(p.speed)}/s` : "", error: "",
    label: ["about.installing", {}] };
}

/**
 * Redraws of the bar: at most one per `everyMs`, but always when the phase
 * changes (the app already sends only a few reports a second).
 */
export function progressThrottle(everyMs = 150) {
  let lastAt = -Infinity;
  let lastPhase = "";
  return {
    due(raw, now = Date.now()) {
      const { phase } = updateProgress(raw);
      if (phase !== lastPhase || now - lastAt >= everyMs) {
        lastPhase = phase;
        lastAt = now;
        return true;
      }
      return false;
    },
  };
}
