// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Managed `ark-server worker` bridge for zero-command remote PC attachment
//! (T-0247 / D-0104, multi-directory support T-0260).
//!
//! When a user selects "Attach this computer" or enables "Allow agents to
//! connect to this device" from an ARK server page inside ARK Studio Desktop,
//! this module spawns the already-bundled `ark-server` binary in `worker` mode
//! (`ark-server worker --server <origin> --dir <dir> --name <host> --id <id>`)
//! with `ARK_TOKEN` passed via environment variable (never argv).
//!
//! Multiple local folders may be exposed simultaneously for the same server:
//! index 0 keeps the stable base `worker_id` (e.g. `pc-<device12>`) so existing
//! sessions keep working, while additional folders derive deterministic worker
//! IDs (`<base_id>-<hash6>`) from their normalized path.
//!
//! Persistent profiles (`allowAccess: true`) are stored atomically in
//! `<data>/private/worker-bridge.json` (mode 0600 on Unix) and auto-started
//! whenever ARK Studio Desktop launches so other devices (phone, browser,
//! another laptop) can launch sessions targeting this computer at any time.

use std::collections::{BTreeMap, HashSet};
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Mutex;

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

use crate::measure;
use crate::paths;
use crate::settings::normalize_remote;
use crate::sidecar;

#[derive(Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct WorkerProfile {
    pub server: String,
    pub token: String,
    /// Legacy primary directory kept in sync with `dirs[0]` for backward compatibility.
    pub dir: String,
    /// Multi-directory list exposed to this server (T-0260).
    pub dirs: Vec<String>,
    pub name: String,
    pub worker_id: String,
    pub allow_access: bool,
    pub allow_exec: bool,
}

impl WorkerProfile {
    /// Returns the normalized, deduplicated directory list.
    /// Automatically migrates legacy single-`dir` profiles when `dirs` is empty.
    pub fn effective_dirs(&self) -> Vec<String> {
        let mut out = dedup_dirs(&self.dirs);
        if out.is_empty() {
            let legacy = normalize_dir_str(&self.dir);
            if !legacy.is_empty() {
                out.push(legacy);
            }
        }
        out
    }
}

impl std::fmt::Debug for WorkerProfile {
    // Never log the token.
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("WorkerProfile")
            .field("server", &self.server)
            .field("dir", &self.dir)
            .field("dirs", &self.dirs)
            .field("name", &self.name)
            .field("worker_id", &self.worker_id)
            .field("allow_access", &self.allow_access)
            .field("allow_exec", &self.allow_exec)
            .finish_non_exhaustive()
    }
}

