package com.masteryip.arkstudio;

import android.text.Editable;
import android.text.TextWatcher;
import android.view.View;
import android.widget.*;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;
import org.json.*;
import java.util.*;

/** Node metadata on the mobile editor's document tab. */
final class EditorNodeFields {
    private EditorNodeFields() {}

    static void render(EditorActivity a, EditorBuffer b, boolean enabled, Runnable flags) {
        LinearLayout row = Ui.row(a);
        a.content.addView(row);
        select(a, b, row, "type", "types", R.string.in_type, enabled, flags);
        select(a, b, row, "status", "statuses", R.string.oe_status, enabled, flags);
        row = Ui.row(a);
        a.content.addView(row);
        select(a, b, row, "importance", "importance", R.string.oe_importance, enabled, flags);
        input(a, b, row, "start_at", R.string.oe_start, enabled, flags);
        row = Ui.row(a);
        a.content.addView(row);
        input(a, b, row, "end_at", R.string.oe_end, enabled, flags);
        input(a, b, row, "tags", R.string.field_tags, enabled, flags);
        owners(a, b, enabled);

    }

    private static void owners(EditorActivity a, EditorBuffer b, boolean enabled) {
        LinearLayout group = Ui.column(a);
        a.content.addView(group, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 6, 2, 4));
        group.addView(Ui.small(a, a.getString(R.string.oe_assignee)));
        Button owner = Ui.button(a, "", false, false);
        Runnable paint = () -> {
            String own = ResearchModel.text(b.unitInfo, "assignee");
            String effective = ResearchModel.text(b.unitInfo, "assignee_effective");
            JSONObject from = b.unitInfo.optJSONObject("assignee_from");
            String inherited = from == null ? "" : from.optString("title", from.optString("uid"));
            String label = !own.isEmpty() ? own : effective.isEmpty() ? a.getString(R.string.oe_unassigned)
                    : a.getString(R.string.oe_inherited, effective, inherited);
            owner.setText(label);
            owner.setEnabled(enabled);
        };
        group.addView(owner); paint.run();
        owner.setOnClickListener(v -> {
            a.call(() -> a.api.get("/api/project/assignees"), data -> {
                List<String> ids = new ArrayList<>(), labels = new ArrayList<>();
                ids.add(""); labels.add(a.getString(R.string.oe_unassigned));
                for (JSONObject member : ResearchModel.rows(data.optJSONArray("users"))) {
                    String name = member.optString("username");
                    if (name.isEmpty()) continue;
                    ids.add(name);
                    String display = member.optString("display_name", name);
                    labels.add(display.isEmpty() || display.equals(name) ? name : display + " (" + name + ")");
                }
                String current = ResearchModel.text(b.unitInfo, "assignee");
                if (!ids.contains(current)) { ids.add(current); labels.add(current); }
                new ArkDialogs.Platform(a).setTitle(R.string.oe_assignee)
                        .setSingleChoiceItems(labels.toArray(new String[0]), ids.indexOf(current), (d, index) -> {
                            d.dismiss();
                            String next = ids.get(index);
                            if (next.equals(current)) return;
                            owner.setEnabled(false);
                            Async.run(a, () -> a.api.patch("/api/units/" + ArkClient.enc(b.key),
                                            new JSONObject().put("assignee", next.isEmpty() ? JSONObject.NULL : next)).getJSONObject("unit"),
                                    saved -> { b.unitInfo = saved; paint.run(); },
                                    error -> { paint.run(); a.toastError(error); });
                        }).setNegativeButton(R.string.cancel, null).show();
            });
        });
        group.addView(Ui.small(a, a.getString(R.string.oe_agents)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 3));
        List<JSONObject> agents = ResearchModel.rows(b.unitInfo.optJSONArray("assignees"));
        if (agents.isEmpty()) group.addView(Ui.small(a, a.getString(R.string.oe_no_agents)));
        for (JSONObject agent : agents) {
            String uid = agent.optString("uid");
            Button button = Ui.button(a, agent.optString("title", uid), false, false);
            button.setOnClickListener(v -> a.startActivity(EditorActivity.unit(a, uid)));
            group.addView(button);
        }
    }

    private static LinearLayout cell(EditorActivity a, LinearLayout row, int label) {
        LinearLayout col = Ui.column(a);
        col.addView(Ui.small(a, a.getString(label)));
        LinearLayout.LayoutParams lp = Ui.margins(a, 0, Ui.WRAP, 2, 6, 2, 2);
        lp.weight = 1;
        row.addView(col, lp);
        return col;
    }

    private static void select(EditorActivity a, EditorBuffer b, LinearLayout row, String key,
                               String vocab, int label, boolean enabled, Runnable flags) {
        LinearLayout cell = cell(a, row, label);
        String current = b.fields.get(key);
        List<String> keys = new ArrayList<>(), labels = new ArrayList<>();
        JSONArray items = b.vocabulary == null ? null : b.vocabulary.optJSONArray(vocab);
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null || item.optString("id").isEmpty()) continue;
            String id = item.optString("id");
            keys.add(id);
            labels.add("importance".equals(key) ? item.optString("label", id) : Labels.of(a, id));
        }
        if (!keys.contains(current)) {
            keys.add(current);
            labels.add(Labels.of(a, current));
        }
        Spinner picker = new Spinner(a);
        picker.setContentDescription(a.getString(label));
        ArrayAdapter<String> adapter = new ArrayAdapter<>(a, android.R.layout.simple_spinner_item, labels);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        picker.setAdapter(adapter);
        picker.setSelection(keys.indexOf(current));
        picker.setEnabled(enabled && keys.size() > 1);
        picker.setMinimumHeight(Ui.dp(a, 44));
        cell.addView(picker);
        picker.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener() {
            public void onItemSelected(AdapterView<?> parent, View v, int at, long id) {
                b.fields.put(key, keys.get(at));
                flags.run();
            }
            public void onNothingSelected(AdapterView<?> parent) {}
        });
    }

    private static void input(EditorActivity a, EditorBuffer b, LinearLayout row, String key,
                              int label, boolean enabled, Runnable flags) {
        boolean tags = "tags".equals(key);
        EditText field = Ui.input(a, tags ? a.getString(label) : "YYYY-MM-DD",
                tags ? android.text.InputType.TYPE_CLASS_TEXT : android.text.InputType.TYPE_CLASS_DATETIME | android.text.InputType.TYPE_DATETIME_VARIATION_DATE);
        field.setSingleLine();
        field.setContentDescription(a.getString(label));
        field.setEnabled(enabled);
        field.setText(tags ? b.tagInput : b.fields.get(key));
        cell(a, row, label).addView(field);
        field.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            public void onTextChanged(CharSequence s, int start, int before, int count) {
                String value = s.toString();
                if (tags) {
                    b.tagInput = value;
                    value = String.join(", ", EditorBuffer.editableTags(Arrays.asList(value.split("[,，]"))));
                }
                b.fields.put(key, value.trim());
                flags.run();
            }
            public void afterTextChanged(Editable e) {}
        });
    }
}
