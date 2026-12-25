// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Window creation, navigation, local sidecar lifecycle, remote probing, and close/quit.

use std::path::PathBuf;
use std::sync::atomic::Ordering;
use std::time::Duration;

use serde_json::{json, Value};
use tauri::ipc::CapabilityBuilder;
use tauri::webview::NewWindowResponse;
use tauri::{AppHandle, Manager, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder};
use tauri_plugin_opener::OpenerExt;

use crate::*;

// ---------------------------------------------------------------- windows

/// Chrome configuration handed to src/shell.js for one window.
pub(crate) fn shell_script(app: &AppHandle, label: &str) -> String {
    let (chrome, controls, inset): (&str, Vec<&str>, u32) = if cfg!(target_os = "macos") {
        ("overlay", vec![], 80)
    } else if label == SETTINGS || label == download_tasks::LABEL {
        ("custom", vec!["minimize", "close"], 0)
    } else {
        ("custom", vec!["minimize", "maximize", "close"], 0)
    };
    let cfg = json!({
        "version": app.package_info().version.to_string(),
        "platform": platform(),
        "chrome": chrome,
        "label": label,
        "controls": controls,
        "insetLeft": inset,
        // Linux, Auto: the page reports its frames to the watchdog (webkit.rs).
        "heartbeat": label == MAIN && webkit::watching(),
        // Linux, Auto on the GPU: report the WebGL renderer once (webkit.rs).
        "glProbe": label == MAIN && cfg!(target_os = "linux"),
        // Linux: frame times for Settings › Copy diagnostics (webkit.rs).
        "frameStats": label == MAIN && cfg!(target_os = "linux"),
    });
    include_str!("shell.js").replace("__ARK_SHELL_CONFIG__", &cfg.to_string())
}

pub(crate) fn base_builder<'a>(app: &'a AppHandle, label: &'a str, url: WebviewUrl) -> WebviewWindowBuilder<'a, tauri::Wry, AppHandle> {
    let handle = app.clone();
    let builder = WebviewWindowBuilder::new(app, label, url)
        .title("ARK Studio")
        .initialization_script(shell_script(app, label))
        // Page downloads go to the Downloads folder and are shown by shell.js
        // (downloads.rs); without this the click had no visible result.
        .on_download(move |webview, event| on_download(&handle, &webview, event))
        // Tauri's native file-drop handler swallows HTML5 drag and drop on
        // Windows (workbench views, Mind/graph drags, file drops on the page
        // all went dead); the app reads no native drops, so turn it off.
        .disable_drag_drop_handler()
        .visible(false);
    #[cfg(target_os = "macos")]
    let builder = builder
        .decorations(true)
        .title_bar_style(tauri::TitleBarStyle::Overlay)
        .hidden_title(true);
    #[cfg(not(target_os = "macos"))]
    let builder = builder.decorations(false);
    // Settings › Proxy (WebView2: the arguments this run started with).
    #[cfg(windows)]
    let builder = match proxy::webview2_startup_args() {
        Some(args) => builder.additional_browser_args(&args),
        None => builder,
    };
    builder
}

/// Platform webview settings applied after creation (before first navigation):
/// WebKitGTK proxy & GPU rendering on Linux, and WebView2 pinch-zoom gesture
/// delivery on Windows.
pub(crate) fn apply_webview_settings(app: &AppHandle, w: &WebviewWindow) {
    let s = settings_snapshot(app);
    proxy::apply_webview(w, &s.proxy);
    webkit::apply(w, webkit::current(&s.webkit_accel, s.webkit_learned()).accel);
    #[cfg(windows)]
    enable_webview2_pinch_zoom(w);
}

