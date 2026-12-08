// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Download hooks and save/cancel download IPC commands.

use std::path::{Path, PathBuf};

use serde_json::json;
use tauri::webview::DownloadEvent;
use tauri::{AppHandle, Manager, Url};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_opener::OpenerExt;

use crate::*;

// ---------------------------------------------------------------- downloads

/// The download folder: Settings › Downloads, else the system's Downloads
/// folder (`ARK_DESKTOP_DOWNLOADS` overrides both for tests).
pub(crate) fn download_dir(app: &AppHandle) -> PathBuf {
    if let Some(dir) = std::env::var_os("ARK_DESKTOP_DOWNLOADS").filter(|v| !v.is_empty()) {
        return PathBuf::from(dir);
    }
    let chosen = settings_snapshot(app).download_dir;
    if !chosen.trim().is_empty() && Path::new(chosen.trim()).is_absolute() {
        return PathBuf::from(chosen.trim());
    }
    app.path()
        .download_dir()
        .or_else(|_| app.path().home_dir().map(|h| h.join("Downloads")))
        .unwrap_or_else(|_| std::env::temp_dir())
}

/// A download a page started (`<a download>`, an attachment response, a
/// blob: URL): saved under a free name in the Downloads folder, with every
/// step reported to the page (shell.js `__ARK_DOWNLOAD_EVENT__`).
pub(crate) fn on_download(app: &AppHandle, webview: &tauri::Webview, event: DownloadEvent<'_>) -> bool {
    let list = &state(app).downloads;
    match event {
        DownloadEvent::Requested { url, destination } => {
            let dir = download_dir(app);
            if let Err(e) = std::fs::create_dir_all(&dir) {
                eprintln!("ark-studio: downloads folder {}: {e}", dir.display());
            }
            let sys_dir = app
                .path()
                .download_dir()
                .or_else(|_| app.path().home_dir().map(|h| h.join("Downloads")))
                .ok();
            let path = downloads::webview_target(
                &dir,
                sys_dir.as_deref(),
                destination,
                url.as_str(),
                |p| p.exists() || list.pending(p),
            );
            *destination = path.clone();
            let id = list.started(url.as_str(), &path);
            tell_download(webview, id, "started", &path);
            let origin = webview.url().map(|u| u.origin().ascii_serialization()).unwrap_or_default();
            download_tasks::webview_started(app, url.as_str(), &origin, &path);
            true
        }
        DownloadEvent::Finished { url, path, success } => {
            if let Some((id, path)) = list.finished(url.as_str(), path.as_deref(), success) {
                tell_download(webview, id, if success { "done" } else { "failed" }, &path);
                download_tasks::webview_finished(app, url.as_str(), &path, success);
            }
            true
        }
        _ => true,
    }
}

pub(crate) fn tell_download(webview: &tauri::Webview, id: u64, step: &str, path: &Path) {
    let name = path.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default();
    let ev = json!({ "id": id.to_string(), "state": step, "name": name });
    let _ = webview.eval(format!("window.__ARK_DOWNLOAD_EVENT__&&window.__ARK_DOWNLOAD_EVENT__({ev})"));
}

/// "Show in folder" on a finished download (by its id; pages never name a path).
#[tauri::command]
pub(crate) fn show_download(app: AppHandle, webview: tauri::Webview, id: String) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let id: u64 = id.parse().map_err(|_| "Unknown download.".to_string())?;
    let path = state(&app).downloads.saved(id).ok_or_else(|| "The downloaded file is no longer there.".to_string())?;
    app.opener().reveal_item_in_dir(path).map_err(|e| e.to_string())
}

/// The longest a page may hand over as bytes to save (`save_bytes`: logs,
/// prompt exports; files from the server go through `save_download`).
pub(crate) const SAVE_BYTES_MAX: usize = 256 * 1024 * 1024;

/// The page's own URL when it is an ARK page of this app (local or a
/// server the app opened).
pub(crate) fn ark_page_url(app: &AppHandle, webview: &tauri::Webview) -> Result<Url, String> {
    match caller(app, webview) {
        Caller::Local | Caller::Remote(_) => webview.url().map_err(|e| e.to_string()),
        _ => Err("Not an ARK page of ARK Studio.".into()),
    }
}

