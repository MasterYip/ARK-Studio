// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Release updater, update progress, and desktop notification commands.

use std::sync::atomic::Ordering;
use std::sync::OnceLock;
use std::time::Duration;

use serde_json::{json, Value};
use tauri::{AppHandle, Url};
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_opener::OpenerExt;

use crate::*;

/// Set at build time by CI when the updater signing key exists; overrides
/// `plugins.updater.pubkey` in tauri.conf.json.
pub(crate) const UPDATER_PUBKEY: Option<&str> = option_env!("ARK_UPDATER_PUBKEY");
/// The updater public key in use (see `pick_pubkey`); set once in `run`.
pub(crate) static UPDATER_KEY: OnceLock<Option<String>> = OnceLock::new();
/// GitHub releases of ARK Studio (About: release notes, portable downloads).
pub(crate) const RELEASES_URL: &str = "https://github.com/MasterYip/ARK-Studio/releases";

/// The updater key: the build-time variable first, then tauri.conf.json.
pub(crate) fn pick_pubkey(env: Option<&str>, config: Option<&str>) -> Option<String> {
    env.into_iter().chain(config).map(str::trim).find(|k| !k.is_empty()).map(String::from)
}

pub(crate) fn updater_key() -> Option<&'static str> {
    UPDATER_KEY.get().and_then(|k| k.as_deref())
}

pub(crate) fn updater_enabled() -> bool {
    updater_key().is_some()
}

/// How this copy was installed. The bundler marks the binary it packs into
/// each installer (NSIS, MSI, .deb, AppImage; macOS is always an .app); the
/// Windows portable zip (release.yml copies the unmarked
/// `target/<triple>/release/ark-studio.exe`) and plain builds carry no mark.
pub(crate) fn install_kind() -> &'static str {
    use tauri::utils::config::BundleType;
    match tauri::utils::platform::bundle_type() {
        Some(BundleType::Nsis) => "nsis",
        Some(BundleType::Msi) => "msi",
        Some(BundleType::Deb) => "deb",
        Some(BundleType::Rpm) => "rpm",
        Some(BundleType::AppImage) => "appimage",
        Some(BundleType::App | BundleType::Dmg) => "app",
        None => "portable",
    }
}

/// The updater can replace this copy (an installer build, not portable).
pub(crate) fn self_install(kind: &str) -> bool {
    kind != "portable"
}

/// The release page of `version`, or the latest release.
pub(crate) fn release_page(version: Option<&str>) -> String {
    let version = version.map(|v| v.trim().trim_start_matches('v')).filter(|v| {
        !v.is_empty() && v.len() <= 40 && v.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+'))
    });
    match version {
        Some(v) => format!("{RELEASES_URL}/tag/v{v}"),
        None => format!("{RELEASES_URL}/latest"),
    }
}


/// About: what the updater can do here and what it last found.
pub(crate) fn update_info(app: &AppHandle) -> Value {
    let kind = install_kind();
    let s = settings_snapshot(app);
    json!({
        "current": app.package_info().version.to_string(),
        "enabled": updater_enabled(),
        "install": kind,
        "selfInstall": self_install(kind),
        "available": state(app).update.lock().unwrap().clone(),
        "autoCheck": s.auto_update_check,
        "lastCheck": s.last_update_check,
        "dismissed": s.dismissed_update,
        "notice": state(app).notice.lock().unwrap().clone(),
    })
}


/// Asks the release endpoint for a newer version and remembers the answer
/// (About, the tray). A successful check counts as the day's check.
pub(crate) async fn fetch_update(app: &AppHandle) -> Result<Option<tauri_plugin_updater::Update>, String> {
    use tauri_plugin_updater::UpdaterExt;
    // Settings › Proxy for the release lookups and the download.
    let mut builder = app.updater_builder();
    match settings_snapshot(app).proxy.route() {
        proxy::Route::System => {}
        proxy::Route::Direct => builder = builder.no_proxy(),
        proxy::Route::Custom(url) => {
            if let Ok(url) = Url::parse(&url) {
                builder = builder.proxy(url);
            }
        }
    }
    let update = builder.build().map_err(|e| e.to_string())?.check().await.map_err(|e| e.to_string())?;
    {
        let st = state(app);
        let mut s = st.settings.lock().unwrap();
        s.last_update_check = now_secs();
        if let Err(e) = s.save() {
            eprintln!("ark-studio: settings: {e}");
        }
    }
    let found = update.as_ref().map(|u| u.version.clone());
    let changed = {
        let st = state(app);
        let mut current = st.update.lock().unwrap();
        let changed = *current != found;
        *current = found.clone();
        changed
    };
    if changed {
        refresh_tray_menu(app);
        update_tray_tooltip(app);
        if let Some(v) = found.as_deref() {
            announce_update(app, v);
        }
    }
    Ok(update)
}

/// A system notification (best effort: the system may have them turned off).
pub(crate) fn notify(app: &AppHandle, title: &str, body: &str) {
    if let Err(e) = app.notification().builder().title(title).body(body).show() {
        eprintln!("ark-studio: notification: {e}");
    }
}

