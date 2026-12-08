/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.data;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Stores one or more {@link AccountSession} entries per saved server, plus the active user per
 * server.
 *
 * <p>The device token is encrypted with {@link Cipher} (AES-GCM under an AndroidKeyStore key on a
 * device) before it reaches the key-value store; only non-secret metadata is stored in clear.
 * Legacy single-account keys ({@code meta:<server>} / {@code token:<server>}) remain mirrored for
 * the active account on each server so upgrades and single-server lookups stay 100% compatible.</p>
 */
public final class SessionVault {
    /** String persistence (SharedPreferences on Android, a map in tests). */
    public interface KeyValue {
        String get(String key);

        void put(String key, String value);

        void remove(String key);

        Map<String, ?> all();
    }

    /** Symmetric encryption of the token. */
    public interface Cipher {
        String encrypt(String plain) throws Exception;

        String decrypt(String sealed) throws Exception;
    }

    private static final String META = "meta:";
    private static final String TOKEN = "token:";
    private static final String ACCT_META = "acct_meta:";
    private static final String ACCT_TOKEN = "acct_token:";
    private static final String ACTIVE_USER = "active_user:";

    private final KeyValue store;
    private final Cipher cipher;

    public SessionVault(KeyValue store, Cipher cipher) {
        this.store = store;
        this.cipher = cipher;
    }

    private static String serverKey(String serverUrl) {
        String identity = ServerUrl.identity(serverUrl);
        return identity == null ? String.valueOf(serverUrl) : identity;
    }

    private static String userKey(String user) {
        return user == null ? "" : user.trim().toLowerCase(Locale.ROOT);
    }

    private static String accountKey(String serverUrl, String user) {
        return serverKey(serverUrl) + "\n" + userKey(user);
    }

    /** Saves (or updates) an account session and makes it the active user on its server. */
    public void save(AccountSession session) throws Exception {
        if (session == null || !session.isValid()) throw new IllegalArgumentException("invalid session");
        String sid = serverKey(session.serverUrl);
        String sealed = cipher.encrypt(session.token);
        String metaJson = session.metadataJson().toString();

        // Keep legacy single-account slot synced with active session on this server.
        store.put(TOKEN + sid, sealed);
        store.put(META + sid, metaJson);

        String ak = accountKey(session.serverUrl, session.user);
        store.put(ACCT_TOKEN + ak, sealed);
        store.put(ACCT_META + ak, metaJson);
        store.put(ACTIVE_USER + sid, userKey(session.user));
    }

    /** The active stored session on {@code serverUrl}, or {@code null} when absent/unreadable. */
    public AccountSession get(String serverUrl) {
        String sid = serverKey(serverUrl);
        String activeUser = store.get(ACTIVE_USER + sid);
        if (activeUser != null) {
            AccountSession active = readSlot(ACCT_META + sid + "\n" + activeUser,
                    ACCT_TOKEN + sid + "\n" + activeUser, serverUrl, activeUser);
            if (active != null) return active;
        }
        return readLegacySlot(sid, serverUrl);
    }

    /** A specific saved account on {@code serverUrl}, or {@code null} if absent. */
    public AccountSession get(String serverUrl, String user) {
        String sid = serverKey(serverUrl);
        String uk = userKey(user);
        AccountSession direct = readSlot(ACCT_META + sid + "\n" + uk,
                ACCT_TOKEN + sid + "\n" + uk, serverUrl, uk);
        if (direct != null) return direct;
        AccountSession legacy = readLegacySlot(sid, serverUrl);
        if (legacy != null && userKey(legacy.user).equals(uk)) {
            return legacy;
        }
        return null;
    }

    private AccountSession readLegacySlot(String sid, String serverUrl) {
        String meta = store.get(META + sid);
        String sealed = store.get(TOKEN + sid);
        if (meta == null || sealed == null) return null;
        try {
            AccountSession session = AccountSession.fromMetadata(new JSONObject(meta), cipher.decrypt(sealed));
            return session.isValid() ? session : null;
        } catch (JSONException broken) {
            return null;
        } catch (Exception keyLost) {
            // A wiped Keystore key makes the token unreadable: forget all slots for this server.
            remove(serverUrl);
            return null;
        }
    }

    private AccountSession readSlot(String metaKey, String tokenKey, String serverUrl, String uk) {
        String meta = store.get(metaKey);
        String sealed = store.get(tokenKey);
        if (meta == null || sealed == null) return null;
        try {
            AccountSession session = AccountSession.fromMetadata(new JSONObject(meta), cipher.decrypt(sealed));
            return session.isValid() ? session : null;
        } catch (JSONException broken) {
            return null;
        } catch (Exception keyLost) {
            // Keystore key lost: wipe unreadable account (and server legacy slot if matching).
            store.remove(metaKey);
            store.remove(tokenKey);
            String sid = serverKey(serverUrl);
            if (uk.equals(store.get(ACTIVE_USER + sid))) {
                store.remove(ACTIVE_USER + sid);
                store.remove(META + sid);
                store.remove(TOKEN + sid);
            }
            return null;
        }
    }

