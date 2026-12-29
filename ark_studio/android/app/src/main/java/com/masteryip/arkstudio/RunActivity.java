/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.graphics.Typeface;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.ImageView;
import android.text.Editable;
import android.text.TextWatcher;
import com.masteryip.arkstudio.model.WebRoutes;
import static com.masteryip.arkstudio.SessionIcons.Shape.*;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * One agent run as a phone-readable thread. Polls the same endpoints as the
 * web Runs view ({@code GET /api/agent-sessions/{id}} and {@code …/transcript})
 * and repaints only when the transcript signature changes.
 */
public class RunActivity extends BaseActivity {
    private static final String EXTRA_ID = "id";
    private static final String EXTRA_TITLE = "title";
    private static final int MAX_OUTPUT = 6000;

    private String id;
    private String scopedProjectId = "";
    private JSONObject run;
    private String signature = "";
    private JSONObject lastTranscript;
    private boolean lastShown;
    private final SessionThread thread = new SessionThread();
    private SessionControls controls;
    private SessionRawLog raw;
    private android.content.SharedPreferences drafts;
    private String draftKey;
    private ImageView attach, imageButton, send;
    private TextView sessionTitle, statusDot, statusBadge, modelButton;
    private LinearLayout approvalBanner, attachmentChips;
    private String bannerKey = "";
    private TextView activityChip;
    private long nextChildRefresh;
    private List<JSONObject> latestSessions = java.util.Collections.emptyList();
    private boolean loadingChildren;
    private SessionOptions options;
    private TextView pendingButton;
    private LinearLayout queuePanel;
    private boolean queueOpen = true;
    private String queueKey = "";
    private boolean sending;
    private SessionScrollController scrollController;
    private RecentImagePreviewHelper recentImages;
    private TextView acceptedMessage;
    private String sentText = "";
    private final Set<String> priorUserMessages = new HashSet<>();
    private JSONObject rootTranscript;
    private final Set<String> expanded = new HashSet<>();
    private EditText composer;
    private TextView hint;
    private boolean polling;
    private int requestVersion;
    private boolean loadingOlder;
    private View olderHintView;
    private final java.util.List<android.animation.Animator> liveAnimators = new java.util.ArrayList<>();
    private android.animation.ObjectAnimator headerDotAnimator;
    private TextView liveElapsedView;
    private long liveStartedAtMs;
    private final Runnable liveClockTick = new Runnable() {
        @Override public void run() {
            if (liveElapsedView == null || liveStartedAtMs <= 0L || !polling) return;
            long sec = Math.max(0L, (System.currentTimeMillis() - liveStartedAtMs) / 1000L);
            liveElapsedView.setText(android.text.format.DateUtils.formatElapsedTime(sec));
            Async.main().postDelayed(this, 1000L);
        }
    };
    private final Set<String> deciding = new HashSet<>();
    private final Runnable poller = this::poll;

    public static Intent intent(Context c, String id, String title) {
        return intent(c, id, title, null);
    }

    /** Launches RunActivity scoped to {@code projectId} via X-ARK-Project without switching the active working project. */
    public static Intent intent(Context c, String id, String title, String projectId) {
        Intent in = new Intent(c, RunActivity.class).putExtra(EXTRA_ID, id).putExtra(EXTRA_TITLE, title);
        if (projectId != null && !projectId.trim().isEmpty()) {
            in.putExtra("project_id", projectId.trim());
        }
        return in;
    }

    static String statusLabel(Context c, String status) {
        switch (status == null ? "" : status) {
            case "running": return c.getString(R.string.run_running);
            case "idle": return c.getString(R.string.run_idle);
            case "starting": return c.getString(R.string.run_starting);
            case "stopping": return c.getString(R.string.run_stopping);
            case "errored": return c.getString(R.string.run_errored);
            case "stopped": return c.getString(R.string.run_stopped);
            case "archived": return c.getString(R.string.run_archived);
            default: return Labels.of(c, status);
        }
    }

    @Override
    protected String activeMediaProjectId() {
        return scopedProjectId.isEmpty() ? super.activeMediaProjectId() : scopedProjectId;
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (savedInstanceState != null) pendingDownload = savedInstanceState.getString("pendingDownload");
        if (!ready()) return;
        id = getIntent().getStringExtra(EXTRA_ID);
        String title = getIntent().getStringExtra(EXTRA_TITLE);
        String runProjectId = getIntent().getStringExtra("project_id");
        scopedProjectId = (runProjectId != null && !runProjectId.trim().isEmpty()) ? runProjectId.trim() : session.projectId;
        if (!scopedProjectId.equals(session.projectId)) api = api.forProject(scopedProjectId);
        String effectiveProjectId = scopedProjectId;
        controls = new SessionControls(this, id);
        options = new SessionOptions(this);
        options.prefetch();
        raw = new SessionRawLog(this, id);
        buildFrame("", true);
        buildSessionHeader(title == null || title.isEmpty() ? id : title);
        content.setPadding(dp(10), dp(6), dp(10), dp(12));
        root.setBackgroundColor(Ui.bg(this));
        drafts = getSharedPreferences("session_composers", MODE_PRIVATE);
        draftKey = new JSONArray().put(session.serverUrl).put(effectiveProjectId).put(session.user).put(id).toString();
        buildComposer();
        refresher.setOnRefreshListener(() -> {
            if (lastTranscript != null && lastTranscript.optInt("offset") > 0 && !loadingOlder) {
                refresher.setRefreshing(false);
                triggerLoadOlder();
            } else {
                refreshNow();
            }
        });
        scrollController = new SessionScrollController(this, stage, scroll, content, composer, () -> {
            if (!loadingOlder && lastShown && lastTranscript != null && lastTranscript.optInt("offset") > 0) {
                triggerLoadOlder();
            }
        });
        if (!session.isReadOnly() && composer != null) {
            recentImages = new RecentImagePreviewHelper(this, controls::addExternalImageUri, s -> { if (scrollController != null) scrollController.setJumpButtonSuppressed(s); });
            recentImages.mountInStage(stage, 16, 16); recentImages.maybeRequestMediaPermissionOnce();
        }
        if (savedInstanceState != null) {
            raw.stream = savedInstanceState.getString("stream","stdout");
            raw.following = savedInstanceState.getBoolean("following",true);
            raw.saveStream = savedInstanceState.getString("saveStream");
            if (savedInstanceState.getBoolean("raw")) raw.show();
        }
        composer.setText(drafts.getString(draftKey, ""));
        if (savedInstanceState != null) thread.select(savedInstanceState.getString("agent", ""));
        controls.restore(drafts.getString(draftKey + "/context", "[]"));
        updateAttachments();

        showLoading();
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putString("agent", thread.agent());
        state.putString("pendingDownload", pendingDownload);
        if (raw != null) {
            state.putBoolean("raw",raw.open());
            state.putString("stream",raw.stream);
            state.putString("saveStream",raw.saveStream);
            state.putBoolean("following",raw.following);
        }
        if (composer != null) saveDraft();
    }

    private void showMenu(View anchor) {
        ActionSheet.Builder sheet =
                ActionSheet.with(this)
                        .title(run == null ? getString(R.string.nav_more) : SessionDialogs.title(run));
        controls.populate(sheet, run, rootTranscript);
        if (Transcript.isActive(run) && !session.isReadOnly()) {
            sheet.add(
                    ActionSheet.Item.danger(
                            "stop", getString(R.string.stop), 0, 3, this::confirmStop));
        }
        sheet.show();
    }

    @Override protected String workspaceWebRoute() { return WebRoutes.RUNS; }

    private int dp(int value) { return Ui.dp(this, value); }

    private ImageView icon(SessionIcons.Shape shape, String label, int size, Runnable click) {
        ImageView view = new ImageView(this);
        view.setImageDrawable(new SessionIcons(this, shape, Ui.muted(this), size));
        view.setScaleType(ImageView.ScaleType.CENTER);
        view.setContentDescription(label);
        Ui.clickable(view, Async.click(click));
        return view;
    }

    void setSessionTitle(String name) { sessionTitle.setText(name); }

