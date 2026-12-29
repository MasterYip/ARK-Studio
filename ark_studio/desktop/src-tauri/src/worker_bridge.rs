// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Managed `ark-server worker` bridge for zero-command remote PC attachment
//! (T-0247 / D-0104, multi-directory live hot-update T-1069, explicit
//! default-OFF unrestricted FS toggle T-1068).
//!
//! Spawns a single `ark-server worker` process per server with repeatable
//! `--work-root` flags and `--control-stdin`:
//! - When folders exist: `ModeHybrid` (mirrors `dirs[0]`, serves all `dirs`
//!   as on-demand `WorkRoots`).
//! - When folders are empty and `allow_unrestricted_fs` is `true`:
//!   `ModeDevice` (zero mirror, OS-user-permitted FS).
//! - Folder add/remove and toggle changes push a JSON `config.update` line
//!   over stdin without restarting the process or dropping the WebSocket.
//! - Old `idx >= 1` derived IDs are recorded in `legacy_ids` for seamless
//!   server-side redirection.

use std::collections::{BTreeMap, HashSet};
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::Mutex;

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

use crate::measure;
use crate::paths;
use crate::settings::normalize_remote;
use crate::sidecar;

#[path = "worker_bridge_ipc.rs"]
mod ipc;

#[derive(Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct WorkerProfile {
    pub server: String,
    pub token: String,
    /// Legacy primary directory kept in sync with `dirs[0]` for backward compatibility.
    pub dir: String,
    /// Multi-directory list exposed to this server (T-0260 / T-1069).
    pub dirs: Vec<String>,
    pub name: String,
    pub worker_id: String,
    pub allow_access: bool,
    pub allow_exec: bool,
    /// Explicit opt-in for non-mirrored OS-user-permitted filesystem access (T-1068).
    /// Always defaults to `false`.
    pub allow_unrestricted_fs: bool,
    /// Old derived `<base>-<hash6>` IDs redirected to `worker_id` on the server (T-1069).
    pub legacy_ids: Vec<String>,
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
            .field("allow_unrestricted_fs", &self.allow_unrestricted_fs)
            .field("legacy_ids", &self.legacy_ids)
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
    /// Patch semantics: `None` preserves existing profile value (default `false`).
    pub allow_unrestricted_fs: Option<bool>,
    /// Patch semantics: `None` preserves existing profile value (default `true`).
    pub allow_exec: Option<bool>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Store {
    servers: BTreeMap<String, WorkerProfile>,
}

struct RunningWorker {
    child: Child,
    stdin: Option<ChildStdin>,
    dirs: Vec<String>,
    name: String,
    worker_id: String,
    mode: String,
    allow_exec: bool,
    allow_unrestricted_fs: bool,
    legacy_ids: Vec<String>,
}

#[derive(Default)]
struct Inner {
    /// server_key -> single managed RunningWorker process (T-1069)
    running: BTreeMap<String, RunningWorker>,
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

/// Derives a deterministic, URL-safe legacy worker ID for migration into `legacy_ids`.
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
    let dead: Vec<String> = inner
        .running
        .iter_mut()
        .filter_map(|(k, rw)| match rw.child.try_wait() {
            Ok(Some(_)) => Some(k.clone()),
            _ => None,
        })
        .collect();
    for k in dead {
        inner.running.remove(&k);
    }
}

#[allow(clippy::too_many_arguments)]
fn spawn_worker_process(
    server: &str,
    token: &str,
    dirs: &[String],
    name: &str,
    worker_id: &str,
    allow_exec: bool,
    allow_unrestricted_fs: bool,
    legacy_ids: &[String],
) -> Result<RunningWorker, String> {
    let exe = sidecar::server_exe()?;
    for d in dirs {
        if !Path::new(d).is_dir() {
            return Err(format!("Workspace folder does not exist: {d}"));
        }
    }
    let mode = ipc::choose_worker_mode(dirs, allow_unrestricted_fs)
        .ok_or_else(|| "No workspace folders configured and unrestricted FS is off".to_string())?
        .to_string();
    let args = ipc::build_worker_args(
        server,
        name,
        worker_id,
        dirs,
        allow_exec,
        allow_unrestricted_fs,
        legacy_ids,
    )?;
    let mut cmd = Command::new(exe);
    cmd.args(&args);
    if !token.is_empty() {
        cmd.env("ARK_TOKEN", token);
    }
    cmd.stdin(Stdio::piped());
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
        cmd.creation_flags(0x0800_0000);
    }
    let mut child = cmd.spawn().map_err(|e| format!("Could not start ark-server worker: {e}"))?;
    let stdin = child.stdin.take();
    Ok(RunningWorker {
        child,
        stdin,
        dirs: dirs.to_vec(),
        name: name.to_string(),
        worker_id: worker_id.to_string(),
        mode,
        allow_exec,
        allow_unrestricted_fs,
        legacy_ids: legacy_ids.to_vec(),
    })
}

