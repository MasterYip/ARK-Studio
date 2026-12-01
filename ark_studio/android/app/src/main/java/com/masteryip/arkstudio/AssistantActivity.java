package com.masteryip.arkstudio;

import android.os.Bundle;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

/** The current account's assistant thread in the selected project. */
public final class AssistantActivity extends BaseActivity {
    private EditText message;
    private Button send;
    private int request;
    private boolean sending;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        buildWorkspaceFrame(getString(R.string.web_assistant), MobileWorkspaceBar.Workspace.ASSISTANT);
        if (session.isReadOnly()) {
            root.addView(Ui.small(this, getString(R.string.read_only_hint)));
        } else {
            LinearLayout composer = Ui.row(this);
            int pad = Ui.dp(this, 8);
            composer.setPadding(pad, pad, pad, pad);
            message = Ui.multiline(this, getString(R.string.assistant_prompt));
            message.setMinLines(1);
            message.setMaxLines(4);
            if (state != null) message.setText(state.getString("draft", ""));
            composer.addView(message, Ui.lp(0, Ui.WRAP, 1));
            send = Ui.button(this, getString(R.string.send), true, false);
            send.setOnClickListener(v -> submit());
            composer.addView(send);
            root.addView(composer);
        }
        showLoading();
        reload();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (message != null) out.putString("draft", message.getText().toString());
    }

    @Override
    protected void reload() {
        int ticket = ++request;
        Async.run(this, () -> api.get("/api/chat?limit=100"), data -> {
            if (ticket != request) return;
            doneRefreshing();
            content.removeAllViews();
            JSONArray messages = data.optJSONArray("messages");
            if (messages == null || messages.length() == 0)
                content.addView(Ui.small(this, getString(R.string.assistant_empty)));
            for (int i = 0; messages != null && i < messages.length(); i++) {
                JSONObject item = messages.optJSONObject(i);
                if (item == null) continue;
                LinearLayout card = Ui.card(this);
                boolean assistant = "assistant".equals(item.optString("role"));
                card.addView(Ui.small(this, getString(assistant ? R.string.web_assistant : R.string.assistant_you)));
                String body = item.optString("content");
                card.addView(assistant ? MarkdownView.render(this, body, href -> Links.open(this, href))
                        : Ui.body(this, body));
                content.addView(card);
            }
            scroll.post(() -> scroll.fullScroll(View.FOCUS_DOWN));
        }, error -> {
            if (ticket == request) showError(error);
        });
    }

    private void submit() {
        String draft = message.getText().toString();
        if (sending || draft.trim().isEmpty()) return;
        sending = true;
        send.setEnabled(false);
        Async.run(this, () -> com.masteryip.arkstudio.platform.Accounts.client(session)
                .withTimeouts(8000, 180000).post("/api/chat", new JSONObject().put("message", draft.trim())), data -> {
            sending = false;
            send.setEnabled(true);
            if (draft.contentEquals(message.getText())) message.setText("");
            reload();
        }, error -> {
            sending = false;
            send.setEnabled(true);
            toastError(error);
            reload();
        });
    }
}
