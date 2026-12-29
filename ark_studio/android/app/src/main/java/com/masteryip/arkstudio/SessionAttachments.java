/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.provider.OpenableColumns;
import android.util.Base64;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

final class SessionAttachments {
    private static final int PICK_IMAGE = 7130;
    private static final int IMAGE_LIMIT = 8 * 1024 * 1024;
    private static final List<String> FORMATS =
            Arrays.asList(
                    "image/png",
                    "image/jpeg",
                    "image/gif",
                    "image/webp",
                    "image/bmp",
                    "image/svg+xml");
    private final RunActivity a;
    private final SessionDialogs dialogs;
    private final String path;
    private List<JSONObject> entries = new ArrayList<>();

    SessionAttachments(RunActivity owner, SessionDialogs dialogs, String path) {
        this.a = owner;
        this.dialogs = dialogs;
        this.path = path;
    }

    void restore(String data) {
        try {
            entries = SessionThread.objects(new JSONArray(data));
        } catch (JSONException ignored) {
            entries.clear();
        }
    }

    String saved() {
        return new JSONArray(entries).toString();
    }

    int count() {
        return entries.size();
    }

    void clear() {
        entries.clear();
    }

    void choose() {
        if (a.session.isReadOnly()) return;
        List<SessionDialogs.Choice> options = new ArrayList<>();
        options.add(
                dialogs.choice(
                        R.string.session_attach_unit,
                        () ->
                                dialogs.prompt(
                                        R.string.session_attach_unit,
                                        "",
                                        uid -> validate("unit", "uid", uid))));
        options.add(dialogs.choice(R.string.session_attach_file, this::files));
        options.add(
                dialogs.choice(
                        R.string.session_attach_text,
                        () ->
                                dialogs.prompt(
                                        R.string.session_attach_text,
                                        "",
                                        text -> validate("text", "text", text))));
        options.add(dialogs.choice(R.string.session_image, this::pickImage));
        for (JSONObject entry : entries) {
            String label = label(entry);
            options.add(
                    new SessionDialogs.Choice(
                            "− " + label,
                            () -> {
                                entries.remove(entry);
                                a.updateAttachments();
                            }));
        }
        dialogs.choices(R.string.session_attach, options, false);
    }

    private String label(JSONObject entry) {
        return entry.optString(
                "name", entry.optString("uid", entry.optString("path", entry.optString("text"))));
    }

    private void files() {
        a.call(
                com.masteryip.arkstudio.ui.Async.get(a.api, path + "/media"),
                data -> {
                    List<SessionDialogs.Choice> options = new ArrayList<>();
                    for (String group : new String[] {"documents", "media", "other"}) {
                        String kind = "media".equals(group) ? "media" : "file";
                        for (JSONObject file : SessionThread.objects(data.optJSONArray(group))) {
                            String name = file.optString("path");
                            options.add(
                                    new SessionDialogs.Choice(
                                            name, () -> validate(kind, "path", name)));
                        }
                    }
                    dialogs.choices(R.string.session_attach_file, options, true);
                });
    }

    private void validate(String kind, String key, String value) {
        a.call(
                () -> {
                    JSONObject attachment = new JSONObject().put("kind", kind).put(key, value);
                    JSONObject data =
                            a.api.post(
                                    path + "/context/validate",
                                    new JSONObject()
                                            .put("context", new JSONArray().put(attachment)));
                    if (data.getJSONArray("items").length() == 0)
                        throw new IllegalArgumentException(
                                a.getString(R.string.session_attach_invalid));
                    return attachment;
                },
                this::add);
    }

    private void add(JSONObject entry) {
        for (JSONObject prior : entries) if (entry.toString().equals(prior.toString())) return;
        entries.add(entry);
        a.updateAttachments();
    }

