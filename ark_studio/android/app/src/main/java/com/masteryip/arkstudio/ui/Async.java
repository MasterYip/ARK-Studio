/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.os.Handler;
import android.os.Looper;
import android.view.View;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;

import org.json.JSONObject;

import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.atomic.AtomicInteger;

/** Runs API and image calls off the main thread and delivers results only to a live activity. */
public final class Async {
    public interface Work<T> {
        T run() throws Exception;
    }

    public interface Done<T> {
        void ok(T value);
    }

    public interface Failed {
        void error(ApiException error);
    }

    private static final ExecutorService POOL = Executors.newFixedThreadPool(8, daemonFactory("ark-api"));
    private static final ExecutorService IMAGE_POOL = Executors.newFixedThreadPool(6, daemonFactory("ark-img"));
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    private Async() {
    }

    private static ThreadFactory daemonFactory(String prefix) {
        AtomicInteger next = new AtomicInteger(1);
        return r -> {
            Thread t = new Thread(r, prefix + "-" + next.getAndIncrement());
            t.setDaemon(true);
            return t;
        };
    }

    public static Handler main() {
        return MAIN;
    }

    public static <T> void run(Activity owner, Work<T> work, Done<T> done, Failed failed) {
        submit(POOL, owner, work, done, failed);
    }

    /** Runs image/thumbnail decoding and network fetches on a dedicated pool so JSON APIs never stall. */
    public static <T> void runImage(Activity owner, Work<T> work, Done<T> done, Failed failed) {
        submit(IMAGE_POOL, owner, work, done, failed);
    }

    /** Runs fire-and-forget background work (such as cache prefetching) on the image pool. */
    public static void runBackground(Runnable task) {
        if (task == null) return;
        IMAGE_POOL.execute(task);
    }

    private static <T> void submit(ExecutorService pool, Activity owner, Work<T> work,
                                   Done<T> done, Failed failed) {
        pool.execute(() -> {
            T value = null;
            ApiException error = null;
            try {
                value = work.run();
            } catch (ApiException e) {
                error = e;
            } catch (Exception e) {
                error = new ApiException(-1, "CLIENT", e.getMessage() == null ? e.toString() : e.getMessage(),
                        0, e);
            }
            final T result = value;
            final ApiException problem = error;
            MAIN.post(() -> {
                if (owner != null && (owner.isFinishing() || owner.isDestroyed())) return;
                if (problem == null) {
                    if (done != null) done.ok(result);
                } else if (failed != null) {
                    failed.error(problem);
                }
            });
        });
    }

    // ------------------------------------------------------------- Shared zero-lambda helpers

    private static final Failed IGNORE_ERR = new Failed() {
        @Override public void error(ApiException error) {}
    };

    public static Failed ignoreErr() {
        return IGNORE_ERR;
    }

    private static final class EnableOnFail implements Failed {
        private final View v;
        private final Failed next;
        EnableOnFail(View v, Failed next) { this.v = v; this.next = next; }
        @Override public void error(ApiException e) { if (v != null) v.setEnabled(true); if (next != null) next.error(e); }
    }

    public static Failed enableOnFail(View v, Failed next) { return new EnableOnFail(v, next); }

    private static final class ToastDone<T> implements Done<T> {
        private final Context ctx;
        private final int resId;
        ToastDone(Context ctx, int resId) { this.ctx = ctx; this.resId = resId; }
        @Override public void ok(T value) { android.widget.Toast.makeText(ctx, resId, android.widget.Toast.LENGTH_SHORT).show(); }
    }

    public static <T> Done<T> toastDone(Context ctx, int resId) { return new ToastDone<>(ctx, resId); }

    private static final class RunClick implements View.OnClickListener {
        private final Runnable r;
        RunClick(Runnable r) { this.r = r; }
        @Override public void onClick(View v) { if (r != null) r.run(); }
    }

    public static View.OnClickListener click(Runnable r) {
        return new RunClick(r);
    }

    private static final class ThenDone<T> implements Done<T> {
        private final Runnable r;
        ThenDone(Runnable r) { this.r = r; }
        @Override public void ok(T value) { if (r != null) r.run(); }
    }

    public static <T> Done<T> then(Runnable r) {
        return new ThenDone<>(r);
    }

    private static final class StartRun implements Runnable, View.OnClickListener {
        private final Context ctx;
        private final Intent intent;
        StartRun(Context ctx, Intent intent) { this.ctx = ctx; this.intent = intent; }
        @Override public void run() { ctx.startActivity(intent); }
        @Override public void onClick(View v) { ctx.startActivity(intent); }
    }

    public static Runnable start(Context ctx, Intent intent) {
        return new StartRun(ctx, intent);
    }

    public static View.OnClickListener startClick(Context ctx, Intent intent) {
        return new StartRun(ctx, intent);
    }

    private static final class SimpleClick implements View.OnClickListener {
        private final Object target; // Activity -> finish(), Dialog -> dismiss()
        SimpleClick(Object target) { this.target = target; }
        @Override
        public void onClick(View v) {
            if (target instanceof android.app.Dialog) ((android.app.Dialog) target).dismiss();
            else if (target instanceof Activity) ((Activity) target).finish();
        }
    }

    public static final Runnable NOOP = new Runnable() { @Override public void run() {} };

    public static View.OnClickListener dismiss(android.app.Dialog dialog) {
        return new SimpleClick(dialog);
    }

    public static View.OnClickListener finish(Activity activity) {
        return new SimpleClick(activity);
    }

    private static final class ApiWork implements Work<JSONObject> {
        private final ArkClient api;
        private final int op; // 0=get, 1=getFresh, 2=post, 3=patch, 4=delete
        private final String path;
        private final JSONObject body;
        private final Object[] kv;

        ApiWork(ArkClient api, int op, String path, JSONObject body, Object[] kv) {
            this.api = api;
            this.op = op;
            this.path = path;
            this.body = body;
            this.kv = kv;
        }

        @Override
        public JSONObject run() throws Exception {
            JSONObject payload = body;
            if (payload == null && kv != null) {
                payload = new JSONObject();
                for (int i = 0; i + 1 < kv.length; i += 2) payload.put(String.valueOf(kv[i]), kv[i + 1]);
            }
            switch (op) {
                case 0: return api.get(path);
                case 1: return api.getFresh(path);
                case 2: return api.post(path, payload != null ? payload : new JSONObject());
                case 3: return api.patch(path, payload != null ? payload : new JSONObject());
                default: return api.delete(path);
            }
        }
    }

    public static Work<JSONObject> get(ArkClient api, String path) { return new ApiWork(api, 0, path, null, null); }
    public static Work<JSONObject> getFresh(ArkClient api, String path) { return new ApiWork(api, 1, path, null, null); }
    public static Work<JSONObject> post(ArkClient api, String path, JSONObject body) { return new ApiWork(api, 2, path, body, null); }
    public static Work<JSONObject> patch(ArkClient api, String path, JSONObject body) { return new ApiWork(api, 3, path, body, null); }
    public static Work<JSONObject> delete(ArkClient api, String path) { return new ApiWork(api, 4, path, null, null); }
    public static Work<JSONObject> postKv(ArkClient api, String path, Object... kv) { return new ApiWork(api, 2, path, null, kv); }
    public static Work<JSONObject> patchKv(ArkClient api, String path, Object... kv) { return new ApiWork(api, 3, path, null, kv); }
}
