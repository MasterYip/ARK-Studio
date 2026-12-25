/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.provider.OpenableColumns;
import android.util.Base64;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.Locale;

/** Upload an image selected on the device as an attachment of an existing unit. */
final class UnitImageUpload {
    private static final long MAX_IMAGE = 12L * 1024 * 1024;

    static JSONObject upload(BaseActivity activity, String unit, Uri image, String mime) throws Exception {
        return upload(activity, activity.api, unit, image, mime, "");
    }

    static JSONObject upload(BaseActivity activity, String unit, Uri image, String mime, String caption) throws Exception {
        return upload(activity, activity.api, unit, image, mime, caption);
    }

    static JSONObject upload(BaseActivity activity, ArkClient client, String unit, Uri image, String mime, String caption) throws Exception {
        byte[] bytes;
        try (InputStream in = activity.getContentResolver().openInputStream(image)) {
            if (in == null) throw new ApiException(-1, "CLIENT", activity.getString(R.string.share_image_unreadable));
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buffer = new byte[16384];
            int read;
            while ((read = in.read(buffer)) != -1) {
                out.write(buffer, 0, read);
                if (out.size() > MAX_IMAGE) {
                    throw new ApiException(413, "TOO_LARGE", activity.getString(R.string.share_image_too_large));
                }
            }
            bytes = out.toByteArray();
        }
        JSONObject upload = new JSONObject()
                .put("filename", fileName(activity, image, mime))
                .put("mime", mime)
                .put("data", Base64.encodeToString(bytes, Base64.NO_WRAP))
                .put("caption", caption);
        if(unit!=null)upload.put("unit",unit);
        ArkClient target = client == null ? activity.api : client;
        return target.post(unit==null ? "/api/media/project/upload" : "/api/media/upload", upload);
    }

    /** Display name with an extension the server accepts. */
    static String fileName(Context activity, Uri image, String mime) {
        String name = null;
        try (Cursor cursor = activity.getContentResolver().query(image, new String[]{OpenableColumns.DISPLAY_NAME},
                null, null, null)) {
            if (cursor != null && cursor.moveToFirst()) name = cursor.getString(0);
        } catch (Exception ignored) {
            name = null;
        }
        String ext = extension(mime);
        if (name == null || name.trim().isEmpty()) name = "shared-" + System.currentTimeMillis();
        String lower = name.toLowerCase(Locale.ROOT);
        if (!(lower.endsWith(".jpg") || lower.endsWith(".jpeg") || lower.endsWith(".png") || lower.endsWith(".gif")
                || lower.endsWith(".webp") || lower.endsWith(".svg"))) {
            name = name + "." + ext;
        }
        return name;
    }

    static String extension(String mime) {
        String m = mime == null ? "" : mime.toLowerCase(Locale.ROOT);
        if (m.contains("png")) return "png";
        if (m.contains("gif")) return "gif";
        if (m.contains("webp")) return "webp";
        if (m.contains("svg")) return "svg";
        return "jpg";
    }

}
