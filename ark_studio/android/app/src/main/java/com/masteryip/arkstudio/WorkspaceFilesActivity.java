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
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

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
        buildFrame(path.isEmpty() ? getString(runId == null ? R.string.web_files : R.string.run_artifacts)
                : path.substring(path.lastIndexOf('/') + 1), true);
        setSubtitle(path.isEmpty() ? (runId == null ? session.projectName : runId) : path);
        if (preview) addAction(getString(R.string.run_save_copy), v -> chooseDestination());
        restoreScroll = state == null ? 0 : state.getInt("scroll_y", 0);
        showLoading();
        reload();
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (scroll != null) state.putInt("scroll_y", scroll.getScrollY());
    }

    private String endpoint(String projectPath, String runSuffix, String target) {
        String base = runId == null ? "/api/workspace/" + projectPath
                : "/api/agent-sessions/" + ArkClient.enc(runId) + "/artifacts" + runSuffix;
        return base + "?path=" + ArkClient.enc(target) + "&project=" + ArkClient.enc(session.projectId);
    }

    @Override protected void reload() {
        String url = preview ? endpoint("file", "/read", path) : endpoint("tree", "", path);
        Async.run(this, Async.get(api, url), result -> {
            doneRefreshing();
            content.removeAllViews();
            if (preview) {
                TextView text = Ui.body(this, result.optString("content"));
                text.setTypeface(Typeface.MONOSPACE);
                text.setTextIsSelectable(true);
                content.addView(text);
            } else {
                renderEntries(result);
            }
            if (restoreScroll > 0) {
                int position = restoreScroll;
                restoreScroll = 0;
                scroll.post(() -> scroll.scrollTo(0, position));
            }
        }, error -> {
            if (preview && (error.getStatus() == 413 || error.getStatus() == 415)) {
                doneRefreshing();
                content.removeAllViews();
                content.addView(Ui.body(this, getString(R.string.run_download_instead)));
            } else {
                showError(error);
            }
        });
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
            Ui.clickable(row, v -> open(target, dir));
            if (dir) {
                ActionSheet.bindLongPress(row, () -> ActionSheet.with(this)
                        .title(name)
                        .subtitle(target)
                        .add(ActionSheet.Item.of("open", getString(R.string.cm_open_folder),
                                R.drawable.ic_web_folder, 1, () -> open(target, true)))
                        .add(ActionSheet.Item.of("copy_path", getString(R.string.run_copy_path),
                                R.drawable.ic_web_copy, 2, () -> {
                                    ActionSheet.copyToClipboard(this, "Path", target);
                                    toast(getString(R.string.cm_copied, target));
                                }))
                        .show());
            } else {
                String rawUrl = api.url(endpoint("raw", "/download", target));
                String ext = target.substring(target.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT);
                boolean isMedia = ext.equals("png") || ext.equals("jpg") || ext.equals("jpeg")
                        || ext.equals("gif") || ext.equals("webp") || ext.equals("bmp")
                        || MediaActivity.isVideo(null, target);
                if (isMedia) {
                    MediaMenu.attach(this, row, rawUrl, name, "", "", true, () -> open(target, false), null);
                } else {
                    ActionSheet.bindLongPress(row, () -> {
                        ActionSheet.Builder sheet = ActionSheet.with(this)
                                .title(name)
                                .subtitle(target)
                                .add(ActionSheet.Item.of("open", getString(R.string.cm_open_file),
                                        R.drawable.ic_web_overview, 1, () -> open(target, false)));
                        if (runId == null) {
                            sheet.add(ActionSheet.Item.of("editor", getString(R.string.cm_open_in_editor),
                                    R.drawable.ic_web_edit, 1, () -> startActivity(
                                            EditorActivity.intent(this, "#/editor?path=" + Uri.encode(target)))));
                        }
                        sheet.add(ActionSheet.Item.of("download", getString(R.string.media_action_download),
                                R.drawable.ic_web_download, 2,
                                () -> MediaDownload.download(this, rawUrl, name, "file")));
                        sheet.add(ActionSheet.Item.of("share", getString(R.string.media_action_share),
                                R.drawable.ic_web_send, 2,
                                () -> MediaDownload.share(this, rawUrl, name, "file")));
                        sheet.add(ActionSheet.Item.of("copy_path", getString(R.string.run_copy_path),
                                R.drawable.ic_web_copy, 3, () -> {
                                    ActionSheet.copyToClipboard(this, "Path", target);
                                    toast(getString(R.string.cm_copied, target));
                                }));
                        sheet.show();
                    });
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
        }, ok -> toast(getString(R.string.run_file_saved)), this::toastError);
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
        String extension = target.substring(target.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT);
        boolean image = !dir && (extension.equals("png") || extension.equals("jpg") || extension.equals("jpeg")
                || extension.equals("gif") || extension.equals("webp") || extension.equals("bmp"));
        if (image || (!dir && MediaActivity.isVideo(null, target))) {
            String url = api.url(endpoint("raw", "/download", target));
            startActivity(MediaActivity.intent(this, url, target, image ? "image" : "video"));
            return;
        }
        Intent next = new Intent(getIntent()).putExtra("path", target).putExtra("preview", !dir);
        startActivity(next);
    }
}