    String labelAt(int index){return label(entries.get(index));}
    void removeAt(int index){if(index>=0&&index<entries.size()){entries.remove(index);a.updateAttachments();}}
    void pickImage() {
        if(a.session.isReadOnly()) return;
        int images = 0;
        for (JSONObject entry : entries) if (entry.has("uri")) images++;
        if (images >= 6) {
            a.toast(a.getString(R.string.session_image_limit));
            return;
        }
        Intent intent =
                new Intent(Intent.ACTION_OPEN_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE)
                        .setType("image/*")
                        .putExtra(Intent.EXTRA_MIME_TYPES, FORMATS.toArray(new String[0]));
        a.startActivityForResult(intent, PICK_IMAGE);
    }

    void imageResult(int request, int result, Intent intent) {
        if (request != PICK_IMAGE
                || result != Activity.RESULT_OK
                || intent == null
                || intent.getData() == null) return;
        addExternalImageUri(intent.getData());
    }

    void addExternalImageUri(Uri uri) {
        if (a.session.isReadOnly() || uri == null || !"content".equals(uri.getScheme())) return;
        int images = 0;
        for (JSONObject entry : entries) if (entry.has("uri")) images++;
        if (images >= 6) {
            a.toast(a.getString(R.string.session_image_limit));
            return;
        }
        a.call(
                () -> {
                    String rawMime = a.getContentResolver().getType(uri);
                    String mime = rawMime == null ? "" : rawMime.trim().toLowerCase(java.util.Locale.ROOT);
                    if ("image/jpg".equals(mime)) mime = "image/jpeg";
                    if (!FORMATS.contains(mime))
                        throw new IllegalArgumentException(
                                a.getString(R.string.session_image_limit));
                    String name = "image." + mime.substring(6).replace("+xml", "");
                    try (Cursor cur =
                            a.getContentResolver()
                                    .query(
                                            uri,
                                            new String[] {
                                                OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE
                                            },
                                            null,
                                            null,
                                            null)) {
                        if (cur != null && cur.moveToFirst()) {
                            if (!cur.isNull(0)) name = cur.getString(0);
                            if (!cur.isNull(1) && cur.getLong(1) > IMAGE_LIMIT)
                                throw new IllegalArgumentException(
                                        a.getString(R.string.session_image_limit));
                        }
                    }
                    try {
                        a.getContentResolver()
                                .takePersistableUriPermission(
                                        uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    } catch (SecurityException ignored) {
                        // Temporary read grants from non-persistable pickers stay valid for this session.
                    }
                    return new JSONObject()
                            .put("uri", uri.toString())
                            .put("name", name)
                            .put("mime", mime);
                },
                this::add);
    }

    JSONArray payload() throws Exception {
        JSONArray output = new JSONArray();
        for (JSONObject entry : entries) {
            if (!entry.has("uri")) {
                output.put(entry);
                continue;
            }
            Uri uri = Uri.parse(entry.getString("uri"));
            try (InputStream input = a.getContentResolver().openInputStream(uri);
                    ByteArrayOutputStream bytes = new ByteArrayOutputStream()) {
                if (input == null)
                    throw new IllegalArgumentException(
                            a.getString(R.string.session_attach_invalid));
                byte[] buf = new byte[8192];
                int n;
                while ((n = input.read(buf)) != -1) {
                    if (bytes.size() + n > IMAGE_LIMIT)
                        throw new IllegalArgumentException(
                                a.getString(R.string.session_image_limit));
                    bytes.write(buf, 0, n);
                }
                if (bytes.size() == 0)
                    throw new IllegalArgumentException(a.getString(R.string.session_image_limit));
                String data =
                        "data:"
                                + entry.getString("mime")
                                + ";base64,"
                                + Base64.encodeToString(bytes.toByteArray(), Base64.NO_WRAP);
                output.put(
                        new JSONObject()
                                .put("kind", "image_data")
                                .put("name", entry.getString("name"))
                                .put("data", data));
            }
        }
        return output;
    }
}