/// wry sets both `IsZoomControlEnabled(false)` and `IsPinchZoomEnabled(false)`
/// when `zoom_hotkeys_enabled` is false (default). Re-enable pinch-zoom alone
/// on WebView2 so Windows precision-touchpad two-finger pinch gestures reach
/// the page (`wheel` with `ctrlKey: true`) for image/graph/roadmap viewers,
/// while keeping `IsZoomControlEnabled(false)` so `shell.js` stays the sole
/// owner of page zoom (`Ctrl+=/-/0` and unhandled `Ctrl+wheel`). Takes effect
/// on the next navigation (windows start at `about:blank`).
#[cfg(windows)]
fn enable_webview2_pinch_zoom(w: &WebviewWindow) {
    use webview2_com::Microsoft::Web::WebView2::Win32::ICoreWebView2Settings5;
    use windows_core::Interface;
    let _ = w.with_webview(|pw| unsafe {
        if let Ok(webview) = pw.controller().CoreWebView2() {
            if let Ok(settings) = webview.Settings() {
                if let Ok(settings5) = settings.cast::<ICoreWebView2Settings5>() {
                    let _ = settings5.SetIsPinchZoomEnabled(true);
                }
            }
        }
    });
}

pub(crate) fn settings_window(app: &AppHandle) -> tauri::Result<WebviewWindow> {
    if let Some(w) = app.get_webview_window(SETTINGS) {
        return Ok(w);
    }
    // Created blank and then navigated (show_settings): the shell script is
    // registered before the first real page loads.
    let builder = base_builder(app, SETTINGS, WebviewUrl::External("about:blank".parse().expect("url")))
        .resizable(true)
        .maximizable(false)
        .center();
    // Windows/Linux: a transparent window around an ARK card with its own
    // rounded corners and soft 30 px shadow in a 28 px margin.
    #[cfg(not(target_os = "macos"))]
    let builder = builder.inner_size(880.0, 760.0).min_inner_size(560.0, 480.0).transparent(true).shadow(false);
    #[cfg(target_os = "macos")]
    let builder = builder.inner_size(820.0, 740.0).min_inner_size(520.0, 440.0);
    let w = builder.build()?;
    apply_webview_settings(app, &w);
    Ok(w)
}

pub(crate) fn main_window(app: &AppHandle) -> tauri::Result<WebviewWindow> {
    if let Some(w) = app.get_webview_window(MAIN) {
        return Ok(w);
    }
    let handle = app.clone();
    let builder = base_builder(app, MAIN, WebviewUrl::External("about:blank".parse().expect("url")))
        .inner_size(1360.0, 880.0)
        .min_inner_size(900.0, 600.0)
        .center()
        .on_new_window(move |url, _features| {
            // A page of the remote server the window shows (attachments,
            // media, API links opened in a new window): only the window has
            // a session there, so it opens here instead of the browser.
            let remote = match &*state(&handle).current.lock().unwrap() {
                Current::Remote(u) => Url::parse(u).ok(),
                _ => None,
            };
            if let Some(in_app) = remote.as_ref().and_then(|server| external::same_server(&url, server)) {
                let h = handle.clone();
                std::thread::spawn(move || open_main(&h, in_app));
                return NewWindowResponse::Deny;
            }
            // Other links that ask for a new window (target=_blank,
            // window.open, and plain links to other sites via shell.js) open
            // in the system browser; the local server needs a fresh claim there.
            let target = {
                let st = state(&handle);
                let guard = st.sidecar.lock().unwrap();
                match guard.as_ref() {
                    Some(s) if sidecar::is_local(&url, s.port) => Url::parse(&s.claim_url(&sidecar::local_next(&url))).ok(),
                    _ => Some(url.clone()),
                }
            };
            if let Some(t) = target.as_ref().and_then(external::system_target) {
                external::open(&handle, t);
            }
            NewWindowResponse::Deny
        });
    // Windows: DWM shadow (and rounded corners on Windows 11); native edge
    // resizing and Aero Snap stay available on the undecorated window.
    #[cfg(windows)]
    let builder = builder.shadow(true);
    let w = builder.build()?;
    apply_webview_settings(app, &w);
    #[cfg(windows)]
    hide_frame_border(&w);
    Ok(w)
}