#[derive(Clone, Debug, Default)]
pub struct StartOptions {
    pub dir: Option<String>,
    pub dirs: Option<Vec<String>>,
    pub add_dir: Option<String>,
    pub remove_dir: Option<String>,
    pub token: String,
    pub name: Option<String>,
    pub worker_id: Option<String>,
    pub allow_access: bool,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Store {
    servers: BTreeMap<String, WorkerProfile>,
}

struct RunningWorker {
    child: Child,
    dir: String,
    name: String,
    worker_id: String,
}

#[derive(Default)]
struct Inner {
    /// server_key -> worker_id -> RunningWorker
    running: BTreeMap<String, BTreeMap<String, RunningWorker>>,
    store: Store,
    loaded: bool,
}

#[derive(Default)]
pub struct WorkerManager {
    inner: Mutex<Inner>,
}

fn config_file() -> PathBuf {
    paths::private_dir().join("worker-bridge.json")
}

fn worker_log_file() -> Option<File> {
    let _ = paths::ensure_private_dir(&paths::logs_dir());
    let path = paths::logs_dir().join("ark-worker.log");
    let mut opts = OpenOptions::new();
    opts.create(true).append(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.mode(0o600);
    }
    opts.open(path).ok()
}

fn canonical_server(raw: &str) -> Result<String, String> {
    let u = normalize_remote(raw).map_err(|e| format!("Invalid server URL: {e}"))?;
    Ok(u.as_str().trim_end_matches('/').to_string())
}

fn normalize_dir_str(raw: &str) -> String {
    let mut s = raw.trim().to_string();
    while s.len() > 1 && (s.ends_with('/') || s.ends_with('\\')) {
        // Keep Windows drive roots like "C:\" or "C:/".
        if s.len() == 3 && s.as_bytes()[1] == b':' {
            break;
        }
        s.pop();
    }
    s
}

fn is_windows_path(s: &str) -> bool {
    let b = s.as_bytes();
    (b.len() >= 2 && b[0].is_ascii_alphabetic() && b[1] == b':') || s.starts_with("\\\\")
}

fn dir_key(raw: &str) -> String {
    let norm = normalize_dir_str(raw);
    if cfg!(windows) || is_windows_path(&norm) {
        norm.replace('/', "\\").to_lowercase()
    } else {
        norm
    }
}

fn dedup_dirs(raw_dirs: &[String]) -> Vec<String> {
    let mut out = Vec::new();
    let mut seen = HashSet::new();
    for d in raw_dirs {
        let norm = normalize_dir_str(d);
        if norm.is_empty() {
            continue;
        }
        if seen.insert(dir_key(&norm)) {
            out.push(norm);
        }
    }
    out
}

fn fnv1a64(bytes: &[u8]) -> u64 {
    let mut hash: u64 = 0xcbf29ce484222325;
    for &b in bytes {
        hash ^= b as u64;
        hash = hash.wrapping_mul(0x100000001b3);
    }
    hash
}

/// Derives a deterministic, URL-safe worker ID for an additional directory
/// from the device's base worker ID and normalized path.
pub fn derive_dir_worker_id(base_id: &str, dir: &str) -> String {
    let clean_base: String = base_id
        .trim()
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '-' })
        .collect();
    let clean_base = clean_base.trim_matches('-');
    let prefix = if clean_base.is_empty() { "pc-local" } else { clean_base };
    let key = dir_key(dir);
    let hex = format!("{:016x}", fnv1a64(key.as_bytes()));
    format!("{prefix}-{}", &hex[..6])
}

fn worker_id_for_index(base_id: &str, dir: &str, index: usize) -> String {
    if index == 0 {
        base_id.to_string()
    } else {
        derive_dir_worker_id(base_id, dir)
    }
}

fn compute_target_dirs(
    existing_dirs: &[String],
    dirs_opt: Option<Vec<String>>,
    dir_opt: Option<String>,
    add_dir_opt: Option<String>,
    remove_dir_opt: Option<String>,
    fallback_dir: &str,
) -> Vec<String> {
    let mut out = if let Some(list) = dirs_opt {
        dedup_dirs(&list)
    } else if add_dir_opt.is_some() || remove_dir_opt.is_some() {
        let mut base = dedup_dirs(existing_dirs);
        if base.is_empty() {
            if let Some(d) = dir_opt.as_deref().map(normalize_dir_str).filter(|s| !s.is_empty()) {
                base.push(d);
            }
        }
        base
    } else if let Some(d) = dir_opt.as_deref().map(normalize_dir_str).filter(|s| !s.is_empty()) {
        vec![d]
    } else {
        let mut base = dedup_dirs(existing_dirs);
        if base.is_empty() {
            let fb = normalize_dir_str(fallback_dir);
            if !fb.is_empty() {
                base.push(fb);
            }
        }
        base
    };

    if let Some(rm) = remove_dir_opt.as_deref().map(normalize_dir_str).filter(|s| !s.is_empty()) {
        let rm_key = dir_key(&rm);
        out.retain(|d| dir_key(d) != rm_key);
    }

    if let Some(add) = add_dir_opt.as_deref().map(normalize_dir_str).filter(|s| !s.is_empty()) {
        let add_key = dir_key(&add);
        if !out.iter().any(|d| dir_key(d) == add_key) {
            out.push(add);
        }
    }

    dedup_dirs(&out)
}

