package com.masteryip.arkstudio;

import android.os.Handler;
import android.os.Looper;

import androidx.lifecycle.ViewModel;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.AssistantAttachments;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Retains the active unified ARK Assistant conversation and detached background stream across
 * configuration changes, aligned with web {@code assistant-store.js} (T-0397 / T-0406 / T-0415).
 *
 * <p>Uses a dedicated streaming executor plus a concurrent control executor so {@link #stop} and
 * {@link #steer} execute immediately while a streaming HTTP response is open. Leaving the screen
 * never cancels the server-side detached run; reopening re-attaches via {@code GET /api/chat/stream}.
 */
public final class AssistantThread extends ViewModel {
    private static final int CONNECT_TIMEOUT_MS = 10_000;
    private static final int STREAM_READ_TIMEOUT_UNLIMITED = 0;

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

    final StringBuilder answer = new StringBuilder();
    final StringBuilder reasoning = new StringBuilder();
    final LinkedHashMap<String, JSONObject> steps = new LinkedHashMap<>();

    JSONArray messages = new JSONArray();
    JSONObject harness = new JSONObject();
    JSONObject config = new JSONObject();

    String activeStreamId = "";
    String phase = "";
    ApiException failure;
    boolean busy;
    boolean loaded;
    boolean loading;
    boolean sending;
    boolean stopping;
    int revision;
    Runnable changed;

    private ArkClient lastClient;
    private PendingTurn pendingFollowUp;
    private boolean disposed;
    private boolean paintQueued;
    private final Runnable notifyScreen = () -> {
        paintQueued = false;
        if (changed != null) changed.run();
    };

    private static final class PendingTurn {
        final String text;
        final List<AssistantAttachments.Draft> drafts;

        PendingTurn(String text, List<AssistantAttachments.Draft> drafts) {
            this.text = text == null ? "" : text;
            this.drafts = drafts == null ? Collections.emptyList() : new ArrayList<>(drafts);
        }
    }

    void load(ArkClient client) {
        load(client, false);
    }

    void load(ArkClient client, boolean force) {
        if (client == null) return;
        lastClient = client;
        if (loading && !force) return;
        loading = true;
        failure = null;
        revision++;
        notifyScreen.run();
        controlPool.execute(() -> {
            try {
                JSONObject data = client.get("/api/chat?limit=100");
                main.post(() -> {
                    if (disposed) return;
                    loading = false;
                    loaded = true;
                    applyHistory(data);
                    JSONObject activeRun = data.optJSONObject("active_run");
                    String runStreamId = activeRun == null ? "" : activeRun.optString("stream_id", "").trim();
                    boolean runStopping = activeRun != null && activeRun.optBoolean("stopping", false);
                    revision++;
                    notifyScreen.run();
                    if (!runStreamId.isEmpty() && !busy) {
                        attach(client, runStreamId, runStopping);
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    loading = false;
                    failure = toApiException(e);
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void clear(ArkClient client) {
        if (client == null || busy || messages.length() == 0) return;
        lastClient = client;
        loading = true;
        failure = null;
        revision++;
        notifyScreen.run();
        controlPool.execute(() -> {
            try {
                client.delete("/api/chat");
                main.post(() -> {
                    if (disposed) return;
                    loading = false;
                    messages = new JSONArray();
                    resetLive();
                    revision++;
                    notifyScreen.run();
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    loading = false;
                    failure = toApiException(e);
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void send(ArkClient client, String rawText, List<AssistantAttachments.Draft> rawDrafts, String fallbackLabel) {
        if (client == null) return;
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

        busy = true;
        sending = true;
        stopping = false;
        activeStreamId = "";
        failure = null;
        resetLive();

        String displayText = text.isEmpty() ? (fallbackLabel == null ? "" : fallbackLabel) : text;
        JSONObject optimisticUser = buildLocalUserMessage(displayText, drafts, false);
        messages.put(optimisticUser);
        revision++;
        notifyScreen.run();

        streamPool.execute(() -> {
            try {
                List<AssistantAttachments.Draft> prepared = prepareAttachments(client, drafts);
                JSONArray metaAtts = AssistantAttachments.toMetaArray(prepared);
                JSONObject payload = new JSONObject().put("message", text);
                if (!prepared.isEmpty()) {
                    payload.put("attachments", AssistantAttachments.toPayloadArray(prepared));
                }
                JSONObject terminal = client.withTimeouts(CONNECT_TIMEOUT_MS, STREAM_READ_TIMEOUT_UNLIMITED)
                        .chatStream(payload, ev -> main.post(() -> applyLiveEvent(ev, optimisticUser, metaAtts)));
                main.post(() -> {
                    if (disposed) return;
                    handleTerminal(terminal, optimisticUser, metaAtts);
                    finalizeRunEnd(client);
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    if (stopping) {
                        JSONObject partial = buildInterruptedAssistantFallback();
                        if (partial != null) appendOrUpdateMessage(partial);
                    } else {
                        failure = toApiException(e);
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

        controlPool.execute(() -> {
            try {
                List<AssistantAttachments.Draft> prepared = prepareAttachments(client, drafts);
                JSONArray metaAtts = AssistantAttachments.toMetaArray(prepared);
                JSONObject body = new JSONObject().put("message", text);
                if (!activeStreamId.isEmpty()) body.put("stream_id", activeStreamId);
                if (!prepared.isEmpty()) {
                    body.put("attachments", AssistantAttachments.toPayloadArray(prepared));
                }
                JSONObject res = client.withTimeouts(CONNECT_TIMEOUT_MS, 25_000).chatSteer(body);
                main.post(() -> {
                    if (disposed) return;
                    if (res != null && res.optBoolean("steered", false)) {
                        JSONObject steerMsg = res.optJSONObject("user");
                        if (steerMsg == null) {
                            String displayText = text.isEmpty() ? (fallbackLabel == null ? "" : fallbackLabel) : text;
                            steerMsg = buildLocalUserMessage(displayText, prepared, true);
                        } else {
                            ensureSteerMeta(steerMsg, metaAtts);
                        }
                        appendOrUpdateMessage(steerMsg);
                        revision++;
                        notifyScreen.run();
                    } else {
                        // Stream completed right before steer arrived: queue seamless follow-up turn.
                        queueFollowUp(text, prepared);
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    failure = toApiException(e);
                    revision++;
                    notifyScreen.run();
                });
            }
        });
    }

    void stop(ArkClient client, String stoppingLabel) {
        if (client == null || !busy || stopping) return;
        lastClient = client;
        stopping = true;
        if (stoppingLabel != null && !stoppingLabel.isEmpty()) phase = stoppingLabel;
        notifyScreen.run();
        String sid = activeStreamId;
        controlPool.execute(() -> {
            try {
                client.withTimeouts(8_000, 15_000).chatStop(sid);
            } catch (Exception ignored) {
                // Stream listener handles final state; refresh on idle if needed.
            }
        });
    }

    void attach(ArkClient client, String streamId, boolean isStopping) {
        if (client == null || busy) return;
        lastClient = client;
        busy = true;
        sending = true;
        stopping = isStopping;
        activeStreamId = streamId == null ? "" : streamId.trim();
        failure = null;
        resetLive();
        revision++;
        notifyScreen.run();

        final String sid = activeStreamId;
        streamPool.execute(() -> {
            try {
                JSONObject terminal = client.withTimeouts(CONNECT_TIMEOUT_MS, STREAM_READ_TIMEOUT_UNLIMITED)
                        .chatAttachStream(sid, ev -> main.post(() -> applyLiveEvent(ev, null, null)));
                main.post(() -> {
                    if (disposed) return;
                    boolean gotDone = terminal != null && "done".equals(terminal.optString("type"));
                    if (gotDone) {
                        handleTerminal(terminal, null, null);
                    }
                    finalizeRunEnd(client);
                    if (!gotDone) {
                        load(client, true);
                    }
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    finalizeRunEnd(client);
                    load(client, true);
                });
            }
        });
    }

    private void applyHistory(JSONObject data) {
        JSONArray incoming = data.optJSONArray("messages");
        messages = incoming == null ? new JSONArray() : incoming;
        if (data.optJSONObject("harness") != null) harness = data.optJSONObject("harness");
        if (data.optJSONObject("assistant") != null) config = data.optJSONObject("assistant");
        if (!busy) resetLive();
    }

    private void resetLive() {
        phase = "";
        answer.setLength(0);
        reasoning.setLength(0);
        steps.clear();
    }

    private void applyLiveEvent(JSONObject event, JSONObject optimisticUser, JSONArray metaAtts) {
        if (disposed || !sending || event == null) return;
        switch (event.optString("type")) {
            case "stream_start":
                String sid = event.optString("stream_id", "").trim();
                if (!sid.isEmpty()) activeStreamId = sid;
                scheduleNotify();
                return;
            case "user":
                JSONObject savedUser = event.optJSONObject("message");
                if (savedUser != null) {
                    mergeAttachmentsIntoMeta(savedUser, metaAtts);
                    replaceOptimisticOrAppend(optimisticUser, savedUser);
                    revision++;
                    notifyScreen.run();
                }
                return;
            case "steer_queued":
                JSONObject steerUser = event.optJSONObject("user");
                if (steerUser == null) {
                    steerUser = buildLocalUserMessage(event.optString("message", ""), Collections.emptyList(), true);
                } else {
                    ensureSteerMeta(steerUser, null);
                }
                if (appendOrUpdateMessage(steerUser)) {
                    revision++;
                    notifyScreen.run();
                }
                return;
            case "steer_applied":
                String appliedText = event.optString("text", "");
                if (!appliedText.isEmpty()) phase = appliedText;
                scheduleNotify();
                return;
            case "content":
                answer.append(event.optString("text"));
                scheduleNotify();
                return;
            case "reasoning":
                reasoning.append(event.optString("text"));
                scheduleNotify();
                return;
            case "status":
                if ("stopping".equals(event.optString("phase"))) {
                    stopping = true;
                }
                phase = event.optString("text", event.optString("phase"));
                scheduleNotify();
                return;
            case "tool":
                String id = event.optString("id");
                if (id.isEmpty()) return;
                JSONObject step = steps.get(id);
                if (step == null) {
                    steps.put(id, event);
                } else {
                    Iterator<String> keys = event.keys();
                    while (keys.hasNext()) {
                        String key = keys.next();
                        try { step.put(key, event.get(key)); }
                        catch (JSONException ignored) {}
                    }
                }
                scheduleNotify();
                return;
            default:
                return;
        }
    }

    private void handleTerminal(JSONObject terminal, JSONObject optimisticUser, JSONArray metaAtts) {
        if (terminal == null) return;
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
    }

    private void finalizeRunEnd(ArkClient client) {
        main.removeCallbacks(notifyScreen);
        paintQueued = false;
        busy = false;
        sending = false;
        stopping = false;
        activeStreamId = "";
        resetLive();
        revision++;
        notifyScreen.run();

        if (pendingFollowUp != null) {
            PendingTurn next = pendingFollowUp;
            pendingFollowUp = null;
            ArkClient c = client != null ? client : lastClient;
            if (c != null) {
                send(c, next.text, next.drafts, AssistantAttachments.joinNames(next.drafts));
            }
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
            ArkClient client, List<AssistantAttachments.Draft> drafts) {
        if (drafts == null || drafts.isEmpty()) return Collections.emptyList();
        List<AssistantAttachments.Draft> out = new ArrayList<>(drafts.size());
        for (AssistantAttachments.Draft d : drafts) {
            if (d == null) continue;
            String rawUrl = d.rawUrl;
            if (d.isImage() && rawUrl.isEmpty() && !d.dataBase64.isEmpty()) {
                try {
                    JSONObject up = new JSONObject()
                            .put("filename", d.name)
                            .put("mime_type", d.mime)
                            .put("data_base64", d.dataBase64)
                            .put("caption", d.name);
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
                } catch (Exception ignored) {
                    // Best-effort persistence; inline base64 still reaches the model.
                }
            }
            out.add(rawUrl.isEmpty() ? d : d.withRawUrl(rawUrl));
        }
        return out;
    }

    private void replaceOptimisticOrAppend(JSONObject optimistic, JSONObject persisted) {
        if (persisted == null) return;
        if (optimistic != null) {
            for (int i = messages.length() - 1; i >= 0; i--) {
                if (messages.optJSONObject(i) == optimistic) {
                    try { messages.put(i, persisted); } catch (JSONException ignored) {}
                    return;
                }
            }
        }
        appendOrUpdateMessage(persisted);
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
        JSONObject msg = new JSONObject();
        try {
            msg.put("role", "user");
            msg.put("content", content == null ? "" : content);
            JSONObject meta = new JSONObject();
            if (steer) meta.put("steer", true);
            if (drafts != null && !drafts.isEmpty()) {
                meta.put("attachments", AssistantAttachments.toMetaArray(drafts));
            }
            msg.put("meta", meta);
        } catch (JSONException ignored) {}
        return msg;
    }

    private static void ensureSteerMeta(JSONObject msg, JSONArray metaAtts) {
        try {
            JSONObject meta = msg.optJSONObject("meta");
            if (meta == null) {
                meta = new JSONObject();
                msg.put("meta", meta);
            }
            meta.put("steer", true);
            if (metaAtts != null && metaAtts.length() > 0
                    && (meta.optJSONArray("attachments") == null || meta.optJSONArray("attachments").length() == 0)) {
                meta.put("attachments", metaAtts);
            }
        } catch (JSONException ignored) {}
    }

    private static void mergeAttachmentsIntoMeta(JSONObject msg, JSONArray metaAtts) {
        if (msg == null || metaAtts == null || metaAtts.length() == 0) return;
        try {
            JSONObject meta = msg.optJSONObject("meta");
            if (meta == null) {
                meta = new JSONObject();
                msg.put("meta", meta);
            }
            if (meta.optJSONArray("attachments") == null || meta.optJSONArray("attachments").length() == 0) {
                meta.put("attachments", metaAtts);
            }
        } catch (JSONException ignored) {}
    }

    private JSONObject buildInterruptedAssistantFallback() {
        if (answer.length() == 0 && reasoning.length() == 0 && steps.isEmpty()) return null;
        JSONObject msg = new JSONObject();
        try {
            msg.put("role", "assistant");
            msg.put("content", answer.toString());
            JSONObject meta = new JSONObject();
            meta.put("interrupted", true);
            if (reasoning.length() > 0) meta.put("reasoning", reasoning.toString());
            if (harness != null && !harness.optString("label").isEmpty()) {
                meta.put("harness", harness.optString("label"));
            }
            msg.put("meta", meta);
            if (!steps.isEmpty()) {
                JSONArray tools = new JSONArray();
                for (JSONObject s : steps.values()) tools.put(s);
                msg.put("tools", tools);
            }
        } catch (JSONException ignored) {}
        return msg;
    }

    private void scheduleNotify() {
        if (!paintQueued) {
            paintQueued = true;
            main.postDelayed(notifyScreen, 48);
        }
    }

    private static ApiException toApiException(Exception e) {
        return e instanceof ApiException
                ? (ApiException) e
                : new ApiException(-1, "CHAT_ERROR", e.getMessage());
    }

    @Override
    protected void onCleared() {
        disposed = true;
        changed = null;
        main.removeCallbacks(notifyScreen);
        streamPool.shutdownNow();
        controlPool.shutdownNow();
    }
}
