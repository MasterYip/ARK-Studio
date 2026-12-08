// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! The download manager in the app (download_manager.rs has the list and
//! the streaming): the jobs that fetch files, the commands of pages and of
//! the Downloads window (ui/downloads.html), the tray (tooltip, badge,
//! menu rows) and the "Download complete" notification.
//!
//! Jobs run on the async runtime, not in a page: they keep going when the
//! page navigates away or the main window is hidden in the tray. They take
//! the page's cookies from the main window's cookie store when they start
//! (also for Retry after a restart).

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde_json::{json, Value};
use tauri::Manager as _;
use tauri::{AppHandle, Url, WebviewUrl, WebviewWindow};
use tauri_plugin_opener::OpenerExt;

use crate::download_manager::{self as dm, kind, Action, Book, Control, Entry, New, Outcome, Status, Stop};
use crate::{downloads, state, Caller};

/// The Downloads window.
pub const LABEL: &str = "downloads";
/// Rows of running downloads in the tray menu.
const TRAY_ROWS: usize = 5;

#[derive(Default)]
pub struct Manager {
    book: Mutex<Book>,
    controls: Mutex<HashMap<u64, Arc<Control>>>,
    /// The webview's own downloads in flight: (URL, entry), oldest first.
    webview: Mutex<Vec<(String, u64)>>,
    ui: Mutex<Ui>,
    saving: Mutex<()>,
}

#[derive(Default)]
struct Ui {
    window_at: Option<Instant>,
    tray_at: Option<Instant>,
    /// The badge drawn now (None: the plain icon).
    badge: Option<(u8, bool)>,
    title: Option<String>,
}

fn now_ms() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0)
}

fn list_file() -> PathBuf {
    crate::paths::data_dir().join("downloads.json")
}

impl Manager {
    /// The list of the last run (downloads.json).
    pub fn load() -> Manager {
        let raw = std::fs::read(list_file()).unwrap_or_default();
        let (mut book, orphans) = Book::load(&raw, |p| p.exists());
        book.paused_sizes(|p| std::fs::metadata(p).ok().map(|m| m.len()));
        for p in orphans {
            let _ = std::fs::remove_file(p);
        }
        Manager { book: Mutex::new(book), ..Default::default() }
    }
}

fn manager(app: &AppHandle) -> &Manager {
    &state(app).inner().download_manager
}

/// Writes downloads.json (through a temporary file).
pub fn save(app: &AppHandle) {
    let m = manager(app);
    let _one = m.saving.lock().unwrap();
    let raw = m.book.lock().unwrap().to_json();
    let file = list_file();
    let tmp = file.with_extension("json.tmp");
    if let Some(dir) = file.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    if let Err(e) = std::fs::write(&tmp, raw).and_then(|_| std::fs::rename(&tmp, &file)) {
        eprintln!("ark-studio: downloads list: {e}");
    }
}

fn delete_all(parts: Vec<PathBuf>) {
    for p in parts {
        let _ = std::fs::remove_file(p);
    }
}

// ---------------------------------------------------------------- jobs

/// Adds a download; the manager fetches queued ones.
pub fn add(app: &AppHandle, new: New) -> u64 {
    let (id, dropped) = manager(app).book.lock().unwrap().add(new, now_ms());
    delete_all(dropped);
    save(app);
    schedule(app);
    changed(app, true);
    id
}

/// Records a download another route runs (the page's "Save as" call): its
/// stop switch for Cancel in the Downloads window.
pub fn track(app: &AppHandle, new: New) -> (u64, Arc<Control>) {
    let control = Arc::new(Control::default());
    let (id, dropped) = manager(app).book.lock().unwrap().add(New { status: Status::Downloading, ..new }, now_ms());
    manager(app).controls.lock().unwrap().insert(id, control.clone());
    delete_all(dropped);
    save(app);
    changed(app, true);
    (id, control)
}

