// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! ARK Studio desktop shell (Tauri 2).
//!
//! The app always runs the bundled `ark-server` as a private loopback
//! sidecar (see `sidecar.rs`) and opens its Home: one default page, no
//! connection chooser. Saved remote ARK servers are one click away in the
//! local page's project switcher, in the tray and in Settings.
//!
//! Two borderless windows:
//!
//! * "main": always a server's own URL (or a bundled status page):
//!   - the local ARK, through its one-time claim URL;
//!   - a saved remote server, opened directly (sign-in happens on the
//!     server's own page; the app stores no passwords).
//! * "settings": the bundled Settings page (`ui/index.html`): local project
//!   folder and port, "Connect to a server…" with the saved servers, trusted
//!   folders, close-to-tray, data folder, server log and About (version, updates).
//!
//! What a page may call (Tauri capabilities; checked again in the commands):
//!
//! * bundled pages (Settings, status page): everything they need;
//! * the local ARK page: the window controls, the local-open bridge and the
//!   desktop hub (saved servers, their status, opening one, Settings);
//! * remote ARK pages: the window controls, the local-open bridge, "back to
//!   this computer" and their own desktop context only. They never see the
//!   saved servers or anything else about the local side. A remote page may
//!   also hand the app a one-time "Link this desktop" code for its own
//!   server (link_server); see links.rs.
//!
//! Desktop links (links.rs): with a saved server's per-device token the app
//! lists and creates projects there itself (from Rust, never from a page) and
//! hands the local ARK page the results.
//!
//! Window chrome: on Windows and Linux both windows are undecorated; ARK draws
//! the window controls (src/shell.js) and the page marks its drag regions.
//! On macOS the windows keep the native traffic lights over the page
//! (Overlay title bar, hidden title).
//!
//! Closing a window hides it to the tray (default), or quits when that
//! setting is off. Quitting stops the sidecar.
//!
//! Creating a window (`main_window`, `settings_window`) must not happen on
//! the main thread inside a synchronous command or a menu/tray handler: on
//! Windows, `WebviewWindowBuilder::build` deadlocks WebView2 there and the
//! app stops responding. Commands that may create a window are `async` (and
//! build through `spawn_blocking`); tray, menu and single-instance handlers
//! hand that work to another thread (`off_main`).
//!
//! Updates (Settings > About, and a banner on the local Home): the Tauri
//! updater checks `latest.json` of the latest GitHub release, then of the
//! fixed `updater` release (signed with the project's updater key), at most
//! once a day at start, and on demand. Installer builds update
//! themselves; the Windows portable build links to the release instead.

mod analytics;
mod changelog;
mod download_manager;
mod download_tasks;
mod downloads;
mod external;
mod links;
mod measure;
mod noproxy;
mod paths;
mod probe;
mod proxy;
mod remote_access;
mod remote_open;
mod servers;
mod settings;
mod sidecar;
mod tray_popup;
mod update_progress;
mod webkit;
mod worker_bridge;

mod commands_downloads;
mod commands_servers_remote;
mod commands_settings;
mod commands_updater;
mod tray_wiring;
mod window_nav;

use std::collections::HashSet;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tauri::menu::MenuItem;
use tauri::{AppHandle, Manager, RunEvent, Url, WebviewWindow, WindowEvent};

use links::Links;
use servers::Target;
use settings::Settings;
use sidecar::Sidecar;

pub(crate) use commands_downloads::*;
pub(crate) use commands_servers_remote::*;
pub(crate) use commands_settings::*;
pub(crate) use commands_updater::*;
pub(crate) use tray_wiring::*;
pub(crate) use window_nav::*;

const MAIN: &str = "main";
const SETTINGS: &str = "settings";
const TRAY: &str = "ark";
const READY_TIMEOUT: Duration = Duration::from_secs(45);

