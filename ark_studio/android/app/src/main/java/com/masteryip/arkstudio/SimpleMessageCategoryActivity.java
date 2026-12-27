/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.style.ForegroundColorSpan;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.MessageActionLabels;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Simple Mode Zhihu Fig 2 category feed screen ({@code 评论回复 / @我的 / 等待回答 / 会话出错})
 * launched from {@link SimpleMessagesPage} (T-0273 R13).
 */
public class SimpleMessageCategoryActivity extends BaseActivity {
    private static final String EXTRA_CATEGORY = "category";
    private static final int PAGE_SIZE = 18;
    private static final int HISTORY_SOFT_CAP = 100;

    // Lightweight in-memory handoff from SimpleMessagesPage so entering Replies/@Mentions never
    // re-parses the full multi-project board JSON synchronously on the UI thread in onCreate().
    private static volatile String preloadedUserKey = "";
    private static volatile long preloadedReadVersion = -1L;
    private static volatile JSONObject preloadedBoard;
    private static volatile SimpleFeedModel.MessageQueues preloadedQueues;

    static void preload(AccountSession session, JSONObject board, SimpleFeedModel.MessageQueues queues) {
        if (session == null || queues == null) return;
        preloadedUserKey = session.serverUrl + "\n" + session.user + "\n" + session.signedInAt;
        preloadedReadVersion = SimpleFeedCache.localReadVersion();
        preloadedBoard = board;
        preloadedQueues = queues;
    }

    private static final long RESUME_FETCH_COOLDOWN_MS = 15_000L;
    private static final long RESUME_DEFER_MS = 260L;

    private String category = SimpleFeedModel.MSG_CATEGORY_REPLY;
    private JSONObject boardJson;
    private JSONObject lastRenderedBoardRef;
    private long lastRenderedReadVer = -1L;
    private long lastFetchedAtMs = 0L;
    private long seenMutationVersion = -1L;
    private String lastRenderSignature = "";
    private SimpleFeedModel.MessageQueues currentQueues;
    private int renderGeneration;
    private boolean fetching;
    private boolean resumedOnce;
    private final Runnable deferredResumeFetch = () -> {
        if (!isFinishing() && !isDestroyed()) {
            fetchBoard(true, true);
        }
    };
    private List<Object> activeEntries = Collections.emptyList();
    private int renderedEntryCount = 0;
    private int renderedMessageCount = 0;
    private int totalMessageItems = 0;
    private int historyCap = HISTORY_SOFT_CAP;
    private boolean lastRenderedWasRow = false;
    private TextView loadMoreFooter;

