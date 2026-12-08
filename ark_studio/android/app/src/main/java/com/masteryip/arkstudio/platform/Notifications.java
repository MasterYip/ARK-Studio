/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.Rect;
import android.graphics.RectF;
import android.os.Build;

import androidx.annotation.NonNull;
import androidx.core.app.NotificationCompat;
import androidx.core.app.NotificationManagerCompat;
import androidx.work.BackoffPolicy;
import androidx.work.Constraints;
import androidx.work.ExistingPeriodicWorkPolicy;
import androidx.work.NetworkType;
import androidx.work.PeriodicWorkRequest;
import androidx.work.WorkManager;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

import com.masteryip.arkstudio.AppLanguage;
import com.masteryip.arkstudio.NotifyOpenActivity;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.RunActivity;
import com.masteryip.arkstudio.ShellActivity;
import com.masteryip.arkstudio.TaskActivity;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.ServerEntry;
import com.masteryip.arkstudio.data.ServerUrl;
import com.masteryip.arkstudio.model.LauncherBadgePolicy;
import com.masteryip.arkstudio.model.NotifyFeed;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.Watch;
import com.masteryip.arkstudio.ui.Images;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Calendar;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * Opt-in notifications without FCM (no Google services in China): a
 * WorkManager periodic job (15 minutes, network required, exponential
 * backoff on errors) plus a one-off check when the app comes to the
 * foreground read each signed-in server's feed ({@code GET
 * /api/notifications}) and post what needs the person: new reviews,
 * decisions and approval requests, session errors. Notifications are grouped
 * per server and project with a summary; tapping one opens the item
 * ({@link NotifyOpenActivity}). Servers without the feed fall back to the
 * older run / review / GPU diff of {@link Watch} for the selected project.
 */
public final class Notifications {
    /** Channel of the older diff ({@link Watch}) for servers without the feed. */
    public static final String CHANNEL = "ark_activity";
    private static final String WORK = "ark_poll";
    private static final String WATCH_PREFS = "ark_watch";
    private static final String FEED_PREFS = "ark_feed";
    private static final String KEY_SETTINGS = "settings";
    private static final String KEY_LAST_POLL = "last_poll";
    private static final long NOW_THROTTLE_MS = 60_000;
    private static final String GROUP_PREFIX = "ark:";

    private Notifications() {
    }

    // ------------------------------------------------------------ channels

    public static void ensureChannels(Context c) {
        NotificationManager manager = c.getSystemService(NotificationManager.class);
        if (manager == null) return;
        channel(manager, NotifyFeed.CH_REVIEW, c.getString(R.string.notify_ch_review),
                c.getString(R.string.notify_ch_review_desc), NotificationManager.IMPORTANCE_DEFAULT);
        channel(manager, NotifyFeed.CH_DECISION, c.getString(R.string.notify_ch_decision),
                c.getString(R.string.notify_ch_decision_desc), NotificationManager.IMPORTANCE_HIGH);
        channel(manager, NotifyFeed.CH_SESSION, c.getString(R.string.notify_ch_session),
                c.getString(R.string.notify_ch_session_desc), NotificationManager.IMPORTANCE_HIGH);
        channel(manager, NotifyFeed.CH_SESSION_DONE, c.getString(R.string.notify_ch_session_done),
                c.getString(R.string.notify_ch_session_done_desc), NotificationManager.IMPORTANCE_DEFAULT);
        channel(manager, NotifyFeed.CH_ASSIGNED, c.getString(R.string.notify_ch_assigned),
                c.getString(R.string.notify_ch_assigned_desc), NotificationManager.IMPORTANCE_DEFAULT);
        channel(manager, NotifyFeed.CH_OTHER, c.getString(R.string.notify_ch_other),
                c.getString(R.string.notify_ch_other_desc), NotificationManager.IMPORTANCE_LOW);
        channel(manager, CHANNEL, c.getString(R.string.notify_channel), c.getString(R.string.notify_channel_desc),
                NotificationManager.IMPORTANCE_DEFAULT);
        LauncherBadges.ensureBadgeChannel(c);
    }

    /** Older name, kept for callers. */
    public static void ensureChannel(Context c) {
        ensureChannels(c);
    }

