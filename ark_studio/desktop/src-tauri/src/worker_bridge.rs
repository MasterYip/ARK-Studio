//! Managed `ark-server worker` bridge for zero-command remote PC attachment
//! (T-0247 / D-0104).
//!
//! When a user selects "Attach this computer" or enables "Allow agents to
//! connect to this device" from an ARK server page inside ARK Studio Desktop,
//! this module spawns the already-bundled `ark-server` binary in `worker` mode
//! (`ark-server worker --server <origin> --dir <dir> --name <host> --id <id>`)
//! with `ARK_TOKEN` passed via environment variable (never argv).
//!
//! Persistent profiles (`allowAccess: true`) are stored atomically in
//! `<data>/private/worker-bridge.json` (mode 0600 on Unix) and auto-started
//! whenever ARK Studio Desktop launches so other devices (phone, browser,
//! another laptop) can launch sessions targeting this computer at any time.

use std::collections::BTreeMap;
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
    pub dir: String,
    pub name: String,
    pub worker_id: String,
    pub allow_access: bool,
    pub allow_exec: bool,
}

impl std::fmt::Debug for WorkerProfile {
    // Never log the token.
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("WorkerProfile")
            .field("server", &self.server)
            .field("dir", &self.dir)
            .field("name", &self.name)
            .field("worker_id", &self.worker_id)
            .field("allow_access", &self.allow_access)
            .field("allow_exec", &self.allow_exec)
            .finish_non_exhaustive()
    }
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
    let mut dead = Vec::new();
    for (k, rw) in inner.running.iter_mut() {
        if let Ok(Some(_)) = rw.child.try_wait() {
            dead.push(k.clone());
        }
    }
    for k in dead {
        inner.running.remove(&k);
    }
}

fn spawn_worker(profile: &WorkerProfile) -> Result<RunningWorker, String> {
    let exe = sidecar::server_exe()?;
    let dir_path = Path::new(&profile.dir);
    if !dir_path.is_dir() {
        return Err(format!("Workspace folder does not exist: {}", profile.dir));
    }
    let mut cmd = Command::new(exe);
    cmd.args([
        "worker",
        "--server",
        &profile.server,
        "--dir",
        &profile.dir,
        "--name",
        &profile.name,
        "--id",
        &profile.worker_id,
    ]);
    if !profile.allow_exec {
        cmd.arg("--no-exec");
    }
    if !profile.token.is_empty() {
        // Keep token out of argv so local process listings cannot read it.
        cmd.env("ARK_TOKEN", &profile.token);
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
        dir: profile.dir.clone(),
        name: profile.name.clone(),
        worker_id: profile.worker_id.clone(),
    })
}

fn kill_running(mut rw: RunningWorker) {
    let _ = rw.child.kill();
    let _ = rw.child.wait();
}

