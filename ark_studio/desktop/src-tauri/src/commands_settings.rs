// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! App state, settings, folder picker, and WebView health/render watchdog commands.

use std::path::{Path, PathBuf};
use std::sync::atomic::Ordering;
use std::time::Duration;

use serde_json::{json, Value};
use tauri::{AppHandle, Manager};
use tauri_plugin_dialog::DialogExt;

use crate::*;

/// What the main window is showing (`get_state`, used by the Windows tray window).
pub(crate) fn current_state_json(current: &Current) -> Value {
    match current {
        Current::None => json!({ "kind": "none" }),
        Current::Starting => json!({ "kind": "starting" }),
        Current::Local => json!({ "kind": "local" }),
        Current::Remote(url) => json!({ "kind": "remote", "url": url }),
        Current::Offline => json!({ "kind": "offline" }),
    }
}

#[tauri::command]
pub(crate) fn get_state(app: AppHandle) -> Value {
    let st = state(&app);
    let s = st.settings.lock().unwrap().clone();
    let local = st
        .sidecar
        .lock()
        .unwrap()
        .as_mut()
        .and_then(|s| s.alive().then(|| json!({ "port": s.port, "root": s.root, "origin": s.origin() })));
    let remote = st.remote.lock().unwrap().as_ref().map(|r| json!({ "on": r.on, "url": r.url }));
    let current = current_state_json(&st.current.lock().unwrap());
    json!({
        "version": app.package_info().version.to_string(),
        "platform": platform(),
        "webkit": webkit::status(&s.webkit_accel, s.webkit_learned(), &state(&app).gl_renderer.lock().unwrap()),
        "settings": s,
        "servers": servers_json(&app, &s.remote_history),
        "defaultRoot": paths::default_root(),
        "defaultPort": settings::DEFAULT_PORT,
        "dataDir": paths::data_dir(),
        "layout": paths::layout(),
        "logFile": paths::server_log(),
        "gitFound": git_found(),
        "serverFound": sidecar::server_exe().is_ok(),
        "local": local,
        "current": current,
        "update": update_info(&app),
        // The tray window's download rows (download_tasks.rs).
        "downloads": download_tasks::tray_json(&app),
        // Remote access of the local server while it is on (remote_access.rs).
        "remote": remote,
        "downloadDir": download_dir(&app),
        // Settings › Proxy: the setting this run started with (a different
        // saved one takes full effect after a restart).
        "proxy": {
            "applied": proxy::startup(),
            "webviewLive": proxy::webview_live(),
        },
    })
}


#[tauri::command]
pub(crate) async fn pick_folder(app: AppHandle, current: Option<String>) -> Option<String> {
    let mut dialog = app.dialog().file().set_title("Choose a folder");
    if let Some(c) = current.filter(|c| Path::new(c).is_dir()) {
        dialog = dialog.set_directory(c);
    }
    dialog.blocking_pick_folder().and_then(|p| p.into_path().ok()).map(|p| p.to_string_lossy().to_string())
}

/// Where the folder picker opens: `current` or its nearest existing parent,
/// else `fallback` when it exists.
pub(crate) fn picker_start(current: Option<&str>, fallback: &Path) -> Option<PathBuf> {
    let mut dir = current.map(str::trim).filter(|c| !c.is_empty()).map(PathBuf::from);
    while let Some(d) = dir {
        if d.is_absolute() && d.is_dir() {
            return Some(d);
        }
        dir = d.parent().map(Path::to_path_buf);
    }
    fallback.is_dir().then(|| fallback.to_path_buf())
}

/// Settings > Project storage location (local ARK page): the native folder
/// picker. The page checks and saves the folder through its own server,
/// which applies it at once (no restart).
#[tauri::command]
pub(crate) async fn choose_project_folder(app: AppHandle, webview: tauri::Webview, current: Option<String>) -> Result<Option<String>, String> {
    require_hub(&app, &webview)?;
    let mut dialog = app.dialog().file().set_title(if system_zh() { "选择项目存储位置" } else { "Choose the project storage location" });
    if let Some(start) = picker_start(current.as_deref(), &paths::default_root()) {
        dialog = dialog.set_directory(start);
    }
    Ok(dialog.blocking_pick_folder().and_then(|p| p.into_path().ok()).map(|p| p.to_string_lossy().to_string()))
}

/// Saves the local project folder and port, (re)starts the local server
/// when they changed and opens the local Home.
#[tauri::command]
pub(crate) async fn connect_local(app: AppHandle, root: String, port: u16) -> Result<Value, String> {
    let root_path = if root.trim().is_empty() { paths::default_root() } else { PathBuf::from(root.trim()) };
    if !root_path.is_absolute() {
        return Err("Choose an absolute folder path.".into());
    }
    {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        s.local_root = if root_path == paths::default_root() { String::new() } else { root_path.to_string_lossy().into() };
        s.local_port = port;
        s.save()?;
    }
    let port = if port == 0 { settings::DEFAULT_PORT } else { port };
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || start_local(&handle, root_path, port))
        .await
        .map_err(|e| e.to_string())?
}