/// Window permissions every page of the app may use (controls, dragging).
const WINDOW_PERMISSIONS: &[&str] = &[
    "core:window:allow-minimize",
    "core:window:allow-toggle-maximize",
    "core:window:allow-internal-toggle-maximize",
    "core:window:allow-is-maximized",
    "core:window:allow-start-dragging",
    "allow-close-window",
    // Ctrl+= / Ctrl+- / Ctrl+0 and Ctrl+wheel: the page zoom (shell.js).
    "allow-page-zoom",
    // Linux: the rendering watchdog's frame reports (shell.js, webkit.rs).
    "allow-webview-heartbeat",
    "allow-webview-renderer",
    "allow-webview-frames",
];
/// Commands every ARK server page may use, local or remote: the local-open
/// bridge, "back to this computer", the page's own desktop context and the
/// image copy bridge.
const SERVER_PERMISSIONS: &[&str] = &[
    "allow-open-local-path",
    "allow-desktop-context",
    "allow-go-local-home",
    "allow-link-server",
    "allow-copy-image-png",
    // "WM-HOI finished a turn" from ARK pages (web/js/session-notices.js).
    "allow-show-notification",
    "allow-device-id",
    "allow-measure-paths",
    // Resources: open a location over SSH or in VS Code / Cursor (remote_open.rs).
    "allow-open-ssh-terminal",
    "allow-ssh-config-match",
    "allow-open-editor-url",
    "allow-ssh-config-ensure",
    "allow-ssh-key-candidates",
    "allow-choose-ssh-key",
    // The download manager (2.1.12, download_tasks.rs): pages hand their
    // downloads over (web/js/download-link.js) and open the Downloads window.
    "allow-queue-download",
    "allow-queue-download-bytes",
    "allow-open-downloads",
    // "Show in folder" on a finished download (shell.js, downloads.rs);
    // "Save as" for page downloads (web/js/download-link.js, before 2.1.12).
    "allow-show-download",
    "allow-save-download",
    "allow-save-bytes",
    "allow-cancel-download",
    // "ARK Studio 2.x.y is available" in the app window (shell.js) and the
    // About dot: read the update state, "Later" for a version, and open the
    // app's own settings at a section (Settings > App on any ARK page).
    "allow-update-state",
    "allow-dismiss-update",
    // The download progress of "Update and restart" (About, the notice).
    "allow-update-progress",
    "allow-open-app-settings",
    // Zero-command local computer bridge (T-0247 / worker_bridge.rs).
    "allow-worker-status",
    "allow-worker-start",
    "allow-worker-stop",
    "allow-worker-pick-dir",
];
/// The desktop hub: only the local ARK page (and the bundled pages).
const LOCAL_PERMISSIONS: &[&str] = &[
    "allow-desktop-servers",
    "allow-server-status",
    "allow-open-server",
    "allow-open-settings",
    "allow-server-projects",
    "allow-create-server-project",
    "allow-unlink-server",
    // Settings > About and App on the local page: check, install, open the
    // release page (portable builds), turn the automatic check on or off and
    // close the "updated to" notice.
    "allow-check-update",
    "allow-open-releases",
    "allow-set-update-auto-check",
    "allow-dismiss-update-notice",
    // Settings > Project storage location: the native folder picker.
    "allow-choose-project-folder",
    // The gate's "not the app" page in the window: a fresh claim (shell.js).
    "allow-reclaim-local",
];

#[derive(Clone, Debug, Default, PartialEq)]
enum Current {
    #[default]
    None,
    Starting,
    Local,
    Remote(String),
    Offline,
}

