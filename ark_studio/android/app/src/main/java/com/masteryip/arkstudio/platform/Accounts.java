/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import com.masteryip.arkstudio.BuildConfig;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;
import android.provider.Settings;
import android.webkit.CookieManager;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.DeviceId;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.data.ServerEntry;
import com.masteryip.arkstudio.data.ServerIdentity;
import com.masteryip.arkstudio.data.ServerStore;
import com.masteryip.arkstudio.data.ServerUrl;
import com.masteryip.arkstudio.data.SessionVault;

import java.net.URI;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.UUID;

/**
 * Saved servers plus the signed-in device session of each.
 *
 * The server list keeps the existing {@code ark/servers_json_v1} format; the
 * session token lives in {@link SecureStorage}. The WebView receives the same
 * token as the HttpOnly {@code ark_mobile} cookie for that origin only, so the
 * embedded web app is signed in without a second login and page JavaScript
 * cannot read the token.
 */
public final class Accounts {
    private static final String PREFS = "ark";
    private static final String KEY_SERVERS_JSON = "servers_json_v1";
    private static final String KEY_LEGACY_URL = "server_url";
    private static final String KEY_NOTIFY = "notifications_enabled";
    private static final String KEY_APP_MODE = "app_mode";
    public static final String MODE_WEB = "web";
    public static final String MODE_NATIVE = "native";
    private static final String KEY_INSTALL_ID = "install_id";
    private static volatile String deviceId;
    // Process-local RAM cache eliminating repeated main-thread Keystore TEE IPC & JSON parses on every onResume/onCreate.
    private static final java.util.concurrent.ConcurrentHashMap<String, AccountSession> SESSION_CACHE =
            new java.util.concurrent.ConcurrentHashMap<>();
    private static volatile boolean activeCacheValid;
    private static volatile AccountSession cachedActiveSession;

    private static String cacheKey(String serverUrl) {
        String id = ServerUrl.identity(serverUrl);
        return id == null ? String.valueOf(serverUrl) : id;
    }

    static void invalidateSessionCache() {
        SESSION_CACHE.clear();
        activeCacheValid = false;
        cachedActiveSession = null;
    }

    private Accounts() {
    }

    private static SharedPreferences prefs(Context c) {
        SharedPreferences prefs = c.getApplicationContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (deviceId == null) deviceId(c, prefs);
        return prefs;
    }