/// Bytes so far of a running download (from any route).
pub fn progress(app: &AppHandle, id: u64, received: u64, total: Option<u64>) {
    manager(app).book.lock().unwrap().progress(id, received, total, now_ms());
    changed(app, false);
}

/// A download ended (any route): the list, the notification, the next ones.
pub fn finish(app: &AppHandle, id: u64, outcome: Outcome) {
    let m = manager(app);
    m.controls.lock().unwrap().remove(&id);
    let ended = {
        let mut book = m.book.lock().unwrap();
        book.end(id, outcome, now_ms()).then(|| book.get(id).cloned()).flatten()
    };
    if let Some(e) = &ended {
        if e.status == Status::Cancelled {
            delete_all(e.part().into_iter().collect());
        }
    }
    save(app);
    match ended {
        Some(e) if e.status == Status::Done => notify_done(app, &e),
        Some(e) if e.status == Status::Failed => notify_failed(app, &e),
        _ => {}
    }
    changed(app, true);
    schedule(app);
}

/// Starts queued downloads while fewer than MAX_ACTIVE run.
pub fn schedule(app: &AppHandle) {
    loop {
        let next = {
            let mut book = manager(app).book.lock().unwrap();
            book.next_queued().filter(|id| book.begin(*id, now_ms()))
        };
        let Some(id) = next else { break };
        let control = Arc::new(Control::default());
        manager(app).controls.lock().unwrap().insert(id, control.clone());
        let handle = app.clone();
        tauri::async_runtime::spawn(async move {
            let outcome = fetch(&handle, id, &control).await;
            finish(&handle, id, outcome);
        });
    }
}

fn stopped(control: &Control) -> Outcome {
    if control.state() == dm::PAUSE {
        Outcome::Paused
    } else {
        Outcome::Cancelled
    }
}

/// The page's session for `target`: the main window's cookies (HttpOnly too).
fn cookies(app: &AppHandle, target: &Url) -> Option<String> {
    let w = app.get_webview_window(crate::MAIN)?;
    let list = w.cookies_for_url(target.clone()).ok()?;
    let joined = list.iter().map(|c| format!("{}={}", c.name(), c.value())).collect::<Vec<_>>().join("; ");
    (!joined.is_empty()).then_some(joined)
}

async fn fetch(app: &AppHandle, id: u64, control: &Control) -> Outcome {
    let found = {
        let book = manager(app).book.lock().unwrap();
        let found = (book.fetch_url(id), book.get(id).cloned());
        found
    };
    let (Some(url), Some(entry)) = found else { return Outcome::Failed("Nothing to download.".into()) };
    let Ok(target) = Url::parse(&url) else { return Outcome::Failed("Not a download address.".into()) };
    let client = match crate::download_client(app, &target) {
        Ok(c) => c,
        Err(e) => return Outcome::Failed(e),
    };
    // A paused download continues its partial file (when the server can).
    let offset = entry.part().and_then(|p| std::fs::metadata(p).ok()).map(|m| m.len()).filter(|_| entry.received > 0).unwrap_or(0);
    let mut request = client.get(target.clone());
    if let Some(c) = cookies(app, &target) {
        request = request.header(reqwest::header::COOKIE, c);
    }
    if offset > 0 {
        request = request.header(reqwest::header::RANGE, format!("bytes={offset}-"));
    }
    let response = match control.or_stop(request.send()).await {
        None => return stopped(control),
        Some(Err(e)) => return Outcome::Failed(downloads::net_error(&e)),
        Some(Ok(r)) => r,
    };
    if !response.status().is_success() {
        return Outcome::Failed(downloads::response_error(response).await);
    }
    let content_range = response.headers().get(reqwest::header::CONTENT_RANGE).and_then(|v| v.to_str().ok()).map(String::from);
    let (start, total) = match dm::range_start(response.status().as_u16(), content_range.as_deref(), response.content_length(), offset) {
        Ok(x) => x,
        Err(e) => return Outcome::Failed(e),
    };
    let dest = if !entry.path.as_os_str().is_empty() {
        entry.path.clone()
    } else {
        let suggested = response
            .headers()
            .get(reqwest::header::CONTENT_DISPOSITION)
            .and_then(|v| v.to_str().ok())
            .and_then(downloads::disposition_name)
            .unwrap_or_else(|| entry.name.clone());
        let name = downloads::file_name(Path::new(&suggested), target.as_str());
        if crate::settings_snapshot(app).download_ask {
            let Some(path) = crate::ask_save_path(app, &name).await else { return Outcome::Cancelled };
            manager(app).book.lock().unwrap().named(id, &path);
            path
        } else {
            let dir = crate::download_dir(app);
            if let Err(e) = std::fs::create_dir_all(&dir) {
                return Outcome::Failed(format!("{}: {e}", dir.display()));
            }
            let mut book = manager(app).book.lock().unwrap();
            let path = downloads::unique_path(&dir, &name, |p| p.exists() || dm::part_path(p).exists() || book.taken(p));
            book.named(id, &path);
            path
        }
    };
    changed(app, true);
    let result = dm::stream(response, &dest, start, total, control, |r, t| progress(app, id, r, t)).await;
    match result {
        Ok(_) => Outcome::Done,
        Err(Stop::Paused) => Outcome::Paused,
        Err(Stop::Cancelled) => Outcome::Cancelled,
        Err(Stop::Failed(e)) => Outcome::Failed(e),
    }
}

