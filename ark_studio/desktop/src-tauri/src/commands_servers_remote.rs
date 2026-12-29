// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Saved servers hub, desktop links, worker bridge, clipboard, path measure, and SSH/editor commands.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};

use serde_json::{json, Value};
use tauri::AppHandle;
use tauri_plugin_dialog::{DialogExt, MessageDialogButtons, MessageDialogKind, MessageDialogResult};
use tauri_plugin_opener::OpenerExt;

use crate::*;

// ---------------------------------------------------------------- desktop hub
// The local ARK page (and bundled pages): LOCAL_PERMISSIONS + require_hub.

/// The saved servers, most recently used first.
#[tauri::command]
pub(crate) fn desktop_servers(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    let s = settings_snapshot(&app);
    Ok(json!({ "servers": servers_json(&app, &s.remote_history) }))
}

/// Whether a saved server answers (GET /api/health, a few seconds at most).
#[tauri::command]
pub(crate) async fn server_status(app: AppHandle, webview: tauri::Webview, url: String) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    let history = settings_snapshot(&app).remote_history;
    let entry = servers::find_saved(&history, &url).ok_or("This server is not in the saved list.")?;
    Ok(probe(&app, &entry.url).await)
}

/// Opens a saved server in the main window: its Home, a project
/// (`project`) or its new-project dialog (`newProject`).
#[tauri::command]
pub(crate) async fn open_server(
    app: AppHandle,
    webview: tauri::Webview,
    url: String,
    project: Option<String>,
    new_project: Option<bool>,
    link: Option<bool>,
    force: Option<bool>,
) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    let target = match (project.filter(|p| !p.trim().is_empty()), new_project.unwrap_or(false), link.unwrap_or(false)) {
        (Some(id), _, _) => Target::Project(id),
        (None, true, _) => Target::NewProject,
        (None, false, true) => Target::LinkDesktop,
        (None, false, false) => Target::Home,
    };
    open_saved(&app, &url, target, force.unwrap_or(false)).await
}

/// Settings from the local ARK page ("Connect to a server…") or the status
/// page. Async: the first call creates the Settings window, and a
/// synchronous command runs on the main thread, where that deadlocks WebView2
/// on Windows.
#[tauri::command]
pub(crate) async fn open_settings(app: AppHandle, webview: tauri::Webview, view: Option<String>) -> Result<(), String> {
    require_hub(&app, &webview)?;
    let handle = app.clone();
    tauri::async_runtime::spawn_blocking(move || show_settings(&handle, None, view.as_deref()))
        .await
        .map_err(|e| e.to_string())
}

// ---------------------------------------------------------------- desktop links

pub(crate) fn now_secs() -> u64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0)
}

/// One request to a saved server: (HTTP status, JSON body or Null).
pub(crate) async fn server_call(
    app: &AppHandle,
    server: &str,
    method: reqwest::Method,
    path: &str,
    token: Option<&str>,
    body: Option<Value>,
) -> Result<(u16, Value), String> {
    let base = settings::normalize_remote(server)?;
    let url = base.join(path).map_err(|e| e.to_string())?;
    let mut req = http(app).request(method, url).header("Accept", "application/json");
    if let Some(t) = token {
        req = req.header("X-ARK-Mobile-Token", t);
    }
    if let Some(b) = body {
        req = req.json(&b);
    }
    let resp = req.send().await.map_err(|e| e.to_string())?;
    let status = resp.status().as_u16();
    let value = resp.json::<Value>().await.unwrap_or(Value::Null);
    Ok((status, value))
}

pub(crate) fn server_message(v: &Value, fallback: &str) -> String {
    v.pointer("/error/message").and_then(Value::as_str).filter(|m| !m.is_empty()).unwrap_or(fallback).to_string()
}

pub(crate) fn take_link(app: &AppHandle, server: &str) -> Option<links::Link> {
    let st = state(app);
    let mut l = st.links.lock().unwrap();
    let gone = l.remove(server);
    if gone.is_some() {
        if let Err(e) = l.save() {
            eprintln!("ark-studio: server links: {e}");
        }
    }
    gone
}

/// Forgets the link of `server` and ends its device session there (best
/// effort: an unreachable server keeps the session until it is revoked).
pub(crate) async fn unlink(app: &AppHandle, server: &str) {
    if let Some(link) = take_link(app, server) {
        let _ = server_call(app, server, reqwest::Method::DELETE, "api/mobile/session", Some(&link.token), None).await;
    }
}

