/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputFilter;
import android.view.View;
import android.app.AlertDialog;
import android.text.Editable;
import android.text.TextWatcher;
import android.widget.ArrayAdapter;
import android.widget.ListView;
import android.widget.HorizontalScrollView;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.AdaptiveLayout;
import com.masteryip.arkstudio.ui.AdaptiveWidth;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;

/** A project-scoped conversation with an external agent, including its replies, comments and questions. */
public final class AgentConversationActivity extends BaseActivity {
    private String target, title, version = "";
    private EditText draft;
    private Button send;
    private ProjectMessageImages images;
    private RecentImagePreviewHelper recentImages;
    private LinearLayout chips;
    private final LinkedHashSet<String> refs = new LinkedHashSet<>();
    private final List<JSONObject> earlier = new ArrayList<>();
    private List<JSONObject> latest = new ArrayList<>();
    private final Handler timer = new Handler(Looper.getMainLooper());
    private final Runnable tick = Links.reloadRun(this);
    private boolean loading, visible, more, loaded, pendingOlder;
    private int before;

    static String label(BaseActivity a, JSONObject row) {
        String target = row.optString("target");
        if ("mine".equals(target)) return a.getString(R.string.ext_mine);
        if (target.startsWith("host:")) return row.optString("host_name", target.substring(5));
        int colon = target.indexOf(':');
        return (colon < 0 ? target : target.substring(colon + 1)).replaceFirst("^agent:", "");
    }

    static boolean matches(JSONObject row, String label, String query, int filter) {
        JSONObject last = row.optJSONObject("last");
        boolean active = row.optInt("unread") > 0 || last != null && "person".equals(last.optString("from"))
                && !"answered".equals(last.optString("status"));
        if (filter == 3 || filter == 1 && !active || filter == 2 && active) return false;
        String terms = label + " " + row.optString("target") + " " + row.optString("agents") + " "
                + (last == null ? "" : last.optString("body"));
        return terms.toLowerCase(Locale.ROOT).contains(query);
    }

    static void open(BaseActivity a, JSONObject row) {
        a.startActivity(new Intent(a, AgentConversationActivity.class)
                .putExtra("target", row.optString("target")).putExtra("label", label(a, row))
                .putExtra("unit",SessionJobs.text(row,"uid")));
    }

