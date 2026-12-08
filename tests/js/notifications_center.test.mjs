// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import {
  MAX_NOTIFICATIONS,
  DEDUP_WINDOW_MS,
  normalizeNotificationKind,
  defaultToastDuration,
  pushNotification,
  listNotifications,
  unreadCount,
  highestUnreadSeverity,
  markAllRead,
  dismissNotification,
  clearNotifications,
  setDrawerOpen,
  isDrawerOpen,
  subscribeNotifications,
} from "../../ark_studio/web/js/notifications-center.js";

const ROOT = path.resolve(import.meta.dirname, "../..");

function resetStore() {
  clearNotifications();
  setDrawerOpen(false);
}

test("normalizeNotificationKind and defaultToastDuration handle all severities", () => {
  assert.equal(normalizeNotificationKind("ok"), "ok");
  assert.equal(normalizeNotificationKind("warn"), "warn");
  assert.equal(normalizeNotificationKind("err"), "err");
  assert.equal(normalizeNotificationKind("info"), "info");
  assert.equal(normalizeNotificationKind("ERR"), "err");
  assert.equal(normalizeNotificationKind(""), "info");
  assert.equal(normalizeNotificationKind("unknown"), "info");
  assert.equal(normalizeNotificationKind(null), "info");

  assert.equal(defaultToastDuration("err"), 6500);
  assert.equal(defaultToastDuration("warn"), 4800);
  assert.equal(defaultToastDuration("ok"), 3500);
  assert.equal(defaultToastDuration("info"), 3500);
  assert.equal(defaultToastDuration(""), 3500);
});

test("pushNotification orders newest first and ignores empty messages", () => {
  resetStore();
  assert.equal(pushNotification({ message: "   ", kind: "info" }), null);
  assert.equal(listNotifications().length, 0);

  const a = pushNotification({ message: "First", kind: "info", ts: 1000 });
  const b = pushNotification({ message: "Second", kind: "ok", actionLabel: "Undo", ts: 2000 });

  assert.equal(a.kind, "info");
  assert.equal(a.count, 1);
  assert.equal(a.read, false);
  assert.equal(b.actionLabel, "Undo");

  const list = listNotifications();
  assert.equal(list.length, 2);
  assert.equal(list[0].id, b.id);
  assert.equal(list[1].id, a.id);
});

test("pushNotification deduplicates consecutive identical (kind, message) within 8 seconds", () => {
  resetStore();
  const first = pushNotification({ message: "Connection dropped", kind: "err", ts: 10_000 });
  markAllRead();
  assert.equal(unreadCount(), 0);

  // Within DEDUP_WINDOW_MS (8000ms): increments count, refreshes ts, marks unread again
  const second = pushNotification({ message: "Connection dropped", kind: "err", ts: 10_000 + DEDUP_WINDOW_MS });
  assert.equal(second.id, first.id);
  assert.equal(second.count, 2);
  assert.equal(second.ts, 18_000);
  assert.equal(second.read, false);
  assert.equal(listNotifications().length, 1);
  assert.equal(unreadCount(), 1);

  // Third consecutive within 8s of updated ts
  const third = pushNotification({ message: "Connection dropped", kind: "err", ts: 22_000 });
  assert.equal(third.id, first.id);
  assert.equal(third.count, 3);
  assert.equal(listNotifications().length, 1);

  // Outside 8s window: creates a new entry
  const later = pushNotification({ message: "Connection dropped", kind: "err", ts: 22_000 + DEDUP_WINDOW_MS + 1 });
  assert.notEqual(later.id, first.id);
  assert.equal(later.count, 1);
  assert.equal(listNotifications().length, 2);

  // Different kind within window: creates a new entry
  const diffKind = pushNotification({ message: "Connection dropped", kind: "warn", ts: 30_500 });
  assert.notEqual(diffKind.id, later.id);
  assert.equal(listNotifications().length, 3);

  // Non-consecutive identical message within window: creates a new entry
  const nonConsecutive = pushNotification({ message: "Connection dropped", kind: "err", ts: 30_600 });
  assert.notEqual(nonConsecutive.id, later.id);
  assert.equal(listNotifications().length, 4);
});

test("ring buffer caps stored notifications at MAX_NOTIFICATIONS (100)", () => {
  resetStore();
  assert.equal(MAX_NOTIFICATIONS, 100);
  for (let i = 1; i <= 125; i += 1) {
    pushNotification({ message: `Event #${i}`, kind: "info", ts: i * 1000 });
  }
  const list = listNotifications();
  assert.equal(list.length, MAX_NOTIFICATIONS);
  assert.equal(list[0].message, "Event #125");
  assert.equal(list[list.length - 1].message, "Event #26");
  assert.equal(unreadCount(), MAX_NOTIFICATIONS);
});