/// "Link this desktop" on a remote page: the page hands over the one-time
/// code it got from its own server (POST /api/desktop/link); the app claims
/// it there and keeps the device token. Only for saved servers, and only
/// for the server the calling page belongs to.
#[tauri::command]
pub(crate) async fn link_server(app: AppHandle, webview: tauri::Webview, code: String) -> Result<Value, String> {
    let Caller::Remote(page) = caller(&app, &webview) else {
        return Err("Only a server's own page can link ARK Studio to it.".into());
    };
    let entry = servers::saved_for_page(&settings_snapshot(&app).remote_history, &page)
        .ok_or("This server is not saved in ARK Studio. Add it under Settings > Servers first.")?;
    if !links::valid_code(&code) {
        return Err("Not a link code.".into());
    }
    let (status, reply) = server_call(
        &app,
        &entry.url,
        reqwest::Method::POST,
        "api/mobile/pair/claim",
        None,
        Some(json!({ "code": code.trim() })),
    )
    .await?;
    if status != 200 {
        return Err(server_message(&reply, "The server refused the link code."));
    }
    let link = links::parse_claim(&reply, now_secs())?;
    let user = link.user.clone();
    let old = {
        let st = state(&app);
        let mut l = st.links.lock().unwrap();
        let old = l.get(&entry.url).cloned();
        l.set(&entry.url, link)?;
        l.save()?;
        old
    };
    // Linking again replaces the old device session.
    if let Some(old) = old {
        let _ = server_call(&app, &entry.url, reqwest::Method::DELETE, "api/mobile/session", Some(&old.token), None).await;
    }
    Ok(json!({ "linked": true, "user": user, "server": entry.label }))
}

pub(crate) fn project_rows(v: &Value) -> Vec<Value> {
    let text = |p: &Value, k: &str| p.get(k).and_then(Value::as_str).unwrap_or_default().chars().take(600).collect::<String>();
    v.get("projects")
        .and_then(Value::as_array)
        .map(|list| {
            list.iter()
                .take(500)
                .filter(|p| p.get("id").and_then(Value::as_str).is_some_and(|id| !id.is_empty()))
                .map(|p| {
                    json!({
                        "id": text(p, "id"),
                        "name": text(p, "name"),
                        "description": text(p, "description"),
                        "updated": text(p, "updated"),
                        "permission": text(p, "permission"),
                    })
                })
                .collect()
        })
        .unwrap_or_default()
}

/// A linked server's projects (for the local page's switcher). Not linked,
/// expired (the link was revoked: it is dropped), offline or an older server
/// are reported as such; nothing blocks.
#[tauri::command]
pub(crate) async fn server_projects(app: AppHandle, webview: tauri::Webview, url: String) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    let entry = servers::find_saved(&settings_snapshot(&app).remote_history, &url).ok_or("This server is not in the saved list.")?;
    let link = state(&app).links.lock().unwrap().get(&entry.url).cloned();
    let Some(link) = link else {
        return Ok(json!({ "url": entry.url, "linked": false }));
    };
    match server_call(&app, &entry.url, reqwest::Method::GET, "api/desktop/projects", Some(&link.token), None).await {
        Ok((200, v)) => Ok(json!({
            "url": entry.url,
            "linked": true,
            "reachable": true,
            "user": v.get("user").cloned().unwrap_or(Value::Null),
            "canCreate": v.get("can_create").and_then(Value::as_bool).unwrap_or(false),
            "projects": project_rows(&v),
        })),
        Ok((401, _)) => {
            take_link(&app, &entry.url);
            Ok(json!({ "url": entry.url, "linked": false, "expired": true, "reachable": true }))
        }
        Ok((404, _)) => Ok(json!({ "url": entry.url, "linked": true, "reachable": true, "unsupported": true })),
        Ok((_, v)) => Ok(json!({ "url": entry.url, "linked": true, "reachable": true,
            "error": server_message(&v, "The server could not list its projects.") })),
        Err(e) => Ok(json!({ "url": entry.url, "linked": true, "reachable": false, "error": e })),
    }
}

