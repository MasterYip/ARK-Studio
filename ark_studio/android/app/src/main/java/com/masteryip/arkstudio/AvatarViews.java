/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.view.Gravity;
import android.view.View;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.AvatarFormat;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

/**
 * Shared avatar renderer aligning Android with Desktop (T-0385):
 * <ul>
 *   <li><b>Human users</b> (e.g. {@code MasterYip}): circular {@link UserAvatar} displaying their
 *       uploaded profile photo ({@code /api/users/<user>/avatar}) or profile color + initials.</li>
 *   <li><b>AI Agents</b> (e.g. {@code MasterYip/ARK_Android_A…}): distinct rounded-square Agent
 *       letter badge using the session/sub-name initial after {@code /} and a cool-spectrum palette
 *       hashed from the full Agent label, preventing collision with the human owner's avatar.</li>
 * </ul>
 */
final class AvatarViews {
    // Cool / distinct Agent palette (avoids colliding with MasterYip's warm orange monogram)
    private static final int[] AGENT_PALETTE = {
            0xFF2563EB, // cobalt blue
            0xFF0EA5E9, // sky cyan
            0xFF0D9488, // teal
            0xFF7C3AED, // violet
            0xFF4F46E5, // indigo
            0xFF059669, // emerald
            0xFF6366F1, // periwinkle
            0xFF0284C7, // ocean blue
    };

    private AvatarViews() {}

    static View create(BaseActivity a, String displayName, String rawAuthor, boolean isAgent, int sizeDp) {
        if (isAgent) {
            return agentAvatar(a, displayName, sizeDp);
        }
        String username = AvatarFormat.humanUsername(rawAuthor, displayName);
        if (username.isEmpty()) {
            return ZhihuReviewCardView.monogramAvatar(a, displayName, sizeDp);
        }
        UserAvatar avatar = new UserAvatar(a, username, sizeDp);
        JSONObject profile = UserDirectoryCache.lookup(a.session, username);
        if (profile != null) {
            avatar.bind(username, profile);
        } else {
            // Try loading /api/users/<username>/avatar directly when directory hasn't been hydrated yet;
            // Images.load leaves initials intact if the user has no uploaded avatar image.
            avatar.bindDirectAvatarFallback(username);
        }
        return avatar;
    }

    static TextView agentAvatar(Context c, String displayLabel, int sizeDp) {
        String letter = AvatarFormat.agentAvatarLetter(displayLabel);
        int bg = AGENT_PALETTE[AvatarFormat.agentColorIndex(displayLabel, AGENT_PALETTE.length)];
        int stroke = ColorUtils.setAlphaComponent(Color.WHITE, Ui.isDark(c) ? 48 : 36);
        int radiusDp = Math.max(5, Math.round(sizeDp * 0.28f));

        TextView view = Ui.label(c, letter, Math.max(9.5f, sizeDp * 0.46f), Color.WHITE, true);
        view.setGravity(Gravity.CENTER);
        view.setBackground(Ui.rounded(bg, stroke, c, radiusDp));
        return view;
    }

    /** Compact subtle "AI" pill placed beside Agent author names in replies and comments. */
    static TextView aiBadge(Context c) {
        int fg = Ui.isDark(c) ? 0xFF93C5FD : 0xFF1D4ED8;
        int bg = ColorUtils.setAlphaComponent(fg, Ui.isDark(c) ? 44 : 24);
        TextView tv = Ui.oneLine(Ui.label(c, "AI", 9.5f, fg, true));
        tv.setBackground(Ui.rounded(bg, 0, c, 4));
        tv.setPadding(Ui.dp(c, 4.5f), Ui.dp(c, 1f), Ui.dp(c, 4.5f), Ui.dp(c, 1f));
        return tv;
    }
}