test("unreadCount, highestUnreadSeverity, markAllRead, dismissNotification, clearNotifications", () => {
  resetStore();
  assert.equal(unreadCount(), 0);
  assert.equal(highestUnreadSeverity(), "");

  const infoItem = pushNotification({ message: "Info msg", kind: "info", ts: 1000 });
  assert.equal(highestUnreadSeverity(), "info");

  const okItem = pushNotification({ message: "Ok msg", kind: "ok", ts: 2000 });
  assert.equal(highestUnreadSeverity(), "ok");

  const warnItem = pushNotification({ message: "Warn msg", kind: "warn", ts: 3000 });
  assert.equal(highestUnreadSeverity(), "warn");

  const errItem = pushNotification({ message: "Err msg", kind: "err", ts: 4000 });
  assert.equal(highestUnreadSeverity(), "err");
  assert.equal(unreadCount(), 4);

  // Dismissing err drops highest unread severity to warn
  assert.equal(dismissNotification(errItem.id), true);
  assert.equal(dismissNotification(999999), false);
  assert.equal(unreadCount(), 3);
  assert.equal(highestUnreadSeverity(), "warn");

  // Dismissing warn drops to ok
  assert.equal(dismissNotification(warnItem.id), true);
  assert.equal(highestUnreadSeverity(), "ok");

  // markAllRead clears unread count & severity while keeping items
  assert.equal(markAllRead(), true);
  assert.equal(markAllRead(), false);
  assert.equal(unreadCount(), 0);
  assert.equal(highestUnreadSeverity(), "");
  assert.equal(listNotifications().length, 2);
  assert.equal(listNotifications()[0].id, okItem.id);
  assert.equal(listNotifications()[1].id, infoItem.id);

  // clearNotifications empties the list
  assert.equal(clearNotifications(), true);
  assert.equal(clearNotifications(), false);
  assert.equal(listNotifications().length, 0);
});

test("drawer state and subscribeNotifications pub/sub work and isolate errors", () => {
  resetStore();
  const seen = [];
  const unsubGood = subscribeNotifications((state) => {
    seen.push({
      count: state.items.length,
      unread: state.unread,
      severity: state.severity,
      drawerOpen: state.drawerOpen,
    });
  });
  const unsubBad = subscribeNotifications(() => {
    throw new Error("subscriber failure");
  });

  assert.equal(isDrawerOpen(), false);
  setDrawerOpen(true);
  assert.equal(isDrawerOpen(), true);
  setDrawerOpen(true); // no-op should not emit duplicate

  pushNotification({ message: "Saved", kind: "ok", ts: 5000 });
  markAllRead();
  setDrawerOpen(false);
  assert.equal(isDrawerOpen(), false);

  unsubGood();
  unsubBad();
  pushNotification({ message: "After unsub", kind: "info", ts: 6000 });

  assert.deepEqual(seen, [
    { count: 0, unread: 0, severity: "", drawerOpen: true },
    { count: 1, unread: 1, severity: "ok", drawerOpen: true },
    { count: 1, unread: 0, severity: "", drawerOpen: true },
    { count: 1, unread: 0, severity: "", drawerOpen: false },
  ]);
  resetStore();
});

test("web shell wires notifications.css, bell icon, desktop toast cards, and status bar drawer cleanly", () => {
  const indexHtml = fs.readFileSync(path.join(ROOT, "ark_studio/web/index.html"), "utf8");
  const appCssIdx = indexHtml.indexOf('./css/app.css');
  const notifCssIdx = indexHtml.indexOf('./css/notifications.css');
  const mobileCssIdx = indexHtml.indexOf('./css/mobile.css');
  assert.ok(appCssIdx !== -1 && notifCssIdx !== -1 && mobileCssIdx !== -1, "index.html must include app.css, notifications.css, mobile.css");
  assert.ok(appCssIdx < notifCssIdx && notifCssIdx < mobileCssIdx, "notifications.css must load after app.css and before mobile.css");

  const iconsJs = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/icons.js"), "utf8");
  assert.match(iconsJs, /\bbell\s*:\s*\[/);

  const css = fs.readFileSync(path.join(ROOT, "ark_studio/web/css/notifications.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  assert.match(css, /@media\s*\(min-width:\s*761px\)/);
  assert.match(css, /\.wb-status-item\.wb-notif-btn/);
  assert.match(css, /\.wb-notif-drawer/);
  // Follow repo CSS policies: no backdrop-filter blur, no raw font-size px/rem, no scrollbar-width:thin
  assert.equal(/backdrop-filter\s*:/i.test(css), false, "notifications.css must not use backdrop-filter");
  assert.equal(/scrollbar-color\s*:/i.test(css), false, "notifications.css must not set scrollbar-color");
  assert.equal(/font-size\s*:\s*\d*\.?\d+(?:px|rem)/i.test(css), false, "notifications.css must use semantic --fs-* tokens");

  const componentsJs = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/components.js"), "utf8");
  assert.match(componentsJs, /pushNotification\(/);
  assert.match(componentsJs, /isDrawerOpen\(\)/);
  assert.match(componentsJs, /mouseenter/);
  assert.match(componentsJs, /mouseleave/);
  assert.match(componentsJs, /toast-copy/);
  assert.match(componentsJs, /toast-close/);

  const workbenchJs = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/workbench.js"), "utf8");
  assert.match(workbenchJs, /wb-status-item wb-notif-btn/);
  assert.match(workbenchJs, /wb-notif-drawer/);
  assert.match(workbenchJs, /subscribeNotifications/);
  assert.match(workbenchJs, /markAllRead/);
  assert.match(workbenchJs, /Escape/);
});
