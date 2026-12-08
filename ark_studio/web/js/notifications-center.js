// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure notification center store (ring buffer + pub/sub, zero DOM dependency).
// Records toasts so desktop users can review, copy, and dismiss past alerts
// from the bottom-right status bar notification drawer.

export const MAX_NOTIFICATIONS = 100;
export const DEDUP_WINDOW_MS = 8000;

const VALID_KINDS = new Set(["ok", "warn", "err", "info"]);
const SEVERITY_RANK = Object.freeze({ err: 4, warn: 3, ok: 2, info: 1 });

let items = [];
let nextId = 1;
let drawerOpen = false;
const listeners = new Set();

export function normalizeNotificationKind(kind) {
  const value = String(kind || "").trim().toLowerCase();
  return VALID_KINDS.has(value) ? value : "info";
}

export function defaultToastDuration(kind) {
  const normalized = normalizeNotificationKind(kind);
  if (normalized === "err") return 6500;
  if (normalized === "warn") return 4800;
  return 3500;
}

function snapshot() {
  return {
    items: listNotifications(),
    unread: unreadCount(),
    severity: highestUnreadSeverity(),
    drawerOpen,
  };
}

function emit() {
  if (!listeners.size) return;
  const state = snapshot();
  for (const fn of [...listeners]) {
    try {
      fn(state);
    } catch {
      /* keep store subscribers isolated */
    }
  }
}

export function pushNotification({ message, kind = "info", actionLabel = "", ts = Date.now() } = {}) {
  const text = String(message ?? "");
  if (!text.trim()) return null;
  const normalizedKind = normalizeNotificationKind(kind);
  const stamp = Number.isFinite(ts) ? Number(ts) : Date.now();
  const label = String(actionLabel || "");

  const top = items[0];
  if (
    top
    && top.kind === normalizedKind
    && top.message === text
    && stamp >= top.ts
    && (stamp - top.ts) <= DEDUP_WINDOW_MS
  ) {
    top.count += 1;
    top.ts = stamp;
    top.read = false;
    if (label) top.actionLabel = label;
    emit();
    return { ...top };
  }

  const entry = {
    id: nextId++,
    message: text,
    kind: normalizedKind,
    actionLabel: label,
    ts: stamp,
    count: 1,
    read: false,
  };
  items.unshift(entry);
  if (items.length > MAX_NOTIFICATIONS) {
    items.length = MAX_NOTIFICATIONS;
  }
  emit();
  return { ...entry };
}

export function listNotifications() {
  return items.map((item) => ({ ...item }));
}

export function unreadCount() {
  let count = 0;
  for (const item of items) {
    if (!item.read) count += 1;
  }
  return count;
}

export function highestUnreadSeverity() {
  let best = "";
  let bestRank = 0;
  for (const item of items) {
    if (item.read) continue;
    const rank = SEVERITY_RANK[item.kind] || 1;
    if (rank > bestRank) {
      bestRank = rank;
      best = item.kind;
      if (bestRank === SEVERITY_RANK.err) break;
    }
  }
  return best;
}

export function markAllRead() {
  let changed = false;
  for (const item of items) {
    if (!item.read) {
      item.read = true;
      changed = true;
    }
  }
  if (changed) emit();
  return changed;
}

export function dismissNotification(id) {
  const idx = items.findIndex((item) => item.id === id);
  if (idx === -1) return false;
  items.splice(idx, 1);
  emit();
  return true;
}

export function clearNotifications() {
  if (!items.length) return false;
  items = [];
  emit();
  return true;
}

export function setDrawerOpen(open) {
  const next = Boolean(open);
  if (drawerOpen === next) return drawerOpen;
  drawerOpen = next;
  emit();
  return drawerOpen;
}

export function isDrawerOpen() {
  return drawerOpen;
}

export function subscribeNotifications(fn) {
  if (typeof fn !== "function") return () => {};
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}
