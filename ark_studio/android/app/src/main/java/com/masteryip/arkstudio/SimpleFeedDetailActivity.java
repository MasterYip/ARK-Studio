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
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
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
    static final String EXTRA_AUTO_ACTION = "auto_action";
    static final String ACTION_APPROVE = "approve";
    static final String ACTION_ACCEPT = "accept";
    static final String ACTION_SEND_BACK = "send_back";
    static final String ACTION_DECIDE = "decide";
    static final String ACTION_REPLY = "reply";

    private static final Pattern UNIT_REF = Pattern.compile(
            "^(?:unit:)?(?:(prj_[A-Za-z0-9]+)/)?([A-Za-z]{1,8}-\\d{1,10})$");
    private static final Pattern SESSION_LINK_REF = Pattern.compile(
            "^(?:session:)?(s_\\d{14}[0-9a-f]{6})$");

    /** Bumped after any mutation so feed/review pages refresh on resume. */
    static volatile long mutationVersion = 0L;

    private SimpleFeedModel.TargetKind targetKind = SimpleFeedModel.TargetKind.PREVIEW_ONLY;
    private String targetProjectId = "";
    private String targetProjectName = "";
    private String displayUid = "";
    private String unitUid = "";
    private String reviewGroupId = "";
    private String initialTitle = "";
    private String initialKind = SimpleFeedModel.KIND_OTHER;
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
    private String pendingAutoAction = "";
    private final List<SimpleFeedModel.MediaRef> initialMedia = new ArrayList<>();
    private final List<String> autoGroupMemberUids = new ArrayList<>();
    private JSONObject initialRawItem;

    private JSONObject loadedUnit;
    private JSONObject loadedReview;
    private JSONObject loadedReviewGroup;
    private JSONObject loadedReviewGroupMemberUnit;
    private final List<JSONObject> loadedAutoGroupMembers = new ArrayList<>();
    private NeedsCards.Card loadedAutoGroupCard;
    private boolean autoGroupLoaded = false;
    private boolean detailLoadAttempted = false;
    private long seenMutationVersion = 0L;
    private int loadGeneration;

    private static final int DRAWER_TAB_COMMENTS = 0;
    private static final int DRAWER_TAB_ATTACHMENTS = 1;
    private static final int REQ_PICK_COMMENT_IMAGES = 4108;
    private static final int MAX_COMPOSER_IMAGES = 6;
    private static final long MAX_RAW_IMAGE_BYTES = 3L * 1024 * 1024;

    private TextView scrollJumpBtn;
    private boolean nearBottom;
    private LinearLayout stickyBar;
    private View stickyDivider;
    private View commentsSectionAnchor;
    private LinearLayout commentsHostContainer;
    private LinearLayout attachmentsHostContainer;
    private JSONArray latestComments;
    private final Set<Long> expandedReplyThreads = new HashSet<>();
    private final Set<Long> expandedLongComments = new HashSet<>();
    private boolean showResolvedComments = false;
    private SimpleCommentModel.SortMode commentSortMode = SimpleCommentModel.SortMode.DEFAULT;

    // Zhihu bottom-docked reply & comment composer with multi-image attachments
    private final List<Uri> pendingComposerImages = new ArrayList<>();
    private AppCompatDialog activeComposerDialog;
    private HorizontalScrollView composerImageStripScroll;
    private LinearLayout composerImageStripRow;
    private ImageView composerImageBtn;
    private Runnable composerStateUpdater;
    private boolean composerSending = false;

    // Zhihu Fig 3/4 draggable half-expanded -> full bottom-sheet drawer for Comments & Attachments
    private View drawerScrim;
    private LinearLayout drawerSheet;
    private LinearLayout drawerHeaderTabs;
    private LinearLayout drawerBody;
    private LinearLayout drawerFooter;
    private boolean drawerOpen = false;
    private boolean drawerFullExpanded = false;
    private int drawerTab = DRAWER_TAB_COMMENTS;
    private float drawerDragStartRawY;
    private int drawerDragStartHeight;

    public static Intent intent(Context c, SimpleFeedModel.FeedItem item) {
        if (c instanceof BaseActivity && item != null && item.unread) {
            SimpleFeedPage.markFeedItemReadAsync((BaseActivity) c, item);
        }
        Intent in = new Intent(c, SimpleFeedDetailActivity.class);
        if (item == null) return in;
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
                            .put("poster_url", ref.posterUrl));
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
        Intent in = intent(c, item);
        if (autoAction != null && !autoAction.isEmpty()) in.putExtra(EXTRA_AUTO_ACTION, autoAction);
        if (scrollToComments) in.putExtra(EXTRA_SCROLL_TO_COMMENTS, true);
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
        String barTitle = targetProjectName.isEmpty() ? getString(R.string.simple_nav_feed) : targetProjectName;
        buildFrame(barTitle, true);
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
                                o.optString("poster_url", "")));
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
        root.addView(stickyBar, Ui.lp(Ui.MATCH, Ui.WRAP));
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
        NeedsCards.Card autoGroupCard;
        List<JSONObject> autoGroupMembers;
    }

    @Override
    protected void reload() {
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
        final int ticket = ++loadGeneration;
        final String requestedUid = unitUid;
        Async.run(this, () -> {
            DetailBundle bundle = new DetailBundle();
            final ArkClient finalClient = !targetProjectId.isEmpty()
                    ? api.forProject(targetProjectId) : api;
            // Always fetch /review in parallel (best-effort) so round history & revision status
            // are available even after send-back or acceptance.
            java.util.concurrent.Future<JSONObject> reviewFut = SimpleFeedCache.submit(() -> {
                try {
                    return finalClient.get("/api/units/" + ArkClient.enc(requestedUid) + "/review");
                } catch (ApiException ignored) {
                    return null;
                }
            });
            JSONObject res = finalClient.get("/api/units/" + ArkClient.enc(requestedUid));
            JSONObject unit = res.optJSONObject("unit");
            // Strict identity guard: never render an unrelated unit
            if (unit != null) {
                String returnedUid = ReviewUi.str(unit, "uid");
                if (returnedUid.isEmpty() || returnedUid.equalsIgnoreCase(requestedUid)) {
                    bundle.unit = unit;
                    List<String> loadedUnitTags = com.masteryip.arkstudio.model.NodeMarkers.tagsFromJson(unit);
                    MarkerPickerSheet.rememberTags(effectiveProjectId(), requestedUid, loadedUnitTags);
                    MarkerPickerSheet.discoverFoldersFromTags(this, loadedUnitTags);
                }
            }
            if (bundle.unit != null) {
                try {
                    bundle.review = reviewFut.get(5, java.util.concurrent.TimeUnit.SECONDS);
                } catch (java.util.concurrent.TimeoutException ignored) {
                    reviewFut.cancel(true);
                } catch (Exception ignored) {}
            } else {
                reviewFut.cancel(true);
            }
            return bundle;
        }, bundle -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            detailLoadAttempted = true;
            if (bundle.unit == null) {
                renderPreviewOrReviewGroup();
                return;
            }
            loadedUnit = bundle.unit;
            loadedReview = bundle.review;
            BadgeStore.get().markUnitOpenedForProject(session, api, effectiveProjectId(), "u:" + requestedUid);
            renderLoadedUnit();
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

    /** Loads a Review Group ({@code RG-n}) natively via {@code GET /api/reviews/{id}}. */
    private void reloadReviewGroup() {
        final int ticket = ++loadGeneration;
        final String requestedRgId = reviewGroupId;
        Async.run(this, () -> {
            DetailBundle bundle = new DetailBundle();
            ArkClient client = !targetProjectId.isEmpty()
                    ? api.forProject(targetProjectId) : api;
            JSONObject res = client.get("/api/reviews/" + ArkClient.enc(requestedRgId));
            JSONObject rg = res.optJSONObject("review");
            if (rg == null && (res.has("members") || res.has("id"))) {
                rg = res;
            }
            bundle.reviewGroup = rg;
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
            loadedReviewGroup = bundle.reviewGroup;
            loadedReviewGroupMemberUnit = bundle.unit;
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
        Set<String> seenMedia = new LinkedHashSet<>();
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
            for (SimpleFeedModel.MediaRef ref : SimpleFeedModel.extractMedia(m, ReviewUi.str(m, "review_note"))) {
                if (seenMedia.add(ref.url)) media.add(ref);
            }
        }
        for (SimpleFeedModel.MediaRef ref : initialMedia) {
            if (seenMedia.add(ref.url)) media.add(ref);
        }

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

    private List<JSONObject> pendingAutoGroupMembers() {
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

    private List<JSONObject> initialAutoGroupMembersFallback() {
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

    private boolean isAutoGroupApproval(List<JSONObject> pending) {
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
        return out;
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
        if (pendingScrollToComments) {
            pendingScrollToComments = false;
            postActionIfAlive(() -> openDrawer(DRAWER_TAB_COMMENTS), 120);
        }
        if (pendingAutoAction.isEmpty() || session.isReadOnly()) return;
        String action = pendingAutoAction;
        pendingAutoAction = "";
        if (ACTION_REPLY.equals(action)) {
            boolean isGroup = targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && unitUid.isEmpty();
            postActionIfAlive(() -> openCommentComposer(isGroup, -1L, -1L, "", ""), 140);
            return;
        }
        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            boolean isApproval = SimpleFeedModel.KIND_APPROVAL.equals(initialKind);
            if (ACTION_APPROVE.equals(action) || ACTION_ACCEPT.equals(action)) {
                postActionIfAlive(() -> showReviewGroupDialog(true, isApproval), 140);
            } else if (ACTION_SEND_BACK.equals(action)) {
                postActionIfAlive(() -> showReviewGroupDialog(false, isApproval), 140);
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
                postActionIfAlive(() -> showAutoGroupBatchDialog(true, isApproval), 140);
            } else if (ACTION_SEND_BACK.equals(action)) {
                postActionIfAlive(() -> showAutoGroupBatchDialog(false, isApproval), 140);
            } else if (ACTION_REPLY.equals(action)) {
                postActionIfAlive(this::showAutoGroupBatchCommentDialog, 140);
            }
            return;
        }
        if (unit == null || unitUid.isEmpty()) return;
        boolean approval = "approval".equalsIgnoreCase(unit.optString("review_kind", ""))
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind);
        if (ACTION_APPROVE.equals(action) || ACTION_ACCEPT.equals(action)) {
            postActionIfAlive(() -> showUnitActionDialog(
                    approval ? R.string.simple_action_approve : R.string.simple_action_accept,
                    R.string.needs_accept_note, true, "accepted",
                    approval ? "active" : "done", null), 140);
        } else if (ACTION_SEND_BACK.equals(action)) {
            postActionIfAlive(() -> showUnitActionDialog(
                    R.string.simple_action_send_back,
                    R.string.needs_send_back_reason, false, "sent_back",
                    approval ? "open" : "active", null), 140);
        } else if (ACTION_DECIDE.equals(action)) {
            List<String> options = InlineReview.options(unit.optString("body", ""));
            postActionIfAlive(() -> showUnitActionDialog(
                    R.string.simple_action_decide,
                    R.string.needs_decide_answer, false, "decided", "done", options), 140);
        }
    }

    @Override
    protected void onDestroy() {
        if (activeComposerDialog != null) {
            try { activeComposerDialog.dismiss(); } catch (Exception ignored) {}
            activeComposerDialog = null;
        }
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

    private void renderPreviewOrReviewGroup() {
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

        renderZhihuArticle(titleStr, initialAuthor, projDisplay, initialKind, meta,
                initialReviewNote, initialBody, initialMedia, members, comments);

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

    private String resolveInitialReviewKind() {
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
            NodeMenu.showForReviewGroup(this, projId, projName, rg, null, this::reload);
            return;
        }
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
            NodeMenu.showForProject(this, projId, projName, unit, false, null, null, this::reload);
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
        TextView headerKindChip;
        if (targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
            int batchN = Math.max(2, members != null && members.length() > 0
                    ? members.length() : autoGroupMemberUids.size());
            String agLabel = getString(SimpleFeedModel.KIND_APPROVAL.equals(kind)
                    ? R.string.simple_kind_autogroup_approval
                    : R.string.simple_kind_autogroup_delivery, batchN);
            headerKindChip = Ui.chip(this, agLabel,
                    ZhihuReviewCardView.kindColor(this, kind),
                    ZhihuReviewCardView.kindSoft(this, kind));
        } else {
            headerKindChip = ZhihuReviewCardView.kindChip(this, kind);
        }
        authorBar.addView(headerKindChip,
                Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        authorBlock.addView(authorBar, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Full-width wrapping metadata strip (project, UID, review round/revision, edit count, last updated time)
        FlowLayout metaFlow = new FlowLayout(this, 6, 5);
        int pillBg = ZhihuReviewCardView.zhihuPillBg(this);
        int muted = ZhihuReviewCardView.zhihuMuted(this);
        if (!projDisplay.isEmpty() && !projDisplay.equals(who)) {
            metaFlow.addView(buildAuthorMetaChip("#" + projDisplay, muted, pillBg));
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
        List<AttachmentInfo> attachments = collectAttachmentItems();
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
        if (rootView instanceof RichDocumentView || rootView instanceof android.widget.TableLayout) {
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
        heading.addView(Ui.label(this, getString(R.string.simple_action_decide),
                13.5f, ZhihuReviewCardView.zhihuBlue(this), true), Ui.lp(Ui.WRAP, Ui.WRAP));
        box.addView(heading, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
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
            row.addView(Ui.mediumLabel(this, "›", 16f, ZhihuReviewCardView.zhihuBlue(this)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            Ui.clickable(row, v -> showUnitActionDialog(
                    R.string.simple_action_decide,
                    R.string.needs_decide_answer, false, "decided", "done", options, opt));
            box.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < options.size() - 1 ? 6 : 0));
        }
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
        if (rootView instanceof RichDocumentView || rootView instanceof android.widget.TableLayout) {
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
        LinearLayout wrap = Ui.column(this);
        int slideW = Math.max(Ui.dp(this, 240), getResources().getDisplayMetrics().widthPixels - Ui.dp(this, 36));
        int slideH = Math.min(Ui.dp(this, 280), Math.round(slideW * 0.66f));
        String projScope = effectiveProjectId();

        FrameLayout frame = new FrameLayout(this);
        frame.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 10));
        frame.setClipToOutline(true);

        HorizontalStripScrollView pager = new HorizontalStripScrollView(this);
        LinearLayout track = Ui.row(this);
        final ImageView[] slideImages = new ImageView[media.size()];
        final boolean[] loadedSlides = new boolean[media.size()];
        for (int i = 0; i < media.size(); i++) {
            final int slideIdx = i;
            final SimpleFeedModel.MediaRef ref = media.get(i);
            final String cap = ref.caption.isEmpty() ? fallbackTitle : ref.caption;
            FrameLayout slide = new FrameLayout(this);
            slide.setBackgroundColor(ZhihuReviewCardView.zhihuPillBg(this));

            ImageView img = new ImageView(this);
            img.setScaleType(ImageView.ScaleType.CENTER_CROP);
            img.setContentDescription(cap);
            slideImages[i] = img;
            slide.addView(img, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            if (ref.isVideo) {
                img.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                TextView vTag = Ui.label(this, getString(R.string.simple_video_tag), 10f, Color.WHITE, true);
                vTag.setBackground(Ui.rounded(0xB30F172A, 0, this, 5));
                vTag.setPadding(Ui.dp(this, 7), Ui.dp(this, 2.5f), Ui.dp(this, 7), Ui.dp(this, 2.5f));
                FrameLayout.LayoutParams vLp = new FrameLayout.LayoutParams(
                        Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.START);
                vLp.setMargins(Ui.dp(this, 10), Ui.dp(this, 10), 0, 0);
                slide.addView(vTag, vLp);

                TextView play = Ui.label(this, getString(R.string.simple_play_video), 14.5f, Color.WHITE, true);
                play.setGravity(Gravity.CENTER);
                play.setBackground(Ui.rounded(0xB80F172A, 0xCCFFFFFF, this, 999));
                play.setPadding(Ui.dp(this, 18), Ui.dp(this, 10), Ui.dp(this, 18), Ui.dp(this, 10));
                slide.addView(play, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP, Gravity.CENTER));
            }
            Ui.clickable(slide, v -> ZhihuReviewCardView.openMediaPreview(
                    this, media, slideIdx, fallbackTitle, projScope));
            track.addView(slide, new LinearLayout.LayoutParams(slideW, slideH));
        }
        java.util.function.IntConsumer loadOneSlide = idx -> {
            if (idx < 0 || idx >= media.size() || loadedSlides[idx]) return;
            loadedSlides[idx] = true;
            SimpleFeedModel.MediaRef ref = media.get(idx);
            ImageView img = slideImages[idx];
            if (img == null) return;
            if (ref.isVideo) {
                String poster = !ref.posterUrl.isEmpty() ? ref.posterUrl : Images.videoThumbUrl(ref.url);
                if (!poster.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, poster), 1080, img);
                }
            } else if (!ref.url.isEmpty()) {
                String absUrl = Links.absolute(this, ref.url);
                if (!absUrl.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope, absUrl, 1080, img);
                }
            }
        };
        java.util.function.IntConsumer ensureSlideWindow = center -> {
            loadOneSlide.accept(center);
            loadOneSlide.accept(center - 1);
            loadOneSlide.accept(center + 1);
        };
        // Lazy-load only slides 0 and 1 initially to avoid flooding the network on large galleries
        loadOneSlide.accept(0);
        if (media.size() > 1) loadOneSlide.accept(1);

        pager.addView(track);
        frame.addView(pager, new FrameLayout.LayoutParams(Ui.MATCH, slideH));

        final TextView counter = Ui.label(this, "1 / " + media.size(), 11.5f, Color.WHITE, true);
        counter.setBackground(Ui.rounded(0xA60F172A, 0, this, 999));
        counter.setPadding(Ui.dp(this, 10), Ui.dp(this, 3.5f), Ui.dp(this, 10), Ui.dp(this, 3.5f));
        if (media.size() > 1) {
            FrameLayout.LayoutParams cLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.END);
            cLp.setMargins(0, Ui.dp(this, 10), Ui.dp(this, 10), 0);
            frame.addView(counter, cLp);
        }
        wrap.addView(frame, Ui.lp(Ui.MATCH, slideH));

        // Dynamic caption below the active gallery slide
        final TextView captionView = Ui.label(this, "", 12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        captionView.setMaxLines(2);
        captionView.setEllipsize(TextUtils.TruncateAt.END);
        String firstCap = media.get(0).caption;
        if (!firstCap.isEmpty()) {
            captionView.setText(firstCap);
            captionView.setVisibility(View.VISIBLE);
        } else {
            captionView.setVisibility(View.GONE);
        }
        wrap.addView(captionView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 2, 6, 2, 0));

        if (media.size() > 1) {
            // Interactive thumbnail strip selector + indicator dots (lazy-loaded thumbs)
            HorizontalStripScrollView thumbScroll = new HorizontalStripScrollView(this);
            LinearLayout thumbRow = Ui.row(this);
            List<FrameLayout> thumbCards = new ArrayList<>();
            final ImageView[] thumbImages = new ImageView[media.size()];
            final boolean[] loadedThumbs = new boolean[media.size()];
            final int thumbSlotPx = Ui.dp(this, 62);
            java.util.function.IntConsumer loadOneThumb = idx -> {
                if (idx < 0 || idx >= media.size() || loadedThumbs[idx]) return;
                loadedThumbs[idx] = true;
                SimpleFeedModel.MediaRef ref = media.get(idx);
                ImageView iv = thumbImages[idx];
                if (iv == null) return;
                if (ref.isVideo) {
                    String poster = !ref.posterUrl.isEmpty() ? ref.posterUrl : Images.videoThumbUrl(ref.url);
                    if (!poster.isEmpty()) {
                        Images.loadForProject(this, api, session, projScope,
                                Links.absolute(this, poster), 220, iv);
                    }
                } else if (!ref.url.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, ref.url), 220, iv);
                }
            };
            java.util.function.IntConsumer ensureThumbWindow = center -> {
                for (int j = Math.max(0, center - 3); j <= Math.min(media.size() - 1, center + 5); j++) {
                    loadOneThumb.accept(j);
                }
            };
            for (int i = 0; i < media.size(); i++) {
                final int idx = i;
                SimpleFeedModel.MediaRef ref = media.get(i);
                FrameLayout thumbWrap = new FrameLayout(this);
                thumbWrap.setPadding(Ui.dp(this, 2), Ui.dp(this, 2), Ui.dp(this, 2), Ui.dp(this, 2));
                thumbWrap.setBackground(Ui.rounded(Color.TRANSPARENT,
                        i == 0 ? ZhihuReviewCardView.zhihuBlue(this) : Color.TRANSPARENT, this, 7));

                FrameLayout inner = new FrameLayout(this);
                inner.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 5));
                inner.setClipToOutline(true);
                ImageView iv = new ImageView(this);
                iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumbImages[i] = iv;
                inner.addView(iv, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                if (ref.isVideo) {
                    iv.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                    TextView miniPlay = Ui.label(this, "▶", 10f, Color.WHITE, true);
                    miniPlay.setGravity(Gravity.CENTER);
                    inner.addView(miniPlay, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                }
                thumbWrap.addView(inner, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Ui.clickable(thumbWrap, v -> {
                    ensureSlideWindow.accept(idx);
                    ensureThumbWindow.accept(idx);
                    pager.snapToPage(idx, true);
                });
                thumbRow.addView(thumbWrap, Ui.margins(this, Ui.dp(this, 56), Ui.dp(this, 42), 0, 0, 6, 0));
                thumbCards.add(thumbWrap);
            }
            for (int i = 0; i < Math.min(media.size(), 8); i++) {
                loadOneThumb.accept(i);
            }
            thumbScroll.addView(thumbRow, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
            thumbScroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
                int first = Math.max(0, sx / Math.max(1, thumbSlotPx));
                ensureThumbWindow.accept(first + 2);
            });
            wrap.addView(thumbScroll, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

            LinearLayout dots = Ui.row(this);
            dots.setGravity(Gravity.CENTER);
            dots.setPadding(0, Ui.dp(this, 6), 0, 0);
            List<View> dotViews = new ArrayList<>();
            for (int i = 0; i < media.size(); i++) {
                View d = new View(this);
                d.setBackground(Ui.rounded(i == 0 ? ZhihuReviewCardView.zhihuBlue(this) : Ui.border(this), 0, this, 999));
                dots.addView(d, Ui.margins(this, Ui.dp(this, i == 0 ? 14 : 6), Ui.dp(this, 6), 3, 0, 3, 0));
                dotViews.add(d);
            }
            wrap.addView(dots, Ui.lp(Ui.MATCH, Ui.WRAP));

            final int[] lastIdx = {0};
            java.util.function.IntConsumer syncSlideUi = idx -> {
                ensureSlideWindow.accept(idx);
                ensureThumbWindow.accept(idx);
                if (idx == lastIdx[0]) return;
                lastIdx[0] = idx;
                counter.setText((idx + 1) + " / " + media.size());
                String cap = media.get(idx).caption;
                if (!cap.isEmpty()) {
                    captionView.setText(cap);
                    captionView.setVisibility(View.VISIBLE);
                } else {
                    captionView.setVisibility(View.GONE);
                }
                for (int i = 0; i < dotViews.size(); i++) {
                    View d = dotViews.get(i);
                    boolean active = i == idx;
                    d.setBackground(Ui.rounded(active ? ZhihuReviewCardView.zhihuBlue(this) : Ui.border(this), 0, this, 999));
                    LinearLayout.LayoutParams lp = (LinearLayout.LayoutParams) d.getLayoutParams();
                    int w = Ui.dp(this, active ? 14 : 6);
                    if (lp.width != w) {
                        lp.width = w;
                        d.setLayoutParams(lp);
                    }
                    if (i < thumbCards.size()) {
                        thumbCards.get(i).setBackground(Ui.rounded(Color.TRANSPARENT,
                                active ? ZhihuReviewCardView.zhihuBlue(this) : Color.TRANSPARENT, this, 7));
                    }
                }
            };
            pager.enablePageSnapping(slideW, media.size(), syncSlideUi);
            pager.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
                int idx = Math.max(0, Math.min(media.size() - 1, Math.round(sx / (float) slideW)));
                syncSlideUi.accept(idx);
            });
        }
        return wrap;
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
                card.addView(buildCommentMediaStrip(memberMedia, mTitle),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
            }

            if (!mUid.isEmpty()) {
                Runnable openMember = () -> startActivity(intentForUnit(
                        this, targetProjectId, targetProjectName, mUid, mTitle, mType));
                Ui.clickable(card, v -> openMember.run());
                ActionSheet.bindLongPress(card, () -> NodeMenu.showForProject(
                        this, targetProjectId, targetProjectName, m, true, openMember, null, this::reload));
            }
            box.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < members.length() - 1 ? 8 : 0));
        }
        return box;
    }

    private static final class AttachmentInfo {
        final long id;
        final String absUrl;
        final String cleanFileName;
        final String displayTitle;
        final String downloadCaption;
        final String mediaRef;
        final String resolvedKind;
        final String ext;
        final String posterUrl;
        final boolean isImage;
        final boolean isVideo;
        final long createdAtMs;
        final int order;

        AttachmentInfo(long id, String absUrl, String cleanFileName,
                       String displayTitle, String downloadCaption, String mediaRef,
                       String resolvedKind, String ext, String posterUrl,
                       boolean isImage, boolean isVideo, long createdAtMs, int order) {
            this.id = id;
            this.absUrl = absUrl;
            this.cleanFileName = cleanFileName;
            this.displayTitle = displayTitle;
            this.downloadCaption = downloadCaption;
            this.mediaRef = mediaRef;
            this.resolvedKind = resolvedKind;
            this.ext = ext;
            this.posterUrl = posterUrl;
            this.isImage = isImage;
            this.isVideo = isVideo;
            this.createdAtMs = createdAtMs;
            this.order = order;
        }

        String subtitle(Context c) {
            String typeLabel = !ext.isEmpty()
                    ? ext
                    : Labels.of(c, resolvedKind.isEmpty() ? "file" : resolvedKind);
            StringBuilder sb = new StringBuilder();
            if (!mediaRef.isEmpty()) sb.append(mediaRef);
            if (!typeLabel.isEmpty()) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(typeLabel);
            }
            if (!cleanFileName.isEmpty() && !cleanFileName.equals(displayTitle)) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(cleanFileName);
            }
            String ago = Fmt.ago(c, createdAtMs);
            if (!ago.isEmpty()) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(ago);
            }
            return sb.toString();
        }
    }

    private List<AttachmentInfo> collectAttachmentItems() {
        JSONArray raw = loadedUnit != null ? loadedUnit.optJSONArray("media") : null;
        if (raw == null && loadedReviewGroup != null) {
            JSONArray combined = new JSONArray();
            java.util.Set<String> seenIds = new java.util.LinkedHashSet<>();
            JSONArray members = loadedReviewGroup.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                for (String key : new String[]{"media", "attachments"}) {
                    JSONArray mm = m.optJSONArray(key);
                    for (int j = 0; mm != null && j < mm.length(); j++) {
                        JSONObject item = mm.optJSONObject(j);
                        if (item == null) continue;
                        long id = item.optLong("id", 0L);
                        String dedup = id > 0 ? ("id:" + id) : item.optString("raw_url", item.optString("url", ""));
                        if (dedup.isEmpty() || seenIds.add(dedup)) {
                            combined.put(item);
                        }
                    }
                }
            }
            if (combined.length() > 0) raw = combined;
        }
        if ((raw == null || raw.length() == 0) && !loadedAutoGroupMembers.isEmpty()) {
            JSONArray combined = new JSONArray();
            java.util.Set<String> seenIds = new java.util.LinkedHashSet<>();
            for (JSONObject m : loadedAutoGroupMembers) {
                if (m == null) continue;
                for (String key : new String[]{"media", "attachments"}) {
                    JSONArray mm = m.optJSONArray(key);
                    for (int j = 0; mm != null && j < mm.length(); j++) {
                        JSONObject item = mm.optJSONObject(j);
                        if (item == null) continue;
                        long id = item.optLong("id", 0L);
                        String dedup = id > 0 ? ("id:" + id) : item.optString("raw_url", item.optString("url", ""));
                        if (dedup.isEmpty() || seenIds.add(dedup)) {
                            combined.put(item);
                        }
                    }
                }
            }
            if (combined.length() > 0) raw = combined;
        }
        if ((raw == null || raw.length() == 0) && loadedReview != null) {
            raw = loadedReview.optJSONArray("media");
            if (raw == null || raw.length() == 0) {
                raw = loadedReview.optJSONArray("attachments");
            }
        }
        if ((raw == null || raw.length() == 0) && loadedUnit == null && initialRawItem != null) {
            raw = initialRawItem.optJSONArray("media");
            if (raw == null || raw.length() == 0) {
                raw = initialRawItem.optJSONArray("attachments");
            }
        }
        List<AttachmentInfo> out = new ArrayList<>();
        if (raw == null || raw.length() == 0) return out;
        for (int i = 0; i < raw.length(); i++) {
            JSONObject item = raw.optJSONObject(i);
            AttachmentInfo info = parseAttachmentItem(item, i);
            if (info != null) out.add(info);
        }
        if (commentSortMode == SimpleCommentModel.SortMode.LATEST && out.size() > 1) {
            out.sort((a, b) -> {
                if (a.createdAtMs != b.createdAtMs && (a.createdAtMs > 0L || b.createdAtMs > 0L)) {
                    return Long.compare(b.createdAtMs, a.createdAtMs);
                }
                if (a.id != b.id && (a.id > 0L || b.id > 0L)) {
                    return Long.compare(b.id, a.id);
                }
                return Integer.compare(b.order, a.order);
            });
        }
        return out;
    }

    private AttachmentInfo parseAttachmentItem(JSONObject item, int order) {
        if (item == null) return null;
        long id = item.optLong("id", 0L);
        String rawField = safe(item.optString("raw_url", ""));
        String urlField = safe(item.optString("url", ""));
        if (urlField.isEmpty()) urlField = safe(item.optString("src", ""));
        if (urlField.isEmpty()) urlField = safe(item.optString("href", ""));
        String candidateUrl = !rawField.isEmpty() ? rawField
                : (!urlField.isEmpty() ? urlField : (id > 0 ? "/api/media/" + id + "/raw" : ""));
        if (candidateUrl.isEmpty()) return null;
        String absUrl = Links.absolute(this, candidateUrl);
        if (absUrl.isEmpty()) return null;

        String kind = safe(item.optString("kind", ""));
        String previewKind = safe(item.optString("preview_kind", ""));
        String mime = safe(item.optString("mime", ""));
        if (mime.isEmpty()) mime = safe(item.optString("mime_type", ""));
        if (mime.isEmpty()) mime = safe(item.optString("content_type", ""));
        String caption = safe(item.optString("caption", ""));
        if (caption.isEmpty()) caption = safe(item.optString("title", ""));
        String cleanFileName = extractCleanAttachmentFileName(item, urlField, rawField);
        String nameHint = !cleanFileName.isEmpty() ? cleanFileName : (!urlField.isEmpty() ? urlField : caption);

        String mimeLower = mime.toLowerCase(Locale.ROOT);
        boolean isImage = item.optBoolean("is_image", false)
                || "image".equalsIgnoreCase(kind)
                || mimeLower.startsWith("image/")
                || SimpleFeedModel.isImageMedia(kind, previewKind, mime, nameHint);
        boolean isVideo = !isImage && (MediaActivity.isVideo(kind, absUrl)
                || MediaActivity.isVideo(kind, nameHint)
                || mimeLower.startsWith("video/")
                || SimpleFeedModel.isVideoMedia(kind, previewKind, mime, caption));

        String mediaRef = id > 0 ? "media:" + id : MediaDownload.extractMediaRef(absUrl);
        if (mediaRef.isEmpty()) mediaRef = MediaDownload.extractMediaRef(rawField);
        if (mediaRef.isEmpty()) mediaRef = MediaDownload.extractMediaRef(urlField);

        String resolvedKind = isImage ? "image" : (isVideo ? "video" : (kind.isEmpty() ? "file" : kind));
        String displayTitle = !caption.isEmpty() ? caption
                : (!cleanFileName.isEmpty() ? cleanFileName
                : (!mediaRef.isEmpty() ? mediaRef : Labels.of(this, resolvedKind)));
        String downloadCaption = !cleanFileName.isEmpty() ? cleanFileName : displayTitle;
        String ext = extractAttachmentExtension(cleanFileName, caption, urlField, mime);
        String posterUrl = safe(item.optString("poster_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safe(item.optString("thumbnail_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safe(item.optString("thumb_url", ""));

        String createdRaw = safe(item.optString("created_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("uploaded_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("updated_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("at", ""));
        long createdAtMs = SimpleFeedModel.parseTimestampMs(createdRaw);

        return new AttachmentInfo(id, absUrl, cleanFileName, displayTitle, downloadCaption,
                mediaRef, resolvedKind, ext, posterUrl, isImage, isVideo, createdAtMs, order);
    }

    private static String extractCleanAttachmentFileName(JSONObject item, String urlField, String rawField) {
        String direct = safe(item.optString("filename", ""));
        if (direct.isEmpty()) direct = safe(item.optString("name", ""));
        if (!direct.isEmpty()) return MediaDownload.stripUuidPrefix(direct);
        String tail = decodedUrlTail(urlField);
        if (tail.isEmpty()) tail = decodedUrlTail(rawField);
        return tail.isEmpty() ? "" : MediaDownload.stripUuidPrefix(tail);
    }

    private static String decodedUrlTail(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        String clean = url.trim();
        int q = clean.indexOf('?');
        if (q >= 0) clean = clean.substring(0, q);
        int h = clean.indexOf('#');
        if (h >= 0) clean = clean.substring(0, h);
        int slash = clean.lastIndexOf('/');
        String tail = slash >= 0 && slash + 1 < clean.length() ? clean.substring(slash + 1) : clean;
        if (tail.isEmpty() || "raw".equalsIgnoreCase(tail) || "download".equalsIgnoreCase(tail)) return "";
        try {
            tail = URLDecoder.decode(tail, "UTF-8");
        } catch (Exception ignored) {}
        return tail.trim();
    }

    private static String extractAttachmentExtension(String fileName, String caption, String urlField, String mime) {
        String[] candidates = {fileName, caption, decodedUrlTail(urlField)};
        for (String c : candidates) {
            if (c == null || c.isEmpty()) continue;
            int dot = c.lastIndexOf('.');
            if (dot > 0 && dot < c.length() - 1) {
                String ext = c.substring(dot + 1).trim();
                if (ext.length() >= 1 && ext.length() <= 6 && ext.matches("[A-Za-z0-9]+")) {
                    return ext.toUpperCase(Locale.ROOT);
                }
            }
        }
        String cleanMime = MediaDownload.cleanMime(mime);
        switch (cleanMime) {
            case "application/vnd.android.package-archive": return "APK";
            case "application/pdf": return "PDF";
            case "application/zip": return "ZIP";
            case "application/json": return "JSON";
            case "text/markdown": return "MD";
            case "text/plain": return "TXT";
            case "text/csv": return "CSV";
            case "image/svg+xml": return "SVG";
            default: return "";
        }
    }

    private AttachmentInfo findAttachmentById(long mediaId) {
        if (mediaId <= 0) return null;
        for (AttachmentInfo info : collectAttachmentItems()) {
            if (info.id == mediaId || ("media:" + mediaId).equals(info.mediaRef)) {
                return info;
            }
        }
        return null;
    }

    private void paintAttachmentsSection() {
        if (attachmentsHostContainer == null) return;
        attachmentsHostContainer.removeAllViews();
        List<AttachmentInfo> attachments = collectAttachmentItems();
        if (attachments.isEmpty()) return;
        attachmentsHostContainer.addView(buildAttachmentsSection(attachments), Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View buildAttachmentsSection(List<AttachmentInfo> attachments) {
        LinearLayout section = Ui.column(this);

        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.label(this, getString(R.string.simple_detail_attachments),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView countBadge = Ui.oneLine(Ui.mediumLabel(this, String.valueOf(attachments.size()),
                11.5f, ZhihuReviewCardView.zhihuBlue(this)));
        countBadge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(this), 0, this, 999));
        countBadge.setPadding(Ui.dp(this, 7), Ui.dp(this, 1.5f), Ui.dp(this, 7), Ui.dp(this, 1.5f));
        header.addView(countBadge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        header.addView(new View(this), Ui.lp(0, 1, 1f));
        if (attachments.size() > 1) {
            header.addView(buildCommentSortToggle(), Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        section.addView(header, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        appendAttachmentRows(section, attachments);
        return section;
    }

    private void appendAttachmentRows(LinearLayout section, List<AttachmentInfo> attachments) {
        String projScope = effectiveProjectId();
        for (int i = 0; i < attachments.size(); i++) {
            final AttachmentInfo info = attachments.get(i);
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), Ui.border(this), this, 10));
            row.setPadding(Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));

            // Left 48x36dp rounded thumbnail / video poster / extension pill badge
            FrameLayout thumbBox = new FrameLayout(this);
            thumbBox.setClipToOutline(true);
            if (info.isImage && !"SVG".equals(info.ext)) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Images.loadForProject(this, api, session, projScope, info.absUrl, 240, thumb);
            } else if (info.isVideo) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                String poster = !info.posterUrl.isEmpty() ? info.posterUrl : Images.videoThumbUrl(info.absUrl);
                if (!poster.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, poster), 240, thumb);
                }
                FrameLayout playCircle = new FrameLayout(this);
                GradientDrawable circle = new GradientDrawable();
                circle.setShape(GradientDrawable.OVAL);
                circle.setColor(0xA60F172A);
                playCircle.setBackground(circle);
                ImageView playIcon = new ImageView(this);
                playIcon.setImageResource(R.drawable.ic_web_play);
                playIcon.setColorFilter(Color.WHITE);
                playIcon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
                int pPad = Ui.dp(this, 4);
                playIcon.setPadding(pPad, pPad, pPad, pPad);
                playCircle.addView(playIcon, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                thumbBox.addView(playCircle, new FrameLayout.LayoutParams(
                        Ui.dp(this, 20), Ui.dp(this, 20), Gravity.CENTER));
            } else if (!info.ext.isEmpty()) {
                int badgeFg;
                int badgeBg;
                if ("APK".equals(info.ext)) {
                    badgeFg = Ui.ok(this);
                    badgeBg = Ui.okSoft(this);
                } else if ("PDF".equals(info.ext)) {
                    badgeFg = Ui.warn(this);
                    badgeBg = Ui.warnSoft(this);
                } else {
                    badgeFg = ZhihuReviewCardView.zhihuBlue(this);
                    badgeBg = ZhihuReviewCardView.zhihuBlueSoft(this);
                }
                thumbBox.setBackground(Ui.rounded(badgeBg, 0, this, 6));
                String badgeText = info.ext.length() > 4 ? info.ext.substring(0, 4) : info.ext;
                TextView extBadge = Ui.oneLine(Ui.label(this, badgeText, 10.5f, badgeFg, true));
                extBadge.setGravity(Gravity.CENTER);
                extBadge.setLetterSpacing(0.03f);
                thumbBox.addView(extBadge, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            } else {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                ImageView fileIcon = new ImageView(this);
                fileIcon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
                fileIcon.setImageResource(R.drawable.ic_web_overview);
                fileIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
                int fPad = Ui.dp(this, 8);
                fileIcon.setPadding(fPad, fPad, fPad, fPad);
                fileIcon.setContentDescription(info.displayTitle);
                thumbBox.addView(fileIcon, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            }
            row.addView(thumbBox, Ui.margins(this, Ui.dp(this, 48), Ui.dp(this, 36), 0, 0, 10, 0));

            // Middle column: filename/caption + muted subtitle
            LinearLayout textCol = Ui.column(this);
            TextView titleTv = Ui.oneLine(Ui.mediumLabel(this, info.displayTitle, 13.5f,
                    ZhihuReviewCardView.zhihuTitle(this)));
            titleTv.setEllipsize(TextUtils.TruncateAt.END);
            textCol.addView(titleTv, Ui.lp(Ui.MATCH, Ui.WRAP));

            String subText = info.subtitle(this);
            if (!subText.isEmpty()) {
                TextView subTv = Ui.oneLine(Ui.label(this, subText, 11.5f,
                        ZhihuReviewCardView.zhihuMuted(this), false));
                subTv.setEllipsize(TextUtils.TruncateAt.END);
                textCol.addView(subTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1));

            Runnable openRunnable = () -> {
                if (info.isImage || info.isVideo) {
                    startActivity(MediaActivity.intent(
                            this, info.absUrl, info.displayTitle,
                            info.isImage ? "image" : "video", projScope));
                } else {
                    MediaDownload.openWith(this, info.absUrl, info.downloadCaption, info.resolvedKind, projScope);
                }
            };

            Ui.clickable(row, v -> openRunnable.run());
            MediaMenu.attach(this, row, info.absUrl, info.downloadCaption, info.resolvedKind,
                    info.mediaRef, true, openRunnable, null, projScope);

            // Right actions: Download + More
            ImageView downloadBtn = attachmentActionIcon(
                    R.drawable.ic_web_download,
                    ZhihuReviewCardView.zhihuBlue(this),
                    getString(R.string.media_action_download),
                    v -> MediaDownload.download(
                            this, info.absUrl, info.downloadCaption, info.resolvedKind, projScope));
            row.addView(downloadBtn, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 36)));

            ImageView moreBtn = attachmentActionIcon(
                    R.drawable.ic_web_more,
                    ZhihuReviewCardView.zhihuMuted(this),
                    getString(R.string.media_action_more),
                    v -> MediaMenu.show(this, new MediaMenu.Item(
                            info.absUrl, info.downloadCaption, info.resolvedKind, info.mediaRef,
                            true, openRunnable, null, projScope)));
            row.addView(moreBtn, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 36)));

            section.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < attachments.size() - 1 ? 7 : 0));
        }
    }

    private ImageView attachmentActionIcon(int iconRes, int tint, String desc, View.OnClickListener click) {
        ImageView view = new ImageView(this);
        view.setImageResource(iconRes);
        view.setColorFilter(tint);
        view.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int pad = Ui.dp(this, 9);
        view.setPadding(pad, pad, pad, pad);
        view.setContentDescription(desc);
        view.setTooltipText(desc);
        Ui.clickable(view, click);
        return view;
    }

    private void paintZhihuComments() {
        if (commentsHostContainer != null) {
            paintZhihuCommentsInto(commentsHostContainer, true);
        }
        if (drawerOpen && drawerTab == DRAWER_TAB_COMMENTS) {
            paintDrawerContents();
        }
    }

    private void paintZhihuCommentsInto(LinearLayout container, boolean showHeader) {
        if (container == null) return;
        container.removeAllViews();
        container.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        if (showHeader) {
            container.setPadding(Ui.dp(this, 18), Ui.dp(this, 16), Ui.dp(this, 18), Ui.dp(this, 18));
        } else {
            container.setPadding(Ui.dp(this, 16), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 20));
        }

        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(latestComments, commentSortMode);

        if (showHeader) {
            LinearLayout head = Ui.row(this);
            head.setGravity(Gravity.CENTER_VERTICAL);
            head.addView(Ui.label(this, getString(R.string.simple_comments_title) + "  " + grouped.totalCount,
                    15.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1));
            if (grouped.totalCount > 1) {
                head.addView(buildCommentSortToggle(), Ui.lp(Ui.WRAP, Ui.WRAP));
            }
            container.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        }

        if (grouped.isEmpty()) {
            container.addView(Ui.label(this, getString(R.string.ni_comment_empty),
                    13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
            return;
        }

        // Render all top-level threads directly (active first, then resolved) so tapping from a
        // new-comment notification never lands on a collapsed/empty view. Resolved threads fold
        // only their child replies by default.
        List<SimpleCommentModel.CommentThread> allThreads = new ArrayList<>(
                grouped.activeThreads.size() + grouped.resolvedThreads.size());
        allThreads.addAll(grouped.activeThreads);
        allThreads.addAll(grouped.resolvedThreads);
        for (int i = 0; i < allThreads.size(); i++) {
            SimpleCommentModel.CommentThread thread = allThreads.get(i);
            View tv = buildZhihuThread(thread);
            if (thread.isResolvedThread()) tv.setAlpha(0.86f);
            container.addView(tv);
            if (i < allThreads.size() - 1) {
                container.addView(Ui.divider(this),
                        Ui.margins(this, Ui.MATCH, Ui.hairline(this), 38, 10, 0, 10));
            }
        }
    }

    /** Zhihu classic {@code 默认 | 最新} global sort toggle pill shared across comments &amp; attachments. */
    private View buildCommentSortToggle() {
        LinearLayout box = Ui.row(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        box.setPadding(Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f));
        box.addView(commentSortOption(R.string.simple_comment_sort_default,
                commentSortMode == SimpleCommentModel.SortMode.DEFAULT,
                () -> applyGlobalSortMode(SimpleCommentModel.SortMode.DEFAULT)));
        box.addView(commentSortOption(R.string.simple_comment_sort_latest,
                commentSortMode == SimpleCommentModel.SortMode.LATEST,
                () -> applyGlobalSortMode(SimpleCommentModel.SortMode.LATEST)));
        return box;
    }

    private void applyGlobalSortMode(SimpleCommentModel.SortMode nextMode) {
        if (commentSortMode == nextMode) return;
        commentSortMode = nextMode;
        UiModeStore.setContentSortMode(this, nextMode);
        paintAttachmentsSection();
        paintZhihuComments();
        if (drawerOpen) {
            paintDrawerContents();
        }
    }

    private View commentSortOption(int labelRes, boolean active, Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.label(this, getString(labelRes), 11.5f,
                active ? ZhihuReviewCardView.zhihuTitle(this) : ZhihuReviewCardView.zhihuMuted(this),
                active));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(this, 10), Ui.dp(this, 3.5f), Ui.dp(this, 10), Ui.dp(this, 3.5f));
        btn.setBackground(active ? Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), 0, this, 999) : null);
        Ui.clickable(btn, v -> onTap.run());
        return btn;
    }

    private View buildZhihuThread(SimpleCommentModel.CommentThread thread) {
        LinearLayout container = Ui.column(this);
        SimpleCommentModel.CommentNode root = thread.root;
        container.addView(buildZhihuCommentRow(root, false, root.id));

        if (!thread.replies.isEmpty()) {
            boolean collapseByDefault = thread.shouldCollapseRepliesByDefault();
            boolean expanded = expandedReplyThreads.contains(root.id);
            List<SimpleCommentModel.CommentNode> shown = thread.visibleReplies(expanded);

            LinearLayout nestedBox = Ui.column(this);
            nestedBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), 0, this, 8));
            nestedBox.setPadding(Ui.dp(this, 11), Ui.dp(this, 8), Ui.dp(this, 11), Ui.dp(this, 8));

            for (int i = 0; i < shown.size(); i++) {
                nestedBox.addView(buildZhihuCommentRow(shown.get(i), true, root.id));
                if (i < shown.size() - 1) {
                    nestedBox.addView(Ui.divider(this),
                            Ui.margins(this, Ui.MATCH, Ui.hairline(this), 0, 6, 0, 6));
                }
            }

            int hidden = thread.hiddenReplyCount();
            if (collapseByDefault && hidden > 0) {
                String toggleText = expanded
                        ? getString(R.string.simple_comment_collapse_replies)
                        : getString(R.string.simple_comment_expand_resolved_replies, hidden);
                TextView toggleReplies = Ui.mediumLabel(this, toggleText,
                        12.5f, ZhihuReviewCardView.zhihuBlue(this));
                toggleReplies.setPadding(0, shown.isEmpty() ? Ui.dp(this, 2) : Ui.dp(this, 8),
                        Ui.dp(this, 8), Ui.dp(this, 2));
                Ui.clickable(toggleReplies, v -> {
                    if (expanded) expandedReplyThreads.remove(root.id);
                    else expandedReplyThreads.add(root.id);
                    paintZhihuComments();
                });
                nestedBox.addView(toggleReplies);
            }
            container.addView(nestedBox, Ui.margins(this, Ui.MATCH, Ui.WRAP, 36, 6, 0, 2));
        }
        return container;
    }

    private View buildZhihuCommentRow(SimpleCommentModel.CommentNode node, boolean isNested, long rootThreadId) {
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.TOP);

        String author = node.authorName.isEmpty()
                ? getString(node.isAgent ? R.string.ni_comment_agent : R.string.oe_unassigned)
                : node.authorName;
        boolean canMutateUnit = ((targetKind == SimpleFeedModel.TargetKind.UNIT && !unitUid.isEmpty())
                || (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()))
                && !session.isReadOnly() && node.id > 0;
        Runnable openReply = canMutateUnit
                ? () -> {
                    if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP) {
                        openCommentComposer(true, -1L, -1L, "", "");
                    } else {
                        showReplyDialog(node.id, rootThreadId, author, node.body);
                    }
                } : null;
        Runnable openActionSheet = () -> showCommentActionSheet(node, isNested, rootThreadId, author, canMutateUnit);

        if (!isNested) {
            row.addView(AvatarViews.create(this, author, node.rawAuthor, node.isAgent, 28),
                    Ui.margins(this, Ui.dp(this, 28), Ui.dp(this, 28), 0, 2, 10, 0));
        }

        LinearLayout col = Ui.column(this);
        // Header: author (or "AuthorA 回复 AuthorB") + AI badge + outcome badge + resolved badge
        LinearLayout meta = Ui.row(this);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        String headerLabel = (isNested && !node.replyToAuthor.isEmpty())
                ? getString(R.string.simple_comment_reply_inline, author, node.replyToAuthor)
                : author;
        TextView headerTv = Ui.oneLine(Ui.label(this, headerLabel, isNested ? 12.5f : 13.5f,
                node.isAgent ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuTitle(this),
                true));
        if (node.isAgent) {
            meta.addView(headerTv, Ui.lp(Ui.WRAP, Ui.WRAP));
            meta.addView(AvatarViews.aiBadge(this), Ui.margins(this, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
            meta.addView(new View(this), Ui.lp(0, 1, 1));
        } else {
            meta.addView(headerTv, Ui.lp(0, Ui.WRAP, 1));
        }

        if (!isNested && node.resolved) {
            meta.addView(Ui.chip(this, getString(R.string.simple_comment_resolved_badge),
                    ZhihuReviewCardView.zhihuMuted(this), ZhihuReviewCardView.zhihuPillBg(this)));
        }
        if ("accepted".equals(node.kind) || "sent_back".equals(node.kind) || "decided".equals(node.kind)) {
            int fg = "sent_back".equals(node.kind) ? Ui.warn(this)
                    : "accepted".equals(node.kind) ? Ui.ok(this) : ZhihuReviewCardView.zhihuBlue(this);
            int soft = "sent_back".equals(node.kind) ? Ui.warnSoft(this)
                    : "accepted".equals(node.kind) ? Ui.okSoft(this) : ZhihuReviewCardView.zhihuBlueSoft(this);
            meta.addView(Ui.chip(this, ReviewUi.outcome(this, node.kind), fg, soft));
        }
        col.addView(meta);

        // Comment body with long-comment folding (>500 chars or >10 lines)
        if (!node.body.isEmpty()) {
            boolean bodyExpanded = expandedLongComments.contains(node.id);
            if (node.isLong && !bodyExpanded) {
                TextView folded = Ui.label(this, MarkdownView.spannedPreview(this, node.body),
                        isNested ? 13.5f : 14.5f, ZhihuReviewCardView.zhihuBody(this), false);
                folded.setMaxLines(8);
                folded.setEllipsize(TextUtils.TruncateAt.END);
                folded.setLineSpacing(Ui.dp(this, 3), 1f);
                if (openReply != null) Ui.clickable(folded, v -> openReply.run());
                ActionSheet.bindLongPress(folded, openActionSheet);
                col.addView(folded, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));

                TextView expand = Ui.mediumLabel(this, getString(R.string.simple_comment_expand_body),
                        12.5f, ZhihuReviewCardView.zhihuBlue(this));
                expand.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2));
                Ui.clickable(expand, v -> {
                    expandedLongComments.add(node.id);
                    paintZhihuComments();
                });
                col.addView(expand, Ui.lp(Ui.WRAP, Ui.WRAP));
            } else {
                // If node has extracted media, render our crisp rounded media strip right below instead of oversized inline figures
                LinearLayout md = MarkdownView.render(this, node.body, this::handleSimpleLink,
                        node.hasMedia() ? null : this::loadSimpleMarkdownImage);
                prepareCommentMarkdownInteractions(md, openReply, openActionSheet);
                col.addView(md, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
                if (node.isLong) {
                    TextView collapse = Ui.mediumLabel(this, getString(R.string.simple_comment_collapse_body),
                            12.5f, ZhihuReviewCardView.zhihuBlue(this));
                    collapse.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2));
                    Ui.clickable(collapse, v -> {
                        expandedLongComments.remove(node.id);
                        paintZhihuComments();
                    });
                    col.addView(collapse, Ui.lp(Ui.WRAP, Ui.WRAP));
                }
            }
        }

        // Inline comment media previews (tap opens full-screen MediaActivity)
        if (node.hasMedia()) {
            col.addView(buildCommentMediaStrip(node.media, author),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        }

        // Bottom action strip: timestamp · 回复 · 解决/重开
        LinearLayout actions = Ui.row(this);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        String ago = Fmt.ago(this, node.createdAt);
        if (!ago.isEmpty()) {
            actions.addView(Ui.label(this, ago, 11.5f, ZhihuReviewCardView.zhihuMuted(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 14, 0));
        }
        if (canMutateUnit) {
            TextView replyBtn = Ui.mediumLabel(this, getString(R.string.simple_comment_reply),
                    12f, ZhihuReviewCardView.zhihuMuted(this));
            replyBtn.setPadding(Ui.dp(this, 2), Ui.dp(this, 3), Ui.dp(this, 12), Ui.dp(this, 3));
            Ui.clickable(replyBtn, v -> openReply.run());
            actions.addView(replyBtn);

            if (!isNested && !node.isAgent) {
                TextView resolveBtn = Ui.mediumLabel(this,
                        getString(node.resolved ? R.string.simple_comment_reopen : R.string.simple_comment_resolve),
                        12f, node.resolved ? ZhihuReviewCardView.zhihuMuted(this) : Ui.ok(this));
                resolveBtn.setPadding(Ui.dp(this, 2), Ui.dp(this, 3), Ui.dp(this, 10), Ui.dp(this, 3));
                Ui.clickable(resolveBtn, v -> toggleResolveComment(node.id, !node.resolved));
                actions.addView(resolveBtn);
            }
        }
        col.addView(actions, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));

        row.addView(col, Ui.lp(0, Ui.WRAP, 1));
        if (openReply != null) Ui.clickable(row, v -> openReply.run());
        ActionSheet.bindLongPress(row, openActionSheet);
        return row;
    }

    /** Ensures comment Markdown views forward taps to reply & long-presses to the Zhihu ActionSheet. */
    private void prepareCommentMarkdownInteractions(View view, Runnable onTap, Runnable onLongPress) {
        if (view instanceof TextView) {
            TextView tv = (TextView) view;
            tv.setTextIsSelectable(false);
            CharSequence cs = tv.getText();
            boolean hasClickableLinks = cs instanceof Spanned
                    && ((Spanned) cs).getSpans(0, cs.length(), ClickableSpan.class).length > 0;
            if (!hasClickableLinks) {
                tv.setMovementMethod(null);
                if (onTap != null) Ui.clickable(tv, v -> onTap.run());
            } else {
                tv.setMovementMethod(android.text.method.LinkMovementMethod.getInstance());
                tv.setLinksClickable(true);
            }
            ActionSheet.bindLongPress(tv, onLongPress);
        } else if (view instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) view;
            for (int i = 0; i < vg.getChildCount(); i++) {
                prepareCommentMarkdownInteractions(vg.getChildAt(i), onTap, onLongPress);
            }
        }
    }

    /** Compact rounded thumbnail strip for comment images/videos; tap opens {@link MediaActivity}. */
    private View buildCommentMediaStrip(List<SimpleFeedModel.MediaRef> media, String fallbackCaption) {
        HorizontalScrollView scroller = new HorizontalScrollView(this);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        String projScope = effectiveProjectId();
        boolean single = media.size() == 1;
        int w = Ui.dp(this, single ? 104 : 76);
        int h = Ui.dp(this, single ? 74 : 58);

        for (int i = 0; i < media.size(); i++) {
            final int idx = i;
            SimpleFeedModel.MediaRef ref = media.get(i);
            FrameLayout tile = new FrameLayout(this);
            tile.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
            tile.setClipToOutline(true);

            ImageView iv = new ImageView(this);
            iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
            iv.setContentDescription(ref.caption.isEmpty() ? fallbackCaption : ref.caption);
            tile.addView(iv, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

            if (ref.isVideo) {
                if (!ref.posterUrl.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, ref.posterUrl), 320, iv);
                } else {
                    iv.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                }
                TextView play = Ui.label(this, "▶", 12f, Color.WHITE, true);
                play.setGravity(Gravity.CENTER);
                GradientDrawable circle = new GradientDrawable();
                circle.setShape(GradientDrawable.OVAL);
                circle.setColor(0xA60F172A);
                play.setBackground(circle);
                tile.addView(play, new FrameLayout.LayoutParams(
                        Ui.dp(this, 26), Ui.dp(this, 26), Gravity.CENTER));
            } else if (!ref.url.isEmpty()) {
                Images.loadForProject(this, api, session, projScope,
                        Links.absolute(this, ref.url), 320, iv);
            }

            Ui.clickable(tile, v -> ZhihuReviewCardView.openMediaPreview(
                    this, media, idx, fallbackCaption, projScope));
            row.addView(tile, Ui.margins(this, w, h, 0, 0, 6, 0));
        }
        scroller.addView(row);
        return scroller;
    }

    /** Long-press Zhihu native ActionSheet on comments: Reply / Copy / Resolve or Reopen. */
    private void showCommentActionSheet(
            SimpleCommentModel.CommentNode node,
            boolean isNested,
            long rootThreadId,
            String author,
            boolean canMutateUnit) {
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(author);
        String preview = SimpleFeedModel.foldExcerpt(node.body, 80);
        if (!preview.isEmpty()) sheet.subtitle(preview);

        if (canMutateUnit) {
            sheet.add(ActionSheet.Item.of(
                    "reply",
                    getString(R.string.simple_comment_reply_to, author),
                    R.drawable.ic_web_reply,
                    1,
                    () -> showReplyDialog(node.id, rootThreadId, author, node.body)));
        }
        if (!node.body.isEmpty()) {
            sheet.add(ActionSheet.Item.of(
                    "copy",
                    getString(R.string.simple_comment_copy),
                    R.drawable.ic_web_copy,
                    1,
                    () -> {
                        if (ActionSheet.copyToClipboard(this, "comment", node.body)) {
                            toast(getString(R.string.simple_comment_copied));
                        }
                    }));
        }
        if (canMutateUnit && !isNested && !node.isAgent) {
            sheet.add(ActionSheet.Item.of(
                    "resolve",
                    getString(node.resolved
                            ? R.string.simple_comment_mark_reopen
                            : R.string.simple_comment_mark_resolved),
                    node.resolved ? R.drawable.ic_web_undo : R.drawable.ic_web_decision,
                    2,
                    () -> toggleResolveComment(node.id, !node.resolved)));
        }
        sheet.show();
    }

    private void showReplyDialog(long replyToId, long rootThreadId, String targetAuthor, String targetBody) {
        openCommentComposer(false, replyToId, rootThreadId, targetAuthor, targetBody);
    }

    /**
     * Zhihu-style bottom-docked reply & comment composer floating right above the soft keyboard
     * with user avatar, expandable multiline box, {@code @} mention trigger, multi-image local
     * gallery picker + live removable thumbnail strip, and capsule {@code 发布} submit button.
     */
    private void openCommentComposer(
            boolean isReviewGroup,
            long replyToId,
            long rootThreadId,
            String targetAuthor,
            String targetBody) {
        if (session == null || session.isReadOnly()) return;
        if (isReviewGroup && reviewGroupId.isEmpty()) return;
        if (!isReviewGroup && unitUid.isEmpty()) return;

        if (activeComposerDialog != null) {
            try { activeComposerDialog.dismiss(); } catch (Exception ignored) {}
            activeComposerDialog = null;
        }
        pendingComposerImages.clear();
        composerSending = false;

        final AppCompatDialog dialog = new AppCompatDialog(this);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);
        dialog.setCanceledOnTouchOutside(true);
        activeComposerDialog = dialog;

        LinearLayout sheet = Ui.column(this);
        GradientDrawable fill = new GradientDrawable();
        fill.setColor(ZhihuReviewCardView.zhihuSurface(this));
        float r = Ui.dp(this, 16);
        fill.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        fill.setStroke(Ui.hairline(this), Ui.border(this));
        sheet.setBackground(fill);
        sheet.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));

        // Optional 1-line muted quoted parent pill when replying to a comment
        String cleanAuthor = safe(targetAuthor);
        if (replyToId > 0 && !cleanAuthor.isEmpty()) {
            String quoted = SimpleFeedModel.foldExcerpt(targetBody, 72);
            String quoteLabel = quoted.isEmpty()
                    ? getString(R.string.simple_comment_reply_to, cleanAuthor)
                    : getString(R.string.simple_composer_reply_quote, cleanAuthor, quoted);
            TextView quotePill = Ui.oneLine(Ui.label(this, quoteLabel, 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
            quotePill.setEllipsize(TextUtils.TruncateAt.END);
            quotePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), 0, this, 8));
            quotePill.setPadding(Ui.dp(this, 10), Ui.dp(this, 5), Ui.dp(this, 10), Ui.dp(this, 5));
            sheet.addView(quotePill, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }

        // Inline @ mention member suggestion host (appears directly above inputCard when typing @)
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        sheet.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Main rounded input card (24dp avatar + multiline EditText + top-right expand toggle)
        int inputBoxBg = Ui.isDark(this)
                ? Ui.color(this, R.color.ark_input)
                : ZhihuReviewCardView.zhihuPillBg(this);
        LinearLayout inputCard = Ui.row(this);
        inputCard.setGravity(Gravity.TOP);
        inputCard.setBackground(Ui.rounded(inputBoxBg, 0, this, 12));
        inputCard.setPadding(Ui.dp(this, 10), Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 10));

        String meDisplay = MainActivity.displayUser(session);
        View avatar = ZhihuReviewCardView.monogramAvatar(this, meDisplay, 24);
        inputCard.addView(avatar, Ui.margins(this, Ui.dp(this, 24), Ui.dp(this, 24), 0, 2, 8, 0));

        final EditText input = new EditText(this);
        input.setBackground(null);
        input.setTextSize(15f);
        input.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
        input.setHintTextColor(ZhihuReviewCardView.zhihuMuted(this));
        input.setGravity(Gravity.TOP | Gravity.START);
        input.setInputType(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        input.setMinLines(3);
        input.setMaxLines(3);
        input.setMinHeight(Ui.dp(this, 68));
        input.setPadding(0, Ui.dp(this, 1), Ui.dp(this, 4), Ui.dp(this, 2));
        input.setLineSpacing(0f, 1.25f);
        String hintText = (replyToId > 0 && !cleanAuthor.isEmpty())
                ? getString(R.string.simple_composer_reply_hint, meDisplay, cleanAuthor)
                : getString(R.string.simple_action_comment_hint);
        input.setHint(hintText);
        inputCard.addView(input, Ui.lp(0, Ui.WRAP, 1f));

        final boolean[] expanded = {false};
        final ImageView expandBtn = new ImageView(this);
        expandBtn.setImageResource(R.drawable.ic_zhihu_expand);
        expandBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        expandBtn.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int expPad = Ui.dp(this, 5);
        expandBtn.setPadding(expPad, expPad, expPad, expPad);
        expandBtn.setContentDescription(getString(R.string.simple_composer_expand_desc));
        Ui.clickable(expandBtn, v -> {
            expanded[0] = !expanded[0];
            if (expanded[0]) {
                input.setMinLines(7);
                input.setMaxLines(7);
                input.setMinHeight(Ui.dp(this, 160));
                expandBtn.setColorFilter(ZhihuReviewCardView.zhihuBlue(this));
            } else {
                input.setMinLines(3);
                input.setMaxLines(3);
                input.setMinHeight(Ui.dp(this, 68));
                expandBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
            }
            input.requestLayout();
        });
        inputCard.addView(expandBtn, Ui.lp(Ui.dp(this, 28), Ui.dp(this, 28)));
        sheet.addView(inputCard, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Attached image preview strip (visible when >= 1 local image is attached)
        composerImageStripScroll = new HorizontalScrollView(this);
        composerImageStripScroll.setHorizontalScrollBarEnabled(false);
        composerImageStripScroll.setVisibility(View.GONE);
        composerImageStripRow = Ui.row(this);
        composerImageStripScroll.addView(composerImageStripRow,
                new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
        sheet.addView(composerImageStripScroll, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        // Bottom toolbar row: [@] [Image] ... [发布]
        LinearLayout toolbar = Ui.row(this);
        toolbar.setGravity(Gravity.CENTER_VERTICAL);

        final MentionPicker mentionPicker =
                MentionPicker.attach(this, input, effectiveProjectId(), mentionHost);

        TextView mentionBtn = Ui.mediumLabel(this, "@", 20f, ZhihuReviewCardView.zhihuMuted(this));
        mentionBtn.setGravity(Gravity.CENTER);
        mentionBtn.setContentDescription(getString(R.string.simple_composer_mention_desc));
        Ui.clickable(mentionBtn, v -> {
            if (composerSending) return;
            MentionPicker.insertTriggerAtCursor(input);
            if (mentionPicker != null) mentionPicker.refreshNow();
        });
        toolbar.addView(mentionBtn, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 36)));

        composerImageBtn = new ImageView(this);
        composerImageBtn.setImageResource(R.drawable.ic_zhihu_image);
        composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        composerImageBtn.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int imgPad = Ui.dp(this, 7);
        composerImageBtn.setPadding(imgPad, imgPad, imgPad, imgPad);
        composerImageBtn.setContentDescription(getString(R.string.simple_composer_image_desc));
        Ui.clickable(composerImageBtn, v -> {
            if (composerSending) return;
            if (pendingComposerImages.size() >= MAX_COMPOSER_IMAGES) {
                toast(getString(R.string.simple_composer_max_images, MAX_COMPOSER_IMAGES));
                return;
            }
            Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("image/*")
                    .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
            startActivityForResult(pick, REQ_PICK_COMMENT_IMAGES);
        });
        toolbar.addView(composerImageBtn, Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 8, 0, 0, 0));

        toolbar.addView(new View(this), Ui.lp(0, 1, 1f));

        final TextView publishBtn = Ui.oneLine(Ui.label(this,
                getString(R.string.simple_comment_publish), 14f, Color.WHITE, true));
        publishBtn.setGravity(Gravity.CENTER);
        publishBtn.setMinWidth(Ui.dp(this, 68));
        publishBtn.setPadding(Ui.dp(this, 18), 0, Ui.dp(this, 18), 0);
        toolbar.addView(publishBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 34)));
        sheet.addView(toolbar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        composerStateUpdater = () -> {
            boolean hasText = !input.getText().toString().trim().isEmpty();
            boolean hasImages = !pendingComposerImages.isEmpty();
            boolean canSend = !composerSending && (hasText || hasImages);
            publishBtn.setEnabled(canSend);
            int blue = Ui.primaryBtn(this);
            if (composerSending) {
                publishBtn.setText(R.string.simple_comment_sending);
                publishBtn.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(blue, 145), 0, this, 999));
                publishBtn.setTextColor(Color.WHITE);
            } else {
                publishBtn.setText(R.string.simple_comment_publish);
                if (canSend) {
                    publishBtn.setBackground(Ui.rounded(blue, 0, this, 999));
                    publishBtn.setTextColor(Color.WHITE);
                } else {
                    publishBtn.setBackground(Ui.rounded(
                            ColorUtils.setAlphaComponent(blue, Ui.isDark(this) ? 84 : 96), 0, this, 999));
                    publishBtn.setTextColor(ColorUtils.setAlphaComponent(Color.WHITE, 185));
                }
            }
        };
        composerStateUpdater.run();

        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable s) {
                if (composerStateUpdater != null) composerStateUpdater.run();
            }
        });

        publishBtn.setOnClickListener(v -> {
            if (composerSending) return;
            final String text = input.getText().toString().trim();
            final List<Uri> pickedUris = new ArrayList<>(pendingComposerImages);
            if (text.isEmpty() && pickedUris.isEmpty()) return;

            composerSending = true;
            input.setEnabled(false);
            if (composerStateUpdater != null) composerStateUpdater.run();

            final String targetUnit = isReviewGroup ? null : (unitUid.isEmpty() ? null : unitUid);
            Async.run(this, () -> {
                StringBuilder bodyBuilder = new StringBuilder(text);
                for (Uri uri : pickedUris) {
                    String mdImage = uploadCommentImage(targetUnit, uri);
                    if (!mdImage.isEmpty()) {
                        if (bodyBuilder.length() > 0) bodyBuilder.append('\n');
                        bodyBuilder.append(mdImage);
                    }
                }
                String finalBody = bodyBuilder.toString().trim();
                if (finalBody.isEmpty()) {
                    throw new IOException(getString(R.string.needs_reason_required));
                }
                if (isReviewGroup) {
                    return api.forProject(effectiveProjectId()).post(
                            "/api/reviews/" + ArkClient.enc(reviewGroupId) + "/comments",
                            new JSONObject().put("body", finalBody));
                }
                JSONObject payload = replyToId > 0
                        ? SimpleCommentModel.buildReplyPayload(replyToId, finalBody)
                        : new JSONObject().put("body", finalBody).put("kind", "comment");
                if (payload == null) {
                    throw new IOException(getString(R.string.needs_reason_required));
                }
                return api.post("/api/units/" + ArkClient.enc(unitUid) + "/comments", payload);
            }, ok -> {
                composerSending = false;
                pendingComposerImages.clear();
                if (activeComposerDialog == dialog) {
                    dialog.dismiss();
                }
                if (!isReviewGroup && replyToId > 0) {
                    long expandId = rootThreadId > 0 ? rootThreadId : replyToId;
                    if (expandId > 0) expandedReplyThreads.add(expandId);
                }
                ArkClient.clearReadCache();
                SimpleFeedCache.markStale();
                BadgeStore.get().invalidate();
                mutationVersion++;
                if (replyToId > 0) {
                    toast(getString(R.string.home_reply_sent));
                } else {
                    toast(getString(R.string.needs_commented, isReviewGroup ? reviewGroupId : unitUid));
                }
                reload();
            }, err -> {
                composerSending = false;
                input.setEnabled(true);
                if (composerStateUpdater != null) composerStateUpdater.run();
                toastError(err);
            });
        });

        dialog.setContentView(sheet);
        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setGravity(Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            int maxW = Ui.dp(this, 560);
            int screenW = getResources().getDisplayMetrics().widthPixels;
            win.setLayout(screenW > maxW ? maxW : ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT);
            win.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
                    | WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_VISIBLE);
        }
        dialog.setOnShowListener(d -> {
            input.requestFocus();
            input.post(() -> {
                InputMethodManager imm = (InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE);
                if (imm != null) imm.showSoftInput(input, InputMethodManager.SHOW_IMPLICIT);
            });
        });
        dialog.setOnDismissListener(d -> {
            if (activeComposerDialog == dialog) {
                activeComposerDialog = null;
                composerImageStripScroll = null;
                composerImageStripRow = null;
                composerImageBtn = null;
                composerStateUpdater = null;
                pendingComposerImages.clear();
                composerSending = false;
            }
        });
        dialog.show();
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode != REQ_PICK_COMMENT_IMAGES || resultCode != RESULT_OK || data == null) return;
        if (activeComposerDialog == null || !activeComposerDialog.isShowing()) return;

        List<Uri> incoming = new ArrayList<>();
        ClipData clip = data.getClipData();
        if (clip != null && clip.getItemCount() > 0) {
            for (int i = 0; i < clip.getItemCount(); i++) {
                Uri u = clip.getItemAt(i).getUri();
                if (u != null) incoming.add(u);
            }
        } else if (data.getData() != null) {
            incoming.add(data.getData());
        }
        boolean hitCap = false;
        for (Uri uri : incoming) {
            if (pendingComposerImages.contains(uri)) continue;
            if (pendingComposerImages.size() >= MAX_COMPOSER_IMAGES) {
                hitCap = true;
                break;
            }
            pendingComposerImages.add(uri);
        }
        if (hitCap) {
            toast(getString(R.string.simple_composer_max_images, MAX_COMPOSER_IMAGES));
        }
        refreshComposerImageStrip();
    }

    private void refreshComposerImageStrip() {
        if (composerImageStripRow == null || composerImageStripScroll == null) return;
        composerImageStripRow.removeAllViews();
        if (pendingComposerImages.isEmpty()) {
            composerImageStripScroll.setVisibility(View.GONE);
            if (composerImageBtn != null) {
                composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
            }
            if (composerStateUpdater != null) composerStateUpdater.run();
            return;
        }
        composerImageStripScroll.setVisibility(View.VISIBLE);
        if (composerImageBtn != null) {
            composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuBlue(this));
        }
        int tilePx = Ui.dp(this, 64);
        for (int i = 0; i < pendingComposerImages.size(); i++) {
            final Uri uri = pendingComposerImages.get(i);
            FrameLayout tile = new FrameLayout(this);
            tile.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), Ui.border(this), this, 8));
            tile.setClipToOutline(true);

            final ImageView thumb = new ImageView(this);
            thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
            tile.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            Async.run(this, () -> decodeComposerThumbnail(uri, tilePx * 2), bmp -> {
                if (bmp != null) thumb.setImageBitmap(bmp);
            }, err -> {});

            TextView removeBtn = Ui.label(this, "×", 12f, Color.WHITE, true);
            removeBtn.setGravity(Gravity.CENTER);
            GradientDrawable badgeBg = new GradientDrawable();
            badgeBg.setShape(GradientDrawable.OVAL);
            badgeBg.setColor(0xB80F172A);
            removeBtn.setBackground(badgeBg);
            removeBtn.setContentDescription(getString(R.string.simple_composer_remove_image));
            Ui.clickable(removeBtn, v -> {
                if (composerSending) return;
                pendingComposerImages.remove(uri);
                refreshComposerImageStrip();
            });
            FrameLayout.LayoutParams rLp = new FrameLayout.LayoutParams(
                    Ui.dp(this, 20), Ui.dp(this, 20), Gravity.TOP | Gravity.END);
            rLp.setMargins(0, Ui.dp(this, 3), Ui.dp(this, 3), 0);
            tile.addView(removeBtn, rLp);

            composerImageStripRow.addView(tile, Ui.margins(this, tilePx, tilePx, 0, 0, 8, 0));
        }
        if (composerStateUpdater != null) composerStateUpdater.run();
    }

    private Bitmap decodeComposerThumbnail(Uri uri, int targetPx) {
        try {
            BitmapFactory.Options bounds = new BitmapFactory.Options();
            bounds.inJustDecodeBounds = true;
            try (InputStream in = getContentResolver().openInputStream(uri)) {
                if (in == null) return null;
                BitmapFactory.decodeStream(in, null, bounds);
            }
            int longest = Math.max(bounds.outWidth, bounds.outHeight);
            if (longest <= 0) return null;
            BitmapFactory.Options opts = new BitmapFactory.Options();
            opts.inSampleSize = 1;
            while (longest / (opts.inSampleSize * 2) >= Math.max(64, targetPx)) {
                opts.inSampleSize *= 2;
            }
            try (InputStream in = getContentResolver().openInputStream(uri)) {
                return in == null ? null : BitmapFactory.decodeStream(in, null, opts);
            }
        } catch (Exception ignored) {
            return null;
        }
    }

    private String uploadCommentImage(String targetUnit, Uri uri) throws Exception {
        String rawMime = getContentResolver().getType(uri);
        String mime = (rawMime == null || rawMime.trim().isEmpty())
                ? "image/jpeg" : rawMime.trim().toLowerCase(Locale.ROOT);
        String fileName = UnitImageUpload.fileName(this, uri, mime);
        long fileSize = queryUriSize(uri);
        boolean compressible = mime.matches("image/(png|jpe?g|webp)");

        JSONObject res = (fileSize > MAX_RAW_IMAGE_BYTES && compressible)
                ? uploadCompressedJpeg(targetUnit, uri, fileName)
                : UnitImageUpload.upload(this, targetUnit, uri, mime, fileName);
        int mediaId = res.optInt("id",
                res.optJSONObject("media") != null ? res.optJSONObject("media").optInt("id", 0) : 0);
        if (mediaId <= 0) {
            throw new IOException(getString(R.string.session_attach_invalid));
        }
        String alt = ProjectMessageImages.alt(fileName);
        return targetUnit != null
                ? "![" + alt + "](/api/media/" + mediaId + "/raw)"
                : "![" + alt + "](/api/media/project/" + mediaId + "/raw)";
    }

    private long queryUriSize(Uri uri) {
        try (Cursor c = getContentResolver().query(uri, new String[]{OpenableColumns.SIZE}, null, null, null)) {
            if (c != null && c.moveToFirst() && !c.isNull(0)) return c.getLong(0);
        } catch (Exception ignored) {}
        return 0L;
    }

    private JSONObject uploadCompressedJpeg(String targetUnit, Uri uri, String name) throws Exception {
        BitmapFactory.Options bounds = new BitmapFactory.Options();
        bounds.inJustDecodeBounds = true;
        try (InputStream in = getContentResolver().openInputStream(uri)) {
            if (in == null) throw new IOException(getString(R.string.share_image_unreadable));
            BitmapFactory.decodeStream(in, null, bounds);
        }
        int longest = Math.max(bounds.outWidth, bounds.outHeight);
        if (longest <= 0) throw new IOException(getString(R.string.share_image_unreadable));
        BitmapFactory.Options decode = new BitmapFactory.Options();
        decode.inSampleSize = 1;
        while (longest / decode.inSampleSize > 4800) decode.inSampleSize *= 2;
        Bitmap source;
        try (InputStream in = getContentResolver().openInputStream(uri)) {
            source = in == null ? null : BitmapFactory.decodeStream(in, null, decode);
        }
        if (source == null) throw new IOException(getString(R.string.share_image_unreadable));
        float scale = Math.min(1f, 2400f / Math.max(source.getWidth(), source.getHeight()));
        Bitmap outBmp = Bitmap.createBitmap(
                Math.max(1, Math.round(source.getWidth() * scale)),
                Math.max(1, Math.round(source.getHeight() * scale)),
                Bitmap.Config.ARGB_8888);
        try {
            Canvas canvas = new Canvas(outBmp);
            canvas.drawColor(Color.WHITE);
            canvas.drawBitmap(source, null, new Rect(0, 0, outBmp.getWidth(), outBmp.getHeight()),
                    new Paint(Paint.FILTER_BITMAP_FLAG));
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            if (!outBmp.compress(Bitmap.CompressFormat.JPEG, 82, out)) {
                throw new IOException(getString(R.string.share_image_unreadable));
            }
            if (out.size() > 12 * 1024 * 1024) {
                throw new IOException(getString(R.string.share_image_too_large));
            }
            JSONObject payload = new JSONObject()
                    .put("filename", name.replaceFirst("\\.[^.]+$", "") + ".jpg")
                    .put("mime", "image/jpeg")
                    .put("caption", name)
                    .put("data", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
            if (targetUnit != null) payload.put("unit", targetUnit);
            return api.post(targetUnit == null ? "/api/media/project/upload" : "/api/media/upload", payload);
        } finally {
            outBmp.recycle();
            source.recycle();
        }
    }

    private void toggleResolveComment(long commentId, boolean resolved) {
        // Optimistic instant local UI update, synced asynchronously to server
        mutateLocalCommentResolved(commentId, resolved);
        paintZhihuComments();
        mutationVersion++;
        final boolean isGroup = targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty();
        Async.run(this,
                () -> api.forProject(effectiveProjectId()).post(
                        isGroup
                                ? ("/api/reviews/" + ArkClient.enc(reviewGroupId) + "/comments/" + commentId + "/resolve")
                                : ("/api/units/" + ArkClient.enc(unitUid) + "/comments/" + commentId + "/resolve"),
                        new JSONObject().put("resolved", resolved)),
                ok -> {
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                },
                err -> {
                    mutateLocalCommentResolved(commentId, !resolved);
                    paintZhihuComments();
                    toastError(err);
                });
    }

    private void mutateLocalCommentResolved(long commentId, boolean resolved) {
        JSONArray arr = loadedUnit != null ? loadedUnit.optJSONArray("comments")
                : (initialRawItem != null ? initialRawItem.optJSONArray("comments") : null);
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject c = arr.optJSONObject(i);
            if (c != null && c.optLong("id", -1L) == commentId) {
                try {
                    c.put("resolved", resolved);
                } catch (org.json.JSONException ignored) {}
                break;
            }
        }
    }

    private void scrollToCommentsSection() {
        if (commentsSectionAnchor == null || scroll == null) {
            int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
            scroll.smoothScrollTo(0, maxScroll);
            return;
        }
        scroll.post(() -> {
            int y = 0;
            for (View v = commentsSectionAnchor; v != null && v != content; v = (View) v.getParent()) {
                y += v.getTop();
            }
            scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(this, 8)));
        });
    }

    // ----------------------------------------- Signature Zhihu Sticky Bottom Bar

    private void renderStickyBarForUnit(JSONObject unit, int commentCount) {
        stickyBar.removeAllViews();
        if (unitUid.isEmpty() || session.isReadOnly()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        JSONObject effectiveUnit = unit != null ? unit : initialRawItem;
        String status = unit != null ? unit.optString("status", "") : resolveInitialStatus();
        String type = unit != null ? unit.optString("type", "") : resolveInitialUnitType();
        String reviewKind = unit != null ? unit.optString("review_kind", "") : resolveInitialReviewKind();
        String bodyForOptions = unit != null ? unit.optString("body", "") : initialBody;
        boolean openDecision = ("decision".equals(type) || SimpleFeedModel.KIND_DECISION.equals(initialKind))
                && !"done".equals(status);
        boolean inReview = !openDecision && "review".equals(status);
        boolean approval = "approval".equalsIgnoreCase(reviewKind)
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind);

        if (inReview) {
            // Iconic asymmetric Zhihu Blue capsule pair:
            //   approval   -> approve -> active, send back -> open
            //   acceptance -> accept  -> done,   send back -> active
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(approval ? R.string.simple_action_approve : R.string.simple_action_accept),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showUnitActionDialog(
                            approval ? R.string.simple_action_approve : R.string.simple_action_accept,
                            R.string.needs_accept_note, true, "accepted",
                            approval ? "active" : "done", null)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.simple_action_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> showUnitActionDialog(
                            R.string.simple_action_send_back,
                            R.string.needs_send_back_reason, false, "sent_back",
                            approval ? "open" : "active", null)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        } else if (openDecision) {
            List<String> options = InlineReview.options(bodyForOptions);
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(R.string.simple_action_decide),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showUnitActionDialog(
                            R.string.simple_action_decide,
                            R.string.needs_decide_answer, false, "decided", "done", options)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        } else if (SimpleFeedModel.KIND_QUESTION.equals(initialKind) || "question".equals(type)) {
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_reply,
                    getString(R.string.simple_action_reply),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> openCommentComposer(false, -1L, -1L, "", "")),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        int attachCount = collectAttachmentItems().size();
        boolean compactWrite = inReview && attachCount > 0;
        addStickyWriteControl(compactWrite, () -> openCommentComposer(false, -1L, -1L, "", ""));

        if (attachCount > 0) {
            View attachBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_attach,
                    String.valueOf(attachCount),
                    ZhihuReviewCardView.zhihuMuted(this), 14f, 20,
                    () -> openDrawer(DRAWER_TAB_ATTACHMENTS));
            attachBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(attachBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }

        if (!unitUid.isEmpty()) {
            View starBtn = ZhihuReviewCardView.markerStarButton(
                    this, effectiveProjectId(), unitUid, effectiveUnit, 20, 13.5f);
            starBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(starBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }

        View countBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_comment,
                getString(R.string.simple_action_comment, commentCount),
                ZhihuReviewCardView.zhihuMuted(this), 14f, 21,
                () -> openDrawer(DRAWER_TAB_COMMENTS));
        countBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        stickyBar.addView(countBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
    }

    private void renderStickyBarForReviewGroup(int commentCount) {
        stickyBar.removeAllViews();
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
        if (!rgClosed) {
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(isApproval ? R.string.simple_action_approve : R.string.simple_action_accept),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showReviewGroupDialog(true, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.simple_action_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> showReviewGroupDialog(false, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        int attachCount = collectAttachmentItems().size();
        boolean compactWrite = !rgClosed && attachCount > 0;
        addStickyWriteControl(compactWrite, this::showReviewGroupCommentDialog);

        if (attachCount > 0) {
            View attachBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_attach,
                    String.valueOf(attachCount),
                    ZhihuReviewCardView.zhihuMuted(this), 14f, 20,
                    () -> openDrawer(DRAWER_TAB_ATTACHMENTS));
            attachBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(attachBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }

        if (!unitUid.isEmpty()) {
            View starBtn = ZhihuReviewCardView.markerStarButton(
                    this, effectiveProjectId(), unitUid,
                    loadedUnit != null ? loadedUnit : initialRawItem, 20, 13.5f);
            starBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(starBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }

        View countBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_comment,
                getString(R.string.simple_action_comment, commentCount),
                ZhihuReviewCardView.zhihuMuted(this), 14f, 21,
                () -> openDrawer(DRAWER_TAB_COMMENTS));
        countBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        stickyBar.addView(countBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
    }

    private void renderStickyBarForAutoGroup(List<JSONObject> pending, boolean isApproval) {
        stickyBar.removeAllViews();
        if (session.isReadOnly()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        boolean hasPending = pending != null && !pending.isEmpty();
        if (hasPending) {
            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_upvote,
                    getString(isApproval ? R.string.simple_action_approve_all : R.string.review_accept_all),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showAutoGroupBatchDialog(true, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    R.drawable.ic_zhihu_downvote,
                    getString(R.string.simple_action_send_back),
                    ZhihuReviewCardView.zhihuMuted(this),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    false,
                    () -> showAutoGroupBatchDialog(false, isApproval)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 40), 0, 0, 8, 0));
        }

        int attachCount = collectAttachmentItems().size();
        boolean compactWrite = hasPending && attachCount > 0;
        addStickyWriteControl(compactWrite, this::showAutoGroupBatchCommentDialog);

        if (attachCount > 0) {
            View attachBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_attach,
                    String.valueOf(attachCount),
                    ZhihuReviewCardView.zhihuMuted(this), 14f, 20,
                    () -> openDrawer(DRAWER_TAB_ATTACHMENTS));
            attachBtn.setPadding(Ui.dp(this, 7), Ui.dp(this, 6), Ui.dp(this, 5), Ui.dp(this, 6));
            stickyBar.addView(attachBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
        }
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
            Ui.clickable(editBtn, v -> onTap.run());
            stickyBar.addView(editBtn, Ui.margins(this, Ui.dp(this, 40), Ui.dp(this, 40), 0, 0, 4, 0));
            return;
        }
        TextView writePill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_pill),
                13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
        writePill.setGravity(Gravity.CENTER_VERTICAL);
        writePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        writePill.setPadding(Ui.dp(this, 12), 0, Ui.dp(this, 12), 0);
        Ui.clickable(writePill, v -> onTap.run());
        stickyBar.addView(writePill, Ui.lp(0, Ui.dp(this, 40), 1f));
    }

    // ----------------------------- Zhihu Fig 3/4 Draggable Bottom-Sheet Drawer (Comments + Attachments)

    private void installBottomSheetDrawer() {
        drawerScrim = new View(this);
        drawerScrim.setBackgroundColor(0x88000000);
        drawerScrim.setVisibility(View.GONE);
        drawerScrim.setAlpha(0f);
        drawerScrim.setOnClickListener(v -> closeDrawer());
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

        android.widget.ScrollView sheetScroll = new android.widget.ScrollView(this);
        sheetScroll.setFillViewport(true);
        drawerBody = Ui.column(this);
        sheetScroll.addView(drawerBody, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        drawerSheet.addView(sheetScroll, Ui.lp(Ui.MATCH, 0, 1f));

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
        List<AttachmentInfo> attachments = collectAttachmentItems();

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
        Ui.clickable(closeBtn, v -> closeDrawer());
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
        Ui.clickable(tv, v -> onTap.run());
        return tv;
    }

    @Override
    protected void onResume() {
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
        LinearLayout pill = Ui.row(this);
        pill.setGravity(Gravity.CENTER);
        pill.setBackground(Ui.rounded(bg, 0, this, 999));
        pill.setPadding(Ui.dp(this, 10), 0, Ui.dp(this, 11), 0);
        if (iconRes != 0) {
            ImageView iv = new ImageView(this);
            iv.setImageResource(iconRes);
            iv.setColorFilter(fg);
            pill.addView(iv, Ui.margins(this, Ui.dp(this, 17), Ui.dp(this, 17), 0, 0, 5, 0));
        }
        TextView tv = Ui.oneLine(Ui.label(this, label, 13.5f, fg, bold));
        pill.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(pill, v -> onClick.run());
        return pill;
    }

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
        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        EditText input = Ui.multiline(this, getString(hintRes));
        if (prefillText != null && !prefillText.isEmpty()) {
            input.setText(prefillText);
            input.setSelection(prefillText.length());
        }

        if (quickOptions != null && !quickOptions.isEmpty()) {
            for (String opt : quickOptions) {
                Button pick = Ui.segment(this, opt, false);
                pick.setSingleLine(false);
                pick.setMaxLines(2);
                pick.setEllipsize(TextUtils.TruncateAt.END);
                pick.setOnClickListener(v -> {
                    input.setText(opt);
                    input.setSelection(opt.length());
                });
                body.addView(pick, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            }
        }
        body.addView(input);
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(this, input, effectiveProjectId(), mentionHost);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(titleRes)
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button positive = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            positive.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                if (text.isEmpty() && !optional) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                positive.setEnabled(false);
                input.setEnabled(false);
                Async.run(this, () -> {
                    ArkClient scoped = api.forProject(effectiveProjectId());
                    String path = "/api/units/" + ArkClient.enc(unitUid);
                    if (!text.isEmpty()) {
                        scoped.post(path + "/comments", new JSONObject()
                                .put("body", text)
                                .put("kind", commentKind));
                    }
                    if (nextStatus != null) {
                        scoped.patch(path, new JSONObject().put("status", nextStatus));
                    }
                    return Boolean.TRUE;
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    if (nextStatus != null) {
                        SimpleFeedCache.removeFeedItem(session, effectiveProjectId(), unitUid, "");
                    } else {
                        SimpleFeedCache.markStale();
                    }
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    int toastRes = "accepted".equals(commentKind)
                            ? ("active".equals(nextStatus) ? R.string.simple_approved_toast : R.string.needs_accepted)
                            : "sent_back".equals(commentKind) ? R.string.needs_sent_back
                            : "decided".equals(commentKind) ? R.string.needs_decided
                            : R.string.needs_commented;
                    toast(getString(toastRes, unitUid));
                    reload();
                }, error -> {
                    positive.setEnabled(true);
                    input.setEnabled(true);
                    toastError(error);
                });
            });
        });
        dialog.show();
    }

    private void showReviewGroupDialog(boolean accept, boolean approval) {
        int titleRes = accept
                ? (approval ? R.string.simple_action_approve : R.string.simple_action_accept)
                : R.string.simple_action_send_back;
        int hintRes = accept ? R.string.needs_accept_note : R.string.needs_send_back_reason;

        List<JSONObject> pendingMembers = new ArrayList<>();
        JSONArray ms = loadedReviewGroup != null
                ? loadedReviewGroup.optJSONArray("members")
                : (initialRawItem != null ? initialRawItem.optJSONArray("members") : null);
        for (int i = 0; ms != null && i < ms.length(); i++) {
            JSONObject m = ms.optJSONObject(i);
            if (m != null && ReviewUi.str(m, "outcome").isEmpty()) pendingMembers.add(m);
        }

        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);

        final List<android.widget.CheckBox> boxes = new ArrayList<>();
        if (accept && pendingMembers.size() > 1) {
            TextView hint = Ui.label(this, getString(R.string.review_group_accept_hint),
                    12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
            body.addView(hint, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            for (JSONObject m : pendingMembers) {
                android.widget.CheckBox cb = new android.widget.CheckBox(this);
                String mUid = SimpleFeedModel.extractUnitUid(m);
                String mTitle = ReviewUi.str(m, "title");
                cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
                cb.setTextSize(13.5f);
                cb.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
                cb.setChecked(true);
                boxes.add(cb);
                body.addView(cb, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            }
        }

        EditText input = Ui.multiline(this, getString(hintRes));
        body.addView(input, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, boxes.isEmpty() ? 0 : 8, 0, 0));
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(this, input, effectiveProjectId(), mentionHost);

        android.widget.ScrollView scroller = new android.widget.ScrollView(this);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(titleRes)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                JSONObject memberDecisions = new JSONObject();
                boolean hasSendBack = !accept;
                if (!boxes.isEmpty()) {
                    for (int i = 0; i < pendingMembers.size() && i < boxes.size(); i++) {
                        if (!boxes.get(i).isChecked()) {
                            String mUid = SimpleFeedModel.extractUnitUid(pendingMembers.get(i));
                            if (!mUid.isEmpty()) {
                                try { memberDecisions.put(mUid, "send_back"); } catch (JSONException ignored) {}
                                hasSendBack = true;
                            }
                        }
                    }
                }
                if (hasSendBack && text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                Async.run(this, () -> {
                    ArkClient scoped = api.forProject(effectiveProjectId());
                    return scoped.post("/api/reviews/" + ArkClient.enc(reviewGroupId) + "/decide",
                            new JSONObject()
                                    .put("action", accept ? "accept" : "send_back")
                                    .put("note", text)
                                    .put("members", memberDecisions));
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    SimpleFeedCache.removeFeedItem(session, effectiveProjectId(), unitUid, reviewGroupId);
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    String title = loadedReviewGroup != null && !ReviewUi.str(loadedReviewGroup, "title").isEmpty()
                            ? ReviewUi.str(loadedReviewGroup, "title")
                            : (initialTitle.isEmpty() ? reviewGroupId : initialTitle);
                    boolean closed = ok != null && ok.optBoolean("closed", false);
                    toast(getString(closed ? R.string.review_group_closed : R.string.review_group_decided, title));
                    finish();
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    toastError(err);
                });
            });
        });
        dialog.show();
    }

    private void showReviewGroupCommentDialog() {
        openCommentComposer(true, -1L, -1L, "", "");
    }

    /**
     * Batch accept / approve / send-back checklist dialog for an AutoGroup (同批提交), mirroring
     * Desktop {@code needs-ui.js} delivery bulk review.
     */
    private void showAutoGroupBatchDialog(boolean accept, boolean approval) {
        final List<JSONObject> pending = pendingAutoGroupMembers();
        if (pending.isEmpty()) {
            toast(getString(R.string.simple_autogroup_all_resolved));
            return;
        }
        int titleRes = accept
                ? (approval ? R.string.simple_action_approve_all : R.string.review_accept_all)
                : R.string.simple_action_send_back;
        int hintTopRes = accept
                ? (approval ? R.string.simple_action_approve_all_hint : R.string.review_accept_all_hint)
                : R.string.review_send_back_hint;
        int inputHintRes = accept ? R.string.needs_bulk_note : R.string.needs_send_back_reason;

        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        TextView hint = Ui.label(this, getString(hintTopRes),
                12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        body.addView(hint, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        final List<android.widget.CheckBox> boxes = new ArrayList<>(pending.size());
        for (JSONObject m : pending) {
            android.widget.CheckBox cb = new android.widget.CheckBox(this);
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = ReviewUi.str(m, "title");
            cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
            cb.setTextSize(13.5f);
            cb.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
            cb.setMaxLines(2);
            cb.setChecked(true);
            boxes.add(cb);
            body.addView(cb, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }

        EditText input = Ui.multiline(this, getString(inputHintRes));
        body.addView(input, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(this, input, effectiveProjectId(), mentionHost);

        android.widget.ScrollView scroller = new android.widget.ScrollView(this);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(titleRes)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                List<JSONObject> checked = new ArrayList<>();
                for (int i = 0; i < pending.size() && i < boxes.size(); i++) {
                    if (boxes.get(i).isChecked()) checked.add(pending.get(i));
                }
                if (checked.isEmpty()) {
                    toast(getString(R.string.needs_none_selected));
                    return;
                }
                String text = input.getText().toString().trim();
                if (!accept && text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                for (android.widget.CheckBox cb : boxes) cb.setEnabled(false);
                final boolean allResolved = checked.size() >= pending.size();
                Async.run(this, () -> {
                    ArkClient scoped = api.forProject(effectiveProjectId());
                    List<String> handledUids = new ArrayList<>(checked.size());
                    for (JSONObject m : checked) {
                        String mUid = SimpleFeedModel.extractUnitUid(m);
                        if (mUid.isEmpty()) continue;
                        boolean mApproval = "approval".equalsIgnoreCase(ReviewUi.str(m, "review_kind")) || approval;
                        String nextStatus = accept
                                ? (mApproval ? "active" : "done")
                                : (mApproval ? "open" : "active");
                        String path = "/api/units/" + ArkClient.enc(mUid);
                        if (!text.isEmpty()) {
                            scoped.post(path + "/comments", new JSONObject()
                                    .put("body", text)
                                    .put("kind", accept ? "accepted" : "sent_back"));
                        }
                        scoped.patch(path, new JSONObject().put("status", nextStatus));
                        handledUids.add(mUid);
                    }
                    return handledUids;
                }, handledUids -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    seenMutationVersion = mutationVersion;
                    int toastRes = accept
                            ? (approval ? R.string.simple_autogroup_approved_n : R.string.needs_accepted_n)
                            : R.string.needs_sent_back_n;
                    toast(getString(toastRes, handledUids.size()));
                    if (allResolved) {
                        List<String> toRemove = new ArrayList<>(autoGroupMemberUids);
                        toRemove.addAll(handledUids);
                        if (!unitUid.isEmpty()) toRemove.add(unitUid);
                        SimpleFeedCache.removeFeedItems(session, effectiveProjectId(), toRemove);
                        finish();
                    } else {
                        SimpleFeedCache.markStale();
                        reload();
                    }
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    for (android.widget.CheckBox cb : boxes) cb.setEnabled(true);
                    toastError(err);
                });
            });
        });
        dialog.show();
    }

    /** Posts the same comment to all checked members of an AutoGroup batch. */
    private void showAutoGroupBatchCommentDialog() {
        final List<JSONObject> members = !loadedAutoGroupMembers.isEmpty()
                ? loadedAutoGroupMembers : initialAutoGroupMembersFallback();
        if (members.isEmpty()) return;

        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        TextView hint = Ui.label(this, getString(R.string.simple_autogroup_batch_comment_hint),
                12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        body.addView(hint, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        final List<android.widget.CheckBox> boxes = new ArrayList<>(members.size());
        for (JSONObject m : members) {
            android.widget.CheckBox cb = new android.widget.CheckBox(this);
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = ReviewUi.str(m, "title");
            cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
            cb.setTextSize(13.5f);
            cb.setTextColor(ZhihuReviewCardView.zhihuTitle(this));
            cb.setMaxLines(2);
            cb.setChecked(true);
            boxes.add(cb);
            body.addView(cb, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }

        EditText input = Ui.multiline(this, getString(R.string.needs_comment_label));
        body.addView(input, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(this, input, effectiveProjectId(), mentionHost);

        android.widget.ScrollView scroller = new android.widget.ScrollView(this);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(R.string.simple_autogroup_batch_comment)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.needs_add_comment, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                List<String> targetUids = new ArrayList<>();
                for (int i = 0; i < members.size() && i < boxes.size(); i++) {
                    if (boxes.get(i).isChecked()) {
                        String mUid = SimpleFeedModel.extractUnitUid(members.get(i));
                        if (!mUid.isEmpty()) targetUids.add(mUid);
                    }
                }
                if (targetUids.isEmpty()) {
                    toast(getString(R.string.needs_none_selected));
                    return;
                }
                String text = input.getText().toString().trim();
                if (text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                for (android.widget.CheckBox cb : boxes) cb.setEnabled(false);
                Async.run(this, () -> {
                    ArkClient scoped = api.forProject(effectiveProjectId());
                    for (String mUid : targetUids) {
                        scoped.post("/api/units/" + ArkClient.enc(mUid) + "/comments", new JSONObject()
                                .put("body", text)
                                .put("kind", "comment"));
                    }
                    return targetUids.size();
                }, count -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    SimpleFeedCache.markStale();
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    seenMutationVersion = mutationVersion;
                    toast(getString(R.string.simple_autogroup_commented_n, count));
                    reload();
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    for (android.widget.CheckBox cb : boxes) cb.setEnabled(true);
                    toastError(err);
                });
            });
        });
        dialog.show();
    }

    // --------------------------------------------------- Safe Simple Mode Links

    private void loadSimpleMarkdownImage(String href, String caption, ImageView target) {
        if (href == null || href.trim().isEmpty()) return;
        String value = href.trim();
        String url;
        if (value.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            ReviewNote.Anchor anchor = ReviewNote.parse(value);
            if (anchor == null) return;
            url = Links.absolute(this, "/api/media/" + anchor.media + "/raw");
        } else if (value.startsWith("/") || value.startsWith("http://") || value.startsWith("https://")) {
            url = Links.absolute(this, value);
        } else {
            return;
        }
        String projScope = effectiveProjectId();
        boolean isVid = SimpleFeedModel.isVideoUrl("", url) || SimpleFeedModel.isVideoUrl("", caption);
        if (!isVid) {
            Images.loadForProject(this, api, session, projScope, url, 1024, target);
        }
        String kind = isVid ? "video" : "image";
        String ref = value.matches("media:[0-9]{1,18}") ? value : MediaDownload.extractMediaRef(url);
        View host = target.getParent() instanceof View ? (View) target.getParent() : target;
        Runnable openPreview = () -> startActivity(MediaActivity.intent(this, url, caption, kind, projScope));
        Ui.clickable(host, v -> openPreview.run());
        MediaMenu.attach(this, host, url, caption, kind, ref, true, openPreview, null, projScope);
    }

    /**
     * Handles inline Markdown links strictly within Simple Mode so tapping links never bounces out
     * into Full Mode {@link NodeActivity}, {@link ResearchActivity}, or {@link WorkspaceMenu}.
     */
    private void handleSimpleLink(String href) {
        if (href == null || href.trim().isEmpty()) return;
        String value = href.trim();
        String projScope = effectiveProjectId();
        if (value.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            ReviewNote.Anchor media = ReviewNote.parse(value);
            if (media == null) return;
            AttachmentInfo matched = findAttachmentById(media.media);
            if (matched != null) {
                if (media.start < 0 && !matched.isImage && !matched.isVideo) {
                    MediaDownload.openWith(this, matched.absUrl, matched.downloadCaption,
                            matched.resolvedKind, projScope);
                    return;
                }
                Intent in = MediaActivity.intent(this, matched.absUrl, matched.displayTitle,
                        (media.start >= 0 || matched.isVideo) ? "video" : "image", projScope);
                if (media.start >= 0) {
                    in.putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000));
                    in.putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000));
                }
                startActivity(in);
                return;
            }
            String path = "/api/media/" + media.media + "/raw";
            if (media.start >= 0) {
                Intent in = MediaActivity.intent(this, api.url(path), value, "video", projScope);
                in.putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000));
                in.putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000));
                startActivity(in);
            } else {
                startActivity(AttachmentActivity.intent(this, path, "media-" + media.media, projScope));
            }
            return;
        }
        if (value.startsWith("/api/") && value.contains("/media/")) {
            String absUrl = Links.absolute(this, value);
            String ref = MediaDownload.extractMediaRef(value);
            if (ref.startsWith("media:")) {
                try {
                    AttachmentInfo matched = findAttachmentById(Long.parseLong(ref.substring(6)));
                    if (matched != null && !matched.isImage && !matched.isVideo) {
                        MediaDownload.openWith(this, matched.absUrl, matched.downloadCaption,
                                matched.resolvedKind, projScope);
                        return;
                    }
                } catch (NumberFormatException ignored) {}
            }
            String kind = SimpleFeedModel.isVideoUrl("", absUrl) ? "video" : "image";
            startActivity(MediaActivity.intent(this, absUrl, initialTitle, kind, projScope));
            return;
        }
        if (SimpleFeedModel.isImageMedia("", "", "", value) || SimpleFeedModel.isVideoMedia("", "", "", value)) {
            String absUrl = Links.absolute(this, value);
            String kind = SimpleFeedModel.isVideoMedia("", "", "", absUrl) ? "video" : "image";
            startActivity(MediaActivity.intent(this, absUrl, initialTitle, kind, projScope));
            return;
        }
        Matcher sessionMatch = SESSION_LINK_REF.matcher(value);
        if (sessionMatch.matches()) {
            String sid = sessionMatch.group(1);
            String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
            SimpleFeedPage.openAuthorDialog(this, effectiveProjectId(), projDisplay, sid, "", sid);
            return;
        }
        String lowerVal = value.toLowerCase(java.util.Locale.ROOT);
        if (lowerVal.startsWith("file:") || lowerVal.startsWith("task:")) {
            ExternalLinks.filePath(this, value);
            return;
        }
        String stripped = value.startsWith("unit:") ? value.substring(5) : value;
        int hash = stripped.indexOf('#');
        String baseRef = hash > 0 ? stripped.substring(0, hash) : stripped;
        Matcher unit = UNIT_REF.matcher(baseRef);
        if (unit.matches()) {
            String crossProject = unit.group(1) == null ? "" : unit.group(1).trim();
            String linkedUid = unit.group(2);
            String destProjId = crossProject.isEmpty() ? targetProjectId : crossProject;
            String destProjName = crossProject.isEmpty() ? targetProjectName : crossProject;
            boolean sameProject = crossProject.isEmpty() || crossProject.equals(effectiveProjectId());
            if (isReviewGroupRef(linkedUid)) {
                if (!sameProject || !linkedUid.equalsIgnoreCase(reviewGroupId)) {
                    startActivity(intentForReviewGroup(this, destProjId, destProjName,
                            linkedUid, linkedUid, ""));
                }
                return;
            }
            if (sameProject && linkedUid.equalsIgnoreCase(unitUid)) {
                if (hash > 0) scrollToAnchor(stripped.substring(hash + 1));
                return;
            }
            startActivity(intentForUnit(this, destProjId, destProjName, linkedUid, linkedUid, ""));
            return;
        }
        if (value.startsWith("#") && !value.startsWith("#/")) {
            scrollToAnchor(value.substring(1));
            return;
        }
        if (value.toLowerCase(java.util.Locale.ROOT).startsWith("mailto:")) {
            ExternalLinks.mail(this, value);
            return;
        }
        if (!value.startsWith("http://") && !value.startsWith("https://")
                && !value.startsWith("/") && !value.startsWith("#") && !value.startsWith("?")) {
            String bareWeb = com.masteryip.arkstudio.model.Markdown.standaloneWebUrl(value);
            if (!bareWeb.isEmpty()) value = bareWeb;
        }
        if (value.startsWith("http://") || value.startsWith("https://")) {
            ExternalLinks.browser(this, value);
        }
    }

    private void scrollToAnchor(String id) {
        if (id == null || id.trim().isEmpty()) return;
        String cleanId = id.trim();
        View target = content.findViewWithTag(MarkdownView.ANCHOR_TAG + cleanId);
        if (target == null) {
            String slugged = ReviewNote.slug(cleanId);
            if (!slugged.isEmpty()) {
                target = content.findViewWithTag(MarkdownView.ANCHOR_TAG + slugged);
            }
        }
        if (target == null) {
            target = findAnchorViewIgnoreCase(content, cleanId);
        }
        if (target != null) {
            final View found = target;
            scroll.post(() -> {
                int y = 0;
                for (View v = found; v != null && v != content; v = (View) v.getParent()) y += v.getTop();
                scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(this, 20)));
            });
            return;
        }
        // Fallback: if the article body is rendered in RichDocumentView (KaTeX/Mermaid WebView), query DOM anchor offset
        RichDocumentView richDoc = findRichDocumentView(content);
        if (richDoc != null) {
            richDoc.findAnchorOffsetPx(cleanId, offsetPx -> {
                if (offsetPx >= 0 && !isFinishing() && !isDestroyed()) {
                    scroll.post(() -> {
                        int base = 0;
                        for (View v = richDoc; v != null && v != content; v = (View) v.getParent()) base += v.getTop();
                        scroll.smoothScrollTo(0, Math.max(0, base + offsetPx - Ui.dp(this, 20)));
                    });
                } else {
                    openReviewGroupMemberForAnchor(cleanId);
                }
            });
            return;
        }
        openReviewGroupMemberForAnchor(cleanId);
    }

    /** In a Review Group, a bare {@code #slug} anchor in the group's review note can point to a member unit's heading. */
    private void openReviewGroupMemberForAnchor(String slug) {
        if (loadedReviewGroup == null || slug == null || slug.isEmpty()) return;
        JSONArray anchors = loadedReviewGroup.optJSONArray("anchors");
        if (anchors == null) return;
        for (int i = 0; i < anchors.length(); i++) {
            JSONObject a = anchors.optJSONObject(i);
            if (a == null) continue;
            String aSlug = ReviewUi.str(a, "slug");
            String aUnit = ReviewUi.str(a, "unit");
            if (!aUnit.isEmpty() && (aSlug.equalsIgnoreCase(slug)
                    || ReviewNote.slug(aSlug).equalsIgnoreCase(ReviewNote.slug(slug)))) {
                startActivity(intentForUnit(this, targetProjectId, targetProjectName, aUnit, aUnit, ""));
                return;
            }
        }
    }

    private static View findAnchorViewIgnoreCase(View root, String id) {
        if (root == null || id == null) return null;
        Object tag = root.getTag();
        if (tag instanceof String) {
            String s = (String) tag;
            if (s.startsWith(MarkdownView.ANCHOR_TAG)
                    && s.substring(MarkdownView.ANCHOR_TAG.length()).equalsIgnoreCase(id)) {
                return root;
            }
        }
        if (root instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) root;
            for (int i = 0; i < vg.getChildCount(); i++) {
                View hit = findAnchorViewIgnoreCase(vg.getChildAt(i), id);
                if (hit != null) return hit;
            }
        }
        return null;
    }

    private static RichDocumentView findRichDocumentView(View root) {
        if (root instanceof RichDocumentView) return (RichDocumentView) root;
        if (root instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) root;
            for (int i = 0; i < vg.getChildCount(); i++) {
                RichDocumentView hit = findRichDocumentView(vg.getChildAt(i));
                if (hit != null) return hit;
            }
        }
        return null;
    }

    // -------------------------------------------------------- Helpers

    private String effectiveProjectId() {
        if (targetProjectId != null && !targetProjectId.isEmpty()) return targetProjectId;
        return session == null ? "" : session.projectId;
    }

    private List<SimpleFeedModel.MediaRef> collectUnitMedia(JSONObject unit, String reviewNote) {
        List<SimpleFeedModel.MediaRef> out = new ArrayList<>();
        Set<String> seen = new LinkedHashSet<>();
        if (unit != null) {
            List<SimpleFeedModel.MediaRef> extracted = SimpleFeedModel.extractMedia(
                    unit, unit.optString("body", ""), reviewNote);
            for (SimpleFeedModel.MediaRef ref : extracted) {
                if (seen.add(ref.url)) out.add(ref);
            }
        }
        for (SimpleFeedModel.MediaRef ref : initialMedia) {
            if (seen.add(ref.url)) out.add(ref);
        }
        return out;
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
