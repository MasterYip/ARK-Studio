/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.pdf.PdfRenderer;
import android.net.Uri;
import android.os.Bundle;
import android.os.ParcelFileDescriptor;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.api.AttachmentHttpLoader;
import com.masteryip.arkstudio.model.HtmlPreview;
import com.masteryip.arkstudio.model.MediaFormat;
import com.masteryip.arkstudio.model.TextPreview;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.PinchZoomView;
import com.masteryip.arkstudio.ui.Ui;
import com.masteryip.arkstudio.ui.ZoomImageController;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.nio.charset.StandardCharsets;
import java.util.Locale;

/**
 * Authenticated project attachment preview (PDF with pinch/double-tap zoom & page jump, Markdown,
 * Mermaid, plain text, and magic-byte routing for multi-format images). No navigation or auth
 * header crosses origins.
 */
public final class AttachmentActivity extends BaseActivity implements View.OnClickListener {
    static final String EXTRA_PROJECT_ID = "project_id";
    static final String EXTRA_FILENAME = "filename";
    static final String EXTRA_EXT = "ext";
    private static final int TEXT_LIMIT = TextPreview.DEFAULT_LIMIT_BYTES;
    private static final int PDF_LIMIT = 64 * 1024 * 1024;
    private static final int SNIFF_BYTES = 2048;
    private static final int ACT_DOWNLOAD = 1;
    private static final int ACT_MORE = 2;
    private static final int ACT_PDF_FIT = 3;
    private static final int ACT_PDF_PREV = 4;
    private static final int ACT_PDF_NEXT = 5;
    private static final int ACT_PDF_JUMP = 6;
    private static final int ACT_OPEN_WITH = 7;
    private static final int ACT_RETRY = 8;

    private String path, name, targetProjectId, filenameHint, extHint;
    private String detectedKind = "";
    private File pdf;
    private int pageIndex, pages;
    private int renderToken;
    private Bitmap activePageBitmap;
    private LinearLayout pdfContainer;
    private PinchZoomView docZoomView;
    private HtmlPreviewStage htmlStage;
    private ImageView pdfPageView;
    private ProgressBar pdfSpinner;
    private ZoomImageController pdfZoom;
    private TextView pdfPrevBtn, pdfNextBtn, pdfPagePill, pdfZoomPill;

    static Intent intent(Context c, String path, String name) {
        return intent(c, path, name, null);
    }

    static Intent intent(Context c, String path, String name, String projectId) {
        Intent in = new Intent(c, AttachmentActivity.class)
                .putExtra("path", path)
                .putExtra("name", name);
        if (projectId != null && !projectId.trim().isEmpty()) {
            in.putExtra(EXTRA_PROJECT_ID, projectId.trim());
        }
        return in;
    }

    /** Opens an attachment with its real filename / extension hint even when the header title has none. */
    static Intent intent(Context c, String path, String name, String projectId,
                         String filename, String ext) {
        Intent in = intent(c, path, name, projectId);
        if (filename != null && !filename.trim().isEmpty()) in.putExtra(EXTRA_FILENAME, filename.trim());
        if (ext != null && !ext.trim().isEmpty()) in.putExtra(EXTRA_EXT, ext.trim());
        return in;
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        path = getIntent().getStringExtra("path");
        name = getIntent().getStringExtra("name");
        String extraProj = getIntent().getStringExtra(EXTRA_PROJECT_ID);
        targetProjectId = (extraProj != null && !extraProj.trim().isEmpty())
                ? extraProj.trim() : session.projectId;
        filenameHint = getIntent().getStringExtra(EXTRA_FILENAME);
        extHint = getIntent().getStringExtra(EXTRA_EXT);
        if (MediaFormat.isPdfHint("", firstNonEmpty(filenameHint, name, path), extHint)) {
            detectedKind = "pdf";
        } else if (HtmlPreview.isHtmlHint("", filenameHint, extHint, name, path)) {
            detectedKind = "html";
        }
        if (path == null || !path.startsWith("/") || path.startsWith("//")) {
            finish();
            return;
        }
        if (state != null) pageIndex = Math.max(0, state.getInt("page"));
        buildFrame(name, true);
        setSubtitle(session.projectName);
        addIconAction(R.drawable.ic_web_download, getString(R.string.media_action_download), this)
                .setTag(ACT_DOWNLOAD);
        addIconAction(R.drawable.ic_web_more, getString(R.string.media_action_more), this)
                .setTag(ACT_MORE);
        reload();
    }