fn default_hostname() -> String {
    for key in ["COMPUTERNAME", "HOSTNAME"] {
        if let Ok(v) = std::env::var(key) {
            let trimmed = v.trim();
            if !trimmed.is_empty() {
                return trimmed.to_string();
            }
        }
    }
    #[cfg(unix)]
    {
        if let Ok(v) = std::fs::read_to_string("/etc/hostname") {
            let trimmed = v.trim();
            if !trimmed.is_empty() {
                return trimmed.to_string();
            }
        }
    }
    "MyComputer".to_string()
}

fn default_worker_id() -> String {
    if let Some(id) = measure::device_id() {
        let short: String = id.chars().filter(|c| c.is_ascii_alphanumeric()).take(12).collect();
        if !short.is_empty() {
            return format!("pc-{short}");
        }
    }
    let clean: String = default_hostname()
        .to_lowercase()
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '-' })
        .take(20)
        .collect();
    if clean.is_empty() {
        "pc-local".to_string()
    } else {
        format!("pc-{clean}")
    }
}

fn default_dir(fallback_root: &str) -> String {
    let trimmed = fallback_root.trim();
    if !trimmed.is_empty() && Path::new(trimmed).is_dir() {
        return trimmed.to_string();
    }
    paths::default_root().to_string_lossy().to_string()
}

impl Store {
    fn load_from(path: &Path) -> Store {
        std::fs::read(path)
            .ok()
            .and_then(|raw| serde_json::from_slice(&raw).ok())
            .unwrap_or_default()
    }

    fn save_to(&self, path: &Path) -> Result<(), String> {
        if let Some(parent) = path.parent() {
            paths::ensure_private_dir(parent).map_err(|e| e.to_string())?;
        }
        let tmp = path.with_extension("json.tmp");
        let body = serde_json::to_vec_pretty(self).map_err(|e| e.to_string())?;
        {
            let mut opts = OpenOptions::new();
            opts.create(true).write(true).truncate(true);
            #[cfg(unix)]
            {
                use std::os::unix::fs::OpenOptionsExt;
                opts.mode(0o600);
            }
            let mut f = opts.open(&tmp).map_err(|e| format!("Cannot write {}: {e}", tmp.display()))?;
            f.write_all(&body).map_err(|e| e.to_string())?;
            let _ = f.sync_all();
        }
        std::fs::rename(&tmp, path).map_err(|e| format!("Cannot save {}: {e}", path.display()))
    }
}

fn ensure_loaded(inner: &mut Inner) {
    if !inner.loaded {
        inner.store = Store::load_from(&config_file());
        inner.loaded = true;
    }
}

fn prune_exited(inner: &mut Inner) {
    let mut empty_servers = Vec::new();
    for (srv_key, workers) in inner.running.iter_mut() {
        let mut dead = Vec::new();
        for (wid, rw) in workers.iter_mut() {
            if let Ok(Some(_)) = rw.child.try_wait() {
                dead.push(wid.clone());
            }
        }
        for wid in dead {
            workers.remove(&wid);
        }
        if workers.is_empty() {
            empty_servers.push(srv_key.clone());
        }
    }
    for srv_key in empty_servers {
        inner.running.remove(&srv_key);
    }
}

fn spawn_worker_entry(
    server: &str,
    token: &str,
    dir: &str,
    name: &str,
    worker_id: &str,
    allow_exec: bool,
) -> Result<RunningWorker, String> {
    let exe = sidecar::server_exe()?;
    let dir_path = Path::new(dir);
    if !dir_path.is_dir() {
        return Err(format!("Workspace folder does not exist: {dir}"));
    }
    let mut cmd = Command::new(exe);
    cmd.args([
        "worker",
        "--server",
        server,
        "--dir",
        dir,
        "--name",
        name,
        "--id",
        worker_id,
    ]);
    if !allow_exec {
        cmd.arg("--no-exec");
    }
    if !token.is_empty() {
        // Keep token out of argv so local process listings cannot read it.
        cmd.env("ARK_TOKEN", token);
    }
    cmd.stdin(Stdio::null());
    if let Some(log) = worker_log_file() {
        if let Ok(err_log) = log.try_clone() {
            cmd.stdout(Stdio::from(log));
            cmd.stderr(Stdio::from(err_log));
        } else {
            cmd.stdout(Stdio::null());
            cmd.stderr(Stdio::null());
        }
    } else {
        cmd.stdout(Stdio::null());
        cmd.stderr(Stdio::null());
    }
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW
    }
    let child = cmd.spawn().map_err(|e| format!("Could not start ark-server worker: {e}"))?;
    Ok(RunningWorker {
        child,
        dir: dir.to_string(),
        name: name.to_string(),
        worker_id: worker_id.to_string(),
    })
}

