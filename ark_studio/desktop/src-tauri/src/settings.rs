// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Remembered connection choices (`desktop.json` in the data dir).
//! No passwords: sign-in to remote servers stays inside ARK.

use serde::{Deserialize, Serialize};

use crate::paths;

pub const DEFAULT_PORT: u16 = 18890;
const HISTORY_MAX: usize = 12;
/// The automatic update check runs at start and, while the app stays open,
/// again after this long (seconds).
pub const UPDATE_CHECK_INTERVAL: u64 = 12 * 60 * 60;

/// Version of the `desktop.json` layout. 2: no connection chooser; the app
/// always starts the local server and the remote servers are a saved list.
/// Version 1 files still load: their chooser fields (`mode`, `remoteUrl`,
/// `autoConnect`, `closeToTrayChosen`) are ignored as unknown fields.
pub const SETTINGS_VERSION: u32 = 2;

/// Page zoom levels of Ctrl+= / Ctrl+- (as in the browsers).
pub const ZOOM_LEVELS: &[f64] = &[0.5, 0.67, 0.75, 0.8, 0.9, 1.0, 1.1, 1.25, 1.5, 1.75, 2.0, 2.5, 3.0];

/// The page zoom after `op`: "in" / "out" (the next level), "reset" (100 %),
/// anything else the current level (kept within the levels' range).
pub fn zoom_step(current: f64, op: &str) -> f64 {
    let first = ZOOM_LEVELS[0];
    let last = ZOOM_LEVELS[ZOOM_LEVELS.len() - 1];
    let current = if current.is_finite() { current.clamp(first, last) } else { 1.0 };
    match op {
        "in" => ZOOM_LEVELS.iter().copied().find(|z| *z > current + 0.001).unwrap_or(last),
        "out" => ZOOM_LEVELS.iter().rev().copied().find(|z| *z < current - 0.001).unwrap_or(first),
        "reset" => 1.0,
        _ => current,
    }
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Settings {
    pub settings_version: u32,
    /// Local project folder; empty means `paths::default_root()`.
    pub local_root: String,
    /// Preferred local port; 0 means `DEFAULT_PORT`.
    pub local_port: u16,
    /// The port the local server got the last time the preferred one was
    /// taken; tried next so the local page keeps its origin (and with it the
    /// page's browser storage: theme, language, layout). 0: none.
    pub fallback_port: u16,
    /// Saved remote servers (normalized URLs), most recently used first.
    pub remote_history: Vec<String>,
    /// Folders a remote ARK page may open on this computer without asking.
    pub local_open_roots: Vec<String>,
    /// Closing a window hides it to the tray instead of quitting (default).
    pub close_to_tray: bool,
    /// Check for updates at start and every 12 hours while running (default on).
    pub auto_update_check: bool,
    /// When the last update check succeeded (Unix seconds; 0: never).
    pub last_update_check: u64,
    /// The app version that last ran: a different one means the app was
    /// updated ("ARK Studio was updated to ..." once). Empty: not recorded yet.
    pub last_seen_version: String,
    /// The newer version the system notification was shown for (once per version).
    pub notified_update: String,
    /// The newer version the person chose "Later" for in the app window's notice.
    pub dismissed_update: String,
    /// Settings › Proxy (proxy.rs): system (default), direct or custom.
    pub proxy: crate::proxy::ProxyConfig,
    /// Linux: Settings › Window › Hardware acceleration (webkit.rs):
    /// "auto" (default; also empty), "on" or "off".
    pub webkit_accel: String,
    /// Linux: the watchdog saw the main window stop drawing and turned
    /// acceleration off for Auto (webkit.rs). Cleared when the person picks
    /// a mode in Settings.
    pub webkit_fallback: bool,
    /// Linux: the main window's WebGL ran on a software renderer (llvmpipe):
    /// Auto renders on the CPU (webkit.rs). Cleared with `webkit_fallback`.
    pub webkit_soft_gl: bool,
    /// 2.1.10's "Turn off hardware acceleration" switch: read to migrate to
    /// `webkit_accel` "off", never written.
    #[serde(skip_serializing)]
    pub webkit_software: bool,
    /// Settings › Downloads: where the download manager saves files; empty
    /// means the system's Downloads folder.
    pub download_dir: String,
    /// Settings › Downloads: ask where to save each file (default off).
    pub download_ask: bool,
    /// Page zoom per window label ("main", "settings"); missing: 100 %.
    /// Ctrl+= / Ctrl+- / Ctrl+0 and Ctrl+wheel (shell.js, `page_zoom`).
    pub page_zoom: std::collections::BTreeMap<String, f64>,
    /// Anonymous usage statistics via GA4 Measurement Protocol (default on;
    /// toggleable in Settings › About; T-1019).
    pub analytics_enabled: bool,
    /// Random per-install anonymous UUID for usage statistics (no hardware IDs).
    pub analytics_client_id: String,
    /// Unix seconds of the last anonymous launch report (24h throttle).
    pub analytics_last_sent: u64,
    /// Not stored: there was no `desktop.json` (a fresh install).
    #[serde(skip)]
    pub fresh: bool,
}

impl Default for Settings {
    fn default() -> Settings {
        Settings {
            // 0 when the field is missing from a file: a version 1 file.
            settings_version: 0,
            local_root: String::new(),
            local_port: 0,
            fallback_port: 0,
            remote_history: Vec::new(),
            local_open_roots: Vec::new(),
            close_to_tray: true,
            auto_update_check: true,
            last_update_check: 0,
            last_seen_version: String::new(),
            notified_update: String::new(),
            dismissed_update: String::new(),
            proxy: crate::proxy::ProxyConfig::default(),
            webkit_accel: String::new(),
            webkit_fallback: false,
            webkit_soft_gl: false,
            webkit_software: false,
            download_dir: String::new(),
            download_ask: false,
            page_zoom: std::collections::BTreeMap::new(),
            analytics_enabled: true,
            analytics_client_id: String::new(),
            analytics_last_sent: 0,
            fresh: false,
        }
    }
}

impl Settings {
    pub fn load() -> Settings {
        std::fs::read(paths::settings_file())
            .ok()
            .and_then(|raw| Settings::parse(&raw))
            .unwrap_or_else(|| {
                let mut s = Settings::default();
                s.migrate();
                s.fresh = true;
                s
            })
    }

    /// Parses `desktop.json` (`migrate` brings an older file up to date).
    pub fn parse(raw: &[u8]) -> Option<Settings> {
        let mut s: Settings = serde_json::from_slice(raw).ok()?;
        s.migrate();
        Some(s)
    }

    /// Brings a file up to `SETTINGS_VERSION`. A version 1 file was written
    /// while close-to-tray still defaulted to off, so its stored value is
    /// read as the new default (on). Saved addresses are normalized and
    /// de-duplicated; unusable ones are dropped.
    pub fn migrate(&mut self) {
        if self.settings_version < 2 {
            self.close_to_tray = true;
        }
        let mut seen = Vec::new();
        for raw in std::mem::take(&mut self.remote_history) {
            if let Ok(u) = normalize_remote(&raw) {
                let u = u.to_string();
                if !seen.contains(&u) {
                    seen.push(u);
                }
            }
        }
        seen.truncate(HISTORY_MAX);
        self.remote_history = seen;
        if self.webkit_software && self.webkit_accel.trim().is_empty() {
            self.webkit_accel = "off".into();
        }
        self.webkit_software = false;
        self.settings_version = SETTINGS_VERSION;
    }

    pub fn save(&self) -> Result<(), String> {
        let file = paths::settings_file();
        paths::ensure_private_dir(&paths::data_dir()).map_err(|e| e.to_string())?;
        let tmp = file.with_extension("json.tmp");
        let body = serde_json::to_vec_pretty(self).map_err(|e| e.to_string())?;
        std::fs::write(&tmp, body).map_err(|e| e.to_string())?;
        std::fs::rename(&tmp, &file).map_err(|e| e.to_string())
    }

    /// What earlier runs learned about rendering (webkit.rs, Auto).
    pub fn webkit_learned(&self) -> crate::webkit::Learned {
        crate::webkit::Learned { fallback: self.webkit_fallback, soft_gl: self.webkit_soft_gl }
    }

    pub fn root(&self) -> std::path::PathBuf {
        if self.local_root.trim().is_empty() {
            paths::default_root()
        } else {
            std::path::PathBuf::from(self.local_root.trim())
        }
    }

    pub fn port(&self) -> u16 {
        if self.local_port == 0 {
            DEFAULT_PORT
        } else {
            self.local_port
        }
    }

    /// The automatic update check is on and the last one is a day old (or
    /// lies in the future: the clock was changed).
    pub fn update_check_due(&self, now: u64) -> bool {
        self.auto_update_check
            && (now < self.last_update_check || now - self.last_update_check >= UPDATE_CHECK_INTERVAL)
    }

    /// Records the running version. Returns the previous version when the
    /// app was updated since it last ran ("" when an older app, which did
    /// not record it, ran before); None on a fresh install or the same version.
    pub fn note_version(&mut self, current: &str) -> Option<String> {
        let previous = std::mem::replace(&mut self.last_seen_version, current.to_string());
        if previous == current || (previous.is_empty() && self.fresh) {
            return None;
        }
        Some(previous)
    }

    /// Whether to show the system notification for `version` (once per version).
    pub fn take_notification(&mut self, version: &str) -> bool {
        if version.is_empty() || self.notified_update == version {
            return false;
        }
        self.notified_update = version.to_string();
        true
    }

    /// Saves (or moves to the front) a normalized server address.
    pub fn remember_remote(&mut self, url: &str) {
        self.remote_history.retain(|u| u != url);
        self.remote_history.insert(0, url.to_string());
        self.remote_history.truncate(HISTORY_MAX);
    }
}

/// Normalizes a typed server address: adds https:// when no scheme is
/// given, accepts only http(s), drops fragments and trailing slashes.
pub fn normalize_remote(raw: &str) -> Result<url::Url, String> {
    let text = raw.trim();
    if text.is_empty() {
        return Err("Enter the address of an ARK server.".into());
    }
    let with_scheme = if text.contains("://") {
        text.to_string()
    } else {
        format!("https://{text}")
    };
    let mut url = url::Url::parse(&with_scheme).map_err(|e| format!("Not a valid address: {e}"))?;
    if url.scheme() != "http" && url.scheme() != "https" {
        return Err("Only http:// and https:// addresses are supported.".into());
    }
    if url.host_str().unwrap_or("").is_empty() {
        return Err("The address has no host name.".into());
    }
    url.set_fragment(None);
    if !url.path().ends_with('/') {
        let path = format!("{}/", url.path());
        url.set_path(&path);
    }
    Ok(url)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn fallback_port_round_trips_and_defaults_to_none() {
        assert_eq!(Settings::default().fallback_port, 0);
        assert_eq!(Settings::parse(br#"{"settingsVersion":2}"#).unwrap().fallback_port, 0);
        let s = Settings::parse(br#"{"settingsVersion":2,"fallbackPort":51384}"#).unwrap();
        assert_eq!(s.fallback_port, 51384);
        assert!(String::from_utf8(serde_json::to_vec(&s).unwrap()).unwrap().contains("\"fallbackPort\":51384"));
    }

    #[test]
    fn proxy_setting_round_trips_and_defaults_to_system() {
        assert_eq!(Settings::parse(br#"{"settingsVersion":2}"#).unwrap().proxy.mode, "system");
        let s = Settings::parse(br#"{"settingsVersion":2,"proxy":{"mode":"custom","url":"socks5://127.0.0.1:1080","bypass":["10.0.0.0/8"]}}"#).unwrap();
        assert_eq!(s.proxy.route(), crate::proxy::Route::Custom("socks5://127.0.0.1:1080".into()));
        let out = serde_json::to_string(&s).unwrap();
        assert!(out.contains(r#""proxy":{"mode":"custom","url":"socks5://127.0.0.1:1080","bypass":["10.0.0.0/8"]}"#), "{out}");
        // an unknown mode does not make the whole file unreadable
        assert_eq!(Settings::parse(br#"{"proxy":{"mode":"later"}}"#).unwrap().proxy.route(), crate::proxy::Route::System);
    }

    #[test]
    fn normalizes_remote_addresses() {
        assert_eq!(normalize_remote("ark.example.com").unwrap().as_str(), "https://ark.example.com/");
        assert_eq!(normalize_remote(" http://127.0.0.1:8890 ").unwrap().as_str(), "http://127.0.0.1:8890/");
        assert_eq!(normalize_remote("https://h/ark#x").unwrap().as_str(), "https://h/ark/");
        assert!(normalize_remote("file:///etc/passwd").is_err());
        assert!(normalize_remote("javascript:alert(1)").is_err());
        assert!(normalize_remote("").is_err());
    }

    #[test]
    fn close_to_tray_defaults_on_and_keeps_a_choice() {
        assert!(Settings::default().close_to_tray);
        assert!(Settings::parse(br#"{}"#).unwrap().close_to_tray);
        // version 1 files stored false while that was still the default
        assert!(Settings::parse(br#"{"mode":"local","closeToTray":false}"#).unwrap().close_to_tray);
        assert!(Settings::parse(br#"{"closeToTray":false,"closeToTrayChosen":true}"#).unwrap().close_to_tray);
        // a version 2 file keeps the value as stored
        let off = Settings::parse(br#"{"settingsVersion":2,"closeToTray":false,"closeToTrayChosen":false}"#).unwrap();
        assert!(!off.close_to_tray);
        assert!(Settings::parse(br#"{"settingsVersion":2,"closeToTray":true}"#).unwrap().close_to_tray);
        let out = serde_json::to_string(&off).unwrap();
        assert!(out.contains("\"closeToTray\":false") && !out.contains("closeToTrayChosen"), "{out}");
    }

    #[test]
    fn history_is_most_recent_first_and_bounded() {
        let mut s = Settings::default();
        for i in 0..20 {
            s.remember_remote(&format!("https://h{i}/"));
        }
        s.remember_remote("https://h5/");
        assert_eq!(s.remote_history[0], "https://h5/");
        assert_eq!(s.remote_history.len(), HISTORY_MAX);
        assert_eq!(s.remote_history.iter().filter(|u| *u == "https://h5/").count(), 1);
    }

    #[test]
    fn version_1_files_still_load_and_drop_the_chooser_fields() {
        let raw = br#"{"mode":"remote","remoteUrl":"https://b.example/","remoteHistory":["https://a.example/","https://b.example/"],
            "autoConnect":true,"localRoot":"D:/ark","localPort":18999,"localOpenRoots":["D:/data"],"closeToTray":false,"closeToTrayChosen":true}"#;
        let s = Settings::parse(raw).unwrap();
        assert_eq!(s.settings_version, SETTINGS_VERSION);
        assert_eq!(s.remote_history, vec!["https://a.example/", "https://b.example/"]);
        assert_eq!(s.local_root, "D:/ark");
        assert_eq!(s.local_port, 18999);
        assert_eq!(s.local_open_roots, vec!["D:/data"]);
        assert!(s.close_to_tray);
        // the chooser fields are not written back
        let out = serde_json::to_string(&s).unwrap();
        let top: serde_json::Value = serde_json::from_str(&out).unwrap();
        for key in ["autoConnect", "mode", "remoteUrl", "closeToTrayChosen"] {
            assert!(top.get(key).is_none(), "{key} in {out}");
        }
        assert!(out.contains("\"settingsVersion\":2"));
    }

    #[test]
    fn saved_servers_are_normalized_and_deduped() {
        let raw = br#"{"remoteUrl":"ark.example.com","remoteHistory":["https://ark.example.com/","javascript:x","http://h:1/a","ark.example.com"]}"#;
        let s = Settings::parse(raw).unwrap();
        assert_eq!(s.remote_history, vec!["https://ark.example.com/", "http://h:1/a/"]);
        let s = Settings::parse(br#"{"settingsVersion":2,"remoteUrl":"https://x/","remoteHistory":["https://y/"]}"#).unwrap();
        assert_eq!(s.remote_history, vec!["https://y/"]);
        // a fresh install has nothing to migrate
        assert!(Settings::parse(b"{}").unwrap().remote_history.is_empty());
    }

    #[test]
    fn an_updated_app_is_noticed_once() {
        // fresh install: nothing to announce, the version is recorded
        let mut s = Settings { fresh: true, ..Settings::default() };
        assert_eq!(s.note_version("2.1.2"), None);
        assert_eq!(s.last_seen_version, "2.1.2");
        assert_eq!(s.note_version("2.1.2"), None);
        // updated: the previous version, once
        assert_eq!(s.note_version("2.2.0").as_deref(), Some("2.1.2"));
        assert_eq!(s.note_version("2.2.0"), None);
        // a file written by an older app (no lastSeenVersion): updated from an unknown version
        let mut old = Settings::parse(br#"{"settingsVersion":2,"lastUpdateCheck":5}"#).unwrap();
        assert!(!old.fresh);
        assert_eq!(old.note_version("2.1.2").as_deref(), Some(""));
        let out = serde_json::to_string(&old).unwrap();
        assert!(out.contains("\"lastSeenVersion\":\"2.1.2\"") && !out.contains("fresh"));
    }

    #[test]
    fn the_update_notification_shows_once_per_version() {
        let mut s = Settings::default();
        assert!(s.take_notification("2.1.2"));
        assert!(!s.take_notification("2.1.2"));
        assert!(s.take_notification("2.2.0"));
        assert!(!s.take_notification(""));
        let s = Settings::parse(br#"{"notifiedUpdate":"2.2.0","dismissedUpdate":"2.2.0"}"#).unwrap();
        assert_eq!((s.notified_update.as_str(), s.dismissed_update.as_str()), ("2.2.0", "2.2.0"));
    }

    #[test]
    fn automatic_update_check_is_on_by_default_every_12_hours() {
        let day = UPDATE_CHECK_INTERVAL;
        let s = Settings::default();
        assert!(s.auto_update_check);
        // never checked: due on the first start
        assert!(s.update_check_due(20 * day));
        // older files have no such fields: on, never checked
        let s = Settings::parse(br#"{"settingsVersion":2}"#).unwrap();
        assert!(s.auto_update_check && s.last_update_check == 0);
        let s = Settings { last_update_check: 10 * day, ..Settings::default() };
        assert!(!s.update_check_due(10 * day + day - 1));
        assert!(s.update_check_due(11 * day));
        // a clock set back does not stop the checks for good
        assert!(s.update_check_due(day));
        // switched off: never
        let off = Settings::parse(br#"{"autoUpdateCheck":false,"lastUpdateCheck":5}"#).unwrap();
        assert!(!off.auto_update_check && off.last_update_check == 5);
        assert!(!off.update_check_due(100 * day));
        // written back under the same names
        let out = serde_json::to_string(&off).unwrap();
        assert!(out.contains("\"autoUpdateCheck\":false") && out.contains("\"lastUpdateCheck\":5"));
    }

    #[test]
    fn webkit_accel_defaults_to_auto_and_migrates_the_old_switch() {
        let s = Settings::parse(br#"{"settingsVersion":2}"#).unwrap();
        assert_eq!(s.webkit_accel, "");
        assert!(!s.webkit_fallback);
        // 2.1.10's "turn off hardware acceleration" becomes "off".
        let old = Settings::parse(br#"{"settingsVersion":2,"webkitSoftware":true}"#).unwrap();
        assert_eq!(old.webkit_accel, "off");
        let out = serde_json::to_string(&old).unwrap();
        assert!(out.contains("\"webkitAccel\":\"off\"") && !out.contains("webkitSoftware"));
        // A mode chosen since then is kept.
        let chosen = Settings::parse(br#"{"settingsVersion":2,"webkitSoftware":true,"webkitAccel":"on"}"#).unwrap();
        assert_eq!(chosen.webkit_accel, "on");
        let fell = Settings::parse(br#"{"settingsVersion":2,"webkitFallback":true}"#).unwrap();
        assert!(fell.webkit_fallback);
    }

    #[test]
    fn page_zoom_steps() {
        assert_eq!(zoom_step(1.0, "in"), 1.1);
        assert_eq!(zoom_step(1.0, "out"), 0.9);
        assert_eq!(zoom_step(1.25, "reset"), 1.0);
        assert_eq!(zoom_step(3.0, "in"), 3.0);
        assert_eq!(zoom_step(0.5, "out"), 0.5);
        assert_eq!(zoom_step(1.2, "in"), 1.25);
        assert_eq!(zoom_step(1.2, "out"), 1.1);
        assert_eq!(zoom_step(f64::NAN, "apply"), 1.0);
        assert_eq!(zoom_step(9.0, "apply"), 3.0);
        let s = Settings::parse(br#"{"settingsVersion":2,"pageZoom":{"main":1.25}}"#).unwrap();
        assert_eq!(s.page_zoom.get("main"), Some(&1.25));
        assert!(Settings::parse(b"{}").unwrap().page_zoom.is_empty());
    }
}