#[derive(Default)]
struct AppState {
    sidecar: Mutex<Option<Sidecar>>,
    current: Mutex<Current>,
    /// Origins with the server capability (local and remote ARK pages).
    granted: Mutex<HashSet<String>>,
    /// Local sidecar origins that also have the hub capability.
    granted_local: Mutex<HashSet<String>>,
    settings: Mutex<Settings>,
    /// Desktop links (per-server device tokens).
    links: Mutex<Links>,
    tray_items: Mutex<Option<TrayItems>>,
    quitting: AtomicBool,
    /// The newer version the last update check found.
    update: Mutex<Option<String>>,
    /// "ARK Studio was updated to ...": {version, previous, changes, url}
    /// after the first start of a new version, until the person closes it.
    notice: Mutex<Option<Value>>,
    /// Page downloads of this run (downloads.rs).
    downloads: downloads::Downloads,
    /// The download manager's list and jobs (download_tasks.rs).
    download_manager: download_tasks::Manager,
    /// Managed `ark-server worker` child processes for remote agent access (worker_bridge.rs).
    worker_bridge: worker_bridge::WorkerManager,
    /// Linux: frames the main window's page reported (webkit.rs watchdog).
    stall: Mutex<webkit::Stall>,
    /// Linux: the main window's WebGL renderer (shell.js, webview_renderer).
    gl_renderer: Mutex<String>,
    /// Linux: the main window's last frame-time samples (shell.js, webview_frames).
    frames: Mutex<Vec<Value>>,
    /// The download of "Update and restart" (update_progress.rs).
    update_progress: Mutex<update_progress::Progress>,
    /// The local server's remote access while it is on (remote_access.rs).
    remote: Mutex<Option<remote_access::Status>>,
}

struct TrayItems {
    start: MenuItem<tauri::Wry>,
    stop: MenuItem<tauri::Wry>,
    /// Rows of running downloads (id, item); text updated in place.
    downloads: Vec<(u64, MenuItem<tauri::Wry>)>,
}


/// Runs `f` on a new thread. Tray, menu and single-instance callbacks run on
/// the main thread, where creating a window deadlocks WebView2 on Windows;
/// from another thread the event loop creates it.
fn off_main(app: &AppHandle, f: impl FnOnce(&AppHandle) + Send + 'static) {
    let handle = app.clone();
    std::thread::spawn(move || f(&handle));
}

fn platform() -> &'static str {
    if cfg!(windows) {
        "windows"
    } else if cfg!(target_os = "macos") {
        "macos"
    } else {
        "linux"
    }
}

fn state(app: &AppHandle) -> tauri::State<'_, AppState> {
    app.state::<AppState>()
}

fn user_agent(app: &AppHandle) -> String {
    format!("ARK-Studio-Desktop/{}", app.package_info().version)
}

/// A client for one call to a server. Built per call so that it follows
/// Settings › Proxy and the current system proxy settings (proxy tools
/// switch them while the app runs).
fn http(app: &AppHandle) -> reqwest::Client {
    let b = reqwest::Client::builder()
        .user_agent(user_agent(app))
        .connect_timeout(Duration::from_secs(12))
        .timeout(Duration::from_secs(20));
    proxy::client_builder(b, &settings_snapshot(app).proxy).build().unwrap_or_default()
}

/// Origin of the bundled pages (`app.windows[].useHttpsScheme` is false).
fn app_origin() -> Url {
    let base = if cfg!(windows) { "http://tauri.localhost/" } else { "tauri://localhost/" };
    Url::parse(base).expect("static url")
}

/// A page of the bundled UI (`index.html`, `offline.html?...`).
fn app_page(page: &str) -> Url {
    app_origin().join(page).expect("bundled page url")
}

fn is_bundled(url: &Url) -> bool {
    match url.scheme() {
        "tauri" => url.host_str() == Some("localhost"),
        "http" | "https" => url.host_str() == Some("tauri.localhost"),
        _ => false,
    }
}

fn focus(w: &WebviewWindow) {
    let _ = w.unminimize();
    let _ = w.show();
    let _ = w.set_focus();
}

fn settings_snapshot(app: &AppHandle) -> Settings {
    state(app).settings.lock().unwrap().clone()
}

