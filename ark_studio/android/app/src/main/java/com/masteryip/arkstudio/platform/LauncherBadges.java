package com.masteryip.arkstudio.platform;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;

import androidx.core.app.NotificationCompat;
import androidx.core.app.NotificationManagerCompat;

import com.masteryip.arkstudio.AppLanguage;
import com.masteryip.arkstudio.MainActivity;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ShellActivity;

import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Updates the Android home-screen app icon unread badge ("桌面应用消息气泡") across both
 * standard Android 8–15 launchers (Pixel/AOSP/Xiaomi HyperOS/MIUI/OnePlus) and OEM launcher APIs
 * (Huawei HarmonyOS/EMUI, Honor MagicOS, Vivo OriginOS, OPPO/Realme ColorOS, Samsung OneUI).
 *
 * <p>Uses a silent {@link NotificationManager#IMPORTANCE_DEFAULT} channel ({@link #CH_BADGE})
 * because {@code IMPORTANCE_LOW} channels are excluded from launcher icon badges by MIUI/HyperOS,
 * ColorOS, OriginOS, HarmonyOS, and OneUI.</p>
 */
public final class LauncherBadges {
    private static final String LEGACY_CH_BADGE = "ark_unread_badge";
    public static final String CH_BADGE = "ark_unread_badge_v2";
    public static final int BADGE_NOTIFICATION_ID = 0x41524B01;

    private static final int FLAG_RECEIVER_INCLUDE_BACKGROUND = 0x01000000;
    private static final ExecutorService WORKER = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "ark-launcher-badge");
        t.setDaemon(true);
        return t;
    });
    private static final AtomicInteger LAST_COUNT = new AtomicInteger(-1);

    private LauncherBadges() {}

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
     * OEM launcher APIs and posts/cancels the silent badge notification).
     */
    public static void sync(Context c, int rawCount) {
        if (c == null) return;
        final int count = Math.max(0, Math.min(999, rawCount));
        if (LAST_COUNT.getAndSet(count) == count) return;
        dispatch(c, count, false);
    }

    /**
     * Forces a fresh launcher badge sync regardless of cached count (used on {@code onStop} when
     * exiting to the Home screen and immediately after granting {@code POST_NOTIFICATIONS}, which
     * MIUI/HyperOS and ColorOS rely on to display numeric icon bubbles).
     */
    public static void syncForce(Context c, int rawCount) {
        if (c == null) return;
        final int count = Math.max(0, Math.min(999, rawCount));
        LAST_COUNT.set(count);
        dispatch(c, count, true);
    }

    /**
     * Updates launcher badges after a background poll or widget refresh. Always ensures the
     * badge-carrying silent notification is posted when {@code count > 0} and no other ARK alert
     * notification is already active, so background updates never poison {@link #LAST_COUNT}.
     */
    public static void syncFromPoll(Context c, int rawCount) {
        if (c == null) return;
        final int count = Math.max(0, Math.min(999, rawCount));
        LAST_COUNT.set(count);
        dispatch(c, count, false);
    }

    /** Clears launcher icon badges and cancels the silent badge notification immediately. */
    public static void clear(Context c) {
        if (c == null) return;
        LAST_COUNT.set(0);
        final Context app = c.getApplicationContext();
        WORKER.execute(() -> {
            applyOemBadges(app, 0);
            try {
                NotificationManagerCompat.from(app).cancel(BADGE_NOTIFICATION_ID);
            } catch (Throwable ignored) {}
        });
    }

    private static void dispatch(Context c, int count, boolean forceRepost) {
        final Context app = c.getApplicationContext();
        WORKER.execute(() -> {
            applyOemBadges(app, count);
            syncBadgeNotification(app, count, forceRepost);
        });
    }

    /**
     * Applies Xiaomi MIUI / HyperOS {@code extraNotification.setMessageCount(count)} via reflection
     * so Xiaomi launchers display the exact numeric unread bubble on the desktop app icon.
     */
    public static void applyXiaomiCount(Notification notification, int count) {
        if (notification == null) return;
        int safe = Math.max(0, Math.min(999, count));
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

    private static void syncBadgeNotification(Context app, int count, boolean forceRepost) {
        NotificationManagerCompat mgr = NotificationManagerCompat.from(app);
        if (count <= 0) {
            try { mgr.cancel(BADGE_NOTIFICATION_ID); } catch (Throwable ignored) {}
            return;
        }
        if (!Notifications.permitted(app)) return;

        // If regular ARK alert notifications are already active and we aren't force-syncing on
        // background exit, keep those notifications carrying the badge without extra tray noise.
        Set<Integer> active = Notifications.activeIds(app);
        boolean hasOtherArkNotifications = false;
        if (active != null) {
            for (Integer id : active) {
                if (id != null && id != BADGE_NOTIFICATION_ID) {
                    hasOtherArkNotifications = true;
                    break;
                }
            }
        }
        if (hasOtherArkNotifications && !forceRepost) {
            try { mgr.cancel(BADGE_NOTIFICATION_ID); } catch (Throwable ignored) {}
            return;
        }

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
        } catch (SecurityException ignored) {
            // Notification permission revoked concurrently.
        }
    }

    @android.annotation.SuppressLint("WrongConstant")
    private static void applyOemBadges(Context app, int count) {
        String pkg = app.getPackageName();
        String launcherClass = resolveLauncherClass(app);

        // 1. Huawei (HarmonyOS / EMUI)
        try {
            Bundle extra = new Bundle();
            extra.putString("package", pkg);
            extra.putString("class", launcherClass);
            extra.putInt("badgenumber", count);
            app.getContentResolver().call(
                    Uri.parse("content://com.huawei.android.launcher.settings/badge/"),
                    "change_badge", null, extra);
        } catch (Throwable ignored) {}

        // 2. Honor (MagicOS)
        try {
            Bundle extra = new Bundle();
            extra.putString("package", pkg);
            extra.putString("class", launcherClass);
            extra.putInt("badgenumber", count);
            app.getContentResolver().call(
                    Uri.parse("content://com.hihonor.android.launcher.settings/badge/"),
                    "change_badge", null, extra);
        } catch (Throwable ignored) {}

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
