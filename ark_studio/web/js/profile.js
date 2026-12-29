// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Self-service account profile: Settings -> Personal -> Profile, the top-bar
// account menu, and per-account language/theme preferences.
//
// The username is the stable sign-in ID and is shown read-only.  Display
// name, avatar, bio, email and preferences are saved through PATCH /api/me;
// an uploaded avatar is square-cropped and downscaled here (<= 256 px,
// <= 200 KB) before POST /api/me/avatar.  After a save the shared user
// directory (users.js) repaints every visible name and avatar in place.

import { h } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { api, authenticatedUrl, clearClientData, getMobileToken, setTabProject } from "./api.js";
import { openModal, toast } from "./components.js";
import { S, setLanguage, setTheme } from "./state.js";
import { openContextMenu } from "./context-menu.js";
import { remoteAccessOffered } from "./remote-access-model.js";
import { tunnelPromptState } from "./mobile-tunnel-model.js";
import { readThemePref, resolveTheme, setDisplayPrefs, systemPrefersDark, writeThemePref } from "./appearance.js";
import { setAppearanceOverrides } from "./appearance-overrides.js";
import { adoptShortcutPrefs, hasCustomShortcuts, onShortcutsChange, shortcutPrefs } from "./shortcuts.js";
import { adoptGuidance, guidanceKey, hasGuidanceProgress, onGuidanceChange, readGuidance } from "./guidance-model.js";
import { clearDemoPreviewOnSignOut, onOnboardingChange, reconcileFreshAccountStorage, syncOnboardingPrefs } from "./onboarding-flow-model.js"; import { applyUiModeAttr } from "./ui-mode.js";
import { localLayoutBackend } from "./mind-node-state.js";
import {
  homeFilterEntry, homeFilterFromPrefs, homeFilterIsDefault, homeFilterMigration, homeFilterParams,
  migrateLocalHomeFilter, readLocalHomeFilter, writeLocalHomeFilter,
} from "./home-filter-model.js";
import { adoptSwitches, onSwitchChange } from "./synced-switches.js";
import { adoptSessionSteerMode, onSessionSteerModeChange } from "./session-steer-pref.js";
import { adoptTokenCurvePrefs, onTokenCurvePrefsChange } from "./token-curve-prefs.js"; import { adoptOfficialPluginStates, adoptPluginConfigs, createAccountPrefsSyncController, installAccountPrefsAutoRefresh, onOfficialPluginStateChange, onPluginConfigsChange } from "./plugin-configs.js";
import { adoptStickyNotes, installStickyStorageSync, onStickyNotesChange } from "./sticky-notes-model.js";
import { currentUsername, displayName, upsertUser, upsertUsers, userAvatar } from "./users.js";
import { AVATAR_TYPES, prepareAvatar } from "./profile-avatar.js";
import { isHiddenOrAutofillEvent, isProfileDraftDirty } from "./settings-keep.js";
import {
  HOME_FEED_LAYOUTS, defaultHomeLayout, homeLayoutEntry, homeLayoutFromPrefs, homeLayoutMigration,
  homeLayoutPending, normalizeHomeLayout, readLocalHomeLayout, writeLocalHomeLayout, clearLocalHomeLayout,
} from "./home-layout-model.js";
export { prepareAvatar } from "./profile-avatar.js";

const MIN_PASSWORD = 8;

const prefsState = { profile: null, persist: false, applying: 0, media: null };
const prefsSync = createAccountPrefsSyncController({
  canPersist: () => prefsState.persist,
  persist: (prefs) => api.updateMe({ prefs }),
  fetchFresh: () => api.me({ fresh: true }),
  onPersistSuccess: (data) => { if (data?.profile) prefsState.profile = data.profile; },
  onPersistError: () => toast(t("profile.prefs_sync_failed"), "err"),
  onAdopt: (profile) => {
    prefsState.profile = profile;
    S.profile = profile;
    setAppearanceOverrides(profile.prefs?.appearance || {}, { replace: true });
    adoptSyncedPrefs(profile.prefs || {});
    window.dispatchEvent(new CustomEvent(PROFILE_REFRESHED, { detail: profile }));
  },
});

// ------------------------------------------------------------ preferences
function systemTheme() { return resolveTheme("system", systemPrefersDark()); }

const browserStorage = () => (typeof localStorage === "undefined" ? null : localStorage);

/** The theme preference ("system" | "light" | "dark") in effect. */
export function themePref() {
  return readThemePref(browserStorage()) || (S.theme === "dark" ? "dark" : "light");
}

function quietly(fn) {
  prefsState.applying += 1;
  try { return fn(); } finally { prefsState.applying -= 1; }
}

/** Apply "system" | "light" | "dark" without echoing it back to the server. */
export function applyThemePref(pref) {
  const value = writeThemePref(browserStorage(), pref);
  const media = window.matchMedia?.("(prefers-color-scheme: dark)");
  if (prefsState.media) {
    prefsState.media.removeEventListener?.("change", onSystemTheme);
    prefsState.media = null;
  }
  if (value === "system" && media) {
    prefsState.media = media;
    media.addEventListener?.("change", onSystemTheme);
  }
  quietly(() => setTheme(value === "system" ? systemTheme() : value));
  for (const select of document.querySelectorAll("[data-theme-pref]")) select.value = value;
}