/// Creates a project on a linked server (the server checks the account's
/// role). Returns {project: {id, name, ...}, url}.
#[tauri::command]
pub(crate) async fn create_server_project(
    app: AppHandle,
    webview: tauri::Webview,
    url: String,
    name: String,
    description: Option<String>,
    template: Option<String>,
) -> Result<Value, String> {
    require_hub(&app, &webview)?;
    let entry = servers::find_saved(&settings_snapshot(&app).remote_history, &url).ok_or("This server is not in the saved list.")?;
    let link = state(&app).links.lock().unwrap().get(&entry.url).cloned();
    let link = link.ok_or("ARK Studio is not linked to this server.")?;
    let name = name.trim().chars().take(200).collect::<String>();
    if name.is_empty() {
        return Err("Project name is required".into());
    }
    let template = match template.as_deref() {
        Some("paper") => "paper",
        _ => "blank",
    };
    let body = json!({
        "name": name,
        "description": description.unwrap_or_default().chars().take(600).collect::<String>(),
        "template": template,
    });
    let (status, v) =
        server_call(&app, &entry.url, reqwest::Method::POST, "api/desktop/projects", Some(&link.token), Some(body)).await?;
    match status {
        200 => {
            let project = v.get("project").cloned().unwrap_or(Value::Null);
            let row = project_rows(&json!({ "projects": [project] })).into_iter().next();
            row.map(|p| json!({ "project": p, "url": entry.url })).ok_or_else(|| "The server sent no project.".to_string())
        }
        401 => {
            take_link(&app, &entry.url);
            Err(format!("The link to {} has expired or was revoked. Link this desktop again.", entry.label))
        }
        _ => Err(server_message(&v, "The server could not create the project.")),
    }
}

/// Unlinks a server: forgets its token and ends the device session there.
#[tauri::command]
pub(crate) async fn unlink_server(app: AppHandle, webview: tauri::Webview, url: String) -> Result<(), String> {
    require_hub(&app, &webview)?;
    let key = settings::normalize_remote(&url)?.to_string();
    unlink(&app, &key).await;
    Ok(())
}

/// Extensions that must never be launched on a remote page's request; such
/// files are shown in the file manager instead.
pub(crate) const NEVER_LAUNCH: &[&str] = &[
    "exe", "com", "bat", "cmd", "ps1", "psm1", "vbs", "vbe", "js", "jse", "wsf", "wsh", "msi", "msp", "scr", "lnk",
    "pif", "reg", "cpl", "hta", "jar", "app", "command", "sh", "bash", "zsh", "run", "appimage", "desktop", "py", "pl",
];