fn kill_running(mut rw: RunningWorker) {
    let _ = rw.child.kill();
    let _ = rw.child.wait();
}

fn build_status_json(
    key: &str,
    prof: Option<&WorkerProfile>,
    run_map: Option<&BTreeMap<String, RunningWorker>>,
    fallback_root: &str,
) -> Value {
    let def_dir = default_dir(fallback_root);
    let hostname = default_hostname();
    let name = run_map
        .and_then(|m| m.values().next().map(|r| r.name.clone()))
        .filter(|s| !s.is_empty())
        .or_else(|| prof.map(|p| p.name.clone()).filter(|s| !s.is_empty()))
        .unwrap_or_else(|| hostname.clone());
    let base_worker_id = prof
        .map(|p| p.worker_id.clone())
        .filter(|s| !s.is_empty())
        .or_else(|| {
            run_map
                .and_then(|m| m.values().next().map(|r| r.worker_id.clone()))
                .filter(|s| !s.is_empty())
        })
        .unwrap_or_else(default_worker_id);

    let dirs: Vec<String> = if let Some(p) = prof {
        let mut d = p.effective_dirs();
        if let Some(m) = run_map {
            for rw in m.values() {
                let norm = normalize_dir_str(&rw.dir);
                if !norm.is_empty() && !d.iter().any(|x| dir_key(x) == dir_key(&norm)) {
                    d.push(norm);
                }
            }
        }
        d
    } else if let Some(m) = run_map {
        dedup_dirs(&m.values().map(|r| r.dir.clone()).collect::<Vec<_>>())
    } else if !def_dir.is_empty() {
        vec![normalize_dir_str(&def_dir)]
    } else {
        Vec::new()
    };

    let entries: Vec<Value> = dirs
        .iter()
        .enumerate()
        .map(|(idx, d)| {
            let wid = worker_id_for_index(&base_worker_id, d, idx);
            let is_running = run_map.is_some_and(|m| m.contains_key(&wid));
            json!({
                "dir": d,
                "workerId": wid,
                "running": is_running,
            })
        })
        .collect();

    let any_running = run_map.is_some_and(|m| !m.is_empty());
    let primary_dir = dirs.first().cloned().unwrap_or_default();

    json!({
        "supported": true,
        "server": key,
        "running": any_running,
        "allowAccess": prof.map(|p| p.allow_access).unwrap_or(false),
        "dir": primary_dir,
        "dirs": dirs,
        "entries": entries,
        "defaultDir": def_dir,
        "name": name,
        "workerId": base_worker_id,
        "hostname": hostname,
    })
}