    private void buildSessionHeader(String name) {
        // Merge session header directly into the single topBar (no duplicate 2nd bar).
        if (titles != null) titles.setVisibility(View.GONE);
        if (actions != null) actions.setVisibility(View.GONE);
        topBar.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        topBar.setPadding(dp(4), 0, dp(4), 0);
        topBar.setGravity(Gravity.CENTER_VERTICAL);
        topBar.setMinimumHeight(dp(48));

        topBar.addView(icon(LIST, getString(R.string.session_switch), 19, controls::switchSession),
                Ui.lp(dp(36), dp(44)));
        statusDot = Ui.label(this, "●", 10, Ui.faint(this), true);
        statusDot.setGravity(Gravity.CENTER);
        topBar.addView(statusDot, Ui.margins(this, Ui.WRAP, Ui.WRAP, 2, 0, 6, 0));
        sessionTitle = Ui.oneLine(Ui.label(this, name, 15.5f, Ui.text(this), true));
        topBar.addView(sessionTitle, Ui.lp(0, Ui.WRAP, 1));
        statusBadge = Ui.chip(this, "", Ui.muted(this), Ui.codeBg(this));
        statusBadge.setVisibility(View.GONE);
        topBar.addView(statusBadge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 2, 0));
        pendingButton = Ui.label(this, "", 12, Ui.warn(this), true);
        pendingButton.setCompoundDrawables(new SessionIcons(this, SHIELD, Ui.warn(this), 16), null, null, null);
        pendingButton.setCompoundDrawablePadding(dp(3));
        pendingButton.setGravity(Gravity.CENTER);
        pendingButton.setPadding(dp(7), 0, dp(7), 0);
        Ui.clickable(pendingButton, v -> { if (run != null) controls.approvals(run); });
        pendingButton.setVisibility(View.GONE);
        topBar.addView(pendingButton, Ui.lp(Ui.WRAP, dp(38)));
        ImageView more = icon(MORE, getString(R.string.nav_more), 20, Async.NOOP);
        Ui.clickable(more, this::showMenu);
        topBar.addView(more, Ui.lp(dp(38), dp(44)));