/// The saved servers with their link state (never the token).
fn servers_json(app: &AppHandle, history: &[String]) -> Vec<Value> {
    let links = state(app).links.lock().unwrap().clone();
    servers::list(history)
        .into_iter()
        .map(|e| {
            let link = links.get(&e.url);
            json!({
                "url": e.url,
                "origin": e.origin,
                "label": e.label,
                "linked": link.is_some(),
                "user": link.map(|l| l.user.clone()),
            })
        })
        .collect()
}

fn sidecar_origin(app: &AppHandle) -> Option<String> {
    state(app).sidecar.lock().unwrap().as_mut().and_then(|s| s.alive().then(|| s.origin()))
}

// ---------------------------------------------------------------- callers

/// Who called a command, from the calling page's URL (never from arguments).
#[derive(Debug)]
enum Caller {
    /// The bundled Settings / status pages.
    Bundled,
    /// The local ARK page (the running sidecar's origin).
    Local,
    /// A remote ARK page (an origin the app opened).
    Remote(Url),
    Other,
}

fn caller(app: &AppHandle, webview: &tauri::Webview) -> Caller {
    let Ok(url) = webview.url() else { return Caller::Other };
    if is_bundled(&url) {
        return Caller::Bundled;
    }
    let origin = url.origin().ascii_serialization();
    if sidecar_origin(app).is_some_and(|o| o == origin) {
        return Caller::Local;
    }
    if (url.scheme() == "http" || url.scheme() == "https") && state(app).granted.lock().unwrap().contains(&origin) {
        return Caller::Remote(url);
    }
    Caller::Other
}

/// The desktop hub is for the local ARK page and the bundled pages only.
fn require_hub(app: &AppHandle, webview: &tauri::Webview) -> Result<(), String> {
    match caller(app, webview) {
        Caller::Bundled | Caller::Local => Ok(()),
        _ => Err("Only the local ARK page of ARK Studio may use this.".into()),
    }
}


/// The path every start opens (also the relaunch after an update): the
/// local Home, through a claim (go_local); no saved address is restored.
const STARTUP_PATH: &str = "/";

/// Every start opens the local Home (the one default page): the local server
/// starts in the background with the saved folder and port.
fn startup(app: AppHandle) {
    go_local_at(&app, STARTUP_PATH);
}

/// Links of servers that are no longer saved (desktop.json edited by hand)
/// are dropped and their device sessions ended (best effort).
fn drop_stale_links(app: &AppHandle) {
    let stale = {
        let st = state(app);
        let history = st.settings.lock().unwrap().remote_history.clone();
        let mut l = st.links.lock().unwrap();
        let gone = l.retain_saved(&history);
        if !gone.is_empty() {
            let _ = l.save();
        }
        gone
    };
    for (server, link) in stale {
        let handle = app.clone();
        tauri::async_runtime::spawn(async move {
            let _ = server_call(&handle, &server, reqwest::Method::DELETE, "api/mobile/session", Some(&link.token), None).await;
        });
    }
}

/// Stops every ark-server running from this executable's folder (installer
/// hooks: an upgrade must not leave a stale sidecar behind).
pub fn stop_installed_sidecars() {
    sidecar::kill_in_app_dir();
}

