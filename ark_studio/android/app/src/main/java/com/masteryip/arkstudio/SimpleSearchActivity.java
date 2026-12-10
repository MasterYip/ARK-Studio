/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;

import android.animation.Animator;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.Editable;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.text.style.ForegroundColorSpan;
import android.text.style.StyleSpan;
import android.view.Gravity;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.search.AiSearchHelper;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.ShimmerSkeletonView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.Future;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Standalone Zhihu-inspired Search &amp; AI Search screen (T-0273 R39):
 * <ul>
 *   <li>Landing view: top Search Card with {@code AI 搜索} toggle, recent search history,
 *       Assistant-generated {@code 猜你想搜} 2-column grid (cached + refreshable), and
 *       {@code 大家都在搜} workspace hot list.</li>
 *   <li>Results view: {@code 综合 / AI 搜索 / 节点} tabs combining streaming AI Assistant summary
 *       on top (collapsible preview with {@code ⌄}) and cross-project global node search results
 *       with keyword highlighting below.</li>
 * </ul>
 */
public final class SimpleSearchActivity extends BaseActivity {
    private static final String EXTRA_QUERY = "query";
    private static final String EXTRA_HINT = "hint";
    private static final String PREFS = "simple_search_prefs";
    private static final String KEY_AI_ENABLED = "ai_enabled";
    private static final String KEY_HISTORY = "history_";
    private static final String KEY_AI_GUESS = "ai_guess_";
    private static final String KEY_AI_GUESS_AT = "ai_guess_at_";
    private static final long AI_GUESS_TTL_MS = 30L * 60L * 1000L;
    private static final int MAX_HISTORY = 8;

    private static final int RESULT_TAB_ALL = 0;
    private static final int RESULT_TAB_AI = 1;
    private static final int RESULT_TAB_NODES = 2;

    static Intent intent(Context c, String initialQuery, String placeholderHint) {
        Intent in = new Intent(c, SimpleSearchActivity.class);
        if (initialQuery != null && !initialQuery.trim().isEmpty()) {
            in.putExtra(EXTRA_QUERY, initialQuery.trim());
        }
        if (placeholderHint != null && !placeholderHint.trim().isEmpty()) {
            in.putExtra(EXTRA_HINT, placeholderHint.trim());
        }
        return in;
    }

    /** Returns the top "猜你想搜" suggestion for the Home top search capsule placeholder. */
    static String homeSearchHint(Context c, AccountSession session, List<SimpleFeedModel.FeedItem> items) {
        if (c != null && session != null) {
            SharedPreferences p = c.getSharedPreferences(PREFS, MODE_PRIVATE);
            String raw = p.getString(KEY_AI_GUESS + scopeKey(session), "");
            if (raw != null && !raw.isEmpty()) {
                try {
                    JSONArray arr = new JSONArray(raw);
                    if (arr.length() > 0) {
                        String first = arr.optString(0, "").trim();
                        if (!first.isEmpty()) return first;
                    }
                } catch (Exception ignored) {}
            }
        }
        if (items != null && !items.isEmpty()) {
            List<SimpleFeedModel.FeedItem> copy = new ArrayList<>();
            for (SimpleFeedModel.FeedItem it : items) {
                if (it != null && it.isReviewable() && !it.title.isEmpty()) copy.add(it);
            }
            if (!copy.isEmpty()) {
                SimpleFeedModel.sortForHotList(copy, System.currentTimeMillis());
                String t = copy.get(0).title.trim();
                if (t.length() > 18) return t.substring(0, 17).trim() + "…";
                return t;
            }
        }
        return c == null ? "" : c.getString(R.string.simple_search_hint);
    }

    private static String scopeKey(AccountSession s) {
        if (s == null) return "anon";
        return Integer.toHexString((s.serverUrl + "|" + s.user).hashCode());
    }

    private LinearLayout headerHost;
    private LinearLayout bodyHost;
    private ScrollView bodyScroll;
    private LinearLayout aiCardSlot, nodeListSlot;
    private View aiSlotGap;
    private SimpleSearchAiCard.Holder aiCardHolder;
    private EditText activeInput;
    private boolean showingResults = false;
    private boolean aiSearchEnabled = true;
    private boolean guessHidden = false;
    private boolean guessLoading = false;
    private int activeResultTab = RESULT_TAB_ALL;

    private String currentQuery = "";
    private String placeholderHint = "";
    private List<SimpleFeedModel.FeedItem> localItems = Collections.emptyList();
    private List<SimpleFeedModel.ProjectOption> localProjects = Collections.emptyList();
    private List<String> aiGuessList = new ArrayList<>();
    private List<String> localGuessList = new ArrayList<>();

    // Search results state
    private int searchGen = 0;
    private boolean nodesLoading = false;
    private List<SimpleFeedModel.FeedItem> nodeResults = Collections.emptyList();

    // Streaming AI Search state (T-0497 0-round fast mode)
    private static final long AI_REPAINT_THROTTLE_MS = 45L;
    private static final long AI_ELAPSED_TICK_MS = 200L;
    private int aiGen = 0;
    private boolean aiStarted = false;
    private boolean aiStreaming = false;
    private boolean aiStopped = false;
    private boolean aiExpanded = false;
    private boolean aiToolsExpanded = false;
    private long aiStartedAtMs = 0L;
    private long aiElapsedMs = 0L;
    private TextView aiElapsedView;
    private Future<?> aiStreamFuture;
    private volatile ArkClient.StreamCancelHandle aiCancelHandle;
    private final StringBuilder aiAnswer = new StringBuilder();
    private String aiPhase = "";
    private String aiError = "";
    private final LinkedHashMap<String, JSONObject> aiTools = new LinkedHashMap<>();
    private boolean aiPaintQueued, uiPaused, aiPaintDirty;
    private final Runnable aiPaintTask = () -> {
        aiPaintQueued = false;
        if (!showingResults || isFinishing() || isDestroyed()) return;
        if (uiPaused) {
            aiPaintDirty = true;
            return;
        }
        updateAiCardSlot();
    };
    private final Runnable aiElapsedTask = new Runnable() {
        @Override public void run() {
            if (uiPaused || !aiStreaming || aiStartedAtMs <= 0L || isFinishing() || isDestroyed()) return;
            long elapsed = Math.max(0L, SystemClock.elapsedRealtime() - aiStartedAtMs);
            aiElapsedMs = elapsed;
            if (aiElapsedView != null) {
                String txt = AiSearchHelper.formatElapsed(elapsed);
                aiElapsedView.setText(txt);
                aiElapsedView.setVisibility(txt.isEmpty() ? View.GONE : View.VISIBLE);
            }
            Async.main().postDelayed(this, AI_ELAPSED_TICK_MS);
        }
    };

    private final List<Animator> liveAnimators = new ArrayList<>();

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        SimpleFeedCache.init(this);
        buildFrame("", true);
        setSimpleTopBarVisible(false);
        if (refresher != null) refresher.setEnabled(false);

        applyZhihuChrome();

        SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        aiSearchEnabled = prefs.getBoolean(KEY_AI_ENABLED, true);
        placeholderHint = getIntent().getStringExtra(EXTRA_HINT);
        if (placeholderHint == null) placeholderHint = "";

        // Build clean custom layout inside stage (sticky header + scrollable body)
        LinearLayout shell = Ui.column(this);
        shell.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        headerHost = Ui.column(this);
        headerHost.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        shell.addView(headerHost, Ui.lp(Ui.MATCH, Ui.WRAP));