/// "Connect to a server…": saves the address and opens it. Unless `force`,
/// an address that does not answer is reported instead of opened.
#[tauri::command]
pub(crate) async fn connect_remote(app: AppHandle, url: String, force: bool) -> Result<Value, String> {
    let url = settings::normalize_remote(&url)?;
    if !force {
        let check = probe(&app, url.as_str()).await;
        if !reachable(&check) {
            return Ok(probe::unreachable(&check, url.as_str()));
        }
    }
    remember_server(&app, url.as_str())?;
    let handle = app.clone();
    let target = url.clone();
    tauri::async_runtime::spawn_blocking(move || open_remote(&handle, &target)).await.map_err(|e| e.to_string())?;
    Ok(json!({ "opened": true, "url": url.as_str() }))
}

#[tauri::command]
pub(crate) fn save_settings(app: AppHandle, patch: Value) -> Result<Value, String> {
    let st = state(&app);
    let mut s = st.settings.lock().unwrap();
    if let Some(v) = patch.get("closeToTray").and_then(Value::as_bool) {
        s.close_to_tray = v;
    }
    if let Some(list) = patch.get("localOpenRoots").and_then(Value::as_array) {
        s.local_open_roots = list
            .iter()
            .filter_map(Value::as_str)
            .map(str::trim)
            .filter(|p| Path::new(p).is_absolute())
            .map(String::from)
            .collect();
    }
    if let Some(v) = patch.get("autoUpdateCheck").and_then(Value::as_bool) {
        s.auto_update_check = v;
    }
    if let Some(v) = patch.get("analyticsEnabled").and_then(Value::as_bool) {
        s.analytics_enabled = v;
    }
    // Settings › Downloads: the folder ("" is the system's Downloads) and
    // "Ask where to save each file".
    if let Some(v) = patch.get("downloadDir").and_then(Value::as_str) {
        let v = v.trim();
        if !v.is_empty() && !Path::new(v).is_absolute() {
            return Err("Choose a full folder path.".into());
        }
        s.download_dir = v.to_string();
    }
    if let Some(v) = patch.get("downloadAsk").and_then(Value::as_bool) {
        s.download_ask = v;
    }
    // A mode the person picks also clears the watchdog's fallback.
    let webkit_changed = match patch.get("webkitAccel").and_then(Value::as_str).and_then(webkit::Mode::parse) {
        Some(m) => {
            let changed = webkit::Mode::from_setting(&s.webkit_accel) != m || s.webkit_fallback || s.webkit_soft_gl;
            s.webkit_accel = m.as_str().to_string();
            s.webkit_fallback = false;
            s.webkit_soft_gl = false;
            changed
        }
        None => false,
    };
    let proxy_changed = match patch.get("proxy") {
        Some(p) => {
            let cfg = proxy::ProxyConfig::from_value(p)?;
            let changed = cfg != s.proxy;
            s.proxy = cfg;
            changed
        }
        None => false,
    };
    s.save()?;
    let out = serde_json::to_value(&*s).unwrap_or(Value::Null);
    drop(s);
    if proxy_changed || webkit_changed {
        // WebKitGTK follows at once; WebView2 and the local server at the next start.
        for w in app.webview_windows().values() {
            apply_webview_settings(&app, w);
        }
    }
    Ok(out)
}

/// Settings › Proxy: "Restart ARK Studio" (the bundled Settings page only).
#[tauri::command]
pub(crate) async fn restart_app(app: AppHandle, webview: tauri::Webview) -> Result<(), String> {
    if !matches!(caller(&app, &webview), Caller::Bundled) {
        return Err("Only the ARK Studio settings window may restart the app.".into());
    }
    state(&app).quitting.store(true, Ordering::SeqCst);
    let handle = app.clone();
    let _ = tauri::async_runtime::spawn_blocking(move || stop_sidecar(&handle)).await;
    app.restart();
}

/// Linux: a frame of the main window's page (shell.js heartbeat; `pause`:
/// the page is about to block in alert/confirm/prompt).
#[tauri::command]
pub(crate) fn webview_heartbeat(app: AppHandle, webview: tauri::Webview, pause: Option<bool>) {
    if webview.label() == MAIN {
        state(&app).stall.lock().unwrap().beat(pause.unwrap_or(false));
    }
}

