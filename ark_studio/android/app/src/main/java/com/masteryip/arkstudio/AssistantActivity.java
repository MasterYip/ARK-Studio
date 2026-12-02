package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import androidx.lifecycle.ViewModelProvider;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;

/** The current account's Assistant conversation in the selected project. */
public final class AssistantActivity extends BaseActivity {
    private static final int[] PROMPTS = {R.string.assistant_suggest_1, R.string.assistant_suggest_2, R.string.assistant_suggest_3};
    private AssistantThread thread;
    private EditText message;
    private Button send, clear;
    private TextView phase, liveAnswer;
    private LinearLayout liveDetails;
    private int painted = -1;
    private boolean follow = true, showThoughts, showTools;

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        buildWorkspaceFrame(getString(R.string.web_assistant), MobileWorkspaceBar.Workspace.ASSISTANT);
        thread = new ViewModelProvider(this).get(AssistantThread.class);
        LinearLayout head = Ui.row(this);
        head.setPadding(Ui.dp(this,8), 0, Ui.dp(this,8), 0);
        button(head, R.string.assistant_status, this::status);
        TextView title = Ui.small(this, getString(R.string.assistant_project_agent));
        title.setGravity(Gravity.CENTER);
        head.addView(title, Ui.lp(0, Ui.WRAP, 1));
        if (!session.isReadOnly()) clear = button(head, R.string.assistant_clear, this::clear);
        root.addView(head, root.indexOfChild(stage));
        if (session.isReadOnly()) {
            root.addView(Ui.small(this, getString(R.string.read_only_hint)));
        } else {
            LinearLayout composer = Ui.row(this);
            int pad = Ui.dp(this,8);
            composer.setPadding(pad, pad, pad, pad);
            message = Ui.multiline(this, getString(R.string.assistant_prompt));
            message.setMinLines(1);
            message.setMaxLines(4);
            if (state != null) message.setText(state.getString("draft", ""));
            composer.addView(message, Ui.lp(0, Ui.WRAP, 1));
            send = Ui.button(this, getString(R.string.send), true, false);
            send.setOnClickListener(v -> submit(message.getText().toString()));
            composer.addView(send);
            root.addView(composer);
        }
        scroll.setOnScrollChangeListener((View v, int x, int y, int ox, int oy) -> {
            if (y < oy) follow = false;
            if (!scroll.canScrollVertically(1)) follow = true;
        });
        thread.changed = this::paint;
        if (!thread.loaded && !thread.busy && thread.failure == null) reload();
        else paint();
    }

    @Override protected void onDestroy() {
        if (thread != null) thread.changed = null;
        super.onDestroy();
    }

    @Override protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (message != null) out.putString("draft", message.getText().toString());
    }

    @Override protected void reload() {
        if (thread != null && !thread.busy) thread.load(api);
        else doneRefreshing();
    }

    private Button button(LinearLayout row, int label, Runnable action) {
        Button button = Ui.button(this, getString(label), false, false);
        button.setOnClickListener(v -> action.run());
        row.addView(button);
        return button;
    }

    private void submit(String text) {
        if (message == null || thread.busy || text.trim().isEmpty()) return;
        message.setText("");
        showThoughts = false;
        showTools = false;
        follow = true;
        thread.send(Accounts.client(session), text);
    }

    private void clear() {
        if (thread.busy || session.isReadOnly()) return;
        new ArkDialogs.Compat(this).setTitle(R.string.assistant_clear_history)
                .setMessage(R.string.assistant_clear_confirm).setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.assistant_clear_history, (d,w) -> thread.clear(api)).show();
    }

    private void status() {
        WorkspaceSheet sheet = new WorkspaceSheet(this, R.string.assistant_status);
        ScrollView pane = new ScrollView(this);
        LinearLayout body = Ui.column(this);
        pane.addView(body);
        sheet.body.addView(pane, Ui.lp(Ui.MATCH, Ui.WRAP));
        JSONObject harness = thread.harness;
        if (harness != null) {
            body.addView(Ui.heading(this, harness.optString("label", getString(R.string.assistant_local_harness))));
            body.addView(Ui.small(this, getString(harness.optBoolean("available", true) ? R.string.assistant_ready : R.string.assistant_offline)));
            body.addView(Ui.body(this, harness.optString("note", getString(R.string.assistant_local_note))));
            if (!harness.optString("command").isEmpty()) body.addView(Ui.body(this,harness.optString("command")));
        }
        body.addView(Ui.small(this,getString(R.string.assistant_scope)));
        if (thread.config != null && thread.config.optBoolean("personal_config_required"))
            body.addView(Ui.body(this,getString(R.string.assistant_personal_config_required_hint)));
        button(body, R.string.assistant_settings, () -> {
            sheet.dismiss();
            startActivity(WorkspaceSettingsActivity.intent(this, "#/settings/assistant"));
        });
        if (!session.isReadOnly() && thread.messages.length() != 0)
            button(body,R.string.assistant_clear_history,() -> { sheet.dismiss(); clear(); }).setEnabled(!thread.busy);
        body.addView(Ui.heading(this,getString(R.string.assistant_tools)));
        for (int id : new int[]{R.string.assistant_tool_create,R.string.assistant_tool_link,R.string.assistant_tool_update,
                R.string.assistant_tool_search,R.string.assistant_tool_other_projects,R.string.assistant_tool_dispatch})
            body.addView(Ui.body(this,getString(id)));
        if (message != null && thread.messages.length() > 0) {
            body.addView(Ui.heading(this,getString(R.string.assistant_try)));
            for (int id : PROMPTS) button(body,id,() -> {
                sheet.dismiss();
                message.setText(id);
                message.setSelection(message.length());
                message.requestFocus();
            });
        }
        sheet.show();
    }

    private void paint() {
        if (send != null) send.setEnabled(!thread.busy);
        if (clear != null) clear.setEnabled(!thread.busy && (thread.messages.length() > 0 || !thread.question.isEmpty()));
        if (painted != thread.revision) {
            painted = thread.revision;
            if (!thread.busy) doneRefreshing();
            content.removeAllViews();
            if (!thread.loaded && thread.busy && !thread.sending) { showLoading(); return; }
            if (thread.failure != null && thread.question.isEmpty()) {
                content.addView(stateView(this,thread.failure,this::reload));
            }
            if (thread.loaded && thread.messages.length() == 0 && thread.question.isEmpty()) {
                content.addView(Ui.heading(this,getString(R.string.assistant_empty_title)));
                content.addView(Ui.body(this,getString(R.string.assistant_empty_hint)));
                if (message != null) for (int id : PROMPTS) button(content,id,() -> submit(getString(id)));
            }
            for (int i = 0; i < thread.messages.length(); i++) {
                JSONObject item = thread.messages.optJSONObject(i);
                if (item != null) message(item);
            }
            if (!thread.question.isEmpty()) {
                LinearLayout user = card(false, getString(R.string.assistant_you), "");
                user.addView(Ui.body(this,thread.question));
                LinearLayout live = card(true, getString(R.string.web_assistant), "");
                phase = Ui.small(this,"");
                live.addView(phase);
                liveDetails = Ui.column(this);
                live.addView(liveDetails);
                liveAnswer = Ui.body(this,"");
                liveAnswer.setTextIsSelectable(true);
                live.addView(liveAnswer);
            }
        }
        if (!thread.question.isEmpty() && phase != null) {
            phase.setText(thread.failure != null ? thread.failure.getMessage() : thread.phase.isEmpty()
                    ? getString(thread.answer.length()==0 ? R.string.assistant_thinking : R.string.assistant_writing) : thread.phase);
            liveAnswer.setText(thread.answer);
            liveDetails.removeAllViews();
            if (thread.reasoning.length() > 0) {
                button(liveDetails,R.string.assistant_reasoning,() -> {showThoughts = !showThoughts; paint();});
                if (showThoughts) liveDetails.addView(Ui.body(this,thread.reasoning));
            }
            if (!thread.steps.isEmpty()) {
                Button b=Ui.button(this,getString(R.string.assistant_tool_steps,thread.steps.size()),false,false);
                b.setOnClickListener(v -> {showTools=!showTools; paint();});
                liveDetails.addView(b);
                if (showTools) for (JSONObject step : thread.steps.values()) tool(liveDetails,step);
            }
        }
        if (follow) scroll.post(() -> { if (follow) scroll.fullScroll(View.FOCUS_DOWN); });
    }

    private LinearLayout card(boolean assistant, String author, String when) {
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.TOP);
        TextView avatar = Ui.label(this, assistant ? "✧" : getString(R.string.assistant_you).substring(0, 1),
                assistant ? 17 : 11, assistant ? Ui.accent(this) : android.graphics.Color.WHITE, true);
        avatar.setGravity(Gravity.CENTER);
        avatar.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        avatar.setBackground(Ui.rounded(assistant ? Ui.cardColor(this) : Ui.accent(this),
                assistant ? Ui.border(this) : 0, this, 16));
        LinearLayout bubble = Ui.column(this);
        int pad = Ui.dp(this, 10);
        bubble.setPadding(pad, pad, pad, pad);
        bubble.setBackground(Ui.rounded(assistant ? Ui.cardColor(this) : Ui.accentSoft(this),
                Ui.border(this), this, 10));
        LinearLayout meta = Ui.row(this);
        meta.addView(Ui.label(this, author, 12, Ui.text(this), true), Ui.lp(0, Ui.WRAP, 1));
        meta.addView(Ui.small(this, when));
        bubble.addView(meta);
        LinearLayout.LayoutParams badge = Ui.margins(this, Ui.dp(this, 26), Ui.dp(this, 26),
                assistant ? 0 : 7, 0, assistant ? 7 : 0, 0);
        if (assistant) row.addView(avatar, badge);
        row.addView(bubble, Ui.lp(0, Ui.WRAP, 1));
        if (!assistant) row.addView(avatar, badge);
        content.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 7));
        return bubble;
    }

    private void message(JSONObject item) {
        boolean assistant = "assistant".equals(item.optString("role"));
        JSONObject meta = item.optJSONObject("meta");
        String who = getString(assistant ? R.string.web_assistant : R.string.assistant_you);
        LinearLayout card = card(assistant, assistant && meta != null ? meta.optString("harness", who) : who,
                Fmt.ago(this, item.optString("at")));
        String body = item.optString("content");
        if (assistant) {
            card.addView(Ui.small(this,getString(meta != null && !meta.optString("error").isEmpty()
                    ? R.string.assistant_interrupted : R.string.assistant_finished)));
            if (meta != null && !meta.optString("reasoning").isEmpty()) {
                TextView thoughts=Ui.body(this,meta.optString("reasoning"));
                toggle(card,getString(R.string.assistant_reasoning),thoughts);
            }
            JSONArray tools=item.optJSONArray("tools");
            if (tools != null && tools.length()>0) {
                LinearLayout list=Ui.column(this);
                for (int i=0;i<tools.length();i++) if (tools.optJSONObject(i)!=null) tool(list,tools.optJSONObject(i));
                toggle(card,getString(R.string.assistant_tool_steps,tools.length()),list);
            }
        }
        card.addView(MarkdownView.render(this,body,href -> Links.open(this,href)));
        if (assistant && meta != null && !meta.optString("error").isEmpty())
            card.addView(Ui.body(this,meta.optString("error")));
        if (assistant && !body.isEmpty()) button(card,R.string.sw_copy,() ->
                ((ClipboardManager)getSystemService(CLIPBOARD_SERVICE)).setPrimaryClip(ClipData.newPlainText("",body)));
    }

    private void toggle(LinearLayout parent,String label,View details) {
        Button b=Ui.button(this,label,false,false);
        details.setVisibility(View.GONE);
        b.setOnClickListener(v -> details.setVisibility(details.getVisibility()==View.VISIBLE ? View.GONE : View.VISIBLE));
        parent.addView(b);
        parent.addView(details);
    }

    private void tool(LinearLayout parent,JSONObject event) {
        JSONObject args=event.optJSONObject("args"), result=event.optJSONObject("result");
        String target = args == null ? "" : args.optString("ref",args.optString("query",args.optString("title")));
        String state = "running".equals(event.optString("state")) ? "…" : event.optBoolean("ok",true) ? "✓" : "×";
        parent.addView(Ui.body(this,state+"  "+event.optString("name")+"  "+target));
        if (result==null || result.optString("uid").isEmpty()) return;
        String uid=result.optString("uid");
        JSONObject project=result.optJSONObject("project");
        String id=project==null ? session.projectId : project.optString("id",session.projectId);
        String name=project==null ? session.projectName : project.optString("name",id);
        Button ref=Ui.button(this,session.projectId.equals(id)?uid:name+" · "+uid,false,false);
        ref.setOnClickListener(v -> openProjectDestination(id,name,NodeActivity.intent(this,uid)));
        parent.addView(ref);
    }
}