    /** Returns every valid saved session across all servers, newest sign-in first. */
    public List<AccountSession> listAll() {
        Map<String, ?> snapshot = new LinkedHashMap<>(store.all());
        Map<String, AccountSession> byAccount = new LinkedHashMap<>();

        // 1. Multi-account slots
        for (String k : snapshot.keySet()) {
            if (!k.startsWith(ACCT_META)) continue;
            String ak = k.substring(ACCT_META.length());
            int sep = ak.indexOf('\n');
            if (sep < 0) continue;
            String sid = ak.substring(0, sep);
            String uk = ak.substring(sep + 1);
            AccountSession s = readSlot(ACCT_META + ak, ACCT_TOKEN + ak, sid, uk);
            if (s != null) {
                byAccount.put(accountKey(s.serverUrl, s.user), s);
            }
        }

        // 2. Legacy single-server slots (for sessions saved before multi-account support)
        for (String k : snapshot.keySet()) {
            if (!k.startsWith(META)) continue;
            String sid = k.substring(META.length());
            AccountSession s = readLegacySlot(sid, sid);
            if (s != null) {
                String ak = accountKey(s.serverUrl, s.user);
                if (!byAccount.containsKey(ak)) {
                    byAccount.put(ak, s);
                }
            }
        }

        List<AccountSession> out = new ArrayList<>(byAccount.values());
        out.sort(Comparator.comparingLong((AccountSession s) -> s.signedInAt).reversed());
        return out;
    }

    /** Returns all saved accounts on one server, newest sign-in first. */
    public List<AccountSession> listForServer(String serverUrl) {
        String sid = serverKey(serverUrl);
        List<AccountSession> out = new ArrayList<>();
        for (AccountSession s : listAll()) {
            if (serverKey(s.serverUrl).equals(sid)) out.add(s);
        }
        return out;
    }

    /**
     * Switches the active account on {@code serverUrl} to {@code user}. Returns the activated
     * session, or {@code null} if that account is not saved.
     */
    public AccountSession switchAccount(String serverUrl, String user) throws Exception {
        AccountSession target = get(serverUrl, user);
        if (target == null) return null;
        save(target);
        return target;
    }

    /**
     * Moves all saved sessions of {@code oldUrl} to {@code newUrl} (re-link). Returns the active
     * moved session, or {@code null} when there was none.
     */
    public AccountSession move(String oldUrl, String newUrl) throws Exception {
        AccountSession active = get(oldUrl);
        List<AccountSession> allOnServer = listForServer(oldUrl);
        if (active == null && allOnServer.isEmpty()) return null;
        String activeUserKey = active == null ? "" : userKey(active.user);
        AccountSession movedActive = null;
        for (AccountSession s : allOnServer) {
            AccountSession moved = s.withServer(newUrl);
            save(moved);
            if (userKey(s.user).equals(activeUserKey) || movedActive == null) {
                movedActive = moved;
            }
        }
        if (movedActive == null && active != null) {
            movedActive = active.withServer(newUrl);
            save(movedActive);
        } else if (movedActive != null) {
            save(movedActive);
        }
        if (!serverKey(oldUrl).equals(serverKey(newUrl))) remove(oldUrl);
        return movedActive;
    }

    public boolean has(String serverUrl) {
        return get(serverUrl) != null;
    }

    /**
     * Removes ONLY the specified {@code (serverUrl, user)} account. If it was active on
     * {@code serverUrl}, automatically promotes another remaining account on that server (if any)
     * and returns it; otherwise returns {@code null}.
     */
    public AccountSession removeAccount(String serverUrl, String user) {
        String sid = serverKey(serverUrl);
        String uk = userKey(user);
        store.remove(ACCT_META + sid + "\n" + uk);
        store.remove(ACCT_TOKEN + sid + "\n" + uk);

        boolean wasActive = uk.equals(store.get(ACTIVE_USER + sid));
        AccountSession legacy = readLegacySlot(sid, serverUrl);
        if (legacy != null && userKey(legacy.user).equals(uk)) {
            wasActive = true;
            store.remove(META + sid);
            store.remove(TOKEN + sid);
        }
        if (wasActive) {
            store.remove(ACTIVE_USER + sid);
            List<AccountSession> remaining = listForServer(serverUrl);
            if (!remaining.isEmpty()) {
                AccountSession next = remaining.get(0);
                try {
                    save(next);
                } catch (Exception ignored) {}
                return next;
            }
            store.remove(META + sid);
            store.remove(TOKEN + sid);
            return null;
        }
        return get(serverUrl);
    }

    /** Removes every saved account on {@code serverUrl}. */
    public void remove(String serverUrl) {
        String sid = serverKey(serverUrl);
        store.remove(TOKEN + sid);
        store.remove(META + sid);
        store.remove(ACTIVE_USER + sid);
        String metaPrefix = ACCT_META + sid + "\n";
        String tokenPrefix = ACCT_TOKEN + sid + "\n";
        List<String> keys = new ArrayList<>(store.all().keySet());
        for (String k : keys) {
            if (k.startsWith(metaPrefix) || k.startsWith(tokenPrefix)) {
                store.remove(k);
            }
        }
    }
}
