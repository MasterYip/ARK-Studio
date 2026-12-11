/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.os.Handler;
import android.os.Looper;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.api.ChatStreamRecovery;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.AssistantAttachments;
import com.masteryip.arkstudio.model.AssistantStreamModel;
import com.masteryip.arkstudio.model.AssistantWindowPolicy;
import com.masteryip.arkstudio.model.UnreadBadges;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Process-scoped unified ARK Assistant conversation store scoped by {@code (serverUrl, user)},
 * aligned with web {@code assistant-store.js} (T-0397 / T-0406 / T-0415 / T-0441).
 *
 * <p>Uses a dedicated streaming executor plus a concurrent control executor so {@link #stop} and
 * {@link #steer} execute immediately while a streaming HTTP response is open. Leaving
 * {@link AssistantActivity} detaches only the UI callback and NEVER cancels the stream listener:
 * background completions immediately light the unread dot, and background or foreground API errors
 * are captured into {@link #turnError} / {@link #steerError} and trigger the error dot.
 */
public final class AssistantThread {
    private static final int CONNECT_TIMEOUT_MS = 10_000;
    private static final int STREAM_READ_TIMEOUT_UNLIMITED = 0;

    private static final AssistantThread INSTANCE = new AssistantThread();

    static AssistantThread get() {
        return INSTANCE;
    }

    /** Structured API error surfaced directly inside the Assistant chat window. */
    static final class ErrorNotice {
        final int status;
        final String code;
        final String message;
        final String retryText;
        final List<AssistantAttachments.Draft> retryDrafts;
        final String retryFallback;
        final boolean retryReload;
        final long atMs;

        private ErrorNotice(int status, String code, String message, String retryText,
                List<AssistantAttachments.Draft> retryDrafts, String retryFallback, boolean retryReload) {
            this.status = status;
            this.code = code == null ? "" : code.trim();
            String msg = message == null ? "" : message.trim();
            if (msg.isEmpty()) msg = this.code.isEmpty() ? "Assistant API error" : this.code;
            this.message = msg;
            this.retryText = retryText == null ? "" : retryText;
            this.retryDrafts = retryDrafts == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(retryDrafts));
            this.retryFallback = retryFallback == null ? "" : retryFallback;
            this.retryReload = retryReload;
            this.atMs = System.currentTimeMillis();
        }

        static ErrorNotice forSend(ApiException ex, String retryText,
                List<AssistantAttachments.Draft> retryDrafts, String retryFallback) {
            return new ErrorNotice(ex.getStatus(), ex.getCode(), ex.getMessage(),
                    retryText, retryDrafts, retryFallback, false);
        }

        static ErrorNotice forReload(ApiException ex) {
            return new ErrorNotice(ex.getStatus(), ex.getCode(), ex.getMessage(), "", Collections.emptyList(), "", true);
        }

        static ErrorNotice forSteer(ApiException ex) {
            return new ErrorNotice(ex.getStatus(), ex.getCode(), ex.getMessage(), "", Collections.emptyList(), "", false);
        }

        boolean canRetrySend() {
            return !retryReload && (!retryText.isEmpty() || !retryDrafts.isEmpty());
        }

        String codeLabel() {
            StringBuilder sb = new StringBuilder();
            if (status > 0) sb.append("HTTP ").append(status);
            if (!code.isEmpty() && !("HTTP_" + status).equals(code)) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(code);
            }
            return sb.toString();
        }

        String copyableText() {
            String tag = codeLabel();
            return tag.isEmpty() ? message : ("[" + tag + "] " + message);
        }

        String summary() {
            String tag = codeLabel();
            return tag.isEmpty() ? message : (tag + ": " + message);
        }
    }

    private final ExecutorService streamPool = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "ark-assistant-stream");
        t.setDaemon(true);
        return t;
    });
    private final ExecutorService controlPool = Executors.newCachedThreadPool(r -> {
        Thread t = new Thread(r, "ark-assistant-ctrl");
        t.setDaemon(true);
        return t;
    });
    private final Handler main = new Handler(Looper.getMainLooper());

    final AssistantStreamModel.LiveState live = new AssistantStreamModel.LiveState();

    JSONArray messages = new JSONArray();
    JSONObject harness = new JSONObject();
    JSONObject config = new JSONObject();

    volatile String activeStreamId = "";
    ApiException loadFailure;
    ErrorNotice turnError;
    ErrorNotice steerError;
    boolean busy;
    boolean loaded;
    boolean loading;
    boolean loadingOlderRemote;
    boolean serverMayHaveMore;
    int fetchedLimit;
    boolean sending;
    volatile boolean stopping;
    int revision;
    Runnable changed;

    private String accountScope = "";
    private volatile int scopeEpoch;
    private volatile ArkClient.StreamCancelHandle activeCancel;
    private AccountSession activeSession;
    private ArkClient lastClient;
    private PendingTurn pendingFollowUp;
    private volatile boolean screenActive;
    private boolean clearing;
    private boolean paintQueued;
    private final Runnable notifyScreen = () -> {
        paintQueued = false;
        if (changed != null) changed.run();
    };

    private AssistantThread() {}

    private static final class PendingTurn {
        final String text;
        final List<AssistantAttachments.Draft> drafts;

        PendingTurn(String text, List<AssistantAttachments.Draft> drafts) {
            this.text = text == null ? "" : text;
            this.drafts = drafts == null ? Collections.emptyList() : new ArrayList<>(drafts);
        }
    }

    private static String scopeOf(AccountSession session) {
        if (session == null) return "";
        return session.serverUrl + "\n" + session.user;
    }

    /** Ensures conversation state belongs to {@code session}'s account; resets on account switch. */
    void ensureAccount(AccountSession session) {
        if (session == null) return;
        activeSession = session;
        String nextScope = scopeOf(session);
        if (nextScope.equals(accountScope)) return;
        accountScope = nextScope;
        scopeEpoch++;
        ArkClient.StreamCancelHandle cancel = activeCancel;
        activeCancel = null;
        if (cancel != null) cancel.cancel();
        main.removeCallbacks(notifyScreen);
        paintQueued = false;
        messages = new JSONArray();
        harness = new JSONObject();
        config = new JSONObject();
        activeStreamId = "";
        loadFailure = null;
        turnError = null;
        steerError = null;
        busy = false;
        loaded = false;
        loading = false;
        loadingOlderRemote = false;
        serverMayHaveMore = false;
        fetchedLimit = 0;
        clearing = false;
        sending = false;
        stopping = false;
        pendingFollowUp = null;
        resetLive();
        revision++;
    }

    /** Attaches {@link AssistantActivity} to this process-scoped store and marks current content viewed. */
    void bindScreen(AccountSession session, Runnable listener) {
        ensureAccount(session);
        screenActive = true;
        changed = listener;
        BadgeStore.get().markAssistantViewed(session, latestAssistantKey());
    }

    /** Detaches {@link AssistantActivity} without interrupting any in-flight detached run. */
    void unbindScreen(Runnable listener) {
        if (changed == listener) {
            changed = null;
            screenActive = false;
        }
    }

    void setScreenActive(boolean active, AccountSession session) {
        if (session != null) ensureAccount(session);
        screenActive = active;
        if (active && session != null) {
            BadgeStore.get().markAssistantViewed(session, latestAssistantKey());
        }
    }

    boolean isScreenActive() {
        return screenActive;
    }

    String latestAssistantKey() {
        return UnreadBadges.AssistantBadge.messageKey(
                UnreadBadges.AssistantBadge.latestAssistantMessage(messages));
    }

    boolean hasNewerBadgeOnServer(UnreadBadges.AssistantBadge badge) {
        if (badge == null || badge.latestKey.isEmpty()) return false;
        return UnreadBadges.AssistantBadge.isNewerKey(badge.latestKey, latestAssistantKey());
    }

    boolean hasActiveError() {
        return turnError != null || steerError != null || loadFailure != null;
    }

    void dismissTurnError() {
        if (turnError == null) return;
        turnError = null;
        BadgeStore.get().clearAssistantError(activeSession);
        revision++;
        notifyScreen.run();
    }

    void dismissSteerError() {
        if (steerError == null) return;
        steerError = null;
        BadgeStore.get().clearAssistantError(activeSession);
        revision++;
        notifyScreen.run();
    }

    void retryTurnError(ArkClient client) {
        ErrorNotice err = turnError;
        if (err == null || client == null) return;
        if (err.canRetrySend()) {
            send(client, err.retryText, err.retryDrafts, err.retryFallback);
        } else {
            load(client, true, false);
        }
    }

    void load(ArkClient client) { load(client, false, false); }

    void load(ArkClient client, boolean force) { load(client, force, false); }

    void load(ArkClient client, boolean force, boolean preserveTurnError) {
        load(client, force, preserveTurnError, AssistantWindowPolicy.resolveFetchLimit(fetchedLimit, false));
    }

    void load(ArkClient client, boolean force, boolean preserveTurnError, int requestedLimit) {
        if (client == null || clearing) return;
        lastClient = client;
        if (loading && !force) return;
        final int safeLimit = requestedLimit > 0 ? requestedLimit : AssistantWindowPolicy.INITIAL_FETCH_LIMIT;
        boolean hadError = loadFailure != null || (!preserveTurnError && turnError != null);
        loading = true;
        loadFailure = null;
        if (!preserveTurnError) turnError = null;
        if (!loaded || hadError) { revision++; notifyScreen.run(); }
        fetchHistory(client, safeLimit, false);
    }

    /** Expands remote history window on demand ({@code limit=30 -> 100}) without clearing mounted messages. */
    void loadOlderHistory(ArkClient client) {
        if (client == null || clearing || busy || loading || loadingOlderRemote || !serverMayHaveMore) return;
        lastClient = client;
        loadingOlderRemote = true;
        notifyScreen.run();
        fetchHistory(client, AssistantWindowPolicy.EXPANDED_FETCH_LIMIT, true);
    }

    private void fetchHistory(ArkClient client, int safeLimit, boolean olderExpand) {
        final int epoch = scopeEpoch;
        controlPool.execute(() -> {
            try {
                JSONObject data = client.getFresh("/api/chat?limit=" + safeLimit);
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (olderExpand) loadingOlderRemote = false; else loading = false;
                    if (busy || clearing) {
                        if (!olderExpand) {
                            if (data.optJSONObject("harness") != null) harness = data.optJSONObject("harness");
                            if (data.optJSONObject("assistant") != null) config = data.optJSONObject("assistant");
                        }
                        return;
                    }
                    boolean wasLoaded = loaded;
                    boolean prevMore = serverMayHaveMore;
                    String prevSig = olderExpand ? "" : AssistantStreamModel.historySignature(messages, harness);
                    loaded = true;
                    fetchedLimit = Math.max(fetchedLimit, safeLimit);
                    applyHistory(data);
                    serverMayHaveMore = olderExpand
                            ? false
                            : AssistantWindowPolicy.serverMayHaveMore(messages.length(), safeLimit);
                    if (screenActive && activeSession != null) {
                        BadgeStore.get().markAssistantViewed(activeSession, latestAssistantKey());
                    }
                    if (olderExpand || !wasLoaded || prevMore != serverMayHaveMore
                            || !AssistantStreamModel.historySignature(messages, harness).equals(prevSig)) {
                        revision++;
                    }
                    notifyScreen.run();
                    if (!olderExpand) {
                        JSONObject activeRun = data.optJSONObject("active_run");
                        String runStreamId = activeRun == null ? "" : activeRun.optString("stream_id", "").trim();
                        if (!runStreamId.isEmpty() && !busy) {
                            attach(client, runStreamId, activeRun.optBoolean("stopping", false),
                                    activeRun.opt("started_at"));
                        }
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (olderExpand) loadingOlderRemote = false; else loading = false;
                    if (busy || clearing) return;
                    ApiException ex = toApiException(e);
                    if (!olderExpand && !loaded && messages.length() == 0) loadFailure = ex;
                    else turnError = ErrorNotice.forReload(ex);
                    if (!olderExpand && !screenActive && activeSession != null) {
                        BadgeStore.get().recordAssistantError(activeSession, latestAssistantKey(), ex.getMessage());
                    }
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void clear(ArkClient client) {
        if (client == null || busy || clearing || messages.length() == 0) return;
        lastClient = client;
        final int epoch = scopeEpoch;
        clearing = true;
        loading = true;
        loadFailure = null;
        turnError = null;
        steerError = null;
        revision++;
        notifyScreen.run();
        controlPool.execute(() -> {
            try {
                client.delete("/api/chat");
                main.post(() -> {
                    if (epoch != scopeEpoch || busy) { clearing = false; return; }
                    clearing = false;
                    loading = false;
                    loadingOlderRemote = false;
                    serverMayHaveMore = false;
                    fetchedLimit = 0;
                    messages = new JSONArray();
                    resetLive();
                    if (activeSession != null) {
                        BadgeStore.get().resetAssistantAfterClear(activeSession);
                    }
                    revision++;
                    notifyScreen.run();
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch || busy) { clearing = false; return; }
                    clearing = false;
                    loading = false;
                    ApiException ex = toApiException(e);
                    turnError = ErrorNotice.forReload(ex);
                    if (!screenActive && activeSession != null) {
                        BadgeStore.get().recordAssistantError(
                                activeSession, latestAssistantKey(), turnError.summary());
                    }
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void send(ArkClient client, String rawText, List<AssistantAttachments.Draft> rawDrafts, String fallbackLabel) {
        if (client == null || clearing) return;
        lastClient = client;
        String text = rawText == null ? "" : rawText.trim();
        List<AssistantAttachments.Draft> drafts = rawDrafts == null
                ? Collections.emptyList()
                : new ArrayList<>(rawDrafts);
        if (text.isEmpty() && drafts.isEmpty()) return;

        if (busy) {
            steer(client, text, drafts, fallbackLabel);
            return;
        }

        final int epoch = scopeEpoch;
        final AccountSession snapSession = activeSession;
        final ArkClient.StreamCancelHandle cancelHandle = new ArkClient.StreamCancelHandle();
        activeCancel = cancelHandle;
        busy = true;
        sending = true;
        stopping = false;
        activeStreamId = "";
        loadFailure = null;
        turnError = null;
        steerError = null;
        BadgeStore.get().clearAssistantError(snapSession);
        live.startNew(System.currentTimeMillis());

        String displayText = text.isEmpty() ? (fallbackLabel == null ? "" : fallbackLabel) : text;
        JSONObject optimisticUser = buildLocalUserMessage(displayText, drafts, false);
        messages.put(optimisticUser);
        revision++;
        notifyScreen.run();

        streamPool.execute(() -> {
            final AtomicBoolean serverAccepted = new AtomicBoolean(false);
            try {
                List<AssistantAttachments.Draft> prepared = prepareAttachments(client, drafts, epoch);
                if (epoch != scopeEpoch || stopping || cancelHandle.isCancelled()) {
                    main.post(() -> { if (epoch == scopeEpoch) finalizeRunEnd(client); });
                    return;
                }
                JSONArray metaAtts = AssistantAttachments.toMetaArray(prepared);
                JSONObject payload = new JSONObject().put("message", text);
                if (!prepared.isEmpty()) {
                    payload.put("attachments", AssistantAttachments.toPayloadArray(prepared));
                }
                ArkClient streamClient = client.withTimeouts(CONNECT_TIMEOUT_MS, STREAM_READ_TIMEOUT_UNLIMITED);
                ChatStreamRecovery.Result result = ChatStreamRecovery.runWithReattach(
                        "", false,
                        onEv -> streamClient.chatStream(payload, onEv, cancelHandle),
                        (sid, onEv) -> streamClient.chatAttachStream(sid, onEv, cancelHandle),
                        ev -> {
                            serverAccepted.set(true);
                            main.post(() -> {
                                if (epoch != scopeEpoch) return;
                                applyLiveEvent(ev, optimisticUser, metaAtts);
                            });
                        },
                        () -> main.post(() -> {
                            if (epoch != scopeEpoch) return;
                            live.resetForReattach();
                            revision++;
                            notifyScreen.run();
                        }),
                        () -> epoch != scopeEpoch || stopping || cancelHandle.isCancelled(),
                        ChatStreamRecovery.DEFAULT_BACKOFF_MS, Thread::sleep);
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (result.needsHistorySync) {
                        finalizeRunEnd(client);
                        if (!busy) load(client, true, false);
                    } else {
                        JSONObject finalAssistant = handleTerminal(result.terminal, optimisticUser, metaAtts);
                        if (finalAssistant != null) notifyTerminalBadge(snapSession, finalAssistant);
                        finalizeRunEnd(client);
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (stopping) {
                        JSONObject partial = buildInterruptedAssistantFallback();
                        if (partial != null) appendOrUpdateMessage(partial);
                    } else {
                        ApiException ex = toApiException(e);
                        boolean detachedNetDrop = serverAccepted.get()
                                && ChatStreamRecovery.isRecoverableStreamDrop(ex);
                        if (detachedNetDrop) {
                            // Server accepted the detached run; do not stamp a false red API error
                            // card onto the partial stream or encourage duplicate re-sending.
                            turnError = ErrorNotice.forReload(ex);
                        } else {
                            JSONObject partialErr = buildErroredAssistantFallback(ex);
                            if (partialErr != null) appendOrUpdateMessage(partialErr);
                            turnError = ErrorNotice.forSend(ex, text, drafts, fallbackLabel);
                        }
                        if (!screenActive && snapSession != null) {
                            BadgeStore.get().recordAssistantError(
                                    snapSession, latestAssistantKey(), turnError.summary());
                        }
                    }
                    finalizeRunEnd(client);
                });
            }
        });
    }

    void steer(ArkClient client, String rawText, List<AssistantAttachments.Draft> rawDrafts, String fallbackLabel) {
        if (client == null || !busy || stopping) return;
        lastClient = client;
        String text = rawText == null ? "" : rawText.trim();
        List<AssistantAttachments.Draft> drafts = rawDrafts == null
                ? Collections.emptyList()
                : new ArrayList<>(rawDrafts);
        if (text.isEmpty() && drafts.isEmpty()) return;

        final int epoch = scopeEpoch;
        final AccountSession snapSession = activeSession;
        steerError = null;
        revision++;
        notifyScreen.run();

        controlPool.execute(() -> {
            try {
                List<AssistantAttachments.Draft> prepared = prepareAttachments(client, drafts, epoch);
                if (epoch != scopeEpoch || stopping) return;
                JSONArray metaAtts = AssistantAttachments.toMetaArray(prepared);
                JSONObject body = new JSONObject().put("message", text);
                if (!activeStreamId.isEmpty()) body.put("stream_id", activeStreamId);
                if (!prepared.isEmpty()) {
                    body.put("attachments", AssistantAttachments.toPayloadArray(prepared));
                }
                JSONObject res = client.withTimeouts(CONNECT_TIMEOUT_MS, 25_000).chatSteer(body);
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (res != null && res.optBoolean("steered", false)) {
                        JSONObject steerMsg = res.optJSONObject("user");
                        if (steerMsg == null) {
                            String displayText = text.isEmpty() ? (fallbackLabel == null ? "" : fallbackLabel) : text;
                            steerMsg = buildLocalUserMessage(displayText, prepared, true);
                        } else {
                            ensureSteerMeta(steerMsg, metaAtts);
                        }
                        appendOrUpdateMessage(steerMsg);
                        steerError = null;
                        revision++;
                        notifyScreen.run();
                    } else {
                        // Stream completed right before steer arrived: queue seamless follow-up turn.
                        queueFollowUp(text, prepared);
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    ApiException ex = toApiException(e);
                    steerError = ErrorNotice.forSteer(ex);
                    if (!screenActive && snapSession != null) {
                        BadgeStore.get().recordAssistantError(
                                snapSession, latestAssistantKey(), steerError.summary());
                    }
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void stop(ArkClient client, String stoppingLabel) {
        if (client == null || !busy || stopping) return;
        lastClient = client;
        final int epoch = scopeEpoch;
        stopping = true;
        steerError = null;
        live.markStopping(stoppingLabel);
        notifyScreen.run();
        String sid = activeStreamId;
        if (sid.isEmpty()) {
            ArkClient.StreamCancelHandle cancel = activeCancel;
            if (cancel != null) cancel.cancel();
        }
        controlPool.execute(() -> {
            try {
                client.withTimeouts(8_000, 15_000).chatStop(sid);
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch || !busy) return;
                    stopping = false;
                    live.cancelStopping();
                    steerError = ErrorNotice.forSteer(toApiException(e));
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void attach(ArkClient client, String streamId, boolean isStopping, Object startedAt) {
        if (client == null || busy) return;
        lastClient = client;
        final int epoch = scopeEpoch;
        final AccountSession snapSession = activeSession;
        final ArkClient.StreamCancelHandle cancelHandle = new ArkClient.StreamCancelHandle();
        activeCancel = cancelHandle;
        busy = true;
        sending = true;
        stopping = isStopping;
        activeStreamId = streamId == null ? "" : streamId.trim();
        loadFailure = null;
        turnError = null;
        steerError = null;
        live.startAttach(startedAt, isStopping, System.currentTimeMillis());
        revision++;
        notifyScreen.run();

        final String sid = activeStreamId;
        streamPool.execute(() -> {
            try {
                ArkClient streamClient = client.withTimeouts(CONNECT_TIMEOUT_MS, STREAM_READ_TIMEOUT_UNLIMITED);
                ChatStreamRecovery.Result result = ChatStreamRecovery.runWithReattach(
                        sid, true,
                        onEv -> streamClient.chatAttachStream(sid, onEv, cancelHandle),
                        (retrySid, onEv) -> streamClient.chatAttachStream(retrySid, onEv, cancelHandle),
                        ev -> main.post(() -> {
                            if (epoch != scopeEpoch) return;
                            applyLiveEvent(ev, null, null);
                        }),
                        () -> main.post(() -> {
                            if (epoch != scopeEpoch) return;
                            live.resetForReattach();
                            revision++;
                            notifyScreen.run();
                        }),
                        () -> epoch != scopeEpoch || cancelHandle.isCancelled() || (!isStopping && stopping),
                        ChatStreamRecovery.DEFAULT_BACKOFF_MS, Thread::sleep);
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    boolean gotDone = !result.needsHistorySync
                            && result.terminal != null
                            && "done".equals(result.terminal.optString("type"));
                    if (gotDone) {
                        JSONObject finalAssistant = handleTerminal(result.terminal, null, null);
                        notifyTerminalBadge(snapSession, finalAssistant);
                    }
                    finalizeRunEnd(client);
                    if (!gotDone && !busy) load(client, true, false);
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (epoch != scopeEpoch) return;
                    if (stopping) {
                        JSONObject partial = buildInterruptedAssistantFallback();
                        if (partial != null) appendOrUpdateMessage(partial);
                        finalizeRunEnd(client);
                        if (!busy) load(client, true, false);
                    } else {
                        ApiException ex = toApiException(e);
                        if (!ChatStreamRecovery.isRecoverableStreamDrop(ex)) {
                            JSONObject partialErr = buildErroredAssistantFallback(ex);
                            if (partialErr != null) appendOrUpdateMessage(partialErr);
                        }
                        turnError = ErrorNotice.forReload(ex);
                        if (!screenActive && snapSession != null) {
                            BadgeStore.get().recordAssistantError(
                                    snapSession, latestAssistantKey(), turnError.summary());
                        }
                        finalizeRunEnd(client);
                    }
                });
            }
        });
    }

    private void notifyTerminalBadge(AccountSession snapSession, JSONObject finalAssistant) {
        if (snapSession == null) return;
        String key = UnreadBadges.AssistantBadge.messageKey(finalAssistant);
        if (key.isEmpty()) key = latestAssistantKey();
        String msgErr = UnreadBadges.AssistantBadge.messageError(finalAssistant);
        if (screenActive) {
            BadgeStore.get().markAssistantViewed(snapSession, key);
        } else if (!msgErr.isEmpty()) {
            BadgeStore.get().recordAssistantError(snapSession, key, msgErr);
        } else {
            BadgeStore.get().recordAssistantUnread(snapSession, key);
        }
    }

    private void applyHistory(JSONObject data) {
        JSONArray incoming = data.optJSONArray("messages");
        messages = incoming == null ? new JSONArray() : incoming;
        if (data.optJSONObject("harness") != null) harness = data.optJSONObject("harness");
        if (data.optJSONObject("assistant") != null) config = data.optJSONObject("assistant");
        if (!busy) resetLive();
    }

    private void resetLive() {
        live.reset();
    }

    private void applyLiveEvent(JSONObject event, JSONObject optimisticUser, JSONArray metaAtts) {
        if (!sending || event == null) return;
        String type = event.optString("type");
        if ("stream_start".equals(type)) {
            String sid = event.optString("stream_id", "").trim();
            if (!sid.isEmpty()) activeStreamId = sid;
            live.applyEvent(event);
            scheduleNotify();
            return;
        }
        if ("user".equals(type)) {
            JSONObject savedUser = event.optJSONObject("message");
            if (savedUser != null) {
                mergeAttachmentsIntoMeta(savedUser, metaAtts);
                if (replaceOptimisticOrAppend(optimisticUser, savedUser)) {
                    revision++;
                    notifyScreen.run();
                }
            }
            return;
        }
        if ("steer_queued".equals(type)) {
            JSONObject steerUser = event.optJSONObject("user");
            if (steerUser == null) {
                steerUser = buildLocalUserMessage(event.optString("message", ""), Collections.emptyList(), true);
            } else {
                ensureSteerMeta(steerUser, null);
            }
            live.applyEvent(event);
            if (appendOrUpdateMessage(steerUser)) {
                revision++;
                notifyScreen.run();
            }
            return;
        }
        if ("status".equals(type) && "stopping".equals(event.optString("phase"))) {
            stopping = true;
        }
        live.applyEvent(event);
        scheduleNotify();
    }

    private JSONObject handleTerminal(JSONObject terminal, JSONObject optimisticUser, JSONArray metaAtts) {
        if (terminal == null) return null;
        JSONObject user = terminal.optJSONObject("user");
        if (user != null) {
            mergeAttachmentsIntoMeta(user, metaAtts);
            replaceOptimisticOrAppend(optimisticUser, user);
        }
        JSONObject assistant = terminal.optJSONObject("assistant");
        if (assistant != null) {
            if (terminal.optBoolean("interrupted", false)) {
                try {
                    JSONObject meta = assistant.optJSONObject("meta");
                    if (meta == null) {
                        meta = new JSONObject();
                        assistant.put("meta", meta);
                    }
                    meta.put("interrupted", true);
                } catch (JSONException ignored) {}
            }
            appendOrUpdateMessage(assistant);
        }
        if (terminal.optJSONObject("harness") != null) {
            harness = terminal.optJSONObject("harness");
        }
        return assistant;
    }

    private void finalizeRunEnd(ArkClient client) {
        main.removeCallbacks(notifyScreen);
        paintQueued = false;
        busy = false;
        sending = false;
        stopping = false;
        steerError = null;
        activeStreamId = "";
        activeCancel = null;
        resetLive();
        revision++;
        notifyScreen.run();

        if (pendingFollowUp != null) {
            PendingTurn next = pendingFollowUp;
            pendingFollowUp = null;
            ArkClient c = client != null ? client : lastClient;
            if (c != null) send(c, next.text, next.drafts, AssistantAttachments.joinNames(next.drafts));
        }
    }

    private void queueFollowUp(String text, List<AssistantAttachments.Draft> drafts) {
        if (pendingFollowUp == null) {
            pendingFollowUp = new PendingTurn(text, drafts);
        } else {
            String mergedText = pendingFollowUp.text.isEmpty() ? text
                    : (text.isEmpty() ? pendingFollowUp.text : pendingFollowUp.text + "\n" + text);
            List<AssistantAttachments.Draft> mergedDrafts = new ArrayList<>(pendingFollowUp.drafts);
            mergedDrafts.addAll(drafts);
            pendingFollowUp = new PendingTurn(mergedText, mergedDrafts);
        }
    }

    private List<AssistantAttachments.Draft> prepareAttachments(
            ArkClient client, List<AssistantAttachments.Draft> drafts, int epoch) {
        if (drafts == null || drafts.isEmpty() || epoch != scopeEpoch || stopping) return Collections.emptyList();
        List<AssistantAttachments.Draft> out = new ArrayList<>(drafts.size());
        for (AssistantAttachments.Draft d : drafts) {
            if (epoch != scopeEpoch || stopping) return Collections.emptyList();
            if (d == null) continue;
            String rawUrl = d.rawUrl;
            if (d.isImage() && rawUrl.isEmpty() && !d.dataBase64.isEmpty()) {
                try {
                    JSONObject up = new JSONObject()
                            .put("filename", d.name).put("mime_type", d.mime)
                            .put("data_base64", d.dataBase64).put("caption", d.name);
                    JSONObject res = client.withTimeouts(CONNECT_TIMEOUT_MS, 25_000)
                            .post("/api/media/project/upload", up);
                    if (res != null) {
                        JSONObject media = res.optJSONObject("media");
                        rawUrl = media != null ? media.optString("raw_url", "") : res.optString("raw_url", "");
                        if (rawUrl.isEmpty()) {
                            int id = media != null ? media.optInt("id", 0) : res.optInt("id", 0);
                            if (id > 0) rawUrl = "/api/media/project/" + id + "/raw";
                        }
                    }
                } catch (Exception ignored) {}
            }
            if (epoch != scopeEpoch || stopping) return Collections.emptyList();
            out.add(rawUrl.isEmpty() ? d : d.withRawUrl(rawUrl));
        }
        return out;
    }

    /** Replaces {@code optimistic} in place; returns {@code true} if visual refresh is needed. */
    private boolean replaceOptimisticOrAppend(JSONObject optimistic, JSONObject persisted) {
        if (persisted == null) return false;
        if (optimistic != null) {
            for (int i = messages.length() - 1; i >= 0; i--) {
                if (messages.optJSONObject(i) == optimistic) {
                    try { messages.put(i, persisted); } catch (JSONException ignored) {}
                    return !optimistic.optString("content", "").equals(persisted.optString("content", ""))
                            || hasAttachmentRawUrl(persisted);
                }
            }
        }
        return appendOrUpdateMessage(persisted);
    }

    private static boolean hasAttachmentRawUrl(JSONObject msg) {
        JSONObject meta = msg == null ? null : msg.optJSONObject("meta");
        JSONArray atts = meta == null ? null : meta.optJSONArray("attachments");
        if (atts == null) return false;
        for (int i = 0; i < atts.length(); i++) {
            JSONObject a = atts.optJSONObject(i);
            if (a != null && !a.optString("raw_url", "").trim().isEmpty()) return true;
        }
        return false;
    }

    private boolean appendOrUpdateMessage(JSONObject msg) {
        if (msg == null) return false;
        String id = messageIdOf(msg);
        if (!id.isEmpty()) {
            for (int i = messages.length() - 1; i >= 0; i--) {
                JSONObject existing = messages.optJSONObject(i);
                if (existing != null && id.equals(messageIdOf(existing))) {
                    try { messages.put(i, msg); } catch (JSONException ignored) {}
                    return false;
                }
            }
        }
        messages.put(msg);
        return true;
    }

    private static String messageIdOf(JSONObject msg) {
        if (msg == null || msg.isNull("id")) return "";
        String s = msg.optString("id", "").trim();
        return "0".equals(s) ? "" : s;
    }

    private static JSONObject buildLocalUserMessage(
            String content, List<AssistantAttachments.Draft> drafts, boolean steer) {
        return AssistantMessageBuilders.buildLocalUserMessage(content, drafts, steer);
    }

    private static void ensureSteerMeta(JSONObject msg, JSONArray metaAtts) {
        AssistantMessageBuilders.ensureSteerMeta(msg, metaAtts);
    }

    private static void mergeAttachmentsIntoMeta(JSONObject msg, JSONArray metaAtts) {
        AssistantMessageBuilders.mergeAttachmentsIntoMeta(msg, metaAtts);
    }

    private JSONObject buildInterruptedAssistantFallback() {
        return live.buildFallbackMessage(true, null, harness == null ? "" : harness.optString("label"));
    }

    private JSONObject buildErroredAssistantFallback(ApiException ex) {
        String errMsg = ex == null ? "" : ex.getMessage();
        return live.buildFallbackMessage(false, errMsg, harness == null ? "" : harness.optString("label"));
    }

    private void scheduleNotify() {
        if (!paintQueued) {
            paintQueued = true;
            main.postDelayed(notifyScreen, 48);
        }
    }

    private static ApiException toApiException(Exception e) {
        if (e instanceof ApiException) return (ApiException) e;
        String msg = e.getMessage();
        if (msg == null || msg.trim().isEmpty()) msg = e.getClass().getSimpleName();
        return new ApiException(-1, "CHAT_ERROR", msg);
    }
}