fn send_config_update(rw: &mut RunningWorker, dirs: &[String], allow_unrestricted_fs: bool, allow_exec: bool, legacy_ids: &[String]) -> Result<(), String> {
    let line = ipc::format_config_update_line(dirs, allow_unrestricted_fs, allow_exec, false, legacy_ids);
    let stdin = rw.stdin.as_mut().ok_or_else(|| "worker control stdin unavailable".to_string())?;
    stdin.write_all(line.as_bytes()).map_err(|e| e.to_string())?;
    stdin.flush().map_err(|e| e.to_string())?;
    rw.dirs = dirs.to_vec();
    rw.mode = ipc::choose_worker_mode(dirs, allow_unrestricted_fs).unwrap_or("device").to_string();
    rw.allow_exec = allow_exec;
    rw.allow_unrestricted_fs = allow_unrestricted_fs;
    rw.legacy_ids = legacy_ids.to_vec();
    Ok(())
}

fn kill_running(mut rw: RunningWorker) {
    drop(rw.stdin.take());
    let _ = rw.child.kill();
    let _ = rw.child.wait();
}

fn build_status_json(
    key: &str,
    prof: Option<&WorkerProfile>,
    rw: Option<&RunningWorker>,
    fallback_root: &str,
) -> Value {
    let def_dir = default_dir(fallback_root);
    let hostname = default_hostname();
    let name = rw
        .map(|r| r.name.clone())
        .filter(|s| !s.is_empty())
        .or_else(|| prof.map(|p| p.name.clone()).filter(|s| !s.is_empty()))
        .unwrap_or_else(|| hostname.clone());
    let base_worker_id = prof
        .map(|p| p.worker_id.clone())
        .filter(|s| !s.is_empty())
        .or_else(|| rw.map(|r| r.worker_id.clone()).filter(|s| !s.is_empty()))
        .unwrap_or_else(default_worker_id);
    let allow_exec = rw.map(|r| r.allow_exec).unwrap_or_else(|| ipc::default_allow_exec(prof));
    let allow_unrestricted = rw
        .map(|r| r.allow_unrestricted_fs)
        .unwrap_or_else(|| prof.map(|p| p.allow_unrestricted_fs).unwrap_or(false));
    let legacy_ids = prof.map(|p| p.legacy_ids.clone()).unwrap_or_default();

    let dirs: Vec<String> = if let Some(p) = prof {
        p.effective_dirs()
    } else if let Some(r) = rw {
        r.dirs.clone()
    } else if !def_dir.is_empty() && !allow_unrestricted {
        vec![normalize_dir_str(&def_dir)]
    } else {
        Vec::new()
    };

    let is_running = rw.is_some();
    let entries: Vec<Value> = dirs
        .iter()
        .map(|d| {
            json!({
                "dir": d,
                "workerId": base_worker_id,
                "running": is_running,
            })
        })
        .collect();

    let mode = rw
        .map(|r| r.mode.clone())
        .or_else(|| ipc::choose_worker_mode(&dirs, allow_unrestricted).map(String::from))
        .unwrap_or_default();
    let primary_dir = dirs.first().cloned().unwrap_or_default();

    json!({
        "supported": true,
        "server": key,
        "running": is_running,
        "allowAccess": prof.map(|p| p.allow_access).unwrap_or(false),
        "allowExec": allow_exec,
        "allowUnrestrictedFs": allow_unrestricted,
        "mode": mode,
        "dir": primary_dir,
        "dirs": dirs,
        "entries": entries,
        "legacyIds": legacy_ids,
        "defaultDir": def_dir,
        "name": name,
        "workerId": base_worker_id,
        "hostname": hostname,
    })
}

