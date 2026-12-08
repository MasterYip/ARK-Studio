/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.IntentSender;
import android.content.SharedPreferences;
import android.content.pm.PackageInfo;
import android.content.pm.PackageInstaller;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;

import androidx.core.app.NotificationCompat;
import androidx.core.app.NotificationManagerCompat;

import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.R;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.HashSet;
import java.util.Set;
import java.util.concurrent.CopyOnWriteArraySet;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Finds, downloads, verifies and installs app updates.
 * Asks GitHub releases first so updates do not depend on any single ARK server;
 * the connected server's {@code /download/android-apps.json} manifest is the
 * fallback when GitHub cannot be reached. Downloaded APKs are verified against
 * their published SHA-256 and inspected for package, version code and signing
 * certificate before going to {@link PackageInstaller}.
 */
public final class Updater {
    public static final String CHANNEL = "ark_update";
    private static final String PREFS = "ark_update";
    private static final String KEY_AUTO = "auto";
    private static final String KEY_NOTIFIED = "notified";
    private static final String KEY_LAST = "last_check";
    private static final String KEY_CACHED_JSON = "cached_check_v1";
    private static final String KEY_DISMISSED = "dismissed_version_v1";
    private static final String KEY_SNOOZED_UNTIL = "snoozed_until_v1";
    private static final String KEY_SEEN_CODE = "last_seen_version_code_v1";
    private static final String KEY_SEEN_NAME = "last_seen_version_name_v1";
    private static final String KEY_UPDATED_FROM = "updated_notice_from_v1";
    private static final String KEY_UPDATED_TO = "updated_notice_to_v1";
    private static final int NOTIFY_ID = 0x41524b55;
    static final String ACTION_INSTALLED = "com.masteryip.arkstudio.update.INSTALL_STATUS";

    private static volatile Handler mainHandler;
    private static final AtomicBoolean AUTO_CHECK_RUNNING = new AtomicBoolean(false);
    private static final CopyOnWriteArraySet<Listener> LISTENERS = new CopyOnWriteArraySet<>();

    private static Handler main() {
        Handler h = mainHandler;
        if (h == null) {
            h = new Handler(Looper.getMainLooper());
            mainHandler = h;
        }
        return h;
    }

    private Updater() {
    }

    /** The result of one check. */
    public static final class Check {
        public UpdateModel.Entry entry;
        public int decision = UpdateModel.UNKNOWN;
        /** Base URL used for relative entry URLs ("" for GitHub). */
        public String base = "";
        public String error = "";
        public long checkedAt;
    }

    public interface Progress {
        void update(long done, long total);
    }

    public interface Listener {
        void onUpdateStateChanged();
    }

    public interface CheckCallback {
        void onComplete(Check check);
    }

    public static void addListener(Listener listener) {
        if (listener != null) LISTENERS.add(listener);
    }

    public static void removeListener(Listener listener) {
        if (listener != null) LISTENERS.remove(listener);
    }

    private static void notifyStateChanged() {
        if (LISTENERS.isEmpty()) return;
        main().post(() -> {
            for (Listener l : LISTENERS) {
                try {
                    l.onUpdateStateChanged();
                } catch (Throwable ignored) {
                }
            }
        });
    }

    // ------------------------------------------------------------- settings

