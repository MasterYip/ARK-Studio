/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.view.Gravity;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONObject;
import java.util.Locale;

/** ARK avatar: initials while the account's versioned image is loading. */
final class UserAvatar extends FrameLayout {
    private final BaseActivity owner;
    private final TextView letters;
    private final ImageView image;
    private final int size;
    private String source = "";

    UserAvatar(BaseActivity owner, String username, int sizeDp) {
        super(owner);
        this.owner = owner;
        size = Ui.dp(owner, sizeDp);
        setClipToOutline(true);
        letters = Ui.label(owner, "", sizeDp * .42f, Color.WHITE, true);
        letters.setGravity(Gravity.CENTER);
        image = new ImageView(owner);
        image.setScaleType(ImageView.ScaleType.CENTER_CROP);
        addView(letters, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT));
        addView(image, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT));
        bind(username, null);
    }

    void bind(String username, JSONObject profile) {
        String name = profile == null ? username : profile.optString("display_name", username).trim();
        if (name.isEmpty()) name = username;
        letters.setText(initials(name));
        int hue = username.toLowerCase(Locale.ROOT).codePoints().reduce(0, (n, ch) -> (31 * n + ch) % 360);
        int color = androidx.core.graphics.ColorUtils.HSLToColor(new float[]{hue, .55f, .45f});
        JSONObject avatar = profile == null ? null : profile.optJSONObject("avatar");
        if (avatar != null && avatar.optString("color").matches("#[a-fA-F0-9]{6}")) {
            color = Color.parseColor(avatar.optString("color"));
        }
        setBackground(Ui.rounded(color, 0, owner, 999));
        String path = avatar != null && "image".equals(avatar.optString("kind")) ? avatar.optString("url") : "";
        if (!path.matches("/?api/users/[^/?#]+/avatar(?:\\?[^#]*)?")) path = "";
        if (source.equals(path)) return;
        source = path;
        image.setTag(null);
        image.setImageDrawable(null);
        if (!path.isEmpty()) Images.load(owner, owner.api, owner.session, owner.api.url(path), size * 2, image);
    }

    void bindDirectAvatarFallback(String username) {
        if (username == null) return;
        String clean = username.trim();
        if (clean.isEmpty() || clean.contains("/") || clean.contains(" ") || owner == null || owner.api == null || owner.session == null) {
            return;
        }
        String path = "/api/users/" + com.masteryip.arkstudio.api.ArkClient.enc(clean) + "/avatar";
        if (source.equals(path)) return;
        source = path;
        image.setTag(null);
        image.setImageDrawable(null);
        Images.load(owner, owner.api, owner.session, owner.api.url(path), size * 2, image);
    }

    private static String initials(String name) {
        if (name.isEmpty()) return "?";
        String[] words = name.replaceFirst("^[\\s._@+\\-]+", "").split("[\\s._@+\\-]+");
        if (words.length > 1) {
            return (words[0].substring(0, words[0].offsetByCodePoints(0, 1)) +
                    words[1].substring(0, words[1].offsetByCodePoints(0, 1))).toUpperCase(Locale.ROOT);
        }
        int length = Math.min(name.matches(".*[㐀-鿿].*") ? 1 : 2, name.codePointCount(0, name.length()));
        return name.substring(0, name.offsetByCodePoints(0, length)).toUpperCase(Locale.ROOT);
    }
}