/// Windows 11 draws a 1 px frame border around shadowed undecorated windows;
/// drop it and keep the shadow and rounded corners. (Windows 10 has no such
/// attribute: there the border only shows when the user enabled "Show accent
/// color on title bars and window borders".)
#[cfg(windows)]
pub(crate) fn hide_frame_border(w: &WebviewWindow) {
    use windows_sys::Win32::Graphics::Dwm::{DwmSetWindowAttribute, DWMWA_BORDER_COLOR};
    const DWMWA_COLOR_NONE: u32 = 0xFFFF_FFFE;
    if let Ok(hwnd) = w.hwnd() {
        let color = DWMWA_COLOR_NONE;
        unsafe {
            DwmSetWindowAttribute(
                hwnd.0 as _,
                DWMWA_BORDER_COLOR as u32,
                &color as *const u32 as *const core::ffi::c_void,
                std::mem::size_of::<u32>() as u32,
            );
        }
    }
}

/// Where the main window goes for `url`: a page of the running local server
/// (`local`: its port) only through a fresh claim on 127.0.0.1, so the window
/// always arrives with its cookie (sidecar::via_claim); anything else as is.
pub(crate) fn main_target(url: Url, local: Option<u16>, claim: impl FnOnce(&str) -> String) -> Url {
    match local {
        Some(port) => sidecar::via_claim(&url, port, claim),
        None => url,
    }
}

/// Shows `url` in the main window and hides Settings. Every navigation of the
/// main window to the local server passes here and goes through a claim.
pub(crate) fn open_main(app: &AppHandle, url: Url) {
    let url = {
        let st = state(app);
        let mut guard = st.sidecar.lock().unwrap();
        let alive = guard.as_mut().is_some_and(|s| s.alive());
        match guard.as_ref().filter(|_| alive) {
            Some(s) => main_target(url, Some(s.port), |next| s.claim_url(next)),
            None => url,
        }
    };
    match main_window(app) {
        Ok(w) => {
            let _ = w.navigate(url);
            focus(&w);
        }
        Err(e) => eprintln!("ark-studio: main window: {e}"),
    }
    if let Some(c) = app.get_webview_window(SETTINGS) {
        let _ = c.hide();
    }
}

/// Opens Settings (`view`: "connect" focuses "Connect to a server…",
/// "about" the version and updates). May create the window: never call it
/// on the main thread from a command or a menu/tray handler (`off_main`).
pub(crate) fn show_settings(app: &AppHandle, notice: Option<&str>, view: Option<&str>) {
    let mut q = url::form_urlencoded::Serializer::new(String::new());
    if let Some(n) = notice {
        q.append_pair("notice", n);
    }
    if let Some(v) = view.filter(|v| matches!(*v, "connect" | "local" | "servers" | "about" | "window" | "data" | "proxy" | "downloads")) {
        q.append_pair("view", v);
    }
    let q = q.finish();
    let page = if q.is_empty() { "index.html".to_string() } else { format!("index.html?{q}") };
    match settings_window(app) {
        Ok(w) => {
            let _ = w.navigate(app_page(&page));
            focus(&w);
        }
        Err(e) => eprintln!("ark-studio: settings window: {e}"),
    }
}

/// Brings the app forward: the main window, or the local Home when nothing
/// is shown yet.
pub(crate) fn show_app(app: &AppHandle) {
    let current = state(app).current.lock().unwrap().clone();
    match (current, app.get_webview_window(MAIN)) {
        (Current::None, _) | (_, None) => go_local(app),
        (_, Some(w)) => focus(&w),
    }
}

/// A bundled status page in the main window: `kind` is "starting", "local"
/// (the local server failed or stopped) or "remote" (a server did not answer).
pub(crate) fn show_status(app: &AppHandle, kind: &str, target: &str, message: &str) {
    let q: String = url::form_urlencoded::Serializer::new(String::new())
        .append_pair("kind", kind)
        .append_pair("url", target)
        .append_pair("message", message)
        .finish();
    *state(app).current.lock().unwrap() = if kind == "starting" { Current::Starting } else { Current::Offline };
    open_main(app, app_page(&format!("offline.html?{q}")));
}

