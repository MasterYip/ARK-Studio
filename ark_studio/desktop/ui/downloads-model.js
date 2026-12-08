// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Downloads window's rows (src/download_tasks.rs downloads_list).
// Pure: tests/js/desktop_downloads.test.mjs.

export function formatSize(bytes) {
  const n = Math.max(0, Number(bytes) || 0);
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i += 1; }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

function host(origin) {
  try { return new URL(String(origin || "")).host; } catch { return ""; }
}

function sizeText(e, t) {
  const total = Number(e.total) || 0;
  return total > 0 ? t("dl.of", { done: formatSize(e.received), total: formatSize(total) }) : formatSize(e.received);
}

/**
 * One download (an entry of downloads_list) as shown.
 * @returns {{ id, name, title, meta, source, percent: number|null, bar: "" | "run" | "still" | "wait",
 *   tone: "" | "ok" | "err" | "mute", actions: {id: string, label: string, icon?: boolean}[] }}
 */
export function rowView(e, t) {
  const status = String(e?.status || "");
  const actions = [];
  const act = (id, label, icon = false) => actions.push({ id, label, ...(icon ? { icon: true } : {}) });
  let meta = "";
  let bar = "";
  let tone = "";
  const percent = e?.percent == null ? null : Number(e.percent);
  if (status === "downloading") {
    bar = percent == null ? "wait" : "run";
    meta = sizeText(e, t);
    if (Number(e.speed) > 0) meta += ` · ${t("dl.speed", { speed: formatSize(e.speed) })}`;
    if (e.pausable) act("pause", t("dl.pause"));
    if (e.cancellable) act("cancel", t("dl.cancel"));
  } else if (status === "queued") {
    bar = "wait";
    meta = t("dl.queued");
    act("cancel", t("dl.cancel"));
  } else if (status === "paused") {
    bar = percent == null ? "" : "still";
    meta = `${t("dl.paused")} · ${sizeText(e, t)}`;
    act("resume", t("dl.resume"));
    act("cancel", t("dl.cancel"));
  } else if (status === "done") {
    if (e.exists) {
      tone = "ok";
      meta = `${formatSize(e.total ?? e.received)} · ${t("dl.done")}`;
      act("open", t("dl.open"));
      act("reveal", t("dl.reveal"));
    } else {
      tone = "mute";
      meta = t("dl.missing");
    }
    act("remove", t("dl.remove"), true);
  } else if (status === "failed") {
    tone = "err";
    meta = e.error === "interrupted" ? t("dl.interrupted") : t("dl.failed", { error: String(e.error || "") });
    if (e.retryable) act("retry", t("dl.retry"));
    act("remove", t("dl.remove"), true);
  } else if (status === "cancelled") {
    tone = "mute";
    meta = t("dl.cancelled");
    if (e.retryable) act("retry", t("dl.retry"));
    act("remove", t("dl.remove"), true);
  }
  const where = host(e?.origin);
  const source = [String(e?.source || "").trim(), where].filter(Boolean).join(" · ");
  return {
    id: e?.id,
    name: String(e?.name || "download"),
    title: String(e?.path || e?.name || ""),
    meta,
    source,
    percent,
    bar,
    tone,
    actions,
  };
}

/** The app update's download (read-only; update_progress snapshot), or null. */
export function updateView(u, t) {
  if (!u || !u.phase || u.phase === "idle") return null;
  const total = Number(u.total) || 0;
  const percent = total > 0 ? Math.min(100, Math.floor(((Number(u.downloaded) || 0) / total) * 100)) : null;
  let meta = t("dl.update_kind");
  let bar = "";
  let tone = "";
  if (u.phase === "downloading") {
    bar = percent == null ? "wait" : "run";
    meta += ` · ${total > 0 ? t("dl.of", { done: formatSize(u.downloaded), total: formatSize(total) }) : formatSize(u.downloaded)}`;
    if (Number(u.speed) > 0) meta += ` · ${t("dl.speed", { speed: formatSize(u.speed) })}`;
  } else if (u.phase === "installing") {
    bar = "wait";
    meta += ` · ${t("dl.update_installing")}`;
  } else if (u.phase === "failed") {
    tone = "err";
    meta += ` · ${t("dl.failed", { error: String(u.error || "") })}`;
  }
  return { id: "update", name: t("dl.update", { version: String(u.version || "") }), title: "", meta, source: "", percent, bar, tone, actions: [] };
}

/** The whole window: rows (the update first), the header count, Clear finished. */
export function listView(data, t) {
  const entries = Array.isArray(data?.downloads) ? data.downloads : [];
  const rows = entries.map((e) => rowView(e, t));
  const update = updateView(data?.update, t);
  if (update) rows.unshift(update);
  const running = entries.filter((e) => e.status === "downloading" || e.status === "queued").length;
  return {
    rows,
    count: running ? t("dl.active", { count: running }) : "",
    canClear: entries.some((e) => ["done", "failed", "cancelled"].includes(e.status)),
    folder: String(data?.folder || ""),
    customFolder: !!data?.customFolder,
  };
}