/// The local-open bridge for ARK pages: opens a file or folder on this
/// computer (a Markdown `file:///` link of a remote ARK). Inside the folders
/// listed in Settings it opens directly; anywhere else it asks first.
#[tauri::command]
pub(crate) async fn open_local_path(app: AppHandle, webview: tauri::Webview, path: String) -> Result<Value, String> {
    let page = webview.url().map_err(|e| e.to_string())?;
    let origin = page.origin().ascii_serialization();
    if !state(&app).granted.lock().unwrap().contains(&origin) {
        return Err("This page may not open local files.".into());
    }
    let raw = path.trim();
    let raw = if raw.to_ascii_lowercase().starts_with("file:") {
        Url::parse(raw).ok().and_then(|u| u.to_file_path().ok()).ok_or("Not a local file link")?
    } else {
        PathBuf::from(raw)
    };
    if !raw.is_absolute() {
        return Err("Only absolute paths can be opened.".into());
    }
    let target = raw.canonicalize().map_err(|_| "Path does not exist on this computer".to_string())?;
    let roots: Vec<PathBuf> = state(&app)
        .settings
        .lock()
        .unwrap()
        .local_open_roots
        .iter()
        .filter_map(|r| PathBuf::from(r).canonicalize().ok())
        .collect();
    let inside = roots.iter().any(|r| target.starts_with(r));
    if !inside {
        let shown = target.to_string_lossy().trim_start_matches(r"\\?\").to_string();
        let answer = app
            .dialog()
            .message(format!(
                "{origin} wants to open this on your computer:\n\n{shown}\n\nOpen it? (Folders you trust can be added in ARK Studio settings.)"
            ))
            .title("ARK Studio")
            .kind(MessageDialogKind::Warning)
            .buttons(MessageDialogButtons::OkCancelCustom("Open".into(), "Cancel".into()))
            .blocking_show_with_result();
        let ok = matches!(answer, MessageDialogResult::Ok) || matches!(answer, MessageDialogResult::Custom(ref s) if s == "Open");
        if !ok {
            return Err("Opening was cancelled.".into());
        }
    }
    let ext = target.extension().map(|e| e.to_string_lossy().to_ascii_lowercase()).unwrap_or_default();
    let opener = app.opener();
    if target.is_file() && NEVER_LAUNCH.contains(&ext.as_str()) {
        opener.reveal_item_in_dir(&target).map_err(|e| e.to_string())?;
        return Ok(json!({ "ok": true, "mode": "revealed", "path": target }));
    }
    opener.open_path(target.to_string_lossy(), None::<&str>).map_err(|e| e.to_string())?;
    Ok(json!({ "ok": true, "mode": "desktop", "path": target }))
}

/// Largest image the copy bridge accepts (PNG bytes).
pub(crate) const COPY_IMAGE_MAX_BYTES: usize = 64 * 1024 * 1024;

/// The image copy bridge for ARK pages (web/js/image-copy.js): puts a PNG,
/// sent as the raw IPC body, on the system clipboard.  Used when the page may
/// not write images itself (an http:// server is no secure context, or the
/// WebView refuses the async Clipboard API).
#[tauri::command]
pub(crate) fn copy_image_png(request: tauri::ipc::Request<'_>) -> Result<(), String> {
    let tauri::ipc::InvokeBody::Raw(bytes) = request.body() else {
        return Err("Expected PNG bytes.".into());
    };
    if bytes.is_empty() || bytes.len() > COPY_IMAGE_MAX_BYTES {
        return Err("The image is empty or too large to copy.".into());
    }
    let image = tauri::image::Image::from_bytes(bytes).map_err(|e| format!("Not a PNG image: {e}"))?;
    let data = arboard::ImageData {
        width: image.width() as usize,
        height: image.height() as usize,
        bytes: std::borrow::Cow::Borrowed(image.rgba()),
    };
    let mut clipboard = arboard::Clipboard::new().map_err(|e| format!("Clipboard unavailable: {e}"))?;
    clipboard.set_image(data).map_err(|e| format!("Could not copy the image: {e}"))
}

// ---------------------------------------------------------------- location sizes

/// This computer's device id (the X-ARK-Host an agent here sends): ARK
/// pages match it against the devices of a project's setup.
#[tauri::command]
pub(crate) fn device_id(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    measure::device_id()
        .map(|id| json!({ "id": id, "method": "machine-id" }))
        .ok_or_else(|| "This computer has no machine id.".into())
}

// ------------------------------------------------------------ remote worker bridge

pub(crate) fn worker_caller_server(app: &AppHandle, webview: &tauri::Webview) -> Result<String, String> {
    match caller(app, webview) {
        Caller::Remote(url) => Ok(url.origin().ascii_serialization()),
        Caller::Local => sidecar_origin(app).ok_or_else(|| "Local ARK server is not running.".to_string()),
        _ => Err("Only an ARK server page may control this computer's remote bridge.".into()),
    }
}

#[tauri::command]
pub(crate) fn worker_status(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    let server = worker_caller_server(&app, &webview)?;
    let root = settings_snapshot(&app).local_root;
    state(&app).worker_bridge.status(&server, &root)
}

#[tauri::command]
pub(crate) fn worker_start(
    app: AppHandle,
    webview: tauri::Webview,
    dir: Option<String>,
    dirs: Option<Vec<String>>,
    add_dir: Option<String>,
    remove_dir: Option<String>,
    token: Option<String>,
    name: Option<String>,
    worker_id: Option<String>,
    allow_access: Option<bool>,
    allow_unrestricted_fs: Option<bool>,
    allow_exec: Option<bool>,
) -> Result<Value, String> {
    let server = worker_caller_server(&app, &webview)?;
    let root = settings_snapshot(&app).local_root;
    state(&app).worker_bridge.start(
        &server,
        &root,
        worker_bridge::StartOptions {
            dir,
            dirs,
            add_dir,
            remove_dir,
            token: token.unwrap_or_default(),
            name,
            worker_id,
            allow_access: allow_access.unwrap_or(false),
            allow_unrestricted_fs,
            allow_exec,
        },
    )
}

#[tauri::command]
pub(crate) fn worker_stop(app: AppHandle, webview: tauri::Webview) -> Result<Value, String> {
    let server = worker_caller_server(&app, &webview)?;
    let root = settings_snapshot(&app).local_root;
    state(&app).worker_bridge.stop(&server, &root)
}

#[tauri::command]
pub(crate) async fn worker_pick_dir(app: AppHandle, webview: tauri::Webview, current: Option<String>) -> Result<Option<String>, String> {
    let _ = worker_caller_server(&app, &webview)?;
    let mut dialog = app
        .dialog()
        .file()
        .set_title(if system_zh() { "选择允许智能体访问的本地目录" } else { "Choose local folder for agent access" });
    if let Some(start) = picker_start(current.as_deref(), &paths::default_root()) {
        dialog = dialog.set_directory(start);
    }
    Ok(dialog
        .blocking_pick_folder()
        .and_then(|p| p.into_path().ok())
        .map(|p| p.to_string_lossy().to_string()))
}

pub(crate) static MEASURING: AtomicBool = AtomicBool::new(false);

/// Sizes of this computer's registered resource paths (measure.rs): one
/// call at a time, at most measure::MAX_PATHS paths, sizes and counts only.
#[tauri::command]
pub(crate) async fn measure_paths(app: AppHandle, webview: tauri::Webview, paths: Vec<String>) -> Result<Vec<measure::Stat>, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    if paths.len() > measure::MAX_PATHS {
        return Err(format!("At most {} paths per call.", measure::MAX_PATHS));
    }
    if MEASURING.swap(true, Ordering::SeqCst) {
        return Err("A measurement is already running.".into());
    }
    let result = tauri::async_runtime::spawn_blocking(move || measure::measure_all(paths)).await;
    MEASURING.store(false, Ordering::SeqCst);
    result.map_err(|e| e.to_string())
}