// ------------------------------------------------- the other routes

/// A file a page made (logs, prompt exports), saved in one go.
pub fn record_bytes(app: &AppHandle, path: &Path, origin: &str) -> u64 {
    let len = std::fs::metadata(path).map(|m| m.len()).ok();
    let name = path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    let new = New { name, origin: origin.into(), kind: kind::BYTES.into(), path: path.to_path_buf(), status: Status::Done, total: len, ..Default::default() };
    let (id, dropped) = manager(app).book.lock().unwrap().add(new, now_ms());
    delete_all(dropped);
    save(app);
    let entry = manager(app).book.lock().unwrap().get(id).cloned();
    if let Some(e) = entry {
        notify_done(app, &e);
    }
    changed(app, true);
    id
}

/// The webview started a download of its own (`on_download`).
pub fn webview_started(app: &AppHandle, url: &str, origin: &str, path: &Path) {
    let name = path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    let new = New { name, origin: origin.into(), url: url.into(), kind: kind::WEBVIEW.into(), path: path.to_path_buf(), ..Default::default() };
    let (id, _) = track(app, new);
    manager(app).controls.lock().unwrap().remove(&id);
    manager(app).webview.lock().unwrap().push((url.to_string(), id));
}

/// The webview's download of `url` ended (the oldest one of that URL).
pub fn webview_finished(app: &AppHandle, url: &str, path: &Path, success: bool) {
    let id = {
        let mut list = manager(app).webview.lock().unwrap();
        let Some(i) = list.iter().position(|(u, _)| u == url) else { return };
        list.remove(i).1
    };
    if success {
        manager(app).book.lock().unwrap().named(id, path);
        let len = std::fs::metadata(path).map(|m| m.len()).unwrap_or(0);
        manager(app).book.lock().unwrap().progress(id, len, Some(len), now_ms());
        finish(app, id, Outcome::Done);
    } else {
        finish(app, id, Outcome::Failed("The download did not complete.".into()));
    }
}

// ---------------------------------------------------------------- notifications

fn zh() -> bool {
    crate::system_zh()
}

