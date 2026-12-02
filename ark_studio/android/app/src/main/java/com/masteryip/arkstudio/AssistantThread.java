package com.masteryip.arkstudio;

import android.os.Handler;
import android.os.Looper;
import androidx.lifecycle.ViewModel;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import java.util.LinkedHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONArray;
import org.json.JSONObject;

/** Retains the active exchange while Android recreates the screen. State is published on the main thread. */
public final class AssistantThread extends ViewModel {
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final Handler main = new Handler(Looper.getMainLooper());
    final StringBuilder answer = new StringBuilder();
    final StringBuilder reasoning = new StringBuilder();
    final LinkedHashMap<String, JSONObject> steps = new LinkedHashMap<>();
    JSONArray messages = new JSONArray();
    JSONObject harness = new JSONObject(), config = new JSONObject();
    String question = "", phase = "";
    ApiException failure;
    boolean busy, loaded, sending;
    int revision;
    Runnable changed;
    private boolean disposed, paintQueued;
    private final Runnable notifyScreen = () -> { paintQueued = false; if (changed != null) changed.run(); };

    private interface Work { JSONObject run() throws Exception; }

    void load(ArkClient client) {
        if (busy) return;
        execute(() -> client.get("/api/chat?limit=100"), this::history);
    }

    void clear(ArkClient client) {
        if (busy || messages.length() == 0 && question.isEmpty()) return;
        execute(() -> client.delete("/api/chat"), result -> {
            messages = new JSONArray();
            resetPending();
        });
    }

    private void history(JSONObject data) {
        messages = data.optJSONArray("messages");
        if (messages == null) messages = new JSONArray();
        harness = data.optJSONObject("harness");
        config = data.optJSONObject("assistant");
        resetPending();
    }

    private void resetPending() {
        question = "";
        phase = "";
        answer.setLength(0);
        reasoning.setLength(0);
        steps.clear();
    }

    void send(ArkClient client, String text) {
        if (busy || text.trim().isEmpty()) return;
        resetPending();
        question = text.trim();
        String submitted = question;
        sending = true;
        execute(() -> client.withTimeouts(8000, 180000).chatStream(
                new JSONObject().put("message", submitted),
                event -> main.post(() -> apply(event))), data -> {
            JSONObject user = data.optJSONObject("user");
            if (user != null) messages.put(user);
            messages.put(data.optJSONObject("assistant"));
            if (data.optJSONObject("harness") != null) harness = data.optJSONObject("harness");
            resetPending();
        });
    }

    private void apply(JSONObject event) {
        if (disposed || !sending) return;
        switch (event.optString("type")) {
            case "content": answer.append(event.optString("text")); break;
            case "reasoning": reasoning.append(event.optString("text")); break;
            case "status": phase = event.optString("text", event.optString("phase")); break;
            case "tool":
                String id = event.optString("id");
                JSONObject step = steps.get(id);
                if (step == null) steps.put(id, event);
                else {
                    java.util.Iterator<String> keys = event.keys();
                    while (keys.hasNext()) {
                        String key = keys.next();
                        try { step.put(key, event.get(key)); }
                        catch (org.json.JSONException ignored) { /* keys come from this JSON object */ }
                    }
                }
                break;
            default: return;
        }
        if (!paintQueued) {
            paintQueued = true;
            main.postDelayed(notifyScreen, 48);
        }
    }

    private void execute(Work work, java.util.function.Consumer<JSONObject> success) {
        busy = true;
        failure = null;
        revision++;
        notifyScreen.run();
        worker.execute(() -> {
            try {
                JSONObject value = work.run();
                main.post(() -> {
                    if (disposed) return;
                    success.accept(value);
                    loaded = true;
                    complete();
                });
            } catch (Exception e) {
                main.post(() -> {
                    if (disposed) return;
                    failure = e instanceof ApiException ? (ApiException)e :
                            new ApiException(-1, "CHAT_ERROR", e.getMessage());
                    complete();
                });
            }
        });
    }

    private void complete() {
        main.removeCallbacks(notifyScreen);
        busy = false;
        sending = false;
        revision++;
        notifyScreen.run();
    }

    @Override protected void onCleared() {
        disposed = true;
        changed = null;
        main.removeCallbacks(notifyScreen);
        worker.shutdown();
    }
}
