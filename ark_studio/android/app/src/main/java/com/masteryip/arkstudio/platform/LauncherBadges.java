/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;

import androidx.core.app.NotificationCompat;
import androidx.core.app.NotificationManagerCompat;

import com.masteryip.arkstudio.AppLanguage;
import com.masteryip.arkstudio.MainActivity;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ShellActivity;
import com.masteryip.arkstudio.model.LauncherBadgePolicy;
import com.masteryip.arkstudio.model.NotifyFeed;

import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Updates the Android home-screen app icon unread badge ("桌面应用消息气泡") across both
 * standard Android 8–15 launchers (Pixel/AOSP/Xiaomi HyperOS/MIUI/OnePlus) and OEM launcher APIs
 * (Huawei HarmonyOS/EMUI, Honor MagicOS, Vivo OriginOS, OPPO/Realme ColorOS, Samsung OneUI).
 *
 * <p>Uses a silent {@link NotificationManager#IMPORTANCE_DEFAULT} channel ({@link #CH_BADGE})
 * because {@code IMPORTANCE_LOW} channels are excluded from launcher icon badges by MIUI/HyperOS,
 * ColorOS, OriginOS, HarmonyOS, and OneUI.</p>
 *
 * <p>T-0360 hardening:
 * <ul>
 *   <li>Floors requested badge counts with active status-bar alert notifications via
 *       {@link LauncherBadgePolicy} so background widget refreshes or stale caches never zero out
 *       the Huawei/OEM badge while real alerts remain in the status bar.</li>
 *   <li>Runs notification mutations <em>before</em> OEM {@code change_badge} calls, avoids
 *       spurious {@code cancel(BADGE_NOTIFICATION_ID)} calls when absent, and schedules a
 *       coalesced 300 ms follow-up OEM sync after notification changes so HarmonyOS's async
 *       NotificationListener cannot clobber the numeric badge.</li>
 *   <li>Persists lightweight diagnostics so {@code NotifySettingsActivity} can report exact
 *       channel badge state and Huawei/Honor {@code change_badge} outcomes.</li>
 * </ul>
 */
public final class LauncherBadges {
    private static final String LEGACY_CH_BADGE = "ark_unread_badge";
    public static final String CH_BADGE = "ark_unread_badge_v2";
    public static final int BADGE_NOTIFICATION_ID = 0x41524B01;
    public static final int TEST_BADGE_NOTIFICATION_ID = 0x41524B02;

    private static final String DIAG_PREFS = "ark_launcher_badge_diag";
    private static final long OEM_REAPPLY_DELAY_MS = 300L;
    private static final int FLAG_RECEIVER_INCLUDE_BACKGROUND = 0x01000000;

    private static final ScheduledExecutorService WORKER = Executors.newSingleThreadScheduledExecutor(r -> {
        Thread t = new Thread(r, "ark-launcher-badge");
        t.setDaemon(true);
        return t;
    });
    private static final AtomicInteger LAST_COUNT = new AtomicInteger(-1);
    private static final AtomicLong GENERATION = new AtomicLong(0L);

    private LauncherBadges() {}

    /** Snapshot of launcher badge health & last OEM call result for settings diagnostics. */
    public static final class Diagnostics {
        public final int effectiveCount;
        public final int activeAlerts;
        public final boolean notificationsEnabled;
        public final boolean permissionGranted;
        public final int badgeChannelsEnabled;
        public final int badgeChannelsTotal;
        public final String packageName;
        public final String launcherClass;
        public final String huaweiStatus;
        public final String honorStatus;
        public final long updatedAtMs;

        Diagnostics(int effectiveCount,
                    int activeAlerts,
                    boolean notificationsEnabled,
                    boolean permissionGranted,
                    int badgeChannelsEnabled,
                    int badgeChannelsTotal,
                    String packageName,
                    String launcherClass,
                    String huaweiStatus,
                    String honorStatus,
                    long updatedAtMs) {
            this.effectiveCount = effectiveCount;
            this.activeAlerts = activeAlerts;
            this.notificationsEnabled = notificationsEnabled;
            this.permissionGranted = permissionGranted;
            this.badgeChannelsEnabled = badgeChannelsEnabled;
            this.badgeChannelsTotal = badgeChannelsTotal;
            this.packageName = packageName;
            this.launcherClass = launcherClass;
            this.huaweiStatus = huaweiStatus;
            this.honorStatus = honorStatus;
            this.updatedAtMs = updatedAtMs;
        }
    }

    /**
     * Ensures the silent badge notification channel exists with {@code IMPORTANCE_DEFAULT} and
     * {@code setShowBadge(true)} (zero sound, zero vibration, zero lights) so OEM launchers
     * reliably render numeric unread bubbles on the home-screen app icon.
     */
    public static void ensureBadgeChannel(Context c) {
        if (c == null || Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return;
        NotificationManager mgr = c.getSystemService(NotificationManager.class);
        if (mgr == null) return;
        try {
            if (mgr.getNotificationChannel(LEGACY_CH_BADGE) != null) {
                mgr.deleteNotificationChannel(LEGACY_CH_BADGE);
            }
        } catch (Throwable ignored) {}
        if (mgr.getNotificationChannel(CH_BADGE) != null) return;
        Context lc = AppLanguage.localizedContext(c);
        NotificationChannel ch = new NotificationChannel(
                CH_BADGE,
                lc.getString(R.string.notify_ch_badge),
                NotificationManager.IMPORTANCE_DEFAULT);
        ch.setDescription(lc.getString(R.string.notify_ch_badge_desc));
        ch.setShowBadge(true);
        ch.setSound(null, null);
        ch.enableVibration(false);
        ch.enableLights(false);
        mgr.createNotificationChannel(ch);
    }

    /** Returns the most recently synced launcher unread count (0 if none yet). */
    public static int lastCount() {
        return Math.max(0, LAST_COUNT.get());
    }

    /**
     * Synchronizes the home-screen app icon unread badge count when the count changes (updates
     * notification carriers and OEM launcher APIs, floored by active status-bar alerts).
     */
    public static void sync(Context c, int rawCount) {
        if (c == null) return;
        final int count = LauncherBadgePolicy.clamp(rawCount);
        if (LAST_COUNT.get() == count && count > 0) return;
        dispatch(c, count, false, false);
    }

    /**
     * Forces a fresh launcher badge sync regardless of cached count (used on {@code onStop} when
     * exiting to the Home screen and immediately after granting {@code POST_NOTIFICATIONS}).
     */
    public static void syncForce(Context c, int rawCount) {
        if (c == null) return;
        final int count = LauncherBadgePolicy.clamp(rawCount);
        dispatch(c, count, true, false);
    }

    /**
     * Updates launcher badges after a background poll or widget refresh, automatically preserving
     * any active status-bar ARK alerts so widget refreshes never clobber the icon badge to zero.
     */
    public static void syncFromPoll(Context c, int rawCount) {
        syncFromPoll(c, rawCount, false);
    }

    /**
     * Updates launcher badges after a background poll, scheduling a delayed OEM re-apply when
     * {@code externalNotifyMutated} is {@code true} (new notifications were just posted/cancelled).
     */
    public static void syncFromPoll(Context c, int rawCount, boolean externalNotifyMutated) {
        if (c == null) return;
        final int count = LauncherBadgePolicy.clamp(rawCount);
        dispatch(c, count, false, externalNotifyMutated);
    }

    /** Clears launcher icon badges and cancels the silent badge notification immediately. */
    public static void clear(Context c) {
        if (c == null) return;
        final long gen = GENERATION.incrementAndGet();
        LAST_COUNT.set(0);
        final Context app = c.getApplicationContext();
        WORKER.execute(() -> {
            try {
                NotificationManagerCompat mgr = NotificationManagerCompat.from(app);
                mgr.cancel(BADGE_NOTIFICATION_ID);
                mgr.cancel(TEST_BADGE_NOTIFICATION_ID);
            } catch (Throwable ignored) {}
            applyOemBadges(app, 0, 0);
            WORKER.schedule(() -> {
                if (GENERATION.get() == gen) {
                    applyOemBadges(app, 0, 0);
                }
            }, OEM_REAPPLY_DELAY_MS, TimeUnit.MILLISECONDS);
        });
    }

    /**
     * Posts a visible test notification carrying {@code testCount} and forces an OEM badge sync,
     * then invokes {@code onDone} on the main thread so settings UI can show fresh diagnostics.
     */
    public static void sendTestBadge(Context c, int testCount, Runnable onDone) {
        if (c == null) return;
        final int count = Math.max(1, LauncherBadgePolicy.clamp(testCount));
        final long gen = GENERATION.incrementAndGet();
        final Context app = c.getApplicationContext();
        WORKER.execute(() -> {
            Notifications.ensureChannels(app);
            if (Notifications.permitted(app)) {
                Context lc = AppLanguage.localizedContext(app);
                Intent open = ShellActivity.intent(app, ShellActivity.SIMPLE_TAB_FEED);
                open.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
                PendingIntent pending = PendingIntent.getActivity(app, TEST_BADGE_NOTIFICATION_ID, open,
                        PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
                Notification n = new NotificationCompat.Builder(app, NotifyFeed.CH_REVIEW)
                        .setSmallIcon(R.drawable.ic_stat_ark)
                        .setContentTitle(lc.getString(R.string.notify_badge_test_title))
                        .setContentText(lc.getString(R.string.notify_badge_test_body, count))
                        .setNumber(count)
                        .setBadgeIconType(NotificationCompat.BADGE_ICON_SMALL)
                        .setPriority(NotificationCompat.PRIORITY_DEFAULT)
                        .setAutoCancel(true)
                        .setContentIntent(pending)
                        .build();
                applyXiaomiCount(n, count);
                try {
                    NotificationManagerCompat.from(app).notify(TEST_BADGE_NOTIFICATION_ID, n);
                } catch (SecurityException ignored) {}
            }
            List<LauncherBadgePolicy.ActiveNotice> active = Notifications.activeNotices(app);
            int activeAlerts = LauncherBadgePolicy.countActiveAlerts(active, BADGE_NOTIFICATION_ID);
            int effective = LauncherBadgePolicy.effectiveCount(count, activeAlerts);
            LAST_COUNT.set(effective);
            applyOemBadges(app, effective, activeAlerts);
            WORKER.schedule(() -> {
                if (GENERATION.get() == gen) {
                    applyOemBadges(app, effective, activeAlerts);
                }
            }, OEM_REAPPLY_DELAY_MS, TimeUnit.MILLISECONDS);
            if (onDone != null) {
                new Handler(Looper.getMainLooper()).post(onDone);
            }
        });
    }

    /** Returns live notification/channel badge status combined with the last OEM call outcome. */
    public static Diagnostics diagnostics(Context c) {
        Context app = c.getApplicationContext();
        boolean perm = Notifications.permitted(app);
        boolean enabled = false;
        try {
            enabled = NotificationManagerCompat.from(app).areNotificationsEnabled();
        } catch (Throwable ignored) {}
        int chEnabled = 0;
        int chTotal = 0;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notifications.ensureChannels(app);
            NotificationManager nm = app.getSystemService(NotificationManager.class);
            String[] ids = {
                    NotifyFeed.CH_REVIEW,
                    NotifyFeed.CH_DECISION,
                    NotifyFeed.CH_SESSION,
                    NotifyFeed.CH_SESSION_DONE,
                    NotifyFeed.CH_ASSIGNED,
                    CH_BADGE
            };
            if (nm != null) {
                for (String id : ids) {
                    NotificationChannel ch = nm.getNotificationChannel(id);
                    if (ch != null) {
                        chTotal++;
                        if (ch.canShowBadge() && ch.getImportance() != NotificationManager.IMPORTANCE_NONE) {
                            chEnabled++;
                        }
                    }
                }
            }
        }
        List<LauncherBadgePolicy.ActiveNotice> active = Notifications.activeNotices(app);
        int activeAlerts = LauncherBadgePolicy.countActiveAlerts(active, BADGE_NOTIFICATION_ID);
        SharedPreferences sp = app.getSharedPreferences(DIAG_PREFS, Context.MODE_PRIVATE);
        int savedCount = sp.getInt("count", 0);
        int liveCount = Math.max(Math.max(0, LAST_COUNT.get()), Math.max(savedCount, activeAlerts));
        return new Diagnostics(
                liveCount,
                activeAlerts,
                enabled,
                perm,
                chEnabled,
                chTotal,
                sp.getString("pkg", app.getPackageName()),
                sp.getString("cls", resolveLauncherClass(app)),
                sp.getString("huawei", "n/a"),
                sp.getString("honor", "n/a"),
                sp.getLong("ts", 0L));
    }

    /** True on Huawei / Honor devices where OEM launcher badge permissions & settings apply. */
    public static boolean isHuaweiOrHonorDevice() {
        String m = (Build.MANUFACTURER == null ? "" : Build.MANUFACTURER).toLowerCase(Locale.ROOT);
        String b = (Build.BRAND == null ? "" : Build.BRAND).toLowerCase(Locale.ROOT);
        return m.contains("huawei") || b.contains("huawei")
                || m.contains("honor") || b.contains("honor");
    }

    private static void dispatch(Context c, int requestedCount, boolean forceRepost, boolean externalNotifyMutated) {
        final long gen = GENERATION.incrementAndGet();
        final Context app = c.getApplicationContext();
        WORKER.execute(() -> {
            List<LauncherBadgePolicy.ActiveNotice> active = Notifications.activeNotices(app);
            int activeAlerts = LauncherBadgePolicy.countActiveAlerts(active, BADGE_NOTIFICATION_ID);
            int effectiveCount = LauncherBadgePolicy.effectiveCount(requestedCount, activeAlerts);
            LAST_COUNT.set(effectiveCount);

            // 1. Apply notification-channel mutations FIRST so OEM change_badge is not clobbered.
            boolean mutated = syncBadgeNotification(app, effectiveCount, forceRepost, active);
            // 2. Push OEM launcher counts AFTER notification updates.
            applyOemBadges(app, effectiveCount, activeAlerts);
            // 3. If notifications just changed, re-apply OEM counts after HarmonyOS's async listener settles.
            if (mutated || externalNotifyMutated) {
                WORKER.schedule(() -> {
                    if (GENERATION.get() == gen) {
                        applyOemBadges(app, effectiveCount, activeAlerts);
                    }
                }, OEM_REAPPLY_DELAY_MS, TimeUnit.MILLISECONDS);
            }
        });
    }

    /**
     * Applies Xiaomi MIUI / HyperOS {@code extraNotification.setMessageCount(count)} via reflection
     * so Xiaomi launchers display the exact numeric unread bubble on the desktop app icon.
     */
    public static void applyXiaomiCount(Notification notification, int count) {
        if (notification == null) return;
        int safe = LauncherBadgePolicy.clamp(count);
        try {
            Field field = notification.getClass().getDeclaredField("extraNotification");
            field.setAccessible(true);
            Object extra = field.get(notification);
            if (extra != null) {
                Method method = extra.getClass().getDeclaredMethod("setMessageCount", int.class);
                method.invoke(extra, safe);
            }
        } catch (Throwable ignored) {
            // Not MIUI / HyperOS or field unavailable.
        }
    }

    /**
     * Updates the silent badge carrier notification only when needed; returns {@code true} if a
     * notification was posted or cancelled.
     */
    private static boolean syncBadgeNotification(
            Context app,
            int count,
            boolean forceRepost,
            List<LauncherBadgePolicy.ActiveNotice> active) {
        NotificationManagerCompat mgr = NotificationManagerCompat.from(app);
        boolean syntheticActive = false;
        boolean hasOtherArkNotifications = false;
        if (active != null) {
            for (LauncherBadgePolicy.ActiveNotice n : active) {
                if (n == null) continue;
                if (n.id == BADGE_NOTIFICATION_ID) {
                    syntheticActive = true;
                } else {
                    hasOtherArkNotifications = true;
                }
            }
        }

        if (LauncherBadgePolicy.shouldCancelSyntheticBadge(count, hasOtherArkNotifications, forceRepost, syntheticActive)) {
            try {
                mgr.cancel(BADGE_NOTIFICATION_ID);
                return true;
            } catch (Throwable ignored) {
                return false;
            }
        }

        if (!LauncherBadgePolicy.shouldPostSyntheticBadge(count, hasOtherArkNotifications, forceRepost)) {
            return false;
        }
        if (!Notifications.permitted(app)) return false;

        ensureBadgeChannel(app);
        Context lc = AppLanguage.localizedContext(app);
        Intent open = ShellActivity.intent(app, ShellActivity.SIMPLE_TAB_FEED);
        open.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent pending = PendingIntent.getActivity(app, BADGE_NOTIFICATION_ID, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification notification = new NotificationCompat.Builder(app, CH_BADGE)
                .setSmallIcon(R.drawable.ic_stat_ark)
                .setContentTitle(lc.getString(R.string.app_name))
                .setContentText(lc.getString(R.string.launcher_badge_summary, count))
                .setNumber(count)
                .setBadgeIconType(NotificationCompat.BADGE_ICON_SMALL)
                .setPriority(NotificationCompat.PRIORITY_DEFAULT)
                .setOnlyAlertOnce(true)
                .setAutoCancel(true)
                .setContentIntent(pending)
                .build();
        applyXiaomiCount(notification, count);
        try {
            mgr.notify(BADGE_NOTIFICATION_ID, notification);
            return true;
        } catch (SecurityException ignored) {
            // Notification permission revoked concurrently.
            return false;
        }
    }

    @android.annotation.SuppressLint("WrongConstant")
    private static void applyOemBadges(Context app, int count, int activeAlerts) {
        String pkg = app.getPackageName();
        String launcherClass = resolveLauncherClass(app);

        // 1. Huawei (HarmonyOS / EMUI)
        String huaweiStatus;
        try {
            Bundle extra = new Bundle();
            extra.putString("package", pkg);
            extra.putString("class", launcherClass);
            extra.putInt("badgenumber", count);
            Bundle res = app.getContentResolver().call(
                    Uri.parse("content://com.huawei.android.launcher.settings/badge/"),
                    "change_badge", null, extra);
            huaweiStatus = res != null ? "ok" : "ok(null)";
        } catch (Throwable t) {
            huaweiStatus = formatDiagError(t);
        }

        // 2. Honor (MagicOS)
        String honorStatus;
        try {
            Bundle extra = new Bundle();
            extra.putString("package", pkg);
            extra.putString("class", launcherClass);
            extra.putInt("badgenumber", count);
            Bundle res = app.getContentResolver().call(
                    Uri.parse("content://com.hihonor.android.launcher.settings/badge/"),
                    "change_badge", null, extra);
            honorStatus = res != null ? "ok" : "ok(null)";
        } catch (Throwable t) {
            honorStatus = formatDiagError(t);
        }

        // 3. OPPO / OnePlus / Realme (ColorOS)
        try {
            Bundle extra = new Bundle();
            extra.putInt("app_badge_count", count);
            extra.putString("packageName", pkg);
            app.getContentResolver().call(
                    Uri.parse("content://com.android.badge/badge"),
                    "setAppBadgeCount", null, extra);
        } catch (Throwable ignored) {}
        try {
            Intent oppo = new Intent("com.oppo.unsettledevent");
            oppo.putExtra("pakeageName", pkg); // OPPO's historical spelling
            oppo.putExtra("packageName", pkg);
            oppo.putExtra("number", count);
            oppo.putExtra("upgradeNumber", count);
            oppo.addFlags(FLAG_RECEIVER_INCLUDE_BACKGROUND);
            app.sendBroadcast(oppo);
        } catch (Throwable ignored) {}

        // 4. Vivo / iQOO (OriginOS / FuntouchOS)
        try {
            Intent vivo = new Intent("launcher.action.CHANGE_APPLICATION_NOTIFICATION_NUM");
            vivo.putExtra("packageName", pkg);
            vivo.putExtra("className", launcherClass);
            vivo.putExtra("notificationNum", count);
            vivo.addFlags(FLAG_RECEIVER_INCLUDE_BACKGROUND);
            app.sendBroadcast(vivo);
        } catch (Throwable ignored) {}

        // 5. Samsung (OneUI / TouchWiz)
        try {
            Intent samsung = new Intent("android.intent.action.BADGE_COUNT_UPDATE");
            samsung.putExtra("badge_count", count);
            samsung.putExtra("badge_count_package_name", pkg);
            samsung.putExtra("badge_count_class_name", launcherClass);
            app.sendBroadcast(samsung);
        } catch (Throwable ignored) {}

        // 6. Sony / ZUK / generic legacy launchers
        try {
            Bundle zuk = new Bundle();
            zuk.putInt("app_badge_count", count);
            app.getContentResolver().call(
                    Uri.parse("content://com.android.badge/badge"),
                    "setAppBadgeCount", null, zuk);
        } catch (Throwable ignored) {}

        try {
            app.getSharedPreferences(DIAG_PREFS, Context.MODE_PRIVATE)
                    .edit()
                    .putInt("count", count)
                    .putInt("alerts", activeAlerts)
                    .putString("pkg", pkg)
                    .putString("cls", launcherClass)
                    .putString("huawei", huaweiStatus)
                    .putString("honor", honorStatus)
                    .putLong("ts", System.currentTimeMillis())
                    .apply();
        } catch (Throwable ignored) {}
    }

    private static String formatDiagError(Throwable t) {
        if (t == null) return "error";
        String name = t.getClass().getSimpleName();
        String msg = t.getMessage();
        if (msg == null || msg.trim().isEmpty()) return "err:" + name;
        String clean = msg.trim().replace('\n', ' ');
        if (clean.length() > 72) clean = clean.substring(0, 72) + "…";
        return "err:" + name + ":" + clean;
    }

    private static String resolveLauncherClass(Context app) {
        try {
            Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
            if (launch != null && launch.getComponent() != null) {
                return launch.getComponent().getClassName();
            }
        } catch (Throwable ignored) {}
        return MainActivity.class.getName();
    }
}
