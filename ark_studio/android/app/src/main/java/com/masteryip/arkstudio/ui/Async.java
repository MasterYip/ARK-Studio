/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.app.Activity;
import android.os.Handler;
import android.os.Looper;

import com.masteryip.arkstudio.api.ApiException;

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
}