impl WorkerManager {
    /// Starts persisted single-process workers that have `allow_access: true`.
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
        let mut migrated = false;
        for (k, mut profile) in to_start {
            if inner.running.contains_key(&k) {
                continue;
            }
            let dirs = profile.effective_dirs();
            if ipc::choose_worker_mode(&dirs, profile.allow_unrestricted_fs).is_none() {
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
            let legacy_ids = ipc::collect_legacy_ids(&base_id, &profile.legacy_ids, &dirs);
            if legacy_ids != profile.legacy_ids {
                profile.legacy_ids = legacy_ids.clone();
                if let Some(stored) = inner.store.servers.get_mut(&k) {
                    stored.legacy_ids = legacy_ids.clone();
                    migrated = true;
                }
            }
            if let Ok(rw) = spawn_worker_process(
                &profile.server,
                &profile.token,
                &dirs,
                &name,
                &base_id,
                profile.allow_exec,
                profile.allow_unrestricted_fs,
                &legacy_ids,
            ) {
                inner.running.insert(k, rw);
            }
        }
        if migrated {
            let _ = inner.store.save_to(&config_file());
        }
    }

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

    /// Starts or live hot-updates the single managed `ark-server worker` process
    /// targeting `server_raw` without restarting or dropping the WebSocket.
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
        let eff_allow_exec = opts
            .allow_exec
            .or_else(|| existing.as_ref().map(|p| p.allow_exec))
            .unwrap_or(true);
        let eff_unrestricted = opts
            .allow_unrestricted_fs
            .or_else(|| existing.as_ref().map(|p| p.allow_unrestricted_fs))
            .unwrap_or(false);
        let def_dir = if eff_unrestricted && opts.dirs.is_some() {
            String::new()
        } else {
            default_dir(fallback_root)
        };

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
            if eff_unrestricted { "" } else { &def_dir },
        );
        let existing_legacy = existing
            .as_ref()
            .map(|p| p.legacy_ids.as_slice())
            .unwrap_or(&[]);
        let mut all_dirs_for_legacy = existing_dirs.clone();
        all_dirs_for_legacy.extend(target_dirs.iter().cloned());
        let legacy_ids = ipc::collect_legacy_ids(&base_worker_id, existing_legacy, &all_dirs_for_legacy);

        // Removing the last folder stops the worker unless unrestricted FS is on.
        if ipc::choose_worker_mode(&target_dirs, eff_unrestricted).is_none() {
            if let Some(old) = inner.running.remove(&key) {
                kill_running(old);
            }
            let stored = WorkerProfile {
                server: key.clone(),
                token: String::new(),
                dir: String::new(),
                dirs: Vec::new(),
                name,
                worker_id: base_worker_id,
                allow_access: false,
                allow_exec: eff_allow_exec,
                allow_unrestricted_fs: false,
                legacy_ids,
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

        // Validate every target directory exists before mutating the running worker.
        for d in &target_dirs {
            if !Path::new(d).is_dir() {
                return Err(format!("Workspace folder does not exist: {d}"));
            }
        }

        let mut hot_updated = false;
        if let Some(rw) = inner.running.get_mut(&key) {
            if rw.name == name && rw.worker_id == base_worker_id {
                let unchanged = ipc::same_dirs(&rw.dirs, &target_dirs)
                    && rw.allow_exec == eff_allow_exec
                    && rw.allow_unrestricted_fs == eff_unrestricted
                    && rw.legacy_ids == legacy_ids;
                if unchanged || send_config_update(rw, &target_dirs, eff_unrestricted, eff_allow_exec, &legacy_ids).is_ok() {
                    hot_updated = true;
                }
            }
        }
        if !hot_updated {
            if let Some(old) = inner.running.remove(&key) {
                kill_running(old);
            }
            let rw = spawn_worker_process(
                &key,
                &eff_token,
                &target_dirs,
                &name,
                &base_worker_id,
                eff_allow_exec,
                eff_unrestricted,
                &legacy_ids,
            )?;
            inner.running.insert(key.clone(), rw);
        }

        let stored = WorkerProfile {
            server: key.clone(),
            token: if opts.allow_access { eff_token } else { String::new() },
            dir: target_dirs.first().cloned().unwrap_or_default(),
            dirs: target_dirs,
            name,
            worker_id: base_worker_id,
            allow_access: opts.allow_access,
            allow_exec: eff_allow_exec,
            allow_unrestricted_fs: eff_unrestricted,
            legacy_ids,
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

    /// Stops the running worker for `server_raw` and disables `allow_access`.
    pub fn stop(&self, server_raw: &str, fallback_root: &str) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        if let Some(old) = inner.running.remove(&key) {
            kill_running(old);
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
        let all: Vec<RunningWorker> = std::mem::take(&mut inner.running).into_values().collect();
        drop(inner);
        for rw in all {
            kill_running(rw);
        }
    }
}