    static View addRow(BaseActivity a, LinearLayout parent, JSONObject conversation) {
        LinearLayout row = Ui.card(a);
        int unread = conversation.optInt("unread");
        LinearLayout head = Ui.row(a);
        if (unread > 0) head.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        head.addView(Ui.oneLine(Ui.label(a, label(a, conversation), 15, Ui.text(a), true)),
                Ui.lp(0, Ui.WRAP, 1));
        if (unread > 0) {
            android.widget.TextView pill = Ui.badgePill(a);
            Ui.styleBadgePill(pill, com.masteryip.arkstudio.model.UnreadBadges.cap(unread),
                    Ui.unreadBadge(a), android.graphics.Color.WHITE);
            head.addView(pill, Ui.margins(a, Ui.WRAP, Ui.dp(a, 15), 6, 0, 0, 0));
        }
        row.addView(head);
        JSONObject last = conversation.optJSONObject("last");
        if (last != null) row.addView(Ui.oneLine(Ui.small(a, last.optString("body"))));
        String seen = conversation.optString("last_seen");
        String status = conversation.optBoolean("online") ? a.getString(R.string.pulse_dev_online)
                : seen.isEmpty() ? "" : Fmt.ago(a, seen);
        if (unread > 0) status = (status.isEmpty() ? "" : status + " · ")
                + a.getString(R.string.ext_unread, unread);
        if (!status.isEmpty()) row.addView(Ui.small(a,status));
        Ui.clickable(row, v -> open(a, conversation));
        ActionSheet.bindLongPress(row, () -> {
            String targetId = conversation.optString("target", "");
            String convLabel = label(a, conversation);
            String linkedUid = SessionJobs.text(conversation, "uid");
            ActionSheet.Builder sheet = ActionSheet.with(a)
                    .pill(a.getString(R.string.ext_agents), Ui.accent(a), Ui.accentSoft(a), false)
                    .title(convLabel);
            if (!targetId.isEmpty()) sheet.subtitle(targetId);
            sheet.add(ActionSheet.Item.of("open", a.getString(R.string.cm_open_conversation),
                    R.drawable.ic_web_message, 1, () -> open(a, conversation)));
            if (!linkedUid.isEmpty()) {
                sheet.add(ActionSheet.Item.of("open_unit", a.getString(R.string.ni_details),
                        R.drawable.ic_web_overview, 1,
                        Async.start(a, NodeActivity.intent(a, linkedUid))));
            }
            if (!targetId.isEmpty()) {
                sheet.add(ActionSheet.Item.of("copy_target", a.getString(R.string.cm_copy_agent_target),
                        R.drawable.ic_web_copy, 2,
                        ActionSheet.copyAction(a, "Agent Target", targetId, a.getString(R.string.media_copied_ref, targetId))));
            }
            sheet.show();
        });
        parent.addView(row);
        return row;
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        String convProjectId = getIntent().getStringExtra("project_id");
        if (convProjectId != null && !convProjectId.trim().isEmpty()
                && !convProjectId.trim().equals(session.projectId)) {
            api = api.forProject(convProjectId.trim());
        }
        target = getIntent().getStringExtra("target");
        if (target == null || target.isEmpty()) { finish(); return; }
        title = getIntent().getStringExtra("label");
        RunsPage.buildFrame(this);
        AdaptiveLayout.centerScrollContent(scroll, AdaptiveWidth.Column.READING);
        refresher.setOnRefreshListener(() -> { if (more) fetch(true); else refreshNow(); });
        LinearLayout header=Ui.row(this);
        header.setGravity(android.view.Gravity.CENTER_VERTICAL);
        Button switcher=Ui.button(this,"☰",false,false);
        switcher.setContentDescription(getString(R.string.session_switch));
        switcher.setOnClickListener(v -> new SessionDialogs(this).sessions(null));
        header.addView(switcher,Ui.lp(Ui.dp(this,48),Ui.dp(this,44)));
        header.addView(Ui.oneLine(Ui.label(this,title,16,Ui.text(this),true)),Ui.lp(0,Ui.WRAP,1));
        ActionSheet.bindLongPress(header, () -> ActionSheet.with(this)
                .pill(getString(R.string.ext_agents), Ui.accent(this), Ui.accentSoft(this), false)
                .title(title == null ? target : title)
                .subtitle(target)
                .add(ActionSheet.Item.of("switch", getString(R.string.session_switch),
                        R.drawable.ic_web_list, 1, () -> new SessionDialogs(this).sessions(null)))
                .add(ActionSheet.Item.of("copy_target", getString(R.string.cm_copy_agent_target),
                        R.drawable.ic_web_copy, 2,
                        ActionSheet.copyAction(this, "Agent Target", target, getString(R.string.media_copied_ref, target))))
                .show());
        root.addView(header,root.indexOfChild(stage));

        if (!session.isReadOnly()) {
            LinearLayout composer = Ui.column(this);
            composer.setPadding(Ui.dp(this,12),0,Ui.dp(this,12),Ui.dp(this,8));
            HorizontalScrollView references = new HorizontalScrollView(this);
            chips = Ui.row(this);
            references.addView(chips);
            composer.addView(references);
            draft = Ui.multiline(new androidx.appcompat.widget.AppCompatEditText(this), getString(R.string.ext_message));
            images=new ProjectMessageImages(this,draft);
            recentImages = new RecentImagePreviewHelper(this, uri -> images.receive(uri, null), null);
            composer.addView(recentImages.buildHeaderSlot(4), Ui.lp(Ui.MATCH, Ui.WRAP));
            draft.setMaxLines(4);
            draft.setFilters(new InputFilter[]{new InputFilter.LengthFilter(4000)});
            composer.addView(draft);
            LinearLayout actions = Ui.row(this);
            Button attach = Ui.button(this,getString(R.string.session_attach_unit),false,false);
            attach.setOnClickListener(v -> pick());
            actions.addView(attach, Ui.lp(0,Ui.WRAP,1));
            android.widget.ImageView image = new android.widget.ImageView(this);
            image.setImageDrawable(new SessionIcons(this,SessionIcons.Shape.IMAGE,Ui.muted(this),17));
            image.setColorFilter(Ui.muted(this));image.setPadding(Ui.dp(this,10),Ui.dp(this,10),Ui.dp(this,10),Ui.dp(this,10));
            image.setContentDescription(getString(R.string.session_image));
            Ui.clickable(image,v -> images.pick());
            actions.addView(image,Ui.lp(Ui.dp(this,44),Ui.dp(this,44)));
            send = Ui.button(this,getString(R.string.send),true,false);
            send.setOnClickListener(v -> send());
            actions.addView(send);
            composer.addView(actions);
            root.addView(AdaptiveLayout.centered(composer, AdaptiveWidth.Column.READING));
            if (state != null) {
                draft.setText(state.getString("draft",""));
                ArrayList<String> saved = state.getStringArrayList("refs");
                if (saved != null) refs.addAll(saved);
            } else {
                String unit=getIntent().getStringExtra("unit");
                if(unit!=null && !unit.isEmpty())refs.add(unit);
            }
            renderRefs();
        }
        showLoading();
    }

    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);
        if(images!=null && request==ProjectMessageImages.PICK && result==RESULT_OK && data!=null && data.getData()!=null)
            images.receive(data.getData(),null);
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (draft != null) state.putString("draft",ProjectMessageImages.withoutPending(draft.getText().toString()));
        state.putStringArrayList("refs",new ArrayList<>(refs));
    }

    @Override protected void onResume() { super.onResume(); visible = true; if (recentImages != null) recentImages.attach(); if (target != null) reload(); }
    @Override public void onWindowFocusChanged(boolean hasFocus) { super.onWindowFocusChanged(hasFocus); if (hasFocus && recentImages != null) recentImages.onWindowFocusGained(); }
    @Override protected void onPause() { visible = false; if (recentImages != null) recentImages.detach(); timer.removeCallbacks(tick); super.onPause(); }
    @Override protected void onDestroy() { if (recentImages != null) recentImages.detach(); super.onDestroy(); }

    @Override protected void reload() { fetch(false); }
    private void fetch(boolean old) {
        if (target == null) return;
        if (loading) {
            if (old) pendingOlder = true;
            return;
        }
        loading = true;
        if (old) pendingOlder = false;
        timer.removeCallbacks(tick);
        String url = "/api/agent-conversations/thread?target=" + ArkClient.enc(target) +
                (old ? "&before=" + before : "&seen=1" + (version.isEmpty() ? "" : "&known="+ArkClient.enc(version)));
        Async.run(this, old ? Async.getFresh(api, url) : Async.get(api, url), data -> {
            loading = false;
            doneRefreshing();
            if (!data.optBoolean("unchanged")) {
                List<JSONObject> items = SessionThread.objects(data.optJSONArray("items"));
                if (old) earlier.addAll(0, items);
                else {
                    if (!earlier.isEmpty() && !items.isEmpty()) {
                        String first = items.get(0).optString("key");
                        for (JSONObject previous : latest) {
                            if (first.equals(previous.optString("key"))) break;
                            earlier.add(previous);
                        }
                    }
                    latest = items;
                    version = data.optString("version");
                }
                if (old || earlier.isEmpty()) {
                    before = data.optInt("before");
                    more = data.optBoolean("more");
                }
                render(old);
                loaded = true;
            }
            if (pendingOlder && more) { pendingOlder = false; fetch(true); return; }
            schedule();
        }, error -> {
            loading = false;
            doneRefreshing();
            if (!loaded || error.isSignedOut()) showError(error);
            else if (old) toastError(error);
            if (pendingOlder && more) { pendingOlder = false; fetch(true); return; }
            schedule();
        });
    }
    private void schedule() { if (visible) timer.postDelayed(tick,5000); }

    private void render(boolean prepending) {
        boolean atEnd = !loaded || !scroll.canScrollVertically(1);
        int height = content.getHeight(), pos = scroll.getScrollY();
        content.removeAllViews();
        if (more) {
            Button previous = Ui.button(this,getString(R.string.ext_earlier),false,false);
            previous.setOnClickListener(v -> fetch(true));
            content.addView(previous);
        }
        LinkedHashMap<String,JSONObject> rows = new LinkedHashMap<>();
        for (JSONObject item : earlier) rows.put(item.optString("key"),item);
        for (JSONObject item : latest) rows.put(item.optString("key"),item);
        if (rows.isEmpty()) content.addView(Ui.small(this,getString(R.string.session_empty)));
        for (JSONObject item : rows.values()) renderItem(item);
        if (prepending) scroll.post(() -> scroll.scrollTo(0, pos + content.getHeight() - height));
        else if (atEnd) scroll.post(() -> scroll.fullScroll(View.FOCUS_DOWN));
    }

    private void renderItem(JSONObject item) {
        String kind = item.optString("kind");
        boolean person = "message".equals(kind);
        if (!person && !"reply".equals(kind) && !"comment".equals(kind) && !"ask".equals(kind)) return;
        LinearLayout line = Ui.card(this);
        String who = person ? session.user : SessionJobs.text(item,"author_label","by");
        if (who.isEmpty()) who = title;
        String stamp = Fmt.ago(this,item.optString("at"));
        line.addView(Ui.label(this, who + (stamp.isEmpty() ? "" : " · "+stamp), 12, Ui.muted(this), true));
        JSONObject unit = item.optJSONObject("unit");
        String message = "ask".equals(kind) && unit != null ? unit.optString("title") : item.optString("body");
        ProjectMessageImages.render(this,line,message);
        LinkedHashSet<String> linked = new LinkedHashSet<>();
        if (unit != null && !unit.optString("uid").isEmpty()) linked.add(unit.optString("uid"));
        JSONArray ids = item.optJSONArray("refs");
        for (int i=0; ids != null && i<ids.length(); i++) linked.add(ids.optString(i));
        for (String uid : linked) {
            Button b = Ui.button(this,uid,false,false);
            b.setOnClickListener(Async.startClick(this, NodeActivity.intent(this,uid)));
            try {
                NodeMenu.attach(this, b, new JSONObject().put("uid", uid));
            } catch (org.json.JSONException ignored) {}
            line.addView(b);
        }
        if (person) {
            String status = item.optString("status");
            int label = "answered".equals(status) ? R.string.ext_replied
                    : "read".equals(status) || !SessionJobs.text(item,"seen_at").isEmpty() ? R.string.ext_seen
                    : "delivered".equals(status) ? R.string.label_delivered : R.string.ext_sent;
            line.addView(Ui.small(this,getString(label)));
        }
        content.addView(line);
    }

    private void pick() {
        if(refs.size() >= 10){ toast(getString(R.string.ext_max_refs)); return; }
        LinearLayout form = Ui.column(this);
        form.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
        EditText search = Ui.input(this, getString(R.string.session_search), android.text.InputType.TYPE_CLASS_TEXT);
        search.setSingleLine(true);
        search.setTextSize(13f);
        search.setPadding(Ui.dp(this, 10), Ui.dp(this, 7), Ui.dp(this, 10), Ui.dp(this, 7));
        form.addView(search, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        ListView list = new ListView(this);
        Ui.styleCompactListView(this, list);
        int maxH = Math.round(getResources().getDisplayMetrics().heightPixels * 0.48f);
        form.addView(list, Ui.lp(Ui.MATCH, maxH));
        ArrayAdapter<JSONObject> adapter = new ArrayAdapter<JSONObject>(this, 0) {
            @Override
            public android.view.View getView(int position, android.view.View convertView, android.view.ViewGroup parent) {
                JSONObject u = getItem(position);
                if (u == null) return new android.view.View(AgentConversationActivity.this);
                String uid = u.optString("uid", "");
                String title = u.optString("title", "");
                String type = u.optString("type", "");
                String status = u.optString("status", "");
                return Ui.compactPickerRow(
                        AgentConversationActivity.this,
                        title.isEmpty() ? uid : title,
                        uid,
                        status.isEmpty() ? null : Labels.of(AgentConversationActivity.this, status),
                        Ui.typeColor(AgentConversationActivity.this, type),
                        Ui.statusColor(AgentConversationActivity.this, status),
                        Ui.statusSoft(AgentConversationActivity.this, status),
                        false,
                        false,
                        true);
            }
        };
        list.setAdapter(adapter);
        WorkspaceSheet dialog = new WorkspaceSheet(this, R.string.session_attach_unit);
        dialog.body.addView(form);
        list.setOnItemClickListener((parent, view, position, id) -> {
            JSONObject selected = adapter.getItem(position);
            if (selected != null) {
                String uid = selected.optString("uid", "");
                if (!uid.isEmpty()) {
                    refs.add(uid);
                    renderRefs();
                }
            }
            dialog.dismiss();
        });
        class Search implements TextWatcher {
            int version;
            Runnable pending;
            void load(String query) {
                int ticket = ++version;
                if (pending != null) search.removeCallbacks(pending);
                pending = () -> Async.run(AgentConversationActivity.this,
                        Async.get(api, "/api/units?q="+ArkClient.enc(query)+"&limit=30&facets=0&slim=1"), data -> {
                            if (ticket != version || !dialog.isShowing()) return;
                            adapter.clear();
                            for (JSONObject unit : SessionThread.objects(data.optJSONArray("items"))) {
                                String uid=unit.optString("uid");
                                if (uid.isEmpty() || refs.contains(uid) || unit.optBoolean("archived")) continue;
                                adapter.add(unit);
                            }
                        }, error -> { if (ticket == version && dialog.isShowing()) toastError(error); });
                search.postDelayed(pending,160);
            }
            public void beforeTextChanged(CharSequence value,int start,int count,int after) {}
            public void onTextChanged(CharSequence value,int start,int before,int count) { load(value.toString().trim()); }
            public void afterTextChanged(Editable value) {}
        }
        Search watcher=new Search();
        search.addTextChangedListener(watcher);dialog.show();watcher.load("");
    }
    private void renderRefs() {
        chips.removeAllViews();
        for (String uid : refs) {
            Button b=Ui.button(this,uid+" ×",false,false);
            b.setOnClickListener(v -> {refs.remove(uid);renderRefs();});chips.addView(b);
        }
    }
    private void send() {
        String text=draft.getText().toString().trim();
        if (images!=null && images.pending(text)) {toast(getString(R.string.ext_uploading));return;}
        if (text.isEmpty()) {draft.setError(getString(R.string.ext_message));return;}
        if (recentImages != null) recentImages.onMessageSent();
        ArrayList<String> attached=new ArrayList<>(refs);
        send.setEnabled(false);
        Async.run(this, () -> {
            JSONObject body=new JSONObject().put("target",target).put("body",text);
            if(!attached.isEmpty()) body.put("unit",attached.get(0)).put("refs",new JSONArray(attached));
            return api.post("/api/agent-messages",body);
        }, ok -> {
            if(draft.getText().toString().trim().equals(text)) draft.setText("");
            refs.removeAll(attached);renderRefs();send.setEnabled(true);reload();
        }, Async.enableOnFail(send, this));
    }
}