        bodyScroll = new ScrollView(this);
        bodyScroll.setFillViewport(true);
        bodyScroll.setClipToPadding(false);
        bodyHost = Ui.column(this);
        bodyHost.setPadding(0, 0, 0, dp(36));
        bodyScroll.addView(bodyHost, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        shell.addView(bodyScroll, Ui.lp(Ui.MATCH, 0, 1f));

        stage.removeAllViews();
        stage.addView(shell, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        seedLocalFeed();
        loadCachedAiGuesses();

        String initialQuery = getIntent().getStringExtra(EXTRA_QUERY);
        if (initialQuery != null && !initialQuery.trim().isEmpty()) {
            submitSearch(initialQuery.trim(), true);
        } else {
            enterLandingMode(true);
        }
    }

    private static final java.util.concurrent.ExecutorService AI_STREAM_POOL =
            java.util.concurrent.Executors.newFixedThreadPool(2, r -> {
                Thread t = new Thread(r, "ark-ai-search-stream");
                t.setDaemon(true);
                return t;
            });

    @Override
    protected void onPause() {
        super.onPause();
        uiPaused = true;
        stopLiveAnimations();
        aiPaintQueued = false;
        Async.main().removeCallbacks(aiPaintTask);
        Async.main().removeCallbacks(aiElapsedTask);
    }

    @Override
    protected void onResume() {
        super.onResume();
        uiPaused = false;
        if (showingResults && (aiStreaming || aiPaintDirty)) {
            aiPaintDirty = false;
            updateAiCardSlot();
            if (aiStreaming) {
                Async.main().removeCallbacks(aiElapsedTask);
                Async.main().postDelayed(aiElapsedTask, AI_ELAPSED_TICK_MS);
            }
        }
    }

    @Override
    protected void onDestroy() {
        stopLiveAnimations();
        cancelAiStreamInternal();
        super.onDestroy();
    }

    @Override
    protected void reload() {
        doneRefreshing();
        if (showingResults && !currentQuery.isEmpty()) {
            runGlobalNodeSearch(currentQuery);
        }
    }

    @Override
    public void onBackPressed() {
        if (showingResults) {
            enterLandingMode(false);
            return;
        }
        super.onBackPressed();
    }

    private int dp(float v) {
        return Ui.dp(this, v);
    }

    private void applyZhihuChrome() {
        int chrome = ZhihuReviewCardView.zhihuChrome(this);
        getWindow().setStatusBarColor(chrome);
        getWindow().setNavigationBarColor(chrome);
        WindowInsetsControllerCompat bars =
                WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }
    }

    private void seedLocalFeed() {
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(session);
        if (snap != null && (snap.board != null || snap.boot != null)) {
            localItems = SimpleFeedPage.mergeBoardAndBootstrap(
                    snap.board, snap.boot, session.projectId, session.projectName);
            localProjects = snap.board != null
                    ? SimpleFeedModel.extractPendingProjects(snap.board, localItems)
                    : SimpleFeedModel.extractPendingProjects(null, localItems);
        }
        localGuessList = buildLocalSuggestions(localItems, localProjects);
        if (placeholderHint.isEmpty()) {
            placeholderHint = homeSearchHint(this, session, localItems);
        }
    }

    private List<String> buildLocalSuggestions(
            List<SimpleFeedModel.FeedItem> items,
            List<SimpleFeedModel.ProjectOption> projects) {
        LinkedHashSet<String> out = new LinkedHashSet<>();
        List<SimpleFeedModel.FeedItem> sorted = new ArrayList<>();
        for (SimpleFeedModel.FeedItem it : items) {
            if (it != null && it.isReviewable() && !it.title.isEmpty()) sorted.add(it);
        }
        SimpleFeedModel.sortForHotList(sorted, System.currentTimeMillis());
        for (SimpleFeedModel.FeedItem it : sorted) {
            String t = shortenSuggestion(it.title);
            if (!t.isEmpty()) out.add(t);
            if (out.size() >= 6) break;
        }
        for (SimpleFeedModel.ProjectOption p : projects) {
            if (out.size() >= 6) break;
            if (p != null && !p.name.isEmpty()) out.add(p.name);
        }
        return new ArrayList<>(out);
    }

    private static String shortenSuggestion(String raw) {
        if (raw == null) return "";
        String s = raw.replaceAll("\\s+", " ").trim();
        if (s.isEmpty()) return "";
        if (s.length() > 16) return s.substring(0, 15).trim() + "…";
        return s;
    }

    private void loadCachedAiGuesses() {
        SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        String raw = prefs.getString(KEY_AI_GUESS + scopeKey(session), "");
        if (raw == null || raw.isEmpty()) return;
        try {
            JSONArray arr = new JSONArray(raw);
            List<String> list = new ArrayList<>();
            for (int i = 0; i < arr.length(); i++) {
                String s = arr.optString(i, "").trim();
                if (!s.isEmpty()) list.add(s);
            }
            if (!list.isEmpty()) {
                aiGuessList = list;
                if (placeholderHint.isEmpty() || placeholderHint.equals(getString(R.string.simple_search_hint))) {
                    placeholderHint = list.get(0);
                }
            }
        } catch (Exception ignored) {}
    }

    private void saveCachedAiGuesses(List<String> list) {
        if (list == null || list.isEmpty()) return;
        JSONArray arr = new JSONArray();
        for (String s : list) arr.put(s);
        getSharedPreferences(PREFS, MODE_PRIVATE).edit()
                .putString(KEY_AI_GUESS + scopeKey(session), arr.toString())
                .putLong(KEY_AI_GUESS_AT + scopeKey(session), System.currentTimeMillis())
                .apply();
    }

    private void maybeAutoFetchAiGuesses() {
        if (session == null || session.isReadOnly() || api == null) return;
        SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        long lastAt = prefs.getLong(KEY_AI_GUESS_AT + scopeKey(session), 0L);
        if (aiGuessList.isEmpty() || (System.currentTimeMillis() - lastAt) > AI_GUESS_TTL_MS) {
            fetchAiGuessesFromAssistant(false);
        }
    }

    /** Asks the ARK Assistant for 6 crisp "猜你想搜" search queries tailored to the active workspace. */
    private void fetchAiGuessesFromAssistant(boolean userInitiated) {
        if (guessLoading || api == null || session == null || session.isReadOnly()) {
            if (userInitiated && !localGuessList.isEmpty()) {
                Collections.shuffle(localGuessList);
                if (!showingResults) paintLandingBody();
            }
            return;
        }
        guessLoading = true;
        if (!showingResults) paintLandingBody();

        StringBuilder ctx = new StringBuilder();
        int count = 0;
        for (SimpleFeedModel.FeedItem it : localItems) {
            if (it == null || !it.isReviewable()) continue;
            ctx.append("- [").append(it.projectName).append("] ").append(it.title).append("\n");
            if (++count >= 12) break;
        }
        final String prompt = "请根据当前工作台的近期任务和项目进展，生成 6 条简短的「猜你想搜」搜索关键词/短句（每条 4~14 个字，每行一条，不要编号、不要解释、不要 markdown 符号）：\n"
                + ctx;
        final ArkClient client = api.copyWithTimeouts(6000, 30000);
        SimpleFeedCache.submit(() -> {
            StringBuilder rawText = new StringBuilder();
            try {
                JSONObject res = client.chatStream(
                        new JSONObject().put("message", prompt).put("ephemeral", true),
                        ev -> {
                            if ("content".equals(ev.optString("type"))) {
                                rawText.append(ev.optString("text", ""));
                            }
                        });
                if (rawText.length() == 0 && res != null) {
                    JSONObject asst = res.optJSONObject("assistant");
                    if (asst != null) rawText.append(asst.optString("content", ""));
                }
            } catch (Exception ignored) {}
            List<String> parsed = parseSuggestionLines(rawText.toString());
            runOnUiThread(() -> {
                guessLoading = false;
                if (isFinishing() || isDestroyed()) return;
                if (!parsed.isEmpty()) {
                    aiGuessList = parsed;
                    saveCachedAiGuesses(parsed);
                    if (activeInput != null && activeInput.getText().toString().trim().isEmpty()) {
                        placeholderHint = parsed.get(0);
                        activeInput.setHint(placeholderHint);
                    }
                } else if (userInitiated && !localGuessList.isEmpty()) {
                    Collections.shuffle(localGuessList);
                }
                if (!showingResults) paintLandingBody();
            });
            return null;
        });
    }