/// The system "Save as" dialog, starting in the Downloads folder with
/// `name`; None when the user cancels. `ARK_DESKTOP_SAVE_TO` (tests) skips
/// the dialog and saves under a free name in that folder.
pub(crate) async fn ask_save_path(app: &AppHandle, name: &str) -> Option<PathBuf> {
    if let Some(dir) = std::env::var_os("ARK_DESKTOP_SAVE_TO").filter(|v| !v.is_empty()) {
        let dir = PathBuf::from(dir);
        let _ = std::fs::create_dir_all(&dir);
        return Some(downloads::unique_path(&dir, name, |p| p.exists()));
    }
    let dir = download_dir(app);
    let title = if system_zh() { "保存文件" } else { "Save file" };
    let dialog = app.dialog().file().set_title(title).set_directory(dir).set_file_name(name);
    tauri::async_runtime::spawn_blocking(move || dialog.blocking_save_file().and_then(|p| p.into_path().ok()))
        .await
        .ok()
        .flatten()
}

pub(crate) fn saved_reply(app: &AppHandle, path: &Path) -> serde_json::Value {
    let id = state(app).downloads.record_saved(path);
    json!({
        "state": "saved",
        "id": id.to_string(),
        "name": path.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default(),
        "path": path.to_string_lossy(),
    })
}

/// Saves a file of the page's own server (web/js/download-link.js): the
/// app requests it with the page's cookies, shows the "Save as" dialog with
/// the server's file name and streams it to the chosen path, reporting
/// progress to the page (`__ARK_DOWNLOAD_EVENT__` with the page's ticket).
/// Replies {state: "saved", id, name, path} | {state: "cancelled"} (dialog)
/// | {state: "aborted"} (the page's Cancel); errors are the server's text.
#[tauri::command]
pub(crate) async fn save_download(
    app: AppHandle,
    webview: tauri::Webview,
    url: String,
    name: Option<String>,
    ticket: Option<String>,
) -> Result<serde_json::Value, String> {
    let page = ark_page_url(&app, &webview)?;
    let target = page.join(&url).map_err(|_| "Not a download address.".to_string())?;
    if !downloads::same_origin(&page, &target) {
        return Err("Only files of this ARK server can be saved here.".into());
    }
    let ticket = ticket.unwrap_or_default();
    // The page's session: cookies of the server (HttpOnly ones too).
    let cookies = webview
        .cookies_for_url(target.clone())
        .map(|list| list.iter().map(|c| format!("{}={}", c.name(), c.value())).collect::<Vec<_>>().join("; "))
        .unwrap_or_default();
    let client = download_client(&app, &target)?;
    let mut request = client.get(target.clone());
    if !cookies.is_empty() {
        request = request.header(reqwest::header::COOKIE, cookies);
    }
    let response = request.send().await.map_err(|e| downloads::net_error(&e))?;
    if !response.status().is_success() {
        return Err(downloads::response_error(response).await);
    }
    let suggested = response
        .headers()
        .get(reqwest::header::CONTENT_DISPOSITION)
        .and_then(|v| v.to_str().ok())
        .and_then(downloads::disposition_name)
        .or(name)
        .unwrap_or_default();
    let file_name = downloads::file_name(Path::new(&suggested), target.as_str());
    let Some(path) = ask_save_path(&app, &file_name).await else {
        return Ok(json!({ "state": "cancelled" }));
    };
    let shown = path.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default();
    let list = &state(&app).downloads;
    // Also in the download manager (tray, Downloads window, Cancel there).
    let (dl, control) = download_tasks::track(
        &app,
        download_manager::New {
            name: shown.clone(),
            origin: page.origin().ascii_serialization(),
            url: target.to_string(),
            kind: download_manager::kind::PAGE.into(),
            path: path.clone(),
            ..Default::default()
        },
    );
    let mut last = std::time::Instant::now() - Duration::from_secs(1);
    let progress = |received: u64, total: Option<u64>| {
        if list.take_cancelled(&ticket) || control.state() == download_manager::CANCEL {
            return false;
        }
        download_tasks::progress(&app, dl, received, total);
        if last.elapsed() >= Duration::from_millis(250) || total == Some(received) {
            last = std::time::Instant::now();
            let ev = json!({ "ticket": ticket, "state": "progress", "name": shown, "received": received, "total": total.unwrap_or(0) });
            let _ = webview.eval(format!("window.__ARK_DOWNLOAD_EVENT__&&window.__ARK_DOWNLOAD_EVENT__({ev})"));
        }
        true
    };
    let saved = downloads::fetch_to(response, &path, progress).await;
    let outcome = match &saved {
        Ok(_) => download_manager::Outcome::Done,
        Err(downloads::SaveError::Cancelled) => download_manager::Outcome::Cancelled,
        Err(downloads::SaveError::Failed(e)) => download_manager::Outcome::Failed(e.clone()),
    };
    download_tasks::finish(&app, dl, outcome);
    match saved {
        Ok(_) => Ok(saved_reply(&app, &path)),
        Err(downloads::SaveError::Cancelled) => Ok(json!({ "state": "aborted", "name": shown })),
        Err(downloads::SaveError::Failed(e)) => Err(e),
    }
}

