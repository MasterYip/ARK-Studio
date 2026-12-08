/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.ARROW_UP;
import static com.masteryip.arkstudio.SessionIcons.Shape.COPY;
import static com.masteryip.arkstudio.SessionIcons.Shape.EDIT;
import static com.masteryip.arkstudio.SessionIcons.Shape.FILE;
import static com.masteryip.arkstudio.SessionIcons.Shape.IMAGE;
import static com.masteryip.arkstudio.SessionIcons.Shape.MORE;
import static com.masteryip.arkstudio.SessionIcons.Shape.PLUS;
import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.STOP;
import static com.masteryip.arkstudio.SessionIcons.Shape.TERMINAL;
import static com.masteryip.arkstudio.SessionIcons.Shape.X;

import android.animation.Animator;
import android.animation.AnimatorSet;
import android.animation.ObjectAnimator;
import android.animation.ValueAnimator;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.provider.OpenableColumns;
import android.text.Editable;
import android.text.TextWatcher;
import android.util.Base64;
import android.util.Pair;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;
import androidx.core.view.ContentInfoCompat;
import androidx.core.view.ViewCompat;

import com.masteryip.arkstudio.model.AssistantAttachments;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * The current account's unified cross-project ARK Assistant conversation, aligned with web
 * T-0397 / T-0406 / T-0415:
 * <ul>
 *   <li>Unlimited stream duration + server-side detached background execution with automatic re-attach.</li>
 *   <li>Single morphed Send / Stop / Steer primary action button (empty while running =&gt; Stop;
 *       text or attachments while running =&gt; Steer).</li>
 *   <li>Multimodal image &amp; file attachments (file picker, photo picker, clipboard/IME image paste)
 *       with preview tray, project media upload persistence, and clickable history thumbnails.</li>
 * </ul>
 */
public final class AssistantActivity extends BaseActivity {
    private static final int REQ_PICK_FILES = 911;
    private static final int REQ_PICK_IMAGES = 912;

    private static final int[] PROMPTS = {
            R.string.assistant_suggest_1,
            R.string.assistant_suggest_2,
            R.string.assistant_suggest_3
    };

    private AssistantThread thread;
    private final Runnable threadListener = this::paint;
    private EditText message;
    private ImageView sendBtn;
    private ImageView addFileBtn;
    private ImageView addImageBtn;
    private TextView contextTag;
    private HorizontalScrollView attachmentTrayScroll;
    private LinearLayout attachmentTray;
    private TextView statusDot;
    private TextView scopeChip;
    private TextView phase;
    private TextView liveStateBadge;
    private LinearLayout liveAnswerBox;
    private LinearLayout liveDetails;
    private final Handler liveHandler = new Handler(Looper.getMainLooper());
    private String renderedLiveAnswer = "";
    private long lastLiveMarkdownAtMs;
    private boolean liveMarkdownPending;
    private final Runnable flushLiveMarkdown = () -> {
        liveMarkdownPending = false;
        renderLiveAnswerNow();
    };
    private final List<Animator> liveAnimators = new ArrayList<>();
    private final List<AssistantAttachments.Draft> stagedAttachments = new ArrayList<>();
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
        thread = AssistantThread.get();
        thread.bindScreen(session, threadListener);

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

