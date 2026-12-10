/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;
import org.json.JSONObject;

/**
 * Recovers detached Assistant SSE streams from transient mobile socket drops
 * (such as {@code SocketException: Software caused connection abort} during
 * screen-off, backgrounding, or Wi-Fi/cellular handoff) by reattaching via
 * {@code GET /api/chat/stream} before surfacing an error (T-0453).
 */
public final class ChatStreamRecovery {
    public static final long[] DEFAULT_BACKOFF_MS = {600L, 1500L, 3000L};

    public interface StreamStarter {
        JSONObject start(Consumer<JSONObject> onEvent) throws ApiException;
    }

    public interface StreamAttacher {
        JSONObject attach(String streamId, Consumer<JSONObject> onEvent) throws ApiException;
    }

    public interface Sleeper {
        void sleep(long millis) throws InterruptedException;
    }

    public static final class Result {
        public final JSONObject terminal;
        public final boolean needsHistorySync;
        public final boolean reattached;
        public final boolean serverAccepted;
        public final String streamId;

        Result(JSONObject terminal, boolean needsHistorySync, boolean reattached,
               boolean serverAccepted, String streamId) {
            this.terminal = terminal;
            this.needsHistorySync = needsHistorySync;
            this.reattached = reattached;
            this.serverAccepted = serverAccepted;
            this.streamId = streamId == null ? "" : streamId;
        }
    }

    private ChatStreamRecovery() {}

    /**
     * Reports whether {@code ex} looks like a transient client/network/proxy
     * stream drop where the server's detached Assistant run may still be active
     * or already persisted. Real HTTP/provider errors (4xx/5xx or stream error
     * events) return {@code false}.
     */
    public static boolean isRecoverableStreamDrop(ApiException ex) {
        if (ex == null || "STREAM_CANCELLED".equals(ex.getCode())) return false;
        return ex.isNetwork()
                || ApiException.TUNNEL_DOWN.equals(ex.getCode())
                || "STREAM_INTERRUPTED".equals(ex.getCode());
    }

    /**
     * Executes an initial stream ({@code starter}) or attach call and, if a
     * transient network drop occurs after the server accepted the run (or while
     * reattaching to an existing stream), automatically retries via
     * {@code attacher} with bounded backoff.
     *
     * <p>When the server returns {@code {"type":"idle"}} during reattach, the
     * detached run has already finished and persisted its reply; {@link Result#needsHistorySync}
     * is set to {@code true} so the caller reloads {@code GET /api/chat} without
     * showing a false error card.</p>
     */
    public static Result runWithReattach(
            String initialStreamId,
            boolean alreadyAccepted,
            StreamStarter starter,
            StreamAttacher attacher,
            Consumer<JSONObject> onEvent,
            Runnable onBeforeReattach,
            BooleanSupplier shouldAbort,
            long[] backoffMs,
            Sleeper sleeper) throws ApiException {
        final AtomicReference<String> streamIdRef = new AtomicReference<>(
                initialStreamId == null ? "" : initialStreamId.trim());
        final AtomicBoolean accepted = new AtomicBoolean(alreadyAccepted || !streamIdRef.get().isEmpty());

        Consumer<JSONObject> trackingEvent = ev -> {
            if (ev != null) {
                accepted.set(true);
                if ("stream_start".equals(ev.optString("type"))) {
                    String sid = ev.optString("stream_id", "").trim();
                    if (!sid.isEmpty()) streamIdRef.set(sid);
                }
            }
            if (onEvent != null) onEvent.accept(ev);
        };

        if (shouldAbort != null && shouldAbort.getAsBoolean()) {
            return new Result(new JSONObject(), false, false, accepted.get(), streamIdRef.get());
        }

        ApiException drop;
        try {
            JSONObject terminal = starter.start(trackingEvent);
            boolean idle = terminal != null && "idle".equals(terminal.optString("type"));
            return new Result(terminal, idle, false, accepted.get(), streamIdRef.get());
        } catch (ApiException ex) {
            if (!isRecoverableStreamDrop(ex)
                    || (!accepted.get() && streamIdRef.get().isEmpty())
                    || (shouldAbort != null && shouldAbort.getAsBoolean())) {
                throw ex;
            }
            drop = ex;
        }

        long[] delays = (backoffMs == null || backoffMs.length == 0) ? DEFAULT_BACKOFF_MS : backoffMs;
        Sleeper sleepFn = sleeper != null ? sleeper : Thread::sleep;
        ApiException lastErr = drop;

        for (long delay : delays) {
            if (shouldAbort != null && shouldAbort.getAsBoolean()) {
                throw lastErr;
            }
            if (delay > 0) {
                try {
                    sleepFn.sleep(delay);
                } catch (InterruptedException ie) {
                    Thread.currentThread().interrupt();
                    throw lastErr;
                }
            }
            if (shouldAbort != null && shouldAbort.getAsBoolean()) {
                throw lastErr;
            }
            if (onBeforeReattach != null) {
                onBeforeReattach.run();
            }
            try {
                JSONObject terminal = attacher.attach(streamIdRef.get(), trackingEvent);
                boolean idle = terminal != null && "idle".equals(terminal.optString("type"));
                return new Result(terminal, idle, true, true, streamIdRef.get());
            } catch (ApiException retryErr) {
                lastErr = retryErr;
                if (!isRecoverableStreamDrop(retryErr)) {
                    throw retryErr;
                }
            }
        }
        throw lastErr;
    }
}