/// Lets pages of `origin` use the window controls, the local-open bridge
/// and "back to this computer"; the local sidecar origin also gets the hub.
pub(crate) fn grant_server_origin(app: &AppHandle, origin: &str, local: bool) {
    let st = state(app);
    let mut granted = st.granted.lock().unwrap();
    let mut granted_local = st.granted_local.lock().unwrap();
    if granted.contains(origin) && (!local || granted_local.contains(origin)) {
        return;
    }
    let id = format!("ark-server-{}", granted.len() + granted_local.len() + 1);
    let mut cap = CapabilityBuilder::new(id).remote(format!("{origin}/*")).window(MAIN);
    for p in WINDOW_PERMISSIONS.iter().chain(SERVER_PERMISSIONS) {
        cap = cap.permission(*p);
    }
    if local {
        for p in LOCAL_PERMISSIONS {
            cap = cap.permission(*p);
        }
    }
    match app.add_capability(cap) {
        Ok(()) => {
            granted.insert(origin.to_string());
            if local {
                granted_local.insert(origin.to_string());
            }
        }
        Err(e) => eprintln!("ark-studio: capability for {origin}: {e}"),
    }
}


pub(crate) fn stop_sidecar(app: &AppHandle) {
    let taken = state(app).sidecar.lock().unwrap().take();
    if let Some(mut s) = taken {
        s.stop();
    }
    refresh_tray(app);
}

/// Starts (or reuses) the local server for `root` and opens its Home.
pub(crate) fn start_local(app: &AppHandle, root: PathBuf, port: u16) -> Result<Value, String> {
    {
        let st = state(app);
        let mut guard = st.sidecar.lock().unwrap();
        let reuse = guard.as_mut().is_some_and(|s| s.alive() && s.root == root && s.requested_port == port);
        if !reuse {
            if let Some(mut old) = guard.take() {
                old.stop();
            }
            let (fallback, proxy_cfg) = {
                let s = st.settings.lock().unwrap();
                (s.fallback_port, s.proxy.clone())
            };
            let mut fresh = sidecar::start(&root, port, fallback, &proxy::sidecar_env(&proxy_cfg))?;
            fresh.wait_ready(READY_TIMEOUT)?;
            // Remember a fallback port for the next start (see sidecar::pick_port).
            if fresh.port != port && fresh.port != fallback {
                let mut s = st.settings.lock().unwrap();
                s.fallback_port = fresh.port;
                if let Err(e) = s.save() {
                    eprintln!("ark-studio: settings: {e}");
                }
            }
            *guard = Some(fresh);
        }
    }
    let (origin, claim, actual, requested) = {
        let st = state(app);
        let guard = st.sidecar.lock().unwrap();
        let s = guard.as_ref().ok_or("ark-server is not running")?;
        (s.origin(), s.claim_url("/"), s.port, s.requested_port)
    };
    grant_server_origin(app, &origin, true);
    *state(app).current.lock().unwrap() = Current::Local;
    refresh_tray(app);
    open_main(app, Url::parse(&claim).map_err(|e| e.to_string())?);
    Ok(json!({ "port": actual, "requestedPort": requested, "fallback": requested != 0 && actual != requested }))
}

/// The local Home: at once when the server runs, else after starting it
/// (with the "Starting ARK…" page meanwhile).
pub(crate) fn go_local(app: &AppHandle) {
    go_local_at(app, STARTUP_PATH);
}