    @Override
    public void onClick(View v) {
        Object tag = v == null ? null : v.getTag();
        if (!(tag instanceof Integer)) return;
        int act = (Integer) tag;
        String dlName = firstNonEmpty(filenameHint, name);
        String dlKind = detectedKind.isEmpty() ? "file" : detectedKind;
        if (act == ACT_DOWNLOAD) {
            MediaDownload.download(this, api.url(path), dlName, detectedKind, targetProjectId);
        } else if (act == ACT_MORE) {
            openAttachmentMenu();
        } else if (act == ACT_PDF_FIT) {
            if (pdfZoom != null) pdfZoom.fit();
        } else if (act == ACT_PDF_PREV) {
            stepPage(-1);
        } else if (act == ACT_PDF_NEXT) {
            stepPage(1);
        } else if (act == ACT_PDF_JUMP) {
            showPageJumpDialog();
        } else if (act == ACT_OPEN_WITH) {
            MediaDownload.openWith(this, api.url(path), dlName, dlKind, targetProjectId);
        } else if (act == ACT_RETRY) {
            if (pdf != null) {
                //noinspection ResultOfMethodCallIgnored
                pdf.delete();
                pdf = null;
            }
            reload();
        }
    }

    private void openAttachmentMenu() {
        MediaMenu.show(this, new MediaMenu.Item(
                api.url(path), firstNonEmpty(filenameHint, name), detectedKind, MediaDownload.extractMediaRef(path),
                false, null, null, targetProjectId));
    }

    @Override
    protected void onSaveInstanceState(Bundle b) {
        super.onSaveInstanceState(b);
        b.putInt("page", pageIndex);
    }

    private static final class Document {
        String type = "", text = "", filename = "";
        MediaFormat.Kind detected = MediaFormat.Kind.OTHER;
        File pdf;
        HtmlPreview.TokenTarget htmlTokenTarget;
        boolean isText, isHtml, truncated, pdfTooLarge, htmlTooLarge;
    }

