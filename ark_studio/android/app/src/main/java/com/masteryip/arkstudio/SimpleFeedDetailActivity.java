/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.provider.OpenableColumns;
import android.text.Editable;
import android.text.InputType;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.text.style.ClickableSpan;
import android.util.Base64;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.view.inputmethod.InputMethodManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.CommentThreads;
import com.masteryip.arkstudio.model.NeedsCards;
import com.masteryip.arkstudio.model.ReviewNote;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.AdaptiveLayout;
import com.masteryip.arkstudio.ui.AdaptiveWidth;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.MarkdownTables;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URLDecoder;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Authentic Zhihu Mobile App-style content detail & review screen for Simple Mode (T-0273).
 *
 * <ul>
 *   <li>Pure white/dark editorial reading canvas with 18dp horizontal margins, 21sp bold headline,
 *       36dp circular author avatar block + status pill, soft {@code #F0F6FF} review focus callout
 *       with 3dp left {@code #0066FF} accent bar, 16sp 1.65x line-height prose, and 8dp
 *       {@code #F6F6F6} section break before Zhihu-style comment floors.</li>
 *   <li>Floating {@code ↓ 一键到底} / {@code ↑ 回到顶部} pill pinned above the sticky bar.</li>
 *   <li>Signature Zhihu sticky bottom bar with asymmetric blue capsule pair
 *       ({@code ▲ 接受/批准} + {@code ▼ 退回}) and comment/write-comment controls.</li>
 *   <li>100% isolated inside Simple Mode: never leaks to Full Mode Node/Task/Research screens.</li>
 * </ul>
 */
public class SimpleFeedDetailActivity extends BaseActivity {
    static final String EXTRA_TARGET_KIND = "target_kind";
    static final String EXTRA_PROJECT_ID = "project_id";
    static final String EXTRA_PROJECT_NAME = "project_name";
    static final String EXTRA_UID = "uid";
    static final String EXTRA_UNIT_UID = "unit_uid";
    static final String EXTRA_REVIEW_GROUP_ID = "review_group_id";
    static final String EXTRA_TITLE = "title";
    static final String EXTRA_KIND = "kind";
    static final String EXTRA_UNIT_TYPE = "unit_type";
    static final String EXTRA_STATUS = "status";
    static final String EXTRA_REVIEW_KIND = "review_kind";
    static final String EXTRA_COMMENT_COUNT = "comment_count";
    static final String EXTRA_REVIEW_NOTE = "review_note";
    static final String EXTRA_BODY = "body";
    static final String EXTRA_UPDATED_AT = "updated_at";
    static final String EXTRA_AUTHOR = "author";
    static final String EXTRA_AUTHOR_SESSION_ID = "author_session_id";
    static final String EXTRA_MEDIA_JSON = "media_json";
    static final String EXTRA_RAW_ITEM_JSON = "raw_item_json";
    static final String EXTRA_MEMBER_UIDS = "member_uids";
    static final String EXTRA_SCROLL_TO_COMMENTS = "scroll_to_comments";
    static final String EXTRA_TARGET_COMMENT_ID = "target_comment_id";
    static final String EXTRA_UNREAD = "unread";
    static final String EXTRA_SEEN_KEYS = "seen_keys";
    static final String EXTRA_AUTO_ACTION = "auto_action";
    static final String ACTION_APPROVE = "approve";
    static final String ACTION_ACCEPT = "accept";
    static final String ACTION_SEND_BACK = "send_back";
    static final String ACTION_DECIDE = "decide", ACTION_ABANDON = "abandon";
    static final String ACTION_REPLY = "reply";

    /** Bumped after any mutation so feed/review pages refresh on resume. */
    static volatile long mutationVersion = 0L;

    SimpleFeedModel.TargetKind targetKind = SimpleFeedModel.TargetKind.PREVIEW_ONLY;
    String targetProjectId = "";
    String targetProjectName = "";
    private String displayUid = "";
    String unitUid = "";
    String reviewGroupId = "";
    String initialTitle = "";
    String initialKind = SimpleFeedModel.KIND_OTHER;
    private String initialUnitType = "";
    private String initialStatus = "";
    private String initialReviewKind = "";
    private int initialCommentCount = 0;
    private String initialReviewNote = "";
    private String initialBody = "";
    private String initialUpdatedAt = "";
    private String initialAuthor = "";
    private String initialAuthorSessionId = "";
    private boolean pendingScrollToComments = false;
    private long pendingTargetCommentId = -1L;
    private String pendingAnchor = "";
    private String pendingAutoAction = "";
    private final List<SimpleFeedModel.MediaRef> initialMedia = new ArrayList<>();
    final List<String> autoGroupMemberUids = new ArrayList<>();
    JSONObject initialRawItem;

    JSONObject loadedUnit;
    JSONObject loadedReview;
    JSONObject loadedReviewGroup;
    private JSONObject loadedReviewGroupMemberUnit;
    private JSONArray loadedReviewGroupMemberUnits;
    final List<JSONObject> loadedAutoGroupMembers = new ArrayList<>();
    private NeedsCards.Card loadedAutoGroupCard;
    private boolean autoGroupLoaded = false;
    boolean detailLoadAttempted = false;
    long seenMutationVersion = 0L;
    private int loadGeneration;

    int getLoadGeneration() {
        return loadGeneration;
    }

    void onUnitResolved(JSONObject unit, JSONObject review) {
        loadedUnit = unit;
        loadedReview = review;
        BadgeStore.get().markUnitOpenedForProject(session, api, effectiveProjectId(), "u:" + unitUid);
        renderLoadedUnit();
        if (!pendingAnchor.isEmpty()) {
            final String anchor = pendingAnchor;
            pendingAnchor = "";
            postActionIfAlive(() -> SimpleDetailLinkNavigator.scrollToAnchor(this, anchor), 180);
        }
    }

    private static final int DRAWER_TAB_COMMENTS = 0;
    private static final int DRAWER_TAB_ATTACHMENTS = 1;

    private TextView scrollJumpBtn;
    private ImageView topDispatchBtn;
    private boolean nearBottom;
    private LinearLayout stickyBar;
    private View stickyDivider;
    private View commentsSectionAnchor;
    private LinearLayout commentsHostContainer;
    private LinearLayout attachmentsHostContainer;
    JSONArray latestComments;
    final Set<Long> expandedReplyThreads = new HashSet<>();
    final Set<Long> expandedLongComments = new HashSet<>();
    long highlightedCommentId = -1L;
    boolean showResolvedComments = false;
    SimpleCommentModel.SortMode commentSortMode = SimpleCommentModel.SortMode.DEFAULT;

    private final SimpleDetailCommentComposer commentComposer = new SimpleDetailCommentComposer(this);
    private final AutoApprovalUi.DetailController autoApproval = new AutoApprovalUi.DetailController(this);
    LinearLayout undoBar;
    Runnable undoHideTask;

    // Zhihu Fig 3/4 draggable half-expanded -> full bottom-sheet drawer for Comments & Attachments
    private View drawerScrim;
    private LinearLayout drawerSheet;
    private LinearLayout drawerHeaderTabs;
    android.widget.ScrollView drawerScroll;
    LinearLayout drawerBody;
    private LinearLayout drawerFooter;
    private boolean drawerOpen = false;
    private boolean drawerFullExpanded = false;
    private int drawerTab = DRAWER_TAB_COMMENTS;
    private float drawerDragStartRawY;
    private int drawerDragStartHeight;

    public static Intent intent(Context c, SimpleFeedModel.FeedItem item) {
        Intent in = new Intent(c, SimpleFeedDetailActivity.class);
        if (item == null) return in;
        in.putExtra(EXTRA_UNREAD, item.unread);
        ArrayList<String> seenKeys = new ArrayList<>(SimpleFeedCache.collectSeenKeys(item));
        if (!seenKeys.isEmpty()) in.putStringArrayListExtra(EXTRA_SEEN_KEYS, seenKeys);
        in.putExtra(EXTRA_TARGET_KIND, item.targetKind.name());
        in.putExtra(EXTRA_PROJECT_ID, item.projectId);
        in.putExtra(EXTRA_PROJECT_NAME, item.projectName);
        in.putExtra(EXTRA_UID, item.uid);
        in.putExtra(EXTRA_UNIT_UID, item.unitUid);
        in.putExtra(EXTRA_REVIEW_GROUP_ID, item.reviewGroupId);
        in.putExtra(EXTRA_TITLE, item.title);
        in.putExtra(EXTRA_KIND, item.kind);
        in.putExtra(EXTRA_UNIT_TYPE, item.unitType);
        in.putExtra(EXTRA_STATUS, item.status);
        in.putExtra(EXTRA_REVIEW_KIND, item.reviewKind);
        in.putExtra(EXTRA_COMMENT_COUNT, item.commentCount);
        in.putExtra(EXTRA_REVIEW_NOTE, item.reviewNote);
        in.putExtra(EXTRA_BODY, item.bodyText);
        in.putExtra(EXTRA_UPDATED_AT, item.updatedAt);
        in.putExtra(EXTRA_AUTHOR, item.authorLabel);
        in.putExtra(EXTRA_AUTHOR_SESSION_ID, item.authorSessionId);
        if (!item.mediaUrls.isEmpty()) {
            JSONArray arr = new JSONArray();
            for (SimpleFeedModel.MediaRef ref : item.mediaUrls) {
                try {
                    arr.put(new JSONObject()
                            .put("url", ref.url)
                            .put("caption", ref.caption)
                            .put("is_video", ref.isVideo)
                            .put("poster_url", ref.posterUrl)
                            .put("media_id", ref.mediaId)
                            .put("created_at", ref.createdAt)
                            .put("is_new", ref.isNew));
                } catch (JSONException ignored) {}
            }
            in.putExtra(EXTRA_MEDIA_JSON, arr.toString());
        }
        if (item.rawItem != null) {
            in.putExtra(EXTRA_RAW_ITEM_JSON, item.rawItem.toString());
        }
        if (!item.groupMemberUids.isEmpty()) {
            in.putStringArrayListExtra(EXTRA_MEMBER_UIDS, new ArrayList<>(item.groupMemberUids));
        }
        return in;
    }

    /** Launches detail view optionally scrolled to comments or triggering an inline Zhihu action. */
    public static Intent intentWithAction(Context c, SimpleFeedModel.FeedItem item,
                                          String autoAction, boolean scrollToComments) {
        return intentWithAction(c, item, autoAction, scrollToComments, -1L);
    }

    /** Launches detail view targeting an exact comment ID for auto-expand, scroll &amp; focus highlight. */
    public static Intent intentWithAction(Context c, SimpleFeedModel.FeedItem item,
                                          String autoAction, boolean scrollToComments, long targetCommentId) {
        Intent in = intent(c, item);
        if (autoAction != null && !autoAction.isEmpty()) in.putExtra(EXTRA_AUTO_ACTION, autoAction);
        if (scrollToComments || targetCommentId > 0) in.putExtra(EXTRA_SCROLL_TO_COMMENTS, true);
        if (targetCommentId > 0) in.putExtra(EXTRA_TARGET_COMMENT_ID, targetCommentId);
        return in;
    }

    /** Convenience launcher for opening a known unit inside Simple Mode (e.g. links, create, notifications). */
    public static Intent intentForUnit(Context c, String projectId, String projectName,
                                       String uid, String title, String unitType) {
        String cleanUid = safe(uid);
        if (isReviewGroupRef(cleanUid)) {
            return intentForReviewGroup(c, projectId, projectName, cleanUid, title, "");
        }
        Intent in = new Intent(c, SimpleFeedDetailActivity.class);
        in.putExtra(EXTRA_TARGET_KIND, SimpleFeedModel.TargetKind.UNIT.name());
        in.putExtra(EXTRA_PROJECT_ID, safe(projectId));
        in.putExtra(EXTRA_PROJECT_NAME, safe(projectName));
        in.putExtra(EXTRA_UID, cleanUid);
        in.putExtra(EXTRA_UNIT_UID, cleanUid);
        in.putExtra(EXTRA_TITLE, safe(title).isEmpty() ? cleanUid : safe(title));
        in.putExtra(EXTRA_UNIT_TYPE, safe(unitType));
        in.putExtra(EXTRA_KIND, "decision".equalsIgnoreCase(unitType)
                ? SimpleFeedModel.KIND_DECISION : SimpleFeedModel.KIND_OTHER);
        return in;
    }

    /** Convenience launcher for opening a Review Group ({@code RG-n}) natively via {@code GET /api/reviews/{id}}. */
    public static Intent intentForReviewGroup(Context c, String projectId, String projectName,
                                              String rgId, String title, String reviewKind) {
        String cleanId = safe(rgId);
        Intent in = new Intent(c, SimpleFeedDetailActivity.class);
        in.putExtra(EXTRA_TARGET_KIND, SimpleFeedModel.TargetKind.REVIEW_GROUP.name());
        in.putExtra(EXTRA_PROJECT_ID, safe(projectId));
        in.putExtra(EXTRA_PROJECT_NAME, safe(projectName));
        in.putExtra(EXTRA_UID, cleanId);
        in.putExtra(EXTRA_REVIEW_GROUP_ID, cleanId);
        in.putExtra(EXTRA_TITLE, safe(title).isEmpty() ? cleanId : safe(title));
        in.putExtra(EXTRA_UNIT_TYPE, "review_group");
        in.putExtra(EXTRA_KIND, "approval".equalsIgnoreCase(safe(reviewKind))
                ? SimpleFeedModel.KIND_APPROVAL : SimpleFeedModel.KIND_DELIVERY);
        return in;
    }

    static boolean isReviewGroupRef(String ref) {
        if (ref == null) return false;
        return ref.trim().toUpperCase(Locale.ROOT).matches("^RG-\\d{1,10}$");
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        commentSortMode = UiModeStore.getContentSortMode(this);
        readExtras();
        // Scope this activity's HTTP client to the tapped card's project via X-ARK-Project
        // without ever switching or mutating the user's current working project.
        if (!targetProjectId.isEmpty() && !targetProjectId.equals(session.projectId)) {
            api = api.forProject(targetProjectId);
        }
        if (savedInstanceState == null && getIntent().getBooleanExtra(EXTRA_UNREAD, false)) {
            ArrayList<String> sk = getIntent().getStringArrayListExtra(EXTRA_SEEN_KEYS);
            String raw = !reviewGroupId.isEmpty() ? reviewGroupId : (!unitUid.isEmpty() ? unitUid : displayUid);
            SimpleFeedPage.markFeedKeysReadAsync(this, effectiveProjectId(), sk, raw);
        }
        String barTitle = targetProjectName.isEmpty() ? getString(R.string.nav_home) : targetProjectName;
        buildFrame(barTitle, true);
        AdaptiveLayout.centerScrollContent(scroll, AdaptiveWidth.Column.DETAIL);
        int surface = ZhihuReviewCardView.zhihuSurface(this);
        int chrome = ZhihuReviewCardView.zhihuChrome(this);
        getWindow().setStatusBarColor(chrome);
        getWindow().setNavigationBarColor(chrome);
        androidx.core.view.WindowInsetsControllerCompat bars =
                androidx.core.view.WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }
        topBar.setBackgroundColor(chrome);
        scroll.setBackgroundColor(surface);
        content.setBackgroundColor(surface);
        if (!displayUid.isEmpty()) setSubtitle(displayUid);
        topDispatchBtn = addIconAction(R.drawable.ic_web_play, getString(R.string.dispatch_menu_item), v -> {});
        topDispatchBtn.setColorFilter(ZhihuReviewCardView.zhihuBlue(this));
        topDispatchBtn.setVisibility(View.GONE);
        addIconAction(R.drawable.ic_web_more, getString(R.string.nav_more), v -> openCurrentItemContextMenu());
        installOverlayAndStickyBar();
        seenMutationVersion = mutationVersion;

        if (targetKind == SimpleFeedModel.TargetKind.UNIT && !unitUid.isEmpty()) {
            // Paint immediate card preview & sticky bar so there is zero blank flash or delay, then fetch full unit
            renderPreviewOrReviewGroup();
            reload();
        } else if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            renderPreviewOrReviewGroup();
            reload();
        } else if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP
                && (!autoGroupMemberUids.isEmpty() || !unitUid.isEmpty())) {
            renderPreviewOrReviewGroup();
            reload();
        } else {
            doneRefreshing();
            renderPreviewOrReviewGroup();
        }
    }

    private void readExtras() {
        Intent in = getIntent();
        String tkRaw = safe(in.getStringExtra(EXTRA_TARGET_KIND));
        try {
            targetKind = tkRaw.isEmpty()
                    ? SimpleFeedModel.TargetKind.PREVIEW_ONLY
                    : SimpleFeedModel.TargetKind.valueOf(tkRaw);
        } catch (IllegalArgumentException ignored) {
            targetKind = SimpleFeedModel.TargetKind.PREVIEW_ONLY;
        }
        targetProjectId = safe(in.getStringExtra(EXTRA_PROJECT_ID));
        targetProjectName = safe(in.getStringExtra(EXTRA_PROJECT_NAME));
        displayUid = safe(in.getStringExtra(EXTRA_UID));
        unitUid = safe(in.getStringExtra(EXTRA_UNIT_UID));
        reviewGroupId = safe(in.getStringExtra(EXTRA_REVIEW_GROUP_ID));
        initialTitle = safe(in.getStringExtra(EXTRA_TITLE));
        initialKind = safe(in.getStringExtra(EXTRA_KIND));
        if (initialKind.isEmpty()) initialKind = SimpleFeedModel.KIND_OTHER;
        initialUnitType = safe(in.getStringExtra(EXTRA_UNIT_TYPE));
        initialStatus = safe(in.getStringExtra(EXTRA_STATUS));
        initialReviewKind = safe(in.getStringExtra(EXTRA_REVIEW_KIND));
        initialCommentCount = Math.max(0, in.getIntExtra(EXTRA_COMMENT_COUNT, 0));
        initialReviewNote = safe(in.getStringExtra(EXTRA_REVIEW_NOTE));
        initialBody = safe(in.getStringExtra(EXTRA_BODY));
        initialUpdatedAt = safe(in.getStringExtra(EXTRA_UPDATED_AT));
        initialAuthor = safe(in.getStringExtra(EXTRA_AUTHOR));
        initialAuthorSessionId = safe(in.getStringExtra(EXTRA_AUTHOR_SESSION_ID));
        pendingScrollToComments = in.getBooleanExtra(EXTRA_SCROLL_TO_COMMENTS, false);
        pendingTargetCommentId = in.getLongExtra(EXTRA_TARGET_COMMENT_ID, -1L);
        pendingAnchor = safe(in.getStringExtra(CrossProjectUnitResolver.EXTRA_ANCHOR));
        pendingAutoAction = safe(in.getStringExtra(EXTRA_AUTO_ACTION));

        // Guard against any legacy caller that only passed EXTRA_UID
        if (targetKind == SimpleFeedModel.TargetKind.UNIT && unitUid.isEmpty()
                && SimpleFeedModel.isLikelyUnitUid(displayUid)) {
            unitUid = displayUid;
        }

        String mediaJson = in.getStringExtra(EXTRA_MEDIA_JSON);
        if (mediaJson != null && !mediaJson.isEmpty()) {
            try {
                JSONArray arr = new JSONArray(mediaJson);
                for (int i = 0; i < arr.length(); i++) {
                    JSONObject o = arr.optJSONObject(i);
                    if (o == null) continue;
                    String u = o.optString("url", "");
                    if (!u.isEmpty()) {
                        initialMedia.add(new SimpleFeedModel.MediaRef(
                                u, o.optString("caption", ""), o.optBoolean("is_video", false),
                                o.optString("poster_url", ""), o.optLong("media_id", -1L),
                                o.optString("created_at", ""), o.optBoolean("is_new", false)));
                    }
                }
            } catch (JSONException ignored) {}
        }
        String rawJson = in.getStringExtra(EXTRA_RAW_ITEM_JSON);
        if (rawJson != null && !rawJson.isEmpty()) {
            try {
                initialRawItem = new JSONObject(rawJson);
            } catch (JSONException ignored) {}
        }
        if (pendingTargetCommentId <= 0 && pendingScrollToComments && initialRawItem != null) {
            pendingTargetCommentId = SimpleCommentModel.extractCommentId(initialRawItem, "");
        }
        if (pendingTargetCommentId > 0) pendingScrollToComments = true;
        ArrayList<String> extraMembers = in.getStringArrayListExtra(EXTRA_MEMBER_UIDS);
        LinkedHashSet<String> memberSet = new LinkedHashSet<>();
        if (extraMembers != null) {
            for (String m : extraMembers) {
                if (m != null && !m.trim().isEmpty()) memberSet.add(m.trim());
            }
        }
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
            for (String m : SimpleFeedModel.extractAutoGroupMemberUids(initialRawItem, unitUid)) {
                if (m != null && !m.trim().isEmpty()) memberSet.add(m.trim());
            }
        }
        autoGroupMemberUids.clear();
        autoGroupMemberUids.addAll(memberSet);
    }

    /**
     * Installs the floating {@code ↓ 一键到底} / {@code ↑ 回到顶部} pill button and the signature
     * Zhihu sticky bottom action bar.
     */
    private void installOverlayAndStickyBar() {
        scrollJumpBtn = Ui.mediumLabel(this, getString(R.string.simple_scroll_to_bottom),
                12.5f, ZhihuReviewCardView.zhihuBlue(this));
        scrollJumpBtn.setGravity(Gravity.CENTER);
        scrollJumpBtn.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this),
                ZhihuReviewCardView.zhihuBlue(this), this, 999));
        scrollJumpBtn.setElevation(Ui.dp(this, 4));
        scrollJumpBtn.setPadding(Ui.dp(this, 13), Ui.dp(this, 8), Ui.dp(this, 13), Ui.dp(this, 8));
        scrollJumpBtn.setVisibility(View.GONE);
        Ui.clickable(scrollJumpBtn, v -> {
            int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
            if (nearBottom) scroll.smoothScrollTo(0, 0);
            else scroll.smoothScrollTo(0, maxScroll);
        });
        FrameLayout.LayoutParams fabLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        fabLp.setMargins(0, 0, Ui.dp(this, 16), Ui.dp(this, 16));
        stage.addView(scrollJumpBtn, fabLp);

        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> updateScrollJumpState());
        content.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) ->
                scroll.post(this::updateScrollJumpState));

        installBottomSheetDrawer();

        stickyDivider = Ui.divider(this);
        stickyDivider.setVisibility(View.GONE);
        root.addView(stickyDivider);

        stickyBar = Ui.row(this);
        stickyBar.setGravity(Gravity.CENTER_VERTICAL);
        stickyBar.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        stickyBar.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 10));
        stickyBar.setVisibility(View.GONE);
        root.addView(AdaptiveLayout.centered(stickyBar, AdaptiveWidth.Column.DETAIL), Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void updateScrollJumpState() {
        if (scrollJumpBtn == null || scroll == null || content == null) return;
        int scrollableRange = content.getHeight() - scroll.getHeight();
        if (scrollableRange <= Ui.dp(this, 80)) {
            scrollJumpBtn.setVisibility(View.GONE);
            return;
        }
        scrollJumpBtn.setVisibility(View.VISIBLE);
        boolean atBottom = scroll.getScrollY() >= scrollableRange - Ui.dp(this, 48);
        if (atBottom != nearBottom) {
            nearBottom = atBottom;
            scrollJumpBtn.setText(nearBottom
                    ? R.string.simple_scroll_to_top
                    : R.string.simple_scroll_to_bottom);
        }
    }

    private static final class DetailBundle {
        JSONObject unit;
        JSONObject review;
        JSONObject reviewGroup;
        String reboundProjectId = "";
        String reboundProjectName = "";
        NeedsCards.Card autoGroupCard;
        List<JSONObject> autoGroupMembers;
        JSONArray memberUnits;
    }

    @Override
    protected void reload() {
        autoApproval.loadForDetail();
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            reloadReviewGroup();
            return;
        }
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP
                && (!autoGroupMemberUids.isEmpty() || !unitUid.isEmpty())) {
            reloadAutoGroup();
            return;
        }
        if (targetKind != SimpleFeedModel.TargetKind.UNIT || unitUid.isEmpty()) {
            doneRefreshing();
            renderPreviewOrReviewGroup();
            return;
        }
        CrossProjectUnitResolver.loadUnitWithFallback(this, ++loadGeneration, unitUid);
    }

    /** Loads a Review Group ({@code RG-n}) natively via {@code GET /api/reviews/{id}}. */
    private void reloadReviewGroup() {
        final int ticket = ++loadGeneration;
        final String requestedRgId = reviewGroupId;
        Async.run(this, () -> {
            DetailBundle bundle = new DetailBundle();
            ArkClient client = !targetProjectId.isEmpty()
                    ? api.forProject(targetProjectId) : api;
            JSONObject rg = null;
            try {
                JSONObject res = client.get("/api/reviews/" + ArkClient.enc(requestedRgId));
                rg = res.optJSONObject("review");
                if (rg == null && (res.has("members") || res.has("id"))) rg = res;
            } catch (ApiException e) {
                if (e.getStatus() != 404) throw e;
                CrossProjectUnitResolver.CandidateMatch hit =
                        CrossProjectUnitResolver.resolveReviewGroupOn404(this, effectiveProjectId(), requestedRgId);
                if (hit != null) {
                    rg = hit.unit;
                    bundle.reboundProjectId = hit.projectId;
                    bundle.reboundProjectName = hit.projectName;
                    client = api.forProject(hit.projectId);
                } else {
                    throw e;
                }
            }
            bundle.reviewGroup = rg;
            if (rg != null) bundle.memberUnits = DetailScopeStrip.fetchMemberUnits(client, rg.optJSONArray("members"));
            // GET /api/reviews/{id} omits created_by_label/session; backfill the real Agent session
            // name & session ID from the first member unit's activity[] when needed (T-0385 / T-0386).
            if (rg != null) {
                SimpleFeedModel.AuthorInfo prelim = SimpleFeedModel.resolveUnitAuthor(
                        null, rg, initialRawItem, initialAuthor, initialAuthorSessionId);
                if (SimpleFeedModel.isGenericAgentLabel(prelim.label) || prelim.sessionId.isEmpty()) {
                    JSONArray members = rg.optJSONArray("members");
                    for (int i = 0; members != null && i < members.length(); i++) {
                        String mUid = SimpleFeedModel.extractUnitUid(members.optJSONObject(i));
                        if (mUid.isEmpty()) continue;
                        try {
                            JSONObject mRes = client.get("/api/units/" + ArkClient.enc(mUid));
                            JSONObject mUnit = mRes == null ? null : mRes.optJSONObject("unit");
                            if (mUnit != null) {
                                bundle.unit = mUnit;
                                SimpleFeedModel.AuthorInfo enriched = SimpleFeedModel.resolveUnitAuthor(
                                        mUnit, rg, initialRawItem, initialAuthor, initialAuthorSessionId);
                                if (!SimpleFeedModel.isGenericAgentLabel(enriched.label)
                                        && !enriched.sessionId.isEmpty()) {
                                    break;
                                }
                            }
                        } catch (ApiException ignored) {}
                    }
                }
            }
            return bundle;
        }, bundle -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            detailLoadAttempted = true;
            if (bundle.reviewGroup == null) {
                renderPreviewOrReviewGroup();
                return;
            }
            if (!bundle.reboundProjectId.isEmpty()) {
                CrossProjectUnitResolver.rebindHostProject(this, bundle.reboundProjectId, bundle.reboundProjectName);
            }
            loadedReviewGroup = bundle.reviewGroup;
            loadedReviewGroupMemberUnit = bundle.unit;
            loadedReviewGroupMemberUnits = bundle.memberUnits;
            BadgeStore.get().markUnitOpenedForProject(session, api, effectiveProjectId(), "rg:" + requestedRgId);
            renderLoadedReviewGroup();
        }, error -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            detailLoadAttempted = true;
            if (error.isSignedOut()) {
                signedOut();
                return;
            }
            renderPreviewOrReviewGroup();
        });
    }

    private void renderLoadedReviewGroup() {
        JSONObject g = loadedReviewGroup;
        if (g == null) {
            renderPreviewOrReviewGroup();
            return;
        }
        String titleStr = ReviewUi.str(g, "title");
        if (titleStr.isEmpty()) titleStr = initialTitle.isEmpty() ? reviewGroupId : initialTitle;
        String reviewKind = ReviewUi.str(g, "review_kind");
        String resolvedKind = "approval".equalsIgnoreCase(reviewKind)
                ? SimpleFeedModel.KIND_APPROVAL
                : SimpleFeedModel.KIND_DELIVERY;
        String reviewNote = ReviewUi.str(g, "review_note");
        if (reviewNote.isEmpty()) reviewNote = initialReviewNote;
        String summary = ReviewUi.str(g, "summary");
        if (summary.isEmpty()) summary = initialBody;
        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(
                null, null, g, initialRawItem, initialUpdatedAt);
        int round = Math.max(1, meta.round);
        String author = ReviewUi.str(g, "author_label");
        if (author.isEmpty()) author = ReviewUi.str(g, "by_label");
        if (author.isEmpty()) author = ReviewUi.str(g, "created_by_label");
        if (author.isEmpty()) author = ReviewUi.str(g, "created_by");
        if (author.isEmpty()) author = initialAuthor;
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        String updatedAt = meta.updatedAt;
        JSONArray members = g.optJSONArray("members");
        if (members != null) {
            for (int mi = 0; mi < members.length(); mi++) {
                JSONObject m = members.optJSONObject(mi);
                if (m == null) continue;
                updatedAt = SimpleFeedModel.pickNewestTimestamp(
                        updatedAt,
                        ReviewUi.str(m, "updated_at"),
                        ReviewUi.str(m, "review_since"));
            }
        }
        SimpleFeedModel.ArticleMeta resolvedMeta = new SimpleFeedModel.ArticleMeta(
                round, meta.roundOutcome, meta.editCount, updatedAt, meta.createdAt);
        JSONArray comments = g.optJSONArray("comments");
        List<SimpleFeedModel.MediaRef> media = collectReviewGroupMedia(g, reviewNote, summary);

        SimpleFeedModel.AuthorInfo authoritativeRg = resolveAuthorInfo(author, true);
        SimpleFeedCache.rememberUnitAuthor(effectiveProjectId(), reviewGroupId, authoritativeRg);
        if (loadedReviewGroupMemberUnit != null) {
            String mUid = SimpleFeedModel.extractUnitUid(loadedReviewGroupMemberUnit);
            if (!mUid.isEmpty()) {
                SimpleFeedModel.AuthorInfo mAuthor = SimpleFeedModel.resolveUnitAuthor(
                        loadedReviewGroupMemberUnit, null, null, "", "", false);
                SimpleFeedCache.rememberUnitAuthor(effectiveProjectId(), mUid, mAuthor);
            }
        }

        renderZhihuArticle(titleStr, author, projDisplay, resolvedKind, resolvedMeta,
                reviewNote, summary, media, members, comments);
        renderStickyBarForReviewGroup(comments == null ? 0 : comments.length());
        if (drawerOpen) paintDrawerContents();
        consumePendingIntentActions(null);
    }

    /**
     * Loads an AutoGroup (同批提交) delivery batch from {@code /api/bootstrap} ({@code needs_you})
     * using {@link NeedsCards#cards(JSONArray)}, and backfills any member UID no longer in
     * {@code needs_you} (e.g. already reviewed individually) via parallel {@code /api/units/{uid}}.
     */
    private void reloadAutoGroup() {
        final int ticket = ++loadGeneration;
        final List<String> seedUids = new ArrayList<>(autoGroupMemberUids);
        if (seedUids.isEmpty() && !unitUid.isEmpty()) seedUids.add(unitUid);
        final String primaryUid = unitUid;
        Async.run(this, () -> {
            DetailBundle bundle = new DetailBundle();
            ArkClient client = !targetProjectId.isEmpty()
                    ? api.forProject(targetProjectId) : api;
            JSONObject boot = null;
            try {
                boot = client.get("/api/bootstrap");
            } catch (ApiException ignored) {}

            java.util.LinkedHashMap<String, JSONObject> byUid = new java.util.LinkedHashMap<>();
            NeedsCards.Card matchedCard = null;
            if (boot != null) {
                JSONArray needs = boot.optJSONArray("needs_you");
                List<NeedsCards.Card> cards = NeedsCards.cards(needs);
                Set<String> seedSet = new LinkedHashSet<>(seedUids);
                if (!primaryUid.isEmpty()) seedSet.add(primaryUid);
                int bestOverlap = 0;
                for (NeedsCards.Card c : cards) {
                    if (c.type != NeedsCards.DELIVERY) continue;
                    int overlap = 0;
                    for (JSONObject m : c.members) {
                        String mUid = SimpleFeedModel.extractUnitUid(m);
                        if (!mUid.isEmpty() && seedSet.contains(mUid)) overlap++;
                    }
                    String parentUid = c.parent == null ? "" : ReviewUi.str(c.parent, "uid");
                    if (!parentUid.isEmpty() && seedSet.contains(parentUid)) overlap++;
                    if (overlap > bestOverlap) {
                        bestOverlap = overlap;
                        matchedCard = c;
                    }
                }
                if (matchedCard != null) {
                    for (JSONObject m : matchedCard.members) {
                        String mUid = SimpleFeedModel.extractUnitUid(m);
                        if (!mUid.isEmpty()) byUid.put(mUid, m);
                    }
                }
                for (int i = 0; needs != null && i < needs.length(); i++) {
                    JSONObject n = needs.optJSONObject(i);
                    if (n == null) continue;
                    String nUid = SimpleFeedModel.extractUnitUid(n);
                    if (!nUid.isEmpty() && seedSet.contains(nUid) && !byUid.containsKey(nUid)) {
                        byUid.put(nUid, n);
                    }
                }
            }

            // Backfill any member UID missing from needs_you (e.g. already accepted/sent back) in parallel
            List<String> missingUids = new ArrayList<>();
            for (String u : seedUids) {
                if (!u.isEmpty() && !byUid.containsKey(u)) missingUids.add(u);
            }
            if (!missingUids.isEmpty()) {
                List<java.util.concurrent.Future<JSONObject>> futs = new ArrayList<>(missingUids.size());
                for (String u : missingUids) {
                    futs.add(SimpleFeedCache.submit(() -> {
                        try {
                            JSONObject res = client.get("/api/units/" + ArkClient.enc(u));
                            return res == null ? null : res.optJSONObject("unit");
                        } catch (ApiException ignored) {
                            return null;
                        }
                    }));
                }
                for (int i = 0; i < missingUids.size(); i++) {
                    try {
                        JSONObject uObj = futs.get(i).get(5, java.util.concurrent.TimeUnit.SECONDS);
                        if (uObj != null) {
                            String resolved = SimpleFeedModel.extractUnitUid(uObj);
                            byUid.put(resolved.isEmpty() ? missingUids.get(i) : resolved, uObj);
                        }
                    } catch (Exception ignored) {}
                }
            }

            // Preserve stable order: seedUids first, then any extra members discovered in matchedCard
            List<JSONObject> ordered = new ArrayList<>(byUid.size());
            Set<String> emitted = new LinkedHashSet<>();
            for (String u : seedUids) {
                JSONObject m = byUid.get(u);
                if (m != null && emitted.add(u)) ordered.add(m);
            }
            for (java.util.Map.Entry<String, JSONObject> e : byUid.entrySet()) {
                if (emitted.add(e.getKey())) ordered.add(e.getValue());
            }
            bundle.autoGroupCard = matchedCard;
            bundle.autoGroupMembers = ordered;
            return bundle;
        }, bundle -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            detailLoadAttempted = true;
            autoGroupLoaded = true;
            loadedAutoGroupCard = bundle.autoGroupCard;
            loadedAutoGroupMembers.clear();
            if (bundle.autoGroupMembers != null) {
                loadedAutoGroupMembers.addAll(bundle.autoGroupMembers);
            }
            // Refresh member UID list with any newly discovered members
            LinkedHashSet<String> mergedUids = new LinkedHashSet<>(autoGroupMemberUids);
            for (JSONObject m : loadedAutoGroupMembers) {
                String mUid = SimpleFeedModel.extractUnitUid(m);
                if (!mUid.isEmpty()) mergedUids.add(mUid);
            }
            autoGroupMemberUids.clear();
            autoGroupMemberUids.addAll(mergedUids);
            markAutoGroupOpened();
            renderLoadedAutoGroup();
        }, error -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            detailLoadAttempted = true;
            autoGroupLoaded = true;
            if (error.isSignedOut()) {
                signedOut();
                return;
            }
            renderPreviewOrReviewGroup();
        });
    }

    private void markAutoGroupOpened() {
        if (autoGroupMemberUids.isEmpty() || session == null || api == null) return;
        final List<String> keys = new ArrayList<>(autoGroupMemberUids.size());
        for (String u : autoGroupMemberUids) {
            if (u != null && !u.isEmpty()) keys.add("u:" + u);
        }
        if (keys.isEmpty()) return;
        final String projId = effectiveProjectId();
        final ArkClient scoped = !projId.isEmpty() ? api.forProject(projId) : api;
        SimpleFeedCache.runBackground(() -> {
            try {
                JSONArray arr = new JSONArray();
                for (String k : keys) arr.put(k);
                scoped.post("/api/needs/seen", new JSONObject().put("items", arr).put("opened", arr));
                BadgeStore.get().invalidate();
            } catch (Exception ignored) {}
        });
    }

    private void renderLoadedAutoGroup() {
        String titleStr = loadedAutoGroupCard != null && !safe(loadedAutoGroupCard.title).isEmpty()
                ? loadedAutoGroupCard.title
                : (initialTitle.isEmpty() ? displayUid : initialTitle);
        List<JSONObject> pending = pendingAutoGroupMembers();
        boolean isApproval = isAutoGroupApproval(pending);
        String resolvedKind = isApproval ? SimpleFeedModel.KIND_APPROVAL : SimpleFeedModel.KIND_DELIVERY;

        String explain = loadedAutoGroupCard != null ? NeedsSection.explain(this, loadedAutoGroupCard) : "";
        StringBuilder focusSb = new StringBuilder();
        if (!explain.isEmpty()) {
            focusSb.append("**").append(getString(R.string.simple_autogroup_reason_title))
                    .append("**：").append(explain);
        }
        if (!initialReviewNote.isEmpty() && !focusSb.toString().contains(initialReviewNote)) {
            if (focusSb.length() > 0) focusSb.append("\n\n");
            focusSb.append(initialReviewNote);
        }
        String summary = pending.isEmpty() && !loadedAutoGroupMembers.isEmpty()
                ? getString(R.string.simple_autogroup_all_resolved)
                : "";

        String newestAt = initialUpdatedAt;
        int maxRound = 0;
        String author = initialAuthor;
        JSONArray membersArr = new JSONArray();
        List<SimpleFeedModel.MediaRef> media = new ArrayList<>();
        for (JSONObject m : loadedAutoGroupMembers) {
            if (m == null) continue;
            membersArr.put(m);
            newestAt = SimpleFeedModel.pickNewestTimestamp(
                    newestAt,
                    ReviewUi.str(m, "updated_at"),
                    ReviewUi.str(m, "review_since"));
            maxRound = Math.max(maxRound, m.optInt("review_round", 0));
            if (author.isEmpty()) {
                String aCand = ReviewUi.str(m, "author_label");
                if (aCand.isEmpty()) aCand = ReviewUi.str(m, "author");
                if (aCand.isEmpty()) aCand = ReviewUi.str(m, "actor");
                author = aCand;
            }
            media = FeedMediaExtractor.mergeUniqueMedia(
                    media, SimpleFeedModel.extractMedia(m, ReviewUi.str(m, "review_note")));
        }
        media = FeedMediaExtractor.mergeUniqueMedia(media, initialMedia);
        JSONObject groupCarrier = loadedReviewGroup;
        if (groupCarrier == null && membersArr.length() > 0) {
            try { groupCarrier = new JSONObject().put("members", membersArr); } catch (Exception ignored) {}
        }
        media = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                media, loadedReview, groupCarrier, initialRawItem);

        SimpleFeedModel.ArticleMeta meta = new SimpleFeedModel.ArticleMeta(
                maxRound, "", 0, newestAt, "");
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        if (membersArr.length() > 0) {
            setSubtitle(getString(isApproval
                    ? R.string.simple_kind_autogroup_approval
                    : R.string.simple_kind_autogroup_delivery, membersArr.length()));
        }

        renderZhihuArticle(titleStr, author, projDisplay, resolvedKind, meta,
                focusSb.toString(), summary, media, membersArr, null);
        renderStickyBarForAutoGroup(pending, isApproval);
        if (drawerOpen) paintDrawerContents();
        consumePendingIntentActions(null);
    }

    List<JSONObject> pendingAutoGroupMembers() {
        List<JSONObject> pending = new ArrayList<>();
        List<JSONObject> source = !loadedAutoGroupMembers.isEmpty()
                ? loadedAutoGroupMembers
                : initialAutoGroupMembersFallback();
        for (JSONObject m : source) {
            if (m == null) continue;
            String st = ReviewUi.str(m, "status").toLowerCase(Locale.ROOT);
            String out = ReviewUi.str(m, "outcome");
            if (out.isEmpty() && (st.isEmpty() || "review".equals(st))) {
                pending.add(m);
            }
        }
        return pending;
    }

    List<JSONObject> initialAutoGroupMembersFallback() {
        List<JSONObject> out = new ArrayList<>();
        JSONArray rawMembers = initialRawItem == null ? null : initialRawItem.optJSONArray("members");
        if (rawMembers != null && rawMembers.length() > 0) {
            for (int i = 0; i < rawMembers.length(); i++) {
                JSONObject m = rawMembers.optJSONObject(i);
                if (m != null) out.add(m);
            }
            return out;
        }
        for (String u : autoGroupMemberUids) {
            if (u == null || u.isEmpty()) continue;
            try {
                out.add(new JSONObject().put("uid", u).put("title", u).put("status", "review"));
            } catch (JSONException ignored) {}
        }
        return out;
    }

    boolean isAutoGroupApproval(List<JSONObject> pending) {
        if (pending != null && !pending.isEmpty()) {
            boolean anyApproval = false;
            boolean allApproval = true;
            for (JSONObject m : pending) {
                String rk = ReviewUi.str(m, "review_kind");
                if ("approval".equalsIgnoreCase(rk)) anyApproval = true;
                else if (!rk.isEmpty()) allApproval = false;
            }
            if (anyApproval && allApproval) return true;
        }
        return SimpleFeedModel.KIND_APPROVAL.equals(initialKind)
                || "approval".equalsIgnoreCase(resolveInitialReviewKind());
    }

    private List<SimpleFeedModel.MediaRef> collectReviewGroupMedia(JSONObject g, String reviewNote, String summary) {
        List<SimpleFeedModel.MediaRef> out = new ArrayList<>();
        Set<String> seen = new LinkedHashSet<>();
        if (g != null) {
            for (SimpleFeedModel.MediaRef ref : SimpleFeedModel.extractMedia(g, summary, reviewNote)) {
                if (seen.add(ref.url)) out.add(ref);
            }
            JSONArray members = g.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                for (SimpleFeedModel.MediaRef ref : SimpleFeedModel.extractMedia(m, ReviewUi.str(m, "note"))) {
                    if (seen.add(ref.url)) out.add(ref);
                }
            }
        }
        for (SimpleFeedModel.MediaRef ref : initialMedia) {
            if (seen.add(ref.url)) out.add(ref);
        }
        return FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                out, loadedReview, g != null ? g : loadedReviewGroup, initialRawItem);
    }

    // --------------------------------------------------- Zhihu Editorial Render

    private void renderLoadedUnit() {
        String titleStr = loadedUnit.optString("title", initialTitle.isEmpty() ? unitUid : initialTitle);
        String bodyStr = loadedUnit.optString("body", "");
        String unitType = loadedUnit.optString("type", initialUnitType);
        String status = loadedUnit.optString("status", "");
        String reviewNote = loadedReview != null ? ReviewUi.str(loadedReview, "note") : "";
        if (reviewNote.isEmpty()) reviewNote = ReviewUi.str(loadedUnit, "review_note");
        if (reviewNote.isEmpty()) reviewNote = initialReviewNote;
        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(
                loadedUnit, loadedReview, null, initialRawItem, initialUpdatedAt);
        String resolvedKind = resolveDisplayKind(status, unitType, loadedUnit);
        List<SimpleFeedModel.MediaRef> media = collectUnitMedia(loadedUnit, reviewNote);
        String author = resolveAuthor(loadedUnit);
        SimpleFeedModel.AuthorInfo authoritative = resolveAuthorInfo(author, true);
        SimpleFeedCache.rememberUnitAuthor(effectiveProjectId(), unitUid, authoritative);
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        JSONArray comments = loadedUnit.optJSONArray("comments");

        renderZhihuArticle(titleStr, author, projDisplay, resolvedKind, meta,
                reviewNote, bodyStr, media, null, comments);
        renderStickyBarForUnit(loadedUnit, comments == null ? 0 : comments.length());
        if (drawerOpen) paintDrawerContents();
        consumePendingIntentActions(loadedUnit);
    }

    private void postActionIfAlive(Runnable action, long delayMs) {
        if (scroll == null || action == null) return;
        scroll.postDelayed(() -> {
            if (isFinishing() || isDestroyed()) return;
            action.run();
        }, delayMs);
    }

    private void consumePendingIntentActions(JSONObject unit) {
        boolean commentsLoaded = unit != null || loadedReviewGroup != null
                || (latestComments != null && latestComments.length() > 0);
        if (!commentsLoaded && pendingTargetCommentId > 0) return;
        long targetCid = pendingTargetCommentId;
        if (pendingScrollToComments) {
            pendingScrollToComments = false;
            pendingTargetCommentId = -1L;
            SimpleDetailCommentsSection.prepareTargetCommentReveal(this, targetCid);
            postActionIfAlive(() -> {
                openDrawer(DRAWER_TAB_COMMENTS);
                SimpleDetailCommentsSection.scrollDrawerToComment(this, targetCid);
            }, 120);
        }
        if (pendingAutoAction.isEmpty() || session.isReadOnly()) return;
        String action = pendingAutoAction;
        pendingAutoAction = "";
        if (ACTION_REPLY.equals(action)) {
            pendingTargetCommentId = -1L;
            postActionIfAlive(() -> SimpleDetailCommentsSection.openTargetedReplyComposer(this, targetCid), 160);
            return;
        }
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            boolean isApproval = SimpleFeedModel.KIND_APPROVAL.equals(initialKind);
            if (ACTION_APPROVE.equals(action) || ACTION_ACCEPT.equals(action)) {
                postActionIfAlive(new ReviewOp(this, 0, true, isApproval), 140);
            } else if (ACTION_SEND_BACK.equals(action)) {
                postActionIfAlive(new ReviewOp(this, 0, false, isApproval), 140);
            }
            return;
        }
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
            if (!autoGroupLoaded) {
                pendingAutoAction = action;
                return;
            }
            List<JSONObject> pending = pendingAutoGroupMembers();
            boolean isApproval = isAutoGroupApproval(pending);
            if (ACTION_APPROVE.equals(action) || ACTION_ACCEPT.equals(action)) {
                postActionIfAlive(new ReviewOp(this, 1, true, isApproval), 140);
            } else if (ACTION_SEND_BACK.equals(action)) {
                postActionIfAlive(new ReviewOp(this, 1, false, isApproval), 140);
            } else if (ACTION_REPLY.equals(action)) {
                postActionIfAlive(this::showAutoGroupBatchCommentDialog, 140);
            }
            return;
        }
        if (unit == null || unitUid.isEmpty()) return;
        boolean approval = "approval".equalsIgnoreCase(unit.optString("review_kind", ""))
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind);
        if (ACTION_APPROVE.equals(action) || ACTION_ACCEPT.equals(action)) {
            postActionIfAlive(unitActionOp(approval ? R.string.needs_approve : R.string.simple_action_accept, R.string.needs_accept_note, true, "accepted", approval ? "active" : "done", null, ""), 140);
        } else if (ACTION_SEND_BACK.equals(action)) {
            postActionIfAlive(unitActionOp(R.string.needs_send_back, R.string.needs_send_back_reason, false, "sent_back", approval ? "open" : "active", null, ""), 140);
        } else if (ACTION_DECIDE.equals(action) || ACTION_ABANDON.equals(action)) {
            postActionIfAlive(SimpleDetailReviewActions.detailDecisionOp(this, unit.optString("body", ""), ACTION_ABANDON.equals(action)), 140);
        }
    }

    @Override
    protected void onDestroy() {
        if (undoHideTask != null) Async.main().removeCallbacks(undoHideTask);
        commentComposer.dismissIfShowing();
        destroyRichWebViews(content);
        super.onDestroy();
    }

    private static void destroyRichWebViews(View rootView) {
        if (rootView == null) return;
        if (rootView instanceof android.webkit.WebView) {
            android.webkit.WebView wv = (android.webkit.WebView) rootView;
            try {
                wv.stopLoading();
                wv.setWebChromeClient(null);
                wv.setWebViewClient(new android.webkit.WebViewClient());
                if (wv.getParent() instanceof android.view.ViewGroup) {
                    ((android.view.ViewGroup) wv.getParent()).removeView(wv);
                }
                wv.destroy();
            } catch (Throwable ignored) {}
            return;
        }
        if (rootView instanceof android.view.ViewGroup) {
            android.view.ViewGroup vg = (android.view.ViewGroup) rootView;
            for (int i = vg.getChildCount() - 1; i >= 0; i--) {
                destroyRichWebViews(vg.getChildAt(i));
            }
        }
    }

    void renderPreviewOrReviewGroup() {
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        String titleStr = initialTitle.isEmpty() ? displayUid : initialTitle;
        JSONArray members = initialRawItem == null ? null : initialRawItem.optJSONArray("members");
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP
                && (members == null || members.length() == 0)
                && !autoGroupMemberUids.isEmpty()) {
            members = new JSONArray();
            for (JSONObject stub : initialAutoGroupMembersFallback()) {
                members.put(stub);
            }
        }
        JSONArray comments = initialRawItem == null ? null : initialRawItem.optJSONArray("comments");
        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(
                null, null, null, initialRawItem, initialUpdatedAt);

        List<SimpleFeedModel.MediaRef> previewMedia = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                initialMedia, loadedReview, loadedReviewGroup, initialRawItem);
        renderZhihuArticle(titleStr, initialAuthor, projDisplay, initialKind, meta,
                initialReviewNote, initialBody, previewMedia, members, comments);

        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            renderStickyBarForReviewGroup(resolveInitialCommentCount(comments));
            consumePendingIntentActions(null);
        } else if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
            List<JSONObject> pending = pendingAutoGroupMembers();
            renderStickyBarForAutoGroup(pending, isAutoGroupApproval(pending));
        } else if (targetKind == SimpleFeedModel.TargetKind.UNIT && !unitUid.isEmpty()) {
            // Render the sticky bottom bar immediately on entry using known feed metadata so it never pops in late
            renderStickyBarForUnit(null, resolveInitialCommentCount(comments));
        } else {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
        }
    }

    private String resolveInitialStatus() {
        if (!initialStatus.isEmpty()) return initialStatus;
        if (initialRawItem != null) {
            String rawStatus = safe(initialRawItem.optString("status", ""));
            if (!rawStatus.isEmpty()) return rawStatus;
        }
        if (SimpleFeedModel.KIND_ACCEPTANCE.equals(initialKind)
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind)
                || SimpleFeedModel.KIND_DELIVERY.equals(initialKind)) {
            return "review";
        }
        return "";
    }

    private String resolveInitialUnitType() {
        if (!initialUnitType.isEmpty()) return initialUnitType;
        if (initialRawItem != null) {
            String rawType = safe(initialRawItem.optString("type", ""));
            if (!rawType.isEmpty()) return rawType;
        }
        return "";
    }

    String resolveInitialReviewKind() {
        if (!initialReviewKind.isEmpty()) return initialReviewKind;
        if (initialRawItem != null) {
            String rawRk = safe(initialRawItem.optString("review_kind", ""));
            if (!rawRk.isEmpty()) return rawRk;
        }
        return "";
    }

    private int resolveInitialCommentCount(JSONArray comments) {
        if (comments != null) return comments.length();
        if (initialCommentCount > 0) return initialCommentCount;
        if (initialRawItem != null) {
            int rawCount = Math.max(
                    initialRawItem.optInt("comment_count", 0),
                    initialRawItem.optInt("comments_count", 0));
            if (rawCount > 0) return rawCount;
        }
        return 0;
    }

    private void openCurrentItemContextMenu() {
        String projId = effectiveProjectId();
        String projName = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            JSONObject rg = loadedReviewGroup != null ? loadedReviewGroup : new JSONObject();
            try {
                if (rg.optString("id", "").isEmpty()) rg.put("id", reviewGroupId);
                if (rg.optString("uid", "").isEmpty()) rg.put("uid", reviewGroupId);
                if (rg.optString("title", "").isEmpty() && !initialTitle.isEmpty()) {
                    rg.put("title", initialTitle);
                }
            } catch (JSONException ignored) {}
            NodeMenu.showForReviewGroup(this, projId, projName, rg, null, Links.reloadRun(this));
            return;
        }
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) { AutoApprovalDialogs.openAutoGroupDetailMenu(this); return; }
        JSONObject unit = loadedUnit != null ? loadedUnit : new JSONObject();
        try {
            String uid = !unitUid.isEmpty() ? unitUid : displayUid;
            if (unit.optString("uid", "").isEmpty() && !uid.isEmpty()) unit.put("uid", uid);
            if (unit.optString("title", "").isEmpty() && !initialTitle.isEmpty()) {
                unit.put("title", initialTitle);
            }
            if (unit.optString("type", "").isEmpty() && !initialUnitType.isEmpty()) {
                unit.put("type", initialUnitType);
            }
        } catch (JSONException ignored) {}
        if (!unit.optString("uid", "").isEmpty()) {
            NodeMenu.showForProject(this, projId, projName, unit, false, null, AutoApprovalDialogs.detailMenuItems(this, projId, unit, Links.reloadRun(this)), Links.reloadRun(this));
        }
    }

    private TextView buildAuthorMetaChip(String text, int fg, int bg) {
        TextView tv = Ui.mediumLabel(this, text, 11.5f, fg);
        tv.setBackground(Ui.rounded(bg, 0, this, 6));
        tv.setPadding(Ui.dp(this, 7), Ui.dp(this, 2.5f), Ui.dp(this, 7), Ui.dp(this, 2.5f));
        return tv;
    }

    private void renderZhihuArticle(
            String titleStr,
            String author,
            String projDisplay,
            String kind,
            SimpleFeedModel.ArticleMeta meta,
            String reviewNote,
            String bodyStr,
            List<SimpleFeedModel.MediaRef> media,
            JSONArray members,
            JSONArray comments) {
        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(this, 82));

        // Main white/surface article column (18dp generous horizontal margins)
        LinearLayout article = Ui.column(this);
        article.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        article.setPadding(Ui.dp(this, 18), Ui.dp(this, 16), Ui.dp(this, 18), Ui.dp(this, 20));

        // 21sp Bold Zhihu headline
        TextView headline = Ui.label(this, titleStr, 21f, ZhihuReviewCardView.zhihuTitle(this), true);
        headline.setLetterSpacing(-0.015f);
        headline.setLineSpacing(Ui.dp(this, 4), 1f);
        ActionSheet.bindLongPress(headline, this::openCurrentItemContextMenu);
        if (titleView != null) {
            ActionSheet.bindLongPress(titleView, this::openCurrentItemContextMenu);
        }
        article.addView(headline, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // Author header block: Row 1 (Avatar + Author + Chat pill + Kind chip) +
        // Row 2 (Full-width wrapping FlowLayout metadata strip so large font sizes NEVER truncate!)
        LinearLayout authorBlock = Ui.column(this);

        LinearLayout authorBar = Ui.row(this);
        authorBar.setGravity(Gravity.CENTER_VERTICAL);
        boolean awaitingAuthor = isAwaitingAuthorLoad();
        SimpleFeedModel.AuthorInfo authorInfo = resolveAuthorInfo(author, !awaitingAuthor);
        boolean showAuthorPlaceholder = awaitingAuthor
                && authorInfo.label.isEmpty()
                && authorInfo.sessionId.isEmpty()
                && !authorInfo.isAgent;
        String who;
        if (showAuthorPlaceholder) {
            who = "";
            LinearLayout placeholderTap = Ui.row(this);
            placeholderTap.setGravity(Gravity.CENTER_VERTICAL);
            placeholderTap.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 6), Ui.dp(this, 2));
            View avatarPlaceholder = new View(this);
            avatarPlaceholder.setBackground(Ui.rounded(
                    ZhihuReviewCardView.zhihuPillBg(this),
                    ZhihuReviewCardView.zhihuHairline(this),
                    this, 18));
            placeholderTap.addView(avatarPlaceholder,
                    Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 0, 0, 10, 0));
            View namePlaceholder = new View(this);
            namePlaceholder.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 7));
            placeholderTap.addView(namePlaceholder,
                    Ui.margins(this, Ui.dp(this, 112), Ui.dp(this, 14), 0, 0, 0, 0));
            authorBar.addView(placeholderTap, Ui.lp(0, Ui.WRAP, 1));
        } else {
            who = !authorInfo.label.isEmpty() ? authorInfo.label
                    : (!author.isEmpty() ? author : (!projDisplay.isEmpty() ? projDisplay : "ARK"));
            String resolvedSessionId = !authorInfo.sessionId.isEmpty()
                    ? authorInfo.sessionId : resolveAuthorSessionId();
            String rawAuthorActor = authorInfo.rawActor;
            boolean authorIsAgent = authorInfo.isAgent;
            if (authorIsAgent && !who.contains("/") && (!resolvedSessionId.isEmpty() || rawAuthorActor.startsWith("agent:"))) {
                who = com.masteryip.arkstudio.model.AvatarFormat.formatAgentLabel(
                        rawAuthorActor.isEmpty() ? who : rawAuthorActor, who, resolvedSessionId);
            }

            LinearLayout authorTap = Ui.row(this);
            authorTap.setGravity(Gravity.CENTER_VERTICAL);
            authorTap.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 6), Ui.dp(this, 2));
            authorTap.setBackground(Ui.rounded(Color.TRANSPARENT, 0, this, 8));
            authorTap.addView(AvatarViews.create(this, who, rawAuthorActor, authorIsAgent, 36),
                    Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 0, 0, 10, 0));

            FlowLayout nameFlow = new FlowLayout(this, 6, 4);
            TextView whoView = Ui.label(this, who, 14.5f,
                    authorIsAgent ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuTitle(this), true);
            whoView.setMaxLines(2);
            whoView.setEllipsize(TextUtils.TruncateAt.END);
            nameFlow.addView(whoView);
            if (authorIsAgent) {
                nameFlow.addView(AvatarViews.aiBadge(this));
            }

            TextView chatHint = Ui.oneLine(Ui.mediumLabel(this, getString(R.string.simple_author_chat_pill),
                    11f, ZhihuReviewCardView.zhihuBlue(this)));
            chatHint.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(this), 0, this, 999));
            chatHint.setPadding(Ui.dp(this, 6), Ui.dp(this, 1.5f), Ui.dp(this, 6), Ui.dp(this, 1.5f));
            nameFlow.addView(chatHint);

            authorTap.addView(nameFlow, Ui.lp(0, Ui.WRAP, 1));
            final String dialogWho = who;
            final String dialogUnitUid = !unitUid.isEmpty() ? unitUid : firstMemberUidFallback();
            authorTap.setContentDescription(getString(R.string.simple_open_author_dialog, dialogWho));
            Ui.clickable(authorTap, v -> SimpleFeedPage.openAuthorDialog(
                    this, targetProjectId, projDisplay, resolvedSessionId, dialogUnitUid, titleStr));
            authorBar.addView(authorTap, Ui.lp(0, Ui.WRAP, 1));
        }
        TextView headerKindChip = buildHeaderStatusChip(kind, meta, members);
        authorBar.addView(headerKindChip,
                Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        authorBlock.addView(authorBar, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Full-width wrapping metadata strip (project, UID, review round/revision, edit count, last updated time)
        FlowLayout metaFlow = new FlowLayout(this, 6, 5);
        int pillBg = ZhihuReviewCardView.zhihuPillBg(this);
        int muted = ZhihuReviewCardView.zhihuMuted(this);
        // T-0583: research line (and topic) chips first; with either the project is muted text, not a #pill.
        boolean scoped = DetailScopeStrip.addTo(this, metaFlow,
                loadedUnit, initialRawItem, members, loadedReviewGroupMemberUnits);
        if (!projDisplay.isEmpty() && !projDisplay.equals(who)) {
            metaFlow.addView(!scoped ? buildAuthorMetaChip("#" + projDisplay, muted, pillBg)
                    : buildAuthorMetaChip(projDisplay, muted, Color.TRANSPARENT));
        }
        if (!displayUid.isEmpty()) {
            TextView uidChip = buildAuthorMetaChip(displayUid, muted, pillBg);
            uidChip.setTypeface(android.graphics.Typeface.MONOSPACE, android.graphics.Typeface.BOLD);
            metaFlow.addView(uidChip);
        }
        if (meta != null && meta.round > 0) {
            String roundText = meta.round > 1
                    ? getString(R.string.article_meta_round_revision, meta.round)
                    : getString(R.string.review_round, meta.round);
            int rFg = ZhihuReviewCardView.zhihuBlue(this);
            int rBg = ZhihuReviewCardView.zhihuBlueSoft(this);
            if (!meta.roundOutcome.isEmpty()) {
                String outLabel = ReviewUi.outcome(this, meta.roundOutcome);
                if (!outLabel.isEmpty()) roundText = roundText + " · " + outLabel;
                if ("sent-back".equals(meta.roundOutcome) || "sent_back".equals(meta.roundOutcome)) {
                    rFg = Ui.warn(this);
                    rBg = Ui.warnSoft(this);
                } else if ("accepted".equals(meta.roundOutcome)) {
                    rFg = Ui.ok(this);
                    rBg = Ui.okSoft(this);
                }
            }
            metaFlow.addView(buildAuthorMetaChip(roundText, rFg, rBg));
        }
        if (meta != null && meta.editCount > 0) {
            metaFlow.addView(buildAuthorMetaChip(
                    getString(R.string.article_meta_edits, meta.editCount), muted, pillBg));
        }
        String updatedDisplay = meta == null ? "" : Fmt.agoWithClock(this, meta.updatedAt);
        if (!updatedDisplay.isEmpty()) {
            TextView updatedChip = buildAuthorMetaChip(
                    getString(R.string.article_meta_updated, updatedDisplay),
                    ZhihuReviewCardView.zhihuBody(this), pillBg);
            metaFlow.addView(updatedChip);
        }
        if (metaFlow.getChildCount() > 0) {
            authorBlock.addView(metaFlow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        }
        article.addView(authorBlock, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));
        autoApproval.mountInto(article);

        // Soft #F0F6FF Review Focus callout with 3dp left #0066FF accent bar
        if (reviewNote != null && !reviewNote.trim().isEmpty()) {
            article.addView(buildZhihuCallout(reviewNote.trim()),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));
        }

        // Swipeable rounded media gallery strip (when media exists)
        if (media != null && !media.isEmpty()) {
            article.addView(buildMediaGallery(media, titleStr),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));
        }

        boolean waitingFullUnit = (targetKind == SimpleFeedModel.TargetKind.UNIT && loadedUnit == null)
                || (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && loadedReviewGroup == null)
                || (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP && !autoGroupLoaded);
        // Long-form reading body: crisp Zhihu reading density (15sp, 1.42x) preserving full Markdown pills/tables/code/LaTeX/Mermaid
        if (bodyStr != null && !bodyStr.trim().isEmpty()) {
            LinearLayout md = MarkdownView.render(this, bodyStr,
                    this::handleSimpleLink,
                    this::loadSimpleMarkdownImage);
            applyEditorialProseStyle(md);
            article.addView(md, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));
            if (waitingFullUnit) {
                article.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 2),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
            }
        } else if (waitingFullUnit) {
            // Zhihu-style shimmer skeleton while full unit body & comments fetch over network
            article.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.detailBody(this),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        } else if (members == null || members.length() == 0) {
            article.addView(Ui.label(this, getString(R.string.empty_body), 14f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
        }

        // Direct Zhihu-styled Decision Options card (like Needs You) when this is an open decision!
        autoApproval.clearDecisionOptions();
        boolean isOpenDecision = SimpleFeedModel.KIND_DECISION.equals(kind)
                && !session.isReadOnly()
                && !unitUid.isEmpty()
                && (loadedUnit == null || !"done".equals(loadedUnit.optString("status", "")));
        if (isOpenDecision && bodyStr != null && !bodyStr.isEmpty()) {
            List<String> opts = InlineReview.options(bodyStr);
            if (!opts.isEmpty()) {
                article.addView(buildDecisionOptionsCard(opts),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 4));
            }
        }

        // Review group member items (tapping stays inside SimpleFeedDetailActivity!)
        if (members != null && members.length() > 0) {
            article.addView(buildReviewGroupMembers(members),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 12, 0, 4));
        }

        // Full Attachments section (view + download for images, videos, APKs, PDFs, documents)
        List<SimpleDetailAttachmentsSection.AttachmentInfo> attachments = collectAttachmentItems();
        if (!attachments.isEmpty()) {
            attachmentsHostContainer = Ui.column(this);
            paintAttachmentsSection();
            article.addView(attachmentsHostContainer,
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 14, 0, 4));
        } else {
            attachmentsHostContainer = null;
        }

        content.addView(article, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Authentic Zhihu 8dp #F6F6F6 section break before comments
        View sectionBand = new View(this);
        sectionBand.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        content.addView(sectionBand, Ui.lp(Ui.MATCH, Ui.dp(this, 8)));

        // Zhihu Comments Section (threaded replies + folding + direct reply + resolve)
        latestComments = comments;
        commentsHostContainer = Ui.column(this);
        commentsSectionAnchor = commentsHostContainer;
        paintZhihuComments();
        content.addView(commentsHostContainer, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (drawerOpen) {
            paintDrawerContents();
        }

        scroll.post(this::updateScrollJumpState);
    }

    /** Applies crisp Zhihu Fig 1 reading typography (16sp, 1.54x) to prose while preserving code, tables & RichDocumentView. */
    private void applyEditorialProseStyle(View rootView) {
        if (rootView instanceof RichDocumentView || rootView instanceof android.widget.TableLayout
                || MarkdownTables.TABLE_TAG.equals(rootView.getTag())) {
            return;
        }
        if (rootView instanceof TextView) {
            TextView tv = (TextView) rootView;
            android.graphics.Typeface tf = tv.getTypeface();
            if (tf != null && tf.equals(android.graphics.Typeface.MONOSPACE)) {
                return;
            }
            float sp = tv.getTextSize() / getResources().getDisplayMetrics().scaledDensity;
            if (sp >= 13f && sp <= 15.5f) {
                tv.setTextSize(15f);
                tv.setTextColor(ZhihuReviewCardView.zhihuBody(this));
                tv.setLineSpacing(0f, 1.25f);
            } else if (sp > 15.5f) {
                tv.setLineSpacing(0f, 1.20f);
            }
        } else if (rootView instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) rootView;
            for (int i = 0; i < vg.getChildCount(); i++) {
                applyEditorialProseStyle(vg.getChildAt(i));
            }
        }
    }

    /** Renders Needs-You decision options directly inside the Zhihu detail article for 1-tap selection. */
    private View buildDecisionOptionsCard(List<String> options) {
        LinearLayout box = Ui.column(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuCalloutBg(this), Ui.border(this), this, 10));
        box.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        LinearLayout heading = Ui.row(this);
        heading.setGravity(Gravity.CENTER_VERTICAL);
        ImageView tri = new ImageView(this);
        tri.setImageResource(R.drawable.ic_zhihu_upvote);
        tri.setColorFilter(ZhihuReviewCardView.zhihuBlue(this));
        heading.addView(tri, Ui.margins(this, Ui.dp(this, 14), Ui.dp(this, 14), 0, 0, 5, 0));
        heading.addView(Ui.label(this, getString(R.string.needs_kind_decision),
                13.5f, ZhihuReviewCardView.zhihuBlue(this), true), Ui.lp(Ui.WRAP, Ui.WRAP));
        box.addView(heading, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        List<LinearLayout> optionRows = new ArrayList<>();
        List<TextView> optionBadges = new ArrayList<>();
        for (int i = 0; i < options.size(); i++) {
            final String opt = options.get(i);
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 8));
            row.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));
            CharSequence optRich = MarkdownView.spanned(this, com.masteryip.arkstudio.model.Markdown.inline(opt), null);
            TextView lbl = Ui.label(this, optRich, 14f, ZhihuReviewCardView.zhihuTitle(this), false);
            lbl.setLineSpacing(0f, 1.25f);
            row.addView(lbl, Ui.lp(0, Ui.WRAP, 1));
            TextView aaBadge = Ui.oneLine(Ui.label(this, "", 10.5f, Ui.accent(this), true));
            aaBadge.setPadding(Ui.dp(this, 6), Ui.dp(this, 2), Ui.dp(this, 6), Ui.dp(this, 2));
            aaBadge.setVisibility(View.GONE);
            row.addView(aaBadge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            row.addView(Ui.mediumLabel(this, "›", 16f, ZhihuReviewCardView.zhihuBlue(this)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            Ui.clickable(row, unitActionOp(R.string.needs_kind_decision, R.string.needs_decide_answer, false, "decided", "done", options, opt));
            optionRows.add(row);
            optionBadges.add(aaBadge);
            box.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < options.size() - 1 ? 6 : 0));
        }
        autoApproval.bindDecisionOptions(options, optionRows, optionBadges);
        return box;
    }

    /** Soft #F0F6FF Zhihu review focus callout with 3dp left #0066FF accent bar and full rich Markdown + clickable links/anchors. */
    private View buildZhihuCallout(String note) {
        LinearLayout box = Ui.column(this);
        GradientDrawable fill = Ui.rounded(ZhihuReviewCardView.zhihuCalloutBg(this), 0, this, 8);
        GradientDrawable bar = new GradientDrawable();
        bar.setColor(ZhihuReviewCardView.zhihuBlue(this));
        LayerDrawable layers = new LayerDrawable(new android.graphics.drawable.Drawable[]{fill, bar});
        layers.setLayerWidth(1, Ui.dp(this, 3));
        layers.setLayerGravity(1, Gravity.START | Gravity.FILL_VERTICAL);
        box.setBackground(layers);
        box.setPadding(Ui.dp(this, 14), Ui.dp(this, 11), Ui.dp(this, 12), Ui.dp(this, 11));

        box.addView(Ui.label(this, getString(R.string.simple_review_focus_title),
                12.5f, ZhihuReviewCardView.zhihuBlue(this), true));

        LinearLayout md = MarkdownView.render(this, note,
                this::handleSimpleLink,
                this::loadSimpleMarkdownImage);
        applyCalloutProseStyle(md);
        box.addView(md, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 5, 0, 0));
        return box;
    }

    /** Styles review-callout Markdown blocks cleanly without breaking monospace, tables, pills, or RichDocumentView. */
    private void applyCalloutProseStyle(View rootView) {
        if (rootView instanceof RichDocumentView || rootView instanceof android.widget.TableLayout
                || MarkdownTables.TABLE_TAG.equals(rootView.getTag())) {
            return;
        }
        if (rootView instanceof TextView) {
            TextView tv = (TextView) rootView;
            android.graphics.Typeface tf = tv.getTypeface();
            if (tf != null && tf.equals(android.graphics.Typeface.MONOSPACE)) {
                return;
            }
            float sp = tv.getTextSize() / getResources().getDisplayMetrics().scaledDensity;
            if (sp >= 13f && sp <= 15.5f) {
                tv.setTextSize(14.5f);
                tv.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
                tv.setLineSpacing(0f, 1.25f);
            }
        } else if (rootView instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) rootView;
            for (int i = 0; i < vg.getChildCount(); i++) {
                applyCalloutProseStyle(vg.getChildAt(i));
            }
        }
    }

    private View buildMediaGallery(List<SimpleFeedModel.MediaRef> media, String fallbackTitle) {
        return SimpleDetailMediaGallery.build(this, media, fallbackTitle);
    }

    private View buildReviewGroupMembers(JSONArray members) {
        LinearLayout box = Ui.column(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), Ui.border(this), this, 12));
        box.setPadding(Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 10));

        int pendingCount = 0;
        for (int i = 0; i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            String out = ReviewUi.str(m, "outcome");
            String st = ReviewUi.str(m, "status").toLowerCase(Locale.ROOT);
            if (out.isEmpty() && (st.isEmpty() || "review".equals(st))) pendingCount++;
        }
        LinearLayout headerRow = Ui.row(this);
        headerRow.setGravity(Gravity.CENTER_VERTICAL);
        headerRow.addView(Ui.label(this, getString(R.string.simple_detail_members, members.length()),
                14f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1f));
        if (pendingCount > 0) {
            headerRow.addView(Ui.chip(this,
                    getString(R.string.simple_topic_meta_pending, pendingCount),
                    ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this)));
        }
        box.addView(headerRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 2, 0, 2, 10));

        for (int i = 0; i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            final String mUid = SimpleFeedModel.extractUnitUid(m);
            final String mTitle = ReviewUi.str(m, "title").isEmpty() ? mUid : ReviewUi.str(m, "title");
            final String mType = ReviewUi.str(m, "type");
            final String outcome = ReviewUi.str(m, "outcome");
            String noteVal = ReviewUi.str(m, "note");
            if (noteVal.isEmpty()) noteVal = ReviewUi.str(m, "review_note");
            final String mNote = noteVal;
            final String mExcerpt = ReviewUi.str(m, "excerpt_plain");
            final JSONObject changes = m.optJSONObject("changes") != null
                    ? m.optJSONObject("changes") : m.optJSONObject("review_changes");

            LinearLayout card = Ui.column(this);
            card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 10));
            card.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));

            // Top row: UID chip + outcome/status pill + diff summary + chevron
            LinearLayout top = Ui.row(this);
            top.setGravity(Gravity.CENTER_VERTICAL);
            if (!mUid.isEmpty()) {
                top.addView(Ui.chip(this, mUid,
                        ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this)));
            }
            if (!outcome.isEmpty()) {
                boolean sentBack = "sent_back".equals(outcome) || "sent-back".equals(outcome);
                top.addView(Ui.chip(this, ReviewUi.outcome(this, outcome),
                        sentBack ? Ui.warn(this) : Ui.ok(this),
                        sentBack ? Ui.warnSoft(this) : Ui.okSoft(this)));
            } else {
                String st = ReviewUi.str(m, "status");
                if (!st.isEmpty()) {
                    int stFg = "done".equalsIgnoreCase(st) ? Ui.ok(this)
                            : ("review".equalsIgnoreCase(st) ? ZhihuReviewCardView.zhihuBlue(this)
                            : ZhihuReviewCardView.zhihuMuted(this));
                    int stBg = "done".equalsIgnoreCase(st) ? Ui.okSoft(this)
                            : ("review".equalsIgnoreCase(st) ? ZhihuReviewCardView.zhihuBlueSoft(this)
                            : ZhihuReviewCardView.zhihuPillBg(this));
                    top.addView(Ui.chip(this, Labels.of(this, st), stFg, stBg));
                }
            }
            if (changes != null) {
                int added = changes.optInt("added", 0);
                int removed = changes.optInt("removed", 0);
                int newMedia = changes.optInt("media", 0);
                StringBuilder diffSb = new StringBuilder();
                if (added > 0 || removed > 0) {
                    diffSb.append("+").append(added).append("/-").append(removed);
                }
                if (newMedia > 0) {
                    if (diffSb.length() > 0) diffSb.append(" · ");
                    diffSb.append(newMedia).append(" 媒体");
                }
                if (diffSb.length() > 0) {
                    top.addView(Ui.oneLine(Ui.label(this, diffSb.toString(), 11f,
                            ZhihuReviewCardView.zhihuMuted(this), false)),
                            Ui.margins(this, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
                }
            }
            top.addView(new View(this), Ui.lp(0, 1, 1f));
            String mAgo = Fmt.updatedAgo(this, m);
            if (!mAgo.isEmpty()) {
                top.addView(Ui.oneLine(Ui.label(this, mAgo, 11f,
                        ZhihuReviewCardView.zhihuMuted(this), false)),
                        Ui.margins(this, Ui.WRAP, Ui.WRAP, 4, 0, 4, 0));
            }
            top.addView(Ui.label(this, "›", 17f, ZhihuReviewCardView.zhihuMuted(this), false));
            card.addView(top, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));

            // Member title
            TextView titleTv = Ui.label(this, mTitle, 14.5f, ZhihuReviewCardView.zhihuTitle(this), true);
            titleTv.setMaxLines(2);
            titleTv.setEllipsize(TextUtils.TruncateAt.END);
            titleTv.setLineSpacing(0f, 1.3f);
            card.addView(titleTv, Ui.lp(Ui.MATCH, Ui.WRAP));

            // Member review note (rendered as rich Markdown!) or excerpt fallback
            if (!mNote.isEmpty()) {
                LinearLayout noteMd = MarkdownView.render(this, mNote,
                        this::handleSimpleLink, this::loadSimpleMarkdownImage);
                applyCalloutProseStyle(noteMd);
                card.addView(noteMd, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
            } else if (!mExcerpt.isEmpty()) {
                TextView ex = Ui.label(this, SimpleFeedModel.foldExcerpt(mExcerpt, 140),
                        13f, ZhihuReviewCardView.zhihuMuted(this), false);
                ex.setMaxLines(2);
                ex.setEllipsize(TextUtils.TruncateAt.END);
                ex.setLineSpacing(0f, 1.35f);
                card.addView(ex, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
            }

            // Member media thumbnails
            List<SimpleFeedModel.MediaRef> memberMedia = SimpleFeedModel.extractMedia(m);
            if (!memberMedia.isEmpty()) {
                card.addView(SimpleDetailCommentsSection.buildCommentMediaStrip(this, memberMedia, mTitle),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
            }

            if (!mUid.isEmpty()) {
                Runnable openMember = Async.start(this, intentForUnit(
                        this, targetProjectId, targetProjectName, mUid, mTitle, mType));
                Ui.clickable(card, Async.click(openMember));
                ActionSheet.bindLongPress(card, () -> NodeMenu.showForProject(
                        this, targetProjectId, targetProjectName, m, true, openMember, null, Links.reloadRun(this)));
            }
            box.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < members.length() - 1 ? 8 : 0));
        }
        return box;
    }

    private List<SimpleDetailAttachmentsSection.AttachmentInfo> collectAttachmentItems() {
        return SimpleDetailAttachmentsSection.collect(this);
    }

    private void paintAttachmentsSection() {
        if (attachmentsHostContainer == null) return;
        attachmentsHostContainer.removeAllViews();
        List<SimpleDetailAttachmentsSection.AttachmentInfo> attachments = collectAttachmentItems();
        if (attachments.isEmpty()) return;
        attachmentsHostContainer.addView(
                SimpleDetailAttachmentsSection.buildSection(this, attachments), Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void appendAttachmentRows(
            LinearLayout section, List<SimpleDetailAttachmentsSection.AttachmentInfo> attachments) {
        SimpleDetailAttachmentsSection.appendRows(this, section, attachments);
    }

    void paintZhihuComments() {
        if (commentsHostContainer != null) {
            paintZhihuCommentsInto(commentsHostContainer, true);
        }
        if (drawerOpen && drawerTab == DRAWER_TAB_COMMENTS) {
            paintDrawerContents();
        }
    }

    private void paintZhihuCommentsInto(LinearLayout container, boolean showHeader) {
        SimpleDetailCommentsSection.paintInto(this, container, showHeader);
    }

    View buildCommentSortToggle() {
        return SimpleDetailCommentsSection.buildSortToggle(this);
    }

    void applyGlobalSortMode(SimpleCommentModel.SortMode nextMode) {
        if (commentSortMode == nextMode) return;
        commentSortMode = nextMode;
        UiModeStore.setContentSortMode(this, nextMode);
        paintAttachmentsSection();
        paintZhihuComments();
        if (drawerOpen) {
            paintDrawerContents();
        }
    }

    void showReplyDialog(long replyToId, long rootThreadId, String targetAuthor, String targetBody) {
        openCommentComposer(false, replyToId, rootThreadId, targetAuthor, targetBody);
    }

    void openCommentComposer(
            boolean isReviewGroup,
            long replyToId,
            long rootThreadId,
            String targetAuthor,
            String targetBody) {
        commentComposer.open(isReviewGroup, replyToId, rootThreadId, targetAuthor, targetBody);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        commentComposer.handleActivityResult(requestCode, resultCode, data);
    }

    void toggleResolveComment(long commentId, boolean resolved) {
        commentComposer.toggleResolveComment(commentId, resolved);
    }

    private void updateTopDispatchAction(JSONObject candidate) {
        TaskHandoffSheet.bindTopBarAction(topDispatchBtn, this, targetKind == SimpleFeedModel.TargetKind.UNIT && !unitUid.isEmpty(), effectiveProjectId(), targetProjectName, candidate, Links.reloadRun(this));
    }

    // ----------------------------------------- Signature Zhihu Sticky Bottom Bar

    private void renderStickyBarForUnit(JSONObject unit, int commentCount) {
        stickyBar.removeAllViews();
        if (unitUid.isEmpty() || session.isReadOnly()) {
            updateTopDispatchAction(null);
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        JSONObject effectiveUnit = unit != null ? unit : initialRawItem;
        updateTopDispatchAction(effectiveUnit);
        String status = unit != null ? unit.optString("status", "") : resolveInitialStatus();
        String type = unit != null ? unit.optString("type", "") : resolveInitialUnitType();
        String reviewKind = unit != null ? unit.optString("review_kind", "") : resolveInitialReviewKind();
        String bodyForOptions = unit != null ? unit.optString("body", "") : initialBody;
        boolean openDecision = ("decision".equals(type) || SimpleFeedModel.KIND_DECISION.equals(initialKind))
                && !"done".equals(status) && !"abandoned".equals(status);
        boolean inReview = !openDecision && "review".equals(status);
        boolean approval = "approval".equalsIgnoreCase(reviewKind)
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind);

        autoApproval.clearPrimaryAction();
        if (inReview) {
            // Iconic asymmetric Zhihu Blue capsule pair:
            //   approval   -> approve -> active, send back -> open
            //   acceptance -> accept  -> done,   send back -> active
            View approveCapsule = zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(approval ? R.string.needs_approve : R.string.simple_action_accept),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    unitActionOp(approval ? R.string.needs_approve : R.string.simple_action_accept, R.string.needs_accept_note, true, "accepted", approval ? "active" : "done", null, ""));
            autoApproval.bindPrimaryAction(approveCapsule, "accept");
            stickyBar.addView(approveCapsule, Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.needs_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    unitActionOp(R.string.needs_send_back, R.string.needs_send_back_reason, false, "sent_back", approval ? "open" : "active", null, "")),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        } else if (openDecision) {
            View decideCapsule = zhihuCapsule(R.drawable.ic_zhihu_upvote, getString(R.string.needs_kind_decision), ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this), true, SimpleDetailReviewActions.detailDecisionOp(this, bodyForOptions, false));
            autoApproval.bindPrimaryAction(decideCapsule, "decide");
            stickyBar.addView(decideCapsule, Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
            stickyBar.addView(SimpleDetailReviewActions.detailAbandonCapsule(this), Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        } else if (SimpleFeedModel.KIND_QUESTION.equals(initialKind) || "question".equals(type)) {
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_reply,
                    getString(R.string.notify_tag_reply),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> openCommentComposer(false, -1L, -1L, "", "")),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        int attachCount = collectAttachmentItems().size();
        addStickyWriteControl(inReview, () -> openCommentComposer(false, -1L, -1L, "", ""));
        addStickyTrailingActions(attachCount, commentCount, effectiveUnit);
    }

    private void renderStickyBarForReviewGroup(int commentCount) {
        stickyBar.removeAllViews();
        updateTopDispatchAction(null);
        if (reviewGroupId.isEmpty() || session.isReadOnly()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        String rgStatus = loadedReviewGroup == null ? "" : ReviewUi.str(loadedReviewGroup, "status");
        boolean rgClosed = "closed".equalsIgnoreCase(rgStatus) || "done".equalsIgnoreCase(rgStatus);
        boolean isApproval = SimpleFeedModel.KIND_APPROVAL.equals(initialKind)
                || (loadedReviewGroup != null
                && "approval".equalsIgnoreCase(ReviewUi.str(loadedReviewGroup, "review_kind")));
        autoApproval.clearPrimaryAction();
        if (!rgClosed) {
            View rgCapsule = zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(isApproval ? R.string.needs_approve : R.string.simple_action_accept),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showReviewGroupDialog(true, isApproval));
            autoApproval.bindPrimaryAction(rgCapsule, "accept");
            stickyBar.addView(rgCapsule, Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.needs_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> showReviewGroupDialog(false, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        int attachCount = collectAttachmentItems().size();
        addStickyWriteControl(!rgClosed, this::showReviewGroupCommentDialog);
        addStickyTrailingActions(attachCount, commentCount, loadedUnit != null ? loadedUnit : initialRawItem);
    }

    private void addStickyTrailingActions(int attachCount, int commentCount, JSONObject starUnit) {
        if (attachCount > 0) {
            View attachBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_attach,
                    String.valueOf(attachCount), ZhihuReviewCardView.zhihuMuted(this), 14f, 20,
                    () -> openDrawer(DRAWER_TAB_ATTACHMENTS));
            attachBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(attachBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }
        if (commentCount < 0) return;
        if (!unitUid.isEmpty()) {
            View starBtn = ZhihuReviewCardView.markerStarButton(
                    this, effectiveProjectId(), unitUid, starUnit, 20, 13.5f);
            starBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(starBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }
        View countBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_comment,
                getString(R.string.simple_action_comment, commentCount),
                ZhihuReviewCardView.zhihuMuted(this), 14f, 21, () -> openDrawer(DRAWER_TAB_COMMENTS));
        countBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        stickyBar.addView(countBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
    }

    private void renderStickyBarForAutoGroup(List<JSONObject> pending, boolean isApproval) {
        stickyBar.removeAllViews();
        updateTopDispatchAction(null);
        if (session.isReadOnly()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        autoApproval.clearPrimaryAction();
        boolean hasPending = pending != null && !pending.isEmpty();
        if (hasPending) {
            View batchCapsule = zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(isApproval ? R.string.simple_action_approve_all : R.string.review_accept_all),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showAutoGroupBatchDialog(true, isApproval));
            autoApproval.bindPrimaryAction(batchCapsule, "accept");
            stickyBar.addView(batchCapsule, Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.needs_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> showAutoGroupBatchDialog(false, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        addStickyWriteControl(hasPending, this::showAutoGroupBatchCommentDialog);
        addStickyTrailingActions(collectAttachmentItems().size(), -1, null);
    }

    private void addStickyWriteControl(boolean compactIconOnly, Runnable onTap) {
        if (compactIconOnly) {
            stickyBar.addView(new View(this), Ui.lp(0, 1, 1f));
            FrameLayout editBtn = new FrameLayout(this);
            editBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
            editBtn.setContentDescription(getString(R.string.simple_action_comment_pill));
            editBtn.setTooltipText(getString(R.string.simple_action_comment_pill));
            ImageView icon = new ImageView(this);
            icon.setImageResource(R.drawable.ic_web_edit);
            icon.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
            icon.setScaleType(ImageView.ScaleType.FIT_CENTER);
            editBtn.addView(icon, new FrameLayout.LayoutParams(
                    Ui.dp(this, 20), Ui.dp(this, 20), Gravity.CENTER));
            Ui.clickable(editBtn, Async.click(onTap));
            stickyBar.addView(editBtn, Ui.margins(this, Ui.dp(this, 40), Ui.dp(this, 40), 0, 0, 4, 0));
            return;
        }
        TextView writePill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_pill),
                13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
        writePill.setGravity(Gravity.CENTER_VERTICAL);
        writePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        writePill.setPadding(Ui.dp(this, 12), 0, Ui.dp(this, 12), 0);
        Ui.clickable(writePill, Async.click(onTap));
        stickyBar.addView(writePill, Ui.lp(0, Ui.dp(this, 40), 1f));
    }

    // ----------------------------- Zhihu Fig 3/4 Draggable Bottom-Sheet Drawer (Comments + Attachments)

    private final View.OnClickListener drawerCloseClick = v -> closeDrawer();

    private void installBottomSheetDrawer() {
        drawerScrim = new View(this);
        drawerScrim.setBackgroundColor(0x88000000);
        drawerScrim.setVisibility(View.GONE);
        drawerScrim.setAlpha(0f);
        drawerScrim.setOnClickListener(drawerCloseClick);
        stage.addView(drawerScrim, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        drawerSheet = Ui.column(this);
        GradientDrawable sheetBg = new GradientDrawable();
        sheetBg.setColor(ZhihuReviewCardView.zhihuSurface(this));
        float r = Ui.dp(this, 16);
        sheetBg.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        drawerSheet.setBackground(sheetBg);
        drawerSheet.setElevation(Ui.dp(this, 10));
        drawerSheet.setVisibility(View.GONE);
        drawerSheet.setClickable(true);

        // Drag handle + header tabs area (supports smooth vertical drag between half & full height)
        LinearLayout dragHead = Ui.column(this);
        dragHead.setGravity(Gravity.CENTER_HORIZONTAL);
        dragHead.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 8));

        View handle = new View(this);
        handle.setBackground(Ui.rounded(
                androidx.core.graphics.ColorUtils.setAlphaComponent(ZhihuReviewCardView.zhihuMuted(this), 110), 0, this, 999));
        dragHead.addView(handle, Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 4), 0, 0, 0, 10));

        drawerHeaderTabs = Ui.row(this);
        drawerHeaderTabs.setGravity(Gravity.CENTER_VERTICAL);
        dragHead.addView(drawerHeaderTabs, Ui.lp(Ui.MATCH, Ui.WRAP));

        dragHead.setOnTouchListener((v, ev) -> handleDrawerDrag(ev));
        drawerSheet.addView(dragHead, Ui.lp(Ui.MATCH, Ui.WRAP));
        drawerSheet.addView(Ui.divider(this));

        drawerScroll = new android.widget.ScrollView(this);
        drawerScroll.setFillViewport(true);
        drawerBody = Ui.column(this);
        drawerScroll.addView(drawerBody, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        drawerSheet.addView(drawerScroll, Ui.lp(Ui.MATCH, 0, 1f));

        drawerFooter = Ui.column(this);
        drawerSheet.addView(drawerFooter, Ui.lp(Ui.MATCH, Ui.WRAP));

        FrameLayout.LayoutParams sheetLp = new FrameLayout.LayoutParams(Ui.MATCH, Ui.dp(this, 420), Gravity.BOTTOM);
        stage.addView(drawerSheet, sheetLp);
    }

    private int drawerHalfHeightPx() {
        return drawerFullHeightPx();
    }

    private int drawerFullHeightPx() {
        int h = stage != null && stage.getHeight() > 0
                ? stage.getHeight()
                : getResources().getDisplayMetrics().heightPixels;
        return Math.max(Ui.dp(this, 420), Math.round(h * 0.96f));
    }

    private boolean handleDrawerDrag(android.view.MotionEvent ev) {
        if (drawerSheet == null) return false;
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) drawerSheet.getLayoutParams();
        int defaultH = drawerHalfHeightPx();
        int fullH = drawerFullHeightPx();
        switch (ev.getActionMasked()) {
            case android.view.MotionEvent.ACTION_DOWN:
                drawerDragStartRawY = ev.getRawY();
                drawerDragStartHeight = lp.height;
                return true;
            case android.view.MotionEvent.ACTION_MOVE: {
                int deltaUp = Math.round(drawerDragStartRawY - ev.getRawY());
                int nextH = Math.max(Ui.dp(this, 140), Math.min(fullH, drawerDragStartHeight + deltaUp));
                lp.height = nextH;
                drawerSheet.setLayoutParams(lp);
                return true;
            }
            case android.view.MotionEvent.ACTION_UP:
            case android.view.MotionEvent.ACTION_CANCEL: {
                int curH = lp.height;
                if (curH < Math.round(defaultH * 0.68f)) {
                    closeDrawer();
                } else if (curH > Math.round((defaultH + fullH) * 0.5f)) {
                    drawerFullExpanded = true;
                    animateDrawerHeight(fullH);
                } else {
                    drawerFullExpanded = false;
                    animateDrawerHeight(defaultH);
                }
                return true;
            }
            default:
                return false;
        }
    }

    private void animateDrawerHeight(int targetHeight) {
        if (drawerSheet == null) return;
        final FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) drawerSheet.getLayoutParams();
        android.animation.ValueAnimator anim = android.animation.ValueAnimator.ofInt(lp.height, targetHeight);
        anim.setDuration(190);
        anim.setInterpolator(new android.view.animation.DecelerateInterpolator());
        anim.addUpdateListener(a -> {
            lp.height = (Integer) a.getAnimatedValue();
            drawerSheet.setLayoutParams(lp);
        });
        anim.start();
    }

    private void openDrawer(int tab) {
        if (drawerSheet == null || drawerScrim == null) return;
        drawerTab = tab;
        drawerOpen = true;
        drawerFullExpanded = false;
        int halfH = drawerHalfHeightPx();
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) drawerSheet.getLayoutParams();
        lp.height = halfH;
        drawerSheet.setLayoutParams(lp);
        paintDrawerContents();

        drawerScrim.setVisibility(View.VISIBLE);
        drawerScrim.animate().cancel();
        drawerScrim.animate().alpha(1f).setDuration(180).start();

        drawerSheet.setVisibility(View.VISIBLE);
        drawerSheet.animate().cancel();
        drawerSheet.setTranslationY(halfH);
        drawerSheet.animate()
                .translationY(0f)
                .setDuration(220)
                .setInterpolator(new android.view.animation.DecelerateInterpolator())
                .start();
    }

    private void closeDrawer() {
        if (!drawerOpen || drawerSheet == null || drawerScrim == null) return;
        drawerOpen = false;
        drawerScrim.animate().cancel();
        drawerScrim.animate().alpha(0f).setDuration(160)
                .withEndAction(() -> {
                    if (!drawerOpen) drawerScrim.setVisibility(View.GONE);
                }).start();
        int h = drawerSheet.getHeight() > 0 ? drawerSheet.getHeight() : drawerHalfHeightPx();
        drawerSheet.animate().cancel();
        drawerSheet.animate().translationY(h).setDuration(180)
                .withEndAction(() -> {
                    if (!drawerOpen) {
                        drawerSheet.setVisibility(View.GONE);
                        drawerSheet.setTranslationY(0f);
                    }
                }).start();
    }

    private void paintDrawerContents() {
        if (drawerHeaderTabs == null || drawerBody == null || drawerFooter == null) return;
        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(latestComments, commentSortMode);
        List<SimpleDetailAttachmentsSection.AttachmentInfo> attachments = collectAttachmentItems();

        drawerHeaderTabs.removeAllViews();
        drawerHeaderTabs.addView(drawerTabLabel(
                getString(R.string.simple_drawer_comments, grouped.totalCount),
                drawerTab == DRAWER_TAB_COMMENTS,
                () -> {
                    drawerTab = DRAWER_TAB_COMMENTS;
                    paintDrawerContents();
                }), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 18, 0));

        drawerHeaderTabs.addView(drawerTabLabel(
                getString(R.string.simple_drawer_attachments, attachments.size()),
                drawerTab == DRAWER_TAB_ATTACHMENTS,
                () -> {
                    drawerTab = DRAWER_TAB_ATTACHMENTS;
                    paintDrawerContents();
                }), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        drawerHeaderTabs.addView(new View(this), Ui.lp(0, 1, 1f));

        if ((drawerTab == DRAWER_TAB_COMMENTS && grouped.totalCount > 1)
                || (drawerTab == DRAWER_TAB_ATTACHMENTS && attachments.size() > 1)) {
            drawerHeaderTabs.addView(buildCommentSortToggle(), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }

        // Circular "×" close button matching Fig 3 top-right
        TextView closeBtn = Ui.label(this, "×", 18f, ZhihuReviewCardView.zhihuMuted(this), false);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        closeBtn.setContentDescription(getString(R.string.cancel));
        Ui.clickable(closeBtn, drawerCloseClick);
        drawerHeaderTabs.addView(closeBtn, Ui.lp(Ui.dp(this, 28), Ui.dp(this, 28)));

        drawerBody.removeAllViews();
        drawerFooter.removeAllViews();

        if (drawerTab == DRAWER_TAB_COMMENTS) {
            paintZhihuCommentsInto(drawerBody, false);
            if (!session.isReadOnly() && (!unitUid.isEmpty() || !reviewGroupId.isEmpty())) {
                drawerFooter.addView(Ui.divider(this));
                LinearLayout inputRow = Ui.row(this);
                inputRow.setGravity(Gravity.CENTER_VERTICAL);
                inputRow.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
                inputRow.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 14), Ui.dp(this, 10));
                TextView inputPill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_hint),
                        13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
                inputPill.setGravity(Gravity.CENTER_VERTICAL);
                inputPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
                inputPill.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
                Ui.clickable(inputPill, v -> {
                    if (!unitUid.isEmpty()) {
                        openCommentComposer(false, -1L, -1L, "", "");
                    } else {
                        showReviewGroupCommentDialog();
                    }
                });
                inputRow.addView(inputPill, Ui.lp(Ui.MATCH, Ui.dp(this, 36)));
                drawerFooter.addView(inputRow, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        } else {
            drawerBody.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 24));
            if (attachments.isEmpty()) {
                TextView empty = Ui.label(this, getString(R.string.simple_drawer_no_attachments),
                        13.5f, ZhihuReviewCardView.zhihuMuted(this), false);
                empty.setGravity(Gravity.CENTER);
                empty.setPadding(0, Ui.dp(this, 32), 0, Ui.dp(this, 32));
                drawerBody.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            } else {
                appendAttachmentRows(drawerBody, attachments);
            }
        }
    }

    private TextView drawerTabLabel(String text, boolean active, Runnable onTap) {
        TextView tv = Ui.oneLine(Ui.label(this, text,
                active ? 15.5f : 14.5f,
                active ? ZhihuReviewCardView.zhihuTitle(this) : ZhihuReviewCardView.zhihuMuted(this),
                active));
        tv.setPadding(Ui.dp(this, 2), Ui.dp(this, 4), Ui.dp(this, 2), Ui.dp(this, 4));
        Ui.clickable(tv, Async.click(onTap));
        return tv;
    }

    @Override public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus); if (hasFocus) commentComposer.onHostWindowFocus();
    }
    @Override protected void onResume() {
        super.onResume();
        if (!ready()) return;
        if ((targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP
                || targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP)
                && mutationVersion != seenMutationVersion) {
            seenMutationVersion = mutationVersion;
            reload();
        }
        SimpleCommentModel.SortMode saved = UiModeStore.getContentSortMode(this);
        if (saved != commentSortMode) {
            commentSortMode = saved;
            paintAttachmentsSection();
            paintZhihuComments();
            if (drawerOpen) {
                paintDrawerContents();
            }
        }
    }

    @Override
    public void onBackPressed() {
        if (drawerOpen) {
            closeDrawer();
            return;
        }
        loadGeneration++;
        if (scrollJumpBtn != null) scrollJumpBtn.animate().cancel();
        if (drawerSheet != null) drawerSheet.animate().cancel();
        super.onBackPressed();
    }

    @Override
    public void finish() {
        loadGeneration++;
        if (scrollJumpBtn != null) scrollJumpBtn.animate().cancel();
        if (drawerSheet != null) drawerSheet.animate().cancel();
        super.finish();
    }

    private View zhihuCapsule(int iconRes, String label, int fg, int bg, boolean bold, Runnable onClick) {
        return SimpleDetailReviewActions.zhihuCapsule(this, iconRes, label, fg, bg, bold, onClick);
    }

    private static final class ReviewOp implements Runnable, View.OnClickListener {
        private final SimpleFeedDetailActivity a;
        private final int mode, titleRes, hintRes;
        private final boolean f1, f2;
        private final String s1, s2, prefill;
        private final List<String> opts;
        ReviewOp(SimpleFeedDetailActivity a, int mode, boolean f1, boolean f2) { this.a = a; this.mode = mode; this.f1 = f1; this.f2 = f2; titleRes = 0; hintRes = 0; s1 = null; s2 = null; prefill = ""; opts = null; }
        ReviewOp(SimpleFeedDetailActivity a, int t, int h, boolean opt, String ck, String ns, List<String> o, String pf) { this.a = a; this.mode = 2; titleRes = t; hintRes = h; f1 = opt; f2 = false; s1 = ck; s2 = ns; opts = o; prefill = pf; }
        @Override public void run() {
            if (mode == 0) a.showReviewGroupDialog(f1, f2);
            else if (mode == 1) a.showAutoGroupBatchDialog(f1, f2);
            else a.showUnitActionDialog(titleRes, hintRes, f1, s1, s2, opts, prefill);
        }
        @Override public void onClick(View v) { run(); }
    }
    ReviewOp unitActionOp(int t, int h, boolean opt, String ck, String ns, List<String> o, String pf) { return new ReviewOp(this, t, h, opt, ck, ns, o, pf); }

    private void showUnitActionDialog(
            int titleRes,
            int hintRes,
            boolean optional,
            String commentKind,
            String nextStatus,
            List<String> quickOptions) {
        showUnitActionDialog(titleRes, hintRes, optional, commentKind, nextStatus, quickOptions, "");
    }

    private void showUnitActionDialog(
            int titleRes,
            int hintRes,
            boolean optional,
            String commentKind,
            String nextStatus,
            List<String> quickOptions,
            String prefillText) {
        SimpleDetailReviewActions.showUnitActionDialog(
                this, titleRes, hintRes, optional, commentKind, nextStatus, quickOptions, prefillText);
    }

    private void showReviewGroupDialog(boolean accept, boolean approval) {
        SimpleDetailReviewActions.showReviewGroupDialog(this, accept, approval);
    }

    private void showReviewGroupCommentDialog() {
        openCommentComposer(true, -1L, -1L, "", "");
    }

    private void showAutoGroupBatchDialog(boolean accept, boolean approval) {
        SimpleDetailReviewActions.showAutoGroupBatchDialog(this, accept, approval);
    }

    private void showAutoGroupBatchCommentDialog() {
        SimpleDetailReviewActions.showAutoGroupBatchCommentDialog(this);
    }

    // --------------------------------------------------- Safe Simple Mode Links

    void loadSimpleMarkdownImage(String href, String caption, ImageView target) {
        SimpleDetailLinkNavigator.loadMarkdownImage(this, href, caption, target);
    }

    void handleSimpleLink(String href) {
        SimpleDetailLinkNavigator.handleLink(this, href);
    }

    // -------------------------------------------------------- Helpers

    @Override
    protected String activeMediaProjectId() {
        return effectiveProjectId();
    }

    String effectiveProjectId() {
        if (targetProjectId != null && !targetProjectId.isEmpty()) return targetProjectId;
        return session == null ? "" : session.projectId;
    }

    private List<SimpleFeedModel.MediaRef> collectUnitMedia(JSONObject unit, String reviewNote) {
        List<SimpleFeedModel.MediaRef> out = unit != null
                ? SimpleFeedModel.extractMedia(unit, unit.optString("body", ""), reviewNote)
                : new ArrayList<>();
        out = FeedMediaExtractor.mergeUniqueMedia(out, initialMedia);
        return FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                out, loadedReview, loadedReviewGroup, initialRawItem);
    }

    private TextView buildHeaderStatusChip(String kind, SimpleFeedModel.ArticleMeta meta, JSONArray members) {
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
            if (autoGroupLoaded && !loadedAutoGroupMembers.isEmpty() && pendingAutoGroupMembers().isEmpty()) {
                return Ui.chip(this, Labels.of(this, "done"), Ui.semOk(this), Ui.semOkBg(this));
            }
            int n = Math.max(2, members != null && members.length() > 0 ? members.length() : autoGroupMemberUids.size());
            return Ui.chip(this, getString(SimpleFeedModel.KIND_APPROVAL.equals(kind)
                    ? R.string.simple_kind_autogroup_approval : R.string.simple_kind_autogroup_delivery, n),
                    ZhihuReviewCardView.kindColor(this, kind), ZhihuReviewCardView.kindSoft(this, kind));
        }
        if (targetKind == SimpleFeedModel.TargetKind.UNIT && loadedUnit != null) {
            String st = safe(loadedUnit.optString("status", "")).toLowerCase(Locale.ROOT);
            String tp = safe(loadedUnit.optString("type", "")).toLowerCase(Locale.ROOT);
            String out = meta == null ? "" : safe(meta.roundOutcome).toLowerCase(Locale.ROOT);
            boolean sentBack = "sent-back".equals(out) || "sent_back".equals(out);
            if (!st.isEmpty() && !"review".equals(st) && !(("open".equals(st)) && ("decision".equals(tp) || "question".equals(tp)))) {
                String lbl = "done".equals(st) && ("decision".equals(tp) || SimpleFeedModel.KIND_DECISION.equals(initialKind))
                        ? getString(R.string.needs_outcome_decided)
                        : sentBack ? getString(R.string.needs_outcome_sent_back)
                        : "active".equals(st) && "accepted".equals(out)
                                && (SimpleFeedModel.KIND_APPROVAL.equals(initialKind) || "approval".equalsIgnoreCase(loadedUnit.optString("review_kind", "")))
                        ? getString(R.string.needs_approved) : Labels.of(this, st);
                int fg = sentBack ? Ui.semWarn(this) : ("done".equals(st) || "accepted".equals(out) ? Ui.semOk(this) : Ui.statusColor(this, st));
                int bg = sentBack ? Ui.semWarnBg(this) : ("done".equals(st) || "accepted".equals(out) ? Ui.semOkBg(this) : Ui.statusSoft(this, st));
                return Ui.chip(this, lbl, fg, bg);
            }
        }
        return ZhihuReviewCardView.kindChip(this, kind);
    }

    private String resolveDisplayKind(String status, String unitType, JSONObject unit) {
        if ("decision".equalsIgnoreCase(unitType)) return SimpleFeedModel.KIND_DECISION;
        if ("question".equalsIgnoreCase(unitType)) return SimpleFeedModel.KIND_QUESTION;
        if ("review".equalsIgnoreCase(status)) {
            if ("approval".equalsIgnoreCase(unit.optString("review_kind", ""))) {
                return SimpleFeedModel.KIND_APPROVAL;
            }
            return SimpleFeedModel.KIND_ACCEPTANCE;
        }
        return initialKind;
    }

    private String resolveAuthor(JSONObject unit) {
        SimpleFeedModel.AuthorInfo info = SimpleFeedModel.resolveUnitAuthor(
                unit, loadedReviewGroup, initialRawItem, initialAuthor, initialAuthorSessionId);
        return !info.label.isEmpty() ? info.label : initialAuthor;
    }

    private boolean isAwaitingAuthorLoad() {
        if (detailLoadAttempted) return false;
        if (targetKind == SimpleFeedModel.TargetKind.UNIT) return loadedUnit == null;
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP) return loadedReviewGroup == null;
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) return loadedAutoGroupMembers.isEmpty();
        return false;
    }

    private String authorCacheUid() {
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            return reviewGroupId;
        }
        if (!unitUid.isEmpty()) return unitUid;
        return displayUid;
    }

    private SimpleFeedModel.AuthorInfo resolveAuthorInfo(String explicitAuthor, boolean allowAssigneeFallback) {
        JSONObject primaryUnit = loadedUnit != null ? loadedUnit : loadedReviewGroupMemberUnit;
        if (primaryUnit == null && !loadedAutoGroupMembers.isEmpty()) {
            for (JSONObject m : loadedAutoGroupMembers) {
                SimpleFeedModel.AuthorInfo cand = SimpleFeedModel.resolveUnitAuthor(
                        m, null, null, "", "", allowAssigneeFallback);
                if (cand.isAgent && (!cand.label.isEmpty() || !cand.sessionId.isEmpty())) {
                    return cand;
                }
            }
            primaryUnit = loadedAutoGroupMembers.get(0);
        }
        String fbAuthor = !safe(explicitAuthor).isEmpty() ? explicitAuthor : initialAuthor;
        SimpleFeedModel.AuthorInfo resolved = SimpleFeedModel.resolveUnitAuthor(
                primaryUnit, loadedReviewGroup, initialRawItem, fbAuthor, resolveAuthorSessionId(),
                allowAssigneeFallback);
        if (primaryUnit == null && loadedReviewGroup == null && loadedAutoGroupMembers.isEmpty()) {
            SimpleFeedModel.AuthorInfo cached = SimpleFeedCache.cachedUnitAuthor(
                    effectiveProjectId(), authorCacheUid());
            if (cached != null
                    && ((resolved.label.isEmpty() && resolved.sessionId.isEmpty())
                    || SimpleFeedModel.isGenericAgentLabel(resolved.label)
                    || (!resolved.isAgent && cached.isAgent)
                    || (resolved.sessionId.isEmpty() && !cached.sessionId.isEmpty()))) {
                return cached;
            }
        }
        return resolved;
    }

    private String resolveAuthorSessionId() {
        String sid = SimpleFeedModel.extractAuthorSessionId(loadedUnit);
        if (!sid.isEmpty()) return sid;
        sid = SimpleFeedModel.extractAuthorSessionId(loadedReviewGroupMemberUnit);
        if (!sid.isEmpty()) return sid;
        sid = SimpleFeedModel.extractAuthorSessionId(loadedReview);
        if (!sid.isEmpty()) return sid;
        sid = SimpleFeedModel.extractAuthorSessionId(loadedReviewGroup);
        if (!sid.isEmpty()) return sid;
        for (JSONObject m : loadedAutoGroupMembers) {
            sid = SimpleFeedModel.extractAuthorSessionId(m);
            if (!sid.isEmpty()) return sid;
        }
        if (!initialAuthorSessionId.isEmpty()) return initialAuthorSessionId;
        return SimpleFeedModel.extractAuthorSessionId(initialRawItem);
    }

    private String firstMemberUidFallback() {
        if (!autoGroupMemberUids.isEmpty()) return autoGroupMemberUids.get(0);
        if (loadedReviewGroup != null) {
            JSONArray ms = loadedReviewGroup.optJSONArray("members");
            if (ms != null && ms.length() > 0) {
                return SimpleFeedModel.extractUnitUid(ms.optJSONObject(0));
            }
        }
        return "";
    }

    private static String safe(String v) {
        return v == null ? "" : v.trim();
    }
}