/// The local ARK at `next` (a path of the local server, e.g. its Settings).
pub(crate) fn go_local_at(app: &AppHandle, next: &str) {
    let claim = state(app).sidecar.lock().unwrap().as_mut().and_then(|s| s.alive().then(|| s.claim_url(next)));
    if let Some(claim) = claim.and_then(|c| Url::parse(&c).ok()) {
        *state(app).current.lock().unwrap() = Current::Local;
        open_main(app, claim);
        return;
    }
    show_status(app, "starting", "", "");
    let handle = app.clone();
    std::thread::spawn(move || {
        let s = settings_snapshot(&handle);
        if let Err(e) = start_local(&handle, s.root(), s.port()) {
            show_status(&handle, "local", "", &e);
        }
    });
}

pub(crate) fn open_remote(app: &AppHandle, url: &Url) {
    let origin = url.origin().ascii_serialization();
    grant_server_origin(app, &origin, false);
    *state(app).current.lock().unwrap() = Current::Remote(url.to_string());
    open_main(app, url.clone());
}

/// GET <server>/api/health: reachable (any HTTP answer) and ARK (2xx); when
/// unreachable, the reason (see `probe::check`).
pub(crate) async fn probe(app: &AppHandle, server: &str) -> Value {
    let Ok(base) = settings::normalize_remote(server) else {
        return json!({ "url": server, "reachable": false, "ark": false, "reason": "invalid", "error": "invalid address" });
    };
    let cfg = settings_snapshot(app).proxy;
    probe::check(&base, &user_agent(app), &cfg).await
}

pub(crate) fn reachable(check: &Value) -> bool {
    check["reachable"].as_bool().unwrap_or(false)
}

/// Saves `url` as the most recent server (and rebuilds the tray menu).
pub(crate) fn remember_server(app: &AppHandle, url: &str) -> Result<(), String> {
    {
        let st = state(app);
        let mut s = st.settings.lock().unwrap();
        s.remember_remote(url);
        s.save()?;
    }
    refresh_tray_menu(app);
    Ok(())
}

/// Opens `target` on a saved server; unless `force`, only when it answers.
pub(crate) async fn open_saved(app: &AppHandle, raw: &str, target: Target, force: bool) -> Result<Value, String> {
    let history = settings_snapshot(app).remote_history;
    let entry = servers::find_saved(&history, raw).ok_or("This server is not in the saved list.")?;
    if !force {
        let check = probe(app, &entry.url).await;
        if !reachable(&check) {
            let mut v = probe::unreachable(&check, &entry.url);
            v["label"] = json!(entry.label);
            return Ok(v);
        }
    }
    let url = servers::target_url(&entry.url, &target)?;
    remember_server(app, &entry.url)?;
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || open_remote(&handle, &url)).await.map_err(|e| e.to_string())?;
    Ok(json!({ "opened": true, "url": entry.url }))
}

pub(crate) fn git_found() -> bool {
    paths::find_in_path("git").is_some()
}

pub(crate) fn quit(app: &AppHandle) {
    state(app).quitting.store(true, Ordering::SeqCst);
    stop_sidecar(app);
    app.exit(0);
}

/// Close button / Alt+F4 policy. Settings just goes away; the main window
/// hides to the tray while "Keep running in the tray" is on (the default),
/// else ARK Studio quits.
pub(crate) fn close_requested(app: &AppHandle, label: &str) {
    if label == download_tasks::LABEL {
        // The Downloads window only goes away; downloads keep running.
        if let Some(w) = app.get_webview_window(label) {
            let _ = w.hide();
        }
        return;
    }
    if label == SETTINGS {
        if let Some(c) = app.get_webview_window(SETTINGS) {
            let _ = c.hide();
        }
        let main_visible = app.get_webview_window(MAIN).is_some_and(|w| w.is_visible().unwrap_or(false));
        if main_visible || state(app).settings.lock().unwrap().close_to_tray {
            return;
        }
    } else if state(app).settings.lock().unwrap().close_to_tray {
        if let Some(w) = app.get_webview_window(label) {
            let _ = w.hide();
        }
        return;
    }
    let handle = app.clone();
    std::thread::spawn(move || quit(&handle));
}