/// "Download complete"; on Linux a click shows the file in its folder
/// (other systems: the notification plugin has no click action; the tray
/// and the Downloads window have "Show in folder").
fn notify_done(app: &AppHandle, e: &Entry) {
    let title = if zh() { "下载完成" } else { "Download complete" };
    let body = e.name.clone();
    #[cfg(target_os = "linux")]
    {
        let path = e.path.clone();
        let handle = app.clone();
        let action = if zh() { "在文件夹中显示" } else { "Show in folder" };
        std::thread::spawn(move || {
            let shown = notify_rust::Notification::new().appname("ARK Studio").summary(title).body(&body).action("default", action).show();
            match shown {
                Ok(n) => n.wait_for_action(|act| {
                    if act == "default" {
                        let _ = handle.opener().reveal_item_in_dir(&path);
                    }
                }),
                Err(_) => crate::notify(&handle, title, &body),
            }
        });
    }
    #[cfg(not(target_os = "linux"))]
    crate::notify(app, title, &body);
}

fn notify_failed(app: &AppHandle, e: &Entry) {
    let title = if zh() { "下载失败" } else { "Download failed" };
    let error: String = e.error.chars().take(200).collect();
    crate::notify(app, title, &format!("{}\n{error}", e.name));
}

// ---------------------------------------------------------------- views

/// One row for the Downloads window.
fn entry_json(e: &Entry) -> Value {
    json!({
        "id": e.id,
        "name": e.name,
        "source": e.source,
        "origin": e.origin,
        "kind": e.kind,
        "path": e.path,
        "received": e.received,
        "total": e.total,
        "speed": e.speed,
        "percent": dm::percent(e),
        "status": e.status,
        "error": e.error,
        "started": e.started,
        "finished": e.finished,
        "exists": e.status == Status::Done && e.path.is_file(),
        "retryable": e.retryable(),
        "pausable": e.pausable(),
        "cancellable": e.cancellable(),
    })
}

/// What the Downloads window shows (local paths: bundled pages only).
pub fn list_json(app: &AppHandle) -> Value {
    let rows: Vec<Value> = manager(app).book.lock().unwrap().entries().iter().map(entry_json).collect();
    let update = state(app).update_progress.lock().unwrap().snapshot();
    let s = crate::settings_snapshot(app);
    json!({
        "downloads": rows,
        "folder": crate::download_dir(app),
        "customFolder": !s.download_dir.is_empty(),
        "ask": s.download_ask,
        "update": if update["phase"] == "idle" { Value::Null } else { update },
    })
}

/// The running downloads for the tray: (id, label), at most TRAY_ROWS.
pub fn tray_rows(app: &AppHandle) -> Vec<(u64, String)> {
    let zh = zh();
    let book = manager(app).book.lock().unwrap();
    let rows = book
        .active()
        .take(TRAY_ROWS)
        .map(|e| {
            let mut name: String = e.name.chars().take(36).collect();
            if name.len() < e.name.len() {
                name.push('…');
            }
            let state = match (e.status, dm::percent(e)) {
                (Status::Paused, _) => (if zh { "已暂停" } else { "paused" }).to_string(),
                (Status::Queued, _) => (if zh { "等待中" } else { "waiting" }).to_string(),
                (_, Some(p)) => format!("{p}%"),
                _ => downloads_size(e.received),
            };
            (e.id, format!("{name} · {state}"))
        })
        .collect();
    rows
}

/// For the Windows tray window (get_state).
pub fn tray_json(app: &AppHandle) -> Value {
    let rows: Vec<Value> = tray_rows(app).into_iter().map(|(id, label)| json!({ "id": id, "label": label })).collect();
    json!({ "active": rows })
}

fn downloads_size(n: u64) -> String {
    let units = ["B", "KB", "MB", "GB", "TB"];
    let mut v = n as f64;
    let mut i = 0;
    while v >= 1024.0 && i < units.len() - 1 {
        v /= 1024.0;
        i += 1;
    }
    if i == 0 {
        format!("{n} B")
    } else {
        format!("{v:.1} {}", units[i])
    }
}