/// Linux: the main window's WebGL renderer (shell.js, once per page origin).
/// A software one (llvmpipe) makes Auto render on the CPU: at once for the
/// open windows and from the next start on (webkit.rs).
#[tauri::command]
pub(crate) fn webview_renderer(app: AppHandle, webview: tauri::Webview, renderer: String, gl_ms: Option<f64>) {
    if webview.label() != MAIN || !cfg!(target_os = "linux") {
        return;
    }
    let renderer: String = renderer.chars().take(200).collect();
    let soft = webkit::soft_gl(&renderer, gl_ms);
    let shown = match gl_ms {
        Some(ms) => format!("{renderer} ({ms:.1} ms)"),
        None => renderer.clone(),
    };
    {
        let st = state(&app);
        let mut known = st.gl_renderer.lock().unwrap();
        if *known == shown {
            return;
        }
        *known = shown.clone();
    }
    eprintln!("ark-studio: webkit: WebGL: {shown}{}", if soft { ", software" } else { "" });
    if !soft {
        return;
    }
    let switched = {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        if s.webkit_soft_gl || !webkit::current(&s.webkit_accel, s.webkit_learned()).watch() {
            false
        } else {
            s.webkit_soft_gl = true;
            if let Err(e) = s.save() {
                eprintln!("ark-studio: webkit: saving the software GL note: {e}");
            }
            true
        }
    };
    if switched {
        eprintln!("ark-studio: webkit: software GL, rendering on the CPU");
        for w in app.webview_windows().values() {
            apply_webview_settings(&app, w);
        }
    }
}

/// Linux: one frame-time sample of the main window's page (shell.js frameStats).
#[tauri::command]
pub(crate) fn webview_frames(app: AppHandle, webview: tauri::Webview, p50: f64, p90: f64, max: f64, route: String) {
    if webview.label() != MAIN {
        return;
    }
    let route: String = route.chars().take(40).collect();
    let st = state(&app);
    let mut frames = st.frames.lock().unwrap();
    frames.push(json!({ "p50": p50, "p90": p90, "max": max, "route": route }));
    let extra = frames.len().saturating_sub(12);
    frames.drain(..extra);
}

/// Settings › Window › "Copy diagnostics": how this copy renders (the
/// bundled Settings page only; no paths, addresses or tokens).
#[tauri::command]
pub(crate) fn desktop_diagnostics(app: AppHandle, webview: tauri::Webview) -> Result<String, String> {
    if !matches!(caller(&app, &webview), Caller::Bundled) {
        return Err("Only the ARK Studio settings window may read the diagnostics.".into());
    }
    let s = settings_snapshot(&app);
    let renderer = state(&app).gl_renderer.lock().unwrap().clone();
    let frames = state(&app).frames.lock().unwrap().clone();
    let scale = app.get_webview_window(MAIN).and_then(|w| w.scale_factor().ok()).unwrap_or(0.0);
    let zoom = s.page_zoom.get(MAIN).copied().unwrap_or(1.0);
    Ok(webkit::diagnostics(&webkit::DiagnosticsInput {
        version: app.package_info().version.to_string(),
        install: install_kind().to_string(),
        setting: s.webkit_accel.clone(),
        learned: s.webkit_learned(),
        renderer,
        frames,
        scale,
        zoom,
    }))
}

/// Linux, hardware acceleration Auto: when the main window is in front and
/// its page stops drawing (webkit.rs `STALL`), turn acceleration off for
/// Auto, say so and restart once.
pub(crate) fn spawn_render_watchdog(app: AppHandle) {
    if !webkit::watching() {
        return;
    }
    std::thread::spawn(move || loop {
        let step = Duration::from_secs(1);
        std::thread::sleep(step);
        if state(&app).quitting.load(Ordering::SeqCst) {
            return;
        }
        let Some(w) = app.get_webview_window(MAIN) else { continue };
        let watched = w.is_visible().unwrap_or(false) && !w.is_minimized().unwrap_or(true) && w.is_focused().unwrap_or(false);
        if !state(&app).stall.lock().unwrap().tick(step, watched) {
            continue;
        }
        // The person may have picked a mode meanwhile: only Auto falls back.
        {
            let st = state(&app);
            let mut s = st.settings.lock().unwrap();
            if !webkit::current(&s.webkit_accel, s.webkit_learned()).watch() {
                return;
            }
            s.webkit_fallback = true;
            if let Err(e) = s.save() {
                eprintln!("ark-studio: webkit: saving the fallback: {e}");
            }
        }
        eprintln!("ark-studio: webkit: the window stopped drawing; restarting with hardware acceleration off");
        let (title, body) = if system_zh() {
            ("ARK Studio 已关闭硬件加速", "窗口停止响应，ARK Studio 已改用 CPU 绘制并重启。可在 设置 › 窗口 › 硬件加速 中更改。")
        } else {
            (
                "ARK Studio turned off hardware acceleration",
                "The window stopped responding, so ARK Studio restarted with CPU rendering. Change it in Settings › Window › Hardware acceleration.",
            )
        };
        notify(&app, title, body);
        state(&app).quitting.store(true, Ordering::SeqCst);
        stop_sidecar(&app);
        app.restart();
    });
}