#[tauri::command]
pub(crate) async fn forget_remote(app: AppHandle, url: String) -> Result<(), String> {
    let key = settings::normalize_remote(&url).map(|u| u.to_string()).unwrap_or(url);
    {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        s.remote_history.retain(|u| *u != key);
        s.save()?;
    }
    refresh_tray_menu(&app);
    // A forgotten server keeps no link: end its device session there too.
    unlink(&app, &key).await;
    Ok(())
}

#[tauri::command]
pub(crate) fn open_data_dir(app: AppHandle) -> Result<(), String> {
    let dir = paths::data_dir();
    paths::ensure_private_dir(&dir).map_err(|e| e.to_string())?;
    app.opener().open_path(dir.to_string_lossy(), None::<&str>).map_err(|e| e.to_string())
}

#[tauri::command]
pub(crate) fn open_log(app: AppHandle) -> Result<(), String> {
    let log = paths::server_log();
    if !log.exists() {
        return Err("No server log yet.".into());
    }
    app.opener().reveal_item_in_dir(log).map_err(|e| e.to_string())
}

#[tauri::command]
pub(crate) async fn stop_local(app: AppHandle) {
    let handle = app.clone();
    let _ = tauri::async_runtime::spawn_blocking(move || stop_sidecar(&handle)).await;
}

/// The window close button. Synchronous on purpose (it only hides windows
/// or quits on another thread; it never creates one).
#[tauri::command]
pub(crate) fn close_window(app: AppHandle, window: tauri::Window) {
    close_requested(&app, window.label());
}


/// Page zoom of the calling window (shell.js): Ctrl+= / Ctrl+- / Ctrl+0 and
/// Ctrl+wheel outside the page's own zoomable areas. `op`: "in", "out",
/// "reset", or "apply" (each page load: the window's remembered level).
/// Remembered per window in desktop.json; returns the level.
#[tauri::command]
pub(crate) fn page_zoom(app: AppHandle, webview: tauri::Webview, op: String) -> Result<f64, String> {
    let label = webview.label().to_string();
    let (level, changed) = {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        let current = s.page_zoom.get(&label).copied().unwrap_or(1.0);
        let next = settings::zoom_step(current, &op);
        let changed = (next - current).abs() > 1e-6;
        if op != "apply" && changed {
            if (next - 1.0).abs() < 1e-6 {
                s.page_zoom.remove(&label);
            } else {
                s.page_zoom.insert(label, next);
            }
            s.save()?;
        }
        (next, changed)
    };
    // A page load at 100 % leaves the webview alone.
    if op != "apply" || changed || (level - 1.0).abs() > 1e-6 {
        webview.set_zoom(level).map_err(|e| e.to_string())?;
    }
    Ok(level)
}


/// Settings > App on any ARK page: the app's own settings window at a
/// section ("about", "servers", "local", "window", "data").
#[tauri::command]
pub(crate) async fn open_app_settings(app: AppHandle, webview: tauri::Webview, view: Option<String>) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || show_settings(&handle, None, view.as_deref()))
        .await
        .map_err(|e| e.to_string())
}

/// The app's settings window: "Settings of this server" opens the local
/// ARK's own Settings (project, personal and admin settings).
#[tauri::command]
pub(crate) async fn open_local_settings(app: AppHandle, webview: tauri::Webview) -> Result<(), String> {
    if !matches!(caller(&app, &webview), Caller::Bundled) {
        return Err("Only the app's own pages may use this.".into());
    }
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || go_local_at(&handle, "/?settings=overview#/settings"))
        .await
        .map_err(|e| e.to_string())
}

// ---------------------------------------------------------------- server pages
// Every ARK page (local and remote): grant_server_origin, SERVER_PERMISSIONS.