// ---------------------------------------------------------------- remote open

/// "Open SSH terminal" (remote_open.rs): a terminal window running ssh to
/// the device, in the location's folder. Parts only, checked there.
#[tauri::command]
pub(crate) fn open_ssh_terminal(app: AppHandle, webview: tauri::Webview, target: remote_open::SshTarget, path: Option<String>) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let args = remote_open::ssh_args(&target, path.as_deref())?;
    let script = remote_open::script_path();
    let launch = remote_open::terminal_launch(remote_open::Os::current(), &args, &remote_open::find_program, &script)?;
    remote_open::spawn(&launch, &script)
}

/// "Open in terminal" for a location on this computer: a terminal window in
/// that folder (a file opens in its folder). Absolute, existing paths only.
#[tauri::command]
pub(crate) fn open_local_terminal(app: AppHandle, webview: tauri::Webview, path: String) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let raw = PathBuf::from(path.trim());
    if !raw.is_absolute() {
        return Err("Only absolute paths can be opened.".into());
    }
    let target = raw.canonicalize().map_err(|_| "Path does not exist on this computer".to_string())?;
    let dir = if target.is_dir() { target } else { target.parent().map(Path::to_path_buf).ok_or("No folder.")? };
    // canonicalize gives \\?\C:\... on Windows; terminals want the plain form.
    let plain = PathBuf::from(dir.to_string_lossy().trim_start_matches(r"\\?\").to_string());
    let launch = remote_open::local_terminal_launch(remote_open::Os::current(), &plain, &remote_open::find_program)?;
    remote_open::spawn(&launch, &remote_open::script_path())
}

/// Which of `names` are Host aliases (or HostNames) in ~/.ssh/config.
#[tauri::command]
pub(crate) fn ssh_config_match(app: AppHandle, webview: tauri::Webview, names: Vec<String>) -> Result<Vec<remote_open::ConfigMatch>, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let hosts = remote_open::parse_ssh_config(&remote_open::read_user_config());
    Ok(remote_open::match_config(&hosts, &names))
}

