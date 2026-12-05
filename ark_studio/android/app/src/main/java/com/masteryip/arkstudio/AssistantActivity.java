package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.ARROW_UP;
import static com.masteryip.arkstudio.SessionIcons.Shape.COPY;
import static com.masteryip.arkstudio.SessionIcons.Shape.EDIT;
import static com.masteryip.arkstudio.SessionIcons.Shape.MORE;
import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.TERMINAL;

import android.animation.Animator;
import android.animation.AnimatorSet;
import android.animation.ObjectAnimator;
import android.animation.ValueAnimator;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;
import androidx.lifecycle.ViewModelProvider;

import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * The current account's Assistant conversation in the selected project, aligned with
 * {@link RunActivity}'s single topBar, rounded message cards, and pill composer.
 */
public final class AssistantActivity extends BaseActivity {
    private static final int[] PROMPTS = {
            R.string.assistant_suggest_1,
            R.string.assistant_suggest_2,
            R.string.assistant_suggest_3
    };

    private AssistantThread thread;
    private EditText message;
    private ImageView sendBtn;
    private TextView statusDot;
    private TextView scopeChip;
    private TextView phase;
    private TextView liveAnswer;
    private LinearLayout liveDetails;
    private final List<Animator> liveAnimators = new ArrayList<>();
    private ObjectAnimator headerDotAnimator;
    private int painted = -1;
    private boolean follow = true;
    private boolean showThoughts;
    private boolean showTools;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        buildWorkspaceFrame(getString(R.string.web_assistant), MobileWorkspaceBar.Workspace.ASSISTANT);
        thread = new ViewModelProvider(this).get(AssistantThread.class);

        buildAssistantHeader();
        content.setPadding(dp(10), dp(6), dp(10), dp(12));
        root.setBackgroundColor(Ui.bg(this));

        if (session.isReadOnly()) {
            TextView ro = Ui.small(this, getString(R.string.read_only_hint));
            ro.setGravity(Gravity.CENTER);
            ro.setPadding(dp(12), dp(8), dp(12), dp(10));
            root.addView(ro, Ui.lp(Ui.MATCH, Ui.WRAP));
        } else {
            buildComposer(state);
        }

        scroll.setOnScrollChangeListener((View v, int x, int y, int ox, int oy) -> {
            if (y < oy) follow = false;
            if (!scroll.canScrollVertically(1)) follow = true;
        });