        Runnable headerLongPress = () -> {
            if (run != null) SessionMenu.show(this, run, null, false, Links.reloadRun(this), this::finish);
        };
        ActionSheet.bindLongPress(topBar, headerLongPress);
        ActionSheet.bindLongPress(sessionTitle, headerLongPress);
    }

    private void buildComposer() {
        LinearLayout bar = Ui.column(this);
        bar.setFocusableInTouchMode(true);
        bar.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this),this,16));
        bar.setPadding(dp(9),dp(5),dp(9),dp(5));
        approvalBanner=Ui.row(this);bar.addView(approvalBanner);
        queuePanel=Ui.column(this);bar.addView(queuePanel);
        attachmentChips=Ui.column(this);bar.addView(attachmentChips);
        acceptedMessage=Ui.small(this,"");acceptedMessage.setVisibility(View.GONE);
        acceptedMessage.setMaxLines(2);bar.addView(acceptedMessage);
        hint=Ui.small(this,""); hint.setVisibility(View.GONE);bar.addView(hint);
        composer=Ui.multiline(this,getString(R.string.composer_hint));
        composer.setMinLines(1);composer.setMaxLines(4);composer.setTextSize(15);
        composer.setMinHeight(dp(46));composer.setPadding(dp(4),dp(6),dp(4),dp(6));
        composer.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        bar.addView(composer,Ui.lp(Ui.MATCH,Ui.WRAP));
        LinearLayout tools=Ui.row(this);tools.setGravity(Gravity.CENTER_VERTICAL);bar.addView(tools);
        attach=icon(PLUS,getString(R.string.session_attach),19,controls::attach);
        tools.addView(attach,Ui.lp(dp(35),dp(38)));
        imageButton=icon(IMAGE,getString(R.string.session_image),17,controls::pickImage);
        tools.addView(imageButton,Ui.lp(dp(35),dp(38)));
        tools.addView(icon(EYE,getString(R.string.sw_access),17,()->options.open(run,true)),Ui.lp(dp(35),dp(38)));
        modelButton=Ui.oneLine(Ui.label(this,"",12,Ui.muted(this),true));modelButton.setGravity(Gravity.CENTER_VERTICAL);
        modelButton.setCompoundDrawables(new SessionIcons(this,SPARKLES,Ui.muted(this),15),null,null,null);
        modelButton.setCompoundDrawablePadding(dp(5));
        Ui.clickable(modelButton,v->options.open(run,false));
        tools.addView(modelButton,Ui.lp(0,dp(38),1));
        send=icon(ARROW_UP,getString(R.string.send),19,()->{
            if(emptyComposer()&&turnRunning()) confirmStop(); else sendMessage();
        });
        tools.addView(send,Ui.lp(dp(34),dp(34)));
        activityChip=Ui.chip(this,"",Ui.text(this),Ui.cardColor(this));
        activityChip.setBackground(Ui.rounded(Ui.cardColor(this),Ui.border(this),this,20));
        activityChip.setVisibility(View.GONE);activityChip.setTextSize(12);
        Ui.clickable(activityChip,v->controls.agents(rootTranscript));
        root.addView(activityChip,Ui.margins(this,Ui.WRAP,Ui.WRAP,12,2,12,2));
        root.addView(bar,Ui.margins(this,Ui.MATCH,Ui.WRAP,8,4,8,6));
        composer.addTextChangedListener(new TextWatcher(){
            public void beforeTextChanged(CharSequence text,int start,int count,int after){}
            public void onTextChanged(CharSequence text,int start,int before,int count){paintSend();}
            public void afterTextChanged(Editable text){}
        });
    }

    private boolean turnRunning() {
        return turnRunning(run);
    }

    boolean turnRunning(JSONObject sessionObj) {
        if (!Transcript.isActive(sessionObj)) return false;
        JSONObject caps = sessionObj.optJSONObject("capabilities");
        return !("idle".equals(sessionObj.optString("status"))
                && caps != null && caps.optBoolean("stream_input"));
    }

    boolean shouldUseContinueForOptions(JSONObject latest) {
        return Transcript.isActive(latest)
                && !turnRunning(latest)
                && options != null
                && options.hasPendingChanges(latest);
    }
    private boolean emptyComposer(){return composer.getText().toString().trim().isEmpty() && controls.count()==0;}
    private void paintSend(){
        boolean stop=emptyComposer()&&turnRunning();
        boolean writable=run!=null&&!session.isReadOnly()&&!sending&&thread.agent().isEmpty();
        boolean enabled=writable&&(stop||!emptyComposer());
        send.setEnabled(enabled);send.setContentDescription(getString(stop?R.string.stop:R.string.send));
        send.setImageDrawable(new SessionIcons(this,stop?STOP:ARROW_UP,Ui.cardColor(this),19));
        send.setBackground(Ui.rounded(enabled?Ui.text(this):Ui.faint(this),0,this,30));
    }

    private void renderApproval(JSONObject permissions,int count,boolean primary){
        String key=primary+"|"+count+"|"+permissions;
        if(key.equals(bannerKey))return;
        bannerKey=key;approvalBanner.removeAllViews();
        boolean show=primary&&count>0;
        approvalBanner.setVisibility(show?View.VISIBLE:View.GONE);
        if(!show)return;
        approvalBanner.setGravity(Gravity.CENTER_VERTICAL);
        approvalBanner.setBackground(Ui.rounded(Ui.warnSoft(this),Ui.warn(this),this,10));
        approvalBanner.setPadding(dp(8),dp(5),dp(6),dp(5));
        ImageView shield=new ImageView(this);
        shield.setImageDrawable(new SessionIcons(this,SHIELD,Ui.warn(this),17));
        approvalBanner.addView(shield,Ui.lp(dp(17),dp(20)));
        LinearLayout body=Ui.column(this);body.setPadding(dp(7),0,dp(5),0);
        body.addView(Ui.label(this,getString(R.string.approvals_pending,count),12.5f,Ui.text(this),true));
        for(JSONObject item:SessionThread.objects(permissions==null?null:permissions.optJSONArray("items"))){
            if(!"pending".equals(item.optString("status")))continue;
            TextView detail=Ui.small(this,item.optString("command",item.optString("description",item.optString("tool"))));
            detail.setMaxLines(2);body.addView(detail);break;
        }
        approvalBanner.addView(body,Ui.lp(0,Ui.WRAP,1));
        TextView review=Ui.label(this,getString(R.string.review_title),12,Ui.text(this),true);
        review.setGravity(Gravity.CENTER);review.setPadding(dp(8),0,dp(8),0);
        review.setBackground(Ui.rounded(Ui.cardColor(this),Ui.border(this),this,8));
        Ui.clickable(review,v->controls.approvals(run));
        approvalBanner.addView(review,Ui.lp(Ui.WRAP,dp(32)));
    }
    @Override
    protected void onResume() {
        super.onResume();
        if (raw != null) raw.resume(); if (recentImages != null) recentImages.attach();
        if (!ready()) return;
        BadgeStore.get().markSessionSeenIfClears(session, api, id);
        polling = true;
        poll();
    }

    @Override public void onWindowFocusChanged(boolean hasFocus) { super.onWindowFocusChanged(hasFocus); if (hasFocus && recentImages != null) recentImages.onWindowFocusGained(); }
    @Override protected void onPause() {
        if (raw != null) raw.pause(); if (recentImages != null) recentImages.detach();
        super.onPause();
        polling = false;
        ++requestVersion;
        stopLiveAnimations();
        if (headerDotAnimator != null) {
            headerDotAnimator.cancel();
            headerDotAnimator = null;
            if (statusDot != null) statusDot.setAlpha(1f);
        }
        if (composer != null) saveDraft();
        Async.main().removeCallbacks(poller);
    }

    private void stopLiveAnimations() {
        Async.main().removeCallbacks(liveClockTick);
        liveElapsedView = null;
        liveStartedAtMs = 0L;
        for (android.animation.Animator anim : liveAnimators) {
            if (anim != null) anim.cancel();
        }
        liveAnimators.clear();
    }

    private void updateHeaderDotPulse(boolean active) {
        if (statusDot == null) return;
        if (active) {
            if (headerDotAnimator == null) {
                headerDotAnimator = android.animation.ObjectAnimator.ofFloat(statusDot, View.ALPHA, 1f, 0.32f);
                headerDotAnimator.setDuration(900L);
                headerDotAnimator.setRepeatMode(android.animation.ValueAnimator.REVERSE);
                headerDotAnimator.setRepeatCount(android.animation.ValueAnimator.INFINITE);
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

    /** Desktop-aligned 3-dot staggered pulse indicator (.sw-reasoning-pulse). */
    private LinearLayout buildPulseDots(int color, int dotDp) {
        LinearLayout dots = Ui.row(this);
        dots.setGravity(Gravity.CENTER_VERTICAL);
        int size = dp(dotDp);
        for (int i = 0; i < 3; i++) {
            View dot = new View(this);
            android.graphics.drawable.GradientDrawable gd = new android.graphics.drawable.GradientDrawable();
            gd.setShape(android.graphics.drawable.GradientDrawable.OVAL);
            gd.setColor(color);
            dot.setBackground(gd);
            dots.addView(dot, Ui.margins(this, size, size, i == 0 ? 0 : 3, 0, 0, 0));

            android.animation.ObjectAnimator alpha = android.animation.ObjectAnimator.ofFloat(dot, View.ALPHA, 0.28f, 1f);
            alpha.setDuration(550L);
            alpha.setStartDelay(i * 150L);
            alpha.setRepeatMode(android.animation.ValueAnimator.REVERSE);
            alpha.setRepeatCount(android.animation.ValueAnimator.INFINITE);

            android.animation.ObjectAnimator sx = android.animation.ObjectAnimator.ofFloat(dot, View.SCALE_X, 0.78f, 1.16f);
            sx.setDuration(550L);
            sx.setStartDelay(i * 150L);
            sx.setRepeatMode(android.animation.ValueAnimator.REVERSE);
            sx.setRepeatCount(android.animation.ValueAnimator.INFINITE);

            android.animation.ObjectAnimator sy = android.animation.ObjectAnimator.ofFloat(dot, View.SCALE_Y, 0.78f, 1.16f);
            sy.setDuration(550L);
            sy.setStartDelay(i * 150L);
            sy.setRepeatMode(android.animation.ValueAnimator.REVERSE);
            sy.setRepeatCount(android.animation.ValueAnimator.INFINITE);

            android.animation.AnimatorSet set = new android.animation.AnimatorSet();
            set.playTogether(alpha, sx, sy);
            set.start();
            liveAnimators.add(set);
        }
        return dots;
    }

    private View buildLiveWorkingBanner(boolean writing) {
        int fg = writing ? Ui.accent(this) : Ui.ok(this);
        int bg = androidx.core.graphics.ColorUtils.setAlphaComponent(fg, Ui.isDark(this) ? 32 : 18);
        int border = androidx.core.graphics.ColorUtils.setAlphaComponent(fg, Ui.isDark(this) ? 88 : 64);

        LinearLayout pill = Ui.row(this);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        pill.setBackground(Ui.rounded(bg, border, this, 12));
        pill.setPadding(dp(12), dp(8), dp(12), dp(8));

        pill.addView(buildPulseDots(fg, 5), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 9, 0));

        TextView label = Ui.mediumLabel(this,
                getString(writing ? R.string.sw_writing : R.string.sw_working), 12.5f, fg);
        pill.addView(label, Ui.lp(Ui.WRAP, Ui.WRAP));

        long start = run == null ? 0L : Fmt.parseIso(run.optString("started_at"));
        if (start > 0L) {
            long sec = Math.max(0L, (System.currentTimeMillis() - start) / 1000L);
            TextView timer = Ui.label(this, android.text.format.DateUtils.formatElapsedTime(sec),
                    11.5f, Ui.muted(this), false);
            timer.setTypeface(Typeface.MONOSPACE);
            pill.addView(timer, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            liveElapsedView = timer;
            liveStartedAtMs = start;
            Async.main().postDelayed(liveClockTick, 1000L);
        }

        LinearLayout wrap = Ui.row(this);
        wrap.setGravity(Gravity.START);
        wrap.setPadding(0, dp(5), 0, dp(6));
        wrap.addView(pill, Ui.lp(Ui.WRAP, Ui.WRAP));
        return wrap;
    }

    private View buildRunningScanBar(int accentColor) {
        android.widget.FrameLayout track = new android.widget.FrameLayout(this);
        track.setClipChildren(true);
        track.setBackground(Ui.rounded(
                androidx.core.graphics.ColorUtils.setAlphaComponent(accentColor, Ui.isDark(this) ? 36 : 24),
                0, this, 999));
        View bar = new View(this);
        bar.setBackground(Ui.rounded(accentColor, 0, this, 999));
        int barW = dp(64);
        track.addView(bar, new android.widget.FrameLayout.LayoutParams(barW, Ui.MATCH));
        track.post(() -> {
            int trackW = track.getWidth();
            if (trackW <= 0 || isFinishing() || isDestroyed()) return;
            android.animation.ObjectAnimator slide = android.animation.ObjectAnimator.ofFloat(
                    bar, View.TRANSLATION_X, -barW, trackW);
            slide.setDuration(1150L);
            slide.setRepeatCount(android.animation.ValueAnimator.INFINITE);
            slide.setInterpolator(new android.view.animation.LinearInterpolator());
            slide.start();
            liveAnimators.add(slide);
        });
        return track;
    }

    private void poll() {
        Async.main().removeCallbacks(poller);
        if (!polling || loadingOlder) return;
        reload();
    }

    @Override
    protected void reload() {
        int version = ++requestVersion;
        boolean fresh = loadingOlder;
        ArkClient client = api;
        String path = "/api/agent-sessions/" + ArkClient.enc(id);
        String query = thread.query();
        Async.run(this, () -> new JSONObject[]{client.get(path),
                fresh ? client.getFresh(path + query) : client.get(path + query)}, result -> {
            if (version != requestVersion) return;
            doneRefreshing();
            run = result[0].optJSONObject("session");
            JSONObject page = thread.accept(result[1]);
            if (thread.agent().isEmpty()) rootTranscript = page;
            render(page);
            schedule();
        }, error -> {
            if (version != requestVersion) return;
            loadingOlder = false;
            signature = "";
            if (lastTranscript == null || error.isSignedOut()) showError(error);
            else {
                doneRefreshing();
                setSubtitle(error.getMessage());
            }
            schedule();
        });
    }

    private void schedule() {
        if (!polling) return;
        boolean active = run != null && Transcript.isActive(run);
        Async.main().postDelayed(poller, active ? 2000 : 10000);
    }

    private void render(JSONObject transcript) {
        lastTranscript = transcript;
        boolean primary = thread.agent().isEmpty();
        composer.setEnabled(primary && !sending && !session.isReadOnly());
        imageButton.setEnabled(composer.isEnabled());
        paintSend();
        attach.setEnabled(composer.isEnabled());
        if (run != null) {
            JSONObject permissions = run.optJSONObject("approvals");
            int pendingCount = 0;
            for (JSONObject request : SessionThread.objects(permissions == null ? null : permissions.optJSONArray("items")))
                if ("pending".equals(request.optString("status"))) pendingCount++;
            if (permissions != null) pendingCount = Math.max(pendingCount, permissions.optInt("pending"));
            pendingButton.setVisibility(pendingCount > 0 ? View.VISIBLE : View.GONE);
            pendingButton.setText(String.valueOf(pendingCount));
            renderApproval(permissions,pendingCount,primary);
            pendingButton.setContentDescription(getString(R.string.approvals_pending, pendingCount));
            pendingButton.setTextColor(Ui.warn(this));
            renderQueue(primary ? run.optJSONArray("steer_queue") : null);
            String status = Transcript.shownStatus(run);
            statusDot.setTextColor(Ui.statusColor(this,status));
            statusDot.setContentDescription(statusLabel(this,status));
            updateHeaderDotPulse("running".equals(status) || "starting".equals(status));
            if (statusBadge != null) {
                String label = statusLabel(this, status);
                if (label != null && !label.isEmpty()) {
                    statusBadge.setText(label);
                    statusBadge.setTextColor(Ui.statusColor(this, status));
                    statusBadge.setBackground(Ui.rounded(Ui.statusSoft(this, status), 0, this, 999));
                    statusBadge.setVisibility(View.VISIBLE);
                } else {
                    statusBadge.setVisibility(View.GONE);
                }
            }
            setSessionTitle(SessionDialogs.title(run));
            updateModelChip();
            JSONObject cap=run.optJSONObject("capabilities");
            String provider=run.optString("platform_label",run.optString("platform"));
            composer.setHint(getString(Transcript.isActive(run) && cap!=null && "next_turn".equals(cap.optString("steer_channel"))?R.string.sw_queue_hint:R.string.sw_message_hint,provider));
            updateChildActivity(primary);
            hint.setVisibility(session.isReadOnly()||!primary?View.VISIBLE:View.GONE);
            hint.setText(session.isReadOnly()?R.string.read_only_hint:R.string.session_agent_view);
        }
        if (primary && !sentText.isEmpty()) {
            for (JSONObject item : SessionThread.objects(transcript.optJSONArray("items"))) {
                if ("user".equals(item.optString("role")) && !priorUserMessages.contains(item.optString("id"))
                        && sentText.equals(item.optString("text"))) {
                    sentText = "";
                    break;
                }
            }
        }
        acceptedMessage.setVisibility(primary && !sentText.isEmpty() ? View.VISIBLE : View.GONE);
        String sig = transcript.optString("signature");
        String next = thread.agent() + "|" + (sig.isEmpty() ? transcript.optString("items") : sig)
                + "|" + transcript.optInt("offset") + "|" + (run == null ? "" : run.optString("status")
                + run.optString("task_ref"));
        if (next.equals(signature) && content.getChildCount() > 0) {
            loadingOlder = false;
            return;
        }
        boolean wasLoadingOlder = loadingOlder;
        loadingOlder = false;
        lastShown = true;
        signature = next;
        int previousY = scroll.getScrollY();
        stopLiveAnimations();
        olderHintView = null;
        if (scrollController != null) scrollController.beginRebuild();
        content.removeAllViews();
        if (!primary) action(R.string.session_main, () -> selectAgent(""));
        if (transcript.optInt("offset") > 0) {
            TextView pullHint = Ui.label(this, getString(R.string.session_pull_older), 11.5f, Ui.faint(this), false);
            pullHint.setGravity(Gravity.CENTER);
            pullHint.setPadding(0, dp(4), 0, dp(6));
            Ui.clickable(pullHint, Async.click(this::triggerLoadOlder));
            content.addView(pullHint, Ui.lp(Ui.MATCH, Ui.WRAP));
            olderHintView = pullHint;
        }
        JSONArray items = transcript.optJSONArray("items");
        List<Transcript.Block> blocks = Transcript.threadBlocks(items);
        if (blocks.isEmpty()) content.addView(Ui.small(this, getString(R.string.thread_empty)));
        for (Transcript.Block block : blocks) content.addView(blockView(block));
        if (primary && turnRunning()) {
            JSONObject tail = items == null ? null : items.optJSONObject(items.length() - 1);
            boolean writing = tail != null && tail.optBoolean("streaming") && "assistant".equals(tail.optString("role"));
            content.addView(buildLiveWorkingBanner(writing), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        JSONObject stats = transcript.optJSONObject("stats");
        if (stats != null && stats.optInt("pending_permissions") > 0) {
            TextView pending = Ui.small(this, getString(R.string.approvals_pending, stats.optInt("pending_permissions")));
            pending.setTextColor(Ui.warn(this));
            content.addView(pending);
        }
        if (scrollController != null) scrollController.endRebuild(wasLoadingOlder, previousY);
    }

    private void triggerLoadOlder() {
        if (loadingOlder || lastTranscript == null || lastTranscript.optInt("offset") <= 0) return;
        loadingOlder = true;
        if (scrollController != null) scrollController.captureOlderAnchor();
        if (olderHintView != null) {
            content.removeView(olderHintView);
            olderHintView = null;
        }
        LinearLayout loaderRow = Ui.row(this);
        loaderRow.setGravity(Gravity.CENTER);
        loaderRow.setPadding(0, dp(6), 0, dp(8));
        android.widget.ProgressBar pb = new android.widget.ProgressBar(this);
        pb.setIndeterminate(true);
        pb.setIndeterminateTintList(android.content.res.ColorStateList.valueOf(Ui.accent(this)));
        loaderRow.addView(pb, Ui.margins(this, dp(14), dp(14), 0, 0, 6, 0));
        loaderRow.addView(Ui.label(this, getString(R.string.session_loading_older), 11.5f, Ui.muted(this), false));
        content.addView(loaderRow, 0, Ui.lp(Ui.MATCH, Ui.WRAP));
        olderHintView = loaderRow;
        Async.main().removeCallbacks(poller);
        thread.older();
        reload();
    }

    private void updateChildActivity(boolean primary) {
        boolean active = run != null && Transcript.isActive(run);
        if (!active) {
            latestSessions = java.util.Collections.emptyList();
        }
        int count = active
                ? com.masteryip.arkstudio.model.SessionActivityModel.countRunningSubagents(
                        rootTranscript, run, latestSessions)
                : 0;
        activityChip.setVisibility(primary && count > 0 ? View.VISIBLE : View.GONE);
        if (count > 0) {
            String label = "●  " + getString(R.string.sw_children, count);
            android.text.SpannableString sp = new android.text.SpannableString(label);
            sp.setSpan(
                    new android.text.style.ForegroundColorSpan(Ui.semRunning(this)),
                    0, 1, android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            activityChip.setTextColor(Ui.text(this));
            activityChip.setText(sp);
        }
        long now = android.os.SystemClock.elapsedRealtime();
        if (!primary || !active || !polling || loadingChildren || now < nextChildRefresh) return;
        loadingChildren = true;
        nextChildRefresh = now + 15000;
        Async.run(this, Async.get(api, "/api/agent-sessions"), result -> {
            loadingChildren = false;
            latestSessions = SessionThread.objects(result.optJSONArray("sessions"));
            if (run != null && polling) updateChildActivity(thread.agent().isEmpty());
        }, error -> loadingChildren = false);
    }

    private void renderQueue(JSONArray source) {
        List<JSONObject> pending = SessionThread.pendingSteers(source);
        String key = pending.toString() + "|" + queueOpen;
        if (key.equals(queueKey)) return;
        queueKey = key;
        queuePanel.removeAllViews();
        queuePanel.setVisibility(pending.isEmpty()?View.GONE:View.VISIBLE);
        if (pending.isEmpty()) return;
        queuePanel.setPadding(dp(5),dp(2),dp(5),dp(2));
        queuePanel.setBackground(Ui.rounded(Ui.color(this,R.color.ark_secondary_bg),Ui.border(this),this,10));
        TextView header=Ui.label(this,(queueOpen?"▾  ":"▸  ")+getString(R.string.sw_queued, pending.size()),12,Ui.muted(this),true);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setMinimumHeight(dp(28));
        header.setContentDescription(getString(R.string.session_queue));
        Ui.clickable(header, v -> { queueOpen = !queueOpen; renderQueue(source); });
        queuePanel.addView(header);
        int waiting=0;for(JSONObject row:pending)if("queued".equals(row.optString("status")))waiting++;
        header.setText((queueOpen?"▾  ":"▸  ")+getString(R.string.sw_queued,pending.size())+"     "+getString(R.string.sw_waiting,waiting));
        if (!queueOpen) return;
        android.widget.ScrollView rows = new android.widget.ScrollView(this) {
            @Override protected void onMeasure(int width, int height) {
                int maxHeight = Math.min(Ui.dp(RunActivity.this, 154), getResources().getDisplayMetrics().heightPixels / 5);
                if (MeasureSpec.getMode(height) != MeasureSpec.UNSPECIFIED) maxHeight = Math.min(maxHeight, MeasureSpec.getSize(height));
                super.onMeasure(width, MeasureSpec.makeMeasureSpec(maxHeight, MeasureSpec.AT_MOST));
            }
        };
        LinearLayout items = Ui.column(this);
        for (JSONObject item : pending) {
            LinearLayout line=Ui.row(this);
            line.setGravity(Gravity.CENTER_VERTICAL);
            TextView order=Ui.label(this,Integer.toString(items.getChildCount()+1),11,Ui.muted(this),true);
            order.setGravity(Gravity.CENTER);line.addView(order,Ui.lp(dp(18),dp(30)));
            LinearLayout description=Ui.column(this);
            description.setPadding(dp(2),dp(3),dp(3),dp(3));
            TextView value=Ui.label(this,item.optString("text"),13,Ui.text(this),false);
            value.setMaxLines(2);value.setEllipsize(android.text.TextUtils.TruncateAt.END);
            description.addView(value);
            String state=item.optString("status");
            String detail = "queued".equals(state) ? getString(R.string.sw_queue_state) : Labels.of(this,state);
            if (!item.optString("error").isEmpty()) detail += " · " + item.optString("error");
            description.addView(Ui.label(this,detail,10.5f,"failed".equals(state)?Ui.danger(this):Ui.muted(this),false));
            line.addView(description,Ui.lp(0,Ui.WRAP,1));
            List<SessionDialogs.Choice> options=controls.queueActions(source,item,Links.reloadDone(this));
            for(SessionDialogs.Choice action:options){
                SessionIcons.Shape shape=action.label.equals(getString(R.string.session_edit))?EDIT:
                        action.label.equals(getString(R.string.session_up))?ARROW_UP:
                        action.label.equals(getString(R.string.session_down))?ARROW_DOWN:
                        (action.label.equals(getString(R.string.session_now)) || action.label.equals(getString(R.string.retry)))?SEND:X;
                if(shape==SEND){
                    TextView now=Ui.label(this,action.label,10.5f,Ui.muted(this),true);
                    now.setPadding(dp(4),0,dp(4),0);now.setGravity(Gravity.CENTER);now.setBackground(Ui.rounded(Ui.cardColor(this),Ui.border(this),this,5));
                    now.setContentDescription(action.label+" · "+item.optString("text"));Ui.clickable(now,Async.click(action.open));
                    line.addView(now,Ui.lp(Ui.WRAP,dp(30)));
                }else{
                    ImageView control=icon(shape,action.label+" · "+item.optString("text"),15,action.open);
                    line.addView(control,Ui.lp(dp(28),dp(36)));
                }
            }
            items.addView(line);
        }
        rows.addView(items);
        queuePanel.addView(rows);
    }

    private View blockView(Transcript.Block block) {
        switch (block.kind) {
            case "separator": {
                LinearLayout wrap = Ui.row(this);
                wrap.setGravity(Gravity.CENTER);
                wrap.setPadding(0, dp(8), 0, dp(4));
                TextView sep = Ui.mediumLabel(this, turnTime(block.at), 10.5f, Ui.muted(this));
                sep.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), 0, this, 999));
                sep.setPadding(dp(9), dp(2), dp(9), dp(2));
                wrap.addView(sep);
                return wrap;
            }
            case "user":
            case "assistant":
                return messageView(block);
            case "tools":
                return toolsView(block);
            case "error": {
                String errKey = SessionErrorCard.expandKey(block.key);
                return SessionErrorCard.build(this, block.item.optString("text"),
                        expanded.contains(errKey), () -> toggle(errKey));
            }
            case "reasoning": {
                String key = block.key;
                boolean open = expanded.contains(key);
                String text = block.item.optString("text");
                String[] lines = text.trim().split("\\n+");
                String preview = lines[lines.length - 1].trim().replaceFirst("^[-*#>\\s]+", "").replaceAll("[*_`]", "");
                LinearLayout group = Ui.column(this);
                group.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 10));
                group.setPadding(dp(10), dp(4), dp(10), dp(4));
                group.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
                LinearLayout header = Ui.row(this);
                ImageView glyph = new ImageView(this);
                glyph.setImageDrawable(new SessionIcons(this, SPARKLES, Ui.accent(this), 14));
                header.addView(glyph, Ui.margins(this, dp(16), dp(16), 0, 0, 6, 0));
                boolean live = block.item.optBoolean("streaming");
                header.addView(Ui.mediumLabel(this, getString(live ? R.string.sw_thinking : R.string.sw_thought),
                        12, live ? Ui.accent(this) : Ui.muted(this)));
                if (live) {
                    header.addView(buildPulseDots(Ui.accent(this), 4), Ui.margins(this, Ui.WRAP, Ui.WRAP, 5, 0, 2, 0));
                }
                TextView previewView = Ui.oneLine(Ui.label(this, preview, 11.5f, Ui.faint(this), false));
                header.addView(previewView, Ui.margins(this, 0, Ui.WRAP, 6, 0, 6, 0));
                ((LinearLayout.LayoutParams) previewView.getLayoutParams()).weight = 1;
                header.addView(Ui.small(this, open ? "▾" : "▸"));
                header.setMinimumHeight(dp(30));
                Ui.clickable(header, v -> toggle(key));
                group.addView(header);
                if (open) {
                    group.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, Math.max(1, dp(1) / 2), 0, 3, 0, 5));
                    LinearLayout bodyRow = Ui.row(this);
                    View rail = new View(this);
                    rail.setBackground(Ui.rounded(Ui.border(this), 0, this, 2));
                    bodyRow.addView(rail, Ui.lp(dp(2), Ui.MATCH));
                    bodyRow.addView(new SessionProse(this, 12.5f, Ui.muted(this)).render(text, false),
                            Ui.margins(this, 0, Ui.WRAP, 8, 0, 0, 4));
                    ((LinearLayout.LayoutParams) bodyRow.getChildAt(1).getLayoutParams()).weight = 1;
                    group.addView(bodyRow);
                }
                return group;
            }
            case "permission":
                return permissionCard(block.item);
            default: {
                LinearLayout wrap = Ui.row(this);
                wrap.setGravity(Gravity.CENTER);
                wrap.setPadding(0, dp(3), 0, dp(3));
                boolean warn = "warning".equals(block.item.optString("level"));
                TextView notice = Ui.label(this, block.item.optString("text"), 11.5f, warn ? Ui.warn(this) : Ui.muted(this), warn);
                notice.setBackground(Ui.rounded(warn ? Ui.warnSoft(this) : Ui.color(this, R.color.ark_secondary_bg), warn ? Ui.warn(this) : Ui.border(this), this, 8));
                notice.setPadding(dp(10), dp(4), dp(10), dp(4));
                wrap.addView(notice);
                return wrap;
            }
        }
    }

    private String turnTime(String iso){
        long when=Fmt.parseIso(iso);if(when==0)return "";
        java.time.ZonedDateTime time=java.time.Instant.ofEpochMilli(when).atZone(java.time.ZoneId.systemDefault());
        java.time.LocalDate date=time.toLocalDate(), now=java.time.LocalDate.now();
        String day=date.equals(now)?getString(R.string.sw_today):date.equals(now.minusDays(1))?getString(R.string.sw_yesterday):
                android.text.format.DateFormat.getMediumDateFormat(this).format(new java.util.Date(when));
        return day+" "+time.format(java.time.format.DateTimeFormatter.ofPattern("HH:mm"));
    }

    private View messageView(Transcript.Block block) {
        boolean user = "user".equals(block.kind);
        String text = block.item.optString("text");
        LinearLayout article = Ui.column(this);
        article.setGravity(user ? Gravity.END : Gravity.START);
        article.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, user ? 28 : 0, 3, 0, 3));
        if (user) {
            renderImages(article, block.item.optJSONArray("images"));
            int accentStroke = androidx.core.graphics.ColorUtils.setAlphaComponent(Ui.accent(this), 64);
            LinearLayout bubble = Ui.column(this);
            bubble.setBackground(Ui.roundedCorners(Ui.accentSoft(this), accentStroke, this, 14, 4, 14, 14));
            bubble.setPadding(dp(11), dp(8), dp(11), dp(8));
            if (text.contains("```") || text.contains("\n#") || text.startsWith("#") || text.contains("\n|")) {
                bubble.addView(new SessionProse(this).render(text, false));
            } else {
                TextView body = Ui.label(this,
                        MarkdownView.spanned(this, com.masteryip.arkstudio.model.Markdown.inline(text),
                                href -> Links.openWithContext(this, href, text)),
                        13.5f, Ui.text(this), false);
                body.setTextIsSelectable(true);
                body.setMovementMethod(android.text.method.LinkMovementMethod.getInstance());
                body.setLineSpacing(0, 1.3f);
                bubble.addView(body);
            }
            article.addView(bubble, Ui.lp(Ui.WRAP, Ui.WRAP));
            LinearLayout buttons = Ui.row(this);
            buttons.setGravity(Gravity.CENTER_VERTICAL);
            String source = block.item.optString("source");
            if ("prompt".equals(source) || "stdin".equals(source)) {
                TextView label = Ui.chip(this,
                        getString("prompt".equals(source) ? R.string.sw_prompt : R.string.steer),
                        Ui.muted(this), Ui.color(this, R.color.ark_secondary_bg));
                buttons.addView(label, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 2, 5, 0));
            }
            String when = turnTime(block.item.optString("at"));
            if (!when.isEmpty()) buttons.addView(Ui.label(this, when, 10.5f, Ui.faint(this), false));
            buttons.addView(icon(COPY, getString(R.string.sw_copy), 13, () -> {
                copyText(text);
                if (text == null || text.length() <= MAX_CLIPBOARD_CHARS) toast(getString(android.R.string.copy));
            }), Ui.lp(dp(30), dp(28)));
            if (!session.isReadOnly() && thread.agent().isEmpty()) {
                buttons.addView(icon(EDIT, getString(R.string.sw_refill), 13, () -> {
                    composer.setText(text);
                    composer.setSelection(text.length());
                    composer.requestFocus();
                    android.view.inputmethod.InputMethodManager im =
                            (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
                    if (im != null) im.showSoftInput(composer, android.view.inputmethod.InputMethodManager.SHOW_IMPLICIT);
                }), Ui.lp(dp(30), dp(28)));
            }
            article.addView(buttons, Ui.lp(Ui.WRAP, Ui.WRAP));
            return article;
        }

        // Assistant message card aligned with Web .sw-msg.assistant
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.roundedCorners(Ui.cardColor(this), Ui.border(this), this, 4, 12, 12, 12));
        card.setPadding(dp(11), dp(8), dp(11), dp(9));
        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        ImageView avatar = new ImageView(this);
        avatar.setImageDrawable(new SessionIcons(this, SPARKLES, Ui.accent(this), 12));
        avatar.setScaleType(ImageView.ScaleType.CENTER);
        avatar.setBackground(Ui.rounded(Ui.accentSoft(this), 0, this, 6));
        head.addView(avatar, Ui.margins(this, dp(20), dp(20), 0, 0, 6, 0));
        String speaker = run != null && !run.optString("platform_label").isEmpty()
                ? run.optString("platform_label")
                : getString(R.string.web_assistant);
        String model = block.item.optString("model");
        if (model.isEmpty() && run != null) model = run.optString("model");
        MessageHeader.addIdentity(head, speaker, model);
        String when = turnTime(block.item.optString("at"));
        if (!when.isEmpty()) {
            head.addView(Ui.label(this, when, 10.5f, Ui.faint(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));
        }
        head.addView(icon(COPY, getString(R.string.sw_copy), 13, () -> {
            copyText(text);
            if (text == null || text.length() <= MAX_CLIPBOARD_CHARS) toast(getString(android.R.string.copy));
        }), Ui.lp(dp(28), dp(26)));
        card.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if (block.item.optBoolean("markdown", true)) {
            card.addView(new SessionProse(this).render(text, block.item.optBoolean("streaming")));
        } else {
            TextView plain = Ui.body(this, text);
            plain.setTextSize(13.5f);
            plain.setTextIsSelectable(true);
            card.addView(plain);
        }
        article.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));
        return article;
    }

    static final int MAX_CLIPBOARD_CHARS = 180_000;

    void copyText(String text) {
        if (text == null) return;
        boolean truncated = text.length() > MAX_CLIPBOARD_CHARS;
        String payload = text;
        if (truncated) {
            int cut = Character.isHighSurrogate(text.charAt(MAX_CLIPBOARD_CHARS - 1))
                    ? MAX_CLIPBOARD_CHARS - 1 : MAX_CLIPBOARD_CHARS;
            payload = text.substring(0, cut) + "\n…[truncated]";
        }
        try {
            android.content.ClipboardManager clip = (android.content.ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
            if (clip != null) clip.setPrimaryClip(android.content.ClipData.newPlainText(getString(R.string.nav_runs), payload));
            if (truncated) toast(getString(R.string.output_truncated));
        } catch (RuntimeException ignored) { toast(getString(R.string.output_truncated)); }
    }

    private void renderImages(LinearLayout article,JSONArray images){
        if(images==null||images.length()==0)return;
        HorizontalScrollView scroller=new HorizontalScrollView(this);
        LinearLayout row=Ui.row(this);scroller.addView(row);article.addView(scroller,Ui.lp(Ui.WRAP,Ui.WRAP));
        for(int i=0;i<images.length();i++){
            String path=images.optString(i);
            if(path.isEmpty())continue;
            String name=path.substring(path.lastIndexOf('/')+1);
            String url=api.url("/api/agent-sessions/"+ArkClient.enc(id)+"/artifacts/download?path="+ArkClient.enc(path));
            ImageView thumb=new ImageView(this);thumb.setContentDescription(name);thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
            thumb.setBackground(Ui.rounded(Ui.codeBg(this),0,this,10));thumb.setClipToOutline(true);
            com.masteryip.arkstudio.ui.Images.load(this,api,session,url,240,thumb);
            Ui.clickable(thumb,v->{
                ImageView preview=new ImageView(this);preview.setMinimumHeight(dp(180));preview.setAdjustViewBounds(true);
                preview.setContentDescription(name);com.masteryip.arkstudio.ui.Images.load(this,api,session,url,1600,preview);
                new ArkDialogs.Platform(this).setTitle(name).setView(preview).setPositiveButton(android.R.string.ok,null).show();
            });
            row.addView(thumb,Ui.margins(this,dp(75),dp(68),3,0,0,4));
        }
    }

    private View permissionCard(JSONObject item) {
        LinearLayout card = Ui.card(this);
        card.addView(Ui.label(this, getString(R.string.permission_request), 14, Ui.warn(this), true));
        for (String key : new String[]{"tool", "description", "command", "path", "input"}) {
            if (item.isNull(key) || item.optString(key).isEmpty()) continue;
            TextView value = Ui.body(this, item.optString(key));
            value.setTextIsSelectable(true);
            card.addView(value);
        }
        String status = item.optString("status", item.optString("decision"));
        card.addView(Ui.small(this, Labels.of(this, status)));
        String request = item.optString("request_id");
        if ("pending".equals(status) && !request.isEmpty() && Transcript.isActive(run) && !session.isReadOnly()) {
            LinearLayout buttons = Ui.row(this);
            for (String decision : new String[]{"deny", "allow"}) {
                int label = decision.equals("allow") ? R.string.run_allow_once : R.string.run_deny;
                Button button = Ui.button(this, getString(label), false, decision.equals("deny"));
                button.setEnabled(!deciding.contains(request));
                button.setOnClickListener(v -> {
                    if (!deciding.add(request)) return;
                    for (int i = 0; i < buttons.getChildCount(); i++) buttons.getChildAt(i).setEnabled(false);
                    String path = "/api/agent-sessions/" + ArkClient.enc(id) + "/approvals/" + ArkClient.enc(request);
                    Async.run(this, Async.postKv(api, path, "decision", decision), ok -> {
                        deciding.remove(request);
                        toast(getString(R.string.run_request_decided));
                        signature = "";
                        reloadSoon();
                    }, error -> {
                        deciding.remove(request);
                        toastError(error);
                        signature = "";
                        reloadSoon();
                    });
                });
                buttons.addView(button, Ui.lp(0, Ui.WRAP, 1));
            }
            card.addView(buttons);
        }
        return card;
    }

    private static SessionIcons.Shape toolIconShape(String kind) {
        switch (kind == null ? "" : kind) {
            case "edit": return EDIT;
            case "search": return SEARCH;
            case "read": return FILE;
            default: return TERMINAL;
        }
    }

    private static String toolPreviewText(List<JSONObject> tools) {
        if (tools == null || tools.isEmpty()) return "";
        JSONObject last = tools.get(tools.size() - 1);
        String cmd = Transcript.toolCommand(last);
        if (!cmd.isEmpty()) {
            int nl = cmd.indexOf('\n');
            return "$ " + (nl < 0 ? cmd.trim() : cmd.substring(0, nl).trim());
        }
        List<String> paths = Transcript.toolPaths(last);
        if (!paths.isEmpty()) {
            String path = paths.get(0);
            int slash = path.lastIndexOf('/');
            return slash >= 0 && slash + 1 < path.length() ? path.substring(slash + 1) : path;
        }
        return Transcript.toolTitle(last);
    }

    private static String toolDuration(JSONObject tool) {
        long start = Fmt.parseIso(tool.optString("at"));
        long end = Fmt.parseIso(tool.optString("completed_at"));
        if (start <= 0 || end <= start) return "";
        long sec = Math.max(0, Math.round((end - start) / 1000.0));
        if (sec < 60) return sec + "s";
        long min = sec / 60;
        return min + "m " + (sec % 60) + "s";
    }

    private static String toolPatch(JSONObject tool) {
        Object raw = tool.opt("input");
        if (raw instanceof JSONObject) {
            String patch = ((JSONObject) raw).optString("patch");
            if (!patch.isEmpty()) return patch;
        }
        return "";
    }

    private HorizontalScrollView codeScrollBox(CharSequence text) {
        HorizontalScrollView scroller = new HorizontalScrollView(this);
        scroller.setHorizontalScrollBarEnabled(false);
        scroller.setBackground(Ui.rounded(Ui.codeBg(this), Ui.border(this), this, 7));
        TextView out = Ui.label(this, text, 11.5f, Ui.text(this), false);
        out.setTypeface(Typeface.MONOSPACE);
        out.setTextIsSelectable(true);
        out.setLineSpacing(0, 1.25f);
        out.setPadding(dp(9), dp(6), dp(9), dp(6));
        scroller.addView(out);
        return scroller;
    }

    private View toolsView(Transcript.Block block) {
        LinearLayout group = Ui.column(this);
        group.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 10));
        group.setPadding(dp(10), dp(5), dp(10), dp(5));
        group.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
        boolean open = expanded.contains(block.key);
        boolean running = false;
        boolean failed = false;
        String primaryKind = "command";
        for (JSONObject tool : block.items) {
            String st = tool.optString("status");
            if ("running".equals(st)) {
                running = true;
                primaryKind = Transcript.toolKind(tool);
            }
            if ("error".equals(st)) failed = true;
        }
        if (!running && !block.items.isEmpty()) {
            primaryKind = Transcript.toolKind(block.items.get(block.items.size() - 1));
        }
        if (running) {
            int runStroke = androidx.core.graphics.ColorUtils.setAlphaComponent(Ui.accent(this), Ui.isDark(this) ? 120 : 92);
            group.setBackground(Ui.rounded(Ui.cardColor(this), runStroke, this, 10));
        }

        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setMinimumHeight(dp(34));
        int badgeFg = failed ? Ui.danger(this) : running ? Ui.accent(this) : Ui.color(this, R.color.ark_link);
        int badgeBg = failed ? Ui.dangerSoft(this) : Ui.accentSoft(this);
        if (running) {
            android.widget.FrameLayout spinBox = new android.widget.FrameLayout(this);
            spinBox.setBackground(Ui.rounded(badgeBg, 0, this, 6));
            android.widget.ProgressBar spinner = new android.widget.ProgressBar(this);
            spinner.setIndeterminate(true);
            spinner.setIndeterminateTintList(android.content.res.ColorStateList.valueOf(badgeFg));
            spinBox.addView(spinner, new android.widget.FrameLayout.LayoutParams(dp(14), dp(14), Gravity.CENTER));
            header.addView(spinBox, Ui.margins(this, dp(22), dp(22), 0, 0, 8, 0));
        } else {
            ImageView badge = new ImageView(this);
            badge.setImageDrawable(new SessionIcons(this, toolIconShape(primaryKind), badgeFg, 13));
            badge.setScaleType(ImageView.ScaleType.CENTER);
            badge.setBackground(Ui.rounded(badgeBg, 0, this, 6));
            header.addView(badge, Ui.margins(this, dp(22), dp(22), 0, 0, 8, 0));
        }

        LinearLayout titles = Ui.column(this);
        String rawSummary = Transcript.toolSummary(block.items);
        String summary = "1 command".equals(rawSummary) ? getString(R.string.sw_command) : rawSummary;
        int titleColor = failed ? Ui.danger(this) : running ? Ui.accent(this) : Ui.text(this);
        titles.addView(Ui.oneLine(Ui.mediumLabel(this, summary, 12.5f, titleColor)));
        String preview = toolPreviewText(block.items);
        if (!preview.isEmpty()) {
            TextView prev = Ui.oneLine(Ui.label(this, preview, 11, Ui.muted(this), false));
            prev.setTypeface(Typeface.MONOSPACE);
            titles.addView(prev);
        }
        header.addView(titles, Ui.lp(0, Ui.WRAP, 1));

        if (running) {
            LinearLayout runChip = Ui.row(this);
            runChip.setGravity(Gravity.CENTER_VERTICAL);
            runChip.setBackground(Ui.rounded(Ui.accentSoft(this), 0, this, 999));
            runChip.setPadding(dp(7), dp(3), dp(7), dp(3));
            runChip.addView(buildPulseDots(Ui.accent(this), 3), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
            runChip.addView(Ui.mediumLabel(this, getString(R.string.run_running), 10.5f, Ui.accent(this)));
            header.addView(runChip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
        } else if (failed) {
            header.addView(Ui.chip(this, getString(R.string.run_errored), Ui.danger(this), Ui.dangerSoft(this)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
        }
        header.addView(Ui.small(this, open ? "▾" : "▸"));
        Ui.clickable(header, v -> toggle(block.key));
        group.addView(header);
        if (running) {
            group.addView(buildRunningScanBar(Ui.accent(this)),
                    Ui.margins(this, Ui.MATCH, dp(2), 0, 3, 0, 2));
        }
        if (!open) return group;

        for (JSONObject tool : block.items) {
            group.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, Math.max(1, dp(1) / 2), 0, 4, 0, 4));
            String key = block.key + "/" + tool.optString("id");
            boolean toolOpen = block.items.size() == 1 ? !expanded.contains(key) : expanded.contains(key);
            String status = tool.optString("status");
            boolean isErr = "error".equals(status);
            boolean isRun = "running".equals(status);
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(0, dp(3), 0, dp(3));
            TextView mark = Ui.label(this, isErr ? "✕" : isRun ? "…" : "✓", 12,
                    isErr ? Ui.danger(this) : isRun ? Ui.accent(this) : Ui.ok(this), true);
            row.addView(mark, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            TextView title = Ui.oneLine(Ui.label(this, Transcript.toolTitle(tool), 12,
                    isErr ? Ui.danger(this) : Ui.text(this), true));
            title.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
            row.addView(title, Ui.lp(0, Ui.WRAP, 1));
            String dur = toolDuration(tool);
            if (!dur.isEmpty()) {
                row.addView(Ui.label(this, dur, 10.5f, Ui.faint(this), false),
                        Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
            }
            row.addView(Ui.small(this, toolOpen ? "▾" : "▸"));
            Ui.clickable(row, v -> toggle(key));
            group.addView(row);

            if (toolOpen) {
                String patch = toolPatch(tool);
                if (!patch.isEmpty()) {
                    group.addView(codeScrollBox(SessionCode.highlightDiff(this, patch)),
                            Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 4));
                }
                String output = Transcript.outputText(tool);
                if (output.length() > MAX_OUTPUT) {
                    output = output.substring(0, MAX_OUTPUT) + "\n… " + getString(R.string.output_truncated);
                }
                if (output.isEmpty()) output = getString(R.string.no_output);
                CharSequence renderedOut = SessionCode.looksLikeDiff(output)
                        ? SessionCode.highlightDiff(this, output)
                        : output;
                group.addView(codeScrollBox(renderedOut), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 4));

                LinearLayout extras = Ui.row(this);
                for (int i = 1; i <= tool.optInt("images"); i++) {
                    int index = i;
                    Ui.IconButton image = Ui.iconButton(this, R.drawable.ic_web_overview,
                            getString(R.string.session_tool_image, index),
                            getString(R.string.session_tool_image, index), false, false);
                    image.setOnClickListener(v -> controls.toolImage(tool.optString("id"), index, thread.agent()));
                    extras.addView(image, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 2, 6, 2));
                }
                if (SessionThread.agentTool(tool) && thread.agent().isEmpty()) {
                    Ui.IconButton agent = Ui.iconButton(this, R.drawable.ic_web_external,
                            getString(R.string.run_subagents),
                            getString(R.string.run_subagents), false, false);
                    agent.setOnClickListener(v -> selectAgent(tool.optString("id")));
                    extras.addView(agent, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 2, 6, 2));
                }
                if (output.length() >= MAX_OUTPUT || tool.optBoolean("output_truncated") || tool.optBoolean("output_preview")) {
                    Ui.IconButton full = Ui.iconButton(this, R.drawable.ic_web_external,
                            getString(R.string.session_full_tool),
                            getString(R.string.session_full_tool), false, false);
                    full.setOnClickListener(v -> controls.fullTool(tool.optString("id"), thread.agent()));
                    extras.addView(full, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 2, 6, 2));
                }
                if (extras.getChildCount() > 0) {
                    HorizontalScrollView extraScroll = new HorizontalScrollView(this);
                    extraScroll.setHorizontalScrollBarEnabled(false);
                    extraScroll.addView(extras);
                    group.addView(extraScroll);
                }
            }
        }
        return group;
    }

    private void toggle(String key) {
        if (!expanded.remove(key)) expanded.add(key);
        signature = "";
        if (scrollController != null) scrollController.markUserToggle();
        if (lastTranscript != null) render(lastTranscript);
    }

    private void reloadSoon() {
        Async.main().removeCallbacks(poller);
        Async.main().post(poller);
    }

    private void action(int label, Runnable listener) {
        Button button = Ui.button(this, getString(label), false, false);
        button.setOnClickListener(Async.click(listener));
        content.addView(button);
    }

    void saveDraft() {
        android.content.SharedPreferences.Editor edit = drafts.edit();
        String text = composer.getText().toString();
        if (text.isEmpty()) edit.remove(draftKey); else edit.putString(draftKey, text);
        String context = controls.saved();
        if ("[]".equals(context)) edit.remove(draftKey + "/context"); else edit.putString(draftKey + "/context", context);
        edit.apply();
    }

    void updateAttachments() {
        attachmentChips.removeAllViews();
        for(int i=0;i<controls.count();i++){
            int index=i;
            TextView chip=Ui.oneLine(Ui.chip(this,controls.attachmentLabel(i)+"  ×", Ui.text(this), Ui.accentSoft(this)));
            chip.setContentDescription(getString(R.string.session_remove)+" · "+controls.attachmentLabel(i));
            Ui.clickable(chip,v->controls.removeAttachment(index));
            attachmentChips.addView(chip,Ui.lp(Ui.WRAP,Ui.WRAP));
        }
        paintSend();
        attach.setContentDescription(getString(R.string.session_attach) + " · " + controls.count());
        saveDraft();
    }

    void selectAgent(String item) {
        thread.select(item);
        lastTranscript = null;
        signature = "";
        expanded.clear();
        if (scrollController != null) scrollController.resetToBottom();
        showLoading();
        reload();
    }

    private static final int SAVE_SESSION_FILE = 839;
    private String pendingDownload;
    boolean rawMode() { return raw != null && raw.open(); }
    void onRawModeChanged(boolean open) {
        if (scrollController != null) scrollController.onRawModeChanged(open);
    }
    void toggleRaw() {
        if (rawMode()) raw.close(); else if (raw != null) raw.show();
    }

    void saveSessionFile(String path, String name) {
        pendingDownload = path;
        Intent dest = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE, name);
        startActivityForResult(dest, SAVE_SESSION_FILE);
    }

    @Override public void onBackPressed() {
        if (rawMode()) { raw.close(); return; }
        if (!thread.agent().isEmpty()) selectAgent(""); else super.onBackPressed();
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == SessionRawLog.SAVE && raw != null) {
            raw.save(result == RESULT_OK && data != null ? data.getData() : null);
            return;
        }
        if (request == SAVE_SESSION_FILE) {
            String path = pendingDownload;
            pendingDownload = null;
            if (result == RESULT_OK && path != null && data != null && data.getData() != null) {
                android.net.Uri target = data.getData();
                Async.run(this, () -> {
                    WorkspaceFilesActivity.copyDocument(this, api, path, target);
                    return true;
                }, Async.toastDone(this, R.string.run_file_saved), this);
            }
            return;
        }
        if (controls != null) controls.imageResult(request, result, data);
    }

    void applyOptions(JSONObject latest, JSONObject body) throws org.json.JSONException {
        options.apply(latest, body);
    }

    void optionsChanged() {
        updateModelChip();
    }

    private void updateModelChip() {
        if (run == null || modelButton == null) return;
        boolean pending = options.hasPendingChanges(run);
        int tint = pending ? Ui.accent(this) : Ui.muted(this);
        modelButton.setText(options.modelLabel(run));
        modelButton.setTextColor(tint);
        modelButton.setCompoundDrawables(new SessionIcons(this, SPARKLES, tint, 15), null, null, null);
    }

    private void sendMessage() {
        String text = composer.getText().toString().trim();
        if (sending || run == null || session.isReadOnly() || !thread.agent().isEmpty()
                || (text.isEmpty() && controls.count() == 0)) return;
        priorUserMessages.clear();
        for (JSONObject item : SessionThread.objects(rootTranscript == null ? null : rootTranscript.optJSONArray("items")))
            if ("user".equals(item.optString("role"))) priorUserMessages.add(item.optString("id"));
        sending = true;
        attach.setEnabled(false);
        send.setEnabled(false);
        if (composer.hasFocus() && composer.getParent() instanceof View) {
            ((View) composer.getParent()).requestFocus();
        }
        if (scrollController != null) scrollController.onMessageSent(); if (recentImages != null) recentImages.onMessageSent();
        composer.setEnabled(false);
        Async.run(this, () -> controls.send(text), result -> {
            sending = false;
            attach.setEnabled(true);
            controls.clear();
            if (scrollController != null) scrollController.onMessageSent(); if (recentImages != null) recentImages.onMessageSent();
            composer.setEnabled(true);
            send.setEnabled(true);
            composer.setText("");
            updateAttachments();
            JSONObject steer = result.optJSONObject("steer");
            if (steer == null) options.clearPending();
            sentText = "";
            if (steer == null || "delivered".equals(steer.optString("status"))) {
                sentText = text;
                String state = steer == null ? getString(R.string.continued) : Labels.of(this, steer.optString("status"));
                acceptedMessage.setText(state + " · " + text);
            }
            acceptedMessage.setVisibility(sentText.isEmpty() ? View.GONE : View.VISIBLE);
            JSONObject updated = result.optJSONObject("session");
            if (updated != null && lastTranscript != null) { run = updated; render(lastTranscript); }
            toast(steer != null ? getString(R.string.steer_status, Labels.of(this, steer.optString("status")))
                    : getString(R.string.continued));
            reloadSoon();
        }, error -> {
            sending = false;
            attach.setEnabled(true);
            composer.setEnabled(true);
            paintSend();
            toastError(error);
            reloadSoon();
        });
    }

    private void confirmStop() {
        new ArkDialogs.Platform(this)
                .setTitle(R.string.stop_run)
                .setMessage(R.string.stop_run_message)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.stop, (d, w) -> call(
                        Async.post(api, "/api/agent-sessions/" + ArkClient.enc(id) + "/stop", null),
                        result -> {
                            toast(getString(R.string.stopping));
                            reloadSoon();
                        }))
                .show();
    }
}