    static Intent intent(Context c, String category) {
        return new Intent(c, SimpleMessageCategoryActivity.class)
                .putExtra(EXTRA_CATEGORY, category == null ? SimpleFeedModel.MSG_CATEGORY_REPLY : category);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        String extra = getIntent().getStringExtra(EXTRA_CATEGORY);
        if (extra != null && !extra.trim().isEmpty()) {
            category = extra.trim();
        }
        buildFrame(categoryTitle(), true);
        if (SimpleFeedModel.MSG_CATEGORY_REPLY.equals(category)
                || SimpleFeedModel.MSG_CATEGORY_MENTION.equals(category)) {
            addIconAction(R.drawable.ic_zhihu_broom,
                    getString(R.string.simple_msg_mark_all_read),
                    v -> markAllCategoryRead());
        }
        applyZhihuChrome();
        SimpleFeedCache.init(this);
        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
            if (sy > osy && renderedEntryCount < activeEntries.size() && renderedMessageCount < historyCap) {
                int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
                if (maxScroll - sy <= Ui.dp(this, 240)) {
                    appendNextEntriesPage();
                }
            }
        });

        // Paint an ultra-lightweight loading placeholder synchronously in onCreate() so Android
        // starts the Activity transition immediately (0ms freeze), then populate on the next frame.
        showInlineLoadingSpinner();

        final String curUserKey = session.serverUrl + "\n" + session.user + "\n" + session.signedInAt;
        final SimpleFeedModel.MessageQueues handedQueues =
                curUserKey.equals(preloadedUserKey)
                        && preloadedReadVersion == SimpleFeedCache.localReadVersion()
                        ? preloadedQueues : null;
        final JSONObject handedBoard = handedQueues != null ? preloadedBoard : null;
        if (handedBoard != null) {
            boardJson = handedBoard;
        } else {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
            if (warm != null && warm.board != null) {
                boardJson = warm.board;
            }
        }

        seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
        content.post(() -> {
            if (isFinishing() || isDestroyed()) return;
            if (handedQueues != null) {
                currentQueues = handedQueues;
                lastRenderedBoardRef = boardJson;
                lastRenderedReadVer = SimpleFeedCache.localReadVersion();
                renderQueues(handedQueues);
                if (SimpleFeedCache.isFresh(session)) {
                    lastFetchedAtMs = android.os.SystemClock.elapsedRealtime();
                } else {
                    Async.main().postDelayed(deferredResumeFetch, RESUME_DEFER_MS);
                }
            } else if (boardJson != null) {
                parseAndRenderAsync(boardJson);
                if (SimpleFeedCache.isFresh(session)) {
                    lastFetchedAtMs = android.os.SystemClock.elapsedRealtime();
                } else {
                    Async.main().postDelayed(deferredResumeFetch, RESUME_DEFER_MS);
                }
            } else {
                fetchBoard(false, false);
            }
        });
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready()) return;
        if (resumedOnce) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
            long curReadVer = SimpleFeedCache.localReadVersion();
            boolean boardChanged = warm != null && warm.board != null
                    && (warm.board != lastRenderedBoardRef || curReadVer != lastRenderedReadVer);
            if (boardChanged) {
                boardJson = warm.board;
                parseAndRenderAsync(boardJson);
            }
            boolean mutated = SimpleFeedDetailActivity.mutationVersion != seenMutationVersion;
            seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            long now = android.os.SystemClock.elapsedRealtime();
            boolean cooledDown = lastFetchedAtMs <= 0L || (now - lastFetchedAtMs) >= RESUME_FETCH_COOLDOWN_MS;
            if (mutated || cooledDown) {
                Async.main().removeCallbacks(deferredResumeFetch);
                Async.main().postDelayed(deferredResumeFetch, RESUME_DEFER_MS);
            }
        }
        resumedOnce = true;
    }

    @Override
    protected void onPause() {
        Async.main().removeCallbacks(deferredResumeFetch);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        Async.main().removeCallbacks(deferredResumeFetch);
        renderGeneration++;
        super.onDestroy();
    }

    @Override
    protected void reload() {
        fetchBoard(true, false);
    }

    private void showInlineLoadingSpinner() {
        content.removeAllViews();
        LinearLayout box = Ui.column(this);
        box.setGravity(Gravity.CENTER);
        box.setPadding(0, Ui.dp(this, 64), 0, Ui.dp(this, 32));
        android.widget.ProgressBar pb = new android.widget.ProgressBar(this);
        pb.setIndeterminate(true);
        pb.setIndeterminateTintList(android.content.res.ColorStateList.valueOf(ZhihuReviewCardView.zhihuBlue(this)));
        box.addView(pb, Ui.lp(Ui.dp(this, 28), Ui.dp(this, 28)));
        content.addView(box, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void parseAndRenderAsync(JSONObject board) {
        final int gen = ++renderGeneration;
        final long readVer = SimpleFeedCache.localReadVersion();
        SimpleFeedCache.runBackground(() -> {
            SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(board);
            runOnUiThread(() -> {
                if (isFinishing() || isDestroyed() || gen != renderGeneration) return;
                lastRenderedBoardRef = board;
                lastRenderedReadVer = readVer;
                currentQueues = parsed != null ? parsed : SimpleFeedModel.MessageQueues.EMPTY;
                renderQueues(currentQueues);
            });
        });
    }

    private void applyZhihuChrome() {
        int surface = ZhihuReviewCardView.zhihuSurface(this);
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
        root.setBackgroundColor(surface);
        topBar.setBackgroundColor(chrome);
        scroll.setBackgroundColor(surface);
        scroll.setClipToPadding(false);
        content.setBackgroundColor(surface);
        content.setPadding(0, 0, 0, Ui.dp(this, 32));
    }

    private void fetchBoard(boolean forceFresh, boolean silent) {
        if (fetching || api == null || session == null) return;
        fetching = true;
        final String path = forceFresh ? "/api/me/board?fresh=1" : "/api/me/board";
        final AccountSession snapSession = session;
        Async.run(this, () -> {
            JSONObject data = api.copyWithTimeouts(6000, 12000).get(path);
            if (data != null) {
                SimpleFeedCache.saveBoard(api, snapSession, data);
                SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(data);
                return new Object[]{data, parsed};
            }
            return null;
        }, pair -> {
            fetching = false;
            lastFetchedAtMs = android.os.SystemClock.elapsedRealtime();
            doneRefreshing();
            if (pair != null) {
                boardJson = (JSONObject) pair[0];
                lastRenderedBoardRef = boardJson;
                lastRenderedReadVer = SimpleFeedCache.localReadVersion();
                currentQueues = (SimpleFeedModel.MessageQueues) pair[1];
                if (currentQueues == null) currentQueues = SimpleFeedModel.MessageQueues.EMPTY;
                renderQueues(currentQueues);
            }
        }, err -> {
            fetching = false;
            doneRefreshing();
            if (err.isSignedOut()) {
                signedOut();
            } else if (boardJson == null && currentQueues == null) {
                showError(err);
            } else if (!silent) {
                toastError(err);
            }
        });
    }

    private String categoryTitle() {
        switch (category) {
            case SimpleFeedModel.MSG_CATEGORY_MENTION:
                return getString(R.string.simple_msg_mentions);
            case SimpleFeedModel.MSG_CATEGORY_WAITING:
                return getString(R.string.simple_msg_waiting);
            case SimpleFeedModel.MSG_CATEGORY_ERROR:
                return getString(R.string.simple_msg_errors);
            default:
                return getString(R.string.simple_msg_replies);
        }
    }

    private String emptyMessage() {
        switch (category) {
            case SimpleFeedModel.MSG_CATEGORY_MENTION:
                return getString(R.string.simple_msg_empty_mentions);
            case SimpleFeedModel.MSG_CATEGORY_WAITING:
                return getString(R.string.simple_msg_empty_waiting);
            case SimpleFeedModel.MSG_CATEGORY_ERROR:
                return getString(R.string.simple_msg_empty_errors);
            default:
                return getString(R.string.simple_msg_empty_replies);
        }
    }

    private void render() {
        SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(boardJson);
        currentQueues = parsed != null ? parsed : SimpleFeedModel.MessageQueues.EMPTY;
        renderQueues(currentQueues);
    }

    private String computeQueueSignature(List<SimpleFeedModel.MessageItem> items) {
        StringBuilder sb = new StringBuilder(256);
        sb.append(category).append('|').append(items.size()).append('|');
        int cap = Math.min(items.size(), Math.max(PAGE_SIZE, renderedMessageCount) + 4);
        for (int i = 0; i < cap; i++) {
            SimpleFeedModel.MessageItem it = items.get(i);
            if (it == null) continue;
            sb.append(it.key).append(',')
                    .append(it.unread ? '1' : '0').append(',')
                    .append(it.updatedAt).append(',')
                    .append(it.title).append(',')
                    .append(it.mergedUnitUids != null ? it.mergedUnitUids.size() : 0)
                    .append(';');
        }
        return sb.toString();
    }

    private void renderQueues(SimpleFeedModel.MessageQueues queues) {
        List<SimpleFeedModel.MessageItem> items = queues != null ? queues.itemsForCategory(category) : null;
        if (items == null) items = Collections.emptyList();

        String nextSig = computeQueueSignature(items);
        if (nextSig.equals(lastRenderSignature) && content.getChildCount() > 0) {
            return;
        }
        lastRenderSignature = nextSig;

        final int gen = ++renderGeneration;
        content.removeAllViews();
        int surface = ZhihuReviewCardView.zhihuSurface(this);
        scroll.setBackgroundColor(surface);
        content.setBackgroundColor(surface);
        content.setPadding(0, 0, 0, Ui.dp(this, 32));

        if (items.isEmpty()) {
            TextView empty = Ui.label(this, emptyMessage(), 14f, ZhihuReviewCardView.zhihuMuted(this), false);
            empty.setGravity(Gravity.CENTER);
            empty.setPadding(Ui.dp(this, 24), Ui.dp(this, 72), Ui.dp(this, 24), Ui.dp(this, 32));
            content.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }

        List<SimpleFeedModel.MessageItem> unreadItems = new ArrayList<>();
        List<SimpleFeedModel.MessageItem> pastItems = new ArrayList<>();
        for (SimpleFeedModel.MessageItem item : items) {
            if (item == null) continue;
            if (item.unread) unreadItems.add(item);
            else pastItems.add(item);
        }

        // Lazy scroll pagination with a 100-item soft cap so old history is never inflated until scrolled to.
        List<Object> entries = new ArrayList<>(items.size() + 3);
        if (!unreadItems.isEmpty() && !pastItems.isEmpty()) {
            entries.add(getString(R.string.simple_msg_section_unread));
            entries.addAll(unreadItems);
            entries.add(Boolean.TRUE); // section spacer band
            entries.add(getString(R.string.simple_msg_section_past));
            entries.addAll(pastItems);
        } else {
            if (unreadItems.isEmpty() && !pastItems.isEmpty()) {
                entries.add(getString(R.string.simple_msg_section_past));
            }
            entries.addAll(items);
        }
        activeEntries = entries;
        totalMessageItems = items.size();
        renderedEntryCount = 0;
        renderedMessageCount = 0;
        historyCap = HISTORY_SOFT_CAP;
        lastRenderedWasRow = false;
        loadMoreFooter = null;
        appendNextEntriesPage();
    }

    private void appendNextEntriesPage() {
        if (isFinishing() || isDestroyed()) return;
        if (loadMoreFooter != null) {
            content.removeView(loadMoreFooter);
            loadMoreFooter = null;
        }
        int appendedMessages = 0;
        while (renderedEntryCount < activeEntries.size()
                && appendedMessages < PAGE_SIZE
                && renderedMessageCount < historyCap) {
            Object entry = activeEntries.get(renderedEntryCount++);
            if (entry instanceof String) {
                addSectionHeader((String) entry);
                lastRenderedWasRow = false;
            } else if (entry == Boolean.TRUE) {
                View band = new View(this);
                band.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
                content.addView(band, Ui.lp(Ui.MATCH, Ui.dp(this, 8)));
                lastRenderedWasRow = false;
            } else if (entry instanceof SimpleFeedModel.MessageItem) {
                if (lastRenderedWasRow) {
                    content.addView(insetDivider(16));
                }
                content.addView(buildMessageRow((SimpleFeedModel.MessageItem) entry), Ui.lp(Ui.MATCH, Ui.WRAP));
                lastRenderedWasRow = true;
                appendedMessages++;
                renderedMessageCount++;
            }
        }
        int remainingMessages = Math.max(0, totalMessageItems - renderedMessageCount);
        if (remainingMessages > 0 && renderedEntryCount < activeEntries.size()) {
            boolean atSoftCap = renderedMessageCount >= historyCap;
            String label = atSoftCap
                    ? getString(R.string.simple_history_cap_footer, renderedMessageCount, totalMessageItems)
                    : getString(R.string.simple_load_more_items, remainingMessages);
            TextView footer = Ui.mediumLabel(this, label, 12.5f,
                    atSoftCap ? ZhihuReviewCardView.zhihuMuted(this) : ZhihuReviewCardView.zhihuBlue(this));
            footer.setGravity(Gravity.CENTER);
            footer.setPadding(Ui.dp(this, 16), Ui.dp(this, 16), Ui.dp(this, 16), Ui.dp(this, 16));
            Ui.clickable(footer, v -> {
                if (renderedMessageCount >= historyCap) {
                    historyCap += HISTORY_SOFT_CAP;
                }
                appendNextEntriesPage();
            });
            content.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));
            loadMoreFooter = footer;
        }
    }

    private void addSectionHeader(String title) {
        TextView header = Ui.label(this, title, 15f, ZhihuReviewCardView.zhihuTitle(this), true);
        header.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        header.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 8));
        content.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View buildMessageRow(SimpleFeedModel.MessageItem item) {
        LinearLayout row = Ui.column(this);
        row.setBackground(ZhihuReviewCardView.cardBackground(this, item.unread));
        row.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));

        // 1. Top line (original layout preserved): 36dp avatar + authorName + [AI] + #projectName pill + date/time below.
        //    Unread rows are highlighted via ARK's unified unread row background & 3dp left stripe (no redundant unread tag).
        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);

        String author = !safe(item.authorName).isEmpty() ? item.authorName.trim()
                : !safe(item.projectName).isEmpty() ? item.projectName.trim() : "ARK";
        header.addView(AvatarViews.create(this, author, item.rawAuthor, item.isAgent, 36),
                Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 0, 0, 10, 0));

        LinearLayout metaCol = Ui.column(this);
        LinearLayout nameLine = Ui.row(this);
        nameLine.setGravity(Gravity.CENTER_VERTICAL);

        TextView nameView = Ui.oneLine(Ui.label(this, author, 14.5f,
                item.isAgent ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuTitle(this), true));
        nameLine.addView(nameView, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (item.isAgent) {
            nameLine.addView(AvatarViews.aiBadge(this), Ui.margins(this, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        }

        String projectName = safe(item.projectName);
        if (!projectName.isEmpty()) {
            TextView projPill = Ui.oneLine(Ui.mediumLabel(this, "#" + projectName, 11f,
                    ZhihuReviewCardView.zhihuMuted(this)));
            projPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 4));
            projPill.setPadding(Ui.dp(this, 6), Ui.dp(this, 1.5f), Ui.dp(this, 6), Ui.dp(this, 1.5f));
            nameLine.addView(projPill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        nameLine.addView(new View(this), Ui.lp(0, 1, 1f));

        if (!item.unread) {
            TextView readPill = Ui.oneLine(Ui.label(this, getString(R.string.simple_msg_badge_read),
                    11f, ZhihuReviewCardView.zhihuMuted(this), false));
            readPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 4));
            readPill.setPadding(Ui.dp(this, 6), Ui.dp(this, 1.5f), Ui.dp(this, 6), Ui.dp(this, 1.5f));
            nameLine.addView(readPill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        metaCol.addView(nameLine, Ui.lp(Ui.MATCH, Ui.WRAP));

        String ago = Fmt.ago(this, safe(item.updatedAt));
        if (!ago.isEmpty()) {
            TextView timeView = Ui.oneLine(Ui.label(this, ago, 12f, ZhihuReviewCardView.zhihuMuted(this), false));
            metaCol.addView(timeView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        header.addView(metaCol, Ui.lp(0, Ui.WRAP, 1f));
        row.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 2. Content line (6dp below): action prefix + rich-rendered 15sp item.body (up to 6 lines)
        MessageActionLabels.PrefixKind prefixKind = MessageActionLabels.classify(item);
        CharSequence bodyLine = buildActionBodyText(this, item, prefixKind);
        if (bodyLine.length() > 0) {
            TextView bodyView = Ui.label(this, bodyLine, 15f, ZhihuReviewCardView.zhihuTitle(this), false);
            bodyView.setMaxLines(6);
            bodyView.setEllipsize(TextUtils.TruncateAt.END);
            bodyView.setLineSpacing(Ui.dp(this, 3f), 1f);
            row.addView(bodyView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }

        // 3. Quoted parent comment/message (ONLY if !item.parentBody.isEmpty(), 6dp below)
        String parentBody = safe(item.parentBody);
        if (!parentBody.isEmpty()) {
            TextView parentView = Ui.label(
                    this,
                    formatParentQuote(this, parentBody),
                    13.5f,
                    ZhihuReviewCardView.zhihuMuted(this),
                    false);
            parentView.setMaxLines(3);
            parentView.setEllipsize(TextUtils.TruncateAt.END);
            parentView.setLineSpacing(Ui.dp(this, 2.5f), 1f);
            row.addView(parentView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }

        // 4. Quoted target unit/session card (8dp below, Zhihu Fig 2 left-bordered quote card)
        String targetTitle = safe(item.title);
        String targetMeta = buildTargetMeta(item);
        boolean hasMedia = item.mediaUrls != null && !item.mediaUrls.isEmpty();
        if (!targetTitle.isEmpty() || !targetMeta.isEmpty() || hasMedia) {
            row.addView(buildQuoteCard(item, targetTitle, targetMeta),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        }

        // 5. Bottom right action pill (8dp below)
        LinearLayout footer = Ui.row(this);
        footer.setGravity(Gravity.END | Gravity.CENTER_VERTICAL);
        boolean sessionAction = SimpleFeedModel.MSG_CATEGORY_WAITING.equals(category)
                || SimpleFeedModel.MSG_CATEGORY_ERROR.equals(category)
                || item.isSessionTarget();
        if (sessionAction) {
            footer.addView(ZhihuReviewCardView.iconActionPill(
                    this,
                    0,
                    getString(R.string.simple_msg_open_session),
                    Color.WHITE,
                    ZhihuReviewCardView.zhihuBlue(this),
                    true,
                    () -> openMessageItem(item, false)),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        } else if (prefixKind.isViewOnlyAction()) {
            footer.addView(ZhihuReviewCardView.iconActionPill(
                    this,
                    0,
                    getString(R.string.open),
                    ZhihuReviewCardView.zhihuTitle(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> openMessageItem(item, false)),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        } else {
            footer.addView(ZhihuReviewCardView.iconActionPill(
                    this,
                    R.drawable.ic_zhihu_comment,
                    getString(R.string.notify_tag_reply),
                    ZhihuReviewCardView.zhihuTitle(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> openMessageItem(item, true)),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        row.addView(footer, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

        Ui.clickable(row, v -> openMessageItem(item, false));
        NodeMenu.attachFeedItem(this, row, item.toFeedItem(), () -> openMessageItem(item, false), Links.reloadRun(this));
        return row;
    }

    private View buildQuoteCard(SimpleFeedModel.MessageItem item, String targetTitle, String targetMeta) {
        LinearLayout quote = Ui.row(this);
        quote.setBaselineAligned(false);
        quote.setGravity(Gravity.CENTER_VERTICAL);

        boolean accentBar = SimpleFeedModel.MSG_CATEGORY_WAITING.equals(category)
                || SimpleFeedModel.MSG_CATEGORY_ERROR.equals(category)
                || item.isSessionTarget();
        int barColor = SimpleFeedModel.MSG_CATEGORY_ERROR.equals(category)
                ? Ui.semError(this)
                : SimpleFeedModel.MSG_CATEGORY_WAITING.equals(category)
                ? Ui.semWarn(this)
                : accentBar ? ZhihuReviewCardView.zhihuBlue(this) : Ui.border(this);

        View bar = new View(this);
        bar.setBackground(Ui.rounded(barColor, 0, this, 2));
        quote.addView(bar, Ui.lp(Math.max(2, Ui.dp(this, 2.5f)), Ui.MATCH));

        LinearLayout textCol = Ui.column(this);
        textCol.setPadding(Ui.dp(this, 10), Ui.dp(this, 2), 0, Ui.dp(this, 2));
        if (!targetTitle.isEmpty()) {
            TextView titleView = Ui.mediumLabel(this, targetTitle, 14f, ZhihuReviewCardView.zhihuTitle(this));
            titleView.setMaxLines(2);
            titleView.setEllipsize(TextUtils.TruncateAt.END);
            titleView.setLineSpacing(Ui.dp(this, 2), 1f);
            textCol.addView(titleView, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        if (!targetMeta.isEmpty()) {
            TextView metaView = Ui.oneLine(Ui.label(this, targetMeta, 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
            textCol.addView(metaView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
        }
        quote.addView(textCol, Ui.lp(0, Ui.WRAP, 1f));

        if (item.mediaUrls != null && !item.mediaUrls.isEmpty()) {
            SimpleFeedModel.MediaRef ref = item.mediaUrls.get(0);
            if (ref != null) {
                FrameLayout thumbWrap = new FrameLayout(this);
                thumbWrap.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                thumbWrap.setClipToOutline(true);

                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setContentDescription(!safe(ref.caption).isEmpty() ? ref.caption : targetTitle);
                thumbWrap.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

                if (ref.isVideo) {
                    if (!safe(ref.posterUrl).isEmpty()) {
                        Images.loadForProject(this, api, session, safe(item.projectId),
                                Links.absolute(this, ref.posterUrl), 240, thumb);
                    } else {
                        thumb.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                        String fallbackPoster = Images.videoThumbUrl(ref.url);
                        if (!fallbackPoster.isEmpty()) {
                            Images.loadForProject(this, api, session, safe(item.projectId),
                                    Links.absolute(this, fallbackPoster), 240, thumb);
                        }
                    }
                } else if (!safe(ref.url).isEmpty()) {
                    Images.loadForProject(this, api, session, safe(item.projectId),
                            Links.absolute(this, ref.url), 240, thumb);
                }

                quote.addView(thumbWrap, Ui.margins(this, Ui.dp(this, 60), Ui.dp(this, 44), 10, 0, 0, 0));
            }
        }
        return quote;
    }

    // --------------------------------------------------------- Click Routing

    private void openMessageItem(SimpleFeedModel.MessageItem item, boolean isReplyButton) {
        if (item == null) return;

        // Waiting / Error / Session targets ALWAYS jump straight to RunActivity
        if (SimpleFeedModel.MSG_CATEGORY_WAITING.equals(category)
                || SimpleFeedModel.MSG_CATEGORY_ERROR.equals(category)
                || item.isSessionTarget()) {
            if (item.isSessionTarget()) {
                SimpleFeedPage.openSessionDirectly(this, item.projectId, item.projectName,
                        item.sessionId, item.title);
                return;
            }
            markItemSeen(item);
            startActivity(SimpleFeedDetailActivity.intent(this, item.toFeedItem()));
            return;
        }

        // External agent replies open AgentConversationActivity
        if (item.isAgentReply() && !safe(item.agentTarget).isEmpty()) {
            markItemSeen(item);
            openAgentConversationDirectly(item);
            return;
        }

        // Standard unit comment replies & @mentions open SimpleFeedDetailActivity at exact comment
        markItemSeen(item);
        String action = isReplyButton ? SimpleFeedDetailActivity.ACTION_REPLY : "";
        startActivity(SimpleFeedDetailActivity.intentWithAction(this, item.toFeedItem(), action, true, item.commentId()));
    }

    private void markItemSeen(SimpleFeedModel.MessageItem item) {
        if (item == null) return;
        List<String> validKeys = SimpleFeedCache.validMessageSeenKeys(item);
        String projectId = safe(item.projectId);
        java.util.LinkedHashSet<String> localKeys = new java.util.LinkedHashSet<>(validKeys);
        if (item.mergedKeys != null) {
            for (String mk : item.mergedKeys) {
                if (!safe(mk).isEmpty()) localKeys.add(safe(mk));
            }
        }
        if (!safe(item.key).isEmpty()) localKeys.add(safe(item.key));

        java.util.LinkedHashSet<String> uids = new java.util.LinkedHashSet<>();
        if (item.mergedUnitUids != null) {
            for (String u : item.mergedUnitUids) {
                if (!safe(u).isEmpty()) uids.add(safe(u));
            }
        }
        if (!safe(item.unitUid).isEmpty()) uids.add(safe(item.unitUid));

        // Immediately mark ALL merged replies read in local board JSON, SWR cache & BadgeStore (0ms)
        boolean changed = SimpleFeedCache.mutateBoardRepliesRead(boardJson, projectId, localKeys, uids, false);
        SimpleFeedCache.markBoardRepliesRead(session, projectId, localKeys, uids);
        if (changed) {
            lastRenderedReadVer = -1L;
            parseAndRenderAsync(boardJson);
        }

        if (validKeys.isEmpty() || api == null) return;
        final com.masteryip.arkstudio.api.ArkClient client = api.copyWithTimeouts(6000, 12000);
        final AccountSession snapSession = session;
        SimpleFeedCache.submitBackground(() -> {
            try {
                org.json.JSONArray itemsArr = new org.json.JSONArray();
                org.json.JSONArray openedArr = new org.json.JSONArray();
                for (String vk : validKeys) {
                    itemsArr.put(vk);
                    if (!SimpleFeedCache.isReplyNeedsKey(vk)) {
                        openedArr.put(vk);
                    }
                }
                JSONObject body = new JSONObject().put("items", itemsArr);
                if (openedArr.length() > 0) {
                    body.put("opened", openedArr);
                }
                com.masteryip.arkstudio.api.ArkClient scoped = projectId.isEmpty()
                        ? client : client.forProject(projectId);
                scoped.post("/api/needs/seen", body);
                com.masteryip.arkstudio.api.ArkClient.clearReadCache();
                SimpleFeedCache.markStale();
                BadgeStore.get().invalidate();
                BadgeStore.get().refresh(snapSession, client, true);
            } catch (Exception ignored) {}
            return null;
        });
    }

    private void markAllCategoryRead() {
        SimpleFeedModel.MessageQueues queues = currentQueues != null
                ? currentQueues
                : SimpleFeedModel.parseMessageQueues(boardJson);
        List<SimpleFeedModel.MessageItem> items = queues != null ? queues.itemsForCategory(category) : Collections.emptyList();
        java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject = new java.util.LinkedHashMap<>();
        java.util.Map<String, java.util.LinkedHashSet<String>> sessionsByProject = new java.util.LinkedHashMap<>();
        java.util.LinkedHashSet<String> allKeys = new java.util.LinkedHashSet<>();
        java.util.LinkedHashSet<String> allUids = new java.util.LinkedHashSet<>();

        for (SimpleFeedModel.MessageItem it : items) {
            if (it == null) continue;
            String pid = safe(it.projectId);
            for (String vk : SimpleFeedCache.validMessageSeenKeys(it)) {
                keysByProject.computeIfAbsent(pid, k -> new java.util.LinkedHashSet<>()).add(vk);
                allKeys.add(vk);
            }
            if (it.mergedKeys != null) {
                for (String mk : it.mergedKeys) {
                    if (!safe(mk).isEmpty()) allKeys.add(safe(mk));
                }
            }
            if (!safe(it.key).isEmpty()) {
                allKeys.add(it.key.trim());
            }
            if (it.mergedUnitUids != null) {
                for (String u : it.mergedUnitUids) {
                    if (!safe(u).isEmpty()) allUids.add(safe(u));
                }
            }
            if (!safe(it.unitUid).isEmpty()) {
                allUids.add(it.unitUid.trim());
            }
            if (it.isSessionTarget() && !safe(it.sessionId).isEmpty()) {
                sessionsByProject.computeIfAbsent(pid, k -> new java.util.LinkedHashSet<>()).add(it.sessionId.trim());
                SimpleFeedCache.recordOptimisticReadSession(it.sessionId.trim());
            }
        }
        // Optimistically clear all red dots & badges in 0ms
        SimpleFeedCache.mutateBoardRepliesRead(boardJson, "", allKeys, allUids, false);
        SimpleFeedCache.markBoardRepliesRead(session, "", allKeys, allUids);
        render();
        toast(getString(R.string.simple_msg_marked_all_read));

        if ((keysByProject.isEmpty() && sessionsByProject.isEmpty()) || api == null) return;
        final com.masteryip.arkstudio.api.ArkClient client = api.copyWithTimeouts(6000, 12000);
        final AccountSession snapSession = session;
        SimpleFeedCache.submit(() -> {
            for (java.util.Map.Entry<String, java.util.LinkedHashSet<String>> e : keysByProject.entrySet()) {
                try {
                    org.json.JSONArray itemsArr = new org.json.JSONArray();
                    org.json.JSONArray openedArr = new org.json.JSONArray();
                    for (String k : e.getValue()) {
                        if (!SimpleFeedCache.isValidNeedsKey(k)) continue;
                        itemsArr.put(k);
                        if (!SimpleFeedCache.isReplyNeedsKey(k)) openedArr.put(k);
                    }
                    if (itemsArr.length() == 0) continue;
                    JSONObject body = new JSONObject().put("items", itemsArr);
                    if (openedArr.length() > 0) body.put("opened", openedArr);
                    com.masteryip.arkstudio.api.ArkClient scoped = e.getKey().isEmpty()
                            ? client : client.forProject(e.getKey());
                    scoped.post("/api/needs/seen", body);
                } catch (Exception ignored) {}
            }
            for (java.util.Map.Entry<String, java.util.LinkedHashSet<String>> e : sessionsByProject.entrySet()) {
                try {
                    org.json.JSONArray arr = new org.json.JSONArray();
                    for (String sid : e.getValue()) arr.put(sid);
                    if (arr.length() == 0) continue;
                    com.masteryip.arkstudio.api.ArkClient scoped = e.getKey().isEmpty()
                            ? client : client.forProject(e.getKey());
                    scoped.post("/api/agent-sessions/notices", new JSONObject().put("seen", arr));
                } catch (Exception ignored) {}
            }
            com.masteryip.arkstudio.api.ArkClient.clearReadCache();
            SimpleFeedCache.markStale();
            try {
                JSONObject freshBoard = client.get("/api/me/board?fresh=1");
                if (freshBoard != null) {
                    SimpleFeedCache.saveBoard(client, snapSession, freshBoard);
                }
            } catch (Exception ignored) {}
            BadgeStore.get().invalidate();
            BadgeStore.get().refresh(snapSession, client, true);
            return null;
        });
    }

    private void openAgentConversationDirectly(SimpleFeedModel.MessageItem item) {
        String label = !safe(item.authorName).isEmpty() ? item.authorName
                : !safe(item.title).isEmpty() ? item.title : item.agentTarget;
        Intent dest = new Intent(this, AgentConversationActivity.class)
                .putExtra("target", item.agentTarget)
                .putExtra("label", label)
                .putExtra("unit", safe(item.unitUid));
        String targetProj = safe(item.projectId);
        if (!targetProj.isEmpty()) {
            dest.putExtra("project_id", targetProj);
        }
        startActivity(dest);
    }

    // --------------------------------------------------------- Text Formatting Helpers

    private static String buildTargetMeta(SimpleFeedModel.MessageItem item) {
        StringBuilder sb = new StringBuilder();
        String proj = safe(item.projectName);
        if (!proj.isEmpty()) {
            sb.append('#').append(proj);
        }
        String rgId = safe(item.reviewGroupId);
        if (!rgId.isEmpty() && item.mergedUnitUids != null && item.mergedUnitUids.size() > 1) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(rgId).append(" · ");
            if (item.mergedUnitUids.size() <= 3) {
                for (int i = 0; i < item.mergedUnitUids.size(); i++) {
                    if (i > 0) sb.append(", ");
                    sb.append(item.mergedUnitUids.get(i));
                }
            } else {
                sb.append(item.mergedUnitUids.get(0))
                        .append(" 等 ")
                        .append(item.mergedUnitUids.size())
                        .append(" 个任务");
            }
            return sb.toString();
        }
        String ref = !safe(item.unitUid).isEmpty() ? item.unitUid.trim() : safe(item.sessionId);
        if (!ref.isEmpty()) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(ref);
        }
        return sb.toString();
    }

    private View insetDivider(int startDp) {
        View line = Ui.divider(this);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(Ui.MATCH, Math.max(1, Ui.dp(this, 1) / 2));
        lp.setMarginStart(Ui.dp(this, startDp));
        line.setLayoutParams(lp);
        return line;
    }

    private static final int[] PREFIX_RES = {
            R.string.simple_msg_reply_prefix, R.string.simple_msg_mention_prefix, R.string.notify_tag_reply,
            R.string.simple_msg_waiting_prefix, R.string.simple_msg_error_prefix, R.string.needs_outcome_decided,
            R.string.needs_outcome_accepted, R.string.needs_approved, R.string.needs_outcome_accepted,
            R.string.needs_approved, R.string.needs_outcome_sent_back, R.string.needs_outcome_sent_back,
            R.string.simple_card_status_handled
    };

    private static SpannableStringBuilder spliceTemplate(String raw, CharSequence inner, int muted, boolean tintOuter) {
        String ph = raw.contains("%1$s") ? "%1$s" : (raw.contains("%s") ? "%s" : null);
        if (ph == null) return null;
        int idx = raw.indexOf(ph), afterStart = idx + ph.length();
        SpannableStringBuilder sb = new SpannableStringBuilder();
        if (idx > 0) {
            sb.append(raw, 0, idx);
            if (tintOuter) sb.setSpan(new ForegroundColorSpan(muted), 0, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        if (inner.length() > 0) sb.append(inner);
        if (afterStart < raw.length()) {
            int s = sb.length();
            sb.append(raw, afterStart, raw.length());
            if (tintOuter) sb.setSpan(new ForegroundColorSpan(muted), s, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        return sb;
    }

    private static CharSequence buildActionBodyText(Context ctx, SimpleFeedModel.MessageItem item, MessageActionLabels.PrefixKind k) {
        String body = safe(item == null ? null : item.body);
        CharSequence richBody = body.isEmpty() ? "" : MarkdownView.spannedPreview(ctx, body);
        int ord = k == null ? 0 : k.ordinal();
        String rawPrefix = ctx.getString(ord >= 0 && ord < PREFIX_RES.length ? PREFIX_RES[ord] : R.string.simple_msg_reply_prefix);
        if (k == MessageActionLabels.PrefixKind.OWNER_AUTO_ACCEPTED || k == MessageActionLabels.PrefixKind.OWNER_AUTO_APPROVED) {
            rawPrefix += " · " + ctx.getString(R.string.simple_msg_assistant);
        } else if (k == MessageActionLabels.PrefixKind.OWNER_SENT_BACK_APPROVAL) {
            rawPrefix += " · " + ctx.getString(R.string.notify_tag_approval);
        }
        int muted = ZhihuReviewCardView.zhihuMuted(ctx);
        SpannableStringBuilder sb = spliceTemplate(rawPrefix, richBody, muted, true);
        if (sb != null) return sb;
        sb = new SpannableStringBuilder();
        if (!rawPrefix.isEmpty()) {
            sb.append(rawPrefix);
            if (richBody.length() > 0) {
                char last = rawPrefix.charAt(rawPrefix.length() - 1);
                if (last == ':') sb.append(' ');
                else if (last != '：') sb.append(last > 127 ? "：" : ": ");
            }
            sb.setSpan(new ForegroundColorSpan(muted), 0, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        return richBody.length() > 0 ? sb.append(richBody) : sb;
    }

    private static CharSequence formatParentQuote(Context ctx, String parentBody) {
        CharSequence richParent = MarkdownView.spannedPreview(ctx, parentBody);
        String raw = ctx.getString(R.string.simple_msg_parent_quote);
        SpannableStringBuilder spliced = spliceTemplate(raw, richParent, 0, false);
        return spliced != null ? spliced : new SpannableStringBuilder(raw).append(richParent);
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
