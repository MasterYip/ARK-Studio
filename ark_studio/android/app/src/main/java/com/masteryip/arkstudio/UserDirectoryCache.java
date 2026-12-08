/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.data.AccountSession;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;
import java.util.concurrent.ConcurrentHashMap;

/**
 * In-memory user profile & avatar directory mirrored from Desktop {@code web/js/users.js}.
 * Populated passively whenever {@code /api/me} or {@code /api/bootstrap} is loaded or cached
 * so every human author in feeds, replies, and comments displays their real profile avatar.
 */
final class UserDirectoryCache {
    private static final ConcurrentHashMap<String, JSONObject> DIRECTORY = new ConcurrentHashMap<>();

    private UserDirectoryCache() {}

    private static String key(AccountSession s, String username) {
        if (s == null || username == null) return "";
        String u = username.trim().toLowerCase(Locale.ROOT);
        if (u.isEmpty()) return "";
        String srv = s.serverUrl == null ? "" : s.serverUrl.trim();
        return srv + "\n" + u;
    }

    static void ingestMe(AccountSession s, JSONObject meResponse) {
        if (s == null || meResponse == null) return;
        JSONObject profile = meResponse.optJSONObject("profile");
        if (profile == null) profile = meResponse;
        putCard(s, profile);
    }

    static void ingestBootstrap(AccountSession s, JSONObject boot) {
        if (s == null || boot == null) return;
        JSONArray users = boot.optJSONArray("users");
        for (int i = 0; users != null && i < users.length(); i++) {
            putCard(s, users.optJSONObject(i));
        }
        putCard(s, boot.optJSONObject("profile"));
        JSONObject me = boot.optJSONObject("me");
        if (me != null) ingestMe(s, me);
    }

    static void putCard(AccountSession s, JSONObject card) {
        if (s == null || card == null) return;
        String username = card.optString("username", "").trim();
        if (username.isEmpty()) username = card.optString("user", "").trim();
        if (username.isEmpty()) return;
        String k = key(s, username);
        if (!k.isEmpty()) DIRECTORY.put(k, card);
        String displayName = card.optString("display_name", "").trim();
        if (!displayName.isEmpty() && !displayName.equalsIgnoreCase(username)) {
            String dk = key(s, displayName);
            if (!dk.isEmpty()) DIRECTORY.putIfAbsent(dk, card);
        }
    }

    static JSONObject lookup(AccountSession s, String username) {
        if (s == null || username == null || username.trim().isEmpty()) return null;
        String k = key(s, username);
        JSONObject hit = k.isEmpty() ? null : DIRECTORY.get(k);
        if (hit != null) return hit;

        // Instant zero-I/O fallback for the signed-in user via cached /api/me profile
        JSONObject meProfile = SimpleFeedCache.peekMeProfileFast(s);
        if (meProfile != null) {
            putCard(s, meProfile);
            hit = DIRECTORY.get(k);
            if (hit != null) return hit;
            String meUser = s.user == null ? "" : s.user.trim();
            if (!meUser.isEmpty() && meUser.equalsIgnoreCase(username.trim())) {
                return meProfile;
            }
        }
        return null;
    }

    static void clear() {
        DIRECTORY.clear();
    }
}
