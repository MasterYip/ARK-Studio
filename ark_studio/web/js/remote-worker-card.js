// Shared multi-directory local computer bridge helpers and UI card (T-0260).
// Used by Settings › App, Sessions sidebar, Runs config drawer, and Launch modal.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";

// Cross-view single-flight lock & click-through guard for desktop worker bridge (T-0262).
let bridgeOpInFlight = null;
let lastSelectChangeAt = 0;
const bridgeListeners = new Set();

export function markWorkerSelectChanged(now = Date.now()) {
  lastSelectChangeAt = now;
}

export function isWorkerSelectClickThrough(now = Date.now(), windowMs = 240) {
  return lastSelectChangeAt > 0 && (now - lastSelectChangeAt) >= 0 && (now - lastSelectChangeAt) < windowMs;
}

export function isWorkerBridgeBusy() {
  return Boolean(bridgeOpInFlight);
}

/** Runs a desktop bridge start/stop mutation with a single-flight cross-view lock. */
export async function runWorkerBridgeOp(fn) {
  if (bridgeOpInFlight) return { skipped: true, value: undefined };
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  bridgeOpInFlight = gate;
  try {
    const value = await fn();
    return { skipped: false, value };
  } finally {
    if (bridgeOpInFlight === gate) bridgeOpInFlight = null;
    release();
  }
}

export function broadcastWorkerBridge(detail) {
  for (const fn of [...bridgeListeners]) {
    try { fn(detail); } catch { /* isolate listener errors */ }
  }
}

export function subscribeWorkerBridge(fn) {
  if (typeof fn !== "function") return () => {};
  bridgeListeners.add(fn);
  return () => bridgeListeners.delete(fn);
}

function normalizeDirPath(raw) {
  let s = String(raw || "").trim();
  while (s.length > 1 && (s.endsWith("/") || s.endsWith("\\"))) {
    // Keep Windows drive roots like "C:\" or "C:/".
    if (s.length === 3 && s[1] === ":") break;
    s = s.slice(0, -1);
  }
  return s;
}

function isWindowsPath(path) {
  return /^[a-zA-Z]:/.test(path) || path.startsWith("\\\\");
}

export function dirMatchKey(raw) {
  const norm = normalizeDirPath(raw);
  return isWindowsPath(norm) ? norm.replaceAll("/", "\\").toLowerCase() : norm;
}

/**
 * Normalizes desktop worker bridge status into `{ dirs, entries }`,
 * handling both multi-directory bridges (`entries` / `dirs`) and older
 * single-directory bridges (`dir` / `defaultDir`).
 */
export function normalizeWorkerDirs(info) {
  if (!info || typeof info !== "object") return { dirs: [], entries: [] };
  const baseWorkerId = String(info.workerId || "").trim();
  const baseRunning = Boolean(info.running);
  const dirs = [];
  const entries = [];
  const seen = new Set();

  const pushEntry = (rawDir, workerId, running) => {
    const dir = normalizeDirPath(rawDir);
    if (!dir) return;
    const key = dirMatchKey(dir);
    if (seen.has(key)) return;
    seen.add(key);
    dirs.push(dir);
    entries.push({
      dir,
      workerId: String(workerId || "").trim(),
      running: Boolean(running),
    });
  };

  const hasEntriesArray = Array.isArray(info.entries);
  const hasDirsArray = Array.isArray(info.dirs);

  if (hasEntriesArray && info.entries.length > 0) {
    for (const item of info.entries) {
      if (!item || typeof item !== "object") continue;
      pushEntry(item.dir, item.workerId, item.running);
    }
    if (hasDirsArray) {
      for (const rawDir of info.dirs) pushEntry(rawDir, "", false);
    }
    return { dirs, entries };
  }

  if (hasDirsArray) {
    info.dirs.forEach((rawDir, idx) => {
      pushEntry(rawDir, idx === 0 ? baseWorkerId : "", baseRunning);
    });
    if (dirs.length === 0 && info.dir) {
      pushEntry(info.dir, baseWorkerId, baseRunning);
    }
    return { dirs, entries };
  }

  if (hasEntriesArray) {
    return { dirs, entries };
  }

  const fallback = normalizeDirPath(info.dir || info.defaultDir || "");
  if (fallback) {
    pushEntry(fallback, baseWorkerId, baseRunning);
  }
  return { dirs, entries };
}

/**
 * Adds `picked` to `dirs` if not already present (normalizing trailing slashes
 * and comparing Windows paths case-insensitively).
 */
export function mergeAddedDir(dirs, picked) {
  const out = [];
  const seen = new Set();
  for (const raw of Array.isArray(dirs) ? dirs : []) {
    const norm = normalizeDirPath(raw);
    if (!norm) continue;
    const key = dirMatchKey(norm);
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(norm);
  }
  const next = normalizeDirPath(picked);
  if (!next) return { dirs: out, added: false };
  const nextKey = dirMatchKey(next);
  if (seen.has(nextKey)) return { dirs: out, added: false };
  out.push(next);
  return { dirs: out, added: true };
}

/** Removes `target` from `dirs` using normalized path comparison. */
export function removeDirAt(dirs, target) {
  const targetKey = dirMatchKey(target);
  const out = [];
  const seen = new Set();
  for (const raw of Array.isArray(dirs) ? dirs : []) {
    const norm = normalizeDirPath(raw);
    if (!norm) continue;
    const key = dirMatchKey(norm);
    if (targetKey && key === targetKey) continue;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(norm);
  }
  return out;
}