    private static SharedPreferences prefs(Context c) {
        return c.getApplicationContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    public static boolean isPreviewBuild() {
        return "preview".equals(BuildConfig.BUILD_TYPE);
    }

    /** Kept for compatibility; preview builds now also inspect public releases cleanly (Plan A). */
    static boolean usesReleaseUpdates() {
        return !isPreviewBuild();
    }

    public static boolean autoCheck(Context c) {
        return prefs(c).getBoolean(KEY_AUTO, true);
    }

    public static void setAutoCheck(Context c, boolean on) {
        prefs(c).edit().putBoolean(KEY_AUTO, on).apply();
        UpdateWorker.sync(c);
        notifyStateChanged();
    }

    public static long lastCheck(Context c) {
        return prefs(c).getLong(KEY_LAST, 0);
    }

    public static long installedCode() {
        return BuildConfig.VERSION_CODE;
    }

    // --------------------------------------------------- version & prompt state

    /**
     * Records the running version so first launch after an in-place upgrade can show
     * a dismissible "Updated to vX.Y.Z" confirmation banner in About & Updates.
     */
    public static void recordVersionSeen(Context c) {
        SharedPreferences p = prefs(c);
        long prevCode = p.getLong(KEY_SEEN_CODE, -1L);
        String prevName = p.getString(KEY_SEEN_NAME, "");
        long curCode = installedCode();
        String curName = BuildConfig.VERSION_NAME;
        SharedPreferences.Editor ed = p.edit();
        boolean changed = false;
        if (prevCode > 0 && curCode > prevCode) {
            ed.putString(KEY_UPDATED_FROM, prevName);
            ed.putString(KEY_UPDATED_TO, curName);
            // Clear stale cached update if the installed build now meets or exceeds it.
            ed.remove(KEY_SNOOZED_UNTIL);
            changed = true;
        }
        if (prevCode != curCode || !curName.equals(prevName)) {
            ed.putLong(KEY_SEEN_CODE, curCode);
            ed.putString(KEY_SEEN_NAME, curName);
            changed = true;
        }
        if (changed) ed.apply();
    }

    /** Returns {previousVersionName, currentVersionName} if recently upgraded, else null. */
    public static String[] updatedNotice(Context c) {
        SharedPreferences p = prefs(c);
        String to = p.getString(KEY_UPDATED_TO, "");
        if (to == null || to.isEmpty()) return null;
        if (!to.equals(BuildConfig.VERSION_NAME)) {
            p.edit().remove(KEY_UPDATED_FROM).remove(KEY_UPDATED_TO).apply();
            return null;
        }
        return new String[]{p.getString(KEY_UPDATED_FROM, ""), to};
    }

    public static void dismissUpdatedNotice(Context c) {
        prefs(c).edit().remove(KEY_UPDATED_FROM).remove(KEY_UPDATED_TO).apply();
        notifyStateChanged();
    }

    /** Returns the last cached check re-evaluated against the currently installed version. */
    public static Check cachedCheck(Context c) {
        String raw = prefs(c).getString(KEY_CACHED_JSON, "");
        if (raw == null || raw.isEmpty()) return null;
        try {
            JSONObject obj = new JSONObject(raw);
            UpdateModel.Entry entry = UpdateModel.fromJson(obj.optJSONObject("entry"));
            if (entry == null) return null;
            Check out = new Check();
            out.entry = entry;
            out.base = obj.optString("base", "");
            out.checkedAt = obj.optLong("checked_at", lastCheck(c));
            out.decision = UpdateModel.decide(entry, installedCode(), BuildConfig.ARK_RELEASE);
            return out;
        } catch (Exception ignored) {
            return null;
        }
    }

    /** Returns the newer entry if cached and still newer than installed, else null. */
    public static UpdateModel.Entry cachedAvailable(Context c) {
        Check cached = cachedCheck(c);
        if (cached != null && cached.decision == UpdateModel.NEWER && cached.entry != null && cached.entry.usable()) {
            return cached.entry;
        }
        return null;
    }

    public static boolean hasPendingUpdate(Context c) {
        return cachedAvailable(c) != null;
    }

    public static String pendingVersionLabel(Context c) {
        UpdateModel.Entry e = cachedAvailable(c);
        return e == null ? "" : UpdateModel.label(e);
    }

    public static void dismissVersion(Context c, UpdateModel.Entry entry) {
        String key = UpdateModel.versionKey(entry);
        if (key.isEmpty()) return;
        prefs(c).edit().putString(KEY_DISMISSED, key).apply();
        notifyStateChanged();
    }

    public static void snoozePrompt(Context c) {
        long until = System.currentTimeMillis() + UpdatePromptPolicy.SNOOZE_DURATION_MS;
        prefs(c).edit().putLong(KEY_SNOOZED_UNTIL, until).apply();
    }

    public static boolean shouldShowPrompt(Context c, Check check) {
        if (check == null) return false;
        SharedPreferences p = prefs(c);
        return UpdatePromptPolicy.shouldShowPrompt(
                check.entry,
                check.decision,
                p.getString(KEY_DISMISSED, ""),
                p.getLong(KEY_SNOOZED_UNTIL, 0L),
                System.currentTimeMillis());
    }

    private static void saveCachedCheck(Context c, Check check) {
        SharedPreferences.Editor ed = prefs(c).edit();
        long now = System.currentTimeMillis();
        check.checkedAt = now;
        ed.putLong(KEY_LAST, now);
        if (check.entry != null && check.entry.usable()) {
            try {
                JSONObject obj = new JSONObject();
                obj.put("entry", UpdateModel.toJson(check.entry));
                obj.put("base", check.base == null ? "" : check.base);
                obj.put("checked_at", now);
                ed.putString(KEY_CACHED_JSON, obj.toString());
            } catch (Exception ignored) {
            }
        }
        ed.apply();
    }

    // ---------------------------------------------------------------- check

    /**
     * Foreground startup check: if auto-check is enabled and at least 12h elapsed since last check,
     * checks asynchronously on a background thread; otherwise immediately delivers the cached check
     * if a newer build is waiting to be prompted.
     */
    public static void checkIfDue(Context c, CheckCallback callback) {
        Context app = c.getApplicationContext();
        recordVersionSeen(app);
        long now = System.currentTimeMillis();
        boolean due = UpdatePromptPolicy.isAutoCheckDue(
                autoCheck(app), lastCheck(app), now, UpdatePromptPolicy.DEFAULT_CHECK_INTERVAL_MS);
        if (!due) {
            Check cached = cachedCheck(app);
            if (callback != null && cached != null) {
                main().post(() -> callback.onComplete(cached));
            }
            return;
        }
        if (!AUTO_CHECK_RUNNING.compareAndSet(false, true)) return;
        new Thread(() -> {
            try {
                Check res = check(app);
                if (callback != null) {
                    main().post(() -> callback.onComplete(res));
                }
            } finally {
                AUTO_CHECK_RUNNING.set(false);
            }
        }, "ark-auto-update").start();
    }

    /**
     * Asks GitHub (the public releases) first, so updates do not depend on any
     * ARK server; the connected server's manifest is only a fallback when
     * GitHub cannot be reached. Runs on a background thread.
     */
    public static Check check(Context c) {
        Context app = c.getApplicationContext();
        Check out = new Check();
        String key = UpdateModel.KEY;
        String githubError = "";
        try {
            JSONObject release = new JSONObject(fetchText(UpdateModel.GITHUB_LATEST, 4 << 20));
            out.entry = UpdateModel.parseGitHub(release, key, null);
            String sums = UpdateModel.sumsUrl(release);
            if (out.entry != null && out.entry.sha256.isEmpty() && !sums.isEmpty()) {
                out.entry = UpdateModel.parseGitHub(release, key, UpdateModel.parseSums(fetchText(sums, 256 << 10)));
            }
            if (out.entry != null && !out.entry.usable()) out.entry = null;
        } catch (Exception failed) {
            githubError = String.valueOf(failed.getMessage());
        }
        if (out.entry == null) {
            String base = UpdateServer.base(app);
            if (base != null && !base.isEmpty()) {
                try {
                    JSONObject manifest = new JSONObject(fetchText(join(base, UpdateModel.MANIFEST_PATH), 256 << 10));
                    UpdateModel.Entry entry = UpdateModel.parseServer(manifest, key);
                    if (entry != null && entry.usable()) {
                        out.entry = entry;
                        out.base = base;
                    }
                } catch (Exception failed) {
                    if (githubError.isEmpty()) githubError = String.valueOf(failed.getMessage());
                }
            }
            if (out.entry == null) out.error = githubError;
        }
        out.decision = UpdateModel.decide(out.entry, installedCode(), BuildConfig.ARK_RELEASE);
        saveCachedCheck(app, out);
        notifyStateChanged();
        return out;
    }

    static String join(String base, String path) {
        if (path.startsWith("http://") || path.startsWith("https://")) return path;
        String b = base;
        int hash = b.indexOf('#');
        if (hash >= 0) b = b.substring(0, hash);
        while (b.endsWith("/")) b = b.substring(0, b.length() - 1);
        return b + (path.startsWith("/") ? path : "/" + path);
    }

    /** Opens url following redirects, also between http and https (the server redirects to GitHub). */
    static HttpURLConnection open(String url) throws IOException {
        String current = url;
        for (int hops = 0; hops < 6; hops++) {
            HttpURLConnection conn = (HttpURLConnection) new URL(current).openConnection();
            conn.setConnectTimeout(10000);
            conn.setReadTimeout(30000);
            conn.setInstanceFollowRedirects(false);
            conn.setRequestProperty("User-Agent", "ARKStudioAndroid/" + BuildConfig.VERSION_NAME);
            int code = conn.getResponseCode();
            if (code >= 300 && code < 400) {
                String location = conn.getHeaderField("Location");
                conn.disconnect();
                if (location == null) throw new IOException("redirect without a location");
                current = new URL(new URL(current), location).toString();
                continue;
            }
            if (code != 200) {
                conn.disconnect();
                throw new IOException("HTTP " + code);
            }
            return conn;
        }
        throw new IOException("too many redirects");
    }

    static String fetchText(String url, int limit) throws IOException {
        HttpURLConnection conn = open(url);
        try (InputStream in = conn.getInputStream()) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buffer = new byte[16 * 1024];
            int n;
            while ((n = in.read(buffer)) > 0) {
                out.write(buffer, 0, n);
                if (out.size() > limit) throw new IOException("reply too large");
            }
            return new String(out.toByteArray(), StandardCharsets.UTF_8);
        } finally {
            conn.disconnect();
        }
    }