        thread.changed = this::paint;
        if (!thread.loaded && !thread.busy && thread.failure == null) reload();
        else paint();
    }

    @Override
    protected void onPause() {
        super.onPause();
        stopLiveAnimations();
        updateHeaderDotPulse(false);
    }

    @Override
    protected void onDestroy() {
        stopLiveAnimations();
        updateHeaderDotPulse(false);
        if (thread != null) thread.changed = null;
        super.onDestroy();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (message != null) out.putString("draft", message.getText().toString());
    }

    @Override
    protected void reload() {
        if (thread != null && !thread.busy) thread.load(api);
        else doneRefreshing();
    }

    private int dp(int value) {
        return Ui.dp(this, value);
    }

    private ImageView icon(SessionIcons.Shape shape, String label, int size, Runnable click) {
        ImageView view = new ImageView(this);
        view.setImageDrawable(new SessionIcons(this, shape, Ui.muted(this), size));
        view.setScaleType(ImageView.ScaleType.CENTER);
        view.setContentDescription(label);
        Ui.clickable(view, v -> click.run());
        return view;
    }

    /** Merges status dot, title, scope chip, and actions directly into the single topBar (no duplicate 2nd bar). */
    private void buildAssistantHeader() {
        if (titles != null) titles.setVisibility(View.GONE);
        if (actions != null) actions.setVisibility(View.GONE);
        topBar.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        topBar.setPadding(dp(4), 0, dp(4), 0);
        topBar.setGravity(Gravity.CENTER_VERTICAL);
        topBar.setMinimumHeight(dp(48));

        statusDot = Ui.label(this, "●", 10, Ui.ok(this), true);
        statusDot.setGravity(Gravity.CENTER);
        topBar.addView(statusDot, Ui.margins(this, Ui.WRAP, Ui.WRAP, 2, 0, 6, 0));

        TextView titleTv = Ui.oneLine(Ui.label(this, getString(R.string.web_assistant), 15.5f, Ui.text(this), true));
        topBar.addView(titleTv, Ui.lp(Ui.WRAP, Ui.WRAP));

        scopeChip = Ui.chip(this, getString(R.string.assistant_project_agent), Ui.muted(this), Ui.codeBg(this));
        Ui.clickable(scopeChip, v -> status());
        topBar.addView(scopeChip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 4, 0));

        topBar.addView(new View(this), Ui.lp(0, 1, 1));

        topBar.addView(icon(SPARKLES, getString(R.string.assistant_status), 18, this::status),
                Ui.lp(dp(36), dp(44)));
        topBar.addView(icon(MORE, getString(R.string.nav_more), 20, this::showAssistantMenu),
                Ui.lp(dp(38), dp(44)));
    }

    private void showAssistantMenu() {
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(getString(R.string.web_assistant))
                .subtitle(session == null ? "" : session.projectName)
                .add(ActionSheet.Item.of("status", getString(R.string.assistant_status), 0, 1, this::status))
                .add(ActionSheet.Item.of("settings", getString(R.string.assistant_settings), 0, 1,
                        () -> startActivity(WorkspaceSettingsActivity.intent(this, "#/settings/assistant"))));
        if (!session.isReadOnly()) {
            boolean hasHistory = thread != null && (thread.messages.length() > 0 || !thread.question.isEmpty());
            sheet.add(ActionSheet.Item.danger("clear", getString(R.string.assistant_clear_history), 0, 2, this::clear)
                    .withEnabled(hasHistory && thread != null && !thread.busy));
        }
        sheet.show();
    }

    /** Modern RunActivity-aligned rounded card composer with circular send button. */
    private void buildComposer(Bundle state) {
        LinearLayout bar = Ui.column(this);
        bar.setFocusableInTouchMode(true);
        bar.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 16));
        bar.setPadding(dp(10), dp(5), dp(10), dp(5));

        message = Ui.multiline(this, getString(R.string.assistant_prompt));
        message.setMinLines(1);
        message.setMaxLines(4);
        message.setTextSize(15f);
        message.setMinHeight(dp(44));
        message.setPadding(dp(4), dp(6), dp(4), dp(6));
        message.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        if (state != null) message.setText(state.getString("draft", ""));
        bar.addView(message, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout tools = Ui.row(this);
        tools.setGravity(Gravity.CENTER_VERTICAL);

        TextView statusBtn = Ui.oneLine(Ui.mediumLabel(this, getString(R.string.assistant_status), 12f, Ui.muted(this)));
        statusBtn.setGravity(Gravity.CENTER_VERTICAL);
        statusBtn.setCompoundDrawables(new SessionIcons(this, SPARKLES, Ui.muted(this), 14), null, null, null);
        statusBtn.setCompoundDrawablePadding(dp(5));
        statusBtn.setPadding(dp(4), dp(6), dp(8), dp(6));
        Ui.clickable(statusBtn, v -> status());
        tools.addView(statusBtn, Ui.lp(Ui.WRAP, dp(36)));

        String projTag = (session != null && !session.projectName.isEmpty()) ? ("#" + session.projectName) : "";
        TextView projTv = Ui.oneLine(Ui.label(this, projTag, 11.5f, Ui.faint(this), false));
        projTv.setGravity(Gravity.CENTER_VERTICAL);
        tools.addView(projTv, Ui.lp(0, dp(36), 1));

        sendBtn = icon(ARROW_UP, getString(R.string.send), 19, () -> submit(message.getText().toString()));
        tools.addView(sendBtn, Ui.lp(dp(34), dp(34)));

        bar.addView(tools, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(bar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 8, 4, 8, 6));

        message.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) { paintSend(); }
            @Override public void afterTextChanged(Editable s) {}
        });
        paintSend();
    }

    private void paintSend() {
        if (sendBtn == null || message == null) return;
        boolean hasText = !message.getText().toString().trim().isEmpty();
        boolean enabled = thread != null && !thread.busy && !session.isReadOnly() && hasText;
        sendBtn.setEnabled(enabled);
        sendBtn.setImageDrawable(new SessionIcons(this, ARROW_UP, Ui.cardColor(this), 19));
        sendBtn.setBackground(Ui.rounded(enabled ? Ui.text(this) : Ui.faint(this), 0, this, 30));
    }

    private void stopLiveAnimations() {
        for (Animator anim : liveAnimators) {
            if (anim != null) anim.cancel();
        }
        liveAnimators.clear();
    }

    private void updateHeaderDotPulse(boolean active) {
        if (statusDot == null) return;
        if (active) {
            if (headerDotAnimator == null) {
                headerDotAnimator = ObjectAnimator.ofFloat(statusDot, View.ALPHA, 1f, 0.32f);
                headerDotAnimator.setDuration(900L);
                headerDotAnimator.setRepeatMode(ValueAnimator.REVERSE);
                headerDotAnimator.setRepeatCount(ValueAnimator.INFINITE);
                headerDotAnimator.start();
            }
        } else {
            if (headerDotAnimator != null) {
                headerDotAnimator.cancel();
                headerDotAnimator = null;
            }
            statusDot.setAlpha(1f);
        }
    }

    private LinearLayout buildPulseDots(int color, int dotDp) {
        LinearLayout dots = Ui.row(this);
        dots.setGravity(Gravity.CENTER_VERTICAL);
        int size = dp(dotDp);
        for (int i = 0; i < 3; i++) {
            View dot = new View(this);
            GradientDrawable gd = new GradientDrawable();
            gd.setShape(GradientDrawable.OVAL);
            gd.setColor(color);
            dot.setBackground(gd);
            dots.addView(dot, Ui.margins(this, size, size, i == 0 ? 0 : 3, 0, 0, 0));

            ObjectAnimator alpha = ObjectAnimator.ofFloat(dot, View.ALPHA, 0.28f, 1f);
            alpha.setDuration(550L);
            alpha.setStartDelay(i * 150L);
            alpha.setRepeatMode(ValueAnimator.REVERSE);
            alpha.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sx = ObjectAnimator.ofFloat(dot, View.SCALE_X, 0.78f, 1.16f);
            sx.setDuration(550L);
            sx.setStartDelay(i * 150L);
            sx.setRepeatMode(ValueAnimator.REVERSE);
            sx.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sy = ObjectAnimator.ofFloat(dot, View.SCALE_Y, 0.78f, 1.16f);
            sy.setDuration(550L);
            sy.setStartDelay(i * 150L);
            sy.setRepeatMode(ValueAnimator.REVERSE);
            sy.setRepeatCount(ValueAnimator.INFINITE);

            AnimatorSet set = new AnimatorSet();
            set.playTogether(alpha, sx, sy);
            set.start();
            liveAnimators.add(set);
        }
        return dots;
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
        paintSend();
    }

    private void clear() {
        if (thread.busy || session.isReadOnly()) return;
        new ArkDialogs.Compat(this)
                .setTitle(R.string.assistant_clear_history)
                .setMessage(R.string.assistant_clear_confirm)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.assistant_clear_history, (d, w) -> thread.clear(api))
                .show();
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
            body.addView(Ui.small(this, getString(harness.optBoolean("available", true)
                    ? R.string.assistant_ready : R.string.assistant_offline)));
            body.addView(Ui.body(this, harness.optString("note", getString(R.string.assistant_local_note))));
            if (!harness.optString("command").isEmpty()) body.addView(Ui.body(this, harness.optString("command")));
        }
        body.addView(Ui.small(this, getString(R.string.assistant_scope)));
        if (thread.config != null && thread.config.optBoolean("personal_config_required")) {
            body.addView(Ui.body(this, getString(R.string.assistant_personal_config_required_hint)));
        }
        button(body, R.string.assistant_settings, () -> {
            sheet.dismiss();
            startActivity(WorkspaceSettingsActivity.intent(this, "#/settings/assistant"));
        });
        if (!session.isReadOnly() && thread.messages.length() != 0) {
            button(body, R.string.assistant_clear_history, () -> {
                sheet.dismiss();
                clear();
            }).setEnabled(!thread.busy);
        }
        body.addView(Ui.heading(this, getString(R.string.assistant_tools)));
        for (int id : new int[]{
                R.string.assistant_tool_create, R.string.assistant_tool_link, R.string.assistant_tool_update,
                R.string.assistant_tool_search, R.string.assistant_tool_other_projects, R.string.assistant_tool_dispatch}) {
            body.addView(Ui.body(this, getString(id)));
        }
        if (message != null && thread.messages.length() > 0) {
            body.addView(Ui.heading(this, getString(R.string.assistant_try)));
            for (int id : PROMPTS) {
                button(body, id, () -> {
                    sheet.dismiss();
                    message.setText(id);
                    message.setSelection(message.length());
                    message.requestFocus();
                });
            }
        }
        sheet.show();
    }

    private void paint() {
        paintSend();
        if (statusDot != null) {
            boolean avail = thread.harness == null || thread.harness.optBoolean("available", true);
            int dotColor = thread.busy
                    ? Ui.accent(this)
                    : (avail ? Ui.ok(this) : Ui.muted(this));
            statusDot.setTextColor(dotColor);
            updateHeaderDotPulse(thread.busy);
        }
        if (scopeChip != null && thread.harness != null) {
            String hLabel = thread.harness.optString("label", "").trim();
            if (!hLabel.isEmpty()) {
                scopeChip.setText(hLabel);
            }
        }

        if (painted != thread.revision) {
            painted = thread.revision;
            if (!thread.busy) doneRefreshing();
            stopLiveAnimations();
            content.removeAllViews();
            if (!thread.loaded && thread.busy && !thread.sending) {
                showLoading();
                return;
            }
            if (thread.failure != null && thread.question.isEmpty()) {
                content.addView(stateView(this, thread.failure, this::reload));
            }
            if (thread.loaded && thread.messages.length() == 0 && thread.question.isEmpty()) {
                renderEmptyWelcome();
            }
            for (int i = 0; i < thread.messages.length(); i++) {
                JSONObject item = thread.messages.optJSONObject(i);
                if (item != null) renderMessageItem(item);
            }
            if (!thread.question.isEmpty()) {
                renderUserBubble(thread.question, "");
                LinearLayout liveCard = buildAssistantCardShell(getString(R.string.web_assistant), "", null, true);
                LinearLayout phaseRow = Ui.row(this);
                phaseRow.setGravity(Gravity.CENTER_VERTICAL);
                phaseRow.addView(buildPulseDots(Ui.accent(this), 4), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 7, 0));
                phase = Ui.mediumLabel(this, "", 12f, Ui.accent(this));
                phaseRow.addView(phase, Ui.lp(0, Ui.WRAP, 1));
                liveCard.addView(phaseRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

                liveDetails = Ui.column(this);
                liveCard.addView(liveDetails, Ui.lp(Ui.MATCH, Ui.WRAP));

                liveAnswer = Ui.body(this, "");
                liveAnswer.setTextSize(13.5f);
                liveAnswer.setLineSpacing(0, 1.3f);
                liveAnswer.setTextIsSelectable(true);
                liveCard.addView(liveAnswer, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }
        if (!thread.question.isEmpty() && phase != null) {
            phase.setText(thread.failure != null
                    ? thread.failure.getMessage()
                    : thread.phase.isEmpty()
                            ? getString(thread.answer.length() == 0 ? R.string.assistant_thinking : R.string.assistant_writing)
                            : thread.phase);
            liveAnswer.setText(thread.answer);
            liveDetails.removeAllViews();
            if (thread.reasoning.length() > 0) {
                View chip = buildToggleChip(getString(R.string.assistant_reasoning), showThoughts,
                        () -> { showThoughts = !showThoughts; paint(); });
                liveDetails.addView(chip, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));
                if (showThoughts) {
                    TextView tv = Ui.body(this, thread.reasoning);
                    tv.setTextSize(12.5f);
                    tv.setTextColor(Ui.muted(this));
                    liveDetails.addView(tv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 6, 0, 0, 6));
                }
            }
            if (!thread.steps.isEmpty()) {
                View chip = buildToggleChip(getString(R.string.assistant_tool_steps, thread.steps.size()), showTools,
                        () -> { showTools = !showTools; paint(); });
                liveDetails.addView(chip, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));
                if (showTools) {
                    for (JSONObject step : thread.steps.values()) tool(liveDetails, step);
                }
            }
        }
        if (follow) scroll.post(() -> { if (follow) scroll.fullScroll(View.FOCUS_DOWN); });
    }

    private void renderEmptyWelcome() {
        LinearLayout box = Ui.column(this);
        box.setGravity(Gravity.CENTER_HORIZONTAL);
        box.setPadding(dp(16), dp(28), dp(16), dp(16));

        ImageView badge = new ImageView(this);
        badge.setImageDrawable(new SessionIcons(this, SPARKLES, Ui.accent(this), 22));
        badge.setScaleType(ImageView.ScaleType.CENTER);
        badge.setBackground(Ui.rounded(Ui.accentSoft(this), 0, this, 16));
        box.addView(badge, Ui.margins(this, dp(44), dp(44), 0, 0, 0, 12));

        TextView heading = Ui.label(this, getString(R.string.assistant_empty_title), 17f, Ui.text(this), true);
        heading.setGravity(Gravity.CENTER);
        box.addView(heading, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView hint = Ui.label(this, getString(R.string.assistant_empty_hint), 13f, Ui.muted(this), false);
        hint.setGravity(Gravity.CENTER);
        hint.setLineSpacing(0, 1.3f);
        box.addView(hint, Ui.margins(this, Ui.MATCH, Ui.WRAP, 8, 0, 8, 16));

        if (message != null) {
            for (int id : PROMPTS) {
                final String prompt = getString(id);
                LinearLayout chip = Ui.row(this);
                chip.setGravity(Gravity.CENTER_VERTICAL);
                chip.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 12));
                chip.setPadding(dp(12), dp(10), dp(12), dp(10));
                TextView tv = Ui.label(this, prompt, 13f, Ui.text(this), false);
                chip.addView(tv, Ui.lp(0, Ui.WRAP, 1));
                chip.addView(Ui.label(this, "›", 15f, Ui.faint(this), false),
                        Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
                Ui.clickable(chip, v -> submit(prompt));
                box.addView(chip, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            }
        }
        content.addView(box, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    /** Right-aligned user bubble matching RunActivity.messageView(user). */
    private void renderUserBubble(String text, String when) {
        LinearLayout article = Ui.column(this);
        article.setGravity(Gravity.END);
        article.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, 28, 3, 0, 4));

        int accentStroke = ColorUtils.setAlphaComponent(Ui.accent(this), 64);
        LinearLayout bubble = Ui.column(this);
        bubble.setBackground(Ui.roundedCorners(Ui.accentSoft(this), accentStroke, this, 14, 4, 14, 14));
        bubble.setPadding(dp(11), dp(8), dp(11), dp(8));
        TextView body = Ui.label(this, text, 13.5f, Ui.text(this), false);
        body.setTextIsSelectable(true);
        body.setLineSpacing(0, 1.3f);
        bubble.addView(body);
        article.addView(bubble, Ui.lp(Ui.WRAP, Ui.WRAP));

        LinearLayout footer = Ui.row(this);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        if (when != null && !when.isEmpty()) {
            footer.addView(Ui.label(this, when, 10.5f, Ui.faint(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 2, 0));
        }
        footer.addView(icon(COPY, getString(R.string.sw_copy), 13, () -> copyMessage(text)),
                Ui.lp(dp(30), dp(28)));
        if (message != null && !session.isReadOnly()) {
            footer.addView(icon(EDIT, getString(R.string.sw_refill), 13, () -> {
                message.setText(text);
                message.setSelection(text.length());
                message.requestFocus();
            }), Ui.lp(dp(30), dp(28)));
        }
        article.addView(footer, Ui.lp(Ui.WRAP, Ui.WRAP));
        content.addView(article);
    }

    /** Full-width assistant card matching RunActivity.messageView(assistant), with compact header copy icon. */
    private LinearLayout buildAssistantCardShell(String speaker, String when, String copyPayload, boolean live) {
        LinearLayout card = Ui.column(this);
        int border = live
                ? ColorUtils.setAlphaComponent(Ui.accent(this), Ui.isDark(this) ? 115 : 85)
                : Ui.border(this);
        card.setBackground(Ui.roundedCorners(Ui.cardColor(this), border, this, 4, 12, 12, 12));
        card.setPadding(dp(11), dp(8), dp(11), dp(10));

        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        ImageView avatar = new ImageView(this);
        avatar.setImageDrawable(new SessionIcons(this, SPARKLES, Ui.accent(this), 12));
        avatar.setScaleType(ImageView.ScaleType.CENTER);
        avatar.setBackground(Ui.rounded(Ui.accentSoft(this), 0, this, 6));
        head.addView(avatar, Ui.margins(this, dp(20), dp(20), 0, 0, 6, 0));

        head.addView(Ui.oneLine(Ui.label(this, speaker, 12f, Ui.text(this), true)));
        head.addView(new View(this), Ui.lp(0, 1, 1));

        if (when != null && !when.isEmpty()) {
            head.addView(Ui.label(this, when, 10.5f, Ui.faint(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));
        }
        if (copyPayload != null && !copyPayload.isEmpty()) {
            head.addView(icon(COPY, getString(R.string.sw_copy), 13, () -> copyMessage(copyPayload)),
                    Ui.lp(dp(28), dp(26)));
        }
        card.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        content.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 6));
        return card;
    }

    private void renderMessageItem(JSONObject item) {
        boolean assistant = "assistant".equals(item.optString("role"));
        String body = item.optString("content");
        String when = Fmt.ago(this, item.optString("at"));
        if (!assistant) {
            renderUserBubble(body, when);
            return;
        }
        JSONObject meta = item.optJSONObject("meta");
        String who = getString(R.string.web_assistant);
        String speaker = meta != null && !meta.optString("harness").isEmpty() ? meta.optString("harness") : who;
        LinearLayout card = buildAssistantCardShell(speaker, when, body, false);

        if (meta != null && !meta.optString("reasoning").isEmpty()) {
            TextView thoughts = Ui.body(this, meta.optString("reasoning"));
            thoughts.setTextSize(12.5f);
            thoughts.setTextColor(Ui.muted(this));
            addCollapsibleSection(card, getString(R.string.assistant_reasoning), thoughts);
        }
        JSONArray tools = item.optJSONArray("tools");
        if (tools != null && tools.length() > 0) {
            LinearLayout list = Ui.column(this);
            for (int i = 0; i < tools.length(); i++) {
                if (tools.optJSONObject(i) != null) tool(list, tools.optJSONObject(i));
            }
            addCollapsibleSection(card, getString(R.string.assistant_tool_steps, tools.length()), list);
        }

        if (!body.isEmpty()) {
            card.addView(MarkdownView.render(this, SimpleSearchActivity.normalizeAiMarkdown(body),
                    href -> Links.open(this, href)));
        }
        if (meta != null && !meta.optString("error").isEmpty()) {
            TextView err = Ui.body(this, meta.optString("error"));
            err.setTextColor(Ui.danger(this));
            err.setTextSize(12.5f);
            err.setBackground(Ui.rounded(Ui.dangerSoft(this), Ui.danger(this), this, 8));
            err.setPadding(dp(9), dp(6), dp(9), dp(6));
            card.addView(err, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
    }

    private View buildToggleChip(String label, boolean open, Runnable onToggle) {
        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 8));
        header.setPadding(dp(9), dp(5), dp(9), dp(5));
        ImageView glyph = new ImageView(this);
        glyph.setImageDrawable(new SessionIcons(this, TERMINAL, Ui.muted(this), 13));
        header.addView(glyph, Ui.margins(this, dp(16), dp(16), 0, 0, 6, 0));
        header.addView(Ui.mediumLabel(this, label, 12f, Ui.muted(this)), Ui.lp(0, Ui.WRAP, 1));
        header.addView(Ui.small(this, open ? "▾" : "▸"));
        Ui.clickable(header, v -> onToggle.run());
        return header;
    }

    private void addCollapsibleSection(LinearLayout parent, String label, View details) {
        LinearLayout wrap = Ui.column(this);
        wrap.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 8));
        wrap.setPadding(dp(9), dp(5), dp(9), dp(5));

        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.mediumLabel(this, label, 12f, Ui.muted(this)), Ui.lp(0, Ui.WRAP, 1));
        TextView chev = Ui.small(this, "▸");
        header.addView(chev);
        wrap.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        details.setVisibility(View.GONE);
        details.setPadding(0, dp(6), 0, dp(2));
        wrap.addView(details, Ui.lp(Ui.MATCH, Ui.WRAP));

        Ui.clickable(header, v -> {
            boolean show = details.getVisibility() != View.VISIBLE;
            details.setVisibility(show ? View.VISIBLE : View.GONE);
            chev.setText(show ? "▾" : "▸");
        });
        parent.addView(wrap, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
    }

    private void copyMessage(String body) {
        ClipboardManager clip = (ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
        if (clip != null) {
            clip.setPrimaryClip(ClipData.newPlainText(getString(R.string.web_assistant), body));
            toast(getString(android.R.string.copy));
        }
    }

    private void tool(LinearLayout parent, JSONObject event) {
        JSONObject args = event.optJSONObject("args");
        JSONObject result = event.optJSONObject("result");
        String target = args == null ? "" : args.optString("ref", args.optString("query", args.optString("title")));
        boolean running = "running".equals(event.optString("state"));
        boolean ok = event.optBoolean("ok", true);
        String state = running ? "…" : ok ? "✓" : "×";
        TextView row = Ui.label(this, state + "  " + event.optString("name") + "  " + target,
                12f, running ? Ui.accent(this) : (ok ? Ui.muted(this) : Ui.danger(this)), false);
        row.setTypeface(Typeface.MONOSPACE);
        row.setPadding(0, dp(2), 0, dp(2));
        parent.addView(row);
        if (result == null || result.optString("uid").isEmpty()) return;
        String uid = result.optString("uid");
        JSONObject project = result.optJSONObject("project");
        String id = project == null ? session.projectId : project.optString("id", session.projectId);
        String name = project == null ? session.projectName : project.optString("name", id);
        TextView ref = Ui.chip(this, session.projectId.equals(id) ? uid : name + " · " + uid,
                Ui.accent(this), Ui.accentSoft(this));
        Ui.clickable(ref, v -> openProjectDestination(id, name, NodeActivity.intent(this, uid)));
        parent.addView(ref, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 3, 0, 3));
    }
}