    /**
     * This phone's hashed device id ({@link DeviceId}): ARK keeps one device
     * per phone across sign-ins. The native screens send it as a header, the
     * WebView as the {@code ark_device} cookie, so both modes are one device.
     * Falls back to a random install id when ANDROID_ID is unusable.
     */
    public static String deviceId(Context c) {
        String known = deviceId;
        return known != null ? known
                : deviceId(c, c.getApplicationContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE));
    }

    private static synchronized String deviceId(Context c, SharedPreferences prefs) {
        if (deviceId != null) return deviceId;
        String raw = null;
        // App-store builds use a random per-install UUID rather than reading ANDROID_ID
        // so store compliance scans and Google Play Data Safety report zero hardware IDs.
        if (!BuildConfig.STORE_BUILD) {
            try {
                raw = Settings.Secure.getString(c.getApplicationContext().getContentResolver(),
                        Settings.Secure.ANDROID_ID);
            } catch (RuntimeException unavailable) {
                // fall back to the install id
            }
        }
        if (!DeviceId.usable(raw)) {
            raw = prefs.getString(KEY_INSTALL_ID, null);
            if (raw == null) {
                raw = "install-" + UUID.randomUUID();
                prefs.edit().putString(KEY_INSTALL_ID, raw).apply();
            }
        }
        // A preview signed with the same key still needs its own server-side device sessions.
        if ("preview".equals(BuildConfig.BUILD_TYPE)) raw = BuildConfig.APPLICATION_ID + "|" + raw;
        String id = DeviceId.hash(raw);
        ArkClient.setDeviceId(id);
        deviceId = id;
        return id;
    }

    public static ServerStore servers(Context c) {
        String json = prefs(c).getString(KEY_SERVERS_JSON, null);
        ServerStore store = ServerStore.fromJson(json);
        if (json == null) {
            String legacy = ServerUrl.normalize(prefs(c).getString(KEY_LEGACY_URL, ""));
            if (legacy != null) {
                ServerStore.AddResult migrated = store.addOrUpdate("", ServerUrl.withoutFragment(legacy));
                if (migrated != null) store.select(migrated.getEntry().getUrl());
                save(c, store);
            }
        }
        return store;
    }

    public static void save(Context c, ServerStore store) {
        prefs(c).edit().putString(KEY_SERVERS_JSON, store.toJson()).apply();
        activeCacheValid = false;
        cachedActiveSession = null;
    }

    public static AccountSession session(Context c, String serverUrl) {
        if (serverUrl == null) return null;
        String key = cacheKey(serverUrl);
        AccountSession cached = SESSION_CACHE.get(key);
        if (cached != null) return cached;
        AccountSession loaded = SecureStorage.vault(c).get(serverUrl);
        if (loaded != null) {
            SESSION_CACHE.put(key, loaded);
        }
        return loaded;
    }

    /** Session of the last selected server, or {@code null} when signed out. */
    public static AccountSession active(Context c) {
        if (activeCacheValid) {
            return cachedActiveSession;
        }
        ServerEntry selected = servers(c).getLastSelected();
        AccountSession resolved = selected == null ? null : session(c, selected.getUrl());
        cachedActiveSession = resolved;
        activeCacheValid = true;
        return resolved;
    }

    public static ArkClient client(AccountSession session) {
        return new ArkClient(session.serverUrl, session.token, session.projectId);
    }

    /** Persists a fresh sign-in, selects the server and signs the WebView in. */
    public static void signIn(Context c, AccountSession session, String name) throws Exception {
        ArkClient.clearReadCache();
        ServerStore store = servers(c);
        ServerStore.AddResult added = store.addOrUpdate(name, session.serverUrl);
        if (added != null) {
            store.touch(added.getEntry().getUrl());
            store.clearError(added.getEntry().getUrl());
        }
        save(c, store);
        SecureStorage.vault(c).save(session);
        SESSION_CACHE.put(cacheKey(session.serverUrl), session);
        cachedActiveSession = session;
        activeCacheValid = true;
        applyWebCookie(session);
    }

    public static void update(Context c, AccountSession session) {
        try {
            SecureStorage.vault(c).save(session);
            if (session != null) {
                SESSION_CACHE.put(cacheKey(session.serverUrl), session);
                AccountSession cur = cachedActiveSession;
                if (activeCacheValid && cur != null && cacheKey(cur.serverUrl).equals(cacheKey(session.serverUrl))) {
                    cachedActiveSession = session;
                } else {
                    activeCacheValid = false;
                }
            }
        } catch (Exception ignored) {
            // keep the previous copy
        }
    }

    public static void select(Context c, String serverUrl) {
        ArkClient.clearReadCache();
        ServerStore store = servers(c);
        store.touch(serverUrl);
        save(c, store);
        AccountSession session = session(c, serverUrl);
        cachedActiveSession = session;
        activeCacheValid = true;
        if (session != null) applyWebCookie(session);
    }

    /** Returns all saved accounts across all servers, placing the active account first. */
    public static List<AccountSession> allAccounts(Context c) {
        List<AccountSession> all = SecureStorage.vault(c).listAll();
        AccountSession current = active(c);
        if (current == null || all.size() <= 1) return all;
        String curServer = cacheKey(current.serverUrl);
        String curUser = current.user == null ? "" : current.user.trim().toLowerCase(Locale.ROOT);
        List<AccountSession> ordered = new ArrayList<>(all.size());
        AccountSession match = null;
        for (AccountSession s : all) {
            String su = s.user == null ? "" : s.user.trim().toLowerCase(Locale.ROOT);
            if (match == null && cacheKey(s.serverUrl).equals(curServer) && su.equals(curUser)) {
                match = s;
            } else {
                ordered.add(s);
            }
        }
        if (match != null) ordered.add(0, match);
        return ordered;
    }

    /** Returns all saved accounts on one server. */
    public static List<AccountSession> accountsForServer(Context c, String serverUrl) {
        return SecureStorage.vault(c).listForServer(serverUrl);
    }

    /**
     * Switches directly to a saved {@code (serverUrl, user)} account without signing out any other
     * saved account on this phone.
     */
    public static AccountSession switchAccount(Context c, String serverUrl, String user) throws Exception {
        HomePreview.clear(c);
        ArkClient.clearReadCache();
        AccountSession switched = SecureStorage.vault(c).switchAccount(serverUrl, user);
        if (switched == null) return null;
        ServerStore store = servers(c);
        ServerStore.AddResult added = store.addOrUpdate("", switched.serverUrl);
        if (added != null) {
            store.touch(added.getEntry().getUrl());
            store.clearError(added.getEntry().getUrl());
        } else {
            store.touch(switched.serverUrl);
        }
        save(c, store);
        SESSION_CACHE.put(cacheKey(switched.serverUrl), switched);
        cachedActiveSession = switched;
        activeCacheValid = true;
        applyWebCookie(switched);
        return switched;
    }

    /**
     * Forgets ONLY one {@code (serverUrl, user)} account locally, leaving other saved accounts
     * intact. Returns the next active account (if one remains on this or another server), or
     * {@code null} when no saved accounts remain.
     */
    public static AccountSession forgetAccount(Context c, String serverUrl, String user) {
        HomePreview.clear(c);
        ArkClient.clearReadCache();
        AccountSession current = active(c);
        boolean removingActive = current != null
                && cacheKey(current.serverUrl).equals(cacheKey(serverUrl))
                && current.user.equalsIgnoreCase(user == null ? "" : user.trim());

        AccountSession promotedSameServer = SecureStorage.vault(c).removeAccount(serverUrl, user);
        invalidateSessionCache();

        if (promotedSameServer != null) {
            if (removingActive) {
                SESSION_CACHE.put(cacheKey(promotedSameServer.serverUrl), promotedSameServer);
                cachedActiveSession = promotedSameServer;
                activeCacheValid = true;
                applyWebCookie(promotedSameServer);
            }
            return promotedSameServer;
        }

        clearWebCookie(serverUrl);
        if (removingActive) {
            List<AccountSession> others = SecureStorage.vault(c).listAll();
            if (!others.isEmpty()) {
                AccountSession next = others.get(0);
                try {
                    return switchAccount(c, next.serverUrl, next.user);
                } catch (Exception ignored) {}
            }
            if (active(c) == null) Notifications.cancelPolling(c);
            return null;
        }
        return active(c);
    }

    /** Forgets the token locally; the caller revokes it on the server first when reachable. */
    public static void forget(Context c, String serverUrl) {
        HomePreview.clear(c);
        ArkClient.clearReadCache();
        AccountSession session = session(c, serverUrl);
        SecureStorage.vault(c).remove(serverUrl);
        if (serverUrl != null) {
            SESSION_CACHE.remove(cacheKey(serverUrl));
        }
        activeCacheValid = false;
        cachedActiveSession = null;
        if (session != null) clearWebCookie(session.serverUrl);
        if (active(c) == null) Notifications.cancelPolling(c);
    }

    /** Stores a checked server identity with the saved server. */
    public static ServerEntry storeIdentity(Context c, String serverUrl, ServerIdentity identity, boolean tunnel) {
        ServerStore store = servers(c);
        ServerEntry updated = store.setIdentity(serverUrl, identity.serverId, identity.publicKey, tunnel);
        if (updated != null) save(c, store);
        return updated;
    }

    /**
     * Moves a saved server, its device session and the WebView's device cookie
     * to a new address (re-link). The caller has checked the server's
     * signature at {@code newUrl} against the stored key.
     */
    public static ServerEntry relink(Context c, String oldUrl, String newUrl) throws Exception {
        ServerStore store = servers(c);
        ServerEntry moved = store.relink(oldUrl, newUrl);
        if (moved == null) return null;
        SessionVault vault = SecureStorage.vault(c);
        AccountSession session = vault.move(oldUrl, moved.getUrl());
        if (oldUrl != null) SESSION_CACHE.remove(cacheKey(oldUrl));
        if (session != null) SESSION_CACHE.put(cacheKey(session.serverUrl), session);
        save(c, store);
        clearWebCookie(oldUrl);
        if (session != null) applyWebCookie(session);
        return moved;
    }

    public static boolean notificationsEnabled(Context c) {
        return prefs(c).getBoolean(KEY_NOTIFY, false);
    }

    public static void setNotificationsEnabled(Context c, boolean enabled) {
        prefs(c).edit().putBoolean(KEY_NOTIFY, enabled).apply();
    }

    /** Normalizes a persisted app-mode preference; fresh installs default to {@link #MODE_NATIVE}. */
    public static String normalizeAppMode(String mode) {
        return MODE_WEB.equals(mode) ? MODE_WEB : MODE_NATIVE;
    }

    /** The single APK opens the native default experience unless Web mode was explicitly chosen. */
    public static String appMode(Context c) {
        String mode = prefs(c).getString(KEY_APP_MODE, MODE_NATIVE);
        return normalizeAppMode(mode);
    }

    public static void setAppMode(Context c, String mode) {
        prefs(c).edit().putString(KEY_APP_MODE, normalizeAppMode(mode)).apply();
    }

    // ---------------------------------------------------------------- cookies

    static String cookiePath(String serverUrl) {
        try {
            String path = new URI(serverUrl).getPath();
            if (path == null || path.isEmpty()) return "/";
            return path.endsWith("/") ? path : path + "/";
        } catch (Exception failed) {
            return "/";
        }
    }

    public static void applyWebCookie(AccountSession session) {
        try {
            CookieManager cookies = CookieManager.getInstance();
            cookies.setAcceptCookie(true);
            StringBuilder value = new StringBuilder("ark_mobile=").append(session.token)
                    .append("; Path=").append(cookiePath(session.serverUrl))
                    .append("; HttpOnly; SameSite=Lax; Max-Age=31536000");
            if (PairingLink.isHttps(session.serverUrl)) value.append("; Secure");
            cookies.setCookie(session.serverUrl, value.toString());
            String device = ArkClient.deviceId();
            if (!device.isEmpty()) {
                // Not HttpOnly: the web app reads it, so the WebView is this device too.
                cookies.setCookie(session.serverUrl, "ark_device=" + device
                        + "; Path=/; SameSite=Lax; Max-Age=315360000"
                        + (PairingLink.isHttps(session.serverUrl) ? "; Secure" : ""));
            }
            cookies.flush();
        } catch (RuntimeException noWebView) {
            // WebView provider missing/updating: the native screens still work.
        }
    }

    public static void clearWebCookie(String serverUrl) {
        try {
            CookieManager cookies = CookieManager.getInstance();
            String value = "ark_mobile=; Path=" + cookiePath(serverUrl) + "; Max-Age=0";
            if (PairingLink.isHttps(serverUrl)) value += "; Secure";
            cookies.setCookie(serverUrl, value);
            cookies.flush();
        } catch (RuntimeException noWebView) {
            // nothing to clear
        }
    }

    /**
     * Clears all locally saved servers, encrypted device tokens, WebView cookies,
     * caches, and background notification polling. Used when withdrawing privacy
     * consent or resetting local device state.
     */
    public static void clearAllLocalData(Context c) {
        Context app = c.getApplicationContext();
        Notifications.cancelPolling(app);
        HomePreview.clear(app);
        ArkClient.clearReadCache();
        try {
            List<AccountSession> saved = SecureStorage.vault(app).listAll();
            for (AccountSession session : saved) {
                if (session != null && session.serverUrl != null) {
                    SecureStorage.vault(app).remove(session.serverUrl);
                    clearWebCookie(session.serverUrl);
                }
            }
        } catch (RuntimeException ignored) {
        }
        try {
            CookieManager cookies = CookieManager.getInstance();
            cookies.removeAllCookies(null);
            cookies.flush();
        } catch (RuntimeException ignored) {
        }
        app.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().clear().apply();
        invalidateSessionCache();
        deviceId = null;
    }

    public static String deviceName() {
        String model = Build.MODEL == null ? "Android" : Build.MODEL;
        String maker = Build.MANUFACTURER == null ? "" : Build.MANUFACTURER;
        return (model.toLowerCase(java.util.Locale.ROOT).startsWith(maker.toLowerCase(java.util.Locale.ROOT)) ? model : maker + " " + model).trim();
    }
}