function onSystemTheme() {
  if (themePref() !== "system") return;
  quietly(() => setTheme(systemTheme()));
  window.dispatchEvent(new CustomEvent("ark:theme-applied"));
}

function queuePersist(patch) { prefsSync.queue(patch); }

function onPrefChange(event) {
  if (prefsState.applying) return;
  const detail = event.detail || {};
  if (detail.theme) {
    // A direct toggle is an explicit choice, never "system".
    writeThemePref(browserStorage(), detail.theme);
    for (const select of document.querySelectorAll("[data-theme-pref]")) select.value = detail.theme;
    queuePersist({ theme: detail.theme });
  }
  if (detail.lang) queuePersist({ lang: detail.lang });
  if (detail.display) queuePersist({ display: detail.display });
}

let listening = false;

/**
 * Boot: adopt the account's saved language/theme (they follow the user across
 * devices) before the first render, then persist later toggles.  A ?lang= or
 * ?theme= query keeps priority, like before.
 */
export function initProfilePrefs(profile) {
  prefsState.profile = profile || null;
  prefsState.persist = Boolean(profile && !profile.permissions?.read_only);
  if (!listening) {
    window.addEventListener("ark:pref-change", onPrefChange);
    listening = true;
  }
  const query = new URLSearchParams(location.search);
  const prefs = profile?.prefs || {};
  if (prefs.display) setDisplayPrefs(prefs.display, { announce: false });
  // A savable account profile is the source of truth for appearance
  // overrides; without one (no account, read-only device) the browser copy is.
  if (prefsState.persist) setAppearanceOverrides(prefs.appearance || {}, { replace: true });
  onShortcutsChange((value) => queuePersist({ shortcuts: value }));
  onGuidanceChange((value) => queuePersist({ guidance: value }));
  onOnboardingChange((value) => queuePersist({ onboarding: value }));
  onSwitchChange((group, value) => queuePersist({ [group]: value }));
  onSessionSteerModeChange((value) => queuePersist({ session_steer_mode: value }));
  onTokenCurvePrefsChange((value) => queuePersist({ token_curve: value })); onPluginConfigsChange((value) => queuePersist({ plugin_configs: value })); onStickyNotesChange((value) => queuePersist({ sticky_notes: value })); onOfficialPluginStateChange((value) => queuePersist({ official_plugins: value })); installAccountPrefsAutoRefresh({ shouldRefresh: () => prefsState.persist, refresh: refreshAccountPrefs }); installStickyStorageSync();
  if (reconcileFreshAccountStorage(browserStorage(), { user: S.session?.user || profile?.username || "local", profile, cacheId: S.session?.cache_id || "", projects: S.projects || [] }).reset) { applyUiModeAttr("simple"); S.filtersVisible = false; S.inspectorPane = false; S.sessionDock = false; }
  adoptSyncedPrefs(prefs);
  if (prefsState.persist) refreshAccountPrefs();
  if (!query.get("lang") && prefs.lang && prefs.lang !== getLang()) {
    quietly(() => setLanguage(prefs.lang));
  }
  if (!query.get("theme")) {
    // The account's preference wins; this browser's copy serves without one.
    const pref = prefs.theme || readThemePref(browserStorage());
    if (typeof pref === "string") applyThemePref(pref);
  }
}

// ---------------------------- synced personal preferences (D-0055)
// prefs.shortcuts, prefs.guidance, prefs.editor, prefs.experiments,
// prefs.session_steer_mode and prefs.home_filter follow a savable account;
// without one they stay in this browser.

export function syncedToAccount() { return prefsState.persist; }

function adoptSyncedPrefs(prefs) {
  if (!prefsState.persist) return;
  const storage = browserStorage();
  const key = guidanceKey(S.session?.user);
  if (prefs && Object.hasOwn(prefs, "shortcuts")) adoptShortcutPrefs(prefs.shortcuts);
  else if (hasCustomShortcuts()) queuePersist({ shortcuts: shortcutPrefs() });
  if (prefs && Object.hasOwn(prefs, "guidance")) adoptGuidance(storage, key, prefs.guidance);
  else if (hasGuidanceProgress(storage, key)) queuePersist({ guidance: readGuidance(storage, key) });
  const obUpload = syncOnboardingPrefs(prefs, storage, S.session?.user || "local"); if (obUpload) queuePersist(obUpload);
  const upload = adoptSwitches(prefs, storage); if (Object.keys(upload).length) queuePersist(upload);
  const steerUpload = adoptSessionSteerMode(prefs, storage); if (steerUpload) queuePersist(steerUpload);
  const homeFilter = homeFilterMigration(prefs, S.project?.id || ""); if (homeFilter) queuePersist({ home_filter: homeFilter.value });
  const homeLayoutUpload = adoptHomeLayout(prefs, storage); if (homeLayoutUpload) queuePersist({ home_layout: homeLayoutUpload });
  const tokenCurveUpload = adoptTokenCurvePrefs(prefs, storage); if (tokenCurveUpload) queuePersist({ token_curve: tokenCurveUpload });
  const pluginCfgUpload = adoptPluginConfigs(prefs, storage); if (pluginCfgUpload) queuePersist({ plugin_configs: pluginCfgUpload }); const stickyUpload = adoptStickyNotes(prefs, storage); if (stickyUpload) queuePersist({ sticky_notes: stickyUpload }); const officialUpload = adoptOfficialPluginStates(prefs, storage); if (officialUpload) queuePersist({ official_plugins: officialUpload });
}