/// The tray tooltip's download line ("" when nothing runs).
pub fn tooltip_line(app: &AppHandle) -> String {
    let book = manager(app).book.lock().unwrap();
    let (count, fraction) = book.summary();
    if count == 0 {
        return String::new();
    }
    let pct = fraction.map(|f| format!(" · {}%", (f * 100.0).floor() as u32)).unwrap_or_default();
    if count == 1 {
        let name: String = book.active().find(|e| e.status != Status::Paused).map(|e| e.name.chars().take(40).collect()).unwrap_or_default();
        if zh() {
            format!("正在下载 {name}{pct}")
        } else {
            format!("Downloading {name}{pct}")
        }
    } else if zh() {
        format!("正在下载 {count} 个文件{pct}")
    } else {
        format!("Downloading {count} files{pct}")
    }
}

/// The list changed: the Downloads window (at most 4 times a second unless
/// `force`) and the tray (once a second unless `force`).
pub fn changed(app: &AppHandle, force: bool) {
    let now = Instant::now();
    let due = |at: &mut Option<Instant>, every: Duration| {
        let go = force || at.map_or(true, |t| now.duration_since(t) >= every);
        if go {
            *at = Some(now);
        }
        go
    };
    let (window, tray) = {
        let mut ui = manager(app).ui.lock().unwrap();
        (due(&mut ui.window_at, Duration::from_millis(250)), due(&mut ui.tray_at, Duration::from_secs(1)))
    };
    if window {
        if let Some(w) = app.get_webview_window(LABEL).filter(|w| w.is_visible().unwrap_or(false)) {
            push(app, &w);
        }
    }
    if tray {
        update_tray(app);
    }
}

fn push(app: &AppHandle, w: &WebviewWindow) {
    let _ = w.eval(format!("window.__arkDownloads&&window.__arkDownloads({})", list_json(app)));
}

/// Tooltip, badge (and the menu bar text on macOS / the indicator label on
/// Linux), and the tray menu's download rows.
fn update_tray(app: &AppHandle) {
    crate::update_tray_tooltip(app);
    let Some(tray) = app.tray_by_id(crate::TRAY) else { return };
    let summary = manager(app).book.lock().unwrap().summary();
    let frame = ((now_ms() / 1000) % 4) as u8;
    let key = dm::badge_key(summary, frame);
    let title = match summary {
        (0, _) => None,
        (_, Some(f)) => Some(format!("{}%", (f * 100.0).floor() as u32)),
        (n, None) => Some(format!("↓{n}")),
    };
    let (redraw, retitle) = {
        let mut ui = manager(app).ui.lock().unwrap();
        let redraw = ui.badge != key;
        ui.badge = key;
        let retitle = ui.title != title;
        ui.title = title.clone();
        (redraw, retitle)
    };
    if redraw {
        if let Some(icon) = app.default_window_icon() {
            let image = match summary {
                (0, _) => icon.clone(),
                (_, fraction) => {
                    let rgba = dm::badge(icon.rgba(), icon.width(), icon.height(), fraction.map(|f| (f * 8.0).floor() / 8.0), frame);
                    tauri::image::Image::new_owned(rgba, icon.width(), icon.height())
                }
            };
            if let Err(e) = tray.set_icon(Some(image)) {
                eprintln!("ark-studio: tray icon: {e}");
            }
        }
    }
    // Windows shows the tooltip only; macOS and Linux can show a short text
    // next to the icon.
    if retitle && !cfg!(windows) {
        let _ = tray.set_title(title.as_deref());
    }
    crate::refresh_tray_downloads(app);
    // The Windows tray window, while it is open.
    if let Some(w) = app.get_webview_window(crate::tray_popup::LABEL).filter(|w| w.is_visible().unwrap_or(false)) {
        let _ = w.eval("window.__arkTrayRefresh && window.__arkTrayRefresh()");
    }
}

// ---------------------------------------------------------------- window