    @Override
    protected void reload() {
        if (pdf != null) {
            drawPage();
            return;
        }
        showLoading();
        Async.run(
                this,
                () -> {
                    Document doc = new Document();
                    if (HtmlPreview.isHtmlHint("", filenameHint, extHint, name, path)) {
                        String tokenEp = HtmlPreview.previewTokenEndpoint(path);
                        if (!tokenEp.isEmpty()) {
                            try {
                                ArkClient scoped = targetProjectId.isEmpty() ? api : api.forProject(targetProjectId);
                                JSONObject resp = scoped.copyWithTimeouts(8000, 15000).getFresh(tokenEp);
                                HtmlPreview.TokenTarget target = HtmlPreview.resolvePreviewTokenTarget(
                                        session.serverUrl, resp == null ? "" : resp.optString("url", ""));
                                if (target != null) {
                                    doc.htmlTokenTarget = target;
                                    doc.isHtml = true;
                                    return doc;
                                }
                            } catch (ApiException e) {
                                if (e.isSignedOut()) throw e;
                                // Older servers without preview-token (404/405/501) fall back to local CSP sandbox.
                            }
                        }
                    }
                    HttpURLConnection connection = AttachmentHttpLoader.openWithRedirects(
                            session.serverUrl,
                            api.url(path),
                            session.token,
                            ArkClient.deviceId(),
                            targetProjectId,
                            8000,
                            30000);
                    try {
                        String type = connection.getContentType();
                        doc.type = MediaFormat.cleanMime(type);
                        doc.filename = MediaDownload.parseDispositionFilename(connection.getHeaderField("Content-Disposition"));
                        String detectionName = firstNonEmpty(filenameHint, doc.filename, extHint, name);
                        long contentLen = connection.getContentLengthLong();
                        if (doc.type.startsWith("video/") || doc.type.startsWith("audio/")) {
                            return doc;
                        }
                        boolean htmlByMeta = HtmlPreview.isHtmlHint(
                                doc.type, filenameHint, doc.filename, extHint, name, path);
                        if (htmlByMeta && contentLen > HtmlPreview.HTML_LIMIT_BYTES) {
                            doc.htmlTooLarge = true;
                            return doc;
                        }
                        if (contentLen > PDF_LIMIT) {
                            doc.detected = MediaFormat.detect(doc.type, detectionName, null);
                            if (doc.detected == MediaFormat.Kind.OTHER) {
                                doc.detected = MediaFormat.detect(doc.type, path, null);
                            }
                            if (doc.detected == MediaFormat.Kind.PDF) {
                                doc.pdfTooLarge = true;
                            }
                            return doc;
                        }
                        try (InputStream in = connection.getInputStream()) {
                            byte[] head = readHead(in, SNIFF_BYTES);
                            doc.detected = MediaFormat.detect(doc.type, detectionName, head);
                            if (doc.detected == MediaFormat.Kind.OTHER) {
                                doc.detected = MediaFormat.detect(doc.type, path, head);
                            }
                            if (MediaFormat.isImage(doc.detected)) {
                                return doc;
                            }
                            boolean isPdf = doc.detected == MediaFormat.Kind.PDF;
                            boolean isHtml = !isPdf && (htmlByMeta
                                    || (!TextPreview.hasBinaryHint(doc.type, filenameHint, doc.filename, name, path, extHint)
                                            && !HtmlPreview.hasNonHtmlExplicitExtension(
                                                    filenameHint, doc.filename, extHint, name, path)
                                            && HtmlPreview.looksLikeHtmlBytes(head)));
                            if (isPdf) {
                                doc.pdf = streamToPdfFile(head, in);
                                if (doc.pdf == null) doc.pdfTooLarge = true;
                            } else if (isHtml) {
                                byte[] raw = readBoundedHtmlBytes(head, in);
                                if (raw == null) {
                                    doc.htmlTooLarge = true;
                                } else {
                                    TextPreview.Decoded decoded = TextPreview.decode(raw, false);
                                    if (decoded != null) {
                                        doc.isHtml = true;
                                        doc.text = decoded.text;
                                    }
                                }
                            } else if (!TextPreview.hasBinaryHint(doc.type, filenameHint, doc.filename, name, path, extHint)
                                    || TextPreview.hasKnownTextHint(filenameHint, doc.filename, name, path, extHint)) {
                                byte[] raw = readTextBytes(head, in, doc);
                                TextPreview.Decoded decoded = TextPreview.decode(raw, doc.truncated);
                                if (decoded != null) {
                                    doc.isText = true;
                                    doc.text = decoded.text;
                                }
                            }
                        }
                        return doc;
                    } finally {
                        connection.disconnect();
                    }
                },
                doc -> {
                    doneRefreshing();
                    content.removeAllViews();
                    if (doc.pdf != null) {
                        detectedKind = "pdf";
                        pdf = doc.pdf;
                        drawPage();
                        return;
                    }
                    if (doc.pdfTooLarge) {
                        detectedKind = "pdf";
                        showFallbackActions(getString(R.string.pdf_too_large_hint), "", false, false);
                        return;
                    }
                    if (doc.htmlTooLarge) {
                        detectedKind = "html";
                        showFallbackActions(getString(R.string.html_too_large_hint), "", false, false);
                        return;
                    }
                    if (doc.htmlTokenTarget != null) {
                        detectedKind = "html";
                        ensureHtmlStage().loadTokenPreview(session.serverUrl, doc.htmlTokenTarget);
                        return;
                    }
                    if (doc.isHtml) {
                        detectedKind = "html";
                        ensureHtmlStage().loadLocalHtml(session.serverUrl, doc.text, false);
                        return;
                    }
                    if (MediaFormat.isImage(doc.detected)
                            || doc.type.startsWith("image/")
                            || doc.type.startsWith("video/")
                            || doc.type.startsWith("audio/")) {
                        boolean isImg = MediaFormat.isImage(doc.detected) || doc.type.startsWith("image/");
                        startActivity(MediaActivity.intent(
                                this, api.url(path), name, isImg ? "image" : "video", targetProjectId));
                        finish();
                        return;
                    }
                    if (doc.isText) {
                        String[] hints = {filenameHint, doc.filename, extHint, name, path};
                        View rendered;
                        if (TextPreview.shouldRenderMermaid(doc.type, doc.text, hints)) {
                            rendered = com.masteryip.arkstudio.ui.MarkdownView.render(
                                    this, "```mermaid\n" + doc.text + "\n```", Links.opener(this));
                        } else if (TextPreview.shouldRenderMarkdown(doc.type, doc.text, hints)) {
                            rendered = com.masteryip.arkstudio.ui.MarkdownView.render(
                                    this, doc.text, Links.opener(this));
                        } else {
                            rendered = plainTextView(doc.text);
                        }
                        if (doc.truncated) rendered = withTruncatedNotice(rendered);
                        mountZoomableDoc(rendered);
                        return;
                    }
                    if (!doc.text.isEmpty()) {
                        TextView text = Ui.body(this, doc.text);
                        text.setTextIsSelectable(true);
                        mountZoomableDoc(text);
                    } else {
                        showFallbackActions(getString(R.string.run_download_instead), "", false, false);
                    }
                },
                this::showError);
    }

