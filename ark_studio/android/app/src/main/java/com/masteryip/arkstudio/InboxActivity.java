package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.rows;
import static com.masteryip.arkstudio.ResearchModel.text;

import android.os.Bundle;
import android.view.View;
import android.widget.*;

import androidx.appcompat.app.AlertDialog;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

public final class InboxActivity extends BaseActivity {
    private static final String[] GROUPS = {"open", "filed", "rejected"};
    private static final int PAGE = 30;
    private int group, request, page;
    private String filter = "", source = "", project = "";
    private JSONObject snapshot = new JSONObject();

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        if (state != null) {
            group = state.getInt("group");
            filter = state.getString("filter", "");
            page = state.getInt("page");
            source = state.getString("source", "");
            project = state.getString("project", "");
        }
        buildFrame(getString(R.string.status_inbox), true);
        setSubtitle(session.user);
        if (!session.isReadOnly()) addAction("+", v -> newItem());
        reload();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putInt("group", group);
        out.putInt("page", page);
        out.putString("filter", filter);
        out.putString("source", source);
        out.putString("project", project);
    }

    @Override
    protected void reload() {
        int generation = ++request;
        Async.run(
                this,
                () -> api.get("/api/inbox?status=" + GROUPS[group] + "&limit=500"),
                data -> {
                    if (request != generation) return;
                    doneRefreshing();
                    snapshot = data;
                    render();
                },
                e -> {
                    if (generation == request) showError(e);
                });
    }

    private LinearLayout strip(LinearLayout parent) {
        HorizontalScrollView h = new HorizontalScrollView(this);
        h.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        h.addView(row);
        parent.addView(h);
        return row;
    }

    private Button button(LinearLayout parent, String label, Runnable click) {
        Button b = Ui.button(this, label, false, false);
        parent.addView(b);
        b.setOnClickListener(v -> click.run());
        return b;
    }

    private void render() {
        content.removeAllViews();
        LinearLayout tabs = Ui.row(this);
        content.addView(tabs);
        String[] labels = getResources().getStringArray(R.array.inbox_groups);
        for (int i = 0; i < GROUPS.length; i++) {
            int index = i;
            Button b = Ui.button(this, labels[i], group == i, false);
            b.setSelected(group == i);
            b.setPaddingRelative(Ui.dp(this, 4), 0, Ui.dp(this, 4), 0);
            tabs.addView(b, Ui.lp(0, Ui.WRAP, 1));
            b.setOnClickListener(
                    v -> {
                        group = index;
                        page = 0;
                        reload();
                    });
        }
        EditText field = Ui.input(this, getString(R.string.global_search), 1);
        field.setSingleLine();
        field.setText(filter);
        content.addView(field);
        LinearLayout filters = strip(content);
        LinkedHashMap<String, String> projects =
                options(
                        snapshot.optJSONArray("projects"),
                        "id",
                        "name",
                        getString(R.string.in_all_projects));
        LinkedHashMap<String, String> sources =
                options(
                        snapshot.optJSONArray("sources"),
                        null,
                        null,
                        getString(R.string.in_all_sources));
        button(
                filters,
                projects.getOrDefault(project, project),
                () ->
                        choose(
                                projects,
                                project,
                                id -> {
                                    project = id;
                                    page = 0;
                                    render();
                                }));
        button(
                filters,
                sources.getOrDefault(source, source),
                () ->
                        choose(
                                sources,
                                source,
                                id -> {
                                    source = id;
                                    page = 0;
                                    render();
                                }));
        if (!session.isReadOnly() && group == 0) {
            button(filters, getString(R.string.in_bulk), () -> bulk(true));
            button(filters, getString(R.string.in_mark_seen), () -> bulk(false));
            button(filters, getString(R.string.in_prefs), this::preferences);
        }
        LinearLayout list = Ui.column(this);
        content.addView(list);
        field.addTextChangedListener(
                new android.text.TextWatcher() {
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    public void afterTextChanged(android.text.Editable e) {}

                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        filter = s.toString();
                        page = 0;
                        cards(list);
                    }
                });
        cards(list);
    }

    private List<JSONObject> filtered() {
        List<JSONObject> found = rows(snapshot.optJSONArray("items"));
        found.removeIf(i -> !InboxDraft.matches(i, project, source, filter));
        found.sort(Comparator.comparing((JSONObject i) -> text(i, "received_at")).reversed());
        return found;
    }

    private void cards(LinearLayout section) {
        section.removeAllViews();
        List<JSONObject> found = filtered();
        page = Math.min(page, Math.max(0, found.size() - 1) / PAGE);
        for (int i = page * PAGE; i < Math.min(found.size(), (page + 1) * PAGE); i++) {
            JSONObject item = found.get(i);
            LinearLayout card = Ui.card(this);
            LinearLayout head = Ui.row(this);
            head.setGravity(android.view.Gravity.CENTER_VERTICAL);
            if (group == 0 && !item.optBoolean("seen")) {
                android.view.View dot = new android.view.View(this);
                dot.setContentDescription(getString(R.string.in_unread));
                dot.setBackground(Ui.rounded(Ui.accent(this), 0, this, 6));
                head.addView(dot, Ui.margins(this, Ui.dp(this, 8), Ui.dp(this, 8), 0, 0, 7, 0));
            }
            head.addView(Ui.label(this, text(item, "title"), 16, Ui.text(this), true),
                    Ui.lp(0, Ui.WRAP, 1));
            card.addView(head);
            card.addView(
                    Ui.small(
                            this,
                            String.join(
                                    " · ",
                                    Arrays.asList(
                                            text(item, "source"),
                                            text(item, "status"),
                                            Fmt.ago(this, text(item, "received_at"))))));
            TextView preview = Ui.body(this, text(item, "body"));
            preview.setMaxLines(3);
            preview.setEllipsize(android.text.TextUtils.TruncateAt.END);
            card.addView(preview);
            String target = InboxDraft.target(item);
            if (!target.isEmpty()) card.addView(Ui.small(this, projectName(target)));
            Ui.clickable(card, v -> detail(item));
            section.addView(card);
        }
        if (found.isEmpty()) section.addView(Ui.small(this, getString(R.string.node_no_results)));
        if (found.size() > PAGE) {
            LinearLayout controls = strip(section);
            button(
                            controls,
                            getString(R.string.node_previous),
                            () -> {
                                page--;
                                cards(section);
                                scroll.scrollTo(0, 0);
                            })
                    .setEnabled(page > 0);
            button(
                            controls,
                            getString(R.string.node_next),
                            () -> {
                                page++;
                                cards(section);
                                scroll.scrollTo(0, 0);
                            })
                    .setEnabled((page + 1) * PAGE < found.size());
            controls.addView(
                    Ui.small(
                            this,
                            (page * PAGE + 1)
                                    + "—"
                                    + Math.min(found.size(), (page + 1) * PAGE)
                                    + "/"
                                    + found.size()));
        }
    }

    private void metadata(LinearLayout body, int label, String value) {
        if (value.isEmpty()) return;
        LinearLayout row = Ui.row(this);
        row.setGravity(android.view.Gravity.TOP);
        row.addView(Ui.small(this, getString(label)), Ui.lp(0, Ui.WRAP, 1));
        TextView text = Ui.body(this, value);
        text.setTextIsSelectable(true);
        row.addView(text, Ui.lp(0, Ui.WRAP, 2));
        body.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
    }

    private void detail(JSONObject item) {
        LinearLayout body = Ui.card(this);
        ScrollView scroller = new ScrollView(this);
        scroller.addView(body);
        AlertDialog dialog =
                new ArkDialogs.Compat(this)
                        .setTitle(text(item, "title"))
                        .setView(scroller)
                        .setNegativeButton(R.string.cancel, null)
                        .create();
        body.addView(MarkdownView.render(this, text(item, "body"), url -> Links.open(this, url)));
        String[] itemKeys = {"source", "channel", "sender", "received_at", "due_at", "note"};
        int[] itemLabels = {R.string.label_source, R.string.in_channel, R.string.in_sender,
                R.string.in_received, R.string.in_due, R.string.label_note};
        for (int i = 0; i < itemKeys.length; i++)
            metadata(body, itemLabels[i], text(item, itemKeys[i]));
        JSONObject proposal = item.optJSONObject("proposal");
        if (proposal != null) {
            body.addView(Ui.heading(this, getString(R.string.in_proposal)));
            Map<String, String> draft = InboxDraft.baseline(item);
            body.addView(
                    Ui.body(
                            this,
                            projectName(draft.get("project"))
                                    + "  ·  "
                                    + Labels.of(this, draft.get("type"))
                                    + "  ·  "
                                    + draft.get("title")));
            String[] keys = {"parent", "line", "agent", "session", "provider", "reason", "issue", "new_line"};
            int[] labels = {R.string.inbox_parent, R.string.inbox_line, R.string.in_agent, R.string.in_run,
                    R.string.in_provider, R.string.in_reason, R.string.in_issue, R.string.in_newline};
            for (int i = 0; i < keys.length; i++) {
                String value = text(proposal, keys[i]);
                if (!"false".equals(value)) metadata(body, labels[i], value);
            }
            if (!proposal.isNull("confidence"))
                body.addView(
                        Ui.small(
                                this,
                                getString(
                                        R.string.in_confidence,
                                        Math.round(proposal.optDouble("confidence") * 100))));
        }
        if (!text(item, "source_url").isEmpty())
            button(
                    body,
                    getString(R.string.inbox_source),
                    () -> Links.open(this, text(item, "source_url")));
        if (!text(item, "filed_uid").isEmpty())
            button(
                    body,
                    projectName(text(item, "filed_project")) + " · " + text(item, "filed_uid"),
                    () -> {
                        dialog.dismiss();
                        openFiled(item);
                    });
        JSONArray guidance = item.optJSONArray("guidance");
        for (JSONObject note : rows(guidance)) body.addView(Ui.small(this, text(note, "note")));
        JSONObject delivery = item.optJSONObject("delivery");
        if (delivery != null)
            for (String key : new String[] {"status", "agent", "session", "error", "message"})
                if (!text(delivery, key).isEmpty())
                    body.addView(Ui.small(this, text(delivery, key)));
        if (!session.isReadOnly()) {
            String path = "/api/inbox/items/" + ArkClient.enc(text(item, "id")) + "/";
            if (group == 0) {
                button(
                        body,
                        getString(R.string.inbox_file),
                        () -> {
                            dialog.dismiss();
                            file(item, path + "accept");
                        });
                button(
                        body,
                        getString(R.string.inbox_sort),
                        () -> {
                            dialog.dismiss();
                            guidance(item, path + "triage");
                        });
                boolean seen = item.optBoolean("seen");
                button(
                        body,
                        getString(seen ? R.string.inbox_unseen : R.string.inbox_seen),
                        () -> {
                            dialog.dismiss();
                            call(
                                    () ->
                                            seen
                                                    ? api.post(path + "unseen", new JSONObject())
                                                    : api.post(
                                                            "/api/inbox/seen",
                                                            new JSONObject()
                                                                    .put(
                                                                            "ids",
                                                                            new JSONArray()
                                                                                    .put(
                                                                                            text(
                                                                                                    item,
                                                                                                    "id")))),
                                    ok -> reload());
                        });
                button(
                        body,
                        getString(R.string.inbox_reject),
                        () -> confirm(item, path + "reject", R.string.inbox_reject, dialog));
            } else {
                if (group == 2)
                    button(
                            body,
                            getString(R.string.inbox_reopen),
                            () -> confirm(item, path + "reopen", R.string.inbox_reopen, dialog));
                button(
                        body,
                        getString(R.string.inbox_remove),
                        () -> confirm(item, path + "delete", R.string.inbox_remove, dialog));
            }
        }
        dialog.show();
    }

    private void openFiled(JSONObject item) {
        String projectId = text(item, "filed_project"), uid = text(item, "filed_uid");
        openProjectDestination(projectId, projectName(projectId), NodeActivity.intent(this, uid));
    }

    private String projectName(String id) {
        for (JSONObject p : rows(snapshot.optJSONArray("projects")))
            if (text(p, "id").equals(id)) return text(p, "name");
        return id;
    }

    private void confirm(JSONObject item, String path, int label, AlertDialog parent) {
        new ArkDialogs.Compat(this)
                .setTitle(label)
                .setMessage(text(item, "title"))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        label,
                        (d, w) -> {
                            parent.dismiss();
                            call(() -> api.post(path, new JSONObject()), ok -> reload());
                        })
                .show();
    }

    private void bulk(boolean accept) {
        JSONArray ids = new JSONArray();
        for (JSONObject item : filtered())
            if (accept ? !InboxDraft.target(item).isEmpty() : !item.optBoolean("seen"))
                ids.put(text(item, "id"));
        if (ids.length() == 0) {
            toast(getString(R.string.node_no_results));
            return;
        }
        new ArkDialogs.Compat(this)
                .setTitle(accept ? R.string.in_bulk : R.string.in_mark_seen)
                .setMessage(getString(R.string.rs_selected, ids.length()))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (d, w) ->
                                call(
                                        () ->
                                                api.post(
                                                        accept
                                                                ? "/api/inbox/accept"
                                                                : "/api/inbox/seen",
                                                        new JSONObject().put("ids", ids)),
                                        result -> {
                                            StringBuilder failures = new StringBuilder();
                                            for (JSONObject filed :
                                                    rows(result.optJSONArray("results"))) {
                                                if (!filed.optBoolean("ok"))
                                                    failures.append(text(filed, "id"))
                                                            .append(" · ")
                                                            .append(text(filed, "error"))
                                                            .append("\n");
                                            }
                                            if (failures.length() > 0)
                                                new ArkDialogs.Compat(this)
                                                        .setTitle(R.string.in_bulk)
                                                        .setMessage(failures.toString().trim())
                                                        .setPositiveButton(
                                                                android.R.string.ok, null)
                                                        .show();
                                            reload();
                                        }))
                .show();
    }

    private void preferences() {
        JSONObject prefs = snapshot.optJSONObject("prefs");
        if (prefs == null) return;
        LinearLayout form = Ui.card(this);
        CheckBox auto = new CheckBox(this);
        auto.setText(R.string.in_auto);
        auto.setChecked(prefs.optBoolean("auto_apply"));
        form.addView(auto);
        SeekBar threshold = new SeekBar(this);
        threshold.setMax(12);
        threshold.setProgress((int) Math.round((prefs.optDouble("threshold", .85) * 100 - 40) / 5));
        TextView value = Ui.body(this, "");
        form.addView(value);
        form.addView(threshold);
        Runnable update =
                () ->
                        value.setText(
                                getString(
                                        R.string.in_confidence, 40 + 5 * threshold.getProgress()));
        update.run();
        threshold.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    public void onProgressChanged(SeekBar s, int i, boolean user) {
                        update.run();
                    }

                    public void onStartTrackingTouch(SeekBar s) {}

                    public void onStopTrackingTouch(SeekBar s) {}
                });
        new ArkDialogs.Compat(this)
                .setTitle(R.string.in_prefs)
                .setView(form)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.oe_save,
                        (d, w) ->
                                call(
                                        () ->
                                                api.post(
                                                        "/api/inbox/prefs",
                                                        new JSONObject()
                                                                .put("auto_apply", auto.isChecked())
                                                                .put(
                                                                        "threshold",
                                                                        (40
                                                                                        + 5
                                                                                                * threshold
                                                                                                        .getProgress())
                                                                                / 100.0)),
                                        ok -> reload()))
                .show();
    }

    private void guidance(JSONObject item, String path) {
        EditText note = Ui.multiline(this, getString(R.string.in_guidance));
        note.setFilters(
                new android.text.InputFilter[] {new android.text.InputFilter.LengthFilter(2000)});
        new ArkDialogs.Compat(this)
                .setTitle(R.string.inbox_sort)
                .setView(note)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.inbox_sort,
                        (d, w) -> {
                            String instruction = note.getText().toString().trim();
                            call(
                                    () ->
                                            api.post(
                                                    path,
                                                    instruction.isEmpty()
                                                            ? new JSONObject()
                                                            : new JSONObject()
                                                                    .put("note", instruction)),
                                    ok -> reload());
                        })
                .show();
    }

    private static LinkedHashMap<String, String> options(
            JSONArray list, String key, String label, String first) {
        LinkedHashMap<String, String> choices = new LinkedHashMap<>();
        if (first != null) choices.put("", first);
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject obj = list.optJSONObject(i);
            if (obj == null) choices.put(list.optString(i), list.optString(i));
            else if (!text(obj, key).isEmpty())
                choices.put(text(obj, key), obj.optString(label, text(obj, key)));
        }
        return choices;
    }

    private void choose(
            LinkedHashMap<String, String> options,
            String selected,
            java.util.function.Consumer<String> chosen) {
        List<String> ids = new ArrayList<>(options.keySet());
        new ArkDialogs.Compat(this)
                .setSingleChoiceItems(
                        options.values().toArray(new String[0]),
                        ids.indexOf(selected),
                        (d, i) -> {
                            d.dismiss();
                            chosen.accept(ids.get(i));
                        })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private Spinner picker(
            LinearLayout fields,
            int label,
            LinkedHashMap<String, String> options,
            String selected) {
        fields.addView(Ui.small(this, getString(label)));
        Spinner spinner = new Spinner(this);
        fill(spinner, options, selected);
        fields.addView(spinner);
        return spinner;
    }

    private void fill(Spinner s, LinkedHashMap<String, String> options, String selected) {
        s.setTag(new ArrayList<>(options.keySet()));
        s.setAdapter(
                new ArrayAdapter<>(
                        this,
                        android.R.layout.simple_spinner_dropdown_item,
                        new ArrayList<>(options.values())));
        s.setSelection(Math.max(0, new ArrayList<>(options.keySet()).indexOf(selected)));
    }

    private static String selection(Spinner s) {
        List<?> ids = (List<?>) s.getTag();
        int at = s.getSelectedItemPosition();
        return at < 0 || at >= ids.size() ? "" : String.valueOf(ids.get(at));
    }

    private EditText field(LinearLayout fields, int hint, String value) {
        fields.addView(Ui.small(this, getString(hint)));
        EditText e = Ui.input(this, getString(hint), 1);
        e.setText(value);
        fields.addView(e);
        return e;
    }

    private void newItem() {
        LinearLayout fields = Ui.card(this);
        EditText title = field(fields, R.string.field_title, ""),
                body = Ui.multiline(this, getString(R.string.field_body));
        fields.addView(body);
        EditText url = field(fields, R.string.inbox_source, "");
        saveDialog(
                fields,
                R.string.inbox_add,
                () -> {
                    String name = title.getText().toString().trim();
                    if (name.isEmpty()) {
                        title.setError(getString(R.string.required));
                        return null;
                    }
                    return new JSONObject()
                            .put("title", name)
                            .put("body", body.getText().toString())
                            .put("source_url", url.getText().toString().trim());
                },
                "/api/inbox");
    }

    private void file(JSONObject item, String path) {
        Map<String, String> base = InboxDraft.baseline(item);
        LinearLayout fields = Ui.card(this);
        Spinner prj =
                picker(
                        fields,
                        R.string.in_target_project,
                        options(
                                snapshot.optJSONArray("projects"),
                                "id",
                                "name",
                                getString(R.string.in_choose_project)),
                        base.get("project"));
        EditText title = field(fields, R.string.field_title, base.get("title")),
                parent = field(fields, R.string.inbox_parent, base.get("parent")),
                line = field(fields, R.string.inbox_line, base.get("line"));
        LinkedHashMap<String, String> types = new LinkedHashMap<>();
        for (String t : InboxDraft.TYPES) types.put(t, Labels.of(this, t));
        Spinner type = picker(fields, R.string.in_type, types, base.get("type"));
        LinkedHashMap<String, String> agents =
                options(
                        snapshot.optJSONArray("agents"),
                        "value",
                        "label",
                        getString(R.string.in_none));
        if (!base.get("agent").isEmpty()) agents.putIfAbsent(base.get("agent"), base.get("agent"));
        Spinner agent = picker(fields, R.string.in_agent, agents, base.get("agent"));
        Spinner run = picker(fields, R.string.nav_runs, new LinkedHashMap<>(), "");
        Spinner provider =
                picker(
                        fields,
                        R.string.in_provider,
                        options(
                                snapshot.optJSONArray("providers"),
                                null,
                                null,
                                getString(R.string.in_default)),
                        base.get("provider"));
        prj.setOnItemSelectedListener(
                new AdapterView.OnItemSelectedListener() {
                    public void onNothingSelected(AdapterView<?> p) {}

                    public void onItemSelected(AdapterView<?> p, View v, int i, long n) {
                        String projectId = selection(prj);
                        LinkedHashMap<String, String> choices = new LinkedHashMap<>();
                        choices.put("", getString(R.string.in_none));
                        for (JSONObject entry : rows(snapshot.optJSONArray("sessions")))
                            if (text(entry, "project").equals(projectId))
                                choices.put(
                                        text(entry, "id"),
                                        entry.optString("title", text(entry, "id")));
                        for (JSONObject entry : rows(snapshot.optJSONArray("projects")))
                            if (text(entry, "id").equals(projectId)
                                    && entry.optBoolean("can_launch"))
                                choices.put("new", getString(R.string.in_new_session));
                        if (projectId.equals(base.get("project")) && !base.get("session").isEmpty())
                            choices.putIfAbsent(base.get("session"), base.get("session"));
                        fill(
                                run,
                                choices,
                                projectId.equals(base.get("project")) ? base.get("session") : "");
                    }
                });
        saveDialog(
                fields,
                R.string.inbox_file,
                () -> {
                    Map<String, String> current = new LinkedHashMap<>(base);
                    current.put("project", selection(prj));
                    current.put("title", title.getText().toString());
                    current.put("parent", parent.getText().toString());
                    current.put("line", line.getText().toString());
                    current.put("type", selection(type));
                    current.put("agent", selection(agent));
                    current.put("session", selection(run));
                    if ("new".equals(current.get("session")))
                        current.put("provider", selection(provider));
                    if (current.get("project").isEmpty()) {
                        toast(getString(R.string.in_choose_project));
                        return null;
                    }
                    if (current.get("title").trim().isEmpty()) {
                        title.setError(getString(R.string.required));
                        return null;
                    }
                    return InboxDraft.changes(base, current);
                },
                path);
    }

    private interface Payload {
        JSONObject make() throws JSONException;
    }

    private void saveDialog(LinearLayout fields, int label, Payload payload, String path) {
        ScrollView scroller = new ScrollView(this);
        scroller.addView(fields);
        AlertDialog dialog =
                new ArkDialogs.Compat(this)
                        .setTitle(label)
                        .setView(scroller)
                        .setPositiveButton(label, null)
                        .setNegativeButton(R.string.cancel, null)
                        .show();
        dialog.getButton(-1)
                .setOnClickListener(
                        v -> {
                            JSONObject body;
                            try {
                                body = payload.make();
                            } catch (JSONException e) {
                                toast(e.getMessage());
                                return;
                            }
                            if (body == null) return;
                            dialog.getButton(-1).setEnabled(false);
                            Async.run(
                                    this,
                                    () -> api.post(path, body),
                                    result -> {
                                        dialog.dismiss();
                                        reload();
                                    },
                                    e -> {
                                        dialog.getButton(-1).setEnabled(true);
                                        toastError(e);
                                    });
                        });
    }
}