/**
 * Save a personal appearance override patch (`{palette|graph|arrows: value|null}`).
 * Signed-in accounts store it with their profile and adopt the server's
 * normalized copy; otherwise it stays in this browser.  Rejects on a server
 * validation error without changing the active override.
 */
export async function saveAppearanceOverride(patch) {
  if (!prefsState.persist) return setAppearanceOverrides(patch);
  const data = await api.updateMe({ prefs: { appearance: patch } });
  prefsState.profile = data.profile;
  return setAppearanceOverrides(data.profile?.prefs?.appearance || {}, { replace: true });
}

// The bootstrap reply that carried `profile` may come from the browser's
// cache (shown at once, revalidated later), so it can predate a change saved
// a moment ago, on this device or another.  Re-read the account from the
// server (bypassing the cached GET /api/me) and adopt its appearance:
// otherwise a later save would build on the stale copy and drop values.
export const PROFILE_REFRESHED = "ark:profile-refreshed";
export function refreshAccountPrefs(reason = "") { return prefsSync.refresh({ retryPending: reason === "online" }); }

// ------------------------------------------------ per-project Mind layout
// Card widths and pinned images (mind-node-state.js): on the account profile
// (prefs.mind_layout) when it can be saved, in this browser otherwise.
const localLayout = localLayoutBackend(typeof localStorage === "undefined" ? null : localStorage);

export function mindLayoutEntry(projectId) {
  if (!prefsState.persist) return localLayout.loadEntry(projectId);
  return prefsState.profile?.prefs?.mind_layout?.[projectId] || null;
}

export function saveMindLayoutEntry(projectId, entry) {
  if (!projectId) return;
  if (!prefsState.persist) { localLayout.saveEntry(projectId, entry); return; }
  api.updateMe({ prefs: { mind_layout: { [projectId]: entry } } })
    .then((data) => { prefsState.profile = data.profile; })
    .catch(() => localLayout.saveEntry(projectId, entry));
}

// --------------------------------------- server version this person saw
// "This server was updated to ..." once per version: on the account profile
// (prefs.seen_version) when it can be saved, in this browser otherwise.
const SEEN_VERSION_KEY = "ark.seenServerVersion";

export function seenServerVersion() {
  if (prefsState.persist) return prefsState.profile?.prefs?.seen_version || "";
  try { return localStorage.getItem(SEEN_VERSION_KEY) || ""; } catch { return ""; }
}

export async function saveSeenServerVersion(version) {
  if (!version) return;
  if (prefsState.persist) {
    try {
      const data = await api.updateMe({ prefs: { seen_version: version } });
      prefsState.profile = data.profile;
      return;
    } catch { /* an older server: keep it in this browser */ }
  }
  try { localStorage.setItem(SEEN_VERSION_KEY, version); } catch { /* storage unavailable */ }
}

// ----------------------------------------- others' review items (Needs you)
// prefs.highlight_others_reviews (server: org.HighlightOthers): review items
// assigned to someone else count as new for this person too.  Off by
// default: they count as seen (grey, no dot).

export function highlightOthersReviews() {
  return prefsState.profile?.prefs?.highlight_others_reviews === true;
}

export async function saveHighlightOthersReviews(on) {
  const data = await api.updateMe({ prefs: { highlight_others_reviews: Boolean(on) } });
  prefsState.profile = data.profile;
}

// ----------------------------------------- default access for new sessions
// prefs.default_session_access ("full_access" | "read_only"): preferred access
// mode when starting a new coding-agent session.  Defaults to "full_access"
// and follows a savable account across devices (localStorage fallback offline
// or in local mode).
const DEFAULT_SESSION_ACCESS_KEY = "ark.defaultSessionAccess";
export const DEFAULT_SESSION_ACCESS = "full_access";

function normalizeSessionAccess(value) {
  return value === "read_only" || value === "full_access" ? value : "";
}

export function defaultSessionAccess() {
  const fromProfile = normalizeSessionAccess(prefsState.profile?.prefs?.default_session_access);
  if (fromProfile) return fromProfile;
  try {
    const local = normalizeSessionAccess(browserStorage()?.getItem(DEFAULT_SESSION_ACCESS_KEY));
    if (local) return local;
  } catch { /* storage unavailable */ }
  return DEFAULT_SESSION_ACCESS;
}

export async function saveDefaultSessionAccess(mode) {
  const value = normalizeSessionAccess(mode) || DEFAULT_SESSION_ACCESS;
  try { browserStorage()?.setItem(DEFAULT_SESSION_ACCESS_KEY, value); } catch { /* storage unavailable */ }
  if (prefsState.persist) {
    const data = await api.updateMe({ prefs: { default_session_access: value } });
    prefsState.profile = data.profile;
  }
  return value;
}

// ------------------------------------------------------------- Home shows
// What the Home header graph draws (home-filter-model.js), one filter for
// every project: on the account profile (prefs.home_filter), where the
// server reads it for the overview; a device without an account that can
// save keeps it in this browser and asks for it explicitly.  `projectId`
// (the open project) only picks the entry of an old per-project copy.

export function homeFilterFor(projectId = "") {
  if (!prefsState.persist) {
    const storage = browserStorage();
    migrateLocalHomeFilter(storage, projectId);
    const local = readLocalHomeFilter(storage);
    if (local) return local;
  }
  return homeFilterFromPrefs(prefsState.profile?.prefs, projectId);
}

