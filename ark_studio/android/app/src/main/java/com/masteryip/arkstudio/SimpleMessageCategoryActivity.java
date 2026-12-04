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
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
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
    private static final int COLOR_BADGE_RED = 0xFFEF4444;

    private String category = SimpleFeedModel.MSG_CATEGORY_REPLY;
    private JSONObject boardJson;
    private boolean fetching;
    private boolean resumedOnce;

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
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
        if (warm != null && warm.board != null) {
            boardJson = warm.board;
            render();
        } else {
            content.removeAllViews();
            content.setPadding(0, 0, 0, Ui.dp(this, 24));
            content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 6),
                    Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        fetchBoard(false, boardJson != null);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready()) return;
        if (resumedOnce) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
            if (warm != null && warm.board != null) {
                boardJson = warm.board;
                render();
            }
            fetchBoard(true, true);
        }
        resumedOnce = true;
    }

    @Override
    protected void reload() {
        fetchBoard(true, false);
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
        Async.run(this, () -> api.copyWithTimeouts(6000, 12000).get(path), data -> {
            fetching = false;
            doneRefreshing();
            if (data != null) {
                boardJson = data;
                render();
            }
        }, err -> {
            fetching = false;
            doneRefreshing();
            if (err.isSignedOut()) {
                signedOut();
            } else if (boardJson == null) {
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

    private int prefixResForCategory() {
        switch (category) {
            case SimpleFeedModel.MSG_CATEGORY_MENTION:
                return R.string.simple_msg_mention_prefix;
            case SimpleFeedModel.MSG_CATEGORY_WAITING:
                return R.string.simple_msg_waiting_prefix;
            case SimpleFeedModel.MSG_CATEGORY_ERROR:
                return R.string.simple_msg_error_prefix;
            default:
                return R.string.simple_msg_reply_prefix;
        }
    }

    private void render() {
        content.removeAllViews();
        int surface = ZhihuReviewCardView.zhihuSurface(this);
        scroll.setBackgroundColor(surface);
        content.setBackgroundColor(surface);
        content.setPadding(0, 0, 0, Ui.dp(this, 32));

        SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(boardJson);
        SimpleFeedModel.MessageQueues queues = parsed != null ? parsed : SimpleFeedModel.MessageQueues.EMPTY;
        List<SimpleFeedModel.MessageItem> items = queues.itemsForCategory(category);
        if (items == null) items = Collections.emptyList();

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

        if (!unreadItems.isEmpty() && !pastItems.isEmpty()) {
            addSectionHeader(getString(R.string.simple_msg_section_unread));
            addItemList(unreadItems);

            View band = new View(this);
            band.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
            content.addView(band, Ui.lp(Ui.MATCH, Ui.dp(this, 8)));

            addSectionHeader(getString(R.string.simple_msg_section_past));
            addItemList(pastItems);
        } else {
            addItemList(items);
        }
    }

    private void addSectionHeader(String title) {
        TextView header = Ui.label(this, title, 15f, ZhihuReviewCardView.zhihuTitle(this), true);
        header.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        header.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 8));
        content.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void addItemList(List<SimpleFeedModel.MessageItem> items) {
        for (int i = 0; i < items.size(); i++) {
            SimpleFeedModel.MessageItem item = items.get(i);
            if (item == null) continue;
            if (i > 0) {
                content.addView(insetDivider(16));
            }
            content.addView(buildMessageRow(item), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private View buildMessageRow(SimpleFeedModel.MessageItem item) {
        LinearLayout row = Ui.column(this);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        row.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));

        // 1. Top line: 36dp monogram avatar + bold 14.5sp authorName + #projectName pill + date/time + unread dot
        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);

        String author = !safe(item.authorName).isEmpty() ? item.authorName.trim()
                : !safe(item.projectName).isEmpty() ? item.projectName.trim() : "ARK";
        header.addView(ZhihuReviewCardView.monogramAvatar(this, author, 36),
                Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 0, 0, 10, 0));

        LinearLayout metaCol = Ui.column(this);
        LinearLayout nameLine = Ui.row(this);
        nameLine.setGravity(Gravity.CENTER_VERTICAL);

        TextView nameView = Ui.oneLine(Ui.label(this, author, 14.5f, ZhihuReviewCardView.zhihuTitle(this), true));
        nameLine.addView(nameView, Ui.lp(Ui.WRAP, Ui.WRAP));

        String projectName = safe(item.projectName);
        if (!projectName.isEmpty()) {
            TextView projPill = Ui.oneLine(Ui.mediumLabel(this, "#" + projectName, 11f,
                    ZhihuReviewCardView.zhihuMuted(this)));
            projPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 4));
            projPill.setPadding(Ui.dp(this, 6), Ui.dp(this, 1.5f), Ui.dp(this, 6), Ui.dp(this, 1.5f));
            nameLine.addView(projPill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        nameLine.addView(new View(this), Ui.lp(0, 1, 1f));

        if (item.unread) {
            View dot = new View(this);
            GradientDrawable d = new GradientDrawable();
            d.setShape(GradientDrawable.OVAL);
            d.setColor(COLOR_BADGE_RED);
            dot.setBackground(d);
            int size = Ui.dp(this, 7);
            nameLine.addView(dot, Ui.margins(this, size, size, 6, 0, 0, 0));
        }
        metaCol.addView(nameLine, Ui.lp(Ui.MATCH, Ui.WRAP));

        String ago = Fmt.ago(this, safe(item.updatedAt));
        if (!ago.isEmpty()) {
            TextView timeView = Ui.oneLine(Ui.label(this, ago, 12f, ZhihuReviewCardView.zhihuMuted(this), false));
            metaCol.addView(timeView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        header.addView(metaCol, Ui.lp(0, Ui.WRAP, 1f));
        row.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 2. Content line (6dp below): action prefix + crisp 15sp item.body (up to 5 lines)
        CharSequence bodyLine = buildActionBodyText(item);
        if (bodyLine.length() > 0) {
            TextView bodyView = Ui.label(this, bodyLine, 15f, ZhihuReviewCardView.zhihuTitle(this), false);
            bodyView.setMaxLines(5);
            bodyView.setEllipsize(TextUtils.TruncateAt.END);
            bodyView.setLineSpacing(Ui.dp(this, 2.5f), 1f);
            row.addView(bodyView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }

        // 3. Quoted parent comment (ONLY if !item.parentBody.isEmpty(), 6dp below)
        String parentBody = safe(item.parentBody);
        if (!parentBody.isEmpty()) {
            TextView parentView = Ui.label(this, formatParentQuote(parentBody), 13.5f,
                    ZhihuReviewCardView.zhihuMuted(this), false);
            parentView.setMaxLines(2);
            parentView.setEllipsize(TextUtils.TruncateAt.END);
            parentView.setLineSpacing(Ui.dp(this, 2), 1f);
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
        } else {
            footer.addView(ZhihuReviewCardView.iconActionPill(
                    this,
                    R.drawable.ic_zhihu_comment,
                    getString(R.string.simple_action_reply),
                    ZhihuReviewCardView.zhihuTitle(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> openMessageItem(item, true)),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        row.addView(footer, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

        Ui.clickable(row, v -> openMessageItem(item, false));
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
                ? COLOR_BADGE_RED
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

        // Standard unit comment replies & @mentions open SimpleFeedDetailActivity at comments
        markItemSeen(item);
        String action = isReplyButton ? SimpleFeedDetailActivity.ACTION_REPLY : "";
        startActivity(SimpleFeedDetailActivity.intentWithAction(this, item.toFeedItem(), action, true));
    }

    private void markItemSeen(SimpleFeedModel.MessageItem item) {
        if (item == null) return;
        String key = safe(item.key);
        String unitUid = safe(item.unitUid);
        String projectId = safe(item.projectId);
        List<String> keys = key.isEmpty() ? Collections.emptyList() : Collections.singletonList(key);
        List<String> uids = unitUid.isEmpty() ? Collections.emptyList() : Collections.singletonList(unitUid);

        // Immediately mark read in local board JSON & SWR cache so unread dot clears on first tap
        boolean changed = SimpleFeedCache.mutateBoardRepliesRead(boardJson, projectId, keys, uids, false);
        SimpleFeedCache.markBoardRepliesRead(session, projectId, keys, uids);
        if (changed) {
            render();
        }

        org.json.JSONArray arr = new org.json.JSONArray();
        if (!key.isEmpty()) arr.put(key);
        if (!unitUid.isEmpty()) arr.put("u:" + unitUid);
        if (arr.length() == 0 || api == null) return;

        final com.masteryip.arkstudio.api.ArkClient client = api.copyWithTimeouts(6000, 12000);
        final AccountSession snapSession = session;
        SimpleFeedCache.submit(() -> {
            try {
                JSONObject body = new JSONObject().put("items", arr).put("opened", arr);
                String path = projectId.isEmpty()
                        ? "/api/needs/seen"
                        : "/api/needs/seen?project=" + com.masteryip.arkstudio.api.ArkClient.enc(projectId);
                client.postNoInvalidate(path, body);
                BadgeStore.get().invalidate();
                BadgeStore.get().refresh(snapSession, client, true);
            } catch (Exception ignored) {}
            return null;
        });
    }

    private void markAllCategoryRead() {
        SimpleFeedModel.MessageQueues queues = SimpleFeedModel.parseMessageQueues(boardJson);
        List<SimpleFeedModel.MessageItem> items = queues.itemsForCategory(category);
        java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject = new java.util.LinkedHashMap<>();
        java.util.LinkedHashSet<String> allKeys = new java.util.LinkedHashSet<>();
        java.util.LinkedHashSet<String> allUids = new java.util.LinkedHashSet<>();

        for (SimpleFeedModel.MessageItem it : items) {
            if (!it.unread) continue;
            String pid = safe(it.projectId);
            java.util.LinkedHashSet<String> set = keysByProject.computeIfAbsent(pid, k -> new java.util.LinkedHashSet<>());
            if (!safe(it.key).isEmpty()) {
                set.add(it.key.trim());
                allKeys.add(it.key.trim());
            }
            if (!safe(it.unitUid).isEmpty()) {
                set.add("u:" + it.unitUid.trim());
                allUids.add(it.unitUid.trim());
            }
        }
        SimpleFeedCache.mutateBoardRepliesRead(boardJson, "", allKeys, allUids, false);
        SimpleFeedCache.markBoardRepliesRead(session, "", allKeys, allUids);
        render();
        toast(getString(R.string.simple_msg_marked_all_read));

        if (keysByProject.isEmpty() || api == null) return;
        final com.masteryip.arkstudio.api.ArkClient client = api.copyWithTimeouts(6000, 12000);
        final AccountSession snapSession = session;
        SimpleFeedCache.submit(() -> {
            for (java.util.Map.Entry<String, java.util.LinkedHashSet<String>> e : keysByProject.entrySet()) {
                try {
                    org.json.JSONArray arr = new org.json.JSONArray();
                    for (String k : e.getValue()) arr.put(k);
                    JSONObject body = new JSONObject().put("items", arr).put("opened", arr);
                    String path = e.getKey().isEmpty()
                            ? "/api/needs/seen"
                            : "/api/needs/seen?project=" + com.masteryip.arkstudio.api.ArkClient.enc(e.getKey());
                    client.postNoInvalidate(path, body);
                } catch (Exception ignored) {}
            }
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
        if (targetProj.isEmpty() || session == null || targetProj.equals(session.projectId)) {
            startActivity(dest);
            return;
        }
        AccountSession current = session;
        Async.run(this, () -> {
            JSONObject switched = api.post("/api/mobile/session/project",
                    new JSONObject()
                            .put("project_id", targetProj)
                            .put("permission", current.permission));
            return current.withProject(
                    switched.optString("project_id", targetProj),
                    switched.optString("project", safe(item.projectName).isEmpty() ? targetProj : item.projectName),
                    switched.optString("permission", current.permission),
                    switched.optString("access", current.projectAccess));
        }, updated -> {
            session = updated;
            api = Accounts.client(updated);
            Accounts.update(this, updated);
            BadgeStore.get().invalidate();
            startActivity(dest);
        }, this::toastError);
    }

    // --------------------------------------------------------- Text Formatting Helpers

    private CharSequence buildActionBodyText(SimpleFeedModel.MessageItem item) {
        String body = safe(item.body);
        int prefixRes = prefixResForCategory();
        String rawPrefix = getString(prefixRes);

        if (rawPrefix.contains("%1$s") || rawPrefix.contains("%s")) {
            return getString(prefixRes, body);
        }

        SpannableStringBuilder sb = new SpannableStringBuilder();
        if (!rawPrefix.isEmpty()) {
            sb.append(rawPrefix);
            if (!body.isEmpty() && !rawPrefix.endsWith(":") && !rawPrefix.endsWith("：")) {
                char last = rawPrefix.charAt(rawPrefix.length() - 1);
                sb.append(last > 127 ? "：" : ": ");
            } else if (!body.isEmpty() && rawPrefix.endsWith(":")) {
                sb.append(' ');
            }
            sb.setSpan(new ForegroundColorSpan(ZhihuReviewCardView.zhihuMuted(this)),
                    0, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        if (!body.isEmpty()) {
            sb.append(body);
        }
        return sb;
    }

    private String formatParentQuote(String parentBody) {
        String raw = getString(R.string.simple_msg_parent_quote);
        if (raw.contains("%1$s") || raw.contains("%s")) {
            return getString(R.string.simple_msg_parent_quote, parentBody);
        }
        return raw.isEmpty() ? parentBody : (raw + parentBody);
    }

    private static String buildTargetMeta(SimpleFeedModel.MessageItem item) {
        StringBuilder sb = new StringBuilder();
        String proj = safe(item.projectName);
        if (!proj.isEmpty()) {
            sb.append('#').append(proj);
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

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