    // ------------------------------------------------------------- download

    /** Downloads the entry into the app's cache (no storage permission needed). */
    public static File download(Context c, Check check, Progress progress) throws IOException {
        File dir = new File(c.getCacheDir(), "updates");
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("no cache folder");
        File[] old = dir.listFiles();
        if (old != null) for (File f : old) //noinspection ResultOfMethodCallIgnored
            f.delete();
        File target = new File(dir, "update.apk");
        HttpURLConnection conn = open(join(check.base, check.entry.url));
        long total = conn.getContentLengthLong() > 0 ? conn.getContentLengthLong() : check.entry.size;
        try (InputStream in = conn.getInputStream(); OutputStream out = new FileOutputStream(target)) {
            byte[] buffer = new byte[64 * 1024];
            long done = 0;
            int n;
            while ((n = in.read(buffer)) > 0) {
                out.write(buffer, 0, n);
                done += n;
                if (done > (200L << 20)) throw new IOException("download too large");
                if (progress != null) progress.update(done, total);
            }
        } finally {
            conn.disconnect();
        }
        return target;
    }

    public static String sha256(File file) throws IOException {
        try (InputStream in = new FileInputStream(file)) {
            return UpdateModel.sha256Hex(in);
        }
    }

    // -------------------------------------------------------------- inspect