/** Query parameters GET /api/project/overview needs (none: the server knows). */
export function homeFilterQuery(projectId = "") {
  if (prefsState.persist || !projectId) return {};
  const filter = homeFilterFor(projectId);
  return homeFilterIsDefault(filter) ? {} : homeFilterParams(filter);
}

export async function saveHomeFilter(projectId, filter) {
  if (!prefsState.persist) {
    const storage = browserStorage();
    migrateLocalHomeFilter(storage, projectId || "");
    writeLocalHomeFilter(storage, filter);
    return homeFilterFor(projectId);
  }
  const data = await api.updateMe({ prefs: { home_filter: homeFilterEntry(filter) } });
  prefsState.profile = data.profile;
  return homeFilterFor(projectId);
}

// --------------------------------------------------- Home layout (T-0865)
// Account prefs.home_layout (settings/homelayout.go), cached in this browser
// (ark.homeLayout.v1) and used as the offline / no-account fallback.
export function homeLayoutFor() {
  const storage = browserStorage();
  const local = readLocalHomeLayout(storage);
  // An offline edit (pending cache) wins over the stale profile copy.
  if (local && homeLayoutPending(storage)) return local;
  return homeLayoutFromPrefs(prefsState.profile?.prefs) || local || defaultHomeLayout();
}

// Adopt the account's layout (cache it) or migrate a pending/legacy local one;
// returns the prefs.home_layout to upload when there is one to move.
function adoptHomeLayout(prefs, storage) {
  const stored = homeLayoutFromPrefs(prefs);
  if (stored) { writeLocalHomeLayout(storage, stored); return null; }
  const migration = homeLayoutMigration(prefs, storage);
  if (migration?.value) { writeLocalHomeLayout(storage, migration.value, { pending: true }); return migration.value; }
  clearLocalHomeLayout(storage);
  return null;
}

export async function saveHomeLayout(layout) {
  const storage = browserStorage();
  const next = normalizeHomeLayout(layout);
  const entry = homeLayoutEntry(next);
  if (entry) writeLocalHomeLayout(storage, next, { pending: true });
  else clearLocalHomeLayout(storage);
  if (!prefsState.persist) return homeLayoutFor();
  const data = await api.updateMe({ prefs: { home_layout: entry } });
  prefsState.profile = data.profile;
  if (entry) writeLocalHomeLayout(storage, homeLayoutFromPrefs(data.profile?.prefs) || next);
  return homeLayoutFor();
}

export async function saveHomeFeedLayout(mode, surface = "full") {
  const current = homeLayoutFor();
  const key = surface === "simple" ? "simple" : "full";
  if (!HOME_FEED_LAYOUTS.includes(mode) || current.feed[key] === mode) return current;
  return saveHomeLayout({ ...current, feed: { ...current.feed, [key]: mode } });
}

// ----------------------------------------------------------- account menu
function goToProfile(ctx) {
  try {
    localStorage.setItem("ark.settingsScope", "personal");
    localStorage.setItem("ark.settingsTab", "profile");
  } catch { /* ignore */ }
  if (S.tab === "settings") ctx.refresh?.();
  else ctx.navigateWorkspace?.("settings");
}

function openSettingsTab(ctx, tabId, fallbackScope = "personal") {
  if (typeof ctx?.openSettingsAt === "function") {
    ctx.openSettingsAt(tabId);
    return;
  }
  try {
    localStorage.setItem("ark.settingsScope", fallbackScope);
    localStorage.setItem("ark.settingsTab", tabId);
  } catch { /* ignore */ }
  if (S.tab === "settings") ctx.refresh?.();
  else ctx.navigateWorkspace?.("settings");
}

async function goToMobile(ctx) {
  const hostname = typeof location !== "undefined" ? location.hostname : "";
  const localMachine = remoteAccessOffered({ local: S.session?.local, hostname });
  if (localMachine && !getMobileToken()) {
    try {
      const [connection, tunnel] = await Promise.all([
        api.connectionInfo().catch(() => null),
        api.mobileTunnel().catch(() => null),
      ]);
      const promptKind = tunnelPromptState(connection, tunnel, {
        local: S.session?.local,
        hostname,
      });
      if (promptKind === "enable") {
        openModal({
          title: t("profile.connect_phone_tunnel_title"),
          body: h("div", { class: "stack", style: { gap: "10px" } },
            h("p", { style: { margin: 0 } }, t("profile.connect_phone_tunnel_body")),
            h("div", { class: "settings-note", style: { marginTop: 0 } }, icon("info", "sm"),
              h("div", null, t("profile.connect_phone_tunnel_hint")))),
          actions: [
            { label: t("profile.connect_phone_still_open"), ghost: true, onClick: () => openSettingsTab(ctx, "mobile", "personal") },
            {
              label: t("profile.connect_phone_enable_tunnel"),
              primary: true,
              onClick: async () => {
                try {
                  await api.setMobileTunnel(tunnel?.enabled ? { enabled: true, restart: true } : { enabled: true });
                  toast(t("profile.connect_phone_tunnel_starting"), "ok");
                } catch (err) {
                  toast(err.message, "err");
                }
                openSettingsTab(ctx, "mobile", "personal");
              },
            },
          ],
        });
        return;
      }
      if (promptKind === "starting") {
        toast(t("profile.connect_phone_tunnel_starting"), "ok");
      }
    } catch { /* fall through to mobile settings */ }
  }
  openSettingsTab(ctx, "mobile", "personal");
}