impl WorkerManager {
    /// Starts all persisted workers that have `allow_access: true`.
    /// Called once at ARK Studio Desktop startup so other devices can immediately
    /// connect to this computer.
    pub fn auto_start_saved(&self) {
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);
        let to_start: Vec<(String, WorkerProfile)> = inner
            .store
            .servers
            .iter()
            .filter(|(k, p)| p.allow_access && !p.server.is_empty() && !inner.running.contains_key(*k))
            .map(|(k, p)| (k.clone(), p.clone()))
            .collect();
        for (k, profile) in to_start {
            if let Ok(rw) = spawn_worker(&profile) {
                inner.running.insert(k, rw);
            }
        }
    }

    /// Returns live worker status for `server_raw` (canonicalized origin).
    pub fn status(&self, server_raw: &str, fallback_root: &str) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);
        let prof = inner.store.servers.get(&key);
        let run = inner.running.get(&key);
        let def_dir = default_dir(fallback_root);
        let dir = run
            .map(|r| r.dir.clone())
            .or_else(|| prof.map(|p| p.dir.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(|| def_dir.clone());
        let name = run
            .map(|r| r.name.clone())
            .or_else(|| prof.map(|p| p.name.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_hostname);
        let worker_id = run
            .map(|r| r.worker_id.clone())
            .or_else(|| prof.map(|p| p.worker_id.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_worker_id);
        Ok(json!({
            "supported": true,
            "server": key,
            "running": run.is_some(),
            "allowAccess": prof.map(|p| p.allow_access).unwrap_or(false),
            "dir": dir,
            "defaultDir": def_dir,
            "name": name,
            "workerId": worker_id,
            "hostname": default_hostname(),
        }))
    }

    /// Starts (or restarts) the bundled `ark-server worker` targeting `server_raw`.
    /// When `allow_access` is true, persists the profile so it auto-connects on
    /// future app launches and stays reachable from other devices.
    pub fn start(
        &self,
        server_raw: &str,
        fallback_root: &str,
        dir_opt: Option<String>,
        token: String,
        name_opt: Option<String>,
        worker_id_opt: Option<String>,
        allow_access: bool,
    ) -> Result<Value, String> {
        let key = canonical_server(server_raw)?;
        let mut inner = self.inner.lock().unwrap();
        ensure_loaded(&mut inner);
        prune_exited(&mut inner);

        let existing = inner.store.servers.get(&key).cloned();
        let dir = dir_opt
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .or_else(|| existing.as_ref().map(|p| p.dir.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(|| default_dir(fallback_root));
        let name = name_opt
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .or_else(|| existing.as_ref().map(|p| p.name.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_hostname);
        let worker_id = worker_id_opt
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .or_else(|| existing.as_ref().map(|p| p.worker_id.clone()).filter(|s| !s.is_empty()))
            .unwrap_or_else(default_worker_id);
        let eff_token = if !token.trim().is_empty() {
            token.trim().to_string()
        } else {
            existing.as_ref().map(|p| p.token.clone()).unwrap_or_default()
        };

        let profile = WorkerProfile {
            server: key.clone(),
            token: eff_token,
            dir: dir.clone(),
            name: name.clone(),
            worker_id: worker_id.clone(),
            allow_access,
            allow_exec: true,
        };

        // Restart if dir/name/id changed or not running yet.
        let need_spawn = match inner.running.get(&key) {
            Some(rw) => rw.dir != profile.dir || rw.name != profile.name || rw.worker_id != profile.worker_id,
            None => true,
        };
        if need_spawn {
            if let Some(old) = inner.running.remove(&key) {
                kill_running(old);
            }
            let rw = spawn_worker(&profile)?;
            inner.running.insert(key.clone(), rw);
        }

        // Persist dir/name/worker_id always; keep token only when allow_access is on.
        let mut stored = profile.clone();
        if !stored.allow_access {
            stored.token.clear();
        }
        inner.store.servers.insert(key.clone(), stored);
        let _ = inner.store.save_to(&config_file());

        Ok(json!({
            "supported": true,
            "server": key,
            "running": true,
            "allowAccess": allow_access,
            "dir": dir,
            "defaultDir": default_dir(fallback_root),
            "name": name,
            "workerId": worker_id,
            "hostname": default_hostname(),
        }))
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
        let all: Vec<RunningWorker> = inner.running.values().count().gt(&0).then(|| {
            std::mem::take(&mut inner.running).into_values().collect()
        }).unwrap_or_default();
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
            name: "laptop".into(),
            worker_id: "pc-123".into(),
            allow_access: true,
            allow_exec: true,
        };
        let dbg = format!("{p:?}");
        assert!(!dbg.contains("arka_super_secret_token"));
        assert!(dbg.contains("laptop"));
    }

    #[test]
    fn store_roundtrip_preserves_profile() {
        let dir = std::env::temp_dir().join(format!("ark-wb-test-{}", std::process::id()));
        let tmp = dir.join("worker-bridge.json");
        let mut st = Store::default();
        st.servers.insert(
            "https://ark.example.com".into(),
            WorkerProfile {
                server: "https://ark.example.com".into(),
                token: "arka_tok".into(),
                dir: "/work".into(),
                name: "devbox".into(),
                worker_id: "pc-abc".into(),
                allow_access: true,
                allow_exec: true,
            },
        );
        st.save_to(&tmp).unwrap();
        let loaded = Store::load_from(&tmp);
        let _ = std::fs::remove_dir_all(&dir);
        assert_eq!(loaded.servers.get("https://ark.example.com"), st.servers.get("https://ark.example.com"));
    }
}