/// A system notification for an ARK page ("WM-HOI finished a turn",
/// web/js/session-notices.js): plain text, cut to a sensible length.
#[tauri::command]
pub(crate) fn show_notification(app: AppHandle, webview: tauri::Webview, title: String, body: String) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let title: String = title.chars().filter(|c| !c.is_control()).take(120).collect();
    let body: String = body.chars().filter(|c| *c == '\n' || !c.is_control()).take(400).collect();
    if title.trim().is_empty() {
        return Err("A notification needs a title.".into());
    }
    notify(&app, &title, &body);
    Ok(())
}

/// "ARK Studio 2.x.y is available": once per version.
pub(crate) fn announce_update(app: &AppHandle, version: &str) {
    let first = {
        let st = state(app);
        let mut s = st.settings.lock().unwrap();
        let first = s.take_notification(version);
        if first {
            if let Err(e) = s.save() {
                eprintln!("ark-studio: settings: {e}");
            }
        }
        first
    };
    if first {
        notify(app, &update_text("available_title", version), update_text("available_body", version).as_str());
    }
}

/// The tray icon's tooltip names a newer version and the running downloads.
pub(crate) fn update_tray_tooltip(app: &AppHandle) {
    let Some(tray) = app.tray_by_id(TRAY) else { return };
    let mut tip = match state(app).update.lock().unwrap().as_deref() {
        Some(v) => format!("ARK Studio · {}", update_text("available_title", v)),
        None => "ARK Studio".to_string(),
    };
    let remote = state(app).remote.lock().unwrap().clone();
    if let Some(remote) = remote {
        tip.push('\n');
        tip.push_str(&remote_access::tooltip_line(&remote, system_zh()));
    }
    let line = download_tasks::tooltip_line(app);
    if !line.is_empty() {
        tip.push('\n');
        tip.push_str(&line);
    }
    // Windows cuts tooltips at 127 characters.
    let tip: String = tip.chars().take(120).collect();
    let _ = tray.set_tooltip(Some(tip));
}

/// Update notices in the system language (worded like ui/i18n.js).
pub(crate) fn update_text(key: &str, version: &str) -> String {
    let zh = system_zh();
    match key {
        "available_title" => if zh { format!("ARK Studio {version} 可用") } else { format!("ARK Studio {version} is available") },
        "available_body" => if zh {
            "打开 ARK Studio，点「更新」即可安装；托盘菜单里也有。".to_string()
        } else {
            "Open ARK Studio and choose Update to install it; it is also in the tray menu.".to_string()
        },
        "updated_title" => if zh { format!("ARK Studio 已更新到 {version}") } else { format!("ARK Studio was updated to {version}") },
        "updated_body" => if zh { "首页列出了这次更新的主要内容。".to_string() } else { "The Home page lists what changed.".to_string() },
        _ => String::new(),
    }
}

/// First start of a new version: remember it, keep the "updated to" notice
/// (key changes from the bundled CHANGELOG.md) and tell the system once.
pub(crate) fn note_updated(app: &AppHandle) {
    let current = app.package_info().version.to_string();
    let previous = {
        let st = state(app);
        let mut s = st.settings.lock().unwrap();
        let before = s.last_seen_version.clone();
        let previous = s.note_version(&current);
        if s.last_seen_version != before {
            if let Err(e) = s.save() {
                eprintln!("ark-studio: settings: {e}");
            }
        }
        previous
    };
    let Some(previous) = previous else { return };
    *state(app).notice.lock().unwrap() = Some(json!({
        "version": current,
        "previous": previous,
        "changes": changelog::notes(changelog::CHANGELOG, &current, 6),
        "url": release_page(Some(&current)),
    }));
    notify(app, &update_text("updated_title", &current), &update_text("updated_body", &current));
}

/// The update state for the local Home's banner (no network: what the last
/// check found). Same shape as `update_info`.
#[tauri::command]
pub(crate) fn update_state(app: AppHandle) -> Value {
    update_info(&app)
}