/**
 * Returns true if `worker` (object with `.id`, or string ID) belongs to any
 * directory exposed by the local desktop bridge.
 */
export function isLocalWorker(worker, localBridge) {
  const id = typeof worker === "string" ? worker.trim() : String(worker?.id || "").trim();
  if (!id || !localBridge || typeof localBridge !== "object") return false;
  if (localBridge.workerId && String(localBridge.workerId).trim() === id) return true;
  const { entries } = normalizeWorkerDirs(localBridge);
  return entries.some((entry) => entry.workerId && entry.workerId === id);
}

/**
 * Returns a copy of desktop bridge `info` with an updated directory list
 * (used when editing directories while the bridge is stopped).
 */
export function patchBridgeDirs(info, nextDirs) {
  const prev = normalizeWorkerDirs(info);
  const byKey = new Map(prev.entries.map((entry) => [dirMatchKey(entry.dir), entry]));
  const clean = [];
  const seen = new Set();
  for (const raw of Array.isArray(nextDirs) ? nextDirs : []) {
    const norm = normalizeDirPath(raw);
    if (!norm) continue;
    const key = dirMatchKey(norm);
    if (seen.has(key)) continue;
    seen.add(key);
    clean.push(norm);
  }
  const entries = clean.map((dir, idx) => {
    const existing = byKey.get(dirMatchKey(dir));
    return {
      dir,
      workerId: existing?.workerId || (idx === 0 ? String(info?.workerId || "") : ""),
      running: Boolean(existing?.running),
    };
  });
  return {
    ...(info || {}),
    dir: clean[0] || "",
    dirs: clean,
    entries,
  };
}

/**
 * Renders the shared local computer multi-directory bridge card.
 */
export function renderLocalWorkerCard({
  bridge,
  info,
  busy = false,
  onlineWorkers = [],
  onToggleAllow,
  onAddDir,
  onRemoveDir,
} = {}) {
  if (!bridge) {
    return h("div", { class: "ssb-worker-web-hint muted" },
      icon("info", "sm"),
      h("span", null, t("session.sidebar.worker_desktop_tip")));
  }
  const allowOn = Boolean(info?.allowAccess);
  const { entries } = normalizeWorkerDirs(info);
  const onlineList = Array.isArray(onlineWorkers) ? onlineWorkers : [];
  const onlineIds = new Set(onlineList.filter((w) => w && w.online && w.id).map((w) => w.id));
  const anyLocalOnline = onlineList.some((w) => w && w.online && isLocalWorker(w, info));
  const running = Boolean(info?.running || anyLocalOnline || entries.some((e) => e.running));
  const runningCount = entries.filter((e) => e.running || (e.workerId && onlineIds.has(e.workerId))).length;
  const stateLabel = busy
    ? t("session.sidebar.worker_state_starting")
    : running
      ? (entries.length > 1
        ? t("session.sidebar.worker_dirs_n", { n: runningCount || entries.length })
        : t("session.sidebar.worker_state_running"))
      : t("session.sidebar.worker_state_stopped");
  const canRemove = Boolean(onRemoveDir) && (entries.length > 1 || !running);

  return h("div", { class: "ssb-worker-local-card" },
    h("label", {
      class: "ssb-worker-toggle",
      onclick: (e) => {
        if (isWorkerSelectClickThrough()) {
          e.preventDefault();
          e.stopPropagation();
        }
      },
    },
      h("input", {
        type: "checkbox",
        checked: allowOn,
        disabled: Boolean(busy),
        onchange: (e) => {
          if (isWorkerSelectClickThrough()) {
            e.target.checked = allowOn;
            return;
          }
          onToggleAllow?.(Boolean(e.target.checked));
        },
      }),
      h("span", { class: "ssb-worker-toggle-text" },
        h("b", null, t("session.sidebar.worker_allow_label")),
        h("small", { class: "muted" }, t("session.sidebar.worker_allow_hint")))),
    h("div", { class: "ssb-worker-dir-row" },
      h("span", { class: `ssb-worker-state ${running ? "is-on" : ""}`.trim() },
        h("i"),
        stateLabel),
      h("span", { class: "spacer" }),
      h("button", {
        class: "link ssb-worker-dir-add",
        type: "button",
        disabled: Boolean(busy),
        onclick: () => onAddDir?.(),
      }, icon("plus", "sm"), t("session.sidebar.worker_add_dir"))),
    entries.length
      ? h("div", { class: "ssb-worker-dir-list" },
        entries.map((entry) => {
          const entryRunning = Boolean(entry.running || (entry.workerId && onlineIds.has(entry.workerId)));
          return h("div", { class: "ssb-worker-dir-item" },
            h("span", {
              class: `ssb-worker-dir-dot ${entryRunning ? "is-on" : ""}`.trim(),
              title: entryRunning ? t("session.sidebar.worker_state_running") : t("session.sidebar.worker_state_stopped"),
            }),
            h("span", { class: "ssb-worker-dir-path muted", title: entry.dir }, entry.dir),
            canRemove
              ? h("button", {
                class: "ssb-worker-dir-rm",
                type: "button",
                disabled: Boolean(busy),
                title: t("session.sidebar.worker_remove_dir"),
                "aria-label": t("session.sidebar.worker_remove_dir"),
                onclick: () => onRemoveDir(entry.dir),
              }, "×")
              : null);
        }))
      : h("div", { class: "ssb-worker-dir-empty muted" }, t("session.sidebar.worker_dirs_empty")));
}