// Accounts signed in on this browser (GET /api/auth/accounts): the server
// keeps their sessions in an HttpOnly cookie, the page only sees profile
// cards.  Cached for the next open; refreshed every time the menu opens.
const accountsState = { list: null, max: 5, pending: null };

function loadAccounts() {
  if (S.session?.local || getMobileToken()) return Promise.resolve([]);
  accountsState.pending ||= api.accounts().then((data) => {
    accountsState.list = Array.isArray(data?.accounts) ? data.accounts : [];
    accountsState.max = Number(data?.max) || 5;
    upsertUsers(accountsState.list);
    return accountsState.list;
  }).catch(() => accountsState.list || []).finally(() => { accountsState.pending = null; });
  return accountsState.pending;
}

/** Make another signed-in account active and reload into its project. */
export async function switchAccount(username) {
  try {
    const data = await api.switchAccount(username);
    // Nothing cached for the previous account may show for this one.
    await clearClientData();
    try { sessionStorage.removeItem("ark.recentUnits"); } catch { /* storage disabled */ }
    setTabProject(data?.project_id || "");
    location.reload();
  } catch (error) {
    toast(t("profile.switch_failed", { error: error.message }), "error");
    accountsState.list = null;
  }
}

async function signOut({ all = false } = {}) {
  clearDemoPreviewOnSignOut(browserStorage(), currentUsername() || S.session?.user || "local"); let next = "";
  try { next = (await api.logout({ all }))?.user || ""; } catch { /* cookie may already be gone */ }
  try { sessionStorage.removeItem("ark.recentUnits"); } catch { /* storage disabled */ }
  if (next) location.reload();
  else location.replace("./login");
}

function addAccount() {
  const next = `${location.pathname}${location.search}${location.hash}`;
  location.assign(`./login?add=1&next=${encodeURIComponent(next)}`);
}

function accountLabel(username) {
  const shown = displayName(username);
  return shown === username ? shown : `${shown} · @${username}`;
}

/** Avatar button: who is signed in, the other accounts signed in on this
 *  browser (one click switches), Add account, Profile, Sign out.  `side`
 *  places it at the bottom of the activity bar: the menu then opens to the
 *  right of the bar and upward (openContextMenu flips it above the avatar's
 *  bottom edge when it would run off the screen); otherwise it drops below
 *  the top bar. */
export function accountMenuButton(ctx, { side = false } = {}) {
  const username = currentUsername() || S.session?.user || "";
  if (!username) return null;
  const button = h("button", {
    class: `${side ? "wb-act" : "icon-btn"} account-btn`, type: "button",
    title: t("profile.account_menu"), "aria-label": t("profile.account_menu"),
    "aria-haspopup": "menu",
    onclick: async (event) => {
      const target = event.currentTarget;
      const rect = target.getBoundingClientRect();
      const local = Boolean(S.session?.local);
      // Open at once with what is known; the list is only waited for the
      // first time (a short request), later it refreshes for the next open.
      const accounts = accountsState.list || await loadAccounts();
      if (accountsState.list) loadAccounts();
      const others = accounts.filter((card) => card?.username && card.username !== username);
      const multi = !local && !getMobileToken();
      const full = accounts.length >= accountsState.max;
      openContextMenu({
        ...(side ? { x: rect.right + 6, y: rect.bottom } : { x: rect.right - 240, y: rect.bottom + 6 }),
        className: "account-menu",
        returnFocus: target,
        items: [
          {
            label: accountLabel(username),
            hint: t("profile.current_account"),
            lead: userAvatar(username, { size: "xs", title: false }),
            disabled: true,
            id: "account:current",
          },
          ...others.map((card) => ({
            label: accountLabel(card.username), lead: userAvatar(card.username, { size: "xs", title: false }),
            title: t("profile.switch_to", { name: displayName(card.username) }),
            id: `account:${card.username}`,
            onClick: () => switchAccount(card.username),
          })),
          multi ? {
            label: t("profile.add_account"), icon: "plus", id: "account:add", disabled: full,
            hint: full ? `${accounts.length}/${accountsState.max}` : "",
            title: full ? t("profile.accounts_full", { n: accountsState.max }) : undefined,
            onClick: addAccount,
          } : null,
          { separator: true },
          { label: t("profile.connect_phone"), icon: "smartphone", id: "account:connect-phone", onClick: () => goToMobile(ctx) },
          { label: t("profile.title"), icon: "settings", onClick: () => goToProfile(ctx) },
          local ? null : { label: t("settings.sign_out"), icon: "external", id: "account:sign-out", onClick: () => signOut() },
          !local && others.length ? {
            label: t("profile.sign_out_all"), icon: "external", id: "account:sign-out-all",
            onClick: () => signOut({ all: true }),
          } : null,
        ],
      });
    },
  }, userAvatar(username, { size: "md", title: false }));
  button.dataset.accountUser = username;
  return button;
}

// --------------------------------------------------------- settings panel
const EMAIL_RE = /^[^@\s<>"'(),;:\\]+@[^@\s<>"'(),;:\\]+\.[^@\s<>"'(),;:\\]+$/;

