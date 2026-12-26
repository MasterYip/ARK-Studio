/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Bundle;
import android.text.format.Formatter;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.MediaFormat;
import com.masteryip.arkstudio.model.TextPreview;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.PinchZoomView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Locale;

/** Project files or a run's artifact directory. Each opened folder keeps its own back-stack entry. */
public class WorkspaceFilesActivity extends BaseActivity {
    private static final int SAVE_FILE = 1;
    private int restoreScroll;
    private String runId;
    private String path;
    private boolean preview;
    private PinchZoomView previewZoom;

    static Intent intent(Context c) {
        return new Intent(c, WorkspaceFilesActivity.class);
    }

    static Intent forRun(Context c, String id) {
        return intent(c).putExtra("run", id);
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        Intent in = getIntent();
        runId = in.getStringExtra("run");
        path = in.getStringExtra("path");
        if (path == null) path = "";
        preview = in.getBooleanExtra("preview", false);
        if (preview && !path.isEmpty()) {
            int route = com.masteryip.arkstudio.model.PdfRouting.classifyWorkspacePreview(path);
            if (route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_PDF
                    || route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_HTML) {
                String label = path.substring(path.lastIndexOf('/') + 1);
                String ext = route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_HTML ? "html" : "pdf";
                startActivity(AttachmentActivity.intent(
                        this, endpoint("raw", "/download", path), label, session.projectId, label, ext));
                finish();
                return;
            }
            if (route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_IMAGE
                    || route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_VIDEO) {
                String url = api.url(endpoint("raw", "/download", path));
                startActivity(MediaActivity.intent(
                        this, url, path,
                        route == com.masteryip.arkstudio.model.PdfRouting.ROUTE_IMAGE ? "image" : "video"));
                finish();
                return;
            }
        }
        buildFrame(path.isEmpty() ? getString(runId == null ? R.string.web_files : R.string.run_artifacts)
                : path.substring(path.lastIndexOf('/') + 1), true);
        setSubtitle(path.isEmpty() ? (runId == null ? session.projectName : runId) : path);
        if (preview) addAction(getString(R.string.run_save_copy), new EntryAct(this, 0, null, null, null));
        restoreScroll = state == null ? 0 : state.getInt("scroll_y", 0);
        showLoading();
        reload();
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (previewZoom != null) state.putInt("scroll_y", previewZoom.getDocumentScrollY());
        else if (scroll != null) state.putInt("scroll_y", scroll.getScrollY());
    }

    private String endpoint(String projectPath, String runSuffix, String target) {
        String base = runId == null ? "/api/workspace/" + projectPath
                : "/api/agent-sessions/" + ArkClient.enc(runId) + "/artifacts" + runSuffix;
        return base + "?path=" + ArkClient.enc(target) + "&project=" + ArkClient.enc(session.projectId);
    }