/// A client for a download from `target`: no overall time limit (a project
/// archive can take many minutes; a stalled connection still ends), the
/// proxy of Settings › Proxy except for this computer.
pub(crate) fn download_client(app: &AppHandle, target: &Url) -> Result<reqwest::Client, String> {
    let loopback = matches!(target.host_str(), Some("127.0.0.1" | "localhost" | "[::1]"));
    let mut client = reqwest::Client::builder()
        .user_agent(user_agent(app))
        .connect_timeout(Duration::from_secs(20))
        .read_timeout(Duration::from_secs(180));
    if loopback {
        client = client.no_proxy();
    } else {
        client = proxy::client_builder(client, &settings_snapshot(app).proxy);
    }
    client.build().map_err(|e| e.to_string())
}

/// Stops the `save_download` with this ticket (the page's Cancel).
#[tauri::command]
pub(crate) fn cancel_download(app: AppHandle, webview: tauri::Webview, ticket: String) -> Result<(), String> {
    ark_page_url(&app, &webview)?;
    state(&app).downloads.cancel(&ticket);
    Ok(())
}

/// Saves bytes the page made (a log, an export built in the page) through
/// the "Save as" dialog; the file name comes in the `x-ark-name` header
/// (percent-encoded). Replies like `save_download`.
#[tauri::command]
pub(crate) async fn save_bytes(app: AppHandle, webview: tauri::Webview, request: tauri::ipc::Request<'_>) -> Result<serde_json::Value, String> {
    ark_page_url(&app, &webview)?;
    let tauri::ipc::InvokeBody::Raw(bytes) = request.body() else {
        return Err("Expected the file's bytes.".into());
    };
    if bytes.len() > SAVE_BYTES_MAX {
        return Err("The file is too large.".into());
    }
    let raw = request.headers().get("x-ark-name").and_then(|v| v.to_str().ok()).unwrap_or("");
    let decoded = url::form_urlencoded::parse(format!("x={}", raw.replace('+', "%2B")).as_bytes())
        .next()
        .map(|(_, v)| v.to_string())
        .unwrap_or_default();
    let file_name = downloads::file_name(Path::new(&decoded), "");
    let Some(path) = ask_save_path(&app, &file_name).await else {
        return Ok(json!({ "state": "cancelled" }));
    };
    let mut part = downloads::PartFile::create(&path).map_err(|e| format!("{}: {e}", path.display()))?;
    part.write(bytes).map_err(|e| format!("{}: {e}", path.display()))?;
    part.finish().map_err(|e| format!("{}: {e}", path.display()))?;
    let origin = webview.url().map(|u| u.origin().ascii_serialization()).unwrap_or_default();
    download_tasks::record_bytes(&app, &path, &origin);
    Ok(saved_reply(&app, &path))
}

