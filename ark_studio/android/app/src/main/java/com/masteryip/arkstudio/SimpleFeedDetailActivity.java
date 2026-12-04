package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.os.Bundle;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.style.ClickableSpan;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.CommentThreads;
import com.masteryip.arkstudio.model.ReviewNote;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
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
    static final String EXTRA_REVIEW_NOTE = "review_note";
    static final String EXTRA_BODY = "body";
    static final String EXTRA_UPDATED_AT = "updated_at";
    static final String EXTRA_AUTHOR = "author";
    static final String EXTRA_MEDIA_JSON = "media_json";
    static final String EXTRA_RAW_ITEM_JSON = "raw_item_json";

    private static final Pattern UNIT_REF = Pattern.compile("^(?:unit:)?([A-Za-z]{1,8}-\\d{1,10})$");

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
    private String initialReviewNote = "";
    private String initialBody = "";
    private String initialUpdatedAt = "";
    private String initialAuthor = "";
    private final List<SimpleFeedModel.MediaRef> initialMedia = new ArrayList<>();
    private JSONObject initialRawItem;

    private JSONObject loadedUnit;
    private JSONObject loadedReview;
    private int loadGeneration;

    private TextView scrollJumpBtn;
    private boolean nearBottom;
    private LinearLayout stickyBar;
    private View stickyDivider;
    private View commentsSectionAnchor;
    private LinearLayout commentsHostContainer;
    private JSONArray latestComments;
    private final Set<Long> expandedReplyThreads = new HashSet<>();
    private final Set<Long> expandedLongComments = new HashSet<>();
    private boolean showResolvedComments = false;
    private SimpleCommentModel.SortMode commentSortMode = SimpleCommentModel.SortMode.DEFAULT;

    public static Intent intent(Context c, SimpleFeedModel.FeedItem item) {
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
        in.putExtra(EXTRA_REVIEW_NOTE, item.reviewNote);
        in.putExtra(EXTRA_BODY, item.bodyText);
        in.putExtra(EXTRA_UPDATED_AT, item.updatedAt);
        in.putExtra(EXTRA_AUTHOR, item.authorLabel);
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
        return in;
    }

    /** Convenience launcher for opening a known unit inside Simple Mode (e.g. links, create, notifications). */
    public static Intent intentForUnit(Context c, String projectId, String projectName,
                                       String uid, String title, String unitType) {
        Intent in = new Intent(c, SimpleFeedDetailActivity.class);
        in.putExtra(EXTRA_TARGET_KIND, SimpleFeedModel.TargetKind.UNIT.name());
        in.putExtra(EXTRA_PROJECT_ID, safe(projectId));
        in.putExtra(EXTRA_PROJECT_NAME, safe(projectName));
        in.putExtra(EXTRA_UID, safe(uid));
        in.putExtra(EXTRA_UNIT_UID, safe(uid));
        in.putExtra(EXTRA_TITLE, safe(title).isEmpty() ? safe(uid) : safe(title));
        in.putExtra(EXTRA_UNIT_TYPE, safe(unitType));
        in.putExtra(EXTRA_KIND, "decision".equalsIgnoreCase(unitType)
                ? SimpleFeedModel.KIND_DECISION : SimpleFeedModel.KIND_OTHER);
        return in;
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        readExtras();
        String barTitle = targetProjectName.isEmpty() ? getString(R.string.simple_nav_feed) : targetProjectName;
        buildFrame(barTitle, true);
        topBar.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        content.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        if (!displayUid.isEmpty()) setSubtitle(displayUid);
        installOverlayAndStickyBar();

        if (targetKind == SimpleFeedModel.TargetKind.UNIT && !unitUid.isEmpty()) {
            // Paint immediate card preview so there is zero blank flash, then fetch full unit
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
        initialReviewNote = safe(in.getStringExtra(EXTRA_REVIEW_NOTE));
        initialBody = safe(in.getStringExtra(EXTRA_BODY));
        initialUpdatedAt = safe(in.getStringExtra(EXTRA_UPDATED_AT));
        initialAuthor = safe(in.getStringExtra(EXTRA_AUTHOR));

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

        stickyDivider = Ui.divider(this);
        stickyDivider.setVisibility(View.GONE);
        root.addView(stickyDivider);

        stickyBar = Ui.row(this);
        stickyBar.setGravity(Gravity.CENTER_VERTICAL);
        stickyBar.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        stickyBar.setPadding(Ui.dp(this, 14), Ui.dp(this, 9), Ui.dp(this, 14), Ui.dp(this, 11));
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
        AccountSession switchedSession;
        JSONObject unit;
        JSONObject review;
    }

    @Override
    protected void reload() {
        if (targetKind != SimpleFeedModel.TargetKind.UNIT || unitUid.isEmpty()) {
            doneRefreshing();
            renderPreviewOrReviewGroup();
            return;
        }
        final int ticket = ++loadGeneration;
        final String requestedUid = unitUid;
        Async.run(this, () -> {
            DetailBundle bundle = new DetailBundle();
            ArkClient client = api;
            AccountSession active = session;
            if (!targetProjectId.isEmpty() && !targetProjectId.equals(active.projectId)) {
                try {
                    JSONObject switched = client.post("/api/mobile/session/project",
                            new JSONObject()
                                    .put("project_id", targetProjectId)
                                    .put("permission", active.permission));
                    AccountSession updated = active.withProject(
                            switched.optString("project_id", targetProjectId),
                            switched.optString("project", targetProjectName),
                            switched.optString("permission", active.permission),
                            switched.optString("access", active.projectAccess));
                    bundle.switchedSession = updated;
                    active = updated;
                    client = Accounts.client(updated);
                } catch (ApiException switchErr) {
                    if (switchErr.isSignedOut()) throw switchErr;
                    return bundle;
                }
            }
            JSONObject res = client.get("/api/units/" + ArkClient.enc(requestedUid));
            JSONObject unit = res.optJSONObject("unit");
            // Strict identity guard: never render an unrelated unit
            if (unit != null) {
                String returnedUid = ReviewUi.str(unit, "uid");
                if (returnedUid.isEmpty() || returnedUid.equalsIgnoreCase(requestedUid)) {
                    bundle.unit = unit;
                }
            }
            if (bundle.unit != null && "review".equals(bundle.unit.optString("status"))) {
                try {
                    bundle.review = client.get("/api/units/" + ArkClient.enc(requestedUid) + "/review");
                } catch (ApiException ignored) {}
            }
            return bundle;
        }, bundle -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            if (bundle.switchedSession != null) {
                session = bundle.switchedSession;
                api = Accounts.client(session);
                Accounts.update(this, session);
                BadgeStore.get().invalidate();
            }
            if (bundle.unit == null) {
                renderPreviewOrReviewGroup();
                return;
            }
            loadedUnit = bundle.unit;
            loadedReview = bundle.review;
            BadgeStore.get().markUnitOpened(session, api, "u:" + requestedUid);
            renderLoadedUnit();
        }, error -> {
            if (ticket != loadGeneration) return;
            doneRefreshing();
            if (error.isSignedOut()) {
                signedOut();
                return;
            }
            renderPreviewOrReviewGroup();
        });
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
        int round = loadedReview != null ? loadedReview.optInt("round", 0) : loadedUnit.optInt("review_round", 0);
        String resolvedKind = resolveDisplayKind(status, unitType, loadedUnit);
        List<SimpleFeedModel.MediaRef> media = collectUnitMedia(loadedUnit, reviewNote);
        String author = resolveAuthor(loadedUnit);
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        String updatedAt = loadedUnit.optString("updated_at", initialUpdatedAt);
        JSONArray comments = loadedUnit.optJSONArray("comments");

        renderZhihuArticle(titleStr, author, projDisplay, resolvedKind, round, updatedAt,
                reviewNote, bodyStr, media, null, comments);
        renderStickyBarForUnit(loadedUnit, comments == null ? 0 : comments.length());
    }

    private void renderPreviewOrReviewGroup() {
        String projDisplay = targetProjectName.isEmpty() ? session.projectName : targetProjectName;
        String titleStr = initialTitle.isEmpty() ? displayUid : initialTitle;
        JSONArray members = initialRawItem == null ? null : initialRawItem.optJSONArray("members");
        JSONArray comments = initialRawItem == null ? null : initialRawItem.optJSONArray("comments");
        int round = initialRawItem == null ? 0 : Math.max(initialRawItem.optInt("round", 0),
                initialRawItem.optInt("review_round", 0));

        renderZhihuArticle(titleStr, initialAuthor, projDisplay, initialKind, round, initialUpdatedAt,
                initialReviewNote, initialBody, initialMedia, members, comments);

        if (targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty()) {
            renderStickyBarForReviewGroup(comments == null ? 0 : comments.length());
        } else {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
        }
    }

    private void renderZhihuArticle(
            String titleStr,
            String author,
            String projDisplay,
            String kind,
            int round,
            String updatedAt,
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
        article.addView(headline, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));

        // 36dp circular avatar + Author & Project block + right status pill (Zhihu header row)
        LinearLayout authorBar = Ui.row(this);
        authorBar.setGravity(Gravity.CENTER_VERTICAL);
        String who = !author.isEmpty() ? author : (!projDisplay.isEmpty() ? projDisplay : "ARK");
        authorBar.addView(ZhihuReviewCardView.monogramAvatar(this, who, 36),
                Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 0, 0, 10, 0));

        LinearLayout authorInfo = Ui.column(this);
        authorInfo.addView(Ui.oneLine(Ui.label(this, who, 14.5f, ZhihuReviewCardView.zhihuTitle(this), true)));
        StringBuilder subLine = new StringBuilder();
        if (!projDisplay.isEmpty() && !projDisplay.equals(who)) subLine.append(projDisplay);
        if (!displayUid.isEmpty()) {
            if (subLine.length() > 0) subLine.append(" · ");
            subLine.append(displayUid);
        }
        if (round > 0) {
            if (subLine.length() > 0) subLine.append(" · ");
            subLine.append(getString(R.string.review_round, round));
        }
        String ago = Fmt.ago(this, updatedAt);
        if (!ago.isEmpty()) {
            if (subLine.length() > 0) subLine.append(" · ");
            subLine.append(ago);
        }
        if (subLine.length() > 0) {
            authorInfo.addView(Ui.oneLine(Ui.label(this, subLine.toString(), 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false)),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        authorBar.addView(authorInfo, Ui.lp(0, Ui.WRAP, 1));
        authorBar.addView(ZhihuReviewCardView.kindChip(this, kind),
                Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        article.addView(authorBar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));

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

        // Long-form reading body: 16sp, 1.65x line spacing, safe Simple Mode links
        if (bodyStr != null && !bodyStr.trim().isEmpty()) {
            LinearLayout md = MarkdownView.render(this, bodyStr,
                    this::handleSimpleLink,
                    this::loadSimpleMarkdownImage);
            applyEditorialProseStyle(md);
            article.addView(md, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));
        } else if (members == null || members.length() == 0) {
            article.addView(Ui.label(this, getString(R.string.empty_body), 14f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
        }

        // Review group member items (tapping stays inside SimpleFeedDetailActivity!)
        if (members != null && members.length() > 0) {
            article.addView(buildReviewGroupMembers(members),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 12, 0, 4));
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

        scroll.post(this::updateScrollJumpState);
    }

    /** Applies comfortable 16sp / 1.65x editorial prose styling to rendered Markdown TextViews. */
    private void applyEditorialProseStyle(View rootView) {
        if (rootView instanceof TextView) {
            TextView tv = (TextView) rootView;
            if (tv.getTextSize() <= Ui.dp(this, 15.5f)) {
                tv.setTextSize(16f);
                tv.setTextColor(ZhihuReviewCardView.zhihuBody(this));
            }
            tv.setLineSpacing(0f, 1.65f);
        } else if (rootView instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) rootView;
            for (int i = 0; i < vg.getChildCount(); i++) {
                applyEditorialProseStyle(vg.getChildAt(i));
            }
        }
    }

    /** Soft #F0F6FF Zhihu review focus callout with 3dp left #0066FF accent bar. */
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

        TextView body = Ui.label(this, note, 15f, ZhihuReviewCardView.zhihuTitle(this), false);
        body.setLineSpacing(0f, 1.55f);
        box.addView(body, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 5, 0, 0));
        return box;
    }

    private View buildMediaGallery(List<SimpleFeedModel.MediaRef> media, String fallbackTitle) {
        LinearLayout wrap = Ui.column(this);
        int slideW = Math.max(Ui.dp(this, 240), getResources().getDisplayMetrics().widthPixels - Ui.dp(this, 36));
        int slideH = Math.min(Ui.dp(this, 280), Math.round(slideW * 0.66f));
        String projScope = effectiveProjectId();

        FrameLayout frame = new FrameLayout(this);
        frame.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 10));
        frame.setClipToOutline(true);

        HorizontalScrollView pager = new HorizontalScrollView(this);
        pager.setHorizontalScrollBarEnabled(false);
        LinearLayout track = Ui.row(this);
        for (int i = 0; i < media.size(); i++) {
            final int slideIdx = i;
            final SimpleFeedModel.MediaRef ref = media.get(i);
            final String absUrl = Links.absolute(this, ref.url);
            final String cap = ref.caption.isEmpty() ? fallbackTitle : ref.caption;
            FrameLayout slide = new FrameLayout(this);
            slide.setBackgroundColor(ZhihuReviewCardView.zhihuPillBg(this));

            ImageView img = new ImageView(this);
            img.setScaleType(ImageView.ScaleType.CENTER_CROP);
            img.setContentDescription(cap);
            slide.addView(img, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            if (ref.isVideo) {
                if (!ref.posterUrl.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, ref.posterUrl), 1080, img);
                } else {
                    img.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                }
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
            } else if (!absUrl.isEmpty()) {
                Images.loadForProject(this, api, session, projScope, absUrl, 1080, img);
            }
            Ui.clickable(slide, v -> ZhihuReviewCardView.openMediaPreview(
                    this, media, slideIdx, fallbackTitle, projScope));
            track.addView(slide, new LinearLayout.LayoutParams(slideW, slideH));
        }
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
            // Interactive thumbnail strip selector + indicator dots
            HorizontalScrollView thumbScroll = new HorizontalScrollView(this);
            thumbScroll.setHorizontalScrollBarEnabled(false);
            LinearLayout thumbRow = Ui.row(this);
            List<FrameLayout> thumbCards = new ArrayList<>();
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
                inner.addView(iv, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                if (ref.isVideo) {
                    if (!ref.posterUrl.isEmpty()) {
                        Images.loadForProject(this, api, session, projScope,
                                Links.absolute(this, ref.posterUrl), 220, iv);
                    } else {
                        iv.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                    }
                    TextView miniPlay = Ui.label(this, "▶", 10f, Color.WHITE, true);
                    miniPlay.setGravity(Gravity.CENTER);
                    inner.addView(miniPlay, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                } else if (!ref.url.isEmpty()) {
                    Images.loadForProject(this, api, session, projScope,
                            Links.absolute(this, ref.url), 220, iv);
                }
                thumbWrap.addView(inner, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Ui.clickable(thumbWrap, v -> pager.smoothScrollTo(idx * slideW, 0));
                thumbRow.addView(thumbWrap, Ui.margins(this, Ui.dp(this, 56), Ui.dp(this, 42), 0, 0, 6, 0));
                thumbCards.add(thumbWrap);
            }
            thumbScroll.addView(thumbRow);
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
            pager.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
                int idx = Math.max(0, Math.min(media.size() - 1, Math.round(sx / (float) slideW)));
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
            });

            // Gentle snap-to-slide when finger lifts
            pager.setOnTouchListener((v, event) -> {
                if (event.getAction() == MotionEvent.ACTION_UP || event.getAction() == MotionEvent.ACTION_CANCEL) {
                    int idx = Math.max(0, Math.min(media.size() - 1, Math.round(pager.getScrollX() / (float) slideW)));
                    pager.post(() -> pager.smoothScrollTo(idx * slideW, 0));
                }
                return false;
            });
        }
        return wrap;
    }

    private View buildReviewGroupMembers(JSONArray members) {
        LinearLayout box = Ui.column(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 10));
        box.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));
        box.addView(Ui.label(this, getString(R.string.simple_detail_members, members.length()),
                13.5f, ZhihuReviewCardView.zhihuTitle(this), true),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        for (int i = 0; i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = m.optString("title", mUid);
            LinearLayout row = Ui.row(this);
            row.setPadding(0, Ui.dp(this, 8), 0, Ui.dp(this, 8));
            row.addView(Ui.oneLine(Ui.label(this, mTitle, 14f, ZhihuReviewCardView.zhihuTitle(this), false)),
                    Ui.lp(0, Ui.WRAP, 1));
            row.addView(Ui.label(this, " ›", 16f, ZhihuReviewCardView.zhihuMuted(this), false));
            if (!mUid.isEmpty()) {
                Ui.clickable(row, v -> startActivity(intentForUnit(
                        this, targetProjectId, targetProjectName, mUid, mTitle, m.optString("type", ""))));
            }
            box.addView(row);
            if (i < members.length() - 1) box.addView(Ui.divider(this));
        }
        return box;
    }

    private void paintZhihuComments() {
        if (commentsHostContainer == null) return;
        commentsHostContainer.removeAllViews();
        commentsHostContainer.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        commentsHostContainer.setPadding(Ui.dp(this, 18), Ui.dp(this, 16), Ui.dp(this, 18), Ui.dp(this, 18));

        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(latestComments, commentSortMode);

        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.addView(Ui.label(this, getString(R.string.simple_comments_title) + "  " + grouped.totalCount,
                15.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1));
        if (grouped.totalCount > 1) {
            head.addView(buildCommentSortToggle(), Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        commentsHostContainer.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        if (grouped.isEmpty()) {
            commentsHostContainer.addView(Ui.label(this, getString(R.string.ni_comment_empty),
                    13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
            return;
        }

        // Active (unresolved) comment threads first
        for (int i = 0; i < grouped.activeThreads.size(); i++) {
            commentsHostContainer.addView(buildZhihuThread(grouped.activeThreads.get(i)));
            if (i < grouped.activeThreads.size() - 1) {
                commentsHostContainer.addView(Ui.divider(this),
                        Ui.margins(this, Ui.MATCH, Ui.hairline(this), 38, 10, 0, 10));
            }
        }

        // Folded resolved comments section (Zhihu "折叠评论" pattern)
        if (!grouped.resolvedThreads.isEmpty()) {
            LinearLayout foldBar = Ui.row(this);
            foldBar.setGravity(Gravity.CENTER);
            foldBar.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), 0, this, 8));
            foldBar.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));
            TextView foldLbl = Ui.mediumLabel(this,
                    showResolvedComments
                            ? getString(R.string.simple_comment_hide_resolved)
                            : getString(R.string.simple_comment_folded_resolved, grouped.resolvedThreads.size()),
                    13f, ZhihuReviewCardView.zhihuMuted(this));
            foldBar.addView(foldLbl);
            Ui.clickable(foldBar, v -> {
                showResolvedComments = !showResolvedComments;
                paintZhihuComments();
            });
            commentsHostContainer.addView(foldBar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 14, 0, 8));

            if (showResolvedComments) {
                for (int i = 0; i < grouped.resolvedThreads.size(); i++) {
                    View tv = buildZhihuThread(grouped.resolvedThreads.get(i));
                    tv.setAlpha(0.76f);
                    commentsHostContainer.addView(tv);
                    if (i < grouped.resolvedThreads.size() - 1) {
                        commentsHostContainer.addView(Ui.divider(this),
                                Ui.margins(this, Ui.MATCH, Ui.hairline(this), 38, 8, 0, 8));
                    }
                }
            }
        }
    }

    /** Zhihu classic {@code 默认 | 最新} comment sort toggle pill. */
    private View buildCommentSortToggle() {
        LinearLayout box = Ui.row(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        box.setPadding(Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f));
        box.addView(commentSortOption(R.string.simple_comment_sort_default,
                commentSortMode == SimpleCommentModel.SortMode.DEFAULT, () -> {
                    if (commentSortMode != SimpleCommentModel.SortMode.DEFAULT) {
                        commentSortMode = SimpleCommentModel.SortMode.DEFAULT;
                        paintZhihuComments();
                    }
                }));
        box.addView(commentSortOption(R.string.simple_comment_sort_latest,
                commentSortMode == SimpleCommentModel.SortMode.LATEST, () -> {
                    if (commentSortMode != SimpleCommentModel.SortMode.LATEST) {
                        commentSortMode = SimpleCommentModel.SortMode.LATEST;
                        paintZhihuComments();
                    }
                }));
        return box;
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
            if (hidden > 0) {
                TextView toggleReplies = Ui.mediumLabel(this,
                        expanded
                                ? getString(R.string.simple_comment_collapse_replies)
                                : getString(R.string.simple_comment_expand_replies, hidden),
                        12.5f, ZhihuReviewCardView.zhihuBlue(this));
                toggleReplies.setPadding(0, Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 2));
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
        boolean canMutateUnit = targetKind == SimpleFeedModel.TargetKind.UNIT
                && !unitUid.isEmpty() && !session.isReadOnly() && node.id > 0;
        Runnable openReply = canMutateUnit
                ? () -> showReplyDialog(node.id, rootThreadId, author, node.body) : null;
        Runnable openActionSheet = () -> showCommentActionSheet(node, isNested, rootThreadId, author, canMutateUnit);

        if (!isNested) {
            row.addView(ZhihuReviewCardView.monogramAvatar(this, author, 28),
                    Ui.margins(this, Ui.dp(this, 28), Ui.dp(this, 28), 0, 2, 10, 0));
        }

        LinearLayout col = Ui.column(this);
        // Header: author (or "AuthorA 回复 AuthorB") + outcome badge + resolved badge
        LinearLayout meta = Ui.row(this);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        String headerLabel = (isNested && !node.replyToAuthor.isEmpty())
                ? getString(R.string.simple_comment_reply_inline, author, node.replyToAuthor)
                : author;
        meta.addView(Ui.oneLine(Ui.label(this, headerLabel, isNested ? 12.5f : 13.5f,
                node.isAgent ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuTitle(this),
                true)), Ui.lp(0, Ui.WRAP, 1));

        if ("accepted".equals(node.kind) || "sent_back".equals(node.kind) || "decided".equals(node.kind)) {
            int fg = "sent_back".equals(node.kind) ? Ui.warn(this)
                    : "accepted".equals(node.kind) ? Ui.ok(this) : ZhihuReviewCardView.zhihuBlue(this);
            int soft = "sent_back".equals(node.kind) ? Ui.warnSoft(this)
                    : "accepted".equals(node.kind) ? Ui.okSoft(this) : ZhihuReviewCardView.zhihuBlueSoft(this);
            meta.addView(Ui.chip(this, ReviewUi.outcome(this, node.kind), fg, soft));
        }
        col.addView(meta);

        // Comment body with Zhihu long-comment folding (>180 chars or >4 lines)
        if (!node.body.isEmpty()) {
            boolean bodyExpanded = expandedLongComments.contains(node.id);
            if (node.isLong && !bodyExpanded) {
                TextView folded = Ui.label(this, SimpleFeedModel.foldExcerpt(node.body, 220),
                        isNested ? 13.5f : 14.5f, ZhihuReviewCardView.zhihuBody(this), false);
                folded.setMaxLines(4);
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
        LinearLayout box = Ui.column(this);
        box.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        String quoted = SimpleFeedModel.foldExcerpt(targetBody, 90);
        if (!quoted.isEmpty()) {
            TextView quoteView = Ui.oneLine(Ui.label(this, "“" + quoted + "”",
                    12.5f, ZhihuReviewCardView.zhihuMuted(this), false));
            quoteView.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), 0, this, 6));
            quoteView.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
            box.addView(quoteView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        EditText input = Ui.multiline(this, getString(R.string.simple_action_comment_hint));
        box.addView(input);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(getString(R.string.simple_comment_reply_to, targetAuthor))
                .setView(box)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.send, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                if (text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                JSONObject payload = SimpleCommentModel.buildReplyPayload(replyToId, text);
                if (payload == null) return;
                pos.setEnabled(false);
                input.setEnabled(false);
                Async.run(this, () -> api.post("/api/units/" + ArkClient.enc(unitUid) + "/comments", payload),
                        ok -> {
                            dialog.dismiss();
                            // Automatically expand that root comment's replies so the new reply is immediately visible
                            long expandId = rootThreadId > 0 ? rootThreadId : replyToId;
                            if (expandId > 0) expandedReplyThreads.add(expandId);
                            ArkClient.clearReadCache();
                            BadgeStore.get().invalidate();
                            mutationVersion++;
                            toast(getString(R.string.home_reply_sent));
                            reload();
                        }, err -> {
                            pos.setEnabled(true);
                            input.setEnabled(true);
                            toastError(err);
                        });
            });
        });
        dialog.show();
    }

    private void toggleResolveComment(long commentId, boolean resolved) {
        call(() -> api.post("/api/units/" + ArkClient.enc(unitUid) + "/comments/" + commentId + "/resolve",
                new JSONObject().put("resolved", resolved)), ok -> {
            ArkClient.clearReadCache();
            BadgeStore.get().invalidate();
            mutationVersion++;
            reload();
        });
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
        if (unit == null || unitUid.isEmpty() || session.isReadOnly()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        String status = unit.optString("status", "");
        String type = unit.optString("type", "");
        boolean inReview = "review".equals(status);
        boolean openDecision = !inReview && "decision".equals(type) && !"done".equals(status);
        boolean approval = "approval".equalsIgnoreCase(unit.optString("review_kind", ""))
                || SimpleFeedModel.KIND_APPROVAL.equals(initialKind);

        if (inReview) {
            // Iconic asymmetric Zhihu Blue capsule pair: [▲ 接受/批准] [▼ 退回]
            stickyBar.addView(zhihuCapsule(
                    getString(approval ? R.string.simple_action_approve : R.string.simple_action_accept),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showUnitActionDialog(
                            approval ? R.string.simple_action_approve : R.string.simple_action_accept,
                            R.string.needs_accept_note, true, "accepted", "done", null)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 6, 0));

            stickyBar.addView(zhihuCapsule(
                    getString(R.string.simple_action_send_back),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    false,
                    () -> showUnitActionDialog(
                            R.string.simple_action_send_back,
                            R.string.needs_send_back_reason, false, "sent_back", "active", null)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 10, 0));
        } else if (openDecision) {
            List<String> options = InlineReview.options(unit.optString("body", ""));
            stickyBar.addView(zhihuCapsule(
                    getString(R.string.simple_action_decide),
                    ZhihuReviewCardView.zhihuBlue(this),
                    ZhihuReviewCardView.zhihuBlueSoft(this),
                    true,
                    () -> showUnitActionDialog(
                            R.string.simple_action_decide,
                            R.string.needs_decide_answer, false, "decided", "done", options)),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 10, 0));
        }

        // Right side: faux "写批注…" input pill + 💬 comment count
        TextView writePill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_pill),
                13f, ZhihuReviewCardView.zhihuMuted(this), false));
        writePill.setGravity(Gravity.CENTER_VERTICAL);
        writePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        writePill.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
        Ui.clickable(writePill, v -> showUnitActionDialog(
                R.string.simple_comments_title,
                R.string.simple_action_comment_hint, false, "comment", null, null));
        stickyBar.addView(writePill, Ui.lp(0, Ui.dp(this, 36), 1f));

        TextView countBtn = Ui.mediumLabel(this, getString(R.string.simple_action_comment, commentCount),
                13f, ZhihuReviewCardView.zhihuMuted(this));
        countBtn.setGravity(Gravity.CENTER);
        countBtn.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        Ui.clickable(countBtn, v -> scrollToCommentsSection());
        stickyBar.addView(countBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 36)));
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

        stickyBar.addView(zhihuCapsule(
                getString(R.string.simple_action_accept),
                ZhihuReviewCardView.zhihuBlue(this),
                ZhihuReviewCardView.zhihuBlueSoft(this),
                true,
                () -> showReviewGroupDialog(true)),
                Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 6, 0));

        stickyBar.addView(zhihuCapsule(
                getString(R.string.simple_action_send_back),
                ZhihuReviewCardView.zhihuBlue(this),
                ZhihuReviewCardView.zhihuBlueSoft(this),
                false,
                () -> showReviewGroupDialog(false)),
                Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 10, 0));

        TextView writePill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_pill),
                13f, ZhihuReviewCardView.zhihuMuted(this), false));
        writePill.setGravity(Gravity.CENTER_VERTICAL);
        writePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        writePill.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
        Ui.clickable(writePill, v -> showReviewGroupCommentDialog());
        stickyBar.addView(writePill, Ui.lp(0, Ui.dp(this, 36), 1f));

        TextView countBtn = Ui.mediumLabel(this, getString(R.string.simple_action_comment, commentCount),
                13f, ZhihuReviewCardView.zhihuMuted(this));
        countBtn.setGravity(Gravity.CENTER);
        countBtn.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        Ui.clickable(countBtn, v -> showReviewGroupCommentDialog());
        stickyBar.addView(countBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 36)));
    }

    private TextView zhihuCapsule(String label, int fg, int bg, boolean bold, Runnable onClick) {
        TextView pill = Ui.oneLine(Ui.label(this, label, 13.5f, fg, bold));
        pill.setGravity(Gravity.CENTER);
        pill.setBackground(Ui.rounded(bg, 0, this, 999));
        pill.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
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
        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        EditText input = Ui.multiline(this, getString(hintRes));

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
                    String path = "/api/units/" + ArkClient.enc(unitUid);
                    if (!text.isEmpty()) {
                        api.post(path + "/comments", new JSONObject()
                                .put("body", text)
                                .put("kind", commentKind));
                    }
                    if (nextStatus != null) {
                        api.patch(path, new JSONObject().put("status", nextStatus));
                    }
                    return Boolean.TRUE;
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    int toastRes = "accepted".equals(commentKind) ? R.string.needs_accepted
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

    private void showReviewGroupDialog(boolean accept) {
        int titleRes = accept ? R.string.simple_action_accept : R.string.simple_action_send_back;
        int hintRes = accept ? R.string.needs_accept_note : R.string.needs_send_back_reason;
        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        EditText input = Ui.multiline(this, getString(hintRes));
        body.addView(input);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(titleRes)
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                if (!accept && text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                Async.run(this, () -> {
                    ensureProjectSelected();
                    return api.post("/api/reviews/" + ArkClient.enc(reviewGroupId) + "/decide",
                            new JSONObject()
                                    .put("action", accept ? "accept" : "send_back")
                                    .put("note", text)
                                    .put("members", new JSONObject()));
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                    mutationVersion++;
                    toast(getString(R.string.review_group_decided, initialTitle));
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
        LinearLayout body = Ui.column(this);
        body.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), 0);
        EditText input = Ui.multiline(this, getString(R.string.simple_action_comment_hint));
        body.addView(input);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(R.string.simple_comments_title)
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.needs_add_comment, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                if (text.isEmpty()) {
                    input.setError(getString(R.string.needs_reason_required));
                    return;
                }
                pos.setEnabled(false);
                Async.run(this, () -> {
                    ensureProjectSelected();
                    return api.post("/api/reviews/" + ArkClient.enc(reviewGroupId) + "/comments",
                            new JSONObject().put("body", text));
                }, ok -> {
                    dialog.dismiss();
                    mutationVersion++;
                    toast(getString(R.string.needs_commented, reviewGroupId));
                }, err -> {
                    pos.setEnabled(true);
                    toastError(err);
                });
            });
        });
        dialog.show();
    }

    private void ensureProjectSelected() throws Exception {
        if (targetProjectId.isEmpty() || targetProjectId.equals(session.projectId)) return;
        JSONObject switched = api.post("/api/mobile/session/project",
                new JSONObject().put("project_id", targetProjectId).put("permission", session.permission));
        AccountSession updated = session.withProject(
                switched.optString("project_id", targetProjectId),
                switched.optString("project", targetProjectName),
                switched.optString("permission", session.permission),
                switched.optString("access", session.projectAccess));
        session = updated;
        api = Accounts.client(updated);
        Accounts.update(this, updated);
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
        MediaMenu.attach(this, host, url, caption, kind, ref, true, openPreview, null);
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
            String path = "/api/media/" + media.media + "/raw";
            Intent in = MediaActivity.intent(this, api.url(path), value,
                    media.start >= 0 ? "video" : "image", projScope);
            if (media.start >= 0) {
                in.putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000));
                in.putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000));
            }
            startActivity(in);
            return;
        }
        if (value.startsWith("/api/") && value.contains("/media/")) {
            String absUrl = Links.absolute(this, value);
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
        String stripped = value.startsWith("unit:") ? value.substring(5) : value;
        int hash = stripped.indexOf('#');
        String baseRef = hash > 0 ? stripped.substring(0, hash) : stripped;
        Matcher unit = UNIT_REF.matcher(baseRef);
        if (unit.matches()) {
            String linkedUid = unit.group(1);
            if (linkedUid.equalsIgnoreCase(unitUid)) {
                if (hash > 0) scrollToAnchor(stripped.substring(hash + 1));
                return;
            }
            startActivity(intentForUnit(this, targetProjectId, targetProjectName, linkedUid, linkedUid, ""));
            return;
        }
        if (value.startsWith("#") && !value.startsWith("#/")) {
            scrollToAnchor(value.substring(1));
            return;
        }
        if (value.startsWith("http://") || value.startsWith("https://")) {
            ExternalLinks.browser(this, value);
        }
    }

    private void scrollToAnchor(String id) {
        if (id == null || id.isEmpty()) return;
        View target = content.findViewWithTag(MarkdownView.ANCHOR_TAG + id);
        if (target == null) return;
        scroll.post(() -> {
            int y = 0;
            for (View v = target; v != null && v != content; v = (View) v.getParent()) y += v.getTop();
            scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(this, 20)));
        });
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
        if (unit == null) return initialAuthor;
        String a = ReviewUi.str(unit, "author");
        if (a.isEmpty()) a = ReviewUi.str(unit, "assignee");
        if (a.isEmpty()) a = ReviewUi.str(unit, "created_by");
        return a.isEmpty() ? initialAuthor : a;
    }

    private static String safe(String v) {
        return v == null ? "" : v.trim();
    }
}
