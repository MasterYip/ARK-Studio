/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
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
import android.net.Uri;
import android.provider.OpenableColumns;
import android.text.Editable;
import android.text.InputType;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.util.Base64;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * Bottom-docked Zhihu-style comment/reply composer controller with {@code @} mention picker,
 * multi-image attachment strip, JPEG compression upload, and optimistic resolve toggling for
 * {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailCommentComposer {
    static final int REQ_PICK_COMMENT_IMAGES = 4108;
    private static final int MAX_COMPOSER_IMAGES = 6;
    private static final long MAX_RAW_IMAGE_BYTES = 3L * 1024 * 1024;

    private final SimpleFeedDetailActivity host;
    private final List<Uri> pendingComposerImages = new ArrayList<>();
    private AppCompatDialog activeComposerDialog;
    private HorizontalScrollView composerImageStripScroll;
    private LinearLayout composerImageStripRow;
    private ImageView composerImageBtn;
    private RecentImagePreviewHelper recentComposerHelper;
    private Runnable composerStateUpdater;
    private boolean composerSending = false;

    /** Hardware keyboard policy for multiline comment/reply input on tablet keyboards. */
    static boolean shouldSubmitOnEnter(
            int action, int repeatCount, int metaState,
            boolean hasContent, boolean sending) {
        return action == KeyEvent.ACTION_DOWN && repeatCount == 0 && hasContent && !sending
                && (metaState & (KeyEvent.META_SHIFT_ON | KeyEvent.META_ALT_MASK
                | KeyEvent.META_META_MASK)) == 0;
    }

    SimpleDetailCommentComposer(SimpleFeedDetailActivity host) {
        this.host = host;
    }

    void dismissIfShowing() {
        if (recentComposerHelper != null) {
            recentComposerHelper.onDialogDismissed();
            recentComposerHelper = null;
        }
        if (activeComposerDialog != null) {
            try { activeComposerDialog.dismiss(); } catch (Exception ignored) {}
            activeComposerDialog = null;
        }
    }

    void onHostWindowFocus() {
        if (recentComposerHelper != null && activeComposerDialog != null && activeComposerDialog.isShowing()) {
            recentComposerHelper.onWindowFocusGained();
        }
    }

    void open(
            boolean isReviewGroup,
            long replyToId,
            long rootThreadId,
            String targetAuthor,
            String targetBody) {
        if (host.session == null || host.session.isReadOnly()) return;
        if (isReviewGroup && host.reviewGroupId.isEmpty()) return;
        if (!isReviewGroup && host.unitUid.isEmpty()) return;

        dismissIfShowing();
        pendingComposerImages.clear();
        composerSending = false;

        final AppCompatDialog dialog = new AppCompatDialog(host);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);
        dialog.setCanceledOnTouchOutside(true);
        activeComposerDialog = dialog;

        LinearLayout sheet = Ui.column(host);
        GradientDrawable fill = new GradientDrawable();
        fill.setColor(ZhihuReviewCardView.zhihuSurface(host));
        float r = Ui.dp(host, 16);
        fill.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        fill.setStroke(Ui.hairline(host), Ui.border(host));
        sheet.setBackground(fill);
        sheet.setPadding(Ui.dp(host, 14), Ui.dp(host, 12), Ui.dp(host, 14), Ui.dp(host, 12));

        String cleanAuthor = targetAuthor == null || "null".equals(targetAuthor) ? "" : targetAuthor.trim();
        if (replyToId > 0 && !cleanAuthor.isEmpty()) {
            String quoted = SimpleFeedModel.foldExcerpt(targetBody, 72);
            String quoteLabel = quoted.isEmpty()
                    ? host.getString(R.string.simple_comment_reply_to, cleanAuthor)
                    : host.getString(R.string.simple_composer_reply_quote, cleanAuthor, quoted);
            TextView quotePill = Ui.oneLine(Ui.label(host, quoteLabel, 12f,
                    ZhihuReviewCardView.zhihuMuted(host), false));
            quotePill.setEllipsize(TextUtils.TruncateAt.END);
            quotePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(host), 0, host, 8));
            quotePill.setPadding(Ui.dp(host, 10), Ui.dp(host, 5), Ui.dp(host, 10), Ui.dp(host, 5));
            sheet.addView(quotePill, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }

        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        sheet.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        int inputBoxBg = Ui.isDark(host)
                ? Ui.color(host, R.color.ark_input)
                : ZhihuReviewCardView.zhihuPillBg(host);
        LinearLayout inputCard = Ui.row(host);
        inputCard.setGravity(Gravity.TOP);
        inputCard.setBackground(Ui.rounded(inputBoxBg, 0, host, 12));
        inputCard.setPadding(Ui.dp(host, 10), Ui.dp(host, 10), Ui.dp(host, 8), Ui.dp(host, 10));

        String meDisplay = MainActivity.displayUser(host.session);
        View avatar = ZhihuReviewCardView.monogramAvatar(host, meDisplay, 24);
        inputCard.addView(avatar, Ui.margins(host, Ui.dp(host, 24), Ui.dp(host, 24), 0, 2, 8, 0));

        final EditText input = new EditText(host);
        input.setBackground(null);
        input.setTextSize(15f);
        input.setTextColor(ZhihuReviewCardView.zhihuTitle(host));
        input.setHintTextColor(ZhihuReviewCardView.zhihuMuted(host));
        input.setGravity(Gravity.TOP | Gravity.START);
        input.setInputType(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        input.setMinLines(3);
        input.setMaxLines(3);
        input.setMinHeight(Ui.dp(host, 68));
        input.setPadding(0, Ui.dp(host, 1), Ui.dp(host, 4), Ui.dp(host, 2));
        input.setLineSpacing(0f, 1.25f);
        String hintText = (replyToId > 0 && !cleanAuthor.isEmpty())
                ? host.getString(R.string.simple_composer_reply_hint, meDisplay, cleanAuthor)
                : host.getString(R.string.simple_action_comment_hint);
        input.setHint(hintText);
        inputCard.addView(input, Ui.lp(0, Ui.WRAP, 1f));

        final boolean[] expanded = {false};
        final ImageView expandBtn = new ImageView(host);
        expandBtn.setImageResource(R.drawable.ic_zhihu_expand);
        expandBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(host));
        expandBtn.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int expPad = Ui.dp(host, 5);
        expandBtn.setPadding(expPad, expPad, expPad, expPad);
        expandBtn.setContentDescription(host.getString(R.string.simple_composer_expand_desc));
        Ui.clickable(expandBtn, v -> {
            expanded[0] = !expanded[0];
            if (expanded[0]) {
                input.setMinLines(7);
                input.setMaxLines(7);
                input.setMinHeight(Ui.dp(host, 160));
                expandBtn.setColorFilter(ZhihuReviewCardView.zhihuBlue(host));
            } else {
                input.setMinLines(3);
                input.setMaxLines(3);
                input.setMinHeight(Ui.dp(host, 68));
                expandBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(host));
            }
            input.requestLayout();
        });
        inputCard.addView(expandBtn, Ui.lp(Ui.dp(host, 28), Ui.dp(host, 28)));
        recentComposerHelper = new RecentImagePreviewHelper(host, this::addComposerImage, null);
        sheet.addView(recentComposerHelper.buildHeaderSlot(8), Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.addView(inputCard, Ui.lp(Ui.MATCH, Ui.WRAP));

        composerImageStripScroll = new HorizontalScrollView(host);
        composerImageStripScroll.setHorizontalScrollBarEnabled(false);
        composerImageStripScroll.setVisibility(View.GONE);
        composerImageStripRow = Ui.row(host);
        composerImageStripScroll.addView(composerImageStripRow,
                new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
        sheet.addView(composerImageStripScroll, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        LinearLayout toolbar = Ui.row(host);
        toolbar.setGravity(Gravity.CENTER_VERTICAL);

        final MentionPicker mentionPicker =
                MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);

        TextView mentionBtn = Ui.mediumLabel(host, "@", 20f, ZhihuReviewCardView.zhihuMuted(host));
        mentionBtn.setGravity(Gravity.CENTER);
        mentionBtn.setContentDescription(host.getString(R.string.simple_composer_mention_desc));
        Ui.clickable(mentionBtn, v -> {
            if (composerSending) return;
            MentionPicker.insertTriggerAtCursor(input);
            if (mentionPicker != null) mentionPicker.refreshNow();
        });
        toolbar.addView(mentionBtn, Ui.lp(Ui.dp(host, 36), Ui.dp(host, 36)));

        composerImageBtn = new ImageView(host);
        composerImageBtn.setImageResource(R.drawable.ic_zhihu_image);
        composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(host));
        composerImageBtn.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int imgPad = Ui.dp(host, 7);
        composerImageBtn.setPadding(imgPad, imgPad, imgPad, imgPad);
        composerImageBtn.setContentDescription(host.getString(R.string.simple_composer_image_desc));
        Ui.clickable(composerImageBtn, v -> {
            if (composerSending) return;
            if (pendingComposerImages.size() >= MAX_COMPOSER_IMAGES) {
                host.toast(host.getString(R.string.simple_composer_max_images, MAX_COMPOSER_IMAGES));
                return;
            }
            Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("image/*")
                    .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
            host.startActivityForResult(pick, REQ_PICK_COMMENT_IMAGES);
        });
        toolbar.addView(composerImageBtn, Ui.margins(host, Ui.dp(host, 36), Ui.dp(host, 36), 8, 0, 0, 0));

        toolbar.addView(new View(host), Ui.lp(0, 1, 1f));

        final TextView publishBtn = Ui.oneLine(Ui.label(host,
                host.getString(R.string.simple_comment_publish), 14f, Color.WHITE, true));
        publishBtn.setGravity(Gravity.CENTER);
        publishBtn.setMinWidth(Ui.dp(host, 68));
        publishBtn.setPadding(Ui.dp(host, 18), 0, Ui.dp(host, 18), 0);
        toolbar.addView(publishBtn, Ui.lp(Ui.WRAP, Ui.dp(host, 34)));
        sheet.addView(toolbar, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));

        input.setOnKeyListener((view, keyCode, event) -> {
            if (keyCode != KeyEvent.KEYCODE_ENTER) return false;
            boolean hasContent = !input.getText().toString().trim().isEmpty()
                    || !pendingComposerImages.isEmpty();
            if (!shouldSubmitOnEnter(event.getAction(), event.getRepeatCount(), event.getMetaState(),
                    hasContent, composerSending)) return false;
            publishBtn.performClick();
            return true;
        });

        composerStateUpdater = () -> {
            boolean hasText = !input.getText().toString().trim().isEmpty();
            boolean hasImages = !pendingComposerImages.isEmpty();
            boolean canSend = !composerSending && (hasText || hasImages);
            publishBtn.setEnabled(canSend);
            int blue = Ui.primaryBtn(host);
            if (composerSending) {
                publishBtn.setText(R.string.simple_comment_sending);
                publishBtn.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(blue, 145), 0, host, 999));
                publishBtn.setTextColor(Color.WHITE);
            } else {
                publishBtn.setText(R.string.simple_comment_publish);
                if (canSend) {
                    publishBtn.setBackground(Ui.rounded(blue, 0, host, 999));
                    publishBtn.setTextColor(Color.WHITE);
                } else {
                    publishBtn.setBackground(Ui.rounded(
                            ColorUtils.setAlphaComponent(blue, Ui.isDark(host) ? 84 : 96), 0, host, 999));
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
            if (recentComposerHelper != null) recentComposerHelper.onMessageSent();

            composerSending = true;
            input.setEnabled(false);
            if (composerStateUpdater != null) composerStateUpdater.run();

            final String targetUnit = isReviewGroup ? null : (host.unitUid.isEmpty() ? null : host.unitUid);
            Async.run(host, () -> {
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
                    throw new IOException(host.getString(R.string.needs_reason_required));
                }
                if (isReviewGroup) {
                    return host.api.forProject(host.effectiveProjectId()).post(
                            "/api/reviews/" + ArkClient.enc(host.reviewGroupId) + "/comments",
                            new JSONObject().put("body", finalBody));
                }
                JSONObject payload = replyToId > 0
                        ? SimpleCommentModel.buildReplyPayload(replyToId, finalBody)
                        : new JSONObject().put("body", finalBody).put("kind", "comment");
                if (payload == null) {
                    throw new IOException(host.getString(R.string.needs_reason_required));
                }
                return host.api.post("/api/units/" + ArkClient.enc(host.unitUid) + "/comments", payload);
            }, ok -> {
                composerSending = false;
                pendingComposerImages.clear();
                if (activeComposerDialog == dialog) {
                    dialog.dismiss();
                }
                if (!isReviewGroup && replyToId > 0) {
                    long expandId = rootThreadId > 0 ? rootThreadId : replyToId;
                    if (expandId > 0) host.expandedReplyThreads.add(expandId);
                }
                ArkClient.clearReadCache();
                SimpleFeedCache.markStale();
                BadgeStore.get().invalidate();
                SimpleFeedDetailActivity.mutationVersion++;
                if (replyToId > 0) {
                    host.toast(host.getString(R.string.home_reply_sent));
                } else {
                    host.toast(host.getString(R.string.needs_commented,
                            isReviewGroup ? host.reviewGroupId : host.unitUid));
                }
                host.reload();
            }, err -> {
                composerSending = false;
                input.setEnabled(true);
                if (composerStateUpdater != null) composerStateUpdater.run();
                host.toastError(err);
            });
        });

        dialog.setContentView(sheet);
        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setGravity(Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            int maxW = Ui.dp(host, 560);
            int screenW = host.getResources().getDisplayMetrics().widthPixels;
            win.setLayout(screenW > maxW ? maxW : ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT);
            win.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
                    | WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_VISIBLE);
        }
        dialog.setOnShowListener(d -> {
            final RecentImagePreviewHelper helper = recentComposerHelper;
            if (helper != null) helper.attach();
            input.requestFocus();
            input.post(() -> {
                InputMethodManager imm = (InputMethodManager) host.getSystemService(Context.INPUT_METHOD_SERVICE);
                if (imm != null) imm.showSoftInput(input, InputMethodManager.SHOW_IMPLICIT);
                if (helper != null) helper.onWindowFocusGained();
            });
        });
        dialog.setOnDismissListener(d -> {
            if (recentComposerHelper != null) {
                recentComposerHelper.onDialogDismissed();
                recentComposerHelper = null;
            }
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

    private void addComposerImage(Uri uri) {
        if (uri == null || pendingComposerImages.contains(uri)) return;
        if (pendingComposerImages.size() >= MAX_COMPOSER_IMAGES) {
            host.toast(host.getString(R.string.simple_composer_max_images, MAX_COMPOSER_IMAGES));
            return;
        }
        pendingComposerImages.add(uri);
        refreshComposerImageStrip();
    }

    void handleActivityResult(int requestCode, int resultCode, Intent data) {
        if (requestCode != REQ_PICK_COMMENT_IMAGES || resultCode != Activity.RESULT_OK || data == null) return;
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
            host.toast(host.getString(R.string.simple_composer_max_images, MAX_COMPOSER_IMAGES));
        }
        refreshComposerImageStrip();
    }

    private void refreshComposerImageStrip() {
        if (composerImageStripRow == null || composerImageStripScroll == null) return;
        composerImageStripRow.removeAllViews();
        if (pendingComposerImages.isEmpty()) {
            composerImageStripScroll.setVisibility(View.GONE);
            if (composerImageBtn != null) {
                composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuMuted(host));
            }
            if (composerStateUpdater != null) composerStateUpdater.run();
            return;
        }
        composerImageStripScroll.setVisibility(View.VISIBLE);
        if (composerImageBtn != null) {
            composerImageBtn.setColorFilter(ZhihuReviewCardView.zhihuBlue(host));
        }
        int tilePx = Ui.dp(host, 64);
        for (int i = 0; i < pendingComposerImages.size(); i++) {
            final Uri uri = pendingComposerImages.get(i);
            FrameLayout tile = new FrameLayout(host);
            tile.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), Ui.border(host), host, 8));
            tile.setClipToOutline(true);

            final ImageView thumb = new ImageView(host);
            thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
            tile.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            Async.run(host, () -> decodeComposerThumbnail(host, uri, tilePx * 2), bmp -> {
                if (bmp != null) thumb.setImageBitmap(bmp);
            }, Async.ignoreErr());

            TextView removeBtn = Ui.label(host, "×", 12f, Color.WHITE, true);
            removeBtn.setGravity(Gravity.CENTER);
            GradientDrawable badgeBg = new GradientDrawable();
            badgeBg.setShape(GradientDrawable.OVAL);
            badgeBg.setColor(0xB80F172A);
            removeBtn.setBackground(badgeBg);
            removeBtn.setContentDescription(host.getString(R.string.simple_composer_remove_image));
            Ui.clickable(removeBtn, v -> {
                if (composerSending) return;
                pendingComposerImages.remove(uri);
                refreshComposerImageStrip();
            });
            FrameLayout.LayoutParams rLp = new FrameLayout.LayoutParams(
                    Ui.dp(host, 20), Ui.dp(host, 20), Gravity.TOP | Gravity.END);
            rLp.setMargins(0, Ui.dp(host, 3), Ui.dp(host, 3), 0);
            tile.addView(removeBtn, rLp);

            composerImageStripRow.addView(tile, Ui.margins(host, tilePx, tilePx, 0, 0, 8, 0));
        }
        if (composerStateUpdater != null) composerStateUpdater.run();
    }

    static Bitmap decodeComposerThumbnail(Context context, Uri uri, int targetPx) {
        try {
            BitmapFactory.Options bounds = new BitmapFactory.Options();
            bounds.inJustDecodeBounds = true;
            try (InputStream in = context.getContentResolver().openInputStream(uri)) {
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
            try (InputStream in = context.getContentResolver().openInputStream(uri)) {
                return in == null ? null : BitmapFactory.decodeStream(in, null, opts);
            }
        } catch (Exception ignored) {
            return null;
        }
    }

    private String uploadCommentImage(String targetUnit, Uri uri) throws Exception {
        String rawMime = host.getContentResolver().getType(uri);
        String mime = (rawMime == null || rawMime.trim().isEmpty())
                ? "image/jpeg" : rawMime.trim().toLowerCase(Locale.ROOT);
        String fileName = UnitImageUpload.fileName(host, uri, mime);
        long fileSize = queryUriSize(uri);
        boolean compressible = mime.matches("image/(png|jpe?g|webp)");

        JSONObject res = (fileSize > MAX_RAW_IMAGE_BYTES && compressible)
                ? uploadCompressedJpeg(targetUnit, uri, fileName)
                : UnitImageUpload.upload(host, targetUnit, uri, mime, fileName);
        int mediaId = res.optInt("id",
                res.optJSONObject("media") != null ? res.optJSONObject("media").optInt("id", 0) : 0);
        if (mediaId <= 0) {
            throw new IOException(host.getString(R.string.session_attach_invalid));
        }
        String alt = ProjectMessageImages.alt(fileName);
        return targetUnit != null
                ? "![" + alt + "](/api/media/" + mediaId + "/raw)"
                : "![" + alt + "](/api/media/project/" + mediaId + "/raw)";
    }

    private long queryUriSize(Uri uri) {
        try (Cursor c = host.getContentResolver().query(uri, new String[]{OpenableColumns.SIZE}, null, null, null)) {
            if (c != null && c.moveToFirst() && !c.isNull(0)) return c.getLong(0);
        } catch (Exception ignored) {}
        return 0L;
    }

    private JSONObject uploadCompressedJpeg(String targetUnit, Uri uri, String name) throws Exception {
        BitmapFactory.Options bounds = new BitmapFactory.Options();
        bounds.inJustDecodeBounds = true;
        try (InputStream in = host.getContentResolver().openInputStream(uri)) {
            if (in == null) throw new IOException(host.getString(R.string.share_image_unreadable));
            BitmapFactory.decodeStream(in, null, bounds);
        }
        int longest = Math.max(bounds.outWidth, bounds.outHeight);
        if (longest <= 0) throw new IOException(host.getString(R.string.share_image_unreadable));
        BitmapFactory.Options decode = new BitmapFactory.Options();
        decode.inSampleSize = 1;
        while (longest / decode.inSampleSize > 4800) decode.inSampleSize *= 2;
        Bitmap source;
        try (InputStream in = host.getContentResolver().openInputStream(uri)) {
            source = in == null ? null : BitmapFactory.decodeStream(in, null, decode);
        }
        if (source == null) throw new IOException(host.getString(R.string.share_image_unreadable));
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
                throw new IOException(host.getString(R.string.share_image_unreadable));
            }
            if (out.size() > 12 * 1024 * 1024) {
                throw new IOException(host.getString(R.string.share_image_too_large));
            }
            JSONObject payload = new JSONObject()
                    .put("filename", name.replaceFirst("\\.[^.]+$", "") + ".jpg")
                    .put("mime", "image/jpeg")
                    .put("caption", name)
                    .put("data", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
            if (targetUnit != null) payload.put("unit", targetUnit);
            return host.api.post(targetUnit == null ? "/api/media/project/upload" : "/api/media/upload", payload);
        } finally {
            outBmp.recycle();
            source.recycle();
        }
    }

    void toggleResolveComment(long commentId, boolean resolved) {
        mutateLocalCommentResolved(commentId, resolved);
        host.paintZhihuComments();
        SimpleFeedDetailActivity.mutationVersion++;
        final boolean isGroup = host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP
                && !host.reviewGroupId.isEmpty();
        Async.run(host,
                Async.postKv(host.api.forProject(host.effectiveProjectId()),
                        isGroup
                                ? ("/api/reviews/" + ArkClient.enc(host.reviewGroupId) + "/comments/" + commentId + "/resolve")
                                : ("/api/units/" + ArkClient.enc(host.unitUid) + "/comments/" + commentId + "/resolve"),
                        "resolved", resolved),
                ok -> {
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                },
                err -> {
                    mutateLocalCommentResolved(commentId, !resolved);
                    host.paintZhihuComments();
                    host.toastError(err);
                });
    }

    private void mutateLocalCommentResolved(long commentId, boolean resolved) {
        JSONArray arr = host.loadedUnit != null ? host.loadedUnit.optJSONArray("comments")
                : (host.initialRawItem != null ? host.initialRawItem.optJSONArray("comments") : null);
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject c = arr.optJSONObject(i);
            if (c != null && c.optLong("id", -1L) == commentId) {
                try {
                    c.put("resolved", resolved);
                } catch (JSONException ignored) {}
                break;
            }
        }
    }
}