function field(label, input, { hint = null, error = null, full = false, counter = null } = {}) {
  return h("div", { class: `field ${full ? "full" : ""}`.trim() },
    h("label", null, h("span", null, label), counter),
    input,
    hint ? h("div", { class: "profile-hint" }, hint) : null,
    error);
}

function errorLine() {
  return h("div", { class: "profile-error", role: "alert", hidden: true });
}

function setError(el, text) {
  el.textContent = text || "";
  el.hidden = !text;
}

/**
 * Settings -> Personal -> Profile.  Returns [profilePanel, passwordPanel].
 * Everything is staged in a draft and written by the Save button.
 */
export function renderProfilePanels(ctx, { onPasswordDirtyChange = null } = {}) {
  const state = { profile: null, options: null, draft: null, saving: false };
  const status = h("span", { class: "settings-status" });
  const username = h("code", { class: "profile-username" });
  const nameInput = h("input", { class: "input", type: "text", autocomplete: "name", maxlength: "80",
    "data-profile-field": "display_name" });
  const bioInput = h("input", { class: "input", type: "text", maxlength: "160",
    placeholder: t("profile.bio_placeholder"), "data-profile-field": "bio" });
  const emailInput = h("input", { class: "input", type: "email", autocomplete: "email", maxlength: "254",
    placeholder: t("profile.email_placeholder"), "data-profile-field": "email" });
  const langSelect = h("select", { class: "select", "data-profile-field": "lang" },
    h("option", { value: "en" }, t("profile.lang_en")),
    h("option", { value: "zh" }, t("profile.lang_zh")));
  const nameError = errorLine();
  const bioError = errorLine();
  const emailError = errorLine();
  const avatarError = errorLine();
  const nameCount = h("span", { class: "hint" });
  const bioCount = h("span", { class: "hint" });
  const preview = h("span", { class: "user-avatar xl profile-preview-avatar", "aria-hidden": "true" });
  const previewName = h("b", { class: "profile-preview-name" });
  const previewBio = h("span", { class: "profile-preview-bio" });
  const swatches = h("div", { class: "profile-swatches", role: "radiogroup", "aria-label": t("profile.avatar_color") });
  const fileInput = h("input", { type: "file", accept: AVATAR_TYPES.join(","), hidden: true,
    "data-profile-field": "avatar_file" });
  const uploadBtn = h("button", { class: "ghost-btn", type: "button", onclick: () => fileInput.click() },
    icon("upload", "sm"), t("profile.avatar_upload"));
  const removeBtn = h("button", { class: "ghost-btn", type: "button" }, icon("trash", "sm"), t("profile.avatar_remove"));
  const saveBtn = h("button", { class: "primary-btn", type: "button", "data-profile-save": "1" },
    icon("save", "sm"), t("profile.save"));
  const readOnlyNote = h("div", { class: "settings-note", hidden: true }, icon("info", "sm"),
    h("div", null, t("profile.read_only_device")));

  const draftColor = () => state.draft?.avatar?.color || state.profile?.avatar?.color || "#4f46e5";

  function paintPreview() {
    if (!state.draft) return;
    const avatar = state.draft.avatar;
    preview.style.setProperty("--user-color", draftColor());
    const image = avatar.kind === "image" ? (avatar.dataUrl || avatar.url) : "";
    preview.classList.toggle("has-image", Boolean(image));
    if (image) {
      preview.replaceChildren(h("img", { src: avatar.dataUrl || avatar.authUrl, alt: "" }));
    } else {
      const text = nameInput.value.trim() || state.profile?.username || "?";
      const parts = text.split(/[\s._@+-]+/).filter(Boolean);
      preview.textContent = (parts.length > 1 ? [...parts[0]][0] + [...parts[1]][0]
        : [...text].slice(0, /[㐀-鿿]/.test(text) ? 1 : 2).join("")).toUpperCase();
    }
    previewName.textContent = nameInput.value.trim() || state.profile?.username || "";
    previewBio.textContent = bioInput.value.trim();
    previewBio.hidden = !previewBio.textContent;
    for (const sw of swatches.children) {
      const on = avatar.kind === "initials" && sw.dataset.color === draftColor();
      sw.classList.toggle("on", on);
      sw.setAttribute("aria-checked", on ? "true" : "false");
    }
    removeBtn.hidden = avatar.kind !== "image";
    nameCount.textContent = `${nameInput.value.trim().length}/80`;
    bioCount.textContent = `${bioInput.value.trim().length}/160`;
  }

  function validate() {
    const name = nameInput.value.trim();
    const email = emailInput.value.trim();
    setError(nameError, !name ? t("profile.error_name_required")
      : name.length > 80 ? t("profile.error_too_long", { n: 80 }) : "");
    setError(bioError, bioInput.value.trim().length > 160 ? t("profile.error_too_long", { n: 160 }) : "");
    setError(emailError, email && !EMAIL_RE.test(email) ? t("profile.error_email") : "");
    return nameError.hidden && bioError.hidden && emailError.hidden;
  }

  function load(data) {
    state.profile = data.profile;
    state.options = data.options || state.options;
    const p = state.profile;
    username.textContent = p.username;
    nameInput.value = p.display_name || "";
    bioInput.value = p.bio || "";
    emailInput.value = p.email || "";
    langSelect.value = p.prefs?.lang || getLang();
    state.draft = {
      avatar: p.avatar?.kind === "image"
        ? { kind: "image", url: p.avatar.url, authUrl: userAvatarUrl(p), color: p.avatar.color }
        : { kind: "initials", color: p.avatar?.color },
    };
    swatches.replaceChildren(...(state.options?.palette || []).map((color) => h("button", {
      class: "profile-swatch", type: "button", role: "radio", title: color,
      "aria-label": `${t("profile.avatar_color")} ${color}`,
      style: { "--swatch": color }, dataset: { color },
      onclick: () => {
        state.draft.avatar = { kind: "initials", color };
        setError(avatarError, "");
        paintPreview();
      },
    })));
    const readOnly = Boolean(p.permissions?.read_only);
    for (const el of [nameInput, bioInput, emailInput, langSelect, uploadBtn, removeBtn, saveBtn]) {
      el.disabled = readOnly;
    }
    for (const sw of swatches.children) sw.disabled = readOnly;
    readOnlyNote.hidden = !readOnly;
    validate();
    paintPreview();
  }

  function userAvatarUrl(profile) {
    const url = profile?.avatar?.url;
    return url ? authenticatedUrl(url) : "";
  }

  for (const input of [nameInput, bioInput, emailInput]) {
    input.addEventListener("input", () => { validate(); paintPreview(); status.textContent = ""; });
  }
  fileInput.addEventListener("change", async () => {
    const file = fileInput.files?.[0];
    fileInput.value = "";
    if (!file) return;
    setError(avatarError, "");
    try {
      const prepared = await prepareAvatar(file);
      state.draft.avatar = { kind: "image", blob: prepared.blob, dataUrl: prepared.dataUrl, color: draftColor() };
      paintPreview();
      if (typeof Event === "function") profilePanel.dispatchEvent?.(new Event("change"));
    } catch (err) {
      setError(avatarError, err.message || String(err));
    }
  });
  removeBtn.addEventListener("click", () => {
    state.draft.avatar = { kind: "initials", color: draftColor() };
    paintPreview();
  });

  // Resolves true when saved; Settings calls it from the tab save bar.
  async function save() {
    if (state.saving || !state.profile) return false;
    if (!validate()) {
      status.replaceChildren(h("span", { class: "pill warn" }, t("profile.fix_errors")));
      return false;
    }
    state.saving = true;
    saveBtn.disabled = true;
    status.replaceChildren(h("span", { class: "pill" }, t("profile.saving")));
    const before = state.profile;
    try {
      const avatar = state.draft.avatar;
      let data = null;
      if (avatar.kind === "image" && avatar.blob) {
        data = await api.uploadAvatar({ content_type: avatar.blob.type, data: avatar.dataUrl });
      }
      const body = {
        display_name: nameInput.value.trim(),
        bio: bioInput.value.trim(),
        email: emailInput.value.trim(),
        // Theme has one picker (Personal › Display); keep whatever it set.
        prefs: { lang: langSelect.value, theme: themePref() },
      };
      if (avatar.kind === "initials"
          && (before.avatar?.kind !== "initials" || before.avatar?.color !== avatar.color)) {
        body.avatar = { kind: "initials", color: avatar.color };
      }
      data = await api.updateMe(body);
      prefsState.profile = data.profile;
      if (data.users) upsertUsers(data.users);
      upsertUser(data.profile);
      load(data);
      status.replaceChildren(h("span", { class: "pill ok" }, t("profile.saved")));
      ctx.toast?.(t("profile.saved"), "ok");
      ctx.renderTopbar?.();
      const theme = data.profile.prefs?.theme;
      if (theme && theme !== themePref()) {
        applyThemePref(theme);
        ctx.renderTopbar?.();
        for (const graph of ctx.graphs || []) graph._draw?.();
      }
      const lang = data.profile.prefs?.lang;
      if (lang && lang !== getLang()) {
        prefsState.applying += 1;
        const pending = ctx.changeLanguage?.(lang);
        prefsState.applying -= 1;
        await pending;
      }
      return true;
    } catch (err) {
      status.replaceChildren(h("span", { class: "pill warn" }, err.message || String(err)));
      if (/avatar/i.test(err.serverMessage || "")) setError(avatarError, err.message);
      return false;
    } finally {
      state.saving = false;
      saveBtn.disabled = Boolean(state.profile?.permissions?.read_only);
    }
  }
  saveBtn.addEventListener("click", save);

  const profilePanel = h("section", { class: "panel settings-panel profile-panel", "data-profile-panel": "1" },
    h("div", { class: "panel-head" },
      h("h3", null, t("profile.title")),
      h("div", { class: "row tight" }, status, saveBtn)),
    h("p", { class: "settings-lead" }, t("profile.lead_prefix"), " ", username, " ", t("profile.lead_suffix")),
    readOnlyNote,
    h("div", { class: "profile-identity" },
      h("div", { class: "profile-preview" }, preview,
        h("div", { class: "profile-preview-copy" }, previewName, previewBio)),
      h("div", { class: "profile-avatar-controls" },
        h("div", { class: "profile-label" }, t("profile.avatar")),
        swatches,
        h("div", { class: "row tight" }, uploadBtn, removeBtn, fileInput),
        h("div", { class: "profile-hint" }, t("profile.avatar_hint")),
        avatarError)),
    h("div", { class: "assistant-api-grid profile-grid" },
      field(t("profile.display_name"), nameInput, { error: nameError, counter: nameCount }),
      field(t("profile.email"), emailInput, { error: emailError, hint: t("profile.email_hint") }),
      field(t("profile.bio"), bioInput, { error: bioError, counter: bioCount, full: true }),
      field(t("profile.language"), langSelect, { hint: t("profile.prefs_hint") })));

  const passwordPanel = renderPasswordPanel(ctx, { onDirtyChange: onPasswordDirtyChange });
  const boot = prefsState.profile;
  api.me().then(load).catch((err) => {
    status.replaceChildren(h("span", { class: "pill warn" }, err.message || String(err)));
    if (boot) load({ profile: boot, options: { palette: [] } });
  });
  // Settings saves the profile from its tab save bar instead of the panel button.
  profilePanel.arkSave = save;
  profilePanel.arkIsDirty = () => isProfileDraftDirty(state.profile, { name: nameInput.value, bio: bioInput.value, email: emailInput.value, lang: langSelect.value, defaultLang: getLang(), avatar: state.draft?.avatar });
  // Restore every field, the avatar draft and errors from the last loaded profile.
  profilePanel.arkDiscard = () => {
    fileInput.value = "";
    for (const el of [nameError, emailError, bioError, avatarError]) setError(el, "");
    status.replaceChildren();
    if (state.profile) load({ profile: state.profile, options: state.options });
  };
  return [profilePanel, passwordPanel];
}