    private static List<String> parseSuggestionLines(String text) {
        List<String> out = new ArrayList<>();
        if (text == null || text.trim().isEmpty()) return out;
        String[] lines = text.split("\\r?\\n");
        LinkedHashSet<String> seen = new LinkedHashSet<>();
        for (String line : lines) {
            String s = line.trim()
                    .replaceFirst("^[-*•·\\d]+[.)、:\\s]+", "")
                    .replaceAll("[`*_#\\[\\]\"“”]", "")
                    .trim();
            if (s.length() < 2 || s.length() > 28) continue;
            if (s.contains("以下是") || s.contains("猜你想搜") || s.endsWith("：") || s.endsWith(":")) continue;
            if (seen.add(s)) out.add(s);
            if (out.size() >= 6) break;
        }
        return out;
    }

    // --------------------------------------------------------- Search History

    private List<String> loadHistory() {
        List<String> out = new ArrayList<>();
        String raw = getSharedPreferences(PREFS, MODE_PRIVATE)
                .getString(KEY_HISTORY + scopeKey(session), "");
        if (raw == null || raw.isEmpty()) return out;
        try {
            JSONArray arr = new JSONArray(raw);
            for (int i = 0; i < arr.length(); i++) {
                String s = arr.optString(i, "").trim();
                if (!s.isEmpty()) out.add(s);
            }
        } catch (Exception ignored) {}
        return out;
    }

    private void recordHistory(String query) {
        String q = query == null ? "" : query.trim();
        if (q.isEmpty()) return;
        List<String> list = loadHistory();
        list.remove(q);
        list.add(0, q);
        if (list.size() > MAX_HISTORY) list = list.subList(0, MAX_HISTORY);
        JSONArray arr = new JSONArray();
        for (String s : list) arr.put(s);
        getSharedPreferences(PREFS, MODE_PRIVATE).edit()
                .putString(KEY_HISTORY + scopeKey(session), arr.toString())
                .apply();
    }

    private void clearHistory() {
        getSharedPreferences(PREFS, MODE_PRIVATE).edit()
                .remove(KEY_HISTORY + scopeKey(session))
                .apply();
        if (!showingResults) paintLandingBody();
    }

    // --------------------------------------------------------- Landing Mode (Screenshot 1)

    private void enterLandingMode(boolean showKeyboard) {
        showingResults = false;
        cancelAiStreamInternal();
        searchGen++;
        stopLiveAnimations();
        paintLandingHeader(showKeyboard);
        paintLandingBody();
    }

