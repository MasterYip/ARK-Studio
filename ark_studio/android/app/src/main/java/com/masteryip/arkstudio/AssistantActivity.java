/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.ARROW_UP;
import static com.masteryip.arkstudio.SessionIcons.Shape.FILE;
import static com.masteryip.arkstudio.SessionIcons.Shape.IMAGE;
import static com.masteryip.arkstudio.SessionIcons.Shape.MORE;
import static com.masteryip.arkstudio.SessionIcons.Shape.PLUS;
import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.STOP;
import static com.masteryip.arkstudio.SessionIcons.Shape.X;

import android.animation.ObjectAnimator;
import android.animation.ValueAnimator;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Rect;
import android.net.Uri;
import android.os.Bundle;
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

import androidx.core.view.ContentInfoCompat;
import androidx.core.view.ViewCompat;

import com.masteryip.arkstudio.model.AssistantAttachments;
import com.masteryip.arkstudio.model.AssistantWindowPolicy;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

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
    private static final int INITIAL_VISIBLE_MESSAGES = AssistantWindowPolicy.INITIAL_VISIBLE_MESSAGES;
    private static final int OLDER_MESSAGES_PAGE = AssistantWindowPolicy.OLDER_MESSAGES_PAGE;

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
    private RecentImagePreviewHelper recentImagePreview;
    private TextView statusDot;
    private TextView scopeChip;
    private AssistantLiveUi liveUi;
    private SessionScrollController scrollController;
    private final List<AssistantAttachments.Draft> stagedAttachments = new ArrayList<>();
    private final Set<String> expandedHistorySections = new HashSet<>();
    private String historyAccountScope = "";
    private ObjectAnimator headerDotAnimator;
    private int painted = -1;
    private int visibleLimit = INITIAL_VISIBLE_MESSAGES;
    private boolean loadingOlder;
    private String lastControlsSignature = "";
    private int lastStatusDotColor = Integer.MIN_VALUE;
    private boolean firstFrameReady;
    private boolean threadShellMounted;
    private LinearLayout olderBannerRow;
    private TextView olderBannerBtn;
    private LinearLayout messagesBox;
    private LinearLayout turnErrorSlot;
    private LinearLayout liveSlot;
    private int renderedStart = -1;
    private int renderedEnd = -1;
    private final List<String> renderedKeys = new ArrayList<>();
    private String renderedTurnErrorSig = "";
    private boolean renderedLiveBusy;
    private String renderedSteerErrorSig = "";
    private boolean pendingRemoteOlderPrepend;
    private boolean pendingOlderLoadAfterLayout;
    private boolean pendingOlderLoadAfterRefresh;
    private final Runnable olderLoadAction = this::loadOlderMessages;
    private final Runnable deferredEnter = () -> {
        if (isFinishing() || isDestroyed() || root == null) return;
        root.post(this::enterAfterFirstFrame);
    };
    private final BadgeStore.Listener assistantBadgeSyncListener = () -> {
        if (!firstFrameReady || isFinishing() || isDestroyed() || thread == null || api == null) return;
        if (AssistantWindowPolicy.shouldRefreshOnResume(thread.loading, thread.busy)
                && thread.hasNewerBadgeOnServer(BadgeStore.get().assistant())) {
            thread.load(api, true, true);
        }
    };

    @Override
    protected ScrollView createContentScrollView() {
        return new ScrollView(this) {
            @Override
            public boolean requestChildRectangleOnScreen(View child, Rect rectangle, boolean immediate) {
                // Prevent selectable TextView focus from pulling ScrollView during drag/tap; long-press copy stays intact.
                return false;
            }
        };
    }

    @Override
    protected boolean deferResumeBadgeRefresh() {
        return true;
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        buildWorkspaceFrame(getString(R.string.web_assistant), MobileWorkspaceBar.Workspace.ASSISTANT);
        if (isWorkspaceFrame()) {
            getOnBackPressedDispatcher().addCallback(this, new androidx.activity.OnBackPressedCallback(true) {
                @Override
                public void handleOnBackPressed() {
                    handleBackToServerList();
                }
            });
        }
        thread = AssistantThread.get();
        thread.bindScreen(session, threadListener);
        syncExpandedScope();
        liveUi = new AssistantLiveUi(this, new AssistantLiveUi.Host() {
            @Override
            public void onOpenUnit(String projectId, String projectName, String uid) {
                openProjectDestination(projectId, projectName, NodeActivity.intent(AssistantActivity.this, uid));
            }

            @Override
            public void onUserToggleSection() {
                if (scrollController != null) scrollController.markInPlaceToggle();
            }
        });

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

        refresher.setOnRefreshListener(() -> {
            if (hasOlderMessagesAvailable() && !loadingOlder) {
                refresher.setRefreshing(false);
                loadOlderMessages();
            } else {
                refreshNow();
            }
        });
        scrollController = new SessionScrollController(
                this, stage, scroll, content, message, olderLoadAction);
        if (!session.isReadOnly() && message != null) {
            recentImagePreview = new RecentImagePreviewHelper(
                    this,
                    uri -> stageAttachmentUri(uri, null),
                    suppressed -> { if (scrollController != null) scrollController.setJumpButtonSuppressed(suppressed); });
            recentImagePreview.mountInStage(stage, 16, 16);
            recentImagePreview.maybeRequestMediaPermissionOnce();
        }

        // Align first frame with RunActivity: enter immediately with loading state, defer history mount past frame 1.
        showLoading();
        firstFrameReady = false;
        root.post(deferredEnter);
    }

    private void enterAfterFirstFrame() {
        if (isFinishing() || isDestroyed() || thread == null || session == null) return;
        firstFrameReady = true;
        if (workspaceBar != null && api != null) {
            BadgeStore.get().refresh(session, api, false);
        }
        AssistantWindowPolicy.EntryAction action = AssistantWindowPolicy.resolvePostFrameEntry(
                thread.loaded, thread.loading, thread.busy, thread.messages.length());
        if (action == AssistantWindowPolicy.EntryAction.FETCH_INITIAL) {
            thread.load(api, false, false, AssistantWindowPolicy.INITIAL_FETCH_LIMIT);
            return;
        }
        if (action == AssistantWindowPolicy.EntryAction.WAIT_LOADING) {
            return;
        }
        paint();
        if (AssistantWindowPolicy.shouldSilentRefreshOnEnter(thread.loaded, thread.loading, thread.busy)) {
            thread.load(api, true, true);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (recentImagePreview != null) recentImagePreview.attach();
        if (thread != null && session != null) {
            BadgeStore.get().addListener(assistantBadgeSyncListener);
            thread.setScreenActive(true, session);
            syncExpandedScope();
            if (firstFrameReady) {
                paint();
                if (AssistantWindowPolicy.shouldRefreshOnResume(thread.loading, thread.busy)) {
                    thread.load(api, true, true);
                }
            }
        }
    }

    private void syncExpandedScope() {
        String scope = session == null ? "" : (session.serverUrl + "\n" + session.user);
        if (!scope.equals(historyAccountScope)) {
            historyAccountScope = scope;
            expandedHistorySections.clear();
        }
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus && recentImagePreview != null) recentImagePreview.onWindowFocusGained();
    }

    @Override
    protected void onPause() {
        BadgeStore.get().removeListener(assistantBadgeSyncListener);
        if (recentImagePreview != null) recentImagePreview.detach();
        super.onPause();
        if (thread != null) {
            if (session != null) {
                BadgeStore.get().markAssistantViewed(session, thread.latestAssistantKey());
            }
            thread.setScreenActive(false, null);
        }
        if (liveUi != null) liveUi.stopAnimationsAndTimer();
        updateHeaderDotPulse(false);
    }

    @Override
    protected void onDestroy() {
        if (root != null) root.removeCallbacks(deferredEnter);
        if (recentImagePreview != null) recentImagePreview.detach();
        if (liveUi != null) liveUi.detachMount();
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
        Ui.clickable(view, Async.click(click));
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

        topBar.addView(icon(SPARKLES, getString(R.string.run_status), 18, this::status),
                Ui.lp(dp(36), dp(44)));
        topBar.addView(icon(MORE, getString(R.string.nav_more), 20, this::showAssistantMenu),
                Ui.lp(dp(38), dp(44)));
    }

    private void showAssistantMenu() {
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(getString(R.string.web_assistant))
                .subtitle(getString(R.string.assistant_unified_scope))
                .add(ActionSheet.Item.of("refresh", getString(R.string.refresh), 0, 1, Links.refreshRun(this))
                        .withEnabled(thread != null && !thread.busy))
                .add(ActionSheet.Item.of("status", getString(R.string.run_status), 0, 1, this::status))
                .add(ActionSheet.Item.of("settings", getString(R.string.web_settings), 0, 1,
                        Async.start(this, WorkspaceSettingsActivity.intent(this, "#/settings/assistant"))));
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
        Ui.clickable(btn, Async.click(onClick));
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
        }, this);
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
        int attCount = stagedAttachments.size();
        boolean hasAtts = attCount > 0;
        boolean hasPayload = hasText || hasAtts;
        boolean readOnly = session.isReadOnly();
        String ctxLabel = hasAtts
                ? getString(R.string.assistant_attach_count, attCount, AssistantAttachments.MAX_COUNT)
                : defaultContextLabel();

        String sig = (busy ? "1" : "0") + (stopping ? "1" : "0") + (hasText ? "1" : "0")
                + (readOnly ? "1" : "0") + "|" + attCount + "|" + ctxLabel;
        if (sig.equals(lastControlsSignature)) return;
        lastControlsSignature = sig;

        message.setHint(getString(busy ? R.string.assistant_prompt_running : R.string.assistant_prompt));

        if (contextTag != null) {
            contextTag.setText(ctxLabel);
            contextTag.setTextColor(hasAtts ? Ui.accent(this) : Ui.faint(this));
        }

        boolean canAttach = !readOnly && !stopping && attCount < AssistantAttachments.MAX_COUNT;
        if (addFileBtn != null) {
            addFileBtn.setEnabled(canAttach);
            addFileBtn.setAlpha(canAttach ? 1f : 0.45f);
        }
        if (addImageBtn != null) {
            addImageBtn.setEnabled(canAttach);
            addImageBtn.setAlpha(canAttach ? 1f : 0.45f);
        }

        if (busy && !hasPayload) {
            boolean canStop = !readOnly && !stopping;
            sendBtn.setEnabled(canStop);
            sendBtn.setContentDescription(getString(stopping ? R.string.stopping : R.string.assistant_stop));
            sendBtn.setImageDrawable(new SessionIcons(this, STOP, Ui.cardColor(this), 16));
            sendBtn.setBackground(Ui.rounded(canStop ? Ui.text(this) : Ui.faint(this), 0, this, 30));
        } else if (busy) {
            boolean canSteer = !readOnly && !stopping;
            sendBtn.setEnabled(canSteer);
            sendBtn.setContentDescription(getString(R.string.assistant_steer_send));
            sendBtn.setImageDrawable(new SessionIcons(this, ARROW_UP, Ui.cardColor(this), 19));
            sendBtn.setBackground(Ui.rounded(canSteer ? Ui.accent(this) : Ui.faint(this), 0, this, 30));
        } else {
            boolean canSend = !readOnly && hasPayload;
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
            thread.stop(Accounts.client(session), getString(R.string.stopping));
            paintControls();
            return;
        }
        submit(text);
    }

    private void submit(String rawText) {
        if (message == null || thread == null || session.isReadOnly()) return;
        String text = rawText == null ? "" : rawText.trim();
        if (text.isEmpty() && stagedAttachments.isEmpty()) return;
        if (recentImagePreview != null) recentImagePreview.onMessageSent();
        List<AssistantAttachments.Draft> batch = new ArrayList<>(stagedAttachments);
        stagedAttachments.clear();
        renderAttachmentTray();
        message.setText("");
        if (!thread.busy && liveUi != null) {
            liveUi.resetUserTogglesForNewTurn();
        }
        if (scrollController != null) scrollController.onMessageSent();
        String fallbackLabel = batch.isEmpty()
                ? ""
                : getString(R.string.assistant_attach_only, AssistantAttachments.joinNames(batch));
        thread.send(Accounts.client(session), text, batch, fallbackLabel);
        paintControls();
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

    private Button button(LinearLayout row, int label, Runnable action) {
        Button button = Ui.button(this, getString(label), false, false);
        button.setOnClickListener(Async.click(action));
        row.addView(button);
        return button;
    }

    private void clear() {
        if (thread.busy || session.isReadOnly()) return;
        new ArkDialogs.Compat(this)
                .setTitle(R.string.assistant_clear_history)
                .setMessage(R.string.assistant_clear_confirm)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.assistant_clear_history, (d, w) -> {
                    visibleLimit = INITIAL_VISIBLE_MESSAGES;
                    expandedHistorySections.clear();
                    thread.clear(api);
                })
                .show();
    }

    private void status() {
        WorkspaceSheet sheet = new WorkspaceSheet(this, R.string.run_status);
        ScrollView pane = new ScrollView(this);
        LinearLayout body = Ui.column(this);
        pane.addView(body);
        sheet.body.addView(pane, Ui.lp(Ui.MATCH, Ui.WRAP));
        JSONObject harness = thread.harness;
        if (harness != null) {
            body.addView(Ui.heading(this, harness.optString("label", getString(R.string.assistant_local_harness))));
            body.addView(Ui.small(this, getString(harness.optBoolean("available", true)
                    ? R.string.setp_status_ok : R.string.pulse_dev_offline)));
            body.addView(Ui.body(this, harness.optString("note", getString(R.string.assistant_local_note))));
            if (!harness.optString("command").isEmpty()) body.addView(Ui.body(this, harness.optString("command")));
        }
        body.addView(Ui.small(this, getString(R.string.assistant_unified_scope_note)));
        if (thread.config != null && thread.config.optBoolean("personal_config_required")) {
            body.addView(Ui.body(this, getString(R.string.assistant_personal_config_required_hint)));
        }
        button(body, R.string.web_settings, () -> {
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

    private boolean hasOlderMessagesAvailable() {
        if (thread == null) return false;
        int start = renderedStart >= 0
                ? renderedStart
                : AssistantWindowPolicy.windowStart(thread.messages.length(), visibleLimit);
        return AssistantWindowPolicy.hasOlderAvailable(start, thread.serverMayHaveMore);
    }

    private void loadOlderMessages() {
        if (thread == null || loadingOlder || isFinishing() || isDestroyed()) return;
        if (content.isLayoutRequested()) {
            if (!pendingOlderLoadAfterLayout && scroll != null) {
                pendingOlderLoadAfterLayout = true;
                scroll.postOnAnimation(olderLoadAction);
            }
            return;
        }
        pendingOlderLoadAfterLayout = false;
        int start = renderedStart >= 0
                ? renderedStart
                : AssistantWindowPolicy.windowStart(thread.messages.length(), visibleLimit);
        if (thread.loading && !thread.loadingOlderRemote && !thread.busy
                && AssistantWindowPolicy.hasOlderAvailable(start, thread.serverMayHaveMore)) {
            pendingOlderLoadAfterRefresh = true;
            return;
        }
        AssistantWindowPolicy.OlderAction action = AssistantWindowPolicy.resolveOlderAction(
                start, thread.serverMayHaveMore, thread.busy, thread.loading || thread.loadingOlderRemote);
        if (action == AssistantWindowPolicy.OlderAction.PREPEND_LOCAL) {
            prependLocalOlder();
        } else if (action == AssistantWindowPolicy.OlderAction.FETCH_MORE_REMOTE) {
            pendingRemoteOlderPrepend = true;
            thread.loadOlderHistory(api);
            syncOlderBanner();
        }
    }

    private void prependLocalOlder() {
        if (!threadShellMounted || messagesBox == null || renderedStart <= 0) return;
        AssistantWindowPolicy.Range slice = AssistantWindowPolicy.prependRange(renderedStart, OLDER_MESSAGES_PAGE);
        if (slice.isEmpty()) return;
        loadingOlder = true;
        int prevY = scroll.getScrollY();
        if (scrollController != null) {
            scrollController.captureOlderAnchor();
            scrollController.beginRebuild();
        }
        List<String> prependedKeys = new ArrayList<>(slice.count());
        int insertPos = 0;
        for (int i = slice.start; i < slice.end; i++) {
            JSONObject item = thread.messages.optJSONObject(i);
            View row = item == null ? new View(this) : buildMessageView(item, i);
            messagesBox.addView(row, insertPos++);
            prependedKeys.add(AssistantWindowPolicy.messageFingerprint(item));
        }
        renderedKeys.addAll(0, prependedKeys);
        renderedStart = slice.start;
        visibleLimit = Math.max(visibleLimit, renderedEnd - renderedStart);
        syncOlderBanner();
        if (scrollController != null) scrollController.endRebuild(true, prevY);
        scroll.postOnAnimation(() -> loadingOlder = false);
    }

    private void syncOlderBanner() {
        if (olderBannerRow == null || olderBannerBtn == null || thread == null) return;
        boolean remoteLoading = thread.loadingOlderRemote;
        boolean show = remoteLoading || hasOlderMessagesAvailable();
        olderBannerRow.setVisibility(show ? View.VISIBLE : View.GONE);
        if (show) {
            olderBannerBtn.setText(getString(remoteLoading ? R.string.loading : R.string.session_older));
            olderBannerBtn.setEnabled(!remoteLoading);
            olderBannerBtn.setAlpha(remoteLoading ? 0.65f : 1f);
        }
    }

    private void resetThreadShell() {
        threadShellMounted = false;
        olderBannerRow = null;
        olderBannerBtn = null;
        messagesBox = null;
        turnErrorSlot = null;
        liveSlot = null;
        renderedStart = -1;
        renderedEnd = -1;
        renderedKeys.clear();
        renderedTurnErrorSig = "";
        renderedLiveBusy = false;
        renderedSteerErrorSig = "";
    }

    private void clearContentViews() {
        content.removeAllViews();
    }

    private static void clearSlot(LinearLayout slot) {
        if (slot != null && slot.getChildCount() > 0) {
            slot.removeViews(0, slot.getChildCount());
        }
    }

    private void mountThreadShell() {
        olderBannerRow = Ui.row(this);
        olderBannerRow.setGravity(Gravity.CENTER);
        olderBannerRow.setPadding(0, dp(4), 0, dp(6));
        olderBannerBtn = Ui.mediumLabel(this, getString(R.string.session_older), 12f, Ui.accent(this));
        olderBannerBtn.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 999));
        olderBannerBtn.setPadding(dp(14), dp(6), dp(14), dp(6));
        Ui.clickable(olderBannerBtn, Async.click(olderLoadAction));
        olderBannerRow.addView(olderBannerBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        olderBannerRow.setVisibility(View.GONE);
        content.addView(olderBannerRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        messagesBox = Ui.column(this);
        content.addView(messagesBox, Ui.lp(Ui.MATCH, Ui.WRAP));

        turnErrorSlot = Ui.column(this);
        turnErrorSlot.setVisibility(View.GONE);
        content.addView(turnErrorSlot, Ui.lp(Ui.MATCH, Ui.WRAP));

        liveSlot = Ui.column(this);
        liveSlot.setVisibility(View.GONE);
        content.addView(liveSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        threadShellMounted = true;
    }

    private void rebuildThreadShell(List<String> nextKeys) {
        int prevY = scroll.getScrollY();
        if (scrollController != null) scrollController.beginRebuild();
        if (liveUi != null) liveUi.detachMount();
        resetThreadShell();
        clearContentViews();
        mountThreadShell();

        int total = thread.messages.length();
        int start = AssistantWindowPolicy.windowStart(total, visibleLimit);
        for (int i = start; i < total; i++) {
            JSONObject item = thread.messages.optJSONObject(i);
            View row = item == null ? new View(this) : buildMessageView(item, i);
            messagesBox.addView(row);
            renderedKeys.add(nextKeys.get(i));
        }
        renderedStart = start;
        renderedEnd = total;
        syncOlderBanner();
        syncTurnErrorSlot();
        syncLiveSlot();
        if (scrollController != null) scrollController.endRebuild(false, prevY);
    }

    private void applyIncrementalPlan(AssistantWindowPolicy.ReconcilePlan plan, List<String> nextKeys) {
        if (plan.removeTailCount > 0) {
            int removeStart = Math.max(0, messagesBox.getChildCount() - plan.removeTailCount);
            int actualRemove = messagesBox.getChildCount() - removeStart;
            if (actualRemove > 0) {
                messagesBox.removeViews(removeStart, actualRemove);
            }
            while (renderedKeys.size() > plan.keepPrefixCount) {
                renderedKeys.remove(renderedKeys.size() - 1);
            }
        }
        for (int i = plan.appendStartIndex; i < plan.appendEndIndex; i++) {
            JSONObject item = thread.messages.optJSONObject(i);
            View row = item == null ? new View(this) : buildMessageView(item, i);
            messagesBox.addView(row);
            renderedKeys.add(nextKeys.get(i));
        }
        renderedStart = plan.newRenderedStart;
        renderedEnd = plan.appendEndIndex;
        visibleLimit = Math.max(visibleLimit, renderedEnd - renderedStart);
        syncOlderBanner();
        syncTurnErrorSlot();
        syncLiveSlot();
        if (scrollController != null) {
            scrollController.syncAfterIncrementalUpdate(plan.appendEndIndex > plan.appendStartIndex);
        }
    }

    private void syncTurnErrorSlot() {
        if (turnErrorSlot == null) return;
        AssistantThread.ErrorNotice err = (!thread.busy && thread.turnError != null) ? thread.turnError : null;
        String sig = err == null ? "" : (err.atMs + "|" + err.summary());
        if (sig.equals(renderedTurnErrorSig)) return;
        renderedTurnErrorSig = sig;
        clearSlot(turnErrorSlot);
        if (err == null) {
            turnErrorSlot.setVisibility(View.GONE);
        } else {
            turnErrorSlot.addView(buildTurnErrorCard(err), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
            turnErrorSlot.setVisibility(View.VISIBLE);
        }
    }

    private void syncLiveSlot() {
        if (liveSlot == null) return;
        boolean wantBusy = thread.busy && liveUi != null;
        String steerSig = (wantBusy && thread.steerError != null)
                ? (thread.steerError.atMs + "|" + thread.steerError.summary()) : "";
        if (wantBusy == renderedLiveBusy && steerSig.equals(renderedSteerErrorSig)) return;
        renderedLiveBusy = wantBusy;
        renderedSteerErrorSig = steerSig;
        if (liveUi != null) liveUi.detachMount();
        clearSlot(liveSlot);
        if (!wantBusy) {
            liveSlot.setVisibility(View.GONE);
            return;
        }
        String speaker = (thread.harness != null && !thread.harness.optString("label").isEmpty())
                ? thread.harness.optString("label")
                : getString(R.string.web_assistant);
        LinearLayout liveAnswerCard = buildAssistantCardShell(speaker, null, null, true);
        View steerBanner = thread.steerError != null ? buildSteerErrorBanner(thread.steerError) : null;
        liveUi.mountLiveTimeline(liveSlot, liveAnswerCard, steerBanner);
        liveSlot.setVisibility(View.VISIBLE);
    }

    private void paint() {
        if (!firstFrameReady || isFinishing() || isDestroyed() || thread == null || !thread.isScreenActive()) return;
        syncExpandedScope();
        paintControls();
        if (!thread.loading && !thread.loadingOlderRemote) doneRefreshing();
        if (statusDot != null) {
            boolean avail = thread.harness == null || thread.harness.optBoolean("available", true);
            int dotColor = thread.busy
                    ? Ui.accent(this)
                    : thread.hasActiveError()
                    ? Ui.semErrorSolid(this)
                    : (avail ? Ui.ok(this) : Ui.muted(this));
            if (dotColor != lastStatusDotColor) {
                lastStatusDotColor = dotColor;
                statusDot.setTextColor(dotColor);
            }
            updateHeaderDotPulse(thread.busy);
        }
        if (threadShellMounted) syncOlderBanner();

        if (painted != thread.revision) {
            painted = thread.revision;
            boolean emptyLoading = !thread.loaded && thread.loading && !thread.busy;
            boolean emptyFailure = thread.loadFailure != null && thread.messages.length() == 0 && !thread.busy;
            boolean emptyWelcome = thread.loaded && thread.messages.length() == 0 && !thread.busy && thread.turnError == null;

            if (emptyLoading || emptyFailure || emptyWelcome) {
                pendingRemoteOlderPrepend = false;
                int prevY = scroll.getScrollY();
                if (scrollController != null) scrollController.beginRebuild();
                if (liveUi != null) liveUi.detachMount();
                resetThreadShell();
                if (emptyLoading) {
                    showLoading();
                } else {
                    clearContentViews();
                    if (emptyFailure) {
                        content.addView(stateView(this, thread.loadFailure, Links.reloadRun(this)));
                    } else {
                        visibleLimit = INITIAL_VISIBLE_MESSAGES;
                        renderEmptyWelcome();
                    }
                }
                if (scrollController != null) scrollController.endRebuild(false, prevY);
                return;
            }

            List<String> nextKeys = AssistantWindowPolicy.fingerprintsOf(thread.messages);
            AssistantWindowPolicy.ReconcilePlan plan = threadShellMounted
                    ? AssistantWindowPolicy.reconcile(renderedKeys, renderedStart, nextKeys)
                    : AssistantWindowPolicy.ReconcilePlan.fullRebuild();
            if (plan.kind == AssistantWindowPolicy.ReconcileKind.FULL_REBUILD) {
                rebuildThreadShell(nextKeys);
            } else {
                applyIncrementalPlan(plan, nextKeys);
            }
            if (pendingRemoteOlderPrepend && !thread.loadingOlderRemote) {
                pendingRemoteOlderPrepend = false;
                if (renderedStart > 0) {
                    prependLocalOlder();
                }
            }
            if (pendingOlderLoadAfterRefresh && !thread.loading && !thread.loadingOlderRemote) {
                pendingOlderLoadAfterRefresh = false;
                if (hasOlderMessagesAvailable()) loadOlderMessages();
            }
        }
        if (thread.busy && liveUi != null && liveUi.isMounted()) {
            liveUi.updateLive(thread.live, session.projectId);
        }
    }

    private final AssistantMessageViews.Host messageHost = new AssistantMessageViews.Host() {
        @Override public void onDismissTurnError() { if (thread != null) thread.dismissTurnError(); }
        @Override public void onRetryTurnError() {
            if (scrollController != null) scrollController.onMessageSent();
            if (thread != null) thread.retryTurnError(Accounts.client(session));
        }
        @Override public void onDismissSteerError() { if (thread != null) thread.dismissSteerError(); }
        @Override public void onCopyError(String text) { copyError(text); }
        @Override public void onCopyMessage(String body) { copyMessage(body); }
        @Override public void onSubmitPrompt(String prompt) { submit(prompt); }
        @Override public boolean canRefillPrompt() { return message != null && !session.isReadOnly(); }
        @Override public void onRefillPrompt(String text) {
            if (message == null) return;
            message.setText(text);
            message.setSelection(text.length());
            message.requestFocus();
        }
    };

    private LinearLayout buildTurnErrorCard(AssistantThread.ErrorNotice err) {
        return AssistantMessageViews.buildTurnErrorCard(this, err, messageHost);
    }

    private View buildSteerErrorBanner(AssistantThread.ErrorNotice err) {
        return AssistantMessageViews.buildSteerErrorBanner(this, err, messageHost);
    }

    private void copyError(String text) {
        ClipboardManager clip = (ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
        if (clip != null) {
            clip.setPrimaryClip(ClipData.newPlainText(getString(R.string.assistant_error_title), text));
            toast(getString(R.string.assistant_error_copied));
        }
    }

    private void renderEmptyWelcome() {
        content.addView(
                AssistantMessageViews.buildEmptyWelcome(this, PROMPTS, message != null, messageHost),
                Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private LinearLayout buildAssistantCardShell(String speaker, String when, String copyPayload, boolean live) {
        return AssistantMessageViews.buildAssistantCardShell(this, speaker, when, copyPayload, live, messageHost);
    }

    private View buildMessageView(JSONObject item, int index) {
        return AssistantMessageViews.buildMessageView(this, item, index, liveUi, expandedHistorySections, messageHost);
    }

    private void copyMessage(String body) {
        ClipboardManager clip = (ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
        if (clip != null) {
            clip.setPrimaryClip(ClipData.newPlainText(getString(R.string.web_assistant), body));
            toast(getString(android.R.string.copy));
        }
    }
}
