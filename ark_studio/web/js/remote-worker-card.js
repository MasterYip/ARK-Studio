// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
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

/**
 * Full Settings panel for connecting this computer (or any machine via CLI) as
 * an ARK Agent worker. Works identically in ARK Desktop (one-click toggle +
 * multi-directory bridge) and in a browser (online device status + one-click
 * `ark-server worker` command mint & copy), staying synced with the Sessions
 * sidebar and launch modal via broadcastWorkerBridge.
 */
export function createLocalWorkerSettingsPanel({
  api,
  copyText,
  toast,
  bridge = typeof window !== "undefined" ? window.__ARK_DESKTOP__?.worker || null : null,
  origin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "https://ark.example.com",
} = {}) {
  let info = null;
  let workers = [];
  let busy = false;
  let loading = false;
  let manualCmdToken = "";

  const notify = (msg, kind) => {
    if (typeof toast === "function") toast(msg, kind);
  };

  const body = h("div", { class: "settings-list" });
  const refreshBtn = h("button", {
    class: "btn sm",
    type: "button",
    onclick: () => refresh({ toastErr: true }),
  }, icon("refresh", "sm"), t("action.refresh"));

  const section = h("section", { class: "panel settings-panel", "data-local-worker-settings": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("session.sidebar.worker_drawer_title")),
      refreshBtn),
    h("p", { class: "settings-lead" }, t("session.sidebar.worker_allow_hint")),
    body);

  async function refresh({ toastErr = false } = {}) {
    if (loading) return;
    loading = true;
    refreshBtn.disabled = true;
    try {
      const [statusRes, listRes] = await Promise.all([
        bridge?.status ? bridge.status().catch(() => info) : Promise.resolve(null),
        api?.workers ? api.workers().catch((err) => {
          if (toastErr) notify(err?.message || String(err), "err");
          return null;
        }) : Promise.resolve(null),
      ]);
      if (statusRes) info = statusRes;
      if (listRes && Array.isArray(listRes.workers)) workers = listRes.workers;
    } finally {
      loading = false;
      refreshBtn.disabled = false;
      draw();
    }
  }

  async function startWithDirs({ dirs = null, addDir = null, removeDir = null, allowAccess = true, toastKey = "" } = {}) {
    if (!bridge?.start) {
      notify(t("session.sidebar.worker_desktop_needed"), "err");
      return;
    }
    await runWorkerBridgeOp(async () => {
      busy = true;
      draw();
      try {
        const cur = info || (await bridge.status?.().catch(() => null)) || {};
        const curDirs = normalizeWorkerDirs(cur).dirs;
        const targetDirs = Array.isArray(dirs) ? dirs : (curDirs.length ? curDirs : null);
        if (Array.isArray(targetDirs) && targetDirs.length === 0) {
          info = await bridge.start({
            dirs: [],
            ...(removeDir ? { removeDir } : {}),
            allowAccess: false,
          });
          const data = await api?.workers?.().catch(() => null);
          if (data && Array.isArray(data.workers)) workers = data.workers;
          broadcastWorkerBridge({ localBridge: info, workers });
          if (toastKey) notify(t(toastKey), "ok");
          return;
        }
        const name = cur.name || cur.hostname || "";
        const workerId = cur.workerId || "";
        const tokRes = await api.workerToken({ name, worker_id: workerId, persistent: allowAccess });
        const opts = {
          dir: addDir || (Array.isArray(targetDirs) ? targetDirs[0] : "") || cur.dir || cur.defaultDir || "",
          token: tokRes?.token || "",
          name: tokRes?.name || name,
          workerId: tokRes?.worker_id || workerId,
          allowAccess,
        };
        if (Array.isArray(targetDirs)) opts.dirs = targetDirs;
        if (addDir) opts.addDir = addDir;
        if (removeDir) opts.removeDir = removeDir;
        info = await bridge.start(opts);
        const data = await api?.workers?.().catch(() => null);
        if (data && Array.isArray(data.workers)) workers = data.workers;
        broadcastWorkerBridge({ localBridge: info, workers });
        if (toastKey) notify(t(toastKey), "ok");
      } catch (err) {
        notify(err?.message || String(err), "err");
      } finally {
        busy = false;
        draw();
      }
    });
  }

  function draw() {
    const onlineWorkers = workers.filter((w) => w && w.online);
    const tokenArg = manualCmdToken ? `"${manualCmdToken}"` : '"$ARK_TOKEN"';
    const cmdText = `ark-server worker --server ${origin} --dir . --token ${tokenArg} --name MyLaptop`;

    const card = renderLocalWorkerCard({
      bridge,
      info,
      busy,
      onlineWorkers,
      onToggleAllow: async (checked) => {
        if (busy) return;
        if (checked) {
          const cur = info || (await bridge?.status?.().catch(() => null)) || {};
          const { dirs } = normalizeWorkerDirs(cur);
          await startWithDirs({
            dirs: dirs.length ? dirs : null,
            allowAccess: true,
            toastKey: "session.sidebar.worker_allow_on_toast",
          });
        } else {
          await runWorkerBridgeOp(async () => {
            busy = true;
            draw();
            try {
              info = await bridge.stop();
              const data = await api?.workers?.().catch(() => null);
              if (data && Array.isArray(data.workers)) workers = data.workers;
              broadcastWorkerBridge({ localBridge: info, workers });
              notify(t("session.sidebar.worker_allow_off_toast"), "ok");
            } catch (err) {
              notify(err?.message || String(err), "err");
            } finally {
              busy = false;
              draw();
            }
          });
        }
      },
      onAddDir: async () => {
        if (busy || !bridge?.pickDir) return;
        try {
          const cur = info || (await bridge.status?.().catch(() => null)) || {};
          const { dirs } = normalizeWorkerDirs(cur);
          const picked = await bridge.pickDir(dirs[dirs.length - 1] || cur.defaultDir || "");
          if (!picked) return;
          const merged = mergeAddedDir(dirs, picked);
          if (!merged.added) {
            notify(t("session.sidebar.worker_dir_exists"));
            return;
          }
          if (cur.running || cur.allowAccess) {
            await startWithDirs({
              dirs: merged.dirs,
              addDir: picked,
              allowAccess: Boolean(cur.allowAccess),
              toastKey: "session.sidebar.worker_dir_added_toast",
            });
          } else {
            info = patchBridgeDirs(cur, merged.dirs);
            draw();
          }
        } catch (err) {
          notify(err?.message || String(err), "err");
        }
      },
      onRemoveDir: async (target) => {
        if (busy) return;
        try {
          const cur = info || (await bridge?.status?.().catch(() => null)) || {};
          const { dirs } = normalizeWorkerDirs(cur);
          const nextDirs = removeDirAt(dirs, target);
          if (cur.running || cur.allowAccess) {
            await startWithDirs({
              dirs: nextDirs,
              removeDir: target,
              allowAccess: nextDirs.length > 0 ? Boolean(cur.allowAccess) : false,
              toastKey: "session.sidebar.worker_dir_removed_toast",
            });
          } else {
            info = patchBridgeDirs(cur, nextDirs);
            draw();
          }
        } catch (err) {
          notify(err?.message || String(err), "err");
        }
      },
    });

    const onlineList = onlineWorkers.length
      ? h("div", { class: "ssb-worker-dir-list", "data-local-worker-online": "" },
        onlineWorkers.map((w) => h("div", { class: "ssb-worker-dir-item" },
          h("span", { class: "ssb-worker-dir-dot is-on", title: t("tasks.launcher.worker_state_online") }),
          h("span", { class: "ssb-worker-dir-path", title: w.root_name || w.name || w.id },
            `${w.name || w.id} · ${w.os || "?"}${w.root_name ? ` · ${w.root_name}` : ""}`))))
      : null;

    const manualDisclosure = h("details", {
      class: "ssb-worker-manual",
      open: (!bridge || Boolean(manualCmdToken)) ? true : undefined,
    },
    h("summary", { class: "ssb-worker-manual-sum muted" }, t("session.sidebar.worker_manual_toggle")),
    h("div", { class: "ssb-worker-cmd-box" },
      h("div", { class: "ssb-worker-cmd-head" },
        h("button", {
          class: "link",
          type: "button",
          "data-worker-mint": "",
          onclick: async () => {
            try {
              const res = await api.workerToken({ name: "cli" });
              manualCmdToken = res?.token || "";
              draw();
              notify(t("session.sidebar.worker_token_ready"), "ok");
            } catch (err) {
              notify(err?.message || String(err), "err");
            }
          },
        }, t("session.sidebar.worker_mint_cmd")),
        h("button", {
          class: "link",
          type: "button",
          "data-worker-copy": "",
          onclick: async () => {
            const ok = copyText ? await copyText(cmdText) : false;
            notify(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
          },
        }, t("action.copy"))),
      h("pre", { class: "launch-worker-cmd" }, cmdText)));

    body.replaceChildren(...[card, onlineList, manualDisclosure].filter(Boolean));
  }

  const unsub = subscribeWorkerBridge((detail) => {
    if (!section.isConnected) {
      unsub();
      return;
    }
    if (detail?.localBridge) info = detail.localBridge;
    if (Array.isArray(detail?.workers)) workers = detail.workers;
    draw();
  });

  draw();
  refresh().catch(() => {});
  return section;
}