        if (!thread.loaded && !thread.busy && !thread.loading && thread.loadFailure == null) reload();
        else paint();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (thread != null && session != null) {
            thread.setScreenActive(true, session);
            if (!thread.busy && !thread.loading) {
                thread.load(api, true, true);
            } else {
                paint();
            }
        }
    }

    @Override
    protected void onPause() {
        super.onPause();
        if (thread != null) {
            if (session != null) {
                BadgeStore.get().markAssistantViewed(session, thread.latestAssistantKey());
            }
            thread.setScreenActive(false, null);
        }
        cancelLiveMarkdownFlush();
        stopLiveAnimations();
        updateHeaderDotPulse(false);
    }

    @Override
    protected void onDestroy() {
        cancelLiveMarkdownFlush();
        stopLiveAnimations();
        updateHeaderDotPulse(false);
        if (thread != null) thread.unbindScreen(threadListener);
        super.onDestroy();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (message != null) out.putString("draft", message.getText().toString());
    }

    @Override
    protected void reload() {
        if (thread != null && !thread.busy) thread.load(api, true);
        else doneRefreshing();
    }

    @Override
    @SuppressWarnings("deprecation")
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (resultCode != RESULT_OK || data == null) return;
        if (requestCode != REQ_PICK_FILES && requestCode != REQ_PICK_IMAGES) return;
        List<Uri> uris = new ArrayList<>();
        ClipData clip = data.getClipData();
        if (clip != null) {
            for (int i = 0; i < clip.getItemCount(); i++) {
                Uri u = clip.getItemAt(i).getUri();
                if (u != null) uris.add(u);
            }
        } else if (data.getData() != null) {
            uris.add(data.getData());
        }
        for (Uri uri : uris) {
            stageAttachmentUri(uri, null);
        }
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

    /** Merges status dot, title, unified scope chip, and actions directly into the single topBar. */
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

        scopeChip = Ui.chip(this, getString(R.string.assistant_unified_scope), Ui.muted(this), Ui.codeBg(this));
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
                .subtitle(getString(R.string.assistant_unified_scope))
                .add(ActionSheet.Item.of("status", getString(R.string.assistant_status), 0, 1, this::status))
                .add(ActionSheet.Item.of("settings", getString(R.string.assistant_settings), 0, 1,
                        () -> startActivity(WorkspaceSettingsActivity.intent(this, "#/settings/assistant"))));
        if (!session.isReadOnly()) {
            boolean hasHistory = thread != null && thread.messages.length() > 0;
            sheet.add(ActionSheet.Item.danger("clear", getString(R.string.assistant_clear_history), 0, 2, this::clear)
                    .withEnabled(hasHistory && thread != null && !thread.busy));
        }
        sheet.show();
    }

    /** Modern rounded card composer with attachment tray, +/image pickers, and morphed Send/Stop/Steer button. */
    private void buildComposer(Bundle state) {
        LinearLayout bar = Ui.column(this);
        bar.setFocusableInTouchMode(true);
        bar.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 16));
        bar.setPadding(dp(10), dp(6), dp(10), dp(6));

        attachmentTrayScroll = new HorizontalScrollView(this);
        attachmentTrayScroll.setHorizontalScrollBarEnabled(false);
        attachmentTrayScroll.setVisibility(View.GONE);
        attachmentTray = Ui.row(this);
        attachmentTray.setGravity(Gravity.CENTER_VERTICAL);
        attachmentTrayScroll.addView(attachmentTray, Ui.lp(Ui.WRAP, Ui.WRAP));
        bar.addView(attachmentTrayScroll, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        message = Ui.multiline(this, getString(R.string.assistant_prompt));
        message.setMinLines(1);
        message.setMaxLines(4);
        message.setTextSize(15f);
        message.setMinHeight(dp(42));
        message.setPadding(dp(4), dp(5), dp(4), dp(5));
        message.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        if (state != null) message.setText(state.getString("draft", ""));
        ViewCompat.setOnReceiveContentListener(message, new String[]{"image/*"}, (view, payload) -> {
            Pair<ContentInfoCompat, ContentInfoCompat> split = payload.partition(item -> {
                Uri uri = item.getUri();
                return uri != null && "content".equals(uri.getScheme());
            });
            ContentInfoCompat incoming = split.first;
            if (incoming != null) {
                ClipData clip = incoming.getClip();
                for (int i = 0; i < clip.getItemCount(); i++) {
                    Uri u = clip.getItemAt(i).getUri();
                    if (u != null) stageAttachmentUri(u, incoming);
                }
            }
            return split.second;
        });
        bar.addView(message, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout tools = Ui.row(this);
        tools.setGravity(Gravity.CENTER_VERTICAL);

        addFileBtn = circleToolButton(PLUS, getString(R.string.assistant_attach_file), this::pickFiles);
        tools.addView(addFileBtn, Ui.margins(this, dp(32), dp(32), 0, 0, 6, 0));

        addImageBtn = circleToolButton(IMAGE, getString(R.string.assistant_attach_image), this::pickImages);
        tools.addView(addImageBtn, Ui.margins(this, dp(32), dp(32), 0, 0, 8, 0));

        contextTag = Ui.oneLine(Ui.label(this, defaultContextLabel(), 11.5f, Ui.faint(this), false));
        contextTag.setGravity(Gravity.CENTER_VERTICAL);
        tools.addView(contextTag, Ui.lp(0, dp(32), 1));

        sendBtn = icon(ARROW_UP, getString(R.string.send), 19, this::onPrimaryAction);
        tools.addView(sendBtn, Ui.lp(dp(34), dp(34)));

        bar.addView(tools, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        root.addView(bar, Ui.margins(this, Ui.MATCH, Ui.WRAP, 8, 4, 8, 6));

        message.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) { paintControls(); }
            @Override public void afterTextChanged(Editable s) {}
        });
        paintControls();
    }

    private ImageView circleToolButton(SessionIcons.Shape shape, String label, Runnable onClick) {
        ImageView btn = new ImageView(this);
        btn.setImageDrawable(new SessionIcons(this, shape, Ui.muted(this), 16));
        btn.setScaleType(ImageView.ScaleType.CENTER);
        btn.setContentDescription(label);
        btn.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 30));
        Ui.clickable(btn, v -> onClick.run());
        return btn;
    }

    private String defaultContextLabel() {
        if (session != null && !session.projectName.isEmpty()) {
            return getString(R.string.assistant_context_prefix, session.projectName);
        }
        return getString(R.string.assistant_unified_scope);
    }

    @SuppressWarnings("deprecation")
    private void pickFiles() {
        if (session.isReadOnly()) return;
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE)
                .setType("*/*")
                .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        startActivityForResult(intent, REQ_PICK_FILES);
    }

    @SuppressWarnings("deprecation")
    private void pickImages() {
        if (session.isReadOnly()) return;
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE)
                .setType("image/*")
                .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        startActivityForResult(intent, REQ_PICK_IMAGES);
    }

    private void stageAttachmentUri(Uri uri, ContentInfoCompat grant) {
        if (uri == null || session.isReadOnly()) return;
        Async.run(this, () -> {
            String mime = getContentResolver().getType(uri);
            String name = queryDisplayName(uri, mime);
            byte[] bytes = readUriBytes(uri, AssistantAttachments.MAX_IMAGE_BYTES + 1);
            // Keep grant reference alive until read completes.
            if (grant != null) grant.getSource();
            if (bytes == null || bytes.length == 0) {
                return new Pair<>(AssistantAttachments.ERR_EMPTY, (AssistantAttachments.Draft) null);
            }
            String err = AssistantAttachments.validateAdd(stagedAttachments, name, mime, bytes.length);
            if (err != null) {
                return new Pair<>(err, (AssistantAttachments.Draft) null);
            }
            String b64 = Base64.encodeToString(bytes, Base64.NO_WRAP);
            AssistantAttachments.Draft draft = new AssistantAttachments.Draft(name, mime, bytes.length, b64, "");
            return new Pair<>((String) null, draft);
        }, res -> {
            if (res.first != null) {
                toast(attachmentErrorMessage(res.first));
                return;
            }
            if (res.second != null) {
                String recheck = AssistantAttachments.validateAdd(
                        stagedAttachments, res.second.name, res.second.mime, res.second.size);
                if (recheck != null) {
                    toast(attachmentErrorMessage(recheck));
                    return;
                }
                stagedAttachments.add(res.second);
                renderAttachmentTray();
                paintControls();
            }
        }, this::toastError);
    }

    private String queryDisplayName(Uri uri, String mime) {
        try (Cursor c = getContentResolver().query(uri, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null)) {
            if (c != null && c.moveToFirst() && !c.isNull(0)) {
                String n = c.getString(0);
                if (n != null && !n.trim().isEmpty()) return n.trim();
            }
        } catch (Exception ignored) {}
        String fallbackExt = (mime != null && mime.startsWith("image/")) ? ".png" : ".bin";
        return "attachment" + fallbackExt;
    }

    private byte[] readUriBytes(Uri uri, int capBytes) throws Exception {
        try (InputStream in = getContentResolver().openInputStream(uri)) {
            if (in == null) return null;
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buf = new byte[16 * 1024];
            int n;
            int total = 0;
            while ((n = in.read(buf)) > 0) {
                total += n;
                if (total > capBytes) {
                    out.write(buf, 0, Math.max(0, n - (total - capBytes)));
                    break;
                }
                out.write(buf, 0, n);
            }
            return out.toByteArray();
        }
    }

    private String attachmentErrorMessage(String code) {
        if (AssistantAttachments.ERR_MAX_COUNT.equals(code)) return getString(R.string.assistant_attach_err_count);
        if (AssistantAttachments.ERR_IMAGE_TOO_LARGE.equals(code)) return getString(R.string.assistant_attach_err_image);
        if (AssistantAttachments.ERR_FILE_TOO_LARGE.equals(code)) return getString(R.string.assistant_attach_err_file);
        if (AssistantAttachments.ERR_TOTAL_TOO_LARGE.equals(code)) return getString(R.string.assistant_attach_err_total);
        return getString(R.string.assistant_attach_err_empty);
    }

    private void renderAttachmentTray() {
        if (attachmentTrayScroll == null || attachmentTray == null) return;
        attachmentTray.removeAllViews();
        if (stagedAttachments.isEmpty()) {
            attachmentTrayScroll.setVisibility(View.GONE);
            return;
        }
        attachmentTrayScroll.setVisibility(View.VISIBLE);
        for (int i = 0; i < stagedAttachments.size(); i++) {
            final int index = i;
            AssistantAttachments.Draft d = stagedAttachments.get(i);
            if (d.isImage()) {
                FrameLayout box = new FrameLayout(this);
                box.setBackground(Ui.rounded(Ui.codeBg(this), Ui.border(this), this, 10));
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                Bitmap preview = decodeThumbBitmap(d.dataBase64, dp(72));
                if (preview != null) thumb.setImageBitmap(preview);
                else thumb.setImageDrawable(new SessionIcons(this, IMAGE, Ui.muted(this), 20));
                FrameLayout.LayoutParams imgLp = new FrameLayout.LayoutParams(dp(56), dp(46));
                imgLp.setMargins(dp(2), dp(2), dp(2), dp(2));
                box.addView(thumb, imgLp);

                ImageView rm = new ImageView(this);
                rm.setImageDrawable(new SessionIcons(this, X, Ui.cardColor(this), 10));
                rm.setScaleType(ImageView.ScaleType.CENTER);
                rm.setBackground(Ui.rounded(Ui.text(this), 0, this, 20));
                rm.setContentDescription(getString(R.string.cancel));
                Ui.clickable(rm, v -> {
                    if (index < stagedAttachments.size()) {
                        stagedAttachments.remove(index);
                        renderAttachmentTray();
                        paintControls();
                    }
                });
                FrameLayout.LayoutParams rmLp = new FrameLayout.LayoutParams(dp(18), dp(18), Gravity.TOP | Gravity.END);
                rmLp.setMargins(0, dp(2), dp(2), 0);
                box.addView(rm, rmLp);
                attachmentTray.addView(box, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            } else {
                LinearLayout chip = Ui.row(this);
                chip.setGravity(Gravity.CENTER_VERTICAL);
                chip.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 10));
                chip.setPadding(dp(8), dp(6), dp(6), dp(6));

                ImageView glyph = new ImageView(this);
                glyph.setImageDrawable(new SessionIcons(this, FILE, Ui.muted(this), 14));
                chip.addView(glyph, Ui.margins(this, dp(16), dp(16), 0, 0, 5, 0));

                String label = d.name + " · " + AssistantAttachments.formatSize(d.size);
                TextView tv = Ui.oneLine(Ui.label(this, label, 11.5f, Ui.text(this), false));
                tv.setMaxWidth(dp(150));
                chip.addView(tv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 4, 0));

                ImageView rm = icon(X, getString(R.string.cancel), 12, () -> {
                    if (index < stagedAttachments.size()) {
                        stagedAttachments.remove(index);
                        renderAttachmentTray();
                        paintControls();
                    }
                });
                chip.addView(rm, Ui.lp(dp(20), dp(20)));
                attachmentTray.addView(chip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            }
        }
    }

    private static Bitmap decodeThumbBitmap(String base64, int maxPx) {
        if (base64 == null || base64.isEmpty()) return null;
        try {
            byte[] raw = Base64.decode(base64, Base64.DEFAULT);
            BitmapFactory.Options bounds = new BitmapFactory.Options();
            bounds.inJustDecodeBounds = true;
            BitmapFactory.decodeByteArray(raw, 0, raw.length, bounds);
            int longest = Math.max(bounds.outWidth, bounds.outHeight);
            if (longest <= 0) return null;
            BitmapFactory.Options opts = new BitmapFactory.Options();
            opts.inSampleSize = 1;
            while (longest / opts.inSampleSize > Math.max(64, maxPx * 2)) opts.inSampleSize *= 2;
            return BitmapFactory.decodeByteArray(raw, 0, raw.length, opts);
        } catch (Exception ignored) {
            return null;
        }
    }

    /**
     * Single morphed primary action button aligned with Web T-0415:
     * <ul>
     *   <li>Running + empty input + no attachments =&gt; Stop (■)</li>
     *   <li>Running + text or attachments =&gt; Steer (blue ↑)</li>
     *   <li>Idle =&gt; Send (↑, enabled when text or attachments present)</li>
     * </ul>
     */
    private void paintControls() {
        if (sendBtn == null || message == null) return;
        boolean busy = thread != null && thread.busy;
        boolean stopping = thread != null && thread.stopping;
        boolean hasText = !message.getText().toString().trim().isEmpty();
        boolean hasAtts = !stagedAttachments.isEmpty();
        boolean hasPayload = hasText || hasAtts;

        message.setHint(getString(busy ? R.string.assistant_prompt_running : R.string.assistant_prompt));

        if (contextTag != null) {
            contextTag.setText(hasAtts
                    ? getString(R.string.assistant_attach_count, stagedAttachments.size(), AssistantAttachments.MAX_COUNT)
                    : defaultContextLabel());
            contextTag.setTextColor(hasAtts ? Ui.accent(this) : Ui.faint(this));
        }

        boolean canAttach = !session.isReadOnly() && !stopping && stagedAttachments.size() < AssistantAttachments.MAX_COUNT;
        if (addFileBtn != null) {
            addFileBtn.setEnabled(canAttach);
            addFileBtn.setAlpha(canAttach ? 1f : 0.45f);
        }
        if (addImageBtn != null) {
            addImageBtn.setEnabled(canAttach);
            addImageBtn.setAlpha(canAttach ? 1f : 0.45f);
        }

        if (busy && !hasPayload) {
            boolean canStop = !session.isReadOnly() && !stopping;
            sendBtn.setEnabled(canStop);
            sendBtn.setContentDescription(getString(stopping ? R.string.assistant_stopping : R.string.assistant_stop));
            sendBtn.setImageDrawable(new SessionIcons(this, STOP, Ui.cardColor(this), 16));
            sendBtn.setBackground(Ui.rounded(canStop ? Ui.text(this) : Ui.faint(this), 0, this, 30));
        } else if (busy) {
            boolean canSteer = !session.isReadOnly() && !stopping;
            sendBtn.setEnabled(canSteer);
            sendBtn.setContentDescription(getString(R.string.assistant_steer_send));
            sendBtn.setImageDrawable(new SessionIcons(this, ARROW_UP, Ui.cardColor(this), 19));
            sendBtn.setBackground(Ui.rounded(canSteer ? Ui.accent(this) : Ui.faint(this), 0, this, 30));
        } else {
            boolean canSend = !session.isReadOnly() && hasPayload;
            sendBtn.setEnabled(canSend);
            sendBtn.setContentDescription(getString(R.string.send));
            sendBtn.setImageDrawable(new SessionIcons(this, ARROW_UP, Ui.cardColor(this), 19));
            sendBtn.setBackground(Ui.rounded(canSend ? Ui.text(this) : Ui.faint(this), 0, this, 30));
        }
    }

    private void onPrimaryAction() {
        if (message == null || thread == null || session.isReadOnly()) return;
        String text = message.getText().toString();
        boolean hasPayload = !text.trim().isEmpty() || !stagedAttachments.isEmpty();
        if (thread.busy && !hasPayload) {
            thread.stop(Accounts.client(session), getString(R.string.assistant_stopping));
            paintControls();
            return;
        }
        submit(text);
    }

    private void submit(String rawText) {
        if (message == null || thread == null || session.isReadOnly()) return;
        String text = rawText == null ? "" : rawText.trim();
        if (text.isEmpty() && stagedAttachments.isEmpty()) return;
        List<AssistantAttachments.Draft> batch = new ArrayList<>(stagedAttachments);
        stagedAttachments.clear();
        renderAttachmentTray();
        message.setText("");
        if (!thread.busy) {
            showThoughts = false;
            showTools = false;
        }
        follow = true;
        String fallbackLabel = batch.isEmpty()
                ? ""
                : getString(R.string.assistant_attach_only, AssistantAttachments.joinNames(batch));
        thread.send(Accounts.client(session), text, batch, fallbackLabel);
        paintControls();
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
        body.addView(Ui.small(this, getString(R.string.assistant_unified_scope_note)));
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
        paintControls();
        if (statusDot != null) {
            boolean avail = thread.harness == null || thread.harness.optBoolean("available", true);
            int dotColor = thread.busy
                    ? Ui.accent(this)
                    : thread.hasActiveError()
                    ? Ui.semErrorSolid(this)
                    : (avail ? Ui.ok(this) : Ui.muted(this));
            statusDot.setTextColor(dotColor);
            updateHeaderDotPulse(thread.busy);
        }

        if (painted != thread.revision) {
            painted = thread.revision;
            if (!thread.loading) doneRefreshing();
            stopLiveAnimations();
            content.removeAllViews();
            cancelLiveMarkdownFlush();
            phase = null;
            liveStateBadge = null;
            liveAnswerBox = null;
            liveDetails = null;
            renderedLiveAnswer = "";

            if (!thread.loaded && thread.loading && !thread.busy) {
                showLoading();
                return;
            }
            if (thread.loadFailure != null && thread.messages.length() == 0 && !thread.busy) {
                content.addView(stateView(this, thread.loadFailure, this::reload));
            }
            if (thread.loaded && thread.messages.length() == 0 && !thread.busy && thread.turnError == null) {
                renderEmptyWelcome();
            }
            for (int i = 0; i < thread.messages.length(); i++) {
                JSONObject item = thread.messages.optJSONObject(i);
                if (item != null) renderMessageItem(item);
            }
            if (!thread.busy && thread.turnError != null) {
                renderTurnErrorCard(thread.turnError);
            }
            if (thread.busy) {
                String speaker = (thread.harness != null && !thread.harness.optString("label").isEmpty())
                        ? thread.harness.optString("label")
                        : getString(R.string.web_assistant);
                LinearLayout liveCard = buildAssistantCardShell(
                        speaker,
                        getString(thread.stopping ? R.string.assistant_stopping : R.string.assistant_background_running),
                        null, true);
                LinearLayout phaseRow = Ui.row(this);
                phaseRow.setGravity(Gravity.CENTER_VERTICAL);
                phaseRow.addView(buildPulseDots(Ui.accent(this), 4), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 7, 0));
                phase = Ui.mediumLabel(this, "", 12f, Ui.accent(this));
                phaseRow.addView(phase, Ui.lp(0, Ui.WRAP, 1));
                liveCard.addView(phaseRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

                liveDetails = Ui.column(this);
                liveCard.addView(liveDetails, Ui.lp(Ui.MATCH, Ui.WRAP));

                liveAnswerBox = Ui.column(this);
                liveCard.addView(liveAnswerBox, Ui.lp(Ui.MATCH, Ui.WRAP));

                if (thread.steerError != null) {
                    liveCard.addView(buildSteerErrorBanner(thread.steerError),
                            Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
                }
            }
        }
        if (thread.busy && phase != null) {
            if (liveStateBadge != null) {
                liveStateBadge.setText(getString(thread.stopping
                        ? R.string.assistant_stopping
                        : R.string.assistant_background_running));
            }
            String livePhaseText;
            if (thread.stopping) {
                livePhaseText = getString(R.string.assistant_stopping);
            } else if (!thread.phase.isEmpty()) {
                livePhaseText = thread.phase;
            } else {
                livePhaseText = getString(thread.answer.length() == 0
                        ? R.string.assistant_thinking
                        : R.string.assistant_writing);
            }
            phase.setText(livePhaseText);
            scheduleLiveAnswerRender();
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

    private void cancelLiveMarkdownFlush() {
        liveHandler.removeCallbacks(flushLiveMarkdown);
        liveMarkdownPending = false;
    }

    private void scheduleLiveAnswerRender() {
        if (liveAnswerBox == null || thread == null) return;
        String raw = thread.answer.toString();
        if (raw.equals(renderedLiveAnswer)) return;
        long now = SystemClock.uptimeMillis();
        long elapsed = now - lastLiveMarkdownAtMs;
        if (renderedLiveAnswer.isEmpty() || elapsed >= 90L) {
            cancelLiveMarkdownFlush();
            renderLiveAnswerNow();
        } else if (!liveMarkdownPending) {
            liveMarkdownPending = true;
            liveHandler.postDelayed(flushLiveMarkdown, Math.max(16L, 90L - elapsed));
        }
    }

    private void renderLiveAnswerNow() {
        if (liveAnswerBox == null || thread == null || isFinishing() || isDestroyed()) return;
        String raw = thread.answer.toString();
        if (raw.equals(renderedLiveAnswer)) return;
        renderedLiveAnswer = raw;
        lastLiveMarkdownAtMs = SystemClock.uptimeMillis();
        liveAnswerBox.removeAllViews();
        if (raw.isEmpty()) return;
        String prepared = Markdown.prepareStreamingMarkdown(SimpleSearchActivity.normalizeAiMarkdown(raw));
        liveAnswerBox.addView(
                MarkdownView.renderNative(this, prepared, href -> Links.open(this, href)),
                Ui.lp(Ui.MATCH, Ui.WRAP));
        if (follow) scroll.post(() -> { if (follow) scroll.fullScroll(View.FOCUS_DOWN); });
    }

    private void renderTurnErrorCard(AssistantThread.ErrorNotice err) {
        if (err == null) return;
        LinearLayout card = Ui.column(this);
        int border = ColorUtils.setAlphaComponent(Ui.semErrorSolid(this), Ui.isDark(this) ? 160 : 120);
        card.setBackground(Ui.roundedCorners(Ui.semErrorBg(this), border, this, 4, 12, 12, 12));
        card.setPadding(dp(11), dp(9), dp(11), dp(10));

        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);

        TextView bang = Ui.label(this, "!", 12f, Ui.semOnError(this), true);
        bang.setGravity(Gravity.CENTER);
        GradientDrawable badgeBg = new GradientDrawable();
        badgeBg.setShape(GradientDrawable.OVAL);
        badgeBg.setColor(Ui.semErrorSolid(this));
        bang.setBackground(badgeBg);
        head.addView(bang, Ui.margins(this, dp(20), dp(20), 0, 0, 7, 0));

        String codeTag = err.codeLabel();
        String title = codeTag.isEmpty()
                ? getString(R.string.assistant_error_title)
                : getString(R.string.assistant_error_title_code, codeTag);
        head.addView(Ui.oneLine(Ui.label(this, title, 12.5f, Ui.semError(this), true)),
                Ui.lp(0, Ui.WRAP, 1));

        ImageView dismiss = icon(X, getString(R.string.assistant_error_dismiss), 13, () -> thread.dismissTurnError());
        dismiss.setColorFilter(Ui.semError(this));
        head.addView(dismiss, Ui.lp(dp(26), dp(26)));
        card.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView detail = Ui.label(this, err.message, 13f, Ui.semError(this), false);
        detail.setTextIsSelectable(true);
        detail.setLineSpacing(0, 1.3f);
        card.addView(detail, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout actionsRow = Ui.row(this);
        actionsRow.setGravity(Gravity.CENTER_VERTICAL);
        if (!session.isReadOnly() || err.retryReload) {
            TextView retryChip = Ui.label(this, getString(R.string.assistant_error_retry),
                    12f, Ui.semOnError(this), true);
            retryChip.setBackground(Ui.rounded(Ui.semErrorSolid(this), 0, this, 999));
            retryChip.setPadding(dp(11), dp(4), dp(11), dp(4));
            Ui.clickable(retryChip, v -> {
                follow = true;
                thread.retryTurnError(Accounts.client(session));
            });
            actionsRow.addView(retryChip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        TextView copyChip = Ui.label(this, getString(R.string.assistant_error_copy),
                12f, Ui.semError(this), true);
        copyChip.setBackground(Ui.rounded(Ui.cardColor(this), border, this, 999));
        copyChip.setPadding(dp(10), dp(4), dp(10), dp(4));
        Ui.clickable(copyChip, v -> copyError(err.copyableText()));
        actionsRow.addView(copyChip, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(actionsRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        content.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
    }

    private View buildSteerErrorBanner(AssistantThread.ErrorNotice err) {
        LinearLayout box = Ui.row(this);
        box.setGravity(Gravity.CENTER_VERTICAL);
        int border = ColorUtils.setAlphaComponent(Ui.semErrorSolid(this), Ui.isDark(this) ? 150 : 115);
        box.setBackground(Ui.rounded(Ui.semErrorBg(this), border, this, 8));
        box.setPadding(dp(9), dp(6), dp(6), dp(6));

        TextView msg = Ui.label(this,
                getString(R.string.assistant_error_steer_prefix, err.summary()),
                12f, Ui.semError(this), false);
        msg.setTextIsSelectable(true);
        box.addView(msg, Ui.lp(0, Ui.WRAP, 1));

        ImageView copy = icon(COPY, getString(R.string.assistant_error_copy), 13, () -> copyError(err.copyableText()));
        copy.setColorFilter(Ui.semError(this));
        box.addView(copy, Ui.lp(dp(26), dp(26)));

        ImageView dismiss = icon(X, getString(R.string.assistant_error_dismiss), 13, () -> thread.dismissSteerError());
        dismiss.setColorFilter(Ui.semError(this));
        box.addView(dismiss, Ui.lp(dp(26), dp(26)));
        return box;
    }

    private void copyError(String text) {
        ClipboardManager clip = (ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
        if (clip != null) {
            clip.setPrimaryClip(ClipData.newPlainText(getString(R.string.assistant_error_title), text));
            toast(getString(R.string.assistant_error_copied));
        }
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

    /** Right-aligned user bubble with optional steer badge and multimodal attachment thumbnails/chips. */
    private void renderUserBubble(String text, String when, JSONObject meta) {
        LinearLayout article = Ui.column(this);
        article.setGravity(Gravity.END);
        article.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, 28, 3, 0, 4));

        int accentStroke = ColorUtils.setAlphaComponent(Ui.accent(this), 64);
        LinearLayout bubble = Ui.column(this);
        bubble.setBackground(Ui.roundedCorners(Ui.accentSoft(this), accentStroke, this, 14, 4, 14, 14));
        bubble.setPadding(dp(11), dp(8), dp(11), dp(8));

        if (meta != null && meta.optBoolean("steer", false)) {
            TextView steerBadge = Ui.label(this, getString(R.string.assistant_steer_badge), 10.5f, Ui.accent(this), true);
            steerBadge.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(Ui.accent(this), 38), 0, this, 6));
            steerBadge.setPadding(dp(6), dp(2), dp(6), dp(2));
            bubble.addView(steerBadge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 0, 5));
        }

        List<AssistantAttachments.MetaItem> atts = AssistantAttachments.parseMeta(meta);
        if (!atts.isEmpty()) {
            renderMessageAttachments(bubble, atts);
        }

        if (text != null && !text.isEmpty()) {
            TextView body = Ui.label(this, text, 13.5f, Ui.text(this), false);
            body.setTextIsSelectable(true);
            body.setLineSpacing(0, 1.3f);
            bubble.addView(body);
        }
        article.addView(bubble, Ui.lp(Ui.WRAP, Ui.WRAP));

        LinearLayout footer = Ui.row(this);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        if (when != null && !when.isEmpty()) {
            footer.addView(Ui.label(this, when, 10.5f, Ui.faint(this), false),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 2, 0));
        }
        if (text != null && !text.isEmpty()) {
            footer.addView(icon(COPY, getString(R.string.sw_copy), 13, () -> copyMessage(text)),
                    Ui.lp(dp(30), dp(28)));
            if (message != null && !session.isReadOnly()) {
                footer.addView(icon(EDIT, getString(R.string.sw_refill), 13, () -> {
                    message.setText(text);
                    message.setSelection(text.length());
                    message.requestFocus();
                }), Ui.lp(dp(30), dp(28)));
            }
        }
        article.addView(footer, Ui.lp(Ui.WRAP, Ui.WRAP));
        content.addView(article);
    }

    private void renderMessageAttachments(LinearLayout bubble, List<AssistantAttachments.MetaItem> atts) {
        HorizontalScrollView hsv = new HorizontalScrollView(this);
        hsv.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        for (AssistantAttachments.MetaItem item : atts) {
            if (item.isImage() && !item.rawUrl.isEmpty()) {
                final String fullUrl = Links.absolute(this, item.rawUrl);
                ImageView thumb = new ImageView(this);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setBackground(Ui.rounded(Ui.codeBg(this), Ui.border(this), this, 8));
                thumb.setClipToOutline(true);
                thumb.setContentDescription(item.name);
                Images.load(this, api, session, fullUrl, dp(160), thumb);
                Ui.clickable(thumb, v -> startActivity(MediaActivity.intent(this, fullUrl, item.name, "image")));
                row.addView(thumb, Ui.margins(this, dp(84), dp(60), 0, 0, 6, 0));
            } else {
                LinearLayout chip = Ui.row(this);
                chip.setGravity(Gravity.CENTER_VERTICAL);
                chip.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 8));
                chip.setPadding(dp(7), dp(4), dp(8), dp(4));
                ImageView glyph = new ImageView(this);
                glyph.setImageDrawable(new SessionIcons(this, item.isImage() ? IMAGE : FILE, Ui.muted(this), 13));
                chip.addView(glyph, Ui.margins(this, dp(15), dp(15), 0, 0, 5, 0));
                String lbl = item.size > 0
                        ? (item.name + " · " + AssistantAttachments.formatSize(item.size))
                        : item.name;
                TextView tv = Ui.oneLine(Ui.label(this, lbl, 11f, Ui.text(this), false));
                tv.setMaxWidth(dp(160));
                chip.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
                row.addView(chip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            }
        }
        hsv.addView(row, Ui.lp(Ui.WRAP, Ui.WRAP));
        bubble.addView(hsv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 0, 6));
    }

    /** Full-width assistant card with compact header copy icon. */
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
            TextView whenTv = Ui.label(this, when, 10.5f, live ? Ui.accent(this) : Ui.faint(this), live);
            if (live) liveStateBadge = whenTv;
            head.addView(whenTv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));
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
        JSONObject meta = item.optJSONObject("meta");
        if (!assistant) {
            renderUserBubble(body, when, meta);
            return;
        }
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
        if (meta != null && meta.optBoolean("interrupted", false)) {
            TextView stopped = Ui.label(this, getString(R.string.assistant_stopped_badge), 11f, Ui.muted(this), true);
            stopped.setBackground(Ui.rounded(Ui.color(this, R.color.ark_secondary_bg), Ui.border(this), this, 999));
            stopped.setPadding(dp(9), dp(3), dp(9), dp(3));
            card.addView(stopped, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 7, 0, 0));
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