    private void mountZoomableDoc(View inner) {
        if (refresher != null) refresher.setVisibility(View.GONE);
        if (htmlStage != null) htmlStage.root.setVisibility(View.GONE);
        if (docZoomView == null) {
            docZoomView = new PinchZoomView(this);
            docZoomView.setBackgroundColor(Ui.bg(this));
            stage.addView(docZoomView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        LinearLayout box = Ui.column(this);
        int pad = Ui.dp(this, 16);
        box.setPadding(pad, pad, pad, Ui.dp(this, 28));
        box.addView(inner, Ui.lp(Ui.MATCH, Ui.WRAP));
        docZoomView.setContentView(box);
        docZoomView.setVisibility(View.VISIBLE);
    }

    private HtmlPreviewStage ensureHtmlStage() {
        if (refresher != null) refresher.setVisibility(View.GONE);
        if (docZoomView != null) docZoomView.setVisibility(View.GONE);
        if (pdfContainer != null) pdfContainer.setVisibility(View.GONE);
        if (htmlStage == null) {
            htmlStage = new HtmlPreviewStage(this);
            stage.addView(htmlStage.root, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        htmlStage.root.setVisibility(View.VISIBLE);
        return htmlStage;
    }

    String fetchHtmlSourceForToggle(boolean[] truncatedOut) throws Exception {
        HttpURLConnection conn = AttachmentHttpLoader.openWithRedirects(
                session.serverUrl, api.url(path), session.token,
                ArkClient.deviceId(), targetProjectId, 8000, 30000);
        try (InputStream in = conn.getInputStream()) {
            Document tmp = new Document();
            byte[] raw = readTextBytes(new byte[0], in, tmp);
            if (truncatedOut != null && truncatedOut.length > 0) truncatedOut[0] = tmp.truncated;
            TextPreview.Decoded decoded = TextPreview.decode(raw, tmp.truncated);
            return decoded == null ? "" : decoded.text;
        } finally {
            conn.disconnect();
        }
    }

    private static byte[] readBoundedHtmlBytes(byte[] head, InputStream in) throws IOException {
        int limit = HtmlPreview.HTML_LIMIT_BYTES;
        if (head.length > limit) return null;
        ByteArrayOutputStream out = new ByteArrayOutputStream(Math.max(head.length, 8192));
        out.write(head);
        int total = head.length;
        byte[] buf = new byte[16384];
        int n;
        while (total < limit && (n = in.read(buf, 0, Math.min(buf.length, limit - total))) > 0) {
            out.write(buf, 0, n);
            total += n;
        }
        if (total == limit && in.read() != -1) return null;
        return out.toByteArray();
    }

    private static byte[] readHead(InputStream in, int maxBytes) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream(Math.min(maxBytes, 2048));
        byte[] buf = new byte[Math.min(maxBytes, 2048)];
        int total = 0;
        int n;
        while (total < maxBytes && (n = in.read(buf, 0, Math.min(buf.length, maxBytes - total))) > 0) {
            out.write(buf, 0, n);
            total += n;
        }
        return out.toByteArray();
    }

    private TextView plainTextView(String content) {
        TextView text = Ui.body(this, content.isEmpty() ? getString(R.string.text_preview_empty) : content);
        text.setTypeface(Typeface.MONOSPACE);
        text.setTextSize(13f);
        text.setTextIsSelectable(true);
        text.setLineSpacing(0f, 1.18f);
        return text;
    }

    private View withTruncatedNotice(View inner) {
        LinearLayout box = Ui.column(this);
        box.addView(inner, Ui.lp(Ui.MATCH, Ui.WRAP));
        TextView notice = Ui.small(this, getString(R.string.text_preview_truncated));
        box.addView(notice, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        return box;
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.trim().isEmpty()) return v.trim();
        }
        return "";
    }

    private File streamToPdfFile(byte[] head, InputStream in) throws IOException {
        File file = File.createTempFile("ark-pdf-", ".pdf", getCacheDir());
        try (OutputStream out = new FileOutputStream(file)) {
            out.write(head);
            int total = head.length;
            byte[] buf = new byte[16384];
            int n;
            while (total < PDF_LIMIT && (n = in.read(buf, 0, Math.min(buf.length, PDF_LIMIT - total))) > 0) {
                out.write(buf, 0, n);
                total += n;
            }
            if (total == PDF_LIMIT && in.read() != -1) {
                //noinspection ResultOfMethodCallIgnored
                file.delete();
                return null;
            }
        } catch (IOException failure) {
            //noinspection ResultOfMethodCallIgnored
            file.delete();
            throw failure;
        }
        return file;
    }

    private static byte[] readTextBytes(byte[] head, InputStream in, Document doc) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(Math.max(head.length, 4096));
        int keep = Math.min(head.length, TEXT_LIMIT);
        bytes.write(head, 0, keep);
        int total = keep;
        byte[] buf = new byte[16384];
        int n;
        while (total < TEXT_LIMIT && (n = in.read(buf, 0, Math.min(buf.length, TEXT_LIMIT - total))) > 0) {
            bytes.write(buf, 0, n);
            total += n;
        }
        if (total == TEXT_LIMIT && in.read() != -1) doc.truncated = true;
        return bytes.toByteArray();
    }

    private void ensurePdfStage() {
        if (refresher != null) refresher.setVisibility(View.GONE);
        if (docZoomView != null) docZoomView.setVisibility(View.GONE);
        if (htmlStage != null) htmlStage.root.setVisibility(View.GONE);
        if (pdfContainer != null) {
            pdfContainer.setVisibility(View.VISIBLE);
            return;
        }

        pdfContainer = Ui.column(this);
        pdfContainer.setBackgroundColor(Ui.bg(this));

        FrameLayout canvas = new FrameLayout(this);
        canvas.setBackgroundColor(Ui.isDark(this) ? 0xFF0E131D : 0xFFE8EDF5);

        pdfPageView = new ImageView(this);
        pdfPageView.setScaleType(ImageView.ScaleType.MATRIX);
        pdfPageView.setContentDescription(name == null ? "PDF" : name);
        canvas.addView(pdfPageView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        pdfSpinner = new ProgressBar(this);
        pdfSpinner.setIndeterminateTintList(ColorStateList.valueOf(Ui.accent(this)));
        canvas.addView(pdfSpinner, new FrameLayout.LayoutParams(
                Ui.dp(this, 36), Ui.dp(this, 36), Gravity.CENTER));

        pdfZoomPill = Ui.oneLine(Ui.mediumLabel(this, "", 12f, Color.WHITE));
        pdfZoomPill.setBackground(Ui.rounded(0xCC0F172A, 0x33FFFFFF, this, 999));
        pdfZoomPill.setPadding(Ui.dp(this, 12), Ui.dp(this, 6), Ui.dp(this, 12), Ui.dp(this, 6));
        pdfZoomPill.setVisibility(View.GONE);
        pdfZoomPill.setTag(ACT_PDF_FIT);
        Ui.clickable(pdfZoomPill, this);
        FrameLayout.LayoutParams zLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        zLp.setMargins(0, 0, 0, Ui.dp(this, 12));
        canvas.addView(pdfZoomPill, zLp);

        pdfZoom = new ZoomImageController(
                pdfPageView,
                null,
                () -> {
                    pdfPageView.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
                    openAttachmentMenu();
                },
                delta -> {
                    int next = pageIndex + delta;
                    return pages > 1 && next >= 0 && next < pages;
                },
                delta -> pdfPageView.post(() -> stepPage(delta)),
                scale -> {
                    if (pdfZoomPill == null) return;
                    if (scale > 1.12f) {
                        int pct = Math.round(scale * 100f);
                        pdfZoomPill.setText(getString(R.string.pdf_zoom_reset, pct));
                        pdfZoomPill.setVisibility(View.VISIBLE);
                    } else {
                        pdfZoomPill.setVisibility(View.GONE);
                    }
                });

        pdfContainer.addView(canvas, Ui.lp(Ui.MATCH, 0, 1));
        pdfContainer.addView(Ui.divider(this));

        LinearLayout navBar = Ui.row(this);
        navBar.setGravity(Gravity.CENTER_VERTICAL);
        navBar.setBackgroundColor(Ui.color(this, R.color.ark_bar));
        navBar.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 10));

        pdfPrevBtn = buildPdfNavButton("‹ " + getString(R.string.pdf_prev_page), ACT_PDF_PREV);
        pdfPagePill = Ui.oneLine(Ui.mediumLabel(this, "", 13f, Ui.text(this)));
        pdfPagePill.setGravity(Gravity.CENTER);
        pdfPagePill.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 999));
        pdfPagePill.setPadding(Ui.dp(this, 14), Ui.dp(this, 7), Ui.dp(this, 14), Ui.dp(this, 7));
        pdfPagePill.setTag(ACT_PDF_JUMP);
        Ui.clickable(pdfPagePill, this);
        pdfNextBtn = buildPdfNavButton(getString(R.string.pdf_next_page) + " ›", ACT_PDF_NEXT);

        navBar.addView(pdfPrevBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        navBar.addView(new View(this), Ui.lp(0, 1, 1));
        navBar.addView(pdfPagePill, Ui.lp(Ui.WRAP, Ui.WRAP));
        navBar.addView(new View(this), Ui.lp(0, 1, 1));
        navBar.addView(pdfNextBtn, Ui.lp(Ui.WRAP, Ui.WRAP));

        pdfContainer.addView(navBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        stage.addView(pdfContainer, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }

    private TextView buildPdfNavButton(String label, int actionTag) {
        TextView btn = Ui.oneLine(Ui.mediumLabel(this, label, 13f, Ui.accent(this)));
        btn.setGravity(Gravity.CENTER);
        btn.setBackground(Ui.rounded(Ui.accentSoft(this), 0, this, 999));
        btn.setPadding(Ui.dp(this, 14), Ui.dp(this, 7), Ui.dp(this, 14), Ui.dp(this, 7));
        btn.setTag(actionTag);
        Ui.clickable(btn, this);
        return btn;
    }

    private void stepPage(int delta) {
        if (pages <= 0) return;
        int next = pageIndex + delta;
        if (next < 0 || next >= pages) return;
        pageIndex = next;
        drawPage();
    }

    private void showPageJumpDialog() {
        if (pages <= 1) return;
        EditText input = new EditText(this);
        input.setInputType(InputType.TYPE_CLASS_NUMBER);
        input.setHint(getString(R.string.pdf_jump_hint, pages));
        input.setText(String.valueOf(pageIndex + 1));
        input.setSelection(input.getText().length());
        LinearLayout wrap = Ui.column(this);
        wrap.setPadding(Ui.dp(this, 20), Ui.dp(this, 8), Ui.dp(this, 20), 0);
        wrap.addView(input, Ui.lp(Ui.MATCH, Ui.WRAP));
        new ArkDialogs.Compat(this)
                .setTitle(R.string.pdf_jump_title)
                .setView(wrap)
                .setPositiveButton(android.R.string.ok, (d, w) -> {
                    String raw = input.getText() == null ? "" : input.getText().toString().trim();
                    try {
                        int target = Integer.parseInt(raw) - 1;
                        if (target >= 0 && target < pages && target != pageIndex) {
                            pageIndex = target;
                            drawPage();
                        }
                    } catch (NumberFormatException ignored) {
                        // Ignore invalid input.
                    }
                })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private void syncPdfControls() {
        boolean hasPrev = pageIndex > 0;
        boolean hasNext = pageIndex + 1 < pages;
        if (pdfPrevBtn != null) {
            pdfPrevBtn.setEnabled(hasPrev);
            pdfPrevBtn.setAlpha(hasPrev ? 1f : 0.38f);
        }
        if (pdfNextBtn != null) {
            pdfNextBtn.setEnabled(hasNext);
            pdfNextBtn.setAlpha(hasNext ? 1f : 0.38f);
        }
        if (pdfPagePill != null) {
            pdfPagePill.setText(getString(R.string.pdf_page_counter, pageIndex + 1, Math.max(1, pages)));
            pdfPagePill.setEnabled(pages > 1);
        }
        if (pages > 0) {
            setSubtitle(session.projectName + " · " + (pageIndex + 1) + "/" + pages);
        }
    }

    private void drawPage() {
        ensurePdfStage();
        final int token = ++renderToken;
        if (pdfSpinner != null) pdfSpinner.setVisibility(View.VISIBLE);
        if (pdfPrevBtn != null) pdfPrevBtn.setEnabled(false);
        if (pdfNextBtn != null) pdfNextBtn.setEnabled(false);

        int targetWidth = Math.min(2048, Math.max(960, getResources().getDisplayMetrics().widthPixels * 2));
        Async.run(
                this,
                () -> {
                    try (ParcelFileDescriptor file =
                                    ParcelFileDescriptor.open(pdf, ParcelFileDescriptor.MODE_READ_ONLY);
                            PdfRenderer renderer = new PdfRenderer(file)) {
                        int count = renderer.getPageCount();
                        if (count <= 0) throw new IOException("Empty PDF document");
                        int index = Math.max(0, Math.min(pageIndex, count - 1));
                        try (PdfRenderer.Page page = renderer.openPage(index)) {
                            float scale = Math.min(
                                    (float) targetWidth / Math.max(1, page.getWidth()),
                                    3200f / Math.max(1, page.getHeight()));
                            Bitmap image = Bitmap.createBitmap(
                                    Math.max(1, Math.round(page.getWidth() * scale)),
                                    Math.max(1, Math.round(page.getHeight() * scale)),
                                    Bitmap.Config.ARGB_8888);
                            image.eraseColor(Color.WHITE);
                            page.render(image, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY);
                            return new RenderedPage(image, index, count);
                        }
                    } catch (SecurityException locked) {
                        throw new ApiException(0, "PDF_PASSWORD", locked.getMessage());
                    }
                },
                rendered -> {
                    if (token != renderToken || isFinishing() || isDestroyed()) {
                        rendered.bitmap.recycle();
                        return;
                    }
                    doneRefreshing();
                    if (pdfSpinner != null) pdfSpinner.setVisibility(View.GONE);
                    pageIndex = rendered.index;
                    pages = rendered.count;
                    Bitmap previous = activePageBitmap;
                    activePageBitmap = rendered.bitmap;
                    pdfPageView.setImageBitmap(activePageBitmap);
                    if (previous != null && previous != activePageBitmap && !previous.isRecycled()) {
                        previous.recycle();
                    }
                    if (pdfZoom != null) pdfZoom.fit();
                    syncPdfControls();
                },
                error -> {
                    if (token != renderToken || isFinishing() || isDestroyed()) return;
                    if (pdfSpinner != null) pdfSpinner.setVisibility(View.GONE);
                    boolean passwordLocked = error != null && ("PDF_PASSWORD".equals(error.getCode())
                            || error.getCause() instanceof SecurityException);
                    String headline = passwordLocked
                            ? getString(R.string.pdf_password_protected)
                            : getString(R.string.pdf_render_failed);
                    String detail = error == null || error.getMessage() == null ? "" : error.getMessage().trim();
                    showFallbackActions(headline, detail, true, true);
                });
    }

    private void showFallbackActions(String message, String detail, boolean allowRetry, boolean clearContent) {
        doneRefreshing();
        if (pdfContainer != null) pdfContainer.setVisibility(View.GONE);
        if (docZoomView != null) docZoomView.setVisibility(View.GONE);
        if (htmlStage != null) htmlStage.root.setVisibility(View.GONE);
        if (refresher != null) refresher.setVisibility(View.VISIBLE);
        if (clearContent) content.removeAllViews();
        TextView body = Ui.body(this, message);
        body.setTextIsSelectable(true);
        content.addView(body, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 8));
        if (detail != null && !detail.isEmpty()) {
            content.addView(Ui.small(this, detail), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        }
        Button openWith = Ui.button(this, getString(R.string.media_action_open_with), true, false);
        openWith.setTag(ACT_OPEN_WITH);
        openWith.setOnClickListener(this);
        content.addView(openWith, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
        Button download = Ui.button(this, getString(R.string.media_action_download), false, false);
        download.setTag(ACT_DOWNLOAD);
        download.setOnClickListener(this);
        content.addView(download, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        if (allowRetry) {
            Button retry = Ui.button(this, getString(R.string.retry), false, false);
            retry.setTag(ACT_RETRY);
            retry.setOnClickListener(this);
            content.addView(retry, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
    }

    private static final class RenderedPage {
        final Bitmap bitmap;
        final int index;
        final int count;

        RenderedPage(Bitmap bitmap, int index, int count) {
            this.bitmap = bitmap;
            this.index = index;
            this.count = count;
        }
    }

    @Override
    protected void onActivityResult(int req, int result, Intent data) {
        super.onActivityResult(req, result, data);
        if (req != 75 || result != RESULT_OK || data == null || data.getData() == null) return;
        Uri out = data.getData();
        Async.run(
                this,
                () -> {
                    ArkClient scoped = targetProjectId.isEmpty() ? api : api.forProject(targetProjectId);
                    WorkspaceFilesActivity.copyDocument(this, scoped, path, out);
                    return true;
                },
                Async.toastDone(this, R.string.run_file_saved),
                this);
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onBackPressed() {
        if (htmlStage != null && htmlStage.handleBack()) return;
        super.onBackPressed();
    }

    @Override
    protected void onDestroy() {
        renderToken++;
        if (htmlStage != null) {
            htmlStage.destroy();
            htmlStage = null;
        }
        if (pdfPageView != null) pdfPageView.setImageDrawable(null);
        if (activePageBitmap != null && !activePageBitmap.isRecycled()) {
            activePageBitmap.recycle();
            activePageBitmap = null;
        }
        if (pdf != null) {
            //noinspection ResultOfMethodCallIgnored
            pdf.delete();
        }
        super.onDestroy();
    }
}
