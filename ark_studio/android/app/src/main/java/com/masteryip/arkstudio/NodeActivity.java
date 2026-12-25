/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.animation.ValueAnimator;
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
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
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
import android.view.animation.DecelerateInterpolator;
import android.view.inputmethod.InputMethodManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URLDecoder;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/** Node (unit) viewer aligned with desktop Web inspector read-view layout. */
public class NodeActivity extends BaseActivity {
    static final String EXTRA_UID = "uid", EXTRA_ANCHOR = "anchor", EXTRA_TARGET_COMMENT_ID = "target_comment_id";
    protected String uid;
    protected JSONObject unit;
    private static final int PICK_RELATION = 1001;
    static final int PICK_ATTACHMENT = 1003;
    String attachmentCaption = "";
    private static final int PICK_IMAGE = 1002;
    private static final int PICK_COMPOSER_IMAGES = 14;
    private static final int MAX_COMPOSER_IMAGES = 6;
    private static final long MAX_RAW_IMAGE_BYTES = 3L * 1024 * 1024;
    private static final int DRAWER_TAB_COMMENTS = 0;
    private static final int DRAWER_TAB_ATTACHMENTS = 1;
    EditText commentDraft;
    private String pendingComment = "";
    private boolean uploadingImage;
    NodeTextEditor editor;
    private NodeTextEditor.Draft restoredDraft;
    private int loadGeneration;
    private String pendingAnchor = "";
    private TextView scrollJumpBtn;
    private View commentsSectionAnchor;
    private boolean scrollJumpToTop;
    private boolean showingContent;

    // Compact sticky bottom bar + 80%-default draggable Comments/Attachments bottom-sheet drawer
    private View stickyDivider;
    private LinearLayout stickyBar;
    private View drawerScrim;
    private LinearLayout drawerSheet;
    private LinearLayout drawerHeaderTabs;
    ScrollView drawerScroll; LinearLayout drawerBody; private LinearLayout drawerFooter;
    long pendingTargetCommentId = -1L, highlightedCommentId = -1L;
    private boolean drawerOpen;
    private boolean drawerFullExpanded;
    private int drawerTab = DRAWER_TAB_COMMENTS;
    private float drawerDragStartRawY;
    private int drawerDragStartHeight;
    final Set<Long> expandedReplyThreads = new HashSet<>(), expandedLongComments = new HashSet<>();
    boolean showResolvedComments;
    SimpleCommentModel.SortMode commentSortMode = SimpleCommentModel.SortMode.DEFAULT;

    // Zhihu-style bottom-docked reply & comment composer with multi-image attachments
    private final List<Uri> pendingComposerImages = new ArrayList<>();
    private AppCompatDialog activeComposerDialog;
    private HorizontalScrollView composerImageStripScroll;
    private LinearLayout composerImageStripRow;
    private ImageView composerImageBtn;
    private Runnable composerStateUpdater;
    private boolean composerSending;