function renderPasswordPanel(ctx, { onDirtyChange = null } = {}) {
  const session = S.session || {};
  const panel = h("section", { class: "panel settings-panel profile-password", "data-password-panel": "1" },
    h("div", { class: "panel-head" }, h("h3", null, t("profile.change_password"))));
  if (session.local) {
    panel.append(h("div", { class: "settings-footnote" }, icon("info", "sm"),
      h("span", null, t("profile.password_local"))));
    return panel;
  }
  if (prefsState.profile?.permissions?.device) {
    panel.append(h("div", { class: "settings-footnote" }, icon("info", "sm"),
      h("span", null, t("profile.password_device"))));
    return panel;
  }
  const current = h("input", { class: "input", type: "password", autocomplete: "current-password",
    "data-password-field": "current" });
  const next = h("input", { class: "input", type: "password", autocomplete: "new-password",
    "data-password-field": "new" });
  const confirm = h("input", { class: "input", type: "password", autocomplete: "new-password",
    "data-password-field": "confirm" });
  const error = errorLine();
  const status = h("span", { class: "settings-status" });
  // Personal agent tokens survive a password change unless this is ticked.
  const revokeTokens = h("input", { type: "checkbox", "data-password-revoke-tokens": "1" });
  const button = h("button", { class: "primary-btn", type: "button", "data-password-save": "1" },
    icon("shield", "sm"), t("profile.change_password"));
  const check = () => {
    if (next.value && next.value.length < MIN_PASSWORD) return t("profile.password_short", { n: MIN_PASSWORD });
    if (confirm.value && next.value !== confirm.value) return t("profile.password_mismatch");
    return "";
  };
  const syncPasswordDirty = (event) => {
    if (event && isHiddenOrAutofillEvent(event, panel)) return;
    onDirtyChange?.(Boolean(current.value || next.value || confirm.value || revokeTokens.checked));
  };
  current.addEventListener("input", syncPasswordDirty);
  for (const input of [next, confirm]) input.addEventListener("input", (event) => { setError(error, check()); syncPasswordDirty(event); });
  revokeTokens.addEventListener("change", syncPasswordDirty);
  button.addEventListener("click", async () => {
    const problem = !current.value || !next.value || !confirm.value ? t("profile.password_required") : check();
    setError(error, problem);
    if (problem) return;
    button.disabled = true;
    try {
      const data = await api.changeOwnPassword({
        current_password: current.value, new_password: next.value, confirm_password: confirm.value,
        revoke_agent_tokens: revokeTokens.checked,
      });
      current.value = next.value = confirm.value = "";
      revokeTokens.checked = false;
      syncPasswordDirty();
      let message = t("profile.password_changed", {
        n: (data.sessions_revoked || 0) + (data.devices_revoked || 0),
      });
      if (data.agent_tokens_revoked) message += ` ${t("tokens.password_revoked", { n: data.agent_tokens_revoked })}`;
      status.replaceChildren(h("span", { class: "pill ok" }, message));
      ctx.toast?.(message, "ok");
    } catch (err) {
      setError(error, err.status === 429 ? t("profile.password_rate_limited") : (err.message || String(err)));
    } finally {
      button.disabled = false;
    }
  });
  panel.append(
    h("p", { class: "settings-lead" }, t("profile.password_lead")),
    h("div", { class: "assistant-api-grid" },
      field(t("profile.current_password"), current, { full: true }),
      field(t("profile.new_password"), next, { hint: t("profile.password_short", { n: MIN_PASSWORD }) }),
      field(t("profile.confirm_password"), confirm)),
    h("label", { class: "settings-toggle-row profile-revoke-tokens", style: { padding: "6px 0" } }, revokeTokens,
      h("div", { class: "settings-toggle-copy" },
        h("span", { class: "settings-toggle-title" }, t("tokens.password_revoke")))),
    error,
    h("div", { class: "assistant-api-actions" }, button, status));
  return panel;
}