pub fn run() {
    // The window's requests to its own 127.0.0.1 server must not go through
    // a proxy (noproxy.rs); before any window, thread or the sidecar starts.
    noproxy::apply();
    // Settings › Proxy (proxy.rs): the environment of this process and the
    // sidecar; read before any thread exists.
    let settings = Settings::load();
    proxy::apply_env(&settings.proxy);
    // Linux: GPU, compatible or CPU rendering; WebKitGTK reads its
    // variables when it starts (webkit.rs).
    webkit::init(&settings.webkit_accel, settings.webkit_learned());
    // HTTPS to remote servers (reqwest over rustls) needs a crypto provider.
    let _ = rustls::crypto::ring::default_provider().install_default();
    // First start: create the default project folder (next to the app for
    // the Windows installer / portable zip, else in the per-user data dir).
    let _ = std::fs::create_dir_all(paths::default_root());
    sidecar::kill_orphan();
    let context = tauri::generate_context!();
    let config_key = context.config().plugins.0.get("updater").and_then(|u| u.get("pubkey")).and_then(Value::as_str);
    let _ = UPDATER_KEY.set(pick_pubkey(UPDATER_PUBKEY, config_key));
    let mut builder = tauri::Builder::default()
        // A second start brings this one forward (from the main thread: off_main).
        .plugin(tauri_plugin_single_instance::init(|app, _argv, _cwd| off_main(app, show_app)))
        .plugin(
            tauri_plugin_window_state::Builder::default()
                .with_denylist(&[SETTINGS, download_tasks::LABEL])
                .with_state_flags(
                    // Decorations are ours to decide (borderless), never restored.
                    tauri_plugin_window_state::StateFlags::all()
                        & !tauri_plugin_window_state::StateFlags::VISIBLE
                        & !tauri_plugin_window_state::StateFlags::DECORATIONS,
                )
                .build(),
        )
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        // The plugin's own "open links on click" script calls the IPC, which
        // the ARK page (served by the local or a remote server, not the app)
        // may not use: the click was swallowed and nothing opened. Without it,
        // target=_blank links reach on_new_window, which opens the browser.
        .plugin(tauri_plugin_opener::Builder::new().open_js_links_on_click(false).build());
    if let Some(key) = updater_key() {
        builder = builder.plugin(tauri_plugin_updater::Builder::new().pubkey(key).build());
    }
    let app = builder
        .manage(AppState {
            settings: Mutex::new(settings),
            links: Mutex::new(Links::load()),
            download_manager: download_tasks::Manager::load(),
            ..Default::default()
        })
        .invoke_handler(tauri::generate_handler![
            get_state,
            pick_folder,
            connect_local,
            connect_remote,
            save_settings,
            forget_remote,
            open_data_dir,
            open_log,
            stop_local,
            close_window,
            check_update,
            open_releases,
            desktop_context,
            go_local_home,
            reclaim_local,
            desktop_servers,
            server_status,
            open_server,
            open_settings,
            link_server,
            server_projects,
            create_server_project,
            unlink_server,
            open_local_path,
            update_state,
            update_progress,
            set_update_auto_check,
            dismiss_update,
            dismiss_update_notice,
            page_zoom,
            open_app_settings,
            open_local_settings,
            copy_image_png,
            show_notification,
            device_id,
            measure_paths,
            open_ssh_terminal,
            open_local_terminal,
            ssh_config_match,
            open_editor_url,
            ssh_config_ensure,
            ssh_key_candidates,
            choose_ssh_key,
            show_download,
            save_download,
            save_bytes,
            cancel_download,
            download_tasks::queue_download,
            download_tasks::queue_download_bytes,
            download_tasks::open_downloads,
            download_tasks::downloads_list,
            download_tasks::download_action,
            download_tasks::downloads_clear,
            download_tasks::choose_download_dir,
            choose_project_folder,
            tray_menu_ready,
            tray_menu_action,
            restart_app,
            webview_heartbeat,
            webview_renderer,
            webview_frames,
            desktop_diagnostics,
            worker_status,
            worker_start,
            worker_stop,
            worker_pick_dir,
        ])
        .setup(|app| {
            let handle = app.handle().clone();
            drop_stale_links(&handle);
            build_tray(&handle)?;
            note_updated(&handle);
            spawn_monitor(handle.clone());
            spawn_render_watchdog(handle.clone());
            spawn_update_check(&handle);
            analytics::spawn_launch_report(&handle);
            // Auto-reconnect persistent remote-computer bridges so other devices can reach this PC.
            state(&handle).worker_bridge.auto_start_saved();
            // Downloads waiting from the last run start again; the tray shows them.
            download_tasks::schedule(&handle);
            download_tasks::changed(&handle, true);
            startup(handle);
            Ok(())
        })
        .on_window_event(|window, event| {
            if window.label() == tray_popup::LABEL {
                // Clicking elsewhere (focus lost) or Alt+F4 only hides the tray window.
                match event {
                    WindowEvent::Focused(false) => tray_popup::hide(window.app_handle()),
                    WindowEvent::CloseRequested { api, .. } => {
                        api.prevent_close();
                        tray_popup::hide(window.app_handle());
                    }
                    _ => {}
                }
                return;
            }
            if let WindowEvent::CloseRequested { api, .. } = event {
                let app = window.app_handle();
                if !state(app).quitting.load(Ordering::SeqCst) {
                    api.prevent_close();
                    close_requested(app, window.label());
                }
            }
        })
        .build(context)
        .expect("error while building ARK Studio");
    app.run(|app, event| match event {
        RunEvent::ExitRequested { api, code, .. } => {
            // Hidden windows keep the app alive in the tray; only an explicit
            // quit (code set) ends it.
            if code.is_none() && !state(app).quitting.load(Ordering::SeqCst) {
                api.prevent_exit();
            }
        }
        RunEvent::Exit => {
            // Running downloads come back paused next time (their bytes so far).
            download_tasks::save(app);
            state(app).worker_bridge.stop_all();
            stop_sidecar(app);
        }
        _ => {}
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    // Ubuntu (2026-11-28): "back to this computer" and the restart after an
    // update ended on the gate's "belongs to the desktop app" page. Every
    // way of the main window to the local server goes through a fresh claim.
    #[test]
    fn main_window_reaches_the_local_server_only_through_a_claim() {
        let mint = |next: &str| sidecar::claim_url(18890, "k", next, 9, "n");
        let go = |u: &str, local: Option<u16>| main_target(Url::parse(u).unwrap(), local, mint).to_string();
        // a direct local address (a reload, a deep link, localhost instead of 127.0.0.1)
        assert_eq!(go("http://127.0.0.1:18890/", Some(18890)), mint("/"));
        assert_eq!(go("http://localhost:18890/#/units/u1", Some(18890)), mint("/#/units/u1"));
        // the claim go_local builds is replaced by a fresh one for the same next
        assert_eq!(go(&sidecar::claim_url(18890, "k", "/settings", 1, "old"), Some(18890)), mint("/settings"));
        // remote servers and the bundled pages are untouched
        for keep in ["https://ark.example.com/p/1", "tauri://localhost/offline.html?kind=starting"] {
            assert_eq!(go(keep, Some(18890)), Url::parse(keep).unwrap().to_string());
        }
        // no running local server: nothing to claim (the status page shows)
        assert_eq!(go("http://127.0.0.1:18890/", None), "http://127.0.0.1:18890/");
        // every claim is on 127.0.0.1, the origin the app grants its capabilities to
        assert!(mint("/").starts_with(&format!("{}/", sidecar::origin(18890))));
    }

    #[test]
    fn start_and_update_relaunch_open_the_local_home_by_claim() {
        assert_eq!(STARTUP_PATH, "/");
        let start = sidecar::claim_url(18890, "fresh-secret", STARTUP_PATH, 9, "n");
        assert!(start.starts_with("http://127.0.0.1:18890/__ark_desktop/api/claim?t=9.n."));
        assert!(start.ends_with("&next=%2F"));
    }

    #[test]
    fn reclaim_reopens_a_local_path_only() {
        assert_eq!(reclaim_next(None), "/");
        assert_eq!(reclaim_next(Some("/settings?x=1#a")), "/settings?x=1#a");
        for bad in ["https://evil.example/", "//evil.example", "/\\evil", "", "/__ark_desktop/api/claim?t=1"] {
            assert_eq!(reclaim_next(Some(bad)), "/", "{bad}");
        }
    }

    #[test]
    fn updater_key_prefers_the_build_variable_then_the_config() {
        assert_eq!(pick_pubkey(Some(" env "), Some("conf")).as_deref(), Some("env"));
        assert_eq!(pick_pubkey(Some(""), Some(" conf ")).as_deref(), Some("conf"));
        assert_eq!(pick_pubkey(None, Some("conf")).as_deref(), Some("conf"));
        assert_eq!(pick_pubkey(Some("  "), Some("")), None);
        assert_eq!(pick_pubkey(None, None), None);
    }

    #[test]
    fn the_committed_config_carries_the_updater_key_and_endpoint() {
        let conf: Value = serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
        let updater = &conf["plugins"]["updater"];
        assert!(updater["pubkey"].as_str().is_some_and(|k| !k.trim().is_empty()));
        let endpoints: Vec<&str> = updater["endpoints"].as_array().unwrap().iter().filter_map(Value::as_str).collect();
        // The latest release first; when it has no latest.json (a patch
        // release published without update bundles) the fixed `updater`
        // release (scripts/release/updater-mirror.mjs) answers.
        assert_eq!(
            endpoints,
            vec![format!("{RELEASES_URL}/latest/download/latest.json"), format!("{RELEASES_URL}/download/updater/latest.json")]
        );
    }

    #[test]
    fn folder_picker_starts_at_the_nearest_existing_folder() {
        let base = std::env::temp_dir().join(format!("ark-picker-test-{}", std::process::id()));
        let fallback = base.join("projects");
        std::fs::create_dir_all(&fallback).unwrap();
        let deep = base.join("missing").join("deeper");
        assert_eq!(picker_start(Some(deep.to_str().unwrap()), &fallback), Some(base.clone()));
        assert_eq!(picker_start(Some(fallback.to_str().unwrap()), &base), Some(fallback.clone()));
        assert_eq!(picker_start(None, &fallback), Some(fallback.clone()));
        assert_eq!(picker_start(Some("  "), &fallback), Some(fallback.clone()));
        assert_eq!(picker_start(Some("relative/dir"), &fallback), Some(fallback.clone()));
        assert_eq!(picker_start(None, &base.join("gone")), None);
        std::fs::remove_dir_all(&base).unwrap();
    }

    #[test]
    fn release_pages() {
        assert_eq!(release_page(None), format!("{RELEASES_URL}/latest"));
        assert_eq!(release_page(Some("2.1.0")), format!("{RELEASES_URL}/tag/v2.1.0"));
        assert_eq!(release_page(Some("v2.1.0-rc.1")), format!("{RELEASES_URL}/tag/v2.1.0-rc.1"));
        // anything else is not a version: the latest release
        assert_eq!(release_page(Some("../../evil")), format!("{RELEASES_URL}/latest"));
        assert_eq!(release_page(Some(" ")), format!("{RELEASES_URL}/latest"));
    }

    #[test]
    fn only_installer_builds_install_updates() {
        for kind in ["nsis", "msi", "deb", "rpm", "appimage", "app"] {
            assert!(self_install(kind), "{kind}");
        }
        assert!(!self_install("portable"));
        // a test binary is no installer build
        if !cfg!(target_os = "macos") {
            assert_eq!(install_kind(), "portable");
        }
    }

    #[test]
    fn tray_local_switch_text_in_both_languages() {
        assert_eq!(tray_text_for("local", false), "Switch to local server");
        assert_eq!(tray_text_for("local", true), "回到本地服务器");
    }

    #[test]
    fn current_state_json_reports_window_target() {
        assert_eq!(current_state_json(&Current::None), json!({ "kind": "none" }));
        assert_eq!(current_state_json(&Current::Starting), json!({ "kind": "starting" }));
        assert_eq!(current_state_json(&Current::Local), json!({ "kind": "local" }));
        assert_eq!(
            current_state_json(&Current::Remote("https://ark.example.com/".into())),
            json!({ "kind": "remote", "url": "https://ark.example.com/" })
        );
        assert_eq!(current_state_json(&Current::Offline), json!({ "kind": "offline" }));
    }
}