fn window(app: &AppHandle) -> tauri::Result<(WebviewWindow, bool)> {
    if let Some(w) = app.get_webview_window(LABEL) {
        return Ok((w, false));
    }
    let title = if zh() { "ARK Studio · 下载管理" } else { "ARK Studio · Downloads" };
    // Created blank and then navigated, like Settings: the shell script is
    // registered before the page loads.
    let builder = crate::base_builder(app, LABEL, WebviewUrl::External("about:blank".parse().expect("url")))
        .title(title)
        .resizable(true)
        .maximizable(false)
        .center();
    #[cfg(not(target_os = "macos"))]
    let builder = builder.inner_size(520.0, 640.0).min_inner_size(440.0, 400.0).transparent(true).shadow(false);
    #[cfg(target_os = "macos")]
    let builder = builder.inner_size(464.0, 584.0).min_inner_size(384.0, 344.0);
    let w = builder.build()?;
    crate::apply_webview_settings(app, &w);
    Ok((w, true))
}

/// Opens the Downloads window. May create it: never on the main thread from
/// a command or a menu/tray handler (`off_main`, `spawn_blocking`).
pub fn show(app: &AppHandle) {
    match window(app) {
        Ok((w, created)) => {
            if created {
                let _ = w.navigate(crate::app_page("downloads.html"));
            } else {
                push(app, &w);
            }
            crate::focus(&w);
        }
        Err(e) => eprintln!("ark-studio: downloads window: {e}"),
    }
}

// ---------------------------------------------------------------- commands

fn require_bundled(app: &AppHandle, webview: &tauri::Webview) -> Result<(), String> {
    match crate::caller(app, webview) {
        Caller::Bundled => Ok(()),
        _ => Err("Only the app's own pages may use this.".into()),
    }
}

fn clean(text: Option<String>, max: usize) -> String {
    text.unwrap_or_default().chars().filter(|c| !c.is_control()).take(max).collect::<String>().trim().to_string()
}

/// A page hands a download of its own server to the manager
/// (web/js/download-link.js). Replies {state: "started", id, name} at once;
/// the file goes to the download folder (or where the person picks, when
/// Settings › Downloads asks every time).
#[tauri::command]
pub async fn queue_download(
    app: AppHandle,
    webview: tauri::Webview,
    url: String,
    name: Option<String>,
    source: Option<String>,
) -> Result<Value, String> {
    let page = crate::ark_page_url(&app, &webview)?;
    let target = page.join(&url).map_err(|_| "Not a download address.".to_string())?;
    if !downloads::same_origin(&page, &target) {
        return Err("Only files of this ARK server can be saved here.".into());
    }
    let name = downloads::file_name(Path::new(&clean(name, 300)), target.as_str());
    let new = New {
        name: name.clone(),
        source: clean(source, 120),
        origin: page.origin().ascii_serialization(),
        url: target.to_string(),
        kind: kind::APP.into(),
        ..Default::default()
    };
    let id = add(&app, new);
    Ok(json!({ "state": "started", "id": id, "name": name }))
}