    @Override protected void reload() {
        String url = preview ? endpoint("file", "/read", path) : endpoint("tree", "", path);
        Async.run(this, () -> preview ? loadPreview(url) : api.get(url), result -> {
            doneRefreshing();
            content.removeAllViews();
            if (preview) {
                if (result.optBoolean("_route_pdf", false)) {
                    String label = path.substring(path.lastIndexOf('/') + 1);
                    startActivity(AttachmentActivity.intent(
                            this, endpoint("raw", "/download", path), label, session.projectId, label, "pdf"));
                    finish();
                    return;
                }
                if (com.masteryip.arkstudio.model.HtmlPreview.shouldRenderHtml(
                        "", result.optString("content"), path)) {
                    String label = path.substring(path.lastIndexOf('/') + 1);
                    startActivity(AttachmentActivity.intent(
                            this, endpoint("raw", "/download", path), label, session.projectId, label, "html"));
                    finish();
                    return;
                }
                if (refresher != null) refresher.setVisibility(View.GONE);
                if (previewZoom == null) {
                    previewZoom = new PinchZoomView(this);
                    previewZoom.setBackgroundColor(Ui.bg(this));
                    stage.addView(previewZoom, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                }
                LinearLayout box = Ui.column(this);
                int pad = Ui.dp(this, 16);
                box.setPadding(pad, pad, pad, Ui.dp(this, 28));
                View rendered = buildPreviewView(result.optString("content"));
                if (result.optBoolean("_truncated", false)) {
                    LinearLayout wrap = Ui.column(this);
                    wrap.addView(rendered, Ui.lp(Ui.MATCH, Ui.WRAP));
                    wrap.addView(Ui.small(this, getString(R.string.text_preview_truncated)),
                            Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
                    rendered = wrap;
                }
                box.addView(rendered, Ui.lp(Ui.MATCH, Ui.WRAP));
                previewZoom.setContentView(box);
                if (restoreScroll > 0) {
                    int position = restoreScroll;
                    restoreScroll = 0;
                    previewZoom.post(() -> previewZoom.scrollDocumentToY(position));
                }
            } else {
                renderEntries(result);
                if (restoreScroll > 0) {
                    int position = restoreScroll;
                    restoreScroll = 0;
                    scroll.post(() -> scroll.scrollTo(0, position));
                }
            }
        }, error -> {
            if (preview && (error.getStatus() == 413 || error.getStatus() == 415)) {
                doneRefreshing();
                content.removeAllViews();
                content.addView(Ui.body(this, getString(R.string.run_download_instead)),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 12));
                String label = path.substring(path.lastIndexOf('/') + 1);
                String rawUrl = api.url(endpoint("raw", "/download", path));
                android.widget.Button openWith = Ui.button(this, getString(R.string.media_action_open_with), true, false);
                openWith.setOnClickListener(new EntryAct(this, 1, rawUrl, label, null));
                content.addView(openWith, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            } else {
                showError(error);
            }
        });
    }

    private static final class RawText {
        final byte[] bytes;
        final boolean truncated;

        RawText(byte[] bytes, boolean truncated) {
            this.bytes = bytes;
            this.truncated = truncated;
        }
    }

    private View buildPreviewView(String content) {
        if (TextPreview.shouldRenderMermaid("", content, path)) {
            return com.masteryip.arkstudio.ui.MarkdownView.render(
                    this, "```mermaid\n" + content + "\n```", Links.opener(this));
        }
        if (TextPreview.shouldRenderMarkdown("", content, path)) {
            return com.masteryip.arkstudio.ui.MarkdownView.render(this, content, Links.opener(this));
        }
        TextView text = Ui.body(this, content.isEmpty() ? getString(R.string.text_preview_empty) : content);
        text.setTypeface(Typeface.MONOSPACE);
        text.setTextIsSelectable(true);
        return text;
    }

    /** Reads preview text; falls back to the raw endpoint for non-UTF-8 text (server 415). */
    private JSONObject loadPreview(String readUrl) throws Exception {
        try {
            return api.get(readUrl);
        } catch (ApiException e) {
            if (e.getStatus() != 415) throw e;
            RawText raw = readRawText();
            if (MediaFormat.detectByMagic(raw.bytes) == MediaFormat.Kind.PDF) {
                JSONObject out = new JSONObject();
                out.put("_route_pdf", true);
                return out;
            }
            TextPreview.Decoded decoded = TextPreview.decode(raw.bytes, raw.truncated);
            if (decoded == null) throw e;
            JSONObject out = new JSONObject();
            out.put("content", decoded.text);
            out.put("_truncated", decoded.truncated);
            return out;
        }
    }

    private RawText readRawText() throws Exception {
        String url = api.url(endpoint("raw", "/download", path));
        HttpURLConnection connection = (HttpURLConnection) new URL(url).openConnection();
        try {
            connection.setInstanceFollowRedirects(false);
            connection.setConnectTimeout(8000);
            connection.setReadTimeout(30000);
            connection.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
            connection.setRequestProperty(ArkClient.TOKEN_HEADER, api.getToken());
            connection.setRequestProperty(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
            String projectScope = api.getProjectScope();
            if (projectScope != null && !projectScope.isEmpty()) {
                connection.setRequestProperty("X-ARK-Project", projectScope);
            }
            int status = connection.getResponseCode();
            if (status != 200) throw new ApiException(status, "HTTP_" + status, connection.getResponseMessage());
            int limit = TextPreview.DEFAULT_LIMIT_BYTES;
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            boolean truncated = false;
            try (InputStream in = connection.getInputStream()) {
                byte[] buffer = new byte[16384];
                int count;
                while (out.size() < limit && (count = in.read(buffer, 0, Math.min(buffer.length, limit - out.size()))) > 0) {
                    out.write(buffer, 0, count);
                }
                if (out.size() == limit && in.read() != -1) truncated = true;
            }
            return new RawText(out.toByteArray(), truncated);
        } finally {
            connection.disconnect();
        }
    }

    private void renderEntries(JSONObject result) {
        JSONArray entries = result.optJSONArray("entries");
        if (entries == null || entries.length() == 0) content.addView(Ui.small(this, getString(R.string.folder_empty)));
        for (int i = 0; entries != null && i < entries.length(); i++) {
            JSONObject item = entries.optJSONObject(i);
            if (item == null) continue;
            String name = item.optString("name");
            String target = item.optString("path");
            boolean dir = "dir".equals(item.optString("type"));
            LinearLayout row = Ui.row(this);
            row.setMinimumHeight(Ui.dp(this, 48));
            row.addView(Ui.body(this, name), Ui.lp(0, Ui.WRAP, 1));
            String ago = com.masteryip.arkstudio.ui.Fmt.updatedAgo(this, item);
            String trailing = dir
                    ? (ago.isEmpty() ? "›" : (ago + "  ›"))
                    : (Formatter.formatShortFileSize(this, item.optLong("size"))
                            + (ago.isEmpty() ? "" : (" · " + ago)));
            row.addView(Ui.small(this, trailing));
            Ui.clickable(row, new EntryAct(this, dir ? 2 : 3, target, name, null));
            if (dir) {
                ActionSheet.bindLongPress(row, new EntryAct(this, 6, target, name, null));
            } else {
                String rawUrl = api.url(endpoint("raw", "/download", target));
                MediaFormat.Kind fmt = MediaFormat.detect("", target, null);
                boolean isMedia = MediaFormat.isImage(fmt) || MediaActivity.isVideo(null, target);
                if (isMedia) {
                    MediaMenu.attach(this, row, rawUrl, name, "", "", true,
                            new EntryAct(this, 3, target, name, null), null);
                } else {
                    ActionSheet.bindLongPress(row, new EntryAct(this, 7, target, name, rawUrl));
                }
            }
            content.addView(row);
            content.addView(Ui.divider(this));
        }
        if (result.optBoolean("truncated")) content.addView(Ui.small(this, getString(R.string.folder_truncated)));
    }

    private void chooseDestination() {
        Intent create = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE, path.substring(path.lastIndexOf('/') + 1));
        startActivityForResult(create, SAVE_FILE);
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request != SAVE_FILE || result != RESULT_OK || data == null || data.getData() == null) return;
        Uri destination = data.getData();
        Async.run(this, () -> {
            copyDocument(this, api, endpoint("raw", "/download", path), destination);
            return true;
        }, Async.toastDone(this, R.string.run_file_saved), this);
    }

    static void copyDocument(Context context, ArkClient api, String endpoint, Uri destination) throws IOException, ApiException {
        String url = api.url(endpoint);
        HttpURLConnection connection = (HttpURLConnection) new URL(url).openConnection();
        try {
            connection.setInstanceFollowRedirects(false);
            connection.setConnectTimeout(8000);
            connection.setReadTimeout(30000);
            connection.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
            connection.setRequestProperty(ArkClient.TOKEN_HEADER, api.getToken());
            connection.setRequestProperty(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
            String projectScope = api.getProjectScope();
            if (projectScope != null && !projectScope.isEmpty()) {
                connection.setRequestProperty("X-ARK-Project", projectScope);
            }
            int status = connection.getResponseCode();
            if (status != 200) throw new ApiException(status, "HTTP_" + status, connection.getResponseMessage());
            try (InputStream in = connection.getInputStream();
                 OutputStream out = context.getContentResolver().openOutputStream(destination, "wt")) {
                if (out == null) throw new IOException(context.getString(R.string.run_write_failed));
                byte[] buffer = new byte[32768];
                int count;
                while ((count = in.read(buffer)) != -1) out.write(buffer, 0, count);
            }
        } finally {
            connection.disconnect();
        }
    }

    private void open(String target, boolean dir) {
        MediaFormat.Kind fmt = dir ? MediaFormat.Kind.OTHER : MediaFormat.detect("", target, null);
        boolean image = MediaFormat.isImage(fmt);
        if (image || (!dir && MediaActivity.isVideo(null, target))) {
            String url = api.url(endpoint("raw", "/download", target));
            startActivity(MediaActivity.intent(this, url, target, image ? "image" : "video"));
            return;
        }
        if (fmt == MediaFormat.Kind.PDF || (!dir && com.masteryip.arkstudio.model.HtmlPreview.isHtmlExtension(target))) {
            String label = target.substring(target.lastIndexOf('/') + 1);
            String ext = fmt == MediaFormat.Kind.PDF ? "pdf" : "html";
            startActivity(AttachmentActivity.intent(
                    this, endpoint("raw", "/download", target), label, session.projectId, label, ext));
            return;
        }
        Intent next = new Intent(getIntent()).putExtra("path", target).putExtra("preview", !dir);
        startActivity(next);
    }

    private static final class EntryAct implements View.OnClickListener, Runnable {
        final WorkspaceFilesActivity a;
        final int op;
        final String p1, p2, p3;

        EntryAct(WorkspaceFilesActivity a, int op, String p1, String p2, String p3) {
            this.a = a;
            this.op = op;
            this.p1 = p1;
            this.p2 = p2;
            this.p3 = p3;
        }

        @Override
        public void onClick(View v) {
            run();
        }

        @Override
        public void run() {
            if (op == 0) a.chooseDestination();
            else if (op == 1) MediaDownload.openWith(a, p1, p2, "file");
            else if (op == 2) a.open(p1, true);
            else if (op == 3) a.open(p1, false);
            else if (op == 4) MediaDownload.download(a, p3, p2, "file");
            else if (op == 5) MediaDownload.share(a, p3, p2, "file");
            else if (op == 6) {
                ActionSheet.with(a).title(p2).subtitle(p1)
                        .add(ActionSheet.Item.of("open", a.getString(R.string.cm_open_folder),
                                R.drawable.ic_web_folder, 1, new EntryAct(a, 2, p1, p2, null)))
                        .add(ActionSheet.Item.of("copy_path", a.getString(R.string.run_copy_path),
                                R.drawable.ic_web_copy, 2,
                                ActionSheet.copyAction(a, "Path", p1, a.getString(R.string.media_copied_ref, p1))))
                        .show();
            } else if (op == 7) {
                ActionSheet.Builder sheet = ActionSheet.with(a).title(p2).subtitle(p1)
                        .add(ActionSheet.Item.of("open", a.getString(R.string.cm_open_file),
                                R.drawable.ic_web_overview, 1, new EntryAct(a, 3, p1, p2, null)));
                if (a.runId == null) {
                    sheet.add(ActionSheet.Item.of("editor", a.getString(R.string.cm_open_in_editor),
                            R.drawable.ic_web_edit, 1, com.masteryip.arkstudio.ui.Async.start(
                                    a, EditorActivity.intent(a, "#/editor?path=" + Uri.encode(p1)))));
                }
                sheet.add(ActionSheet.Item.of("download", a.getString(R.string.media_action_download),
                                R.drawable.ic_web_download, 2, new EntryAct(a, 4, p1, p2, p3)))
                        .add(ActionSheet.Item.of("share", a.getString(R.string.media_action_share),
                                R.drawable.ic_web_send, 2, new EntryAct(a, 5, p1, p2, p3)))
                        .add(ActionSheet.Item.of("copy_path", a.getString(R.string.run_copy_path),
                                R.drawable.ic_web_copy, 3,
                                ActionSheet.copyAction(a, "Path", p1, a.getString(R.string.media_copied_ref, p1))))
                        .show();
            }
        }
    }
}
