/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Intent;
import android.net.Uri;
import android.text.InputType;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONObject;

final class NodeAttachments {
    private NodeAttachments() {}

    static void add(NodeActivity a) {
        LinearLayout form = Ui.column(a);
        EditText url = Ui.input(a, a.getString(R.string.ni_media_url), InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        EditText kind = Ui.input(a, a.getString(R.string.ni_media_kind), InputType.TYPE_CLASS_TEXT);
        EditText caption = Ui.input(a, a.getString(R.string.ni_media_caption), InputType.TYPE_CLASS_TEXT);
        form.addView(Ui.small(a,a.getString(R.string.ni_media_formats)));
        form.addView(url);
        form.addView(kind);
        form.addView(caption);
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.ni_add_media).setView(form)
                .setNegativeButton(R.string.cancel,null).setNeutralButton(R.string.ni_pick_image,null)
                .setPositiveButton(R.string.ni_add_link,null).create();
        dialog.setOnShowListener(ignored -> {
            dialog.getButton(-3).setOnClickListener(v -> {
                a.attachmentCaption = caption.getText().toString().trim();
                Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("image/*")
                        .putExtra(Intent.EXTRA_MIME_TYPES,new String[]{"image/jpeg","image/png","image/gif","image/webp","image/svg+xml"})
                        .addCategory(Intent.CATEGORY_OPENABLE);
                a.startActivityForResult(pick, NodeActivity.PICK_ATTACHMENT);
                dialog.dismiss();
            });
            Button submit = dialog.getButton(-1);
            submit.setOnClickListener(v -> {
                String href=url.getText().toString().trim(), description=caption.getText().toString().trim();
                if(href.isEmpty()) { url.setError(a.getString(R.string.required)); return; }
                String value=kind.getText().toString().trim();
                String format=value.isEmpty() ? (href.matches("(?i).*\\.(png|webp|jpe?g|gif|svg)([?#].*)?") ? "image" : "link") : value;
                submit.setEnabled(false);
                Async.run(a, () -> a.api.post("/api/media",new JSONObject().put("unit",a.uid)
                        .put("url",href).put("kind",format).put("caption",description)), result -> {
                    dialog.dismiss();
                    a.changed();
                }, error -> { submit.setEnabled(true); a.toastError(error); });
            });
        });
        dialog.show();
    }

    static void upload(NodeActivity a, Uri image) {
        String caption=a.attachmentCaption;
        a.attachmentCaption="";
        a.toast(a.getString(R.string.node_uploading));
        a.call(() -> UnitImageUpload.upload(a,a.uid,image,a.getContentResolver().getType(image),caption),result -> a.changed());
    }

    static void remove(NodeActivity a,String endpoint,String label) {
        new ArkDialogs.Platform(a).setTitle(R.string.ni_remove).setMessage(label)
                .setNegativeButton(R.string.cancel,null)
                .setPositiveButton(R.string.ni_remove,(d,w) -> a.call(Async.delete(a.api, endpoint),result -> a.changed())).show();
    }
}