    /** The archive's package, version code and signer digests. */
    public static final class Archive {
        public String packageName = "";
        public long versionCode = -1;
        public String versionName = "";
        public Set<String> signers = new HashSet<>();
    }

    @SuppressWarnings("deprecation")
    public static Archive inspect(Context c, File apk) {
        Archive out = new Archive();
        PackageManager pm = c.getPackageManager();
        int flags = Build.VERSION.SDK_INT >= 28 ? PackageManager.GET_SIGNING_CERTIFICATES : PackageManager.GET_SIGNATURES;
        PackageInfo info = pm.getPackageArchiveInfo(apk.getAbsolutePath(), flags);
        if (info == null) return out;
        out.packageName = info.packageName == null ? "" : info.packageName;
        out.versionCode = Build.VERSION.SDK_INT >= 28 ? info.getLongVersionCode() : info.versionCode;
        out.versionName = info.versionName == null ? "" : info.versionName;
        out.signers = digests(info);
        return out;
    }

    /** SHA-256 digests of the installed app's signing certificates. */
    @SuppressWarnings("deprecation")
    public static Set<String> installedSigners(Context c) {
        try {
            int flags = Build.VERSION.SDK_INT >= 28 ? PackageManager.GET_SIGNING_CERTIFICATES : PackageManager.GET_SIGNATURES;
            return digests(c.getPackageManager().getPackageInfo(c.getPackageName(), flags));
        } catch (PackageManager.NameNotFoundException impossible) {
            return new HashSet<>();
        }
    }

