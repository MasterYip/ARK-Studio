package com.masteryip.arkstudio;

import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.Labels;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** Keeps next-turn model/permission choices on this session, using the same presets as the web. */
final class SessionOptions {
    private final RunActivity a;
    private final SessionDialogs dialogs;
    private final Map<String, String> next = new LinkedHashMap<>();

    SessionOptions(RunActivity owner) {
        a = owner;
        dialogs = new SessionDialogs(a);
    }

    String value(JSONObject run, String key) {
        if (!Transcript.isActive(run) && next.containsKey(key)) return next.get(key);
        return run.isNull(key) ? "" : run.optString(key);
    }

    String modelLabel(JSONObject run) {
        String model = value(run, "model");
        return model.isEmpty() ? a.getString(R.string.sw_default_model) : model;
    }

    void apply(JSONObject run, JSONObject body) throws JSONException {
        for (String key : new String[] {"platform", "model", "effort", "access_mode"})
            if (!run.isNull(key) || next.containsKey(key)) body.put(key, value(run, key));
    }

    void open(JSONObject run, boolean access) {
        if (run == null) return;
        if (Transcript.isActive(run) || a.session.isReadOnly()) {
            StringBuilder text = new StringBuilder();
            for (String key : new String[] {"platform", "model", "effort", "access_mode"}) {
                String v = value(run, key);
                int label =
                        "platform".equals(key)
                                ? R.string.session_provider
                                : "model".equals(key)
                                        ? R.string.sw_model_name
                                        : "effort".equals(key)
                                                ? R.string.sw_effort
                                                : R.string.sw_access;
                text.append(a.getString(label))
                        .append(" · ")
                        .append(v.isEmpty() ? a.getString(R.string.sw_default) : Labels.of(a, v))
                        .append("\n");
            }
            if (Transcript.isActive(run)) text.append("\n").append(a.getString(R.string.sw_locked));
            dialogs.message(
                    a.getString(access ? R.string.sw_access : R.string.sw_model),
                    text.toString().trim());
            return;
        }
        a.call(
                () -> a.api.get("/api/agent-sessions/presets"),
                result -> {
                    List<JSONObject> presets =
                            SessionThread.objects(result.optJSONArray("presets"));
                    JSONObject selected = new JSONObject();
                    for (JSONObject preset : presets)
                        if (value(run, "platform").equals(preset.optString("id")))
                            selected = preset;
                    show(run, selected, presets, access);
                });
    }

    private void show(JSONObject run, JSONObject preset, List<JSONObject> presets, boolean access) {
        if (access) {
            JSONArray modes = run.optJSONArray("permission_modes");
            if (modes == null) modes = preset.optJSONArray("permission_modes");
            if (modes == null) modes = preset.optJSONArray("access_modes");
            List<SessionDialogs.Choice> rows = new ArrayList<>();
            for (int i = 0; modes != null && i < modes.length(); i++)
                add(rows, run, "access_mode", modes.optString(i), Labels.of(a, modes.optString(i)));
            if (rows.isEmpty())
                add(rows, run, "access_mode", "read_only", Labels.of(a, "read_only"));
            dialogs.choices(R.string.sw_access, rows, false);
            return;
        }
        List<SessionDialogs.Choice> groups = new ArrayList<>();
        groups.add(
                dialogs.choice(
                        R.string.session_provider,
                        () -> {
                            List<SessionDialogs.Choice> rows = new ArrayList<>();
                            for (JSONObject p : presets)
                                if (p.optBoolean("available")) {
                                    String id = p.optString("id"), label = p.optString("label", id);
                                    if (!id.isEmpty())
                                        rows.add(
                                                new SessionDialogs.Choice(
                                                        label,
                                                        () -> {
                                                            if (!id.equals(
                                                                    value(run, "platform"))) {
                                                                next.put("platform", id);
                                                                next.put("model", "");
                                                                next.put("effort", "");
                                                                next.put(
                                                                        "access_mode", "read_only");
                                                                a.optionsChanged();
                                                            }
                                                        }));
                                }
                            dialogs.choices(R.string.session_provider, rows, false);
                        }));
        JSONObject caps = preset.optJSONObject("provider_capabilities");
        List<JSONObject> suggested =
                SessionThread.objects(caps == null ? null : caps.optJSONArray("model_options"));
        groups.add(
                dialogs.choice(
                        R.string.sw_model_name,
                        () -> {
                            Map<String, String> models = new LinkedHashMap<>();
                            models.put("", a.getString(R.string.sw_default_model));
                            JSONArray configured = preset.optJSONArray("models");
                            for (int i = 0; configured != null && i < configured.length(); i++)
                                models.put(configured.optString(i), configured.optString(i));
                            for (JSONObject row : suggested)
                                if (!row.optString("id").isEmpty())
                                    models.put(
                                            row.optString("id"),
                                            row.optString("label", row.optString("id")));
                            List<SessionDialogs.Choice> rows = new ArrayList<>();
                            for (Map.Entry<String, String> model : models.entrySet())
                                add(rows, run, "model", model.getKey(), model.getValue());
                            dialogs.choices(R.string.sw_model_name, rows, true);
                        }));
        groups.add(
                dialogs.choice(
                        R.string.sw_effort,
                        () -> {
                            List<SessionDialogs.Choice> rows = new ArrayList<>();
                            add(rows, run, "effort", "", a.getString(R.string.sw_default));
                            JSONArray efforts = preset.optJSONArray("efforts");
                            if (efforts == null || efforts.length() == 0)
                                for (JSONObject model : suggested)
                                    if (value(run, "model").equals(model.optString("id"))
                                            || value(run, "model").isEmpty()
                                                    && model.optBoolean("default")) {
                                        efforts = model.optJSONArray("efforts");
                                        break;
                                    }
                            if ((efforts == null || efforts.length() == 0) && caps != null)
                                efforts = caps.optJSONArray("efforts");
                            for (int i = 0; efforts != null && i < efforts.length(); i++)
                                add(
                                        rows,
                                        run,
                                        "effort",
                                        efforts.optString(i),
                                        efforts.optString(i));
                            dialogs.choices(R.string.sw_effort, rows, false);
                        }));
        dialogs.choices(R.string.sw_model, groups, false);
    }

    private void add(
            List<SessionDialogs.Choice> rows, JSONObject run, String key, String id, String name) {
        rows.add(
                new SessionDialogs.Choice(
                        (id.equals(value(run, key)) ? "✓  " : "") + name,
                        () -> {
                            if ("model".equals(key) && !id.equals(value(run, key)))
                                next.put("effort", "");
                            next.put(key, id);
                            a.optionsChanged();
                        }));
    }
}
