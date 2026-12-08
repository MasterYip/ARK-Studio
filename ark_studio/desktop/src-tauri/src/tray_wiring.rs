// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! System tray icon, native menu, popup menu, and localized tray actions.

use std::sync::atomic::{AtomicBool, Ordering};

use tauri::menu::{Menu, MenuItem, PredefinedMenuItem, Submenu};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::AppHandle;
use tauri_plugin_opener::OpenerExt;

use crate::*;

pub(crate) fn refresh_tray(app: &AppHandle) {
    let running = state(app).sidecar.lock().unwrap().as_mut().is_some_and(|s| s.alive());
    if let Some(items) = state(app).tray_items.lock().unwrap().as_ref() {
        let _ = items.start.set_enabled(!running);
        let _ = items.stop.set_enabled(running);
    }
}


/// The tray window's card is `width` x `height` CSS pixels: place and show it.
#[tauri::command]
pub(crate) fn tray_menu_ready(app: AppHandle, webview: tauri::Webview, width: f64, height: f64) -> Result<(), String> {
    if webview.label() != tray_popup::LABEL {
        return Err("Only the tray window may use this.".into());
    }
    tray_popup::ready(&app, width, height)
}

/// An item of the tray window (the native menu's ids); "dismiss" only hides it.
#[tauri::command]
pub(crate) fn tray_menu_action(app: AppHandle, webview: tauri::Webview, id: String) -> Result<(), String> {
    if webview.label() != tray_popup::LABEL {
        return Err("Only the tray window may use this.".into());
    }
    tray_popup::hide(&app);
    if id != "dismiss" {
        on_tray_menu(&app, &id);
    }
    Ok(())
}


pub(crate) const SERVER_ITEM: &str = "server:";
/// Tray rows of running downloads ("download:<id>"): open the Downloads window.
pub(crate) const DOWNLOAD_ITEM: &str = "download:";

/// The system UI language is Chinese (the native tray menu's language; the
/// bundled pages follow navigator.language, which is the same setting).
pub(crate) fn system_zh() -> bool {
    #[cfg(windows)]
    {
        // PRIMARYLANGID(GetUserDefaultUILanguage()) == LANG_CHINESE
        let lang = unsafe { windows_sys::Win32::Globalization::GetUserDefaultUILanguage() };
        lang & 0x3ff == 0x04
    }
    #[cfg(not(windows))]
    {
        ["LC_ALL", "LC_MESSAGES", "LANG"]
            .iter()
            .find_map(|k| std::env::var(k).ok().filter(|v| !v.is_empty()))
            .is_some_and(|v| v.starts_with("zh"))
    }
}

/// Native tray menu strings (English, Simplified Chinese), worded like ui/i18n.js.
pub(crate) fn tray_text_for(key: &str, zh: bool) -> &'static str {
    match key {
        "open" => if zh { "打开 ARK Studio" } else { "Open ARK Studio" },
        "local" => if zh { "回到本地服务器" } else { "Switch to local server" },
        "servers" => if zh { "服务器" } else { "Servers" },
        "connect" => if zh { "连接到服务器…" } else { "Connect to a server…" },
        "browser" => if zh { "在浏览器中打开" } else { "Open in browser" },
        "start" => if zh { "启动本机服务器" } else { "Start local server" },
        "stop" => if zh { "停止本机服务器" } else { "Stop local server" },
        "settings" => if zh { "设置…" } else { "Settings…" },
        "data" => if zh { "打开数据文件夹" } else { "Open data folder" },
        "log" => if zh { "查看服务器日志" } else { "Show server log" },
        "quit" => if zh { "退出 ARK Studio" } else { "Quit ARK Studio" },
        "update" => if zh { "更新到 " } else { "Update to " },
        "downloads" => if zh { "下载管理" } else { "Downloads" },
        _ => "",
    }
}

pub(crate) fn tray_text(key: &str) -> &'static str {
    tray_text_for(key, system_zh())
}