    /** The APK's current signers (not past rotated keys), as Android compares them on install. */
    @SuppressWarnings("deprecation")
    static Set<String> digests(PackageInfo info) {
        Set<String> out = new HashSet<>();
        Signature[] signatures = null;
        if (Build.VERSION.SDK_INT >= 28 && info.signingInfo != null) {
            signatures = info.signingInfo.getApkContentsSigners();
        }
        if (signatures == null) signatures = info.signatures;
        if (signatures == null) return out;
        for (Signature s : signatures) out.add(UpdateModel.sha256Hex(s.toByteArray()));
        return out;
    }

    // -------------------------------------------------------------- install

    public static boolean mayInstall(Context c) {
        return Build.VERSION.SDK_INT < 26 || c.getPackageManager().canRequestPackageInstalls();
    }

    /** Hands the APK to the system installer; the result arrives in {@link InstallReceiver}. */
    public static void install(Context c, File apk) throws IOException {
        PackageInstaller installer = c.getPackageManager().getPackageInstaller();
        PackageInstaller.SessionParams params = new PackageInstaller.SessionParams(
                PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        params.setAppPackageName(c.getPackageName());
        params.setSize(apk.length());
        int id = installer.createSession(params);
        boolean committed = false;
        try (PackageInstaller.Session session = installer.openSession(id)) {
            try (InputStream in = new FileInputStream(apk); OutputStream out = session.openWrite("base.apk", 0, apk.length())) {
                byte[] buffer = new byte[64 * 1024];
                int n;
                while ((n = in.read(buffer)) > 0) out.write(buffer, 0, n);
                session.fsync(out);
            }
            Intent status = new Intent(c, InstallReceiver.class).setAction(ACTION_INSTALLED);
            int flags = PendingIntent.FLAG_UPDATE_CURRENT | (Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0);
            PendingIntent pending = PendingIntent.getBroadcast(c, id, status, flags);
            IntentSender sender = pending.getIntentSender();
            session.commit(sender);
            committed = true;
        } catch (Throwable err) {
            if (!committed) {
                try { installer.abandonSession(id); } catch (Throwable ignored) {}
            }
            if (err instanceof IOException) throw (IOException) err;
            if (err instanceof RuntimeException) throw (RuntimeException) err;
            throw new IOException("Install session failed", err);
        }
    }

    // --------------------------------------------------------- notification

    public static void ensureChannel(Context c) {
        NotificationManager manager = c.getSystemService(NotificationManager.class);
        if (manager == null || manager.getNotificationChannel(CHANNEL) != null) return;
        NotificationChannel channel = new NotificationChannel(CHANNEL, c.getString(R.string.update_channel),
                NotificationManager.IMPORTANCE_DEFAULT);
        channel.setDescription(c.getString(R.string.update_channel_desc));
        manager.createNotificationChannel(channel);
    }

    /** Posts "update available" once per version. */
    public static void notifyAvailable(Context c, UpdateModel.Entry entry) {
        String label = UpdateModel.label(entry);
        String key = UpdateModel.versionKey(entry);
        if (key.isEmpty() || key.equals(prefs(c).getString(KEY_NOTIFIED, ""))) return;
        ensureChannel(c);
        Intent open = new Intent(c, UpdateActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent pending = PendingIntent.getActivity(c, NOTIFY_ID, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        NotificationCompat.Builder b = new NotificationCompat.Builder(c, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_ark)
                .setContentTitle(c.getString(R.string.update_notify_title))
                .setContentText(c.getString(R.string.update_notify_text, label))
                .setAutoCancel(true)
                .setContentIntent(pending);
        try {
            NotificationManagerCompat.from(c).notify(NOTIFY_ID, b.build());
            prefs(c).edit().putString(KEY_NOTIFIED, key).apply();
        } catch (SecurityException noPermission) {
            // notifications not allowed: the in-app prompt and settings screen still show the update
        }
    }
}