/// A file the page made (bytes; the name in `x-ark-name`), saved to the
/// download folder at once. Replies {state: "saved" | "cancelled", id, name}.
#[tauri::command]
pub async fn queue_download_bytes(app: AppHandle, webview: tauri::Webview, request: tauri::ipc::Request<'_>) -> Result<Value, String> {
    let page = crate::ark_page_url(&app, &webview)?;
    let tauri::ipc::InvokeBody::Raw(bytes) = request.body() else {
        return Err("Expected the file's bytes.".into());
    };
    if bytes.len() > crate::SAVE_BYTES_MAX {
        return Err("The file is too large.".into());
    }
    let raw = request.headers().get("x-ark-name").and_then(|v| v.to_str().ok()).unwrap_or("");
    let decoded = url::form_urlencoded::parse(format!("x={}", raw.replace('+', "%2B")).as_bytes())
        .next()
        .map(|(_, v)| v.to_string())
        .unwrap_or_default();
    let name = downloads::file_name(Path::new(&decoded), "");
    let path = if crate::settings_snapshot(&app).download_ask {
        let Some(p) = crate::ask_save_path(&app, &name).await else { return Ok(json!({ "state": "cancelled" })) };
        p
    } else {
        let dir = crate::download_dir(&app);
        std::fs::create_dir_all(&dir).map_err(|e| format!("{}: {e}", dir.display()))?;
        let book = manager(&app).book.lock().unwrap();
        let free = downloads::unique_path(&dir, &name, |p| p.exists() || dm::part_path(p).exists() || book.taken(p));
        free
    };
    let mut part = downloads::PartFile::create(&path).map_err(|e| format!("{}: {e}", path.display()))?;
    part.write(bytes).map_err(|e| format!("{}: {e}", path.display()))?;
    part.finish().map_err(|e| format!("{}: {e}", path.display()))?;
    let id = record_bytes(&app, &path, &page.origin().ascii_serialization());
    let shown = path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    Ok(json!({ "state": "saved", "id": id, "name": shown }))
}

/// Opens the Downloads window (ARK pages' "Downloads" toast, the tray).
#[tauri::command]
pub async fn open_downloads(app: AppHandle, webview: tauri::Webview) -> Result<(), String> {
    if matches!(crate::caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || show(&handle)).await.map_err(|e| e.to_string())
}

#[tauri::command]
pub fn downloads_list(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    require_bundled(&app, &webview)?;
    Ok(list_json(&app))
}

/// pause | resume | cancel | retry | remove, and open / reveal a finished file.
#[tauri::command]
pub async fn download_action(app: AppHandle, webview: tauri::Webview, id: u64, action: String) -> Result<Value, String> {
    require_bundled(&app, &webview)?;
    if action == "open" || action == "reveal" {
        let path = manager(&app)
            .book
            .lock()
            .unwrap()
            .get(id)
            .filter(|e| e.status == Status::Done)
            .map(|e| e.path.clone())
            .filter(|p| p.is_file())
            .ok_or_else(|| "The downloaded file is no longer there.".to_string())?;
        let opened = if action == "open" {
            app.opener().open_path(path.to_string_lossy(), None::<&str>)
        } else {
            app.opener().reveal_item_in_dir(path)
        };
        opened.map_err(|e| e.to_string())?;
        return Ok(list_json(&app));
    }
    let action = Action::parse(&action).ok_or("Unknown action.")?;
    let fx = manager(&app).book.lock().unwrap().act(id, action, now_ms())?;
    if let Some(how) = fx.signal {
        if let Some(c) = manager(&app).controls.lock().unwrap().get(&id) {
            c.stop(how);
        }
    }
    delete_all(fx.delete.into_iter().collect());
    save(&app);
    if fx.schedule {
        schedule(&app);
    }
    changed(&app, true);
    Ok(list_json(&app))
}

/// "Clear finished".
#[tauri::command]
pub fn downloads_clear(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    require_bundled(&app, &webview)?;
    manager(&app).book.lock().unwrap().clear_finished();
    save(&app);
    changed(&app, true);
    Ok(list_json(&app))
}

/// The download folder: pick one (`reset`: back to the system's Downloads).
#[tauri::command]
pub async fn choose_download_dir(app: AppHandle, webview: tauri::Webview, reset: Option<bool>) -> Result<Value, String> {
    require_bundled(&app, &webview)?;
    let chosen = if reset.unwrap_or(false) {
        Some(String::new())
    } else {
        let current = crate::download_dir(&app).to_string_lossy().into_owned();
        crate::pick_folder(app.clone(), Some(current)).await
    };
    if let Some(dir) = chosen {
        let st = state(&app);
        let mut s = st.settings.lock().unwrap();
        s.download_dir = dir;
        s.save()?;
    }
    changed(&app, true);
    Ok(list_json(&app))
}
