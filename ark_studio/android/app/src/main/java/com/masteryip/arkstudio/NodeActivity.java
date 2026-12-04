package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/** Node (unit) viewer aligned with desktop Web inspector read-view layout. */
public class NodeActivity extends BaseActivity {
    static final String EXTRA_UID = "uid";
    /** A heading slug or "{#id}" of the body to scroll to (review anchors). */
    static final String EXTRA_ANCHOR = "anchor";
    protected String uid;
    protected JSONObject unit;
    private static final int PICK_RELATION = 1001;
    static final int PICK_ATTACHMENT = 1003;
    String attachmentCaption = "";
    private static final int PICK_IMAGE = 1002;
    EditText commentDraft;
    private String pendingComment = "";
    private boolean uploadingImage;
    NodeTextEditor editor;
    private NodeTextEditor.Draft restoredDraft;
    private int loadGeneration;
    private String pendingAnchor = "";

    public static Intent intent(Context c, String uid) {
        return new Intent(c, NodeActivity.class).putExtra(EXTRA_UID, uid);
    }

    public static Intent intent(Context c, String uid, String anchor) {
        return intent(c, uid).putExtra(EXTRA_ANCHOR, anchor == null ? "" : anchor);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        uid = getIntent().getStringExtra(EXTRA_UID);
        String anchor = getIntent().getStringExtra(EXTRA_ANCHOR);
        pendingAnchor = anchor == null ? "" : anchor;
        if (savedInstanceState != null) pendingComment = savedInstanceState.getString("comment", "");
        if (savedInstanceState != null) attachmentCaption = savedInstanceState.getString("attachment_caption", "");
        restoredDraft = (NodeTextEditor.Draft) getLastCustomNonConfigurationInstance();
        buildFrame(uid, true);
        ActionSheet.bindLongPress(titleView, () -> { if (unit != null) NodeMenu.show(this, titleView, unit, false); });
        addIconAction(R.drawable.ic_web_edit, getString(R.string.web_editor),
                v -> startActivity(EditorActivity.unit(this, uid)));
        addIconAction(R.drawable.ic_web_more, getString(R.string.ni_actions),
                v -> { if (unit != null) NodeMenu.show(this, v, unit, false); });
        showLoading();
        reload();
    }

    @Override
    protected void onRestart() {
        super.onRestart();
        if (ready() && uid != null && editor == null) reload();
    }

    @Override
    protected void reload() {
        int generation = ++loadGeneration;
        Async.run(this, () -> api.get("/api/units/" + com.masteryip.arkstudio.api.ArkClient.enc(uid)),
                result -> {
                    if (generation != loadGeneration) return;
                    unit = result.optJSONObject("unit");
                    doneRefreshing();
                    if (unit == null) return;
                    BadgeStore.get().markUnitOpened(session, api, "u:" + uid);
                    if (commentDraft != null) pendingComment = commentDraft.getText().toString();
                    commentDraft = null;
                    content.removeAllViews();
                    render();
                    if (commentDraft != null) commentDraft.setText(pendingComment);
                    revealAnchor();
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
        } else if (requestCode == PICK_IMAGE && data.getData() != null) {
            Uri image = data.getData();
            uploadingImage = true;
            toast(getString(R.string.node_uploading));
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
        if (uploadingImage) toast(getString(R.string.node_uploading));
        return !uploadingImage;
    }

    private void chooseRelation(String target) {
        if (target == null || target.isEmpty()) return;
        call(() -> api.get("/api/bootstrap").getJSONObject("vocabulary").getJSONArray("relations"), items -> {
            String[] keys = new String[items.length()];
            String[] labels = new String[items.length()];
            for (int i = 0; i < keys.length; i++) {
                keys[i] = items.optJSONObject(i).optString("id");
                labels[i] = Labels.of(this, keys[i]);
            }
            new ArkDialogs.Platform(this).setTitle(getString(R.string.node_relation, uid, target))
                    .setItems(labels, (d, which) -> call(() -> api.post("/api/links", new JSONObject()
                            .put("source", uid).put("target", target).put("relation", keys[which])), result -> reload()))
                    .setNegativeButton(R.string.cancel, null).show();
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
        if (id == null || id.isEmpty()) return;
        View target = content.findViewWithTag(MarkdownView.ANCHOR_TAG + id);
        if (target == null) {
            toast(getString(R.string.review_anchor_missing));
            return;
        }
        scroll.post(() -> {
            int y = 0;
            for (View v = target; v != null && v != content; v = (View) v.getParent()) y += v.getTop();
            scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(this, 20)));
            android.graphics.drawable.Drawable prevBg = target.getBackground();
            target.setBackground(Ui.rounded(Ui.warnSoft(this), 0, this, 6));
            target.postDelayed(() -> target.setBackground(prevBg), 2000);
        });
    }

    /** Scrolls to the anchored heading or block once, with a short highlight. */
    private void revealAnchor() {
        if (pendingAnchor.isEmpty()) return;
        String id = pendingAnchor;
        pendingAnchor = "";
        // The review section above the body loads on its own; let it lay out first.
        scroll.postDelayed(() -> scrollToAnchor(id), 450);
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
        ReviewUi.unitReview(this, content, unit);
        factsGrid(this, content, unit);
        provenance(this, content, unit);
        body(this, content, unit);
        ReviewUi.commentBox(this, content, unit, this::changed);
        metadataSections(this, content, unit);
        links(this, content, unit);
        media(this, content, unit);
        activitySection(this, content, unit);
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
        content.addView(title, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
    }

    /** Desktop `.read-facts` 2-column (phone) / 3-column (tablet) compact attribute grid. */
    static void factsGrid(BaseActivity a, LinearLayout content, JSONObject unit) {
        List<String[]> facts = new ArrayList<>();
        String type = Labels.of(a, unit.optString("type"));
        if (!type.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_type), type});
        String status = unit.optString("status", "");
        if (!status.isEmpty()) facts.add(new String[]{a.getString(R.string.ni_fact_status), TasksPage.statusLabel(a, status)});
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
        String updated = Fmt.ago(a, unit.optString("updated_at"));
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
                    TextView val = Ui.oneLine(Ui.label(a, pair[1], 12.5f, Ui.text(a), true));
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
            card.addView(HomePulse.caption(a, R.string.ni_source));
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
                () -> a.startActivity(MediaActivity.intent(a, url, caption, "image")), null);
    }