    public static Intent intent(Context c, String uid) { return new Intent(c, NodeActivity.class).putExtra(EXTRA_UID, uid); }
    public static Intent intent(Context c, String uid, String anchor) { return intent(c, uid).putExtra(EXTRA_ANCHOR, anchor == null ? "" : anchor); }
    public static Intent intentForComment(Context c, String uid, long cid) { return cid > 0 ? intent(c, uid).putExtra(EXTRA_TARGET_COMMENT_ID, cid) : intent(c, uid); }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        commentSortMode = UiModeStore.getContentSortMode(this);
        uid = getIntent().getStringExtra(EXTRA_UID);
        String anchor = getIntent().getStringExtra(EXTRA_ANCHOR);
        pendingAnchor = anchor == null ? "" : anchor;
        pendingTargetCommentId = getIntent().getLongExtra(EXTRA_TARGET_COMMENT_ID, -1L);
        if (savedInstanceState != null) pendingComment = savedInstanceState.getString("comment", "");
        if (savedInstanceState != null) attachmentCaption = savedInstanceState.getString("attachment_caption", "");
        restoredDraft = (NodeTextEditor.Draft) getLastCustomNonConfigurationInstance();
        buildFrame(uid, true);
        content.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 14), Ui.dp(this, 64));
        installScrollJumpButton();
        installBottomSheetDrawer();
        installStickyBar();
        updateStickyBar();
        ActionSheet.bindLongPress(titleView, () -> { if (unit != null) NodeMenu.show(this, titleView, unit, false); });
        addIconAction(R.drawable.ic_web_edit, getString(R.string.web_editor), Async.startClick(this, EditorActivity.unit(this, uid)));
        addIconAction(R.drawable.ic_web_more, getString(R.string.graph_menu),
                v -> { if (unit != null) NodeMenu.show(this, v, unit, false); });
        showLoading();
        reload();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready()) return;
        SimpleCommentModel.SortMode saved = UiModeStore.getContentSortMode(this);
        if (saved != commentSortMode) {
            commentSortMode = saved;
            if (showingContent && unit != null) {
                content.removeAllViews();
                render();
                if (drawerOpen) paintDrawerContents();
            }
        }
    }

    @Override
    protected void onRestart() {
        super.onRestart();
        if (ready() && uid != null && editor == null) reload();
    }

    @Override
    protected void onDestroy() {
        if (activeComposerDialog != null) {
            try { activeComposerDialog.dismiss(); } catch (Exception ignored) {}
            activeComposerDialog = null;
        }
        super.onDestroy();
    }

    @Override
    public void onBackPressed() {
        if (drawerOpen) {
            closeDrawer();
            return;
        }
        super.onBackPressed();
    }

    @Override
    protected void reload() {
        int generation = ++loadGeneration;
        Async.run(this, Async.get(api, "/api/units/" + ArkClient.enc(uid)),
                result -> {
                    if (generation != loadGeneration) return;
                    unit = result.optJSONObject("unit");
                    doneRefreshing();
                    if (unit == null) return;
                    BadgeStore.get().markUnitOpened(session, api, "u:" + uid);
                    if (commentDraft != null) pendingComment = commentDraft.getText().toString();
                    commentDraft = null;
                    commentsSectionAnchor = null;
                    showingContent = true;
                    content.removeAllViews();
                    render();
                    if (commentsSectionAnchor == null) {
                        commentsSectionAnchor = findCommentsSectionAnchor();
                    }
                    if (commentDraft != null) commentDraft.setText(pendingComment);
                    updateStickyBar();
                    if (drawerOpen) {
                        paintDrawerContents();
                    }
                    scroll.post(this::updateScrollJumpState); revealAnchor();
                    if (pendingTargetCommentId > 0) { long cid = pendingTargetCommentId; pendingTargetCommentId = -1L; SimpleDetailCommentsSection.revealTargetCommentInNode(this, cid); }
                    if (restoredDraft != null && !session.isReadOnly()) {
                        editor = new NodeTextEditor(this, restoredDraft);
                        restoredDraft = null;
                    }
                }, error -> { if (generation == loadGeneration) showError(error); });
    }

    @Override
    public Object onRetainCustomNonConfigurationInstance() {
        return editor == null ? restoredDraft : editor.draft();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putString("attachment_caption", attachmentCaption);
        out.putString("comment", commentDraft == null ? pendingComment : commentDraft.getText().toString());
    }

    void pickCommentImage() {
        if (uploadingImage || session.isReadOnly()) return;
        Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("image/*")
                .putExtra(Intent.EXTRA_MIME_TYPES, new String[]{"image/jpeg", "image/png", "image/gif", "image/webp", "image/svg+xml"})
                .addCategory(Intent.CATEGORY_OPENABLE);
        startActivityForResult(pick, PICK_IMAGE);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (resultCode != RESULT_OK || data == null || session == null || session.isReadOnly()) return;
        if (requestCode == PICK_ATTACHMENT && data.getData() != null) {
            NodeAttachments.upload(this, data.getData());
        } else if (requestCode == PICK_RELATION) {
            chooseRelation(data.getStringExtra("uid"));
        } else if (requestCode == PICK_COMPOSER_IMAGES) {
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
        } else if (requestCode == PICK_IMAGE && data.getData() != null) {
            Uri image = data.getData();
            uploadingImage = true;
            toast(getString(R.string.ext_uploading));
            Async.run(this, () -> UnitImageUpload.upload(this, uid, image, getContentResolver().getType(image)), result -> {
                uploadingImage = false;
                int id = result.optInt("id");
                if (id <= 0) return;
                String ref = "![" + getString(R.string.image) + "](media:" + id + ")";
                if (commentDraft != null) commentDraft.append((commentDraft.length() == 0 ? "" : "\n") + ref);
                else pendingComment += (pendingComment.isEmpty() ? "" : "\n") + ref;
            }, error -> {
                uploadingImage = false;
                toastError(error);
            });
        }
    }

    boolean commentReady() {
        if (uploadingImage) toast(getString(R.string.ext_uploading));
        return !uploadingImage;
    }

    private void chooseRelation(String target) {
        if (target == null || target.isEmpty()) return;
        call(Async.get(api, "/api/bootstrap"), res -> { JSONArray items = res.optJSONObject("vocabulary") != null ? res.optJSONObject("vocabulary").optJSONArray("relations") : null; if (items == null) return;
            String[] keys = new String[items.length()];
            String[] labels = new String[items.length()];
            for (int i = 0; i < keys.length; i++) {
                keys[i] = items.optJSONObject(i).optString("id");
                labels[i] = Labels.of(this, keys[i]);
            }
            ActionSheet.pick(this, getString(R.string.node_relation, uid, target), labels,
                    which -> call(Async.postKv(api, "/api/links",
                            "source", uid, "target", target, "relation", keys[which]), Links.reloadDone(this)));
        });
    }

    protected Button editButton() {
        Button button = Ui.button(this, getString(R.string.node_edit), false, false);
        button.setEnabled(!session.isReadOnly());
        button.setOnClickListener(v -> editor = new NodeTextEditor(this, null));
        return button;
    }

    /** Scrolls to an anchored heading or block in the current page with a brief highlight. */
    void scrollToAnchor(String id) {
        if (isFinishing() || isDestroyed() || id == null || id.isEmpty()) return;
        View target = content.findViewWithTag(MarkdownView.ANCHOR_TAG + id);
        if (target == null) {
            toast(getString(R.string.review_anchor_missing));
            return;
        }
        scroll.post(() -> {
            if (isFinishing() || isDestroyed() || !target.isAttachedToWindow()) return;
            int y = 0;
            View v = target;
            while (v != null && v != content) {
                y += v.getTop();
                android.view.ViewParent parent = v.getParent();
                if (!(parent instanceof View)) return;
                v = (View) parent;
            }
            if (v != content) return;
            scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(this, 20)));
            android.graphics.drawable.Drawable prevBg = target.getBackground();
            target.setBackground(Ui.rounded(Ui.warnSoft(this), 0, this, 6));
            target.postDelayed(() -> {
                if (!isFinishing() && !isDestroyed()) target.setBackground(prevBg);
            }, 2000);
        });
    }

    /** Scrolls to the anchored heading or block once, with a short highlight. */
    private void revealAnchor() {
        if (pendingAnchor.isEmpty()) return;
        String id = pendingAnchor;
        pendingAnchor = "";
        // The review section above the body loads on its own; let it lay out first.
        scroll.postDelayed(() -> {
            if (!isFinishing() && !isDestroyed()) scrollToAnchor(id);
        }, 450);
    }

    /** Called after an action that changes the unit (accept, send back, comment). */
    protected void changed() {
        reload();
    }

    protected void render() {
        titleView.setText(uid + " · " + Labels.of(this, unit.optString("type")));
        setSubtitle(session.projectName);
        header(this, content, unit);
        LinearLayout actions = Ui.row(this);
        content.addView(actions, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
        actions.addView(editButton(), Ui.margins(this, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) actions.getChildAt(0).getLayoutParams()).weight = 1;
        Button runs = LinkedRuns.addButton(this, actions, uid);
        runs.setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        ReviewUi.unitReview(this, content, unit); LinkedRuns.attachAutoResearch(this, content, uid, unit.optString("type"));
        factsGrid(this, content, unit);
        provenance(this, content, unit);
        body(this, content, unit);
        int beforeComments = content.getChildCount();
        ReviewUi.commentBox(this, content, unit, this::changed);
        commentsSectionAnchor = content.getChildCount() > beforeComments ? content.getChildAt(beforeComments) : null;
        metadataSections(this, content, unit);
        links(this, content, unit);
        media(this, content, unit);
        activitySection(this, content, unit);
    }

    @Override
    protected void showLoading() {
        showingContent = false;
        commentsSectionAnchor = null;
        if (scrollJumpBtn != null) scrollJumpBtn.setVisibility(View.GONE);
        if (drawerOpen) closeDrawer();
        super.showLoading();
    }

    @Override
    protected void showError(ApiException error) {
        showingContent = false;
        commentsSectionAnchor = null;
        if (scrollJumpBtn != null) scrollJumpBtn.setVisibility(View.GONE);
        if (stickyDivider != null) stickyDivider.setVisibility(View.GONE);
        if (stickyBar != null) stickyBar.setVisibility(View.GONE);
        if (drawerOpen) closeDrawer();
        super.showError(error);
    }

    private void installScrollJumpButton() {
        scrollJumpBtn = Ui.mediumLabel(this, getString(R.string.simple_scroll_to_bottom),
                12.5f, Ui.accent(this));
        scrollJumpBtn.setGravity(Gravity.CENTER);
        scrollJumpBtn.setBackground(Ui.rounded(Ui.cardColor(this), Ui.accent(this), this, 999));
        scrollJumpBtn.setElevation(Ui.dp(this, 3));
        scrollJumpBtn.setPadding(Ui.dp(this, 13), Ui.dp(this, 8), Ui.dp(this, 13), Ui.dp(this, 8));
        scrollJumpBtn.setVisibility(View.GONE);
        Ui.clickable(scrollJumpBtn, v -> {
            if (scroll == null || content == null) return;
            int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
            if (scrollJumpToTop) {
                scroll.smoothScrollTo(0, 0);
            } else {
                int targetY = commentsAnchorY(maxScroll);
                int dest = (scroll.getScrollY() < targetY - Ui.dp(this, 80))
                        ? Math.max(0, Math.min(maxScroll, targetY - Ui.dp(this, 8)))
                        : maxScroll;
                scroll.smoothScrollTo(0, dest);
            }
        });
        FrameLayout.LayoutParams fabLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        fabLp.setMargins(0, 0, Ui.dp(this, 14), Ui.dp(this, 12));
        stage.addView(scrollJumpBtn, fabLp);

        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> updateScrollJumpState());
        content.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) ->
                scroll.post(this::updateScrollJumpState));
    }

    private View findCommentsSectionAnchor() {
        if (content == null) return null;
        String commentHeading = getString(R.string.needs_comment);
        for (int i = 0; i < content.getChildCount(); i++) {
            View child = content.getChildAt(i);
            if (child instanceof LinearLayout) {
                LinearLayout row = (LinearLayout) child;
                if (row.getChildCount() > 0 && row.getChildAt(0) instanceof TextView) {
                    CharSequence text = ((TextView) row.getChildAt(0)).getText();
                    if (text != null && commentHeading.contentEquals(text)) {
                        return child;
                    }
                }
            }
        }
        return commentDraft;
    }

    private int commentsAnchorY(int maxScroll) {
        if (commentsSectionAnchor == null || content == null) return maxScroll;
        int y = 0;
        View cur = commentsSectionAnchor;
        boolean attached = false;
        while (cur != null) {
            if (cur == content) {
                attached = true;
                break;
            }
            y += cur.getTop();
            if (!(cur.getParent() instanceof View)) break;
            cur = (View) cur.getParent();
        }
        return attached ? Math.max(0, y) : maxScroll;
    }

    private void updateScrollJumpState() {
        if (scrollJumpBtn == null || scroll == null || content == null) return;
        if (!showingContent || unit == null) {
            scrollJumpBtn.setVisibility(View.GONE);
            return;
        }
        int scrollableRange = content.getHeight() - scroll.getHeight();
        if (scrollableRange <= Ui.dp(this, 120)) {
            scrollJumpBtn.setVisibility(View.GONE);
            return;
        }
        scrollJumpBtn.setVisibility(View.VISIBLE);
        int targetY = commentsAnchorY(scrollableRange);
        int scrollY = scroll.getScrollY();
        boolean nearBottom = scrollY >= scrollableRange - Ui.dp(this, 48);
        boolean aboveComments = scrollY < targetY - Ui.dp(this, 80);
        boolean toTop = !(aboveComments && !nearBottom) && !(scrollY <= Ui.dp(this, 24) && !nearBottom);
        if (toTop != scrollJumpToTop) {
            scrollJumpToTop = toTop;
            scrollJumpBtn.setText(scrollJumpToTop
                    ? R.string.simple_scroll_to_top
                    : R.string.simple_scroll_to_bottom);
        }
    }

    // ----------------------------------------- Compact Sticky Bottom Bar

    private void installStickyBar() {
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

    private void updateStickyBar() {
        if (stickyBar == null || stickyDivider == null) return;
        if (uid == null || uid.trim().isEmpty()) {
            stickyDivider.setVisibility(View.GONE);
            stickyBar.setVisibility(View.GONE);
            return;
        }
        stickyBar.removeAllViews();
        stickyDivider.setVisibility(View.VISIBLE);
        stickyBar.setVisibility(View.VISIBLE);

        if (session != null && !session.isReadOnly()) {
            TextView writePill = Ui.oneLine(Ui.label(this, getString(R.string.simple_action_comment_pill),
                    13.5f, ZhihuReviewCardView.zhihuMuted(this), false));
            writePill.setGravity(Gravity.CENTER_VERTICAL);
            writePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
            writePill.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
            Ui.clickable(writePill, v -> openCommentComposer(-1L, -1L, "", ""));
            LinearLayout.LayoutParams pillLp = Ui.margins(this, 0, Ui.dp(this, 40), 0, 0, 8, 0);
            pillLp.weight = 1f;
            stickyBar.addView(writePill, pillLp);
        } else {
            stickyBar.addView(new View(this), Ui.lp(0, 1, 1f));
        }

        int attachCount = collectDrawerAttachments().size();
        View attachBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_attach,
                String.valueOf(attachCount),
                ZhihuReviewCardView.zhihuMuted(this), 14f, 20,
                () -> openDrawer(DRAWER_TAB_ATTACHMENTS));
        attachBtn.setPadding(Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 6), Ui.dp(this, 6));
        attachBtn.setContentDescription(getString(R.string.simple_drawer_attachments, attachCount));
        stickyBar.addView(attachBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));

        int commentCount = countUnitComments();
        View commentBtn = ZhihuReviewCardView.iconActionFlat(this, R.drawable.ic_zhihu_comment,
                getString(R.string.simple_action_comment, commentCount),
                ZhihuReviewCardView.zhihuMuted(this), 14f, 21,
                () -> openDrawer(DRAWER_TAB_COMMENTS));
        commentBtn.setPadding(Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
        commentBtn.setContentDescription(getString(R.string.simple_drawer_comments, commentCount));
        stickyBar.addView(commentBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 40)));
    }

    private int countUnitComments() {
        JSONArray comments = unit == null ? null : unit.optJSONArray("comments");
        if (comments == null) return 0;
        int n = 0;
        for (int i = 0; i < comments.length(); i++) {
            if (comments.optJSONObject(i) != null) n++;
        }
        return n;
    }

    // --------------------- 80%-Default Draggable Bottom-Sheet Drawer (Comments + Attachments)

    private void installBottomSheetDrawer() {
        drawerScrim = new View(this);
        drawerScrim.setBackgroundColor(0x66000000);
        drawerScrim.setVisibility(View.GONE);
        drawerScrim.setAlpha(0f);
        drawerScrim.setOnClickListener(Async.click(this::closeDrawer));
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

        LinearLayout dragHead = Ui.column(this);
        dragHead.setGravity(Gravity.CENTER_HORIZONTAL);
        dragHead.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 8));

        View handle = new View(this);
        handle.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(ZhihuReviewCardView.zhihuMuted(this), 110), 0, this, 999));
        dragHead.addView(handle, Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 4), 0, 0, 0, 10));

        drawerHeaderTabs = Ui.row(this);
        drawerHeaderTabs.setGravity(Gravity.CENTER_VERTICAL);
        dragHead.addView(drawerHeaderTabs, Ui.lp(Ui.MATCH, Ui.WRAP));

        dragHead.setOnTouchListener((v, ev) -> handleDrawerDrag(ev));
        drawerSheet.addView(dragHead, Ui.lp(Ui.MATCH, Ui.WRAP));
        drawerSheet.addView(Ui.divider(this));

        drawerScroll = new ScrollView(this);
        drawerScroll.setFillViewport(true);
        drawerBody = Ui.column(this);
        drawerScroll.addView(drawerBody, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        drawerSheet.addView(drawerScroll, Ui.lp(Ui.MATCH, 0, 1f));

        drawerFooter = Ui.column(this);
        drawerSheet.addView(drawerFooter, Ui.lp(Ui.MATCH, Ui.WRAP));

        FrameLayout.LayoutParams sheetLp = new FrameLayout.LayoutParams(Ui.MATCH, Ui.dp(this, 420), Gravity.BOTTOM);
        stage.addView(drawerSheet, sheetLp);
    }

    private int drawerStageHeightPx() {
        return stage != null && stage.getHeight() > 0
                ? stage.getHeight()
                : getResources().getDisplayMetrics().heightPixels;
    }

    private int drawerDefaultHeightPx() {
        return drawerFullHeightPx();
    }

    private int drawerFullHeightPx() {
        return Math.max(Ui.dp(this, 420), Math.round(drawerStageHeightPx() * 0.96f));
    }

    private boolean handleDrawerDrag(MotionEvent ev) {
        if (drawerSheet == null) return false;
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) drawerSheet.getLayoutParams();
        int stageH = drawerStageHeightPx();
        int defaultH = drawerDefaultHeightPx();
        int fullH = drawerFullHeightPx();
        int dismissH = Math.min(Math.round(stageH * 0.55f), Math.round(defaultH * 0.72f));
        switch (ev.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                drawerDragStartRawY = ev.getRawY();
                drawerDragStartHeight = lp.height;
                return true;
            case MotionEvent.ACTION_MOVE: {
                int deltaUp = Math.round(drawerDragStartRawY - ev.getRawY());
                int nextH = Math.max(Ui.dp(this, 140), Math.min(fullH, drawerDragStartHeight + deltaUp));
                lp.height = nextH;
                drawerSheet.setLayoutParams(lp);
                return true;
            }
            case MotionEvent.ACTION_UP:
            case MotionEvent.ACTION_CANCEL: {
                int curH = lp.height;
                if (curH < dismissH) {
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
        ValueAnimator anim = ValueAnimator.ofInt(lp.height, targetHeight);
        anim.setDuration(190);
        anim.setInterpolator(new DecelerateInterpolator());
        anim.addUpdateListener(a -> {
            lp.height = (Integer) a.getAnimatedValue();
            drawerSheet.setLayoutParams(lp);
        });
        anim.start();
    }

    void openDrawer(int tab) {
        if (drawerSheet == null || drawerScrim == null || unit == null) return;
        drawerTab = tab;
        drawerOpen = true;
        drawerFullExpanded = false;
        int defaultH = drawerDefaultHeightPx();
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) drawerSheet.getLayoutParams();
        lp.height = defaultH;
        drawerSheet.setLayoutParams(lp);
        paintDrawerContents();

        drawerScrim.setVisibility(View.VISIBLE);
        drawerScrim.animate().cancel();
        drawerScrim.animate().alpha(1f).setDuration(180).start();

        drawerSheet.setVisibility(View.VISIBLE);
        drawerSheet.animate().cancel();
        drawerSheet.setTranslationY(defaultH);
        drawerSheet.animate()
                .translationY(0f)
                .setDuration(220)
                .setInterpolator(new DecelerateInterpolator())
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
        int h = drawerSheet.getHeight() > 0 ? drawerSheet.getHeight() : drawerDefaultHeightPx();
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
        JSONArray comments = unit == null ? null : unit.optJSONArray("comments");
        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(comments, commentSortMode);
        List<DrawerAttachment> attachments = collectDrawerAttachments();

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
            drawerHeaderTabs.addView(buildDrawerCommentSortToggle(), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }

        TextView closeBtn = Ui.label(this, "×", 18f, ZhihuReviewCardView.zhihuMuted(this), false);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        closeBtn.setContentDescription(getString(R.string.cancel));
        Ui.clickable(closeBtn, v -> closeDrawer());
        drawerHeaderTabs.addView(closeBtn, Ui.lp(Ui.dp(this, 28), Ui.dp(this, 28)));

        drawerBody.removeAllViews();
        drawerFooter.removeAllViews();

        if (drawerTab == DRAWER_TAB_COMMENTS) {
            paintDrawerComments(grouped);
            if (session != null && !session.isReadOnly() && uid != null && !uid.isEmpty()) {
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
                Ui.clickable(inputPill, v -> openCommentComposer(-1L, -1L, "", ""));
                inputRow.addView(inputPill, Ui.lp(Ui.MATCH, Ui.dp(this, 36)));
                drawerFooter.addView(inputRow, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        } else {
            drawerBody.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
            drawerBody.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 20));
            if (attachments.isEmpty()) {
                TextView empty = Ui.label(this, getString(R.string.simple_drawer_no_attachments),
                        13.5f, ZhihuReviewCardView.zhihuMuted(this), false);
                empty.setGravity(Gravity.CENTER);
                empty.setPadding(0, Ui.dp(this, 32), 0, Ui.dp(this, 32));
                drawerBody.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            } else {
                appendDrawerAttachmentRows(drawerBody, attachments);
            }
            if (session != null && !session.isReadOnly()) {
                drawerFooter.addView(Ui.divider(this));
                LinearLayout addBar = Ui.row(this);
                addBar.setGravity(Gravity.CENTER);
                addBar.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
                addBar.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 14), Ui.dp(this, 10));
                TextView addPill = Ui.oneLine(Ui.mediumLabel(this, "+ " + getString(R.string.ni_add_media),
                        13.5f, ZhihuReviewCardView.zhihuBlue(this)));
                addPill.setGravity(Gravity.CENTER);
                addPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(this), 0, this, 999));
                addPill.setPadding(Ui.dp(this, 16), 0, Ui.dp(this, 16), 0);
                Ui.clickable(addPill, v -> NodeAttachments.add(this));
                addBar.addView(addPill, Ui.lp(Ui.MATCH, Ui.dp(this, 36)));
                drawerFooter.addView(addBar, Ui.lp(Ui.MATCH, Ui.WRAP));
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

    private View buildDrawerCommentSortToggle() {
        LinearLayout box = Ui.row(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        box.setPadding(Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f), Ui.dp(this, 2.5f));
        box.addView(drawerSortOption(R.string.ui_mode_default,
                commentSortMode == SimpleCommentModel.SortMode.DEFAULT,
                () -> applyGlobalSortMode(SimpleCommentModel.SortMode.DEFAULT)));
        box.addView(drawerSortOption(R.string.simple_comment_sort_latest,
                commentSortMode == SimpleCommentModel.SortMode.LATEST,
                () -> applyGlobalSortMode(SimpleCommentModel.SortMode.LATEST)));
        return box;
    }

    private void applyGlobalSortMode(SimpleCommentModel.SortMode nextMode) {
        if (commentSortMode == nextMode) return;
        commentSortMode = nextMode;
        UiModeStore.setContentSortMode(this, nextMode);
        if (showingContent && unit != null) {
            int savedScrollY = scroll.getScrollY();
            content.removeAllViews();
            render();
            scroll.post(() -> scroll.scrollTo(0, savedScrollY));
        }
        if (drawerOpen) {
            paintDrawerContents();
        }
    }

    private View drawerSortOption(int labelRes, boolean active, Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.label(this, getString(labelRes), 11.5f,
                active ? ZhihuReviewCardView.zhihuTitle(this) : ZhihuReviewCardView.zhihuMuted(this),
                active));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(this, 10), Ui.dp(this, 3.5f), Ui.dp(this, 10), Ui.dp(this, 3.5f));
        btn.setBackground(active ? Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), 0, this, 999) : null);
        Ui.clickable(btn, Async.click(onTap));
        return btn;
    }

    private void paintDrawerComments(SimpleCommentModel.GroupedComments grouped) {
        drawerBody.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(this));
        drawerBody.setPadding(Ui.dp(this, 16), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 20));
        if (grouped.isEmpty()) {
            TextView empty = Ui.label(this, getString(R.string.ni_comment_empty),
                    13.5f, ZhihuReviewCardView.zhihuMuted(this), false);
            empty.setGravity(Gravity.CENTER);
            empty.setPadding(0, Ui.dp(this, 32), 0, Ui.dp(this, 32));
            drawerBody.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }
        List<SimpleCommentModel.CommentThread> allThreads = new ArrayList<>(
                grouped.activeThreads.size() + grouped.resolvedThreads.size());
        allThreads.addAll(grouped.activeThreads);
        allThreads.addAll(grouped.resolvedThreads);
        for (int i = 0; i < allThreads.size(); i++) {
            SimpleCommentModel.CommentThread thread = allThreads.get(i);
            View tv = buildDrawerCommentThread(thread);
            if (thread.isResolvedThread()) tv.setAlpha(0.86f);
            drawerBody.addView(tv);
            if (i < allThreads.size() - 1) {
                drawerBody.addView(Ui.divider(this),
                        Ui.margins(this, Ui.MATCH, Ui.hairline(this), 38, 10, 0, 10));
            }
        }
    }

    private View buildDrawerCommentThread(SimpleCommentModel.CommentThread thread) {
        LinearLayout container = Ui.column(this);
        SimpleCommentModel.CommentNode rootNode = thread.root;
        container.addView(buildDrawerCommentRow(rootNode, false, rootNode.id));

        if (!thread.replies.isEmpty()) {
            boolean collapseByDefault = thread.shouldCollapseRepliesByDefault();
            boolean expanded = expandedReplyThreads.contains(rootNode.id);
            List<SimpleCommentModel.CommentNode> shown = thread.visibleReplies(expanded);

            LinearLayout nestedBox = Ui.column(this);
            nestedBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), 0, this, 8));
            nestedBox.setPadding(Ui.dp(this, 11), Ui.dp(this, 8), Ui.dp(this, 11), Ui.dp(this, 8));

            for (int i = 0; i < shown.size(); i++) {
                nestedBox.addView(buildDrawerCommentRow(shown.get(i), true, rootNode.id));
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
                    if (expanded) expandedReplyThreads.remove(rootNode.id);
                    else expandedReplyThreads.add(rootNode.id);
                    paintDrawerContents();
                });
                nestedBox.addView(toggleReplies);
            }
            container.addView(nestedBox, Ui.margins(this, Ui.MATCH, Ui.WRAP, 36, 6, 0, 2));
        }
        return container;
    }

    private View buildDrawerCommentRow(SimpleCommentModel.CommentNode node, boolean isNested, long rootThreadId) {
        LinearLayout row = Ui.row(this); row.setGravity(Gravity.TOP);
        if (node.id > 0) row.setTag(SimpleDetailCommentsSection.COMMENT_ROW_TAG_PREFIX + node.id);
        if (highlightedCommentId > 0 && highlightedCommentId == node.id) {
            SimpleDetailCommentsSection.applyFocusHighlight(this, row, node.id);
        }

        String author = node.authorName.isEmpty()
                ? getString(node.isAgent ? R.string.label_agent : R.string.oe_unassigned)
                : node.authorName;
        boolean canMutate = session != null && !session.isReadOnly()
                && uid != null && !uid.isEmpty() && node.id > 0;
        Runnable openReply = canMutate
                ? () -> openCommentComposer(node.id, rootThreadId, author, node.body) : null;
        Runnable openActionSheet = () -> showDrawerCommentActionSheet(node, isNested, rootThreadId, author, canMutate);

        if (!isNested) {
            row.addView(ZhihuReviewCardView.monogramAvatar(this, author, 28),
                    Ui.margins(this, Ui.dp(this, 28), Ui.dp(this, 28), 0, 2, 10, 0));
        }

        LinearLayout col = Ui.column(this);
        LinearLayout meta = Ui.row(this);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        String headerLabel = (isNested && !node.replyToAuthor.isEmpty())
                ? getString(R.string.simple_comment_reply_inline, author, node.replyToAuthor)
                : author;
        meta.addView(Ui.oneLine(Ui.label(this, headerLabel, isNested ? 12.5f : 13.5f,
                node.isAgent ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuTitle(this),
                true)), Ui.lp(0, Ui.WRAP, 1));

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

        if (!node.body.isEmpty()) {
            boolean bodyExpanded = expandedLongComments.contains(node.id);
            if (node.isLong && !bodyExpanded) {
                TextView folded = Ui.label(this, MarkdownView.spannedPreview(this, node.body),
                        isNested ? 13.5f : 14.5f, ZhihuReviewCardView.zhihuBody(this), false);
                folded.setMaxLines(8);
                folded.setEllipsize(TextUtils.TruncateAt.END);
                folded.setLineSpacing(Ui.dp(this, 3), 1f);
                if (openReply != null) Ui.clickable(folded, Async.click(openReply));
                ActionSheet.bindLongPress(folded, openActionSheet);
                col.addView(folded, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));

                TextView expand = Ui.mediumLabel(this, getString(R.string.simple_comment_expand_body),
                        12.5f, ZhihuReviewCardView.zhihuBlue(this));
                expand.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2));
                Ui.clickable(expand, v -> {
                    expandedLongComments.add(node.id);
                    paintDrawerContents();
                });
                col.addView(expand, Ui.lp(Ui.WRAP, Ui.WRAP));
            } else {
                LinearLayout md = MarkdownView.render(this, node.body,
                        Links.opener(this),
                        node.hasMedia() ? null : (href, caption, target) -> loadMarkdownImage(this, href, caption, target));
                prepareDrawerMarkdownInteractions(md, openReply, openActionSheet);
                col.addView(md, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
                if (node.isLong) {
                    TextView collapse = Ui.mediumLabel(this, getString(R.string.review_collapse),
                            12.5f, ZhihuReviewCardView.zhihuBlue(this));
                    collapse.setPadding(0, Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2));
                    Ui.clickable(collapse, v -> {
                        expandedLongComments.remove(node.id);
                        paintDrawerContents();
                    });
                    col.addView(collapse, Ui.lp(Ui.WRAP, Ui.WRAP));
                }
            }
        }

        if (node.hasMedia()) {
            col.addView(buildDrawerCommentMediaStrip(node.media, author),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        }

        LinearLayout commentActions = Ui.row(this);
        commentActions.setGravity(Gravity.CENTER_VERTICAL);
        String ago = Fmt.ago(this, node.createdAt);
        if (!ago.isEmpty()) {
            commentActions.addView(Ui.label(this, ago, 11.5f, ZhihuReviewCardView.zhihuMuted(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 14, 0));
        }
        if (canMutate) {
            TextView replyBtn = Ui.mediumLabel(this, getString(R.string.notify_tag_reply),
                    12f, ZhihuReviewCardView.zhihuMuted(this));
            replyBtn.setPadding(Ui.dp(this, 2), Ui.dp(this, 3), Ui.dp(this, 12), Ui.dp(this, 3));
            Ui.clickable(replyBtn, Async.click(openReply));
            commentActions.addView(replyBtn);

            if (!isNested && !node.isAgent) {
                TextView resolveBtn = Ui.mediumLabel(this,
                        getString(node.resolved ? R.string.simple_comment_reopen : R.string.simple_comment_resolve),
                        12f, node.resolved ? ZhihuReviewCardView.zhihuMuted(this) : Ui.ok(this));
                resolveBtn.setPadding(Ui.dp(this, 2), Ui.dp(this, 3), Ui.dp(this, 10), Ui.dp(this, 3));
                Ui.clickable(resolveBtn, v -> toggleDrawerCommentResolve(node.id, !node.resolved));
                commentActions.addView(resolveBtn);
            }
        }
        col.addView(commentActions, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));

        row.addView(col, Ui.lp(0, Ui.WRAP, 1));
        if (openReply != null) Ui.clickable(row, Async.click(openReply));
        ActionSheet.bindLongPress(row, openActionSheet);
        return row;
    }

    private void prepareDrawerMarkdownInteractions(View view, Runnable onTap, Runnable onLongPress) {
        if (view instanceof TextView) {
            TextView tv = (TextView) view;
            tv.setTextIsSelectable(false);
            CharSequence cs = tv.getText();
            boolean hasClickableLinks = cs instanceof Spanned
                    && ((Spanned) cs).getSpans(0, cs.length(), ClickableSpan.class).length > 0;
            if (!hasClickableLinks) {
                tv.setMovementMethod(null);
                if (onTap != null) Ui.clickable(tv, Async.click(onTap));
            }
            ActionSheet.bindLongPress(tv, onLongPress);
        } else if (view instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) view;
            for (int i = 0; i < vg.getChildCount(); i++) {
                prepareDrawerMarkdownInteractions(vg.getChildAt(i), onTap, onLongPress);
            }
        }
    }

    private View buildDrawerCommentMediaStrip(List<SimpleFeedModel.MediaRef> media, String fallbackCaption) {
        HorizontalScrollView scroller = new HorizontalScrollView(this);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        String projScope = session == null ? "" : session.projectId;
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
                    Images.load(this, api, session, Links.absolute(this, ref.posterUrl), 320, iv);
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
                Images.load(this, api, session, Links.absolute(this, ref.url), 320, iv);
            }

            Ui.clickable(tile, v -> ZhihuReviewCardView.openMediaPreview(
                    this, media, idx, fallbackCaption, projScope));
            row.addView(tile, Ui.margins(this, w, h, 0, 0, 6, 0));
        }
        scroller.addView(row);
        return scroller;
    }

    private void showDrawerCommentActionSheet(
            SimpleCommentModel.CommentNode node,
            boolean isNested,
            long rootThreadId,
            String author,
            boolean canMutate) {
        ActionSheet.Builder sheet = ActionSheet.with(this).title(author);
        String preview = SimpleFeedModel.foldExcerpt(node.body, 80);
        if (!preview.isEmpty()) sheet.subtitle(preview);
        if (canMutate) {
            sheet.add(ActionSheet.Item.of(
                    "reply",
                    getString(R.string.simple_comment_reply_to, author),
                    R.drawable.ic_web_reply,
                    1,
                    () -> openCommentComposer(node.id, rootThreadId, author, node.body)));
        }
        if (!node.body.isEmpty()) {
            sheet.add(ActionSheet.Item.of(
                    "copy",
                    getString(R.string.simple_comment_copy),
                    R.drawable.ic_web_copy,
                    1,
                    ActionSheet.copyAction(this, "comment", node.body, getString(R.string.simple_comment_copied))));
        }
        if (canMutate && !isNested && !node.isAgent) {
            sheet.add(ActionSheet.Item.of(
                    "resolve",
                    getString(node.resolved
                            ? R.string.simple_comment_mark_reopen
                            : R.string.simple_comment_mark_resolved),
                    node.resolved ? R.drawable.ic_web_undo : R.drawable.ic_web_decision,
                    2,
                    () -> toggleDrawerCommentResolve(node.id, !node.resolved)));
        }
        sheet.show();
    }

    private void toggleDrawerCommentResolve(long commentId, boolean resolved) {
        if (uid == null || uid.isEmpty() || commentId <= 0) return;
        // Optimistic instant local UI update, synced asynchronously to server
        mutateLocalDrawerCommentResolved(commentId, resolved);
        paintDrawerContents();
        Async.run(this,
                Async.postKv(api, "/api/units/" + ArkClient.enc(uid) + "/comments/" + commentId + "/resolve",
                        "resolved", resolved),
                ok -> {
                    ArkClient.clearReadCache();
                    SimpleFeedCache.markStale();
                    BadgeStore.get().invalidate();
                },
                err -> {
                    mutateLocalDrawerCommentResolved(commentId, !resolved);
                    paintDrawerContents();
                    toastError(err);
                });
    }

    private void mutateLocalDrawerCommentResolved(long commentId, boolean resolved) {
        JSONArray arr = unit != null ? unit.optJSONArray("comments") : null;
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

    // ----------------------------- Drawer Attachment Parsing & Rows

    private static final class DrawerAttachment {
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

        DrawerAttachment(
                long id, String absUrl, String cleanFileName, String displayTitle,
                String downloadCaption, String mediaRef, String resolvedKind,
                String ext, String posterUrl, boolean isImage, boolean isVideo,
                long createdAtMs, int order) {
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
            return sb.toString();
        }
    }

    private List<DrawerAttachment> collectDrawerAttachments() {
        List<DrawerAttachment> out = new ArrayList<>();
        JSONArray media = unit == null ? null : unit.optJSONArray("media");
        if (media == null || media.length() == 0) return out;
        for (int i = 0; i < media.length(); i++) {
            DrawerAttachment info = parseDrawerAttachment(media.optJSONObject(i), i);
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

    private DrawerAttachment parseDrawerAttachment(JSONObject item, int order) {
        if (item == null) return null;
        long id = item.optLong("id", 0L);
        String rawField = safeTrim(item.optString("raw_url", ""));
        String urlField = safeTrim(item.optString("url", ""));
        if (urlField.isEmpty()) urlField = safeTrim(item.optString("src", ""));
        if (urlField.isEmpty()) urlField = safeTrim(item.optString("href", ""));
        String candidateUrl = !rawField.isEmpty() ? rawField
                : (!urlField.isEmpty() ? urlField : (id > 0 ? "/api/media/" + id + "/raw" : ""));
        if (candidateUrl.isEmpty()) return null;
        String absUrl = Links.absolute(this, candidateUrl);
        if (absUrl.isEmpty()) return null;

        String kind = safeTrim(item.optString("kind", ""));
        String previewKind = safeTrim(item.optString("preview_kind", ""));
        String mime = safeTrim(item.optString("mime", ""));
        if (mime.isEmpty()) mime = safeTrim(item.optString("mime_type", ""));
        if (mime.isEmpty()) mime = safeTrim(item.optString("content_type", ""));
        String caption = safeTrim(item.optString("caption", ""));
        if (caption.isEmpty()) caption = safeTrim(item.optString("title", ""));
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
        String posterUrl = safeTrim(item.optString("poster_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safeTrim(item.optString("thumbnail_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safeTrim(item.optString("thumb_url", ""));

        String createdRaw = safeTrim(item.optString("created_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safeTrim(item.optString("uploaded_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safeTrim(item.optString("updated_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safeTrim(item.optString("at", ""));
        long createdAtMs = SimpleFeedModel.parseTimestampMs(createdRaw);

        return new DrawerAttachment(id, absUrl, cleanFileName, displayTitle, downloadCaption,
                mediaRef, resolvedKind, ext, posterUrl, isImage, isVideo, createdAtMs, order);
    }

    private static String extractCleanAttachmentFileName(JSONObject item, String urlField, String rawField) {
        String direct = safeTrim(item.optString("filename", ""));
        if (direct.isEmpty()) direct = safeTrim(item.optString("name", ""));
        if (!direct.isEmpty()) return MediaDownload.stripUuidPrefix(direct);
        String tail = decodedUrlTail(urlField);
        if (tail.isEmpty()) tail = decodedUrlTail(rawField);
        return tail.isEmpty() ? "" : MediaDownload.stripUuidPrefix(tail);
    }

    private static String decodedUrlTail(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        String cleanStr = url.trim();
        int q = cleanStr.indexOf('?');
        if (q >= 0) cleanStr = cleanStr.substring(0, q);
        int h = cleanStr.indexOf('#');
        if (h >= 0) cleanStr = cleanStr.substring(0, h);
        int slash = cleanStr.lastIndexOf('/');
        String tail = slash >= 0 && slash + 1 < cleanStr.length() ? cleanStr.substring(slash + 1) : cleanStr;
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

    private void appendDrawerAttachmentRows(LinearLayout section, List<DrawerAttachment> attachments) {
        for (int i = 0; i < attachments.size(); i++) {
            final DrawerAttachment info = attachments.get(i);
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(this), Ui.border(this), this, 10));
            row.setPadding(Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));

            FrameLayout thumbBox = new FrameLayout(this);
            thumbBox.setClipToOutline(true);
            if (info.isImage) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Images.load(this, api, session, info.absUrl, 240, thumb);
            } else if (info.isVideo) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 6));
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setBackground(ZhihuReviewCardView.videoTileGradient(this));
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                String poster = !info.posterUrl.isEmpty() ? info.posterUrl : Images.videoThumbUrl(info.absUrl);
                if (!poster.isEmpty()) {
                    Images.load(this, api, session, Links.absolute(this, poster), 240, thumb);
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
                            info.isImage ? "image" : "video"));
                } else {
                    FeedReadStateResolver.openNonMediaAttachment(
                            this, info.absUrl, info.displayTitle, info.downloadCaption,
                            info.resolvedKind, info.ext, session == null ? "" : session.projectId);
                }
            };
            Runnable removeRunnable = (info.id > 0 && session != null && !session.isReadOnly())
                    ? () -> NodeAttachments.remove(this, "/api/media/" + info.id, info.displayTitle)
                    : null;

            Ui.clickable(row, Async.click(openRunnable));
            MediaMenu.attach(this, row, info.absUrl, info.downloadCaption, info.resolvedKind,
                    info.mediaRef, true, openRunnable, removeRunnable);

            ImageView downloadBtn = compactActionIcon(this, R.drawable.ic_web_download,
                    ZhihuReviewCardView.zhihuBlue(this),
                    getString(R.string.media_action_download),
                    v -> MediaDownload.download(this, info.absUrl, info.downloadCaption, info.resolvedKind));
            row.addView(downloadBtn, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 36)));

            ImageView moreBtn = compactActionIcon(this, R.drawable.ic_web_more,
                    ZhihuReviewCardView.zhihuMuted(this),
                    getString(R.string.media_action_more),
                    v -> MediaMenu.show(this, new MediaMenu.Item(
                            info.absUrl, info.downloadCaption, info.resolvedKind, info.mediaRef,
                            true, openRunnable, removeRunnable)));
            row.addView(moreBtn, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 36)));

            section.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < attachments.size() - 1 ? 7 : 0));
        }
    }

    // ----------------- Zhihu-Style Bottom Comment & Reply Composer with Multi-Image Insert

    /**
     * Opens a bottom-docked Zhihu-style comment/reply composer floating right above the keyboard
     * with user avatar, 3↔7 line expand toggle, {@code @} trigger, 1–6 multi-image gallery picker
     * with removable thumbnail strip, and capsule Send button.
     */
    private void openCommentComposer(
            long replyToId,
            long rootThreadId,
            String targetAuthor,
            String targetBody) {
        if (session == null || session.isReadOnly() || uid == null || uid.isEmpty()) return;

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

        String cleanAuthor = safeTrim(targetAuthor);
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

        int inputBoxBg = Ui.isDark(this)
                ? Ui.color(this, R.color.ark_input)
                : ZhihuReviewCardView.zhihuPillBg(this);
        LinearLayout inputCard = Ui.row(this);
        inputCard.setGravity(Gravity.TOP);
        LinearLayout mentionHost = Ui.column(this);
        mentionHost.setVisibility(View.GONE);
        sheet.addView(mentionHost, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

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

        composerImageStripScroll = new HorizontalScrollView(this);
        composerImageStripScroll.setHorizontalScrollBarEnabled(false);
        composerImageStripScroll.setVisibility(View.GONE);
        composerImageStripRow = Ui.row(this);
        composerImageStripScroll.addView(composerImageStripRow,
                new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
        sheet.addView(composerImageStripScroll, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        LinearLayout toolbar = Ui.row(this);
        toolbar.setGravity(Gravity.CENTER_VERTICAL);

        final MentionPicker mentionPicker =
                MentionPicker.attach(this, input, session.projectId, mentionHost);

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
            startActivityForResult(pick, PICK_COMPOSER_IMAGES);
        });
        toolbar.addView(composerImageBtn, Ui.margins(this, Ui.dp(this, 36), Ui.dp(this, 36), 8, 0, 0, 0));

        toolbar.addView(new View(this), Ui.lp(0, 1, 1f));

        final TextView sendBtn = Ui.oneLine(Ui.label(this,
                getString(R.string.send), 14f, Color.WHITE, true));
        sendBtn.setGravity(Gravity.CENTER);
        sendBtn.setMinWidth(Ui.dp(this, 68));
        sendBtn.setPadding(Ui.dp(this, 18), 0, Ui.dp(this, 18), 0);
        toolbar.addView(sendBtn, Ui.lp(Ui.WRAP, Ui.dp(this, 34)));
        sheet.addView(toolbar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        composerStateUpdater = () -> {
            boolean hasText = !input.getText().toString().trim().isEmpty();
            boolean hasImages = !pendingComposerImages.isEmpty();
            boolean canSend = !composerSending && (hasText || hasImages);
            sendBtn.setEnabled(canSend);
            int blue = Ui.primaryBtn(this);
            if (composerSending) {
                sendBtn.setText(R.string.simple_comment_sending);
                sendBtn.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(blue, 145), 0, this, 999));
                sendBtn.setTextColor(Color.WHITE);
            } else {
                sendBtn.setText(R.string.send);
                if (canSend) {
                    sendBtn.setBackground(Ui.rounded(blue, 0, this, 999));
                    sendBtn.setTextColor(Color.WHITE);
                } else {
                    sendBtn.setBackground(Ui.rounded(
                            ColorUtils.setAlphaComponent(blue, Ui.isDark(this) ? 84 : 96), 0, this, 999));
                    sendBtn.setTextColor(ColorUtils.setAlphaComponent(Color.WHITE, 185));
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

        sendBtn.setOnClickListener(v -> {
            if (composerSending) return;
            final String text = input.getText().toString().trim();
            final List<Uri> pickedUris = new ArrayList<>(pendingComposerImages);
            if (text.isEmpty() && pickedUris.isEmpty()) return;

            composerSending = true;
            input.setEnabled(false);
            if (composerStateUpdater != null) composerStateUpdater.run();

            Async.run(this, () -> {
                StringBuilder bodyBuilder = new StringBuilder(text);
                for (Uri uri : pickedUris) {
                    String mdImage = uploadComposerImage(uri);
                    if (!mdImage.isEmpty()) {
                        if (bodyBuilder.length() > 0) bodyBuilder.append('\n');
                        bodyBuilder.append(mdImage);
                    }
                }
                String finalBody = bodyBuilder.toString().trim();
                if (finalBody.isEmpty()) {
                    throw new IOException(getString(R.string.needs_reason_required));
                }
                JSONObject payload = replyToId > 0
                        ? SimpleCommentModel.buildReplyPayload(replyToId, finalBody)
                        : new JSONObject().put("body", finalBody).put("kind", "comment");
                if (payload == null) {
                    throw new IOException(getString(R.string.needs_reason_required));
                }
                return api.post("/api/units/" + ArkClient.enc(uid) + "/comments", payload);
            }, ok -> {
                composerSending = false;
                pendingComposerImages.clear();
                if (activeComposerDialog == dialog) {
                    dialog.dismiss();
                }
                if (replyToId > 0) {
                    long expandId = rootThreadId > 0 ? rootThreadId : replyToId;
                    if (expandId > 0) expandedReplyThreads.add(expandId);
                }
                ArkClient.clearReadCache();
                SimpleFeedCache.markStale();
                BadgeStore.get().invalidate();
                if (replyToId > 0) {
                    toast(getString(R.string.home_reply_sent));
                } else {
                    toast(getString(R.string.needs_commented, uid));
                }
                changed();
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
            }, Async.ignoreErr());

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

    private String uploadComposerImage(Uri uri) throws Exception {
        String rawMime = getContentResolver().getType(uri);
        String mime = (rawMime == null || rawMime.trim().isEmpty())
                ? "image/jpeg" : rawMime.trim().toLowerCase(Locale.ROOT);
        String fileName = UnitImageUpload.fileName(this, uri, mime);
        long fileSize = queryUriSize(uri);
        boolean compressible = mime.matches("image/(png|jpe?g|webp)");

        JSONObject res = (fileSize > MAX_RAW_IMAGE_BYTES && compressible)
                ? uploadCompressedJpeg(uri, fileName)
                : UnitImageUpload.upload(this, uid, uri, mime, fileName);
        int mediaId = res.optInt("id",
                res.optJSONObject("media") != null ? res.optJSONObject("media").optInt("id", 0) : 0);
        if (mediaId <= 0) {
            throw new IOException(getString(R.string.session_attach_invalid));
        }
        String alt = ProjectMessageImages.alt(fileName);
        return "![" + alt + "](/api/media/" + mediaId + "/raw)";
    }

    private long queryUriSize(Uri uri) {
        try (Cursor c = getContentResolver().query(uri, new String[]{OpenableColumns.SIZE}, null, null, null)) {
            if (c != null && c.moveToFirst() && !c.isNull(0)) return c.getLong(0);
        } catch (Exception ignored) {}
        return 0L;
    }

    private JSONObject uploadCompressedJpeg(Uri uri, String name) throws Exception {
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
                    .put("data", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP))
                    .put("unit", uid);
            return api.post("/api/media/upload", payload);
        } finally {
            outBmp.recycle();
            source.recycle();
        }
    }

    private static String safeTrim(String v) {
        return v == null ? "" : v.trim();
    }

    // ------------------------------------------------------- shared sections

    /** Desktop `.drawer-identity` + `.read-title` top header. */
    static void header(BaseActivity a, LinearLayout content, JSONObject unit) {
        HorizontalScrollView idStrip = new HorizontalScrollView(a);
        idStrip.setHorizontalScrollBarEnabled(false);
        LinearLayout identity = Ui.row(a);
        String type = unit.optString("type", "");
        identity.addView(Ui.chip(a, Labels.of(a, type), Ui.typeColor(a, type), Ui.typeSoft(a, type)));
        String uid = unit.optString("uid", "");
        if (!uid.isEmpty()) {
            TextView uidChip = Ui.chip(a, uid, Ui.muted(a), Ui.codeBg(a));
            uidChip.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
            ActionSheet.bindLongPress(uidChip, () -> NodeMenu.show(a, uidChip, unit, false));
            identity.addView(uidChip);
        }
        String status = unit.optString("status", "");
        if (!status.isEmpty()) {
            identity.addView(Ui.chip(a, "● " + TasksPage.statusLabel(a, status),
                    Ui.statusColor(a, status), Ui.statusSoft(a, status)));
        }
        String importance = unit.optString("importance", "");
        if (!importance.isEmpty() && !"normal".equalsIgnoreCase(importance) && !"medium".equalsIgnoreCase(importance)) {
            identity.addView(Ui.chip(a, importance.toUpperCase(Locale.ROOT),
                    Ui.importanceColor(a, importance), Ui.importanceSoft(a, importance)));
        }
        ActionSheet.bindLongPress(identity, () -> NodeMenu.show(a, identity, unit, false));
        idStrip.addView(identity);
        content.addView(idStrip, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView title = Ui.label(a, unit.optString("title"), 19, Ui.text(a), true);
        title.setLetterSpacing(-0.015f);
        title.setLineSpacing(0, 1.26f);
        title.setTextIsSelectable(true);
        ActionSheet.bindLongPress(title, () -> NodeMenu.show(a, title, unit, false));
        content.addView(title, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        // Full-width wrapping metadata strip (round, edit count, last updated time) so large fonts never truncate
        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(unit, null, null, null, "");
        FlowLayout metaFlow = new FlowLayout(a, 6, 5);
        int pillBg = Ui.codeBg(a);
        int muted = Ui.muted(a);
        if (meta.round > 0) {
            String roundText = meta.round > 1
                    ? a.getString(R.string.article_meta_round_revision, meta.round)
                    : a.getString(R.string.review_round, meta.round);
            if (!meta.roundOutcome.isEmpty()) {
                String outLabel = ReviewUi.outcome(a, meta.roundOutcome);
                if (!outLabel.isEmpty()) roundText = roundText + " · " + outLabel;
            }
            metaFlow.addView(Ui.chip(a, roundText, Ui.accent(a), Ui.accentSoft(a)));
        }
        if (meta.editCount > 0) {
            metaFlow.addView(Ui.chip(a, a.getString(R.string.article_meta_edits, meta.editCount), muted, pillBg));
        }
        String updatedClock = Fmt.agoWithClock(a, meta.updatedAt);
        if (!updatedClock.isEmpty()) {
            metaFlow.addView(Ui.chip(a, a.getString(R.string.article_meta_updated, updatedClock), Ui.text(a), pillBg));
        }
        if (metaFlow.getChildCount() > 0) {
            content.addView(metaFlow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }
    }

    /** Desktop `.read-facts` 2-column (phone) / 3-column (tablet) compact attribute grid. */
    static void factsGrid(BaseActivity a, LinearLayout content, JSONObject unit) {
        List<String[]> facts = new ArrayList<>();
        String type = Labels.of(a, unit.optString("type"));
        if (!type.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_type), type});
        String status = unit.optString("status", "");
        if (!status.isEmpty()) facts.add(new String[]{a.getString(R.string.run_status), TasksPage.statusLabel(a, status)});
        String importance = unit.optString("importance", "");
        if (!importance.isEmpty()) {
            facts.add(new String[]{a.getString(R.string.ni_fact_importance), importance.toUpperCase(Locale.ROOT)});
        }
        String owner = ResearchModel.text(unit, "assignee");
        if (!owner.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_assignee), owner});
        String start = clean(unit.optString("start_at"));
        if (!start.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_start), start});
        String end = clean(unit.optString("end_at"));
        if (!end.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_end), end});
        String updated = Fmt.agoWithClock(a, unit.optString("updated_at"));
        if (!updated.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_updated), updated});
        if (facts.isEmpty()) return;

        int cols = a.getResources().getConfiguration().screenWidthDp >= 520 ? 3 : 2;
        LinearLayout grid = Ui.column(a);
        for (int i = 0; i < facts.size(); i += cols) {
            LinearLayout row = Ui.row(a);
            for (int c = 0; c < cols; c++) {
                int idx = i + c;
                if (idx < facts.size()) {
                    String[] pair = facts.get(idx);
                    LinearLayout cell = Ui.column(a);
                    cell.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
                    cell.setPadding(Ui.dp(a, 9), Ui.dp(a, 6), Ui.dp(a, 9), Ui.dp(a, 6));
                    TextView label = Ui.label(a, pair[0].toUpperCase(Locale.ROOT), 10, Ui.muted(a), true);
                    label.setLetterSpacing(0.06f);
                    cell.addView(label);
                    TextView val = Ui.label(a, pair[1], 12.5f, Ui.text(a), true);
                    val.setMaxLines(2);
                    val.setEllipsize(TextUtils.TruncateAt.END);
                    val.setPadding(0, Ui.dp(a, 2), 0, 0);
                    cell.addView(val);
                    LinearLayout.LayoutParams lp = Ui.lp(0, Ui.WRAP, 1);
                    lp.setMargins(c == 0 ? 0 : Ui.dp(a, 6), Ui.dp(a, 3), 0, Ui.dp(a, 3));
                    row.addView(cell, lp);
                } else {
                    LinearLayout.LayoutParams spacer = Ui.lp(0, 1, 1);
                    spacer.setMargins(c == 0 ? 0 : Ui.dp(a, 6), 0, 0, 0);
                    row.addView(new View(a), spacer);
                }
            }
            grid.addView(row);
        }
        content.addView(grid, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
    }

    static void provenance(BaseActivity a, LinearLayout content, JSONObject unit) {
        String source = ResearchModel.text(unit, "source_title"), ref = ResearchModel.text(unit, "source_ref");
        if (!source.isEmpty() || !ref.isEmpty()) {
            LinearLayout card = Ui.card(a);
            card.addView(HomePulse.caption(a, R.string.label_source));
            if (!source.isEmpty()) card.addView(Ui.label(a, source, 13.5f, Ui.text(a), true));
            if (!ref.isEmpty()) {
                TextView p = Ui.label(a, ref, 11.5f, Ui.muted(a), false);
                p.setTypeface(Typeface.MONOSPACE);
                p.setTextIsSelectable(true);
                card.addView(p, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 2));
            }
            card.addView(Ui.small(a, ResearchModel.text(unit, "origin") + "  ·  " + Fmt.ago(a, unit.optString("created_at"))));
            content.addView(card);
        }
        NodeProvenance.display(a, content, unit.optJSONObject("meta"));
    }

    /** Desktop `.read-markers`, `.read-tags`, and `.inspector-topics` below body & comments. */
    static void metadataSections(BaseActivity a, LinearLayout content, JSONObject unit) {
        // Markers
        boolean hasMarkers = false;
        JSONArray allTags = unit.optJSONArray("tags");
        List<String> plainTags = new ArrayList<>();
        for (int i = 0; allTags != null && i < allTags.length(); i++) {
            String tag = allTags.optString(i);
            if (tag.startsWith("marker:")) hasMarkers = true;
            else if (!tag.startsWith("type:") && !tag.startsWith("status:") && !tag.startsWith("importance:") && !tag.isEmpty()) {
                plainTags.add(tag);
            }
        }
        if (hasMarkers || !a.session.isReadOnly()) {
            content.addView(sectionHeader(a, a.getString(R.string.prefs_markers), null));
            NodeMarkers.section(a, content, unit);
        }
        if (!plainTags.isEmpty()) {
            content.addView(sectionHeader(a, a.getString(R.string.ni_tags), null));
            HorizontalScrollView strip = new HorizontalScrollView(a);
            strip.setHorizontalScrollBarEnabled(false);
            LinearLayout chips = Ui.row(a);
            for (String tag : plainTags) {
                chips.addView(Ui.chip(a, "#" + tag, Ui.accent(a), Ui.accentSoft(a)));
            }
            strip.addView(chips);
            content.addView(strip, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 4));
        }
        JSONArray topics = unit.optJSONArray("topics");
        if ((topics != null && topics.length() > 0) || !a.session.isReadOnly()) {
            content.addView(sectionHeader(a, a.getString(R.string.ni_topics), null));
            NodeTopics.display(a, content, unit);
        }
    }

    private static LinearLayout sectionHeader(BaseActivity a, String title, View trailing) {
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 10), 0, Ui.dp(a, 4));
        TextView heading = Ui.label(a, title, 14, Ui.text(a), true);
        heading.setLetterSpacing(-0.01f);
        row.addView(heading, Ui.lp(0, Ui.WRAP, 1));
        if (trailing != null) row.addView(trailing);
        return row;
    }

    static String clean(String value) {
        if (value == null || value.isEmpty() || "null".equals(value)) return "";
        return value.length() > 16 ? value.substring(0, 16).replace('T', ' ') : value;
    }

    static void loadMarkdownImage(BaseActivity a, String href, String caption, ImageView target) {
        if (href == null || href.isEmpty()) return;
        String url;
        if (href.matches("media:[0-9]{1,18}")) {
            url = Links.absolute(a, "/api/media/" + href.substring(6) + "/raw");
        } else if (href.startsWith("/") || href.startsWith("http://") || href.startsWith("https://")) {
            url = Links.absolute(a, href);
        } else {
            return;
        }
        Images.load(a, a.api, a.session, url, 1024, target);
        String ref = href.matches("media:[0-9]{1,18}") ? href : MediaDownload.extractMediaRef(url);
        View host = target.getParent() instanceof View ? (View) target.getParent() : target;
        MediaMenu.attach(a, host, url, caption, "image", ref, true,
                Async.start(a, MediaActivity.intent(a, url, caption, "image")), null);
    }

    static void body(BaseActivity a, LinearLayout content, JSONObject unit) {
        String body = unit.optString("body", "");
        String uid = unit.optString("uid");
        View openReader = null;
        if (Markdown.needsWebRender(body) && !uid.isEmpty()) {
            Ui.IconButton readerBtn = Ui.iconButton(a, R.drawable.ic_web_external,
                    a.getString(R.string.rich_body), a.getString(R.string.rich_body_detail), false, false);
            readerBtn.setOnClickListener(Async.startClick(a, DocumentActivity.intent(a, uid)));
            openReader = readerBtn;
        }
        content.addView(sectionHeader(a, a.getString(R.string.body), openReader));
        if (body.trim().isEmpty()) {
            content.addView(Ui.small(a, a.getString(R.string.empty_body)));
            return;
        }
        LinearLayout bodyCard = Ui.card(a);
        bodyCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        bodyCard.addView(MarkdownView.render(a, body, Links.opener(a),
                (href, caption, target) -> loadMarkdownImage(a, href, caption, target)));
        content.addView(bodyCard);
    }

    /** Desktop `.media-list`: compact 52dp horizontal attachment rows with 48x36 thumbnails. */
    static void media(NodeActivity a, LinearLayout content, JSONObject unit) {
        JSONArray media = unit.optJSONArray("media");
        int count = media == null ? 0 : media.length();
        LinearLayout trailing = Ui.row(a);
        trailing.setGravity(Gravity.CENTER_VERTICAL);
        if (count > 1) {
            trailing.addView(a.buildDrawerCommentSortToggle(), Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        if (!a.session.isReadOnly()) {
            Ui.IconButton addBtn = Ui.iconButton(a, R.drawable.ic_web_plus,
                    a.getString(R.string.ni_add_media), a.getString(R.string.ni_add_media), false, false);
            addBtn.setOnClickListener(v -> NodeAttachments.add(a));
            trailing.addView(addBtn);
        }
        content.addView(sectionHeader(a, a.getString(R.string.media_count, count),
                trailing.getChildCount() > 0 ? trailing : null));
        if (count == 0) {
            content.addView(Ui.small(a, a.getString(R.string.ni_no_media)));
            return;
        }
        List<JSONObject> ordered = new ArrayList<>(count);
        for (int i = 0; i < count; i++) {
            JSONObject item = media.optJSONObject(i);
            if (item != null) ordered.add(item);
        }
        if (a.commentSortMode == SimpleCommentModel.SortMode.LATEST && ordered.size() > 1) {
            java.util.Collections.reverse(ordered);
            ordered.sort((x, y) -> {
                long tx = SimpleFeedModel.parseTimestampMs(x.optString("created_at",
                        x.optString("uploaded_at", x.optString("updated_at", x.optString("at", "")))));
                long ty = SimpleFeedModel.parseTimestampMs(y.optString("created_at",
                        y.optString("uploaded_at", y.optString("updated_at", y.optString("at", "")))));
                if (tx != ty && (tx > 0L || ty > 0L)) return Long.compare(ty, tx);
                long ix = x.optLong("id", 0L);
                long iy = y.optLong("id", 0L);
                if (ix != iy && (ix > 0L || iy > 0L)) return Long.compare(iy, ix);
                return 0;
            });
        }
        for (int i = 0; i < ordered.size(); i++) {
            JSONObject item = ordered.get(i);
            String raw = item.optString("raw_url", "");
            String url = raw.isEmpty() ? item.optString("url") : Links.absolute(a, raw);
            String kind = item.optString("kind", "");
            boolean image = item.optBoolean("is_image") || "image".equals(kind);
            boolean video = !image && MediaActivity.isVideo(kind, url);
            String caption = item.optString("caption", "");
            String rawUrl = item.optString("url", "");
            String displayTitle = !caption.isEmpty() ? caption : mediaFileName(rawUrl, kind, a);
            String displaySub = rawUrl.isEmpty() ? Labels.of(a, kind.isEmpty() ? "file" : kind) : rawUrl;
            String mediaAgo = Fmt.updatedAgo(a, item);
            if (!mediaAgo.isEmpty()) displaySub = displaySub + " · " + mediaAgo;

            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
            row.setPadding(Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
            row.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));

            // Compact 48x36dp desktop-style thumbnail
            ImageView thumb = new ImageView(a);
            thumb.setBackground(Ui.rounded(image ? Ui.codeBg(a) : video ? Ui.accentSoft(a) : Ui.codeBg(a), 0, a, 6));
            thumb.setClipToOutline(true);
            thumb.setContentDescription(displayTitle);
            if (image) {
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                Images.load(a, a.api, a.session, url, 240, thumb);
            } else {
                thumb.setScaleType(ImageView.ScaleType.CENTER);
                thumb.setImageResource(video ? R.drawable.ic_web_play : R.drawable.ic_web_overview);
                thumb.setColorFilter(video ? Ui.accent(a) : Ui.muted(a));
            }
            row.addView(thumb, Ui.margins(a, Ui.dp(a, 48), Ui.dp(a, 36), 0, 0, 9, 0));

            LinearLayout textCol = Ui.column(a);
            textCol.addView(Ui.oneLine(Ui.mediumLabel(a, displayTitle, 13, Ui.text(a))));
            textCol.addView(Ui.oneLine(Ui.label(a, displaySub, 11, Ui.muted(a), false)));
            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1));

            int id = item.optInt("id");
            String mediaRef = id > 0 ? "media:" + id : MediaDownload.extractMediaRef(url);
            String resolvedKind = image ? "image" : (video ? "video" : kind);
            Runnable openRunnable = () -> {
                if (image || video) {
                    a.startActivity(MediaActivity.intent(a, url, displayTitle, image ? "image" : "video"));
                } else {
                    FeedReadStateResolver.openNonMediaAttachment(a, url, displayTitle, displayTitle, resolvedKind,
                            com.masteryip.arkstudio.model.PdfRouting.extractExtensionHint(rawUrl, caption, url, item.optString("mime", "")), a.activeMediaProjectId());
                }
            };
            Runnable removeRunnable = (id > 0 && !a.session.isReadOnly())
                    ? () -> NodeAttachments.remove(a, "/api/media/" + id, caption.isEmpty() ? url : caption)
                    : null;

            Ui.clickable(row, Async.click(openRunnable));
            MediaMenu.attach(a, row, url, displayTitle, resolvedKind, mediaRef, true, openRunnable, removeRunnable);

            ImageView downloadBtn = compactActionIcon(a, R.drawable.ic_web_download, Ui.muted(a),
                    a.getString(R.string.media_action_download),
                    v -> MediaDownload.download(a, url, displayTitle, resolvedKind));
            row.addView(downloadBtn, Ui.lp(Ui.dp(a, 36), Ui.dp(a, 36)));

            ImageView moreBtn = compactActionIcon(a, R.drawable.ic_web_more, Ui.muted(a),
                    a.getString(R.string.media_action_more),
                    v -> MediaMenu.show(a, new MediaMenu.Item(
                            url, displayTitle, resolvedKind, mediaRef, true, openRunnable, removeRunnable)));
            row.addView(moreBtn, Ui.lp(Ui.dp(a, 36), Ui.dp(a, 36)));
            content.addView(row);
        }
    }

    private static String mediaFileName(String rawUrl, String kind, Context c) {
        if (rawUrl != null && !rawUrl.isEmpty()) {
            int slash = rawUrl.lastIndexOf('/');
            String tail = slash >= 0 && slash + 1 < rawUrl.length() ? rawUrl.substring(slash + 1) : rawUrl;
            int q = tail.indexOf('?');
            if (q > 0) tail = tail.substring(0, q);
            if (!tail.isEmpty()) return tail;
        }
        return Labels.of(c, kind == null || kind.isEmpty() ? "file" : kind);
    }

    private static ImageView compactActionIcon(Context c, int iconRes, int tint, String desc, View.OnClickListener click) {
        ImageView view = new ImageView(c);
        view.setImageResource(iconRes);
        view.setColorFilter(tint);
        view.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int pad = Ui.dp(c, 9);
        view.setPadding(pad, pad, pad, pad);
        view.setContentDescription(desc);
        view.setTooltipText(desc);
        Ui.clickable(view, click);
        return view;
    }

    /** Desktop `.read-links`: Outgoing / Incoming grouped single-line `.link-item` rows. */
    static void links(NodeActivity a, LinearLayout content, JSONObject unit) {
        JSONArray out = unit.optJSONArray("links_out");
        JSONArray in = unit.optJSONArray("links_in");
        int outCount = out == null ? 0 : out.length();
        int inCount = in == null ? 0 : in.length();
        int total = outCount + inCount;
        Ui.IconButton addLink = null;
        if (!a.session.isReadOnly()) {
            addLink = Ui.iconButton(a, R.drawable.ic_web_plus,
                    a.getString(R.string.node_link), a.getString(R.string.node_link), false, false);
            addLink.setOnClickListener(v -> a.startActivityForResult(NodeBrowserActivity.intent(a, WebRoutes.EDITOR)
                    .putExtra(NodeBrowserActivity.PICK_FOR, a.uid), PICK_RELATION));
        }
        content.addView(sectionHeader(a, a.getString(R.string.links_count, total), addLink));

        content.addView(Ui.label(a, a.getString(R.string.ni_outgoing), 11, Ui.muted(a), true),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 2));
        if (outCount == 0) content.addView(Ui.small(a, a.getString(R.string.ni_no_links)));
        else addLinks(a, content, out, "target", false);

        content.addView(Ui.label(a, a.getString(R.string.ni_incoming), 11, Ui.muted(a), true),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 2));
        if (inCount == 0) content.addView(Ui.small(a, a.getString(R.string.ni_no_links)));
        else addLinks(a, content, in, "source", true);
    }

    private static void addLinks(NodeActivity a, LinearLayout content, JSONArray links, String key, boolean incoming) {
        for (int i = 0; links != null && i < links.length(); i++) {
            JSONObject link = links.optJSONObject(i);
            JSONObject other = link == null ? null : link.optJSONObject(key);
            if (other == null) continue;
            String targetUid = other.optString("uid");
            String targetType = other.optString("type");
            String targetTitle = other.optString("title", targetUid);
            String relText = (incoming ? "← " : "") + Labels.of(a, link.optString("relation"));

            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
            row.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
            row.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 2));

            TextView rel = Ui.chip(a, relText, Ui.color(a, R.color.ark_link), Ui.accentSoft(a));
            rel.setPadding(Ui.dp(a, 6), Ui.dp(a, 2), Ui.dp(a, 6), Ui.dp(a, 2));
            row.addView(rel);

            TextView uidView = Ui.label(a, targetUid, 11.5f, Ui.muted(a), true);
            uidView.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
            row.addView(uidView, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

            TextView titleView = Ui.oneLine(Ui.label(a, targetTitle, 13, Ui.text(a), false));
            titleView.setEllipsize(TextUtils.TruncateAt.END);
            row.addView(titleView, Ui.lp(0, Ui.WRAP, 1));

            String otherAgo = Fmt.updatedAgo(a, other);
            if (!otherAgo.isEmpty()) {
                row.addView(Ui.oneLine(Ui.label(a, otherAgo, 10.5f, Ui.faint(a), false)),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 2, 0));
            }

            Ui.clickable(row, Async.startClick(a, "task".equals(targetType)
                    ? TaskActivity.intent(a, targetUid) : NodeActivity.intent(a, targetUid)));
            NodeMenu.attach(a, row, other);

            int id = link.optInt("id");
            if (id > 0 && !a.session.isReadOnly()) {
                ImageView unlink = compactActionIcon(a, R.drawable.ic_web_trash, Ui.danger(a),
                        a.getString(R.string.ni_unlink),
                        v -> NodeAttachments.remove(a, "/api/links/" + id,
                                (incoming ? "← " : "→ ") + targetUid + " · " + Labels.of(a, link.optString("relation"))));
                row.addView(unlink, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));
            }
            content.addView(row);
        }
    }

    static void activitySection(NodeActivity a, LinearLayout content, JSONObject unit) {
        content.addView(sectionHeader(a, a.getString(R.string.recent_activity), null));
        JSONArray activity = unit.optJSONArray("activity");
        if (activity == null || activity.length() == 0) {
            content.addView(Ui.small(a, a.getString(R.string.ni_no_activity)));
            return;
        }
        LinearLayout card = Ui.card(a);
        int shown = Math.min(12, activity.length());
        for (int i = 0; i < shown; i++) {
            JSONObject event = activity.optJSONObject(i);
            if (event == null) continue;
            if (i > 0) card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Math.max(1, Ui.dp(a, 1) / 2), 0, 5, 0, 5));
            JSONObject detail = event.optJSONObject("detail");
            String title = detail == null ? "" : clean(detail.optString("title"));
            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.TOP);
            TextView desc = Ui.label(a, clean(event.optString("actor")) + " · "
                    + Labels.of(a, event.optString("action"))
                    + (title.isEmpty() ? "" : " · " + title), 12.5f, Ui.text(a), false);
            row.addView(desc, Ui.lp(0, Ui.WRAP, 1));
            row.addView(Ui.label(a, Fmt.ago(a, event.optString("at")), 11, Ui.faint(a), false),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            card.addView(row);
        }
        content.addView(card);
    }
}