/// What the calling page is: "local" (the local ARK), "remote" (a saved
/// server; `server` is its address), "bundled". A remote page learns nothing
/// about the local side.
#[tauri::command]
pub(crate) fn desktop_context(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    let version = app.package_info().version.to_string();
    match caller(&app, &webview) {
        Caller::Bundled => Ok(json!({ "role": "bundled", "version": version })),
        Caller::Local => Ok(json!({ "role": "local", "version": version, "hub": 1 })),
        Caller::Remote(url) => {
            let saved = servers::saved_for_page(&settings_snapshot(&app).remote_history, &url);
            let linked = saved.as_ref().is_some_and(|e| state(&app).links.lock().unwrap().get(&e.url).is_some());
            Ok(json!({ "role": "remote", "version": version, "server": saved.map(|e| e.url), "linked": linked, "link": 1 }))
        }
        Caller::Other => Err("Not an ARK page of ARK Studio.".into()),
    }
}

/// "Back to this computer": the local ARK Home in the main window (async:
/// it may have to create the main window).
#[tauri::command]
pub(crate) async fn go_local_home(app: AppHandle, webview: tauri::Webview) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || go_local(&handle)).await.map_err(|e| e.to_string())
}

/// The gate's "not the app" page in the main window (shell.js retries once
/// by itself, then offers a button): the local ARK at `next` again, through
/// a fresh claim. Only the page of the running local server may ask.
#[tauri::command]
pub(crate) async fn reclaim_local(app: AppHandle, webview: tauri::Webview, next: Option<String>) -> Result<(), String> {
    if !matches!(caller(&app, &webview), Caller::Local) || webview.label() != MAIN {
        return Err("Only the local ARK page of ARK Studio may use this.".into());
    }
    let next = reclaim_next(next.as_deref());
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || go_local_at(&handle, &next)).await.map_err(|e| e.to_string())
}

/// The path `reclaim_local` reopens: a path of the local server, never a
/// claim address (that is "/"), "/" for anything else.
pub(crate) fn reclaim_next(next: Option<&str>) -> String {
    let next = next.unwrap_or("/");
    let ok = next.starts_with('/') && !next.starts_with("//") && !next.starts_with("/\\") && !next.starts_with("/__ark_desktop/");
    if ok {
        next.to_string()
    } else {
        "/".into()
    }
}


pub(crate) fn open_in_browser(app: &AppHandle) {
    let current = state(app).current.lock().unwrap().clone();
    let target = match current {
        Current::Local => state(app).sidecar.lock().unwrap().as_ref().map(|s| s.claim_url("/")),
        Current::Remote(u) => Some(u),
        _ => None,
    };
    if let Some(t) = target {
        let _ = app.opener().open_url(t, None::<&str>);
    }
}


/// Watches the sidecar; if it dies while shown, says so instead of leaving
/// the window on a dead page.
pub(crate) fn spawn_monitor(app: AppHandle) {
    std::thread::spawn(move || loop {
        std::thread::sleep(Duration::from_secs(2));
        if state(&app).quitting.load(Ordering::SeqCst) {
            return;
        }
        let died = {
            let st = state(&app);
            let mut guard = st.sidecar.lock().unwrap();
            if guard.as_mut().is_some_and(|s| !s.alive()) {
                guard.take();
                true
            } else {
                false
            }
        };
        if died {
            refresh_tray(&app);
            if *state(&app).current.lock().unwrap() == Current::Local {
                let msg = format!("The local ARK server stopped unexpectedly.\n\n{}", sidecar::log_tail(20));
                show_status(&app, "local", "", &msg);
            }
        }
        note_remote_access(&app);
    });
}

/// The tray's "Remote access is on" (remote_access.rs): only while the
/// sidecar runs, so a file left by a crashed server never shows.
pub(crate) fn note_remote_access(app: &AppHandle) {
    let running = state(app).sidecar.lock().unwrap().as_mut().is_some_and(|s| s.alive());
    let now = if running { remote_access::read(&remote_access::state_file()) } else { None };
    {
        let st = state(app);
        let mut remote = st.remote.lock().unwrap();
        if *remote == now {
            return;
        }
        *remote = now;
    }
    update_tray_tooltip(app);
    refresh_tray_menu(app);
}