    static void body(BaseActivity a, LinearLayout content, JSONObject unit) {
        String body = unit.optString("body", "");
        String uid = unit.optString("uid");
        View openReader = null;
        if (Markdown.needsWebRender(body) && !uid.isEmpty()) {
            Ui.IconButton readerBtn = Ui.iconButton(a, R.drawable.ic_web_external,
                    a.getString(R.string.rich_body), a.getString(R.string.rich_body_detail), false, false);
            readerBtn.setOnClickListener(v -> a.startActivity(DocumentActivity.intent(a, uid)));
            openReader = readerBtn;
        }
        content.addView(sectionHeader(a, a.getString(R.string.body), openReader));
        if (body.trim().isEmpty()) {
            content.addView(Ui.small(a, a.getString(R.string.empty_body)));
            return;
        }
        LinearLayout bodyCard = Ui.card(a);
        bodyCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        bodyCard.addView(MarkdownView.render(a, body, href -> Links.open(a, href),
                (href, caption, target) -> loadMarkdownImage(a, href, caption, target)));
        content.addView(bodyCard);
    }

    /** Desktop `.media-list`: compact 52dp horizontal attachment rows with 48x36 thumbnails. */
    static void media(NodeActivity a, LinearLayout content, JSONObject unit) {
        JSONArray media = unit.optJSONArray("media");
        int count = media == null ? 0 : media.length();
        Ui.IconButton addBtn = null;
        if (!a.session.isReadOnly()) {
            addBtn = Ui.iconButton(a, R.drawable.ic_web_plus,
                    a.getString(R.string.ni_add_media), a.getString(R.string.ni_add_media), false, false);
            addBtn.setOnClickListener(v -> NodeAttachments.add(a));
        }
        content.addView(sectionHeader(a, a.getString(R.string.media_count, count), addBtn));
        if (count == 0) {
            content.addView(Ui.small(a, a.getString(R.string.ni_no_media)));
            return;
        }
        for (int i = 0; i < count; i++) {
            JSONObject item = media.optJSONObject(i);
            if (item == null) continue;
            String raw = item.optString("raw_url", "");
            String url = raw.isEmpty() ? item.optString("url") : Links.absolute(a, raw);
            String kind = item.optString("kind", "");
            boolean image = item.optBoolean("is_image") || "image".equals(kind);
            boolean video = !image && MediaActivity.isVideo(kind, url);
            String caption = item.optString("caption", "");
            String rawUrl = item.optString("url", "");
            String displayTitle = !caption.isEmpty() ? caption : mediaFileName(rawUrl, kind, a);
            String displaySub = rawUrl.isEmpty() ? Labels.of(a, kind.isEmpty() ? "file" : kind) : rawUrl;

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
                    Links.open(a, url);
                }
            };
            Runnable removeRunnable = (id > 0 && !a.session.isReadOnly())
                    ? () -> NodeAttachments.remove(a, "/api/media/" + id, caption.isEmpty() ? url : caption)
                    : null;

            Ui.clickable(row, v -> openRunnable.run());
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

            Ui.clickable(row, v -> a.startActivity("task".equals(targetType)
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