    private void paintLandingHeader(boolean showKeyboard) {
        headerHost.removeAllViews();
        headerHost.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        headerHost.setPadding(dp(12), dp(8), dp(12), dp(10));

        // Zhihu Screenshot 1 rounded top search card
        LinearLayout card = Ui.column(this);
        GradientDrawable cardBg = new GradientDrawable();
        cardBg.setColor(Ui.isDark(this) ? Ui.color(this, R.color.ark_input) : ZhihuReviewCardView.zhihuSurface(this));
        cardBg.setCornerRadius(dp(16));
        cardBg.setStroke(Math.max(1, dp(1)), Ui.border(this));
        card.setBackground(cardBg);
        card.setPadding(dp(8), dp(8), dp(10), dp(10));

        // Row 1: < back + EditText
        LinearLayout topRow = Ui.row(this);
        topRow.setGravity(Gravity.CENTER_VERTICAL);

        ImageView back = new ImageView(this);
        back.setImageResource(R.drawable.ic_web_back);
        back.setColorFilter(ZhihuReviewCardView.zhihuTitle(this));
        back.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        back.setPadding(dp(6), dp(6), dp(6), dp(6));
        Ui.clickable(back, v -> finish());
        topRow.addView(back, Ui.margins(this, dp(34), dp(34), 0, 0, 4, 0));

        EditText input = new EditText(this);
        input.setBackground(null);
        input.setTextSize(15.5f);
        input.setMaxLines(2);
        input.setPadding(0, dp(2), 0, dp(2));
        input.setGravity(Gravity.CENTER_VERTICAL);
        input.setIncludeFontPadding(false);
        input.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
        input.setHintTextColor(ZhihuReviewCardView.zhihuMuted(this));
        input.setHint(placeholderHint.isEmpty() ? getString(R.string.simple_search_hint) : placeholderHint);
        input.setText(currentQuery);
        input.setSelection(input.getText().length());
        input.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        input.setSingleLine(true);
        input.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_SEARCH) {
                triggerSearchFromInput();
                return true;
            }
            return false;
        });
        activeInput = input;
        topRow.addView(input, Ui.lp(0, Ui.WRAP, 1f));

        TextView clearBtn = Ui.label(this, "×", 18f, ZhihuReviewCardView.zhihuMuted(this), true);
        clearBtn.setGravity(Gravity.CENTER);
        clearBtn.setPadding(dp(8), dp(2), dp(6), dp(2));
        clearBtn.setVisibility(currentQuery.isEmpty() ? View.GONE : View.VISIBLE);
        Ui.clickable(clearBtn, v -> {
            input.setText("");
            currentQuery = "";
        });
        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int st, int c, int a) {}
            @Override public void afterTextChanged(Editable s) {}
            @Override public void onTextChanged(CharSequence s, int st, int b, int c) {
                clearBtn.setVisibility(s == null || s.length() == 0 ? View.GONE : View.VISIBLE);
            }
        });
        topRow.addView(clearBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(topRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Row 2: [✦ AI 搜索 toggle] ... [搜索 blue pill]
        LinearLayout bottomRow = Ui.row(this);
        bottomRow.setGravity(Gravity.CENTER_VERTICAL);
        bottomRow.setPadding(dp(8), 0, 0, 0);

        bottomRow.addView(buildAiTogglePill(), Ui.lp(Ui.WRAP, Ui.WRAP));
        bottomRow.addView(new View(this), Ui.lp(0, 1, 1f));

        TextView searchBtn = Ui.oneLine(Ui.label(this, getString(R.string.simple_search_btn),
                14f, Color.WHITE, true));
        searchBtn.setGravity(Gravity.CENTER);
        searchBtn.setBackground(Ui.rounded(Ui.primaryBtn(this), 0, this, 999));
        searchBtn.setPadding(dp(20), dp(7), dp(20), dp(7));
        Ui.clickable(searchBtn, v -> triggerSearchFromInput());
        bottomRow.addView(searchBtn, Ui.lp(Ui.WRAP, Ui.WRAP));

        card.addView(bottomRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        headerHost.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (showKeyboard) {
            input.post(() -> {
                input.requestFocus();
                InputMethodManager im = (InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
                if (im != null) im.showSoftInput(input, InputMethodManager.SHOW_IMPLICIT);
            });
        }
    }

    private View buildAiTogglePill() {
        LinearLayout pill = Ui.row(this);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        pill.setBackground(Ui.rounded(
                aiSearchEnabled
                        ? ColorUtils.setAlphaComponent(0xFF7C3AED, Ui.isDark(this) ? 48 : 24)
                        : ZhihuReviewCardView.zhihuPillBg(this),
                aiSearchEnabled ? ColorUtils.setAlphaComponent(0xFF7C3AED, 110) : 0,
                this, 999));
        pill.setPadding(dp(10), dp(6), dp(8), dp(6));

        ImageView star = new ImageView(this);
        star.setImageDrawable(new SessionIcons(this, SPARKLES,
                aiSearchEnabled ? 0xFFA78BFA : ZhihuReviewCardView.zhihuMuted(this), 15));
        pill.addView(star, Ui.margins(this, dp(16), dp(16), 0, 0, 5, 0));

        TextView lbl = Ui.oneLine(Ui.mediumLabel(this, getString(R.string.simple_search_ai_label), 13f,
                aiSearchEnabled ? ZhihuReviewCardView.zhihuTitle(this) : ZhihuReviewCardView.zhihuMuted(this)));
        pill.addView(lbl, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        // Compact iOS/Zhihu switch track
        FrameLayout track = new FrameLayout(this);
        track.setBackground(Ui.rounded(
                aiSearchEnabled ? Ui.primaryBtn(this) : ColorUtils.setAlphaComponent(ZhihuReviewCardView.zhihuMuted(this), 90),
                0, this, 999));
        View thumb = new View(this);
        GradientDrawable thumbBg = new GradientDrawable();
        thumbBg.setShape(GradientDrawable.OVAL);
        thumbBg.setColor(Color.WHITE);
        thumb.setBackground(thumbBg);
        FrameLayout.LayoutParams tlp = new FrameLayout.LayoutParams(
                dp(13), dp(13), Gravity.CENTER_VERTICAL | (aiSearchEnabled ? Gravity.END : Gravity.START));
        tlp.setMargins(dp(2), 0, dp(2), 0);
        track.addView(thumb, tlp);
        pill.addView(track, Ui.lp(dp(30), dp(17)));

        Ui.clickable(pill, v -> {
            if (activeInput != null && activeInput.getText() != null) {
                currentQuery = activeInput.getText().toString();
            }
            aiSearchEnabled = !aiSearchEnabled;
            getSharedPreferences(PREFS, MODE_PRIVATE).edit().putBoolean(KEY_AI_ENABLED, aiSearchEnabled).apply();
            paintLandingHeader(false);
        });
        return pill;
    }

    private void paintLandingBody() {
        aiCardSlot = null;
        aiSlotGap = null;
        nodeListSlot = null;
        aiCardHolder = null;
        bodyHost.removeAllViews();
        bodyHost.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        bodyScroll.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));

        // 1. Recent Search History (2-column compact row)
        List<String> history = loadHistory();
        if (!history.isEmpty()) {
            LinearLayout histHead = Ui.row(this);
            histHead.setGravity(Gravity.CENTER_VERTICAL);
            histHead.setPadding(dp(16), dp(6), dp(16), dp(4));
            histHead.addView(Ui.mediumLabel(this, getString(R.string.simple_search_history_title),
                    12.5f, ZhihuReviewCardView.zhihuMuted(this)), Ui.lp(0, Ui.WRAP, 1f));
            TextView clearHist = Ui.mediumLabel(this, getString(R.string.simple_search_history_clear),
                    12f, ZhihuReviewCardView.zhihuMuted(this));
            clearHist.setPadding(dp(8), dp(2), dp(2), dp(2));
            Ui.clickable(clearHist, v -> clearHistory());
            histHead.addView(clearHist, Ui.lp(Ui.WRAP, Ui.WRAP));
            bodyHost.addView(histHead, Ui.lp(Ui.MATCH, Ui.WRAP));

            addTwoColumnQueryGrid(history, false, false);
        }

        // 2. | 猜你想搜 (Assistant-powered 2-column grid + ↻ refresh + hide)
        LinearLayout guessHead = Ui.row(this);
        guessHead.setGravity(Gravity.CENTER_VERTICAL);
        guessHead.setPadding(dp(16), dp(14), dp(14), dp(8));

        View blueBar = new View(this);
        blueBar.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlue(this), 0, this, 999));
        guessHead.addView(blueBar, Ui.margins(this, dp(3.5f), dp(15), 0, 0, 8, 0));

        guessHead.addView(Ui.label(this, getString(R.string.simple_search_guess_title),
                15.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(Ui.WRAP, Ui.WRAP));

        if (guessLoading) {
            TextView genHint = Ui.label(this, getString(R.string.simple_search_guess_refreshing),
                    11.5f, ZhihuReviewCardView.zhihuBlue(this), false);
            guessHead.addView(genHint, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }
        guessHead.addView(new View(this), Ui.lp(0, 1, 1f));

        ImageView refreshIcon = new ImageView(this);
        refreshIcon.setImageResource(R.drawable.ic_web_refresh);
        refreshIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        refreshIcon.setPadding(dp(7), dp(7), dp(7), dp(7));
        Ui.clickable(refreshIcon, v -> fetchAiGuessesFromAssistant(true));
        guessHead.addView(refreshIcon, Ui.lp(dp(32), dp(32)));

        TextView eyeToggle = Ui.label(this, guessHidden ? "显示" : "隐藏", 12f, ZhihuReviewCardView.zhihuMuted(this), false);
        eyeToggle.setPadding(dp(6), dp(4), dp(4), dp(4));
        Ui.clickable(eyeToggle, v -> {
            guessHidden = !guessHidden;
            paintLandingBody();
        });
        guessHead.addView(eyeToggle, Ui.lp(Ui.WRAP, Ui.WRAP));
        bodyHost.addView(guessHead, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (!guessHidden) {
            boolean fromAi = !aiGuessList.isEmpty();
            List<String> suggestions = fromAi ? aiGuessList : localGuessList;
            if (!suggestions.isEmpty()) {
                addTwoColumnQueryGrid(suggestions, fromAi, true);
            }
        }

        // 3. 🔥 大家都在搜 (Hot workspace items)
        List<SimpleFeedModel.FeedItem> hotItems = new ArrayList<>();
        for (SimpleFeedModel.FeedItem it : localItems) {
            if (it != null && it.isReviewable()) hotItems.add(it);
        }
        if (!hotItems.isEmpty()) {
            SimpleFeedModel.sortForHotList(hotItems, System.currentTimeMillis());
            LinearLayout hotHead = Ui.row(this);
            hotHead.setGravity(Gravity.CENTER_VERTICAL);
            hotHead.setPadding(dp(16), dp(18), dp(16), dp(8));
            hotHead.addView(Ui.label(this, "🔥 " + getString(R.string.simple_search_hot_title),
                    15.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(Ui.MATCH, Ui.WRAP));
            bodyHost.addView(hotHead, Ui.lp(Ui.MATCH, Ui.WRAP));

            int maxHot = Math.min(8, hotItems.size());
            for (int i = 0; i < maxHot; i++) {
                SimpleFeedModel.FeedItem item = hotItems.get(i);
                LinearLayout row = Ui.row(this);
                row.setGravity(Gravity.CENTER_VERTICAL);
                row.setPadding(dp(16), dp(10), dp(16), dp(10));

                View dot = new View(this);
                GradientDrawable gd = new GradientDrawable();
                gd.setShape(GradientDrawable.OVAL);
                gd.setColor(i < 3 ? 0xFFEF4444 : 0xFFF59E0B);
                dot.setBackground(gd);
                row.addView(dot, Ui.margins(this, dp(6), dp(6), 0, 0, 10, 0));

                TextView titleTv = Ui.oneLine(Ui.label(this, item.title, 14.5f,
                        ZhihuReviewCardView.zhihuTitle(this), false));
                titleTv.setEllipsize(TextUtils.TruncateAt.END);
                row.addView(titleTv, Ui.lp(0, Ui.WRAP, 1f));

                String meta = "#" + item.projectName;
                TextView metaTv = Ui.oneLine(Ui.label(this, meta, 11.5f,
                        ZhihuReviewCardView.zhihuMuted(this), false));
                row.addView(metaTv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 6, 0));

                if (i < 2 || item.unread) {
                    TextView badge = Ui.label(this, getString(R.string.simple_search_tag_hot),
                            10f, 0xFFEF4444, true);
                    badge.setBackground(Ui.rounded(
                            ColorUtils.setAlphaComponent(0xFFEF4444, Ui.isDark(this) ? 45 : 24),
                            0, this, 4));
                    badge.setPadding(dp(4), dp(1), dp(4), dp(1));
                    row.addView(badge, Ui.lp(Ui.WRAP, Ui.WRAP));
                }

                Ui.clickable(row, v -> submitSearch(item.title, true));
                bodyHost.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }
    }

    private void addTwoColumnQueryGrid(List<String> queries, boolean markAi, boolean showTags) {
        int total = Math.min(6, queries.size());
        for (int i = 0; i < total; i += 2) {
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(dp(16), dp(6), dp(16), dp(6));

            row.addView(buildSuggestionCell(queries.get(i), showTags && (i == 0), markAi),
                    Ui.margins(this, 0, Ui.WRAP, 0, 0, 8, 0));
            ((LinearLayout.LayoutParams) row.getChildAt(0).getLayoutParams()).weight = 1f;

            if (i + 1 < total) {
                row.addView(buildSuggestionCell(queries.get(i + 1), showTags && (i == 0), markAi),
                        Ui.margins(this, 0, Ui.WRAP, 8, 0, 0, 0));
                ((LinearLayout.LayoutParams) row.getChildAt(1).getLayoutParams()).weight = 1f;
            } else {
                row.addView(new View(this), Ui.lp(0, 1, 1f));
            }
            bodyHost.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private View buildSuggestionCell(String query, boolean highlightTag, boolean isAi) {
        LinearLayout cell = Ui.row(this);
        cell.setGravity(Gravity.CENTER_VERTICAL);
        cell.setPadding(0, dp(4), 0, dp(4));

        TextView tv = Ui.oneLine(Ui.label(this, query, 14.5f, ZhihuReviewCardView.zhihuTitle(this), false));
        tv.setEllipsize(TextUtils.TruncateAt.END);
        cell.addView(tv, Ui.lp(0, Ui.WRAP, 1f));

        if (highlightTag) {
            int col = isAi ? 0xFF7C3AED : 0xFFEF4444;
            TextView tag = Ui.label(this,
                    getString(isAi ? R.string.simple_search_tag_ai : R.string.simple_search_tag_hot),
                    10f, col, true);
            tag.setBackground(Ui.rounded(
                    ColorUtils.setAlphaComponent(col, Ui.isDark(this) ? 45 : 22), 0, this, 4));
            tag.setPadding(dp(4), dp(1), dp(4), dp(1));
            cell.addView(tag, Ui.margins(this, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        }
        Ui.clickable(cell, v -> submitSearch(query, true));
        return cell;
    }

    // --------------------------------------------------------- Execute Search (Screenshot 3)

    private void triggerSearchFromInput() {
        String raw = activeInput == null ? "" : activeInput.getText().toString().trim();
        if (raw.isEmpty()) {
            raw = placeholderHint.trim();
        }
        if (raw.isEmpty() || raw.equals(getString(R.string.simple_search_hint))) return;
        submitSearch(raw, true);
    }

    private void submitSearch(String query, boolean hideKeyboard) {
        currentQuery = query.trim();
        if (currentQuery.isEmpty()) return;
        recordHistory(currentQuery);

        if (hideKeyboard && activeInput != null) {
            InputMethodManager im = (InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
            if (im != null) im.hideSoftInputFromWindow(activeInput.getWindowToken(), 0);
        }

        showingResults = true;
        activeResultTab = RESULT_TAB_ALL;
        cancelAiStreamInternal();
        aiExpanded = false; aiToolsExpanded = false; aiStarted = false;
        aiStreaming = false; aiStopped = false;
        aiStartedAtMs = 0L; aiElapsedMs = 0L; aiElapsedView = null;
        aiAnswer.setLength(0); aiPhase = ""; aiError = ""; aiTools.clear();
        nodeResults = filterLocalNodes(currentQuery);
        nodesLoading = true;

        paintResultsHeader();
        paintResultsBody();

        runGlobalNodeSearch(currentQuery);
        if (aiSearchEnabled && session != null && !session.isReadOnly()) {
            runAiSearchStream(currentQuery);
        }
    }

    private List<SimpleFeedModel.FeedItem> filterLocalNodes(String query) {
        return SimpleFeedModel.filterItems(
                localItems, null, null, SimpleFeedModel.FILTER_ALL, query,
                System.currentTimeMillis(), UiModeStore.FEED_SCOPE_ALL);
    }

    private void runGlobalNodeSearch(final String query) {
        final int gen = ++searchGen;
        final ArkClient client = api.copyWithTimeouts(4500, 9000);
        final AccountSession snapSession = session;
        Async.run(this, () -> {
            LinkedHashMap<String, String> projMap = new LinkedHashMap<>();
            for (SimpleFeedModel.ProjectOption opt : localProjects) {
                if (opt != null && !opt.id.isEmpty()) {
                    projMap.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
                }
            }
            for (SimpleFeedModel.ProjectOption opt : SimpleFeedCache.knownProjects(snapSession)) {
                if (opt != null && !opt.id.isEmpty() && !projMap.containsKey(opt.id)) {
                    projMap.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
                }
            }
            try {
                JSONObject res = client.copyWithTimeouts(3500, 6000).get("/api/projects");
                JSONArray arr = res == null ? null : res.optJSONArray("projects");
                for (int i = 0; arr != null && i < arr.length(); i++) {
                    JSONObject p = arr.optJSONObject(i);
                    if (p == null || p.optBoolean("archived", false)) continue;
                    String id = p.optString("id", "").trim();
                    String name = p.optString("name", "").trim();
                    if (!id.isEmpty() && !projMap.containsKey(id)) {
                        projMap.put(id, name.isEmpty() ? id : name);
                    }
                }
            } catch (ApiException err) {
                if (err.isSignedOut()) throw err;
            }
            if (!snapSession.projectId.isEmpty() && !projMap.containsKey(snapSession.projectId)) {
                projMap.put(snapSession.projectId,
                        snapSession.projectName.isEmpty() ? snapSession.projectId : snapSession.projectName);
            }

            final String path = "/api/units?q=" + ArkClient.enc(query) + "&limit=40&slim=1";
            List<Future<List<SimpleFeedModel.FeedItem>>> futures = new ArrayList<>();
            int dispatched = 0;
            for (Map.Entry<String, String> entry : projMap.entrySet()) {
                if (dispatched++ >= 20) break;
                final String pid = entry.getKey();
                final String pname = entry.getValue();
                futures.add(SimpleFeedCache.submit(() -> {
                    List<SimpleFeedModel.FeedItem> found = new ArrayList<>();
                    try {
                        JSONObject res = client.forProject(pid).get(path);
                        JSONArray arr = res == null ? null : res.optJSONArray("items");
                        if (arr == null && res != null) arr = res.optJSONArray("units");
                        if (arr == null || arr.length() == 0) return found;
                        JSONObject stubProj = new JSONObject();
                        stubProj.put("id", pid).put("name", pname);
                        int rank = 0;
                        for (int i = 0; i < arr.length(); i++) {
                            JSONObject u = arr.optJSONObject(i);
                            if (u == null) continue;
                            SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(stubProj, u, "unit");
                            if (item != null) found.add(item.withServerMatch(query, rank++));
                        }
                    } catch (Exception ignored) {}
                    return found;
                }));
            }

            List<SimpleFeedModel.FeedItem> remoteFound = new ArrayList<>();
            Set<String> seenRemote = new LinkedHashSet<>();
            final long deadlineNs = System.nanoTime() + java.util.concurrent.TimeUnit.SECONDS.toNanos(15);
            for (Future<List<SimpleFeedModel.FeedItem>> fut : futures) {
                try {
                    long remMs = Math.max(1L, java.util.concurrent.TimeUnit.NANOSECONDS.toMillis(deadlineNs - System.nanoTime()));
                    List<SimpleFeedModel.FeedItem> chunk = fut.get(remMs, java.util.concurrent.TimeUnit.MILLISECONDS);
                    if (chunk != null) {
                        for (SimpleFeedModel.FeedItem it : chunk) {
                            String k = it.projectId + "\n" + it.unitUid;
                            if (!it.unitUid.isEmpty() && seenRemote.add(k)) {
                                remoteFound.add(it);
                            }
                        }
                    }
                } catch (java.util.concurrent.TimeoutException ignored) {
                    fut.cancel(true);
                } catch (Exception ignored) {}
            }
            List<SimpleFeedModel.FeedItem> merged = FeedRankingAndSearch.mergeWithRemoteSearch(
                    localItems, remoteFound, query);
            return SimpleFeedModel.filterItems(
                    merged, null, null, SimpleFeedModel.FILTER_ALL, query,
                    System.currentTimeMillis(), UiModeStore.FEED_SCOPE_ALL);
        }, results -> {
            if (gen != searchGen || !showingResults) return;
            nodesLoading = false;
            nodeResults = results != null ? results : Collections.emptyList();
            paintNodeResultsSlot();
        }, err -> {
            if (gen != searchGen) return;
            nodesLoading = false;
            if (err.isSignedOut()) signedOut();
            else if (showingResults) paintNodeResultsSlot();
        });
    }

    private boolean isChineseUi() {
        return AppLanguage.MODE_ZH.equals(
                AppLanguage.effectiveLanguageTag(this, AppLanguage.currentMode(this)));
    }

    private void stopAiElapsedTimer() {
        Async.main().removeCallbacks(aiElapsedTask);
        if (aiStartedAtMs > 0L) {
            aiElapsedMs = Math.max(aiElapsedMs, SystemClock.elapsedRealtime() - aiStartedAtMs);
        }
    }

    private void cancelAiStreamInternal() {
        aiGen++;
        aiPaintQueued = false;
        aiPaintDirty = false;
        Async.main().removeCallbacks(aiPaintTask);
        stopAiElapsedTimer();
        aiStreaming = false;
        aiPhase = "";
        aiElapsedView = null;
        ArkClient.StreamCancelHandle ch = aiCancelHandle;
        aiCancelHandle = null;
        if (ch != null) ch.cancel();
        if (aiStreamFuture != null) {
            aiStreamFuture.cancel(true);
            aiStreamFuture = null;
        }
    }

    private void stopAiSearch() {
        cancelAiStreamInternal();
        aiStopped = true;
        if (showingResults) updateAiCardSlot();
    }

    private void runAiSearchStream(final String query) {
        if (session == null || session.isReadOnly() || api == null) return;
        cancelAiStreamInternal();
        final int gen = ++aiGen;
        final boolean zh = isChineseUi();
        final ArkClient.StreamCancelHandle cancelHandle = new ArkClient.StreamCancelHandle();
        aiCancelHandle = cancelHandle;
        aiStarted = true; aiStreaming = true; aiStopped = false;
        aiExpanded = false; aiToolsExpanded = false;
        aiStartedAtMs = SystemClock.elapsedRealtime(); aiElapsedMs = 0L;
        aiAnswer.setLength(0); aiError = ""; aiTools.clear();
        aiPhase = SimpleSearchAiCard.localizePhase(this, AiSearchHelper.PHASE_THINKING);
        if (showingResults) {
            if (uiPaused) aiPaintDirty = true;
            else updateAiCardSlot();
        }
        if (!uiPaused) Async.main().postDelayed(aiElapsedTask, AI_ELAPSED_TICK_MS);

        final String prompt = AiSearchHelper.buildPrompt(query, zh);
        final ArkClient client = api.copyWithTimeouts(8000, 180000);
        aiStreamFuture = AI_STREAM_POOL.submit(() -> {
            try {
                JSONObject reqBody = new JSONObject()
                        .put("message", prompt)
                        .put("ephemeral", true)
                        .put("mode", "search")
                        .put("query", query);
                JSONObject res = client.chatStream(
                        reqBody,
                        ev -> runOnUiThread(() -> {
                            if (gen != aiGen || cancelHandle.isCancelled() || isFinishing() || isDestroyed()) return;
                            String type = ev.optString("type");
                            if ("content".equals(type)) {
                                aiAnswer.append(ev.optString("text", ""));
                                aiPhase = SimpleSearchAiCard.localizePhase(this, AiSearchHelper.PHASE_ANSWERING);
                                queueAiRepaint();
                            } else if ("status".equals(type)) {
                                String rawPh = ev.optString("text", ev.optString("phase", ""));
                                if (!rawPh.isEmpty()) {
                                    aiPhase = SimpleSearchAiCard.localizePhase(this, rawPh);
                                    queueAiRepaint();
                                }
                            } else if ("tool".equals(type)) {
                                String id = ev.optString("id");
                                if (id.isEmpty()) id = ev.optString("name", "tool_" + aiTools.size());
                                JSONObject merged = SimpleSearchAiCard.mergeToolEvent(aiTools.get(id), ev);
                                aiTools.put(id, merged);
                                if ("running".equals(merged.optString("state")) && !merged.optString("name").isEmpty()) {
                                    aiPhase = AiSearchHelper.toolDisplayName(merged.optString("name"), zh);
                                }
                                queueAiRepaint();
                            }
                        }),
                        cancelHandle);
                runOnUiThread(() -> {
                    if (gen != aiGen || cancelHandle.isCancelled() || isFinishing() || isDestroyed()) return;
                    if (aiAnswer.length() == 0 && res != null) {
                        JSONObject asst = res.optJSONObject("assistant");
                        if (asst != null) aiAnswer.append(asst.optString("content", ""));
                    }
                    stopAiElapsedTimer();
                    aiStreaming = false; aiPhase = ""; aiPaintQueued = false;
                    Async.main().removeCallbacks(aiPaintTask);
                    if (showingResults) {
                        if (uiPaused) aiPaintDirty = true;
                        else updateAiCardSlot();
                    }
                });
            } catch (Exception e) {
                if (cancelHandle.isCancelled()
                        || (e instanceof ApiException && "STREAM_CANCELLED".equals(((ApiException) e).getCode()))) {
                    return null;
                }
                if (e instanceof ApiException && ((ApiException) e).isSignedOut()) {
                    runOnUiThread(() -> {
                        if (isFinishing() || isDestroyed()) return;
                        stopAiElapsedTimer();
                        aiStreaming = false;
                        signedOut();
                    });
                    return null;
                }
                runOnUiThread(() -> {
                    if (gen != aiGen || cancelHandle.isCancelled() || isFinishing() || isDestroyed()) return;
                    stopAiElapsedTimer();
                    aiStreaming = false; aiPhase = ""; aiPaintQueued = false;
                    Async.main().removeCallbacks(aiPaintTask);
                    aiError = e.getMessage() == null || e.getMessage().trim().isEmpty()
                            ? getString(R.string.simple_search_ai_error) : e.getMessage();
                    if (showingResults) {
                        if (uiPaused) aiPaintDirty = true;
                        else updateAiCardSlot();
                    }
                });
            }
            return null;
        });
    }

    private void queueAiRepaint() {
        if (uiPaused) {
            aiPaintDirty = true;
            return;
        }
        if (!aiPaintQueued) {
            aiPaintQueued = true;
            Async.main().postDelayed(aiPaintTask, AI_REPAINT_THROTTLE_MS);
        }
    }

    private static final Pattern WIKILINK_UID = Pattern.compile(
            "\\[\\[(prj_[A-Za-z0-9]+/)?([A-Za-z]{1,6}-\\d{1,8})(#[^\\]|\\s]+)?\\]\\]");

    /** Converts ARK wikilinks like {@code [[T-0273]]} or {@code [[prj_xxx/C-0059]]} into clickable markdown links. */
    public static String normalizeAiMarkdown(String raw) {
        if (raw == null || raw.isEmpty()) return "";
        Matcher m = WIKILINK_UID.matcher(raw);
        StringBuffer sb = new StringBuffer(raw.length());
        while (m.find()) {
            String target = (m.group(1) == null ? "" : m.group(1))
                    + m.group(2).toUpperCase(Locale.ROOT)
                    + (m.group(3) == null ? "" : m.group(3));
            m.appendReplacement(sb, Matcher.quoteReplacement("[" + target + "](unit:" + target + ")"));
        }
        return m.appendTail(sb).toString();
    }

    // --------------------------------------------------------- Results Header & Tabs (Screenshot 3)

    private void paintResultsHeader() {
        headerHost.removeAllViews();
        headerHost.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        headerHost.setPadding(0, 0, 0, 0);

        // Top row: < + rounded search capsule
        LinearLayout bar = Ui.row(this);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setPadding(dp(6), dp(8), dp(12), dp(6));

        ImageView back = new ImageView(this);
        back.setImageResource(R.drawable.ic_web_back);
        back.setColorFilter(ZhihuReviewCardView.zhihuTitle(this));
        back.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        back.setPadding(dp(8), dp(8), dp(8), dp(8));
        Ui.clickable(back, v -> enterLandingMode(false));
        bar.addView(back, Ui.margins(this, dp(38), dp(38), 0, 0, 4, 0));

        LinearLayout capsule = Ui.row(this);
        capsule.setGravity(Gravity.CENTER_VERTICAL);
        capsule.setMinimumHeight(dp(40));
        capsule.setBackground(Ui.rounded(
                Ui.isDark(this) ? Ui.color(this, R.color.ark_input) : ZhihuReviewCardView.zhihuPillBg(this),
                0, this, 999));
        capsule.setPadding(dp(12), dp(6), dp(8), dp(6));

        ImageView searchIcon = new ImageView(this);
        searchIcon.setImageResource(R.drawable.ic_web_search);
        searchIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        capsule.addView(searchIcon, Ui.margins(this, dp(15), dp(15), 0, 0, 7, 0));

        EditText input = new EditText(this);
        input.setBackground(null);
        input.setSingleLine(true);
        input.setTextSize(14f);
        input.setPadding(0, 0, 0, 0);
        input.setGravity(Gravity.CENTER_VERTICAL);
        input.setIncludeFontPadding(false);
        input.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
        input.setHintTextColor(ZhihuReviewCardView.zhihuMuted(this));
        input.setText(currentQuery);
        input.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        input.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_SEARCH) {
                triggerSearchFromInput();
                return true;
            }
            return false;
        });
        activeInput = input;
        capsule.addView(input, Ui.lp(0, Ui.WRAP, 1f));

        TextView clearBtn = Ui.label(this, "×", 17f, ZhihuReviewCardView.zhihuMuted(this), true);
        clearBtn.setGravity(Gravity.CENTER);
        clearBtn.setPadding(dp(8), 0, dp(6), 0);
        Ui.clickable(clearBtn, v -> {
            currentQuery = "";
            enterLandingMode(true);
        });
        capsule.addView(clearBtn, Ui.lp(Ui.WRAP, Ui.WRAP));

        bar.addView(capsule, Ui.lp(0, Ui.WRAP, 1f));
        headerHost.addView(bar, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Sub-tabs: 综合 | AI 搜索 | 节点
        LinearLayout tabs = Ui.row(this);
        tabs.setGravity(Gravity.CENTER_VERTICAL);
        tabs.setPadding(dp(12), dp(2), dp(12), 0);

        boolean readOnly = session != null && session.isReadOnly();
        if (readOnly && activeResultTab == RESULT_TAB_AI) activeResultTab = RESULT_TAB_ALL;
        int[] labels = {
                R.string.simple_search_tab_all,
                R.string.simple_search_tab_ai,
                R.string.simple_search_tab_nodes
        };
        for (int i = 0; i < labels.length; i++) {
            if (readOnly && i == RESULT_TAB_AI) continue;
            final int idx = i;
            boolean active = (i == activeResultTab);
            LinearLayout tab = Ui.column(this);
            tab.setGravity(Gravity.CENTER_HORIZONTAL);
            tab.setPadding(dp(12), dp(6), dp(12), dp(4));

            TextView tv = Ui.oneLine(Ui.label(this, getString(labels[i]),
                    active ? 15f : 14f,
                    active ? ZhihuReviewCardView.zhihuTitle(this) : ZhihuReviewCardView.zhihuMuted(this),
                    active));
            tab.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));

            View ul = new View(this);
            ul.setBackground(Ui.rounded(active ? ZhihuReviewCardView.zhihuBlue(this) : Color.TRANSPARENT, 0, this, 999));
            tab.addView(ul, Ui.margins(this, dp(20), dp(3), 0, 5, 0, 0));

            Ui.clickable(tab, v -> {
                if (activeResultTab == idx) return;
                activeResultTab = idx;
                if (idx == RESULT_TAB_AI && !aiStarted && !readOnly) {
                    runAiSearchStream(currentQuery);
                }
                paintResultsHeader();
                paintResultsBody();
            });
            tabs.addView(tab, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        headerHost.addView(tabs, Ui.lp(Ui.MATCH, Ui.WRAP));
        headerHost.addView(Ui.divider(this), Ui.lp(Ui.MATCH, Math.max(1, dp(0.7f))));
    }

    private void ensureResultsSlots() {
        if (aiCardSlot != null && nodeListSlot != null && aiCardSlot.getParent() == bodyHost) return;
        stopLiveAnimations();
        bodyHost.removeAllViews();
        bodyHost.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        bodyScroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        aiCardSlot = Ui.column(this);
        aiSlotGap = Ui.space(this, 8);
        nodeListSlot = Ui.column(this);
        bodyHost.addView(aiCardSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        bodyHost.addView(aiSlotGap);
        bodyHost.addView(nodeListSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        aiCardHolder = null;
    }

    private void paintResultsBody() {
        ensureResultsSlots();
        updateAiCardSlot();
        paintNodeResultsSlot();
    }

    private void updateAiCardSlot() {
        ensureResultsSlots();
        boolean readOnly = session != null && session.isReadOnly();
        boolean hideAll = activeResultTab == RESULT_TAB_NODES || (readOnly && activeResultTab == RESULT_TAB_AI);
        boolean allowClamp = activeResultTab == RESULT_TAB_ALL;
        long elapsedNow = (aiStreaming && aiStartedAtMs > 0L)
                ? Math.max(0L, SystemClock.elapsedRealtime() - aiStartedAtMs) : aiElapsedMs;
        SimpleSearchAiCard.State st = new SimpleSearchAiCard.State(
                currentQuery, allowClamp, aiStreaming, aiStopped, aiExpanded, aiToolsExpanded,
                aiPhase, AiSearchHelper.formatElapsed(elapsedNow),
                normalizeAiMarkdown(aiAnswer.toString().trim()), aiError, aiTools, isChineseUi(), readOnly);
        aiCardHolder = SimpleSearchAiCard.updateSlot(this, aiCardSlot, aiSlotGap, aiCardHolder,
                hideAll, allowClamp && !aiStarted, allowClamp, st, aiCardCallbacks, liveAnimators,
                this::stopLiveAnimations);
    }

    private void paintNodeResultsSlot() {
        ensureResultsSlots();
        if (activeResultTab == RESULT_TAB_AI) {
            nodeListSlot.setVisibility(View.GONE);
            return;
        }
        nodeListSlot.setVisibility(View.VISIBLE);
        nodeListSlot.removeAllViews();
        nodeListSlot.addView(buildNodeResultsSection(), Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private final SimpleSearchAiCard.Callbacks aiCardCallbacks = new SimpleSearchAiCard.Callbacks() {
        @Override public void onStop() { stopAiSearch(); }
        @Override public void onRetry() { runAiSearchStream(currentQuery); }
        @Override public void onToggleAnswerExpand() { aiExpanded = !aiExpanded; updateAiCardSlot(); }
        @Override public void onToggleToolsExpand() { aiToolsExpanded = !aiToolsExpanded; updateAiCardSlot(); }
        @Override public void onFollowUp() { startActivity(new Intent(SimpleSearchActivity.this, AssistantActivity.class)); }
        @Override public void onOpenLink(String href) { Links.openWithContext(SimpleSearchActivity.this, href, aiAnswer.toString()); }
        @Override public void onElapsedViewCreated(TextView elapsedTv) { aiElapsedView = elapsedTv; }
    };

    /** Cross-project node search results list with keyword highlighting (Screenshot 3 bottom half). */
    private View buildNodeResultsSection() {
        LinearLayout surface = Ui.column(this);
        surface.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));

        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.setPadding(dp(16), dp(12), dp(16), dp(8));
        head.addView(Ui.label(this, "🔥 " + getString(R.string.simple_search_results_section),
                15f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1f));
        String countLabel = nodesLoading
                ? getString(R.string.simple_search_all_nodes_loading)
                : getString(R.string.simple_search_results_count, nodeResults.size());
        head.addView(Ui.label(this, countLabel, 12f, ZhihuReviewCardView.zhihuMuted(this), false),
                Ui.lp(Ui.WRAP, Ui.WRAP));
        surface.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (nodeResults.isEmpty()) {
            if (nodesLoading) {
                surface.addView(ShimmerSkeletonView.listRows(this, 3), Ui.lp(Ui.MATCH, Ui.WRAP));
            } else {
                TextView empty = Ui.label(this, getString(R.string.simple_search_empty_results),
                        13.5f, ZhihuReviewCardView.zhihuMuted(this), false);
                empty.setGravity(Gravity.CENTER);
                empty.setPadding(dp(24), dp(36), dp(24), dp(36));
                surface.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
            return surface;
        }

        int cap = Math.min(nodeResults.size(), 60);
        for (int i = 0; i < cap; i++) {
            if (i > 0) {
                View div = new View(this);
                div.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(this));
                surface.addView(div, Ui.margins(this, Ui.MATCH, Math.max(1, dp(0.7f)), 16, 0, 16, 0));
            }
            surface.addView(buildHighlightedResultRow(nodeResults.get(i)), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        return surface;
    }

    private View buildHighlightedResultRow(SimpleFeedModel.FeedItem item) {
        LinearLayout row = Ui.column(this);
        row.setPadding(dp(16), dp(12), dp(16), dp(12));

        // Title with keyword highlight
        TextView titleTv = Ui.label(this, highlightTerms(item.title, currentQuery),
                15.5f, ZhihuReviewCardView.zhihuTitle(this), true);
        titleTv.setMaxLines(2);
        titleTv.setEllipsize(TextUtils.TruncateAt.END);
        titleTv.setLineSpacing(dp(2), 1f);
        row.addView(titleTv, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Excerpt with keyword highlight
        String excerpt = !item.excerpt.isEmpty() ? item.excerpt
                : !item.reviewNote.isEmpty() ? item.reviewNote : item.bodyText;
        String folded = SimpleFeedModel.foldExcerpt(excerpt, 140);
        if (!folded.isEmpty()) {
            TextView bodyTv = Ui.label(this, highlightTerms(folded, currentQuery),
                    13.5f, ZhihuReviewCardView.zhihuMuted(this), false);
            bodyTv.setMaxLines(3);
            bodyTv.setEllipsize(TextUtils.TruncateAt.END);
            bodyTv.setLineSpacing(dp(2), 1f);
            row.addView(bodyTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 5, 0, 0));
        }

        // Meta row: #project · uid · status · time
        LinearLayout meta = Ui.row(this);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        StringBuilder sb = new StringBuilder();
        if (!item.projectName.isEmpty()) sb.append("#").append(item.projectName);
        if (!item.uid.isEmpty()) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(item.uid);
        }
        if (!item.status.isEmpty()) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(item.status);
        }
        String ago = Fmt.ago(this, item.updatedAt);
        if (!ago.isEmpty()) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(ago);
        }
        meta.addView(Ui.oneLine(Ui.label(this, sb.toString(), 11.5f, ZhihuReviewCardView.zhihuMuted(this), false)),
                Ui.lp(0, Ui.WRAP, 1f));
        row.addView(meta, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));

        Ui.clickable(row, v -> openResultItem(item));
        NodeMenu.attachFeedItem(this, row, item, () -> openResultItem(item), this::reload);
        return row;
    }

    private CharSequence highlightTerms(String text, String query) {
        if (text == null || text.isEmpty() || query == null || query.trim().isEmpty()) {
            return text == null ? "" : text;
        }
        List<int[]> spans = FeedRankingAndSearch.highlightSpans(text, query);
        if (spans.isEmpty()) return text;
        SpannableStringBuilder ssb = new SpannableStringBuilder(text);
        int highlightColor = Ui.isDark(this) ? 0xFFFB923C : 0xFFEA580C;
        for (int[] sp : spans) {
            ssb.setSpan(new ForegroundColorSpan(highlightColor), sp[0], sp[1], Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            ssb.setSpan(new StyleSpan(Typeface.BOLD), sp[0], sp[1], Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        return ssb;
    }

    private void openResultItem(SimpleFeedModel.FeedItem item) {
        if (item == null) return;
        SimpleFeedPage.openFeedItem(this, item);
    }

    // --------------------------------------------------------- Animation Helpers

    private void stopLiveAnimations() {
        for (Animator anim : liveAnimators) {
            if (anim != null) anim.cancel();
        }
        liveAnimators.clear();
    }
}