impl WorkerManager {
    /// Starts all persisted workers (across all configured directories) that have
    /// `allow_access: true`. Called once at ARK Studio Desktop startup so other
    /// devices can immediately connect to this computer.
    pub fn auto_start_saved(&self) {
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);
        let to_start: Vec<(String, WorkerProfile)> = inner
            .store
            .servers
            .iter()
            .filter(|(_, p)| p.allow_access && !p.server.is_empty())
            .map(|(k, p)| (k.clone(), p.clone()))
            .collect();
        for (k, profile) in to_start {
            let dirs = profile.effective_dirs();
            if dirs.is_empty() {
                continue;
            }
            let base_id = if profile.worker_id.trim().is_empty() {
                default_worker_id()
            } else {
                profile.worker_id.clone()
            };
            let name = if profile.name.trim().is_empty() {
                default_hostname()
            } else {
                profile.name.clone()
            };
            for (idx, dir) in dirs.iter().enumerate() {
                let wid = worker_id_for_index(&base_id, dir, idx);
                let already = inner.running.get(&k).is_some_and(|m| m.contains_key(&wid));
                if already {
                    continue;
                }
                if let Ok(rw) = spawn_worker_entry(
                    &profile.server,
                    &profile.token,
                    dir,
                    &name,
                    &wid,
                    profile.allow_exec,
                ) {
                    inner.running.entry(k.clone()).or_default().insert(wid, rw);
                }
            }
        }
    }

    /// Returns live worker status for `server_raw` (canonicalized origin).
    pub fn status(&self, server_raw: &str, fallback_root: &str) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);
        let inner_ref = &*inner;
        Ok(build_status_json(
            &key,
            inner_ref.store.servers.get(&key),
            inner_ref.running.get(&key),
            fallback_root,
        ))
    }

    /// Starts or incrementally reconciles bundled `ark-server worker` processes
    /// targeting `server_raw`. Unaffected running directories are never restarted.
    /// When `allow_access` is true, persists the profile so it auto-connects on
    /// future app launches and stays reachable from other devices.
    pub fn start(
        &self,
        server_raw: &str,
        fallback_root: &str,
        opts: StartOptions,
    ) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);

        let existing = inner.store.servers.get(&key).cloned();
        let existing_dirs = existing
            .as_ref()
            .map(WorkerProfile::effective_dirs)
            .unwrap_or_default();
        let def_dir = default_dir(fallback_root);

        let name = opts
            .name
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .or_else(|| existing.as_ref().map(|p| p.name.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_hostname);
        let base_worker_id = opts
            .worker_id
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .or_else(|| existing.as_ref().map(|p| p.worker_id.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_worker_id);
        let eff_token = if !opts.token.trim().is_empty() {
            opts.token.trim().to_string()
        } else {
            existing.as_ref().map(|p| p.token.clone()).unwrap_or_default()
        };

        let target_dirs = compute_target_dirs(
            &existing_dirs,
            opts.dirs,
            opts.dir,
            opts.add_dir,
            opts.remove_dir,
            &def_dir,
        );

        // Removing the last directory stops all workers for this server cleanly.
        if target_dirs.is_empty() {
            if let Some(old_map) = inner.running.remove(&key) {
                for rw in old_map.into_values() {
                    kill_running(rw);
                }
            }
            let stored = WorkerProfile {
                server: key.clone(),
                token: String::new(),
                dir: String::new(),
                dirs: Vec::new(),
                name,
                worker_id: base_worker_id,
                allow_access: false,
                allow_exec: true,
            };
            inner.store.servers.insert(key.clone(), stored);
            let _ = inner.store.save_to(&config_file());
            let inner_ref = &*inner;
            return Ok(build_status_json(
                &key,
                inner_ref.store.servers.get(&key),
                inner_ref.running.get(&key),
                fallback_root,
            ));
        }

        let desired: Vec<(String, String)> = target_dirs
            .iter()
            .enumerate()
            .map(|(idx, d)| (worker_id_for_index(&base_worker_id, d, idx), d.clone()))
            .collect();

        // Validate every directory that needs spawning before killing existing workers.
        for (wid, dir) in &desired {
            let already_ok = inner
                .running
                .get(&key)
                .and_then(|m| m.get(wid))
                .is_some_and(|rw| {
                    dir_key(&rw.dir) == dir_key(dir) && rw.name == name && rw.worker_id == *wid
                });
            if !already_ok && !Path::new(dir).is_dir() {
                return Err(format!("Workspace folder does not exist: {dir}"));
            }
        }

        // Incremental diff: kill ONLY removed or changed workers.
        let desired_map: BTreeMap<String, String> = desired.iter().cloned().collect();
        let mut to_kill = Vec::new();
        if let Some(srv_map) = inner.running.get_mut(&key) {
            let stale_ids: Vec<String> = srv_map
                .iter()
                .filter(|(wid, rw)| match desired_map.get(*wid) {
                    Some(target_dir) => {
                        dir_key(&rw.dir) != dir_key(target_dir)
                            || rw.name != name
                            || rw.worker_id != **wid
                    }
                    None => true,
                })
                .map(|(wid, _)| wid.clone())
                .collect();
            for wid in stale_ids {
                if let Some(old) = srv_map.remove(&wid) {
                    to_kill.push(old);
                }
            }
        }
        for old in to_kill {
            kill_running(old);
        }

        // Spawn ONLY newly added or not-yet-running workers.
        for (wid, dir) in &desired {
            let already_running = inner
                .running
                .get(&key)
                .is_some_and(|m| m.contains_key(wid));
            if !already_running {
                let rw = spawn_worker_entry(&key, &eff_token, dir, &name, wid, true)?;
                inner
                    .running
                    .entry(key.clone())
                    .or_default()
                    .insert(wid.clone(), rw);
            }
        }

        // Persist dir/dirs/name/worker_id always; keep token only when allow_access is on.
        let stored = WorkerProfile {
            server: key.clone(),
            token: if opts.allow_access {
                eff_token
            } else {
                String::new()
            },
            dir: target_dirs.first().cloned().unwrap_or_default(),
            dirs: target_dirs,
            name,
            worker_id: base_worker_id,
            allow_access: opts.allow_access,
            allow_exec: true,
        };
        inner.store.servers.insert(key.clone(), stored);
        let _ = inner.store.save_to(&config_file());

        let inner_ref = &*inner;
        Ok(build_status_json(
            &key,
            inner_ref.store.servers.get(&key),
            inner_ref.running.get(&key),
            fallback_root,
        ))
    }

    /// Stops all running workers for `server_raw` and disables `allow_access`.
    pub fn stop(&self, server_raw: &str, fallback_root: &str) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        if let Some(old_map) = inner.running.remove(&key) {
            for rw in old_map.into_values() {
                kill_running(rw);
            }
        }
        if let Some(prof) = inner.store.servers.get_mut(&key) {
            prof.allow_access = false;
            prof.token.clear();
            let _ = inner.store.save_to(&config_file());
        }
        drop(inner);
        self.status(server_raw, fallback_root)
    }

    /// Stops all managed worker child processes on app exit.
    pub fn stop_all(&self) {
        let mut inner = self.inner.lock().unwrap();
        let all: Vec<RunningWorker> = std::mem::take(&mut inner.running)
            .into_values()
            .flat_map(|m| m.into_values())
            .collect();
        drop(inner);
        for rw in all {
            kill_running(rw);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn debug_hides_worker_token() {
        let p = WorkerProfile {
            server: "https://ark.example.com".into(),
            token: "arka_super_secret_token".into(),
            dir: "/tmp".into(),
            dirs: vec!["/tmp".into(), "/var/tmp".into()],
            name: "laptop".into(),
            worker_id: "pc-123".into(),
            allow_access: true,
            allow_exec: true,
        };
        let dbg = format!("{p:?}");
        assert!(!dbg.contains("arka_super_secret_token"));
        assert!(dbg.contains("laptop"));
        assert!(dbg.contains("/var/tmp"));
    }

    #[test]
    fn legacy_single_dir_migrates_to_effective_dirs() {
        let legacy_json = r#"{
            "servers": {
                "https://ark.example.com": {
                    "server": "https://ark.example.com",
                    "token": "arka_tok",
                    "dir": "/legacy/work/",
                    "name": "devbox",
                    "workerId": "pc-abc",
                    "allowAccess": true,
                    "allowExec": true
                }
            }
        }"#;
        let parsed: Store = serde_json::from_str(legacy_json).unwrap();
        let prof = parsed.servers.get("https://ark.example.com").unwrap();
        assert!(prof.dirs.is_empty());
        assert_eq!(prof.effective_dirs(), vec!["/legacy/work".to_string()]);
    }

    #[test]
    fn dedup_dirs_handles_trailing_slashes_and_windows_case() {
        let unix_dedup = dedup_dirs(&[
            "/srv/a/proj/".into(),
            "/srv/a/proj".into(),
            "/srv/a/Proj".into(),
            "/".into(),
        ]);
        if cfg!(windows) {
            assert_eq!(unix_dedup, vec!["/srv/a/proj", "/"]);
        } else {
            assert_eq!(unix_dedup, vec!["/srv/a/proj", "/srv/a/Proj", "/"]);
        }

        let win_dedup = dedup_dirs(&[
            "E:\\repo\\".into(),
            "e:/repo".into(),
            "C:\\".into(),
            "c:/".into(),
        ]);
        assert_eq!(win_dedup, vec!["E:\\repo", "C:\\"]);
    }

    #[test]
    fn derive_dir_worker_id_is_deterministic_and_sanitized() {
        let id1 = derive_dir_worker_id("pc-abc123", "E:\\repo\\");
        let id2 = derive_dir_worker_id("pc-abc123", "e:/repo");
        let id3 = derive_dir_worker_id("pc-abc123", "D:\\ark");
        assert_eq!(id1, id2);
        assert_ne!(id1, id3);
        assert!(id1.starts_with("pc-abc123-"));
        assert_eq!(id1.len(), "pc-abc123-".len() + 6);
        assert!(id1.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_'));

        // Primary dir (index 0) preserves base ID; secondary dir uses derived ID.
        assert_eq!(worker_id_for_index("pc-abc123", "/a", 0), "pc-abc123");
        assert_eq!(worker_id_for_index("pc-abc123", "/b", 1), derive_dir_worker_id("pc-abc123", "/b"));
    }

    #[test]
    fn compute_target_dirs_supports_add_remove_and_legacy_dir() {
        let existing = vec!["/a".to_string(), "/b".to_string()];

        // Add new dir without dropping existing ones.
        let added = compute_target_dirs(&existing, None, None, Some("/c/".into()), None, "/fb");
        assert_eq!(added, vec!["/a", "/b", "/c"]);

        // Adding duplicate dir is a no-op.
        let dup = compute_target_dirs(&existing, None, None, Some("/a/".into()), None, "/fb");
        assert_eq!(dup, vec!["/a", "/b"]);

        // Remove one dir keeps the rest.
        let removed = compute_target_dirs(&existing, None, None, None, Some("/a".into()), "/fb");
        assert_eq!(removed, vec!["/b"]);

        // Removing the last dir returns empty list.
        let emptied = compute_target_dirs(&["/b".into()], None, None, None, Some("/b".into()), "/fb");
        assert!(emptied.is_empty());

        // Explicit dirs list overrides and dedups.
        let replaced = compute_target_dirs(
            &existing,
            Some(vec!["/x/".into(), "/y".into(), "/x".into()]),
            None,
            None,
            None,
            "/fb",
        );
        assert_eq!(replaced, vec!["/x", "/y"]);

        // Empty existing with no args falls back to default dir.
        let fb = compute_target_dirs(&[], None, None, None, None, "/fb/");
        assert_eq!(fb, vec!["/fb"]);
    }

    #[test]
    fn store_roundtrip_preserves_multi_dir_profile() {
        let dir = std::env::temp_dir().join(format!("ark-wb-test-{}", std::process::id()));
        let tmp = dir.join("worker-bridge.json");
        let mut st = Store::default();
        st.servers.insert(
            "https://ark.example.com".into(),
            WorkerProfile {
                server: "https://ark.example.com".into(),
                token: "arka_tok".into(),
                dir: "/work".into(),
                dirs: vec!["/work".into(), "/extra".into()],
                name: "devbox".into(),
                worker_id: "pc-abc".into(),
                allow_access: true,
                allow_exec: true,
            },
        );
        st.save_to(&tmp).unwrap();
        let loaded = Store::load_from(&tmp);
        let _ = std::fs::remove_dir_all(&dir);
        assert_eq!(
            loaded.servers.get("https://ark.example.com"),
            st.servers.get("https://ark.example.com")
        );
    }
}