    private static void channel(NotificationManager manager, String id, String name, String desc, int importance) {
        if (manager.getNotificationChannel(id) != null) return;
        NotificationChannel channel = new NotificationChannel(id, name, importance);
        channel.setDescription(desc);
        channel.setShowBadge(true);
        manager.createNotificationChannel(channel);
    }

    public static boolean permitted(Context c) {
        return Build.VERSION.SDK_INT < 33 || c.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                == PackageManager.PERMISSION_GRANTED;
    }

    // ---------------------------------------------------------- scheduling

    private static Constraints network() {
        return new Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build();
    }

    public static void schedulePolling(Context c) {
        PeriodicWorkRequest request = new PeriodicWorkRequest.Builder(PollWorker.class, 15, TimeUnit.MINUTES)
                .setConstraints(network())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.MINUTES)
                .build();
        WorkManager.getInstance(c.getApplicationContext())
                .enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.KEEP, request);
    }

    public static void cancelPolling(Context c) {
        WorkManager.getInstance(c.getApplicationContext()).cancelUniqueWork(WORK);
    }

    /** Re-arm on app start when enabled and signed in. */
    public static void sync(Context c) {
        if (Accounts.notificationsEnabled(c) && Accounts.active(c) != null) schedulePolling(c);
        else cancelPolling(c);
    }

    private static final java.util.concurrent.atomic.AtomicBoolean CHECKING =
            new java.util.concurrent.atomic.AtomicBoolean();

    /**
     * One check now (app opened or resumed), at most once a minute. It runs
     * on a plain background thread while the app is open: WorkManager would
     * wait for a validated network, which a LAN-only server (or an emulator)
     * may never have.
     */
    public static void checkSoon(Context c) {
        if (!Accounts.notificationsEnabled(c) || !permitted(c) || Accounts.active(c) == null) return;
        long last = feedPrefs(c).getLong(KEY_LAST_POLL, 0);
        if (System.currentTimeMillis() - last < NOW_THROTTLE_MS) return;
        if (!CHECKING.compareAndSet(false, true)) return;
        Context app = c.getApplicationContext();
        new Thread(() -> {
            try {
                pollAll(app);
            } finally {
                CHECKING.set(false);
            }
        }, "ark-notify-check").start();
    }

    // ------------------------------------------------------------- settings

    private static SharedPreferences feedPrefs(Context c) {
        return c.getApplicationContext().getSharedPreferences(FEED_PREFS, Context.MODE_PRIVATE);
    }

    public static NotifyFeed.Settings settings(Context c) {
        return NotifyFeed.Settings.fromJson(feedPrefs(c).getString(KEY_SETTINGS, ""));
    }

    public static void saveSettings(Context c, NotifyFeed.Settings settings) {
        feedPrefs(c).edit().putString(KEY_SETTINGS, settings.toJson()).apply();
    }

    /** Projects the feed reported per signed-in server: server url -> (id -> name). */
    public static List<Object[]> knownProjects(Context c) {
        List<Object[]> out = new ArrayList<>();
        for (ServerEntry entry : Accounts.servers(c).entries()) {
            AccountSession session = Accounts.session(c, entry.getUrl());
            if (session == null) continue;
            NotifyFeed.State state = NotifyFeed.State.fromJson(feedPrefs(c).getString(stateKey(session), ""));
            for (Map.Entry<String, String> p : state.projects.entrySet()) {
                out.add(new Object[]{serverKey(session), entry.getName().isEmpty() ? session.serverUrl : entry.getName(),
                        p.getKey(), p.getValue()});
            }
        }
        return out;
    }

    static String serverKey(AccountSession session) {
        return ServerUrl.identity(session.serverUrl);
    }

    private static String stateKey(AccountSession session) {
        return "state|" + serverKey(session) + "|" + session.user;
    }

    // ---------------------------------------------------------------- worker

    public static final class PollWorker extends Worker {
        public PollWorker(@NonNull Context context, @NonNull WorkerParameters params) {
            super(context, params);
        }

        @NonNull
        @Override
        public Result doWork() {
            Context c = getApplicationContext();
            if (!Accounts.notificationsEnabled(c)) return Result.success();
            return pollAll(c) ? Result.success() : Result.retry();
        }
    }

    /**
     * Polls every signed-in server; false when all of them were unreachable.
     * Synchronized: the periodic job and the on-open check never overlap.
     */
    static synchronized boolean pollAll(Context rawCtx) {
        Context c = AppLanguage.localizedContext(rawCtx);
        feedPrefs(c).edit().putLong(KEY_LAST_POLL, System.currentTimeMillis()).apply();
        NotifyFeed.Settings settings = settings(c);
        boolean offline = false;
        boolean anyOk = false;
        for (ServerEntry entry : Accounts.servers(c).entries()) {
            AccountSession session = Accounts.session(c, entry.getUrl());
            if (session == null) continue;
            try {
                pollFeed(c, session, settings);
                anyOk = true;
            } catch (ApiException failed) {
                if (failed.getStatus() == 404) {
                    if (legacy(c, session)) anyOk = true;
                } else if (failed.isNetwork() || failed.getStatus() >= 500) {
                    offline = true;
                }
                // Signed out or refused: never notify, never loop.
            }
        }
        return !(offline && !anyOk);
    }

    static void pollFeed(Context c, AccountSession session, NotifyFeed.Settings settings) throws ApiException {
        ArkClient client = Accounts.client(session).withTimeouts(8000, 15000);
        String key = stateKey(session);
        NotifyFeed.State state = NotifyFeed.State.fromJson(feedPrefs(c).getString(key, ""));
        String path = "/api/notifications" + (state.initialized() ? "?since=" + ArkClient.enc(state.cursor) : "");
        NotifyFeed.Reply reply = NotifyFeed.parse(client.get(path));
        // Notifications the person swiped away (or that a reboot cleared) are
        // no longer shown: drop them so the summaries count what is there.
        String server = serverKey(session);
        java.util.Set<String> pruned = new java.util.HashSet<>();
        java.util.Set<Integer> live = activeIds(c);
        if (live != null) {
            java.util.Iterator<Map.Entry<String, JSONObject>> it = state.shown.entrySet().iterator();
            while (it.hasNext()) {
                Map.Entry<String, JSONObject> e = it.next();
                if (!live.contains(notificationId(server, e.getKey()))) {
                    pruned.add(e.getValue().optString("project"));
                    it.remove();
                }
            }
        }
        Calendar now = Calendar.getInstance();
        int minute = now.get(Calendar.HOUR_OF_DAY) * 60 + now.get(Calendar.MINUTE);
        NotifyFeed.Plan plan = NotifyFeed.plan(state, reply, settings, server,
                System.currentTimeMillis(), minute);
        feedPrefs(c).edit().putString(key, plan.next.toJson()).apply();
        for (String project : pruned) {
            if (!plan.groups.containsKey(project)) plan.emptied.add(project);
        }
        show(c, session, plan);
    }

    /** Ids of this app's notifications Android still shows (null when unknown). */
    static java.util.Set<Integer> activeIds(Context c) {
        List<LauncherBadgePolicy.ActiveNotice> notices = activeNotices(c);
        if (notices == null) return null;
        java.util.Set<Integer> out = new java.util.HashSet<>();
        for (LauncherBadgePolicy.ActiveNotice n : notices) {
            out.add(n.id);
        }
        return out;
    }

    /** Active status-bar notifications for this app (null when unavailable). */
    static List<LauncherBadgePolicy.ActiveNotice> activeNotices(Context c) {
        NotificationManager manager = c.getSystemService(NotificationManager.class);
        if (manager == null) return null;
        try {
            List<LauncherBadgePolicy.ActiveNotice> out = new ArrayList<>();
            for (android.service.notification.StatusBarNotification sbn : manager.getActiveNotifications()) {
                Notification n = sbn.getNotification();
                String groupKey = n == null ? "" : n.getGroup();
                boolean summary = n != null && (n.flags & Notification.FLAG_GROUP_SUMMARY) != 0;
                int number = n == null ? 0 : n.number;
                out.add(new LauncherBadgePolicy.ActiveNotice(sbn.getId(), groupKey, summary, number));
            }
            return out;
        } catch (RuntimeException unavailable) {
            return null;
        }
    }

    private static final int MAX_ENRICH_PER_POLL = 6;

    private static final class Enriched {
        final String excerpt;
        final Bitmap preview;

        Enriched(String excerpt, Bitmap preview) {
            this.excerpt = excerpt == null ? "" : excerpt;
            this.preview = preview;
        }
    }

    /** Posts and withdraws per plan and refreshes the project summaries. */
    static void show(Context c, AccountSession session, NotifyFeed.Plan plan) {
        NotificationManagerCompat manager = NotificationManagerCompat.from(c);
        String server = serverKey(session);
        for (String id : plan.cancel) manager.cancel(notificationId(server, id));
        for (String project : plan.emptied) manager.cancel(summaryId(server, project));
        if (!permitted(c)) return;
        ensureChannels(c);
        ArkClient fastClient = Accounts.client(session).withTimeouts(3500, 5000);
        int totalPending = 0;
        for (NotifyFeed.Group group : plan.groups.values()) {
            totalPending += Math.max(0, group.total());
        }
        try {
            int enrichedCount = 0;
            for (NotifyFeed.Item item : plan.post) {
                Enriched extra = enrichedCount < MAX_ENRICH_PER_POLL
                        ? enrichItem(fastClient, item) : new Enriched("", null);
                enrichedCount++;
                android.app.Notification n = build(c, session, item, extra, plan.silent).build();
                LauncherBadges.applyXiaomiCount(n, Math.max(1, totalPending));
                manager.notify(notificationId(server, item.id), n);
            }
            for (NotifyFeed.Group group : plan.groups.values()) {
                android.app.Notification sum = summary(c, session, group, plan.silent).build();
                LauncherBadges.applyXiaomiCount(sum, Math.max(1, totalPending));
                manager.notify(summaryId(server, group.projectId), sum);
            }
        } catch (SecurityException revoked) {
            // permission withdrawn between check and post
        }
        boolean notifyMutated = !plan.post.isEmpty() || !plan.cancel.isEmpty() || !plan.emptied.isEmpty();
        if (totalPending > 0) {
            LauncherBadges.syncFromPoll(c, Math.max(totalPending, LauncherBadges.lastCount()), notifyMutated);
        } else if (notifyMutated) {
            LauncherBadges.syncFromPoll(c, LauncherBadges.lastCount(), true);
        }
    }

    /**
     * Best-effort fast enrichment for a newly posted notification: grabs a concise prose excerpt
     * and the first visual preview image (or video thumbnail) so lock-screen alerts are visual
     * and cut straight to the point.
     */
    private static Enriched enrichItem(ArkClient client, NotifyFeed.Item item) {
        if (client == null || item == null) return new Enriched("", null);
        String excerpt = "";
        String mediaUrl = item.previewUrl;
        boolean mediaIsVideo = !mediaUrl.isEmpty() && SimpleFeedModel.isVideoUrl("", mediaUrl);
        String mediaPoster = "";
        try {
            ArkClient scoped = (item.projectId != null && !item.projectId.isEmpty())
                    ? client.forProject(item.projectId) : client;
            if ("unit".equals(item.linkType) && !item.linkRef.isEmpty()) {
                JSONObject res = scoped.get("/api/units/" + ArkClient.enc(item.linkRef));
                JSONObject unit = res == null ? null : res.optJSONObject("unit");
                if (unit != null) {
                    String note = optClean(unit, "review_note");
                    String body = optClean(unit, "body");
                    excerpt = !note.isEmpty() ? note : body;
                    if (mediaUrl.isEmpty()) {
                        List<SimpleFeedModel.MediaRef> refs = SimpleFeedModel.extractMedia(unit, note, body);
                        if (!refs.isEmpty()) {
                            SimpleFeedModel.MediaRef first = refs.get(0);
                            mediaUrl = first.url;
                            mediaIsVideo = first.isVideo;
                            mediaPoster = first.posterUrl;
                        }
                    }
                }
            } else if ("review_group".equals(item.linkType) && !item.linkRef.isEmpty()) {
                JSONObject res = scoped.get("/api/reviews/" + ArkClient.enc(item.linkRef));
                JSONObject rg = res == null ? null : res.optJSONObject("review");
                if (rg == null && res != null && (res.has("members") || res.has("id"))) rg = res;
                if (rg != null) {
                    String note = optClean(rg, "review_note");
                    String sum = optClean(rg, "summary");
                    excerpt = !note.isEmpty() ? note : sum;
                    if (mediaUrl.isEmpty()) {
                        List<SimpleFeedModel.MediaRef> refs = SimpleFeedModel.extractMedia(rg, note, sum);
                        JSONArray members = rg.optJSONArray("members");
                        for (int i = 0; refs.isEmpty() && members != null && i < members.length(); i++) {
                            JSONObject m = members.optJSONObject(i);
                            if (m != null) refs = SimpleFeedModel.extractMedia(m, optClean(m, "note"));
                        }
                        if (!refs.isEmpty()) {
                            SimpleFeedModel.MediaRef first = refs.get(0);
                            mediaUrl = first.url;
                            mediaIsVideo = first.isVideo;
                            mediaPoster = first.posterUrl;
                        }
                    }
                }
            } else if ("session".equals(item.linkType) && !item.linkRef.isEmpty() && item.body.isEmpty()) {
                JSONObject tr = scoped.get("/api/agent-sessions/" + ArkClient.enc(item.linkRef) + "/transcript?tail=6");
                JSONArray items = tr == null ? null : tr.optJSONArray("items");
                for (int i = items == null ? -1 : items.length() - 1; i >= 0; i--) {
                    JSONObject msg = items.optJSONObject(i);
                    if (msg != null && "message".equals(msg.optString("type"))
                            && "assistant".equals(msg.optString("role"))) {
                        String t = optClean(msg, "text");
                        if (!t.isEmpty()) {
                            excerpt = t;
                            break;
                        }
                    }
                }
            }
        } catch (Throwable ignored) {}

        Bitmap preview = null;
        String fetchTarget = mediaIsVideo
                ? (!mediaPoster.isEmpty() ? mediaPoster : Images.videoThumbUrl(mediaUrl))
                : mediaUrl;
        if (fetchTarget != null && !fetchTarget.isEmpty()) {
            try {
                String fullUrl = fetchTarget.startsWith("http://") || fetchTarget.startsWith("https://")
                        ? fetchTarget : client.url(fetchTarget);
                preview = Images.fetch(client, fullUrl, 720, item.projectId);
            } catch (Throwable ignored) {}
        }
        return new Enriched(excerpt, preview);
    }

    private static String optClean(JSONObject o, String key) {
        if (o == null || o.isNull(key)) return "";
        String v = o.optString(key, "").trim();
        return "null".equals(v) ? "" : v;
    }

    /** Creates a center-cropped rounded-square thumbnail for {@code setLargeIcon}. */
    private static Bitmap roundedSquareThumbnail(Bitmap src, int sizePx, float radiusPx) {
        if (src == null || src.isRecycled() || src.getWidth() <= 0 || src.getHeight() <= 0) return null;
        try {
            Bitmap out = Bitmap.createBitmap(sizePx, sizePx, Bitmap.Config.ARGB_8888);
            Canvas canvas = new Canvas(out);
            Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG);
            RectF dst = new RectF(0, 0, sizePx, sizePx);
            canvas.drawRoundRect(dst, radiusPx, radiusPx, paint);
            paint.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.SRC_IN));
            int sw = src.getWidth();
            int sh = src.getHeight();
            int side = Math.min(sw, sh);
            int left = (sw - side) / 2;
            int top = (sh - side) / 2;
            canvas.drawBitmap(src, new Rect(left, top, left + side, top + side),
                    new Rect(0, 0, sizePx, sizePx), paint);
            return out;
        } catch (OutOfMemoryError | RuntimeException ignored) {
            return null;
        }
    }

    static int notificationId(String server, String id) {
        return (server + "|" + id).hashCode();
    }

    static int summaryId(String server, String project) {
        return (GROUP_PREFIX + server + "|" + project).hashCode();
    }

    static String shortTag(Context c, NotifyFeed.Item item) {
        if (item == null) return "";
        if ("review_group".equals(item.linkType) && NotifyFeed.KIND_REVIEW.equals(item.kind)) {
            return c.getString(R.string.notify_tag_review_group);
        }
        switch (item.kind) {
            case NotifyFeed.KIND_REVIEW:
                return c.getString(R.string.notify_tag_review);
            case NotifyFeed.KIND_DECISION:
                return c.getString(R.string.notify_tag_decision);
            case NotifyFeed.KIND_APPROVAL:
                return c.getString(R.string.notify_tag_approval);
            case NotifyFeed.KIND_SESSION_ERROR:
                return c.getString(R.string.notify_tag_session_error);
            case NotifyFeed.KIND_ASSIGNED:
                return c.getString(R.string.notify_tag_assigned);
            case NotifyFeed.KIND_REPLY:
                return c.getString(R.string.notify_tag_reply);
            case NotifyFeed.KIND_SESSION_WAITING:
            default:
                return c.getString(R.string.notify_tag_session_done);
        }
    }

    static String kindLabel(Context c, String kind) {
        switch (kind) {
            case NotifyFeed.KIND_REVIEW:
                return c.getString(R.string.notify_kind_review);
            case NotifyFeed.KIND_DECISION:
                return c.getString(R.string.notify_kind_decision);
            case NotifyFeed.KIND_APPROVAL:
                return c.getString(R.string.notify_kind_approval);
            case NotifyFeed.KIND_SESSION_ERROR:
                return c.getString(R.string.notify_kind_session_error);
            case NotifyFeed.KIND_ASSIGNED:
                return c.getString(R.string.notify_kind_assigned);
            default:
                return c.getString(R.string.notify_kind_session_done);
        }
    }

    private static NotificationCompat.Builder build(Context c, AccountSession session, NotifyFeed.Item item,
                                                    Enriched extra, boolean silent) {
        String server = serverKey(session);
        Intent open = NotifyOpenActivity.intent(c, session.serverUrl, item);
        PendingIntent pending = PendingIntent.getActivity(c, notificationId(server, item.id), open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);

        // Cut to the point: bold headline = "[短标签] 核心标题", header subText = 工程名, body = 核心摘要
        String title = NotifyFeed.formatConciseTitle(shortTag(c, item), item.title, item.count, item.linkRef);
        String fallbackBody = fallbackBody(c, item);
        String body = NotifyFeed.formatConciseBody(item, extra == null ? "" : extra.excerpt, fallbackBody);
        String subText = buildSubText(item);

        NotificationCompat.Builder b = new NotificationCompat.Builder(c, NotifyFeed.channelOf(item.kind))
                .setSmallIcon(R.drawable.ic_stat_ark)
                .setContentTitle(title)
                .setContentText(body)
                .setNumber(Math.max(1, item.count))
                .setBadgeIconType(NotificationCompat.BADGE_ICON_SMALL)
                .setAutoCancel(true)
                .setContentIntent(pending)
                .setGroup(GROUP_PREFIX + server + "|" + item.projectId)
                .setSilent(silent)
                .setCategory("high".equals(item.priority) ? NotificationCompat.CATEGORY_REMINDER
                        : NotificationCompat.CATEGORY_STATUS)
                .setPriority("high".equals(item.priority) ? NotificationCompat.PRIORITY_HIGH
                        : "low".equals(item.priority) ? NotificationCompat.PRIORITY_LOW
                        : NotificationCompat.PRIORITY_DEFAULT);
        if (!subText.isEmpty()) {
            b.setSubText(subText);
        }

        Bitmap preview = extra == null ? null : extra.preview;
        if (preview != null && !preview.isRecycled()) {
            Bitmap thumb = roundedSquareThumbnail(preview, 128, 18f);
            if (thumb != null) {
                b.setLargeIcon(thumb);
            }
            NotificationCompat.BigPictureStyle picStyle = new NotificationCompat.BigPictureStyle()
                    .bigPicture(preview)
                    .bigLargeIcon((Bitmap) null)
                    .setBigContentTitle(title);
            if (!body.isEmpty()) {
                picStyle.setSummaryText(body);
            }
            b.setStyle(picStyle);
        } else if (body.length() > 32) {
            b.setStyle(new NotificationCompat.BigTextStyle()
                    .setBigContentTitle(title)
                    .bigText(body));
        }
        return b;
    }

    private static String buildSubText(NotifyFeed.Item item) {
        String proj = item.projectName == null ? "" : item.projectName.trim();
        String actor = (NotifyFeed.KIND_ASSIGNED.equals(item.kind) || NotifyFeed.KIND_REPLY.equals(item.kind))
                ? (item.byName == null ? "" : item.byName.trim()) : "";
        if (!proj.isEmpty() && !actor.isEmpty()) return proj + " · " + actor;
        if (!proj.isEmpty()) return proj;
        return actor;
    }

    private static String fallbackBody(Context c, NotifyFeed.Item item) {
        if (NotifyFeed.KIND_SESSION_DONE.equals(item.kind) || NotifyFeed.KIND_SESSION_WAITING.equals(item.kind)) {
            return c.getString(R.string.notify_session_done);
        }
        if (NotifyFeed.KIND_SESSION_ERROR.equals(item.kind)) {
            return c.getString(R.string.notify_session_error);
        }
        if (NotifyFeed.KIND_ASSIGNED.equals(item.kind) && !item.byName.isEmpty()) {
            return c.getString(R.string.notify_assigned_by, item.byName);
        }
        if (!item.linkRef.isEmpty() && !item.projectName.isEmpty()) {
            return item.projectName + " · " + item.linkRef;
        }
        if (!item.linkRef.isEmpty()) return item.linkRef;
        return item.projectName;
    }

    /** Concise single-line summary used inside grouped InboxStyle summaries. */
    static String itemText(Context c, NotifyFeed.Item item) {
        return NotifyFeed.formatConciseTitle(shortTag(c, item), item.title, item.count, item.linkRef);
    }

    /** "PredActor_Rebuttal: 3 new for review · 1 decision" with one line per item. */
    static String summaryText(Context c, NotifyFeed.Group g) {
        List<String> parts = new ArrayList<>();
        int[][] order = {
                {0, R.string.notify_sum_review}, {1, R.string.notify_sum_decision}, {2, R.string.notify_sum_approval},
                {3, R.string.notify_sum_error}, {4, R.string.notify_sum_done}, {5, R.string.notify_sum_assigned}};
        String[] kinds = {NotifyFeed.KIND_REVIEW, NotifyFeed.KIND_DECISION, NotifyFeed.KIND_APPROVAL,
                NotifyFeed.KIND_SESSION_ERROR, NotifyFeed.KIND_SESSION_DONE, NotifyFeed.KIND_ASSIGNED};
        for (int[] o : order) {
            Integer n = g.counts.get(kinds[o[0]]);
            if (n != null && n > 0) parts.add(c.getString(o[1], n));
        }
        return android.text.TextUtils.join(c.getString(R.string.notify_sum_sep), parts);
    }

    private static NotificationCompat.Builder summary(Context c, AccountSession session, NotifyFeed.Group g,
                                                      boolean silent) {
        String server = serverKey(session);
        String text = summaryText(c, g);
        String name = g.projectName.isEmpty() ? c.getString(R.string.app_name) : g.projectName;
        NotificationCompat.InboxStyle inbox = new NotificationCompat.InboxStyle()
                .setBigContentTitle(name).setSummaryText(text);
        for (String line : g.lines) inbox.addLine(line);
        Intent open = NotifyOpenActivity.projectIntent(c, session.serverUrl, g.projectId);
        PendingIntent pending = PendingIntent.getActivity(c, summaryId(server, g.projectId), open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        String channel = NotifyFeed.CH_REVIEW;
        for (String kind : g.counts.keySet()) {
            if (!NotifyFeed.KIND_REVIEW.equals(kind)) channel = NotifyFeed.channelOf(kind);
        }
        return new NotificationCompat.Builder(c, channel)
                .setSmallIcon(R.drawable.ic_stat_ark)
                .setContentTitle(name)
                .setContentText(text)
                .setStyle(inbox)
                .setNumber(g.total())
                .setBadgeIconType(NotificationCompat.BADGE_ICON_SMALL)
                .setGroup(GROUP_PREFIX + server + "|" + g.projectId)
                .setGroupSummary(true)
                .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
                .setOnlyAlertOnce(true)
                .setSilent(silent)
                .setAutoCancel(true)
                .setContentIntent(pending);
    }

    /** Removes every feed notification and forgets the feed state (notifications turned off). */
    public static void clearAll(Context c) {
        NotificationManagerCompat.from(c).cancelAll();
        LauncherBadges.clear(c);
        SharedPreferences prefs = feedPrefs(c);
        SharedPreferences.Editor edit = prefs.edit();
        for (String key : prefs.getAll().keySet()) {
            if (key.startsWith("state|")) edit.remove(key);
        }
        edit.apply();
    }

    // ----------------------------------------------- servers without the feed

    /** The older diff for the selected project of a server without the feed. */
    static boolean legacy(Context c, AccountSession session) {
        ArkClient client = Accounts.client(session).withTimeouts(8000, 15000);
        JSONArray runs;
        try {
            runs = client.get("/api/agent-sessions").optJSONArray("sessions");
        } catch (ApiException failed) {
            return false;
        }
        JSONArray review = optional(client, "/api/units?type=task&status=review&limit=200", "items");
        JSONObject gpu;
        try {
            gpu = client.get("/api/gpu/dashboard");
        } catch (ApiException ignored) {
            gpu = null;
        }
        JSONArray jobs = gpu == null ? null : gpu.optJSONArray("jobs");
        String key = ServerUrl.identity(session.serverUrl) + "|" + session.projectId;
        String saved = c.getSharedPreferences(WATCH_PREFS, Context.MODE_PRIVATE).getString(key, "");
        List<Watch.Event> events = new ArrayList<>();
        Watch.Snapshot next = Watch.diff(Watch.Snapshot.fromJson(saved), runs, review, jobs, session.user, events);
        c.getSharedPreferences(WATCH_PREFS, Context.MODE_PRIVATE).edit().putString(key, next.toJson()).apply();
        for (Watch.Event event : events) post(c, event);
        if (!events.isEmpty()) {
            LauncherBadges.syncFromPoll(c, Math.max(events.size(), LauncherBadges.lastCount()), true);
        }
        return true;
    }

    private static JSONArray optional(ArkClient client, String path, String key) {
        try {
            return client.get(path).optJSONArray(key);
        } catch (ApiException failed) {
            return null;
        }
    }

    static void post(Context c, Watch.Event event) {
        if (!permitted(c)) return;
        ensureChannels(c);
        String title;
        Intent open;
        switch (event.type) {
            case Watch.RUN_FAILED:
                title = c.getString(R.string.notify_run_failed);
                open = RunActivity.intent(c, event.id, event.title);
                break;
            case Watch.RUN_FINISHED:
                title = c.getString(R.string.notify_run_finished);
                open = RunActivity.intent(c, event.id, event.title);
                break;
            case Watch.TASK_REVIEW:
                title = c.getString(R.string.notify_task_review);
                open = TaskActivity.intent(c, event.id);
                break;
            default:
                title = c.getString(R.string.notify_gpu_finished, event.detail);
                open = ShellActivity.intent(c, ShellActivity.TAB_GPU);
                break;
        }
        open.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent pending = PendingIntent.getActivity(c, (event.type + event.id).hashCode(), open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        NotificationCompat.Builder builder = new NotificationCompat.Builder(c, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_ark)
                .setContentTitle(title)
                .setContentText(event.title)
                .setNumber(1)
                .setBadgeIconType(NotificationCompat.BADGE_ICON_SMALL)
                .setAutoCancel(true)
                .setContentIntent(pending)
                .setPriority(NotificationCompat.PRIORITY_DEFAULT);
        try {
            Notification n = builder.build();
            LauncherBadges.applyXiaomiCount(n, Math.max(1, LauncherBadges.lastCount()));
            NotificationManagerCompat.from(c).notify((event.type + event.id).hashCode(), n);
        } catch (SecurityException revoked) {
            // permission withdrawn between check and post
        }
    }
}