pub(crate) fn build_menu(app: &AppHandle) -> tauri::Result<(Menu<tauri::Wry>, TrayItems)> {
    let saved = servers::list(&settings_snapshot(app).remote_history);
    let update = state(app).update.lock().unwrap().clone();
    let header = MenuItem::with_id(app, "header", format!("ARK Studio {}", app.package_info().version), false, None::<&str>)?;
    let open = MenuItem::with_id(app, "open", tray_text("open"), true, None::<&str>)?;
    let local = MenuItem::with_id(app, "local", tray_text("local"), true, None::<&str>)?;
    let downloads_item = MenuItem::with_id(app, "downloads", tray_text("downloads"), true, None::<&str>)?;
    let mut download_rows = Vec::new();
    for (id, label) in download_tasks::tray_rows(app) {
        download_rows.push((id, MenuItem::with_id(app, format!("{DOWNLOAD_ITEM}{id}"), label, true, None::<&str>)?));
    }
    let servers_menu = Submenu::with_id(app, "servers", tray_text("servers"), true)?;
    for e in &saved {
        servers_menu.append(&MenuItem::with_id(app, format!("{SERVER_ITEM}{}", e.url), &e.label, true, None::<&str>)?)?;
    }
    if !saved.is_empty() {
        servers_menu.append(&PredefinedMenuItem::separator(app)?)?;
    }
    servers_menu.append(&MenuItem::with_id(app, "connect", tray_text("connect"), true, None::<&str>)?)?;
    let browser = MenuItem::with_id(app, "browser", tray_text("browser"), true, None::<&str>)?;
    let start = MenuItem::with_id(app, "start", tray_text("start"), true, None::<&str>)?;
    let stop = MenuItem::with_id(app, "stop", tray_text("stop"), false, None::<&str>)?;
    let settings_item = MenuItem::with_id(app, "settings", tray_text("settings"), true, None::<&str>)?;
    let data = MenuItem::with_id(app, "data", tray_text("data"), true, None::<&str>)?;
    let log = MenuItem::with_id(app, "log", tray_text("log"), true, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", tray_text("quit"), true, None::<&str>)?;
    let sep = || PredefinedMenuItem::separator(app);
    let menu = Menu::with_items(
        app,
        &[
            &header,
            &sep()?,
            &open,
            &local,
            &downloads_item,
            &sep()?,
            &servers_menu,
            &browser,
            &sep()?,
            &start,
            &stop,
            &sep()?,
            &settings_item,
            &data,
            &log,
            &sep()?,
            &quit_item,
        ],
    )?;
    // Running downloads under "Downloads" (header, separator, Open, Switch to local, Downloads).
    for (i, (_, item)) in download_rows.iter().enumerate() {
        menu.insert(item, 5 + i)?;
    }
    if let Some(v) = update {
        let item = MenuItem::with_id(app, "update", format!("{}{v}…", tray_text("update")), true, None::<&str>)?;
        menu.insert(&item, 4)?;
    }
    // Remote access is on: a line under the header (the indices above are
    // already used).
    if state(app).remote.lock().unwrap().is_some() {
        let item = MenuItem::with_id(app, "remote", remote_access::tray_line(system_zh()), false, None::<&str>)?;
        menu.insert(&item, 1)?;
    }
    Ok((menu, TrayItems { start, stop, downloads: download_rows }))
}

/// The native tray menu's download rows: new text in place, or a new menu
/// when downloads started or ended (download_tasks.rs, at most once a second).
pub(crate) fn refresh_tray_downloads(app: &AppHandle) {
    if !NATIVE_TRAY_MENU.load(Ordering::SeqCst) {
        return;
    }
    let rows = download_tasks::tray_rows(app);
    // Copies of the items: menu calls wait for the main thread, which must
    // never wait for this lock in the meantime.
    let current: Option<Vec<(u64, MenuItem<tauri::Wry>)>> = state(app).tray_items.lock().unwrap().as_ref().map(|t| t.downloads.clone());
    match current {
        Some(items) if items.len() == rows.len() && items.iter().zip(&rows).all(|((a, _), (b, _))| a == b) => {
            for ((_, item), (_, label)) in items.iter().zip(&rows) {
                let _ = item.set_text(label);
            }
        }
        _ => refresh_tray_menu(app),
    }
}

/// Rebuilds the tray menu (the saved servers changed).
pub(crate) fn refresh_tray_menu(app: &AppHandle) {
    let Some(tray) = app.tray_by_id(TRAY) else { return };
    if !NATIVE_TRAY_MENU.load(Ordering::SeqCst) {
        // The ARK tray window reads the state each time it opens.
        return;
    }
    match build_menu(app) {
        Ok((menu, items)) => {
            let _ = tray.set_menu(Some(menu));
            *state(app).tray_items.lock().unwrap() = Some(items);
            refresh_tray(app);
        }
        Err(e) => eprintln!("ark-studio: tray menu: {e}"),
    }
}

pub(crate) fn on_tray_menu(app: &AppHandle, id: &str) {
    let handle = app.clone();
    if let Some(url) = id.strip_prefix(SERVER_ITEM) {
        let url = url.to_string();
        tauri::async_runtime::spawn(async move {
            match open_saved(&handle, &url, Target::Home, false).await {
                Ok(v) if v["unreachable"].as_bool().unwrap_or(false) => {
                    show_status(&handle, "remote", &url, &format!("{url} did not answer."));
                }
                Ok(_) => {}
                Err(e) => show_status(&handle, "remote", &url, &e),
            }
        });
        return;
    }
    if id.starts_with(DOWNLOAD_ITEM) {
        off_main(app, download_tasks::show);
        return;
    }
    // Menu events arrive on the main thread: whatever may create a window
    // runs elsewhere (off_main).
    match id {
        "open" => off_main(app, show_app),
        "local" => off_main(app, go_local),
        "downloads" => off_main(app, download_tasks::show),
        "start" => off_main(app, go_local),
        "connect" => off_main(app, |a| show_settings(a, None, Some("connect"))),
        "update" => off_main(app, |a| show_settings(a, None, Some("about"))),
        "browser" => open_in_browser(app),
        "stop" => {
            std::thread::spawn(move || {
                stop_sidecar(&handle);
                if *state(&handle).current.lock().unwrap() == Current::Local {
                    show_status(&handle, "local", "", "The local server was stopped.");
                }
            });
        }
        "data" => {
            let _ = app.opener().open_path(paths::data_dir().to_string_lossy(), None::<&str>);
        }
        "log" => {
            let _ = app.opener().reveal_item_in_dir(paths::server_log());
        }
        "settings" => off_main(app, |a| show_settings(a, None, None)),
        "quit" => {
            std::thread::spawn(move || quit(&handle));
        }
        _ => {}
    }
}

/// The tray uses the native menu (macOS, Linux; Windows when the ARK tray
/// window could not be built). Windows starts with the ARK window.
pub(crate) static NATIVE_TRAY_MENU: AtomicBool = AtomicBool::new(!cfg!(windows));

/// Right click on Windows: the ARK tray window (tray_popup); if it cannot be
/// built, the native menu takes over from the next click on.
pub(crate) fn open_tray_menu(app: &AppHandle, at: tauri::PhysicalPosition<f64>) {
    if NATIVE_TRAY_MENU.load(Ordering::SeqCst) {
        return;
    }
    if let Err(e) = tray_popup::open(app, at) {
        eprintln!("ark-studio: tray window: {e}; using the native menu");
        NATIVE_TRAY_MENU.store(true, Ordering::SeqCst);
        refresh_tray_menu(app);
    }
}

pub(crate) fn build_tray(app: &AppHandle) -> tauri::Result<()> {
    let mut builder = TrayIconBuilder::with_id(TRAY)
        .tooltip("ARK Studio")
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| on_tray_menu(app, event.id.as_ref()))
        .on_tray_icon_event(|tray, event| match event {
            TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } => {
                off_main(tray.app_handle(), show_app);
            }
            TrayIconEvent::Click { button: MouseButton::Right, button_state: MouseButtonState::Up, position, .. } => {
                off_main(tray.app_handle(), move |a| open_tray_menu(a, position));
            }
            _ => {}
        });
    if NATIVE_TRAY_MENU.load(Ordering::SeqCst) {
        let (menu, items) = build_menu(app)?;
        *state(app).tray_items.lock().unwrap() = Some(items);
        builder = builder.menu(&menu);
    }
    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;
    Ok(())
}

