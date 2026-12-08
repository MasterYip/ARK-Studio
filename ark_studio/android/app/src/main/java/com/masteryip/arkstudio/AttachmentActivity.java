/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.pdf.PdfRenderer;
import android.net.Uri;
import android.os.Bundle;
import android.os.ParcelFileDescriptor;
import android.widget.*;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import java.io.*;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.Locale;

/** Authenticated project attachment preview. No navigation or auth header crosses origins. */
public final class AttachmentActivity extends BaseActivity {
    static final String EXTRA_PROJECT_ID = "project_id";
    private String path, name, targetProjectId;
    private File pdf;
    private int pageIndex, pages;
    private static final int TEXT_LIMIT = 192 * 1024;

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

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        path = getIntent().getStringExtra("path");
        name = getIntent().getStringExtra("name");
        String extraProj = getIntent().getStringExtra(EXTRA_PROJECT_ID);
        targetProjectId = (extraProj != null && !extraProj.trim().isEmpty())
                ? extraProj.trim() : session.projectId;
        if (path == null || !path.startsWith("/") || path.startsWith("//")) {
            finish();
            return;
        }
        if (state != null) pageIndex = state.getInt("page");
        buildFrame(name, true);
        setSubtitle(session.projectName);
        addIconAction(R.drawable.ic_web_download, getString(R.string.media_action_download),
                v -> MediaDownload.download(this, api.url(path), name, "", targetProjectId));
        addIconAction(R.drawable.ic_web_more, getString(R.string.media_action_more),
                v -> MediaMenu.show(this, new MediaMenu.Item(
                        api.url(path), name, "", MediaDownload.extractMediaRef(path),
                        false, null, null, targetProjectId)));
        reload();
    }

    @Override
    protected void onSaveInstanceState(Bundle b) {
        super.onSaveInstanceState(b);
        b.putInt("page", pageIndex);
    }

    private static final class Document {
        String type = "", text = "";
        File pdf;
    }

    @Override
    protected void reload() {
        if (pdf != null) {
            drawPage();
            return;
        }
        Async.run(
                this,
                () -> {
                    Document doc = new Document();
                    HttpURLConnection connection =
                            (HttpURLConnection) new URL(api.url(path)).openConnection();
                    connection.setConnectTimeout(8000);
                    connection.setReadTimeout(30000);
                    connection.setInstanceFollowRedirects(false);
                    connection.setRequestProperty(ArkClient.TOKEN_HEADER, session.token);
                    if (targetProjectId != null && !targetProjectId.isEmpty()) {
                        connection.setRequestProperty("X-ARK-Project", targetProjectId);
                    }
                    try {
                        int code = connection.getResponseCode();
                        if (code != 200)
                            throw new ApiException(
                                    code, "HTTP_" + code, connection.getResponseMessage());
                        String type = connection.getContentType();
                        doc.type =
                                type == null ? "" : type.toLowerCase(Locale.ROOT).split(";", 2)[0];
                        boolean text =
                                doc.type.startsWith("text/")
                                        || doc.type.contains("json")
                                        || doc.type.contains("xml");
                        boolean isPdf =
                                doc.type.equals("application/pdf")
                                        && connection.getContentLengthLong() <= 64L * 1024 * 1024;
                        if (text || isPdf)
                            try (InputStream in = connection.getInputStream()) {
                                if (isPdf)
                                    doc.pdf =
                                            File.createTempFile("ark-pdf-", ".pdf", getCacheDir());
                                ByteArrayOutputStream bytes = new ByteArrayOutputStream();
                                try (OutputStream out =
                                        isPdf ? new FileOutputStream(doc.pdf) : bytes) {
                                    byte[] buf = new byte[16384];
                                    int total = 0, n, limit = isPdf ? 64 * 1024 * 1024 : TEXT_LIMIT;
                                    while (total < limit
                                            && (n =
                                                            in.read(
                                                                    buf,
                                                                    0,
                                                                    Math.min(
                                                                            buf.length,
                                                                            limit - total)))
                                                    > 0) {
                                        out.write(buf, 0, n);
                                        total += n;
                                    }
                                    if (total == limit && in.read() != -1) {
                                        if (isPdf) {
                                            doc.pdf.delete();
                                            doc.pdf = null;
                                        } else bytes.write("\n…".getBytes(StandardCharsets.UTF_8));
                                    }
                                } catch (IOException failure) {
                                    if (doc.pdf != null) doc.pdf.delete();
                                    throw failure;
                                }
                                if (text) doc.text = bytes.toString("UTF-8");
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
                        pdf = doc.pdf;
                        drawPage();
                        return;
                    }
                    if (doc.type.startsWith("image/")
                            || doc.type.startsWith("video/")
                            || doc.type.startsWith("audio/")) {
                        startActivity(
                                MediaActivity.intent(
                                        this,
                                        api.url(path),
                                        name,
                                        doc.type.startsWith("image/") ? "image" : "video",
                                        targetProjectId));
                        finish();
                        return;
                    }
                    String lowerName = name == null ? "" : name.trim().toLowerCase(Locale.ROOT);
                    boolean isMermaidFile = lowerName.endsWith(".mmd") || lowerName.endsWith(".mermaid");
                    boolean isMarkdownFile = lowerName.endsWith(".md") || lowerName.endsWith(".markdown");
                    if (!doc.text.isEmpty() && (isMermaidFile || isMarkdownFile)) {
                        String renderedSource = isMermaidFile
                                ? "```mermaid\n" + doc.text + "\n```"
                                : doc.text;
                        content.addView(com.masteryip.arkstudio.ui.MarkdownView.render(
                                this, renderedSource, href -> Links.open(this, href)));
                        return;
                    }
                    TextView text =
                            Ui.body(
                                    this,
                                    doc.text.isEmpty()
                                            ? getString(R.string.run_download_instead)
                                            : doc.text);
                    text.setTextIsSelectable(true);
                    content.addView(text);
                },
                this::showError);
    }

    private void drawPage() {
        int width = Math.min(1600, Math.max(480, getResources().getDisplayMetrics().widthPixels));
        Async.run(
                this,
                () -> {
                    try (ParcelFileDescriptor file =
                                    ParcelFileDescriptor.open(
                                            pdf, ParcelFileDescriptor.MODE_READ_ONLY);
                            PdfRenderer renderer = new PdfRenderer(file)) {
                        pages = renderer.getPageCount();
                        int index = Math.max(0, Math.min(pageIndex, pages - 1));
                        try (PdfRenderer.Page page = renderer.openPage(index)) {
                            float scale =
                                    Math.min(
                                            (float) width / page.getWidth(),
                                            2400f / page.getHeight());
                            Bitmap image =
                                    Bitmap.createBitmap(
                                            Math.max(1, (int) (page.getWidth() * scale)),
                                            Math.max(1, (int) (page.getHeight() * scale)),
                                            Bitmap.Config.ARGB_8888);
                            image.eraseColor(android.graphics.Color.WHITE);
                            page.render(
                                    image, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY);
                            return image;
                        }
                    }
                },
                image -> {
                    doneRefreshing();
                    content.removeAllViews();
                    LinearLayout nav = Ui.row(this);
                    content.addView(nav);
                    Button prev = Ui.button(this, "‹", false, false),
                            next = Ui.button(this, "›", false, false);
                    nav.addView(prev);
                    nav.addView(
                            Ui.body(this, (pageIndex + 1) + " / " + pages), Ui.lp(0, Ui.WRAP, 1));
                    nav.addView(next);
                    prev.setEnabled(pageIndex > 0);
                    next.setEnabled(pageIndex + 1 < pages);
                    prev.setOnClickListener(
                            v -> {
                                prev.setEnabled(false);
                                next.setEnabled(false);
                                pageIndex--;
                                drawPage();
                            });
                    next.setOnClickListener(
                            v -> {
                                prev.setEnabled(false);
                                next.setEnabled(false);
                                pageIndex++;
                                drawPage();
                            });
                    ImageView sheet = new ImageView(this);
                    sheet.setAdjustViewBounds(true);
                    sheet.setImageBitmap(image);
                    MediaMenu.attach(this, sheet, api.url(path), name, "document",
                            MediaDownload.extractMediaRef(path), false, null, null,
                            targetProjectId.isEmpty() ? null : targetProjectId);
                    content.addView(sheet);
                },
                this::showError);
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
                ok -> toast(getString(R.string.run_file_saved)),
                this::toastError);
    }

    @Override
    protected void onDestroy() {
        if (pdf != null) pdf.delete();
        super.onDestroy();
    }
}