/// Adds or updates `Host ark-<name>` in the ARK block of ~/.ssh/config
/// (remote_open.rs upsert_managed), so VS Code Remote-SSH and ssh use the
/// key, port and user. The person confirms each change in a native dialog
/// that shows the entry. Returns {alias, changed}.
#[tauri::command]
pub(crate) async fn ssh_config_ensure(app: AppHandle, webview: tauri::Webview, entry: remote_open::ManagedHost) -> Result<Value, String> {
    let origin = match caller(&app, &webview) {
        Caller::Other => return Err("Not an ARK page of ARK Studio.".into()),
        Caller::Remote(u) => u.origin().ascii_serialization(),
        _ => "ARK Studio".to_string(),
    };
    // Key login: the key file must exist. Password login writes no key.
    let key = entry.identity_file.as_deref().map(str::trim).filter(|k| !k.is_empty());
    if let Some(k) = key.filter(|_| !remote_open::password_auth(entry.auth.as_deref())) {
        let expanded = match k.strip_prefix("~/") {
            Some(rest) => remote_open::user_ssh_dir().and_then(|d| d.parent().map(|h| h.join(rest))),
            None => Some(PathBuf::from(k)),
        };
        if !expanded.is_some_and(|p| p.is_file()) {
            return Err(format!("Key file not found: {k}"));
        }
    }
    let dir = remote_open::user_ssh_dir().ok_or("No home folder.")?;
    let config = dir.join("config");
    let text = match std::fs::read(&config) {
        Ok(b) if b.len() > 1 << 20 => return Err("~/.ssh/config is too large.".into()),
        Ok(b) => String::from_utf8(b).map_err(|_| "~/.ssh/config is not UTF-8 text.".to_string())?,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => String::new(),
        Err(e) => return Err(format!("Could not read ~/.ssh/config: {e}")),
    };
    let Some(updated) = remote_open::upsert_managed(&text, &entry)? else {
        return Ok(json!({ "alias": entry.alias, "changed": false }));
    };
    let shown = remote_open::managed_entry(&entry)?;
    let zh = system_zh();
    let message = if zh {
        format!("{origin} 想在 {} 中添加或更新这个 SSH 条目（位于 ARK Studio 标记的区块内，其他内容不变）：\n\n{shown}", config.display())
    } else {
        format!("{origin} wants to add or update this SSH entry in {} (inside the ARK Studio block; nothing else changes):\n\n{shown}", config.display())
    };
    let (ok_label, cancel_label) = if zh { ("写入", "取消") } else { ("Write", "Cancel") };
    let answer = app
        .dialog()
        .message(message)
        .title("ARK Studio")
        .kind(MessageDialogKind::Info)
        .buttons(MessageDialogButtons::OkCancelCustom(ok_label.into(), cancel_label.into()))
        .blocking_show_with_result();
    let ok = matches!(answer, MessageDialogResult::Ok) || matches!(answer, MessageDialogResult::Custom(ref s) if s == ok_label);
    if !ok {
        return Err(if zh { "已取消，未修改 SSH 配置。".into() } else { "Cancelled; the SSH config was not changed.".into() });
    }
    remote_open::write_config(&config, &updated)?;
    Ok(json!({ "alias": entry.alias, "changed": true }))
}

/// Private key files in ~/.ssh (paths only).
#[tauri::command]
pub(crate) fn ssh_key_candidates(app: AppHandle, webview: tauri::Webview) -> Result<Vec<String>, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    Ok(remote_open::user_ssh_dir().map(|d| remote_open::key_candidates(&d)).unwrap_or_default())
}

/// A file picker for the SSH key (starts in ~/.ssh); the chosen path only.
#[tauri::command]
pub(crate) async fn choose_ssh_key(app: AppHandle, webview: tauri::Webview) -> Result<Option<String>, String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let mut dialog = app.dialog().file().set_title(if system_zh() { "选择 SSH 私钥文件" } else { "Choose the SSH private key" });
    if let Some(dir) = remote_open::user_ssh_dir().filter(|d| d.is_dir()) {
        dialog = dialog.set_directory(dir);
    }
    Ok(dialog.blocking_pick_file().and_then(|p| p.into_path().ok()).map(|p| p.to_string_lossy().to_string()))
}

/// Opens a VS Code / Cursor folder link (vscode://file/..., vscode://vscode-remote/ssh-remote+...).
#[tauri::command]
pub(crate) fn open_editor_url(app: AppHandle, webview: tauri::Webview, url: String) -> Result<(), String> {
    if matches!(caller(&app, &webview), Caller::Other) {
        return Err("Not an ARK page of ARK Studio.".into());
    }
    let target = remote_open::check_editor_url(&url)?;
    app.opener().open_url(target, None::<&str>).map_err(|e| format!("Could not open the editor: {e}"))
}