/// About: "Check for updates" (`install` false) and "Update and restart"
/// (`install` true: download, stop the local server, install, restart).
/// Returns the same shape as `update_info`.
#[tauri::command]
pub(crate) async fn check_update(app: AppHandle, install: bool) -> Result<Value, String> {
    if !updater_enabled() {
        return Ok(update_info(&app));
    }
    if install && !self_install(install_kind()) {
        return Err("This copy of ARK Studio cannot install updates itself. Download the new version instead.".into());
    }
    {
        let st = state(&app);
        let mut progress = st.update_progress.lock().unwrap();
        if progress.busy() {
            return Err(if system_zh() { "更新已在下载。".into() } else { "The update is already downloading.".into() });
        }
        // Taken at once, so a second "Update" from another page waits.
        if install { progress.start("", Instant::now()) } else { progress.reset() }
    }
    if install {
        tell_update_progress(&app);
    }
    let update = match fetch_update(&app).await {
        Ok(update) => update,
        Err(e) if install => return Err(update_failed(&app, e)),
        Err(e) => return Err(e),
    };
    if install && update.is_none() {
        state(&app).update_progress.lock().unwrap().clear();
        tell_update_progress(&app);
    }
    if let (true, Some(update)) = (install, update) {
        state(&app).update_progress.lock().unwrap().start(&update.version, Instant::now());
        tell_update_progress(&app);
        let on_chunk = {
            let app = app.clone();
            move |len: usize, total: Option<u64>| {
                let due = state(&app).update_progress.lock().unwrap().chunk(len, total, Instant::now());
                if due {
                    tell_update_progress(&app);
                }
            }
        };
        let on_finish = {
            let app = app.clone();
            move || {
                state(&app).update_progress.lock().unwrap().installing();
                tell_update_progress(&app);
            }
        };
        let bytes = match update.download(on_chunk, on_finish).await {
            Ok(bytes) => bytes,
            Err(e) => return Err(update_failed(&app, e.to_string())),
        };
        // The installer replaces ark-server too: stop it first.
        state(&app).quitting.store(true, Ordering::SeqCst);
        let handle = app.clone();
        let _ = tauri::async_runtime::spawn_blocking(move || stop_sidecar(&handle)).await;
        if let Err(e) = update.install(bytes) {
            // Nothing was replaced: bring the local server back.
            state(&app).quitting.store(false, Ordering::SeqCst);
            if *state(&app).current.lock().unwrap() == Current::Local {
                off_main(&app, go_local);
            }
            return Err(update_failed(&app, e.to_string()));
        }
        app.restart();
    }
    Ok(update_info(&app))
}

/// The download of "Update and restart" now (a page opened mid-download):
/// {phase: "idle" | "downloading" | "installing" | "failed", version,
/// downloaded, total (null while unknown), speed (bytes/s), error}.
#[tauri::command]
pub(crate) fn update_progress(app: AppHandle) -> Value {
    state(&app).update_progress.lock().unwrap().snapshot()
}

/// Every page of the app hears about the update download (shell.js
/// `__ARK_UPDATE_PROGRESS__`, then the page's "ark:desktop-update-progress").
pub(crate) fn tell_update_progress(app: &AppHandle) {
    let snapshot = state(app).update_progress.lock().unwrap().snapshot();
    let script = format!("window.__ARK_UPDATE_PROGRESS__&&window.__ARK_UPDATE_PROGRESS__({snapshot})");
    for window in app.webview_windows().values() {
        let _ = window.eval(script.as_str());
    }
}

/// Records a failed download or install and tells the pages; the error to return.
pub(crate) fn update_failed(app: &AppHandle, error: String) -> String {
    state(app).update_progress.lock().unwrap().failed(&error);
    tell_update_progress(app);
    error
}

/// Settings > About on the local ARK page: "Check for updates when ARK
/// Studio starts". Returns the same shape as `update_info`.
#[tauri::command]
pub(crate) fn set_update_auto_check(app: AppHandle, webview: tauri::Webview, enabled: bool) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        s.auto_update_check = enabled;
        s.save()?;
    }
    Ok(update_info(&app))
}

/// About: a release page in the browser (`version`: that release, else the
/// latest; the portable build's "Download").
#[tauri::command]
pub(crate) fn open_releases(app: AppHandle, version: Option<String>) -> Result<(), String> {
    app.opener().open_url(release_page(version.as_deref()), None::<&str>).map_err(|e| e.to_string())
}

/// The automatic check at start: once a day at most, when the updater is
/// built in and the user left it on; a failure waits for the next start.
pub(crate) fn spawn_update_check(app: &AppHandle) {
    if !updater_enabled() {
        return;
    }
    let handle = app.clone();
    tauri::async_runtime::spawn(async move {
        // Leave the network to the local server's start first; then look
        // every hour whether a check is due (every 12 hours while running).
        let mut wait = Duration::from_secs(8);
        loop {
            let _ = tauri::async_runtime::spawn_blocking(move || std::thread::sleep(wait)).await;
            wait = Duration::from_secs(60 * 60);
            if !settings_snapshot(&handle).update_check_due(now_secs()) {
                continue;
            }
            if let Err(e) = fetch_update(&handle).await {
                eprintln!("ark-studio: update check: {e}");
            }
        }
    });
}

/// "Later" in the app window's update notice: hide it for `version`.
#[tauri::command]
pub(crate) fn dismiss_update(app: AppHandle, webview: tauri::Webview, version: String) -> Result<Value, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let version: String = version.trim().trim_start_matches('v').chars().take(40).collect();
    {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        s.dismissed_update = version;
        s.save()?;
    }
    Ok(update_info(&app))
}


/// Closes the "ARK Studio was updated to ..." notice (local Home, About).
#[tauri::command]
pub(crate) fn dismiss_update_notice(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    *state(&app).notice.lock().unwrap() = None;
    Ok(update_info(&app))
}

