// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Helpers and unit tests for `worker_bridge.rs` (T-1068 / T-1069):
//! single-process `hybrid`/`device` mode selection, legacy derived-ID
//! migration (`legacy_ids`), CLI argv construction, and `--control-stdin`
//! JSON line serialization.

use std::collections::HashSet;

use serde_json::json;

use super::{derive_dir_worker_id, dir_key, normalize_dir_str, WorkerProfile};

/// Chooses the `ark-server worker` operating mode for the given folders and
/// explicit unrestricted-FS toggle.
///
/// - Any configured folder runs `hybrid` (mirrors `dirs[0]`, serves all `dirs`
///   as on-demand `WorkRoots`).
/// - Empty folders with `allow_unrestricted_fs == true` runs `device`
///   (zero mirror, on-demand OS-user-permitted FS).
/// - Empty folders with `allow_unrestricted_fs == false` returns `None` (stopped).
pub(super) fn choose_worker_mode(dirs: &[String], allow_unrestricted_fs: bool) -> Option<&'static str> {
    if !dirs.is_empty() {
        Some("hybrid")
    } else if allow_unrestricted_fs {
        Some("device")
    } else {
        None
    }
}

/// Collects deduplicated legacy derived worker IDs (`idx >= 1`) so existing
/// server sessions targeting old `pc-...-<hash6>` IDs keep routing to the
/// single primary `base_id`.
pub(super) fn collect_legacy_ids(base_id: &str, existing: &[String], dirs: &[String]) -> Vec<String> {
    let base = base_id.trim();
    let mut out = Vec::new();
    let mut seen = HashSet::new();
    for raw in existing {
        let id = raw.trim();
        if !id.is_empty() && id != base && seen.insert(id.to_string()) {
            out.push(id.to_string());
        }
    }
    for (idx, dir) in dirs.iter().enumerate() {
        if idx == 0 {
            continue;
        }
        let derived = derive_dir_worker_id(base, dir);
        if !derived.is_empty() && derived != base && seen.insert(derived.clone()) {
            out.push(derived);
        }
    }
    out
}

/// Builds argv for the single managed `ark-server worker` process per server.
/// Never places `token` on argv (caller passes `ARK_TOKEN` via env).
pub(super) fn build_worker_args(
    server: &str,
    name: &str,
    base_worker_id: &str,
    dirs: &[String],
    allow_exec: bool,
    allow_unrestricted_fs: bool,
    legacy_ids: &[String],
) -> Result<Vec<String>, String> {
    let mode = choose_worker_mode(dirs, allow_unrestricted_fs)
        .ok_or_else(|| "No workspace folders configured and unrestricted FS is off".to_string())?;
    let mut args = vec![
        "worker".to_string(),
        "--server".to_string(),
        server.to_string(),
        "--mode".to_string(),
        mode.to_string(),
        "--name".to_string(),
        name.to_string(),
        "--id".to_string(),
        base_worker_id.to_string(),
        "--control-stdin".to_string(),
    ];
    if mode == "hybrid" {
        args.push("--dir".to_string());
        args.push(dirs[0].clone());
        for d in dirs {
            args.push("--work-root".to_string());
            args.push(d.clone());
        }
    }
    if allow_unrestricted_fs {
        args.push("--allow-unrestricted-fs".to_string());
    }
    if !allow_exec {
        args.push("--no-exec".to_string());
    }
    for lid in legacy_ids {
        let trimmed = lid.trim();
        if !trimmed.is_empty() && trimmed != base_worker_id {
            args.push("--legacy-id".to_string());
            args.push(trimmed.to_string());
        }
    }
    Ok(args)
}

/// Formats one newline-delimited `config.update` JSON control line for
/// `--control-stdin` live hot-update (no process restart or WS reconnect).
pub(super) fn format_config_update_line(
    dirs: &[String],
    allow_unrestricted_fs: bool,
    allow_exec: bool,
    read_only: bool,
    legacy_ids: &[String],
) -> String {
    let clean_dirs: Vec<String> = dirs
        .iter()
        .map(|d| normalize_dir_str(d))
        .filter(|d| !d.is_empty())
        .collect();
    let mirror_dir = clean_dirs.first().cloned().unwrap_or_default();
    let payload = json!({
        "type": "config.update",
        "work_roots": clean_dirs,
        "mirror_dir": mirror_dir,
        "allow_unrestricted_fs": allow_unrestricted_fs,
        "allow_exec": allow_exec,
        "read_only": read_only,
        "legacy_ids": legacy_ids,
    });
    format!("{payload}\n")
}

pub(super) fn same_dirs(a: &[String], b: &[String]) -> bool {
    if a.len() != b.len() {
        return false;
    }
    a.iter().zip(b.iter()).all(|(x, y)| dir_key(x) == dir_key(y))
}

pub(super) fn default_allow_exec(prof: Option<&WorkerProfile>) -> bool {
    prof.map(|p| p.allow_exec).unwrap_or(true)
}

#[cfg(test)]
mod tests {
    use super::super::*;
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
            allow_exec: false,
            allow_unrestricted_fs: false,
            legacy_ids: vec!["pc-123-abcdef".into()],
        };
        let dbg = format!("{p:?}");
        assert!(!dbg.contains("arka_super_secret_token"));
        assert!(dbg.contains("laptop"));
        assert!(dbg.contains("/var/tmp"));
        assert!(dbg.contains("allow_exec: false"));
        assert!(dbg.contains("allow_unrestricted_fs: false"));
        assert!(dbg.contains("pc-123-abcdef"));
    }

    #[test]
    fn legacy_single_dir_migrates_and_defaults_unrestricted_off() {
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
        assert!(!prof.allow_unrestricted_fs);
        assert!(prof.legacy_ids.is_empty());
        assert_eq!(prof.effective_dirs(), vec!["/legacy/work".to_string()]);
    }

    #[test]
    fn legacy_ids_migration_collects_secondary_dirs_without_base() {
        let dirs = vec!["/a".to_string(), "/b".to_string(), "E:\\repo\\".to_string()];
        let legacy = collect_legacy_ids("pc-abc", &["pc-old-0".to_string(), "pc-abc".to_string()], &dirs);
        assert!(legacy.contains(&"pc-old-0".to_string()));
        assert!(legacy.contains(&derive_dir_worker_id("pc-abc", "/b")));
        assert!(legacy.contains(&derive_dir_worker_id("pc-abc", "E:\\repo")));
        assert!(!legacy.contains(&"pc-abc".to_string()));
        assert!(!legacy.contains(&derive_dir_worker_id("pc-abc", "/a")));
    }

    #[test]
    fn mode_selection_and_argv_respect_exec_and_unrestricted() {
        assert_eq!(choose_worker_mode(&[], false), None);
        assert_eq!(choose_worker_mode(&[], true), Some("device"));
        assert_eq!(choose_worker_mode(&["/a".into()], false), Some("hybrid"));
        assert_eq!(choose_worker_mode(&["/a".into()], true), Some("hybrid"));

        let args = build_worker_args(
            "https://ark.example.com",
            "box",
            "pc-main",
            &["/a".into(), "/b".into()],
            false,
            false,
            &["pc-main-112233".into()],
        )
        .unwrap();
        assert!(args.windows(2).any(|w| w == ["--mode", "hybrid"]));
        assert!(args.windows(2).any(|w| w == ["--dir", "/a"]));
        assert!(args.windows(2).any(|w| w == ["--work-root", "/a"]));
        assert!(args.windows(2).any(|w| w == ["--work-root", "/b"]));
        assert!(args.contains(&"--control-stdin".to_string()));
        assert!(args.contains(&"--no-exec".to_string()));
        assert!(!args.contains(&"--allow-unrestricted-fs".to_string()));
        assert!(args.windows(2).any(|w| w == ["--legacy-id", "pc-main-112233"]));

        let dev_args = build_worker_args(
            "https://ark.example.com",
            "box",
            "pc-main",
            &[],
            true,
            true,
            &[],
        )
        .unwrap();
        assert!(dev_args.windows(2).any(|w| w == ["--mode", "device"]));
        assert!(!dev_args.contains(&"--dir".to_string()));
        assert!(!dev_args.contains(&"--no-exec".to_string()));
        assert!(dev_args.contains(&"--allow-unrestricted-fs".to_string()));
    }

    #[test]
    fn none_patch_semantics_preserve_existing_toggles() {
        let existing = WorkerProfile {
            allow_exec: false,
            allow_unrestricted_fs: true,
            ..Default::default()
        };
        let eff_exec = None.or(Some(existing.allow_exec)).unwrap_or(true);
        let eff_unrestricted = None.or(Some(existing.allow_unrestricted_fs)).unwrap_or(false);
        assert!(!eff_exec);
        assert!(eff_unrestricted);

        let fresh_exec: Option<bool> = None;
        let fresh_unrestricted: Option<bool> = None;
        assert!(fresh_exec.unwrap_or(true));
        assert!(!fresh_unrestricted.unwrap_or(false));
    }

    #[test]
    fn config_update_json_handles_windows_drive_paths() {
        let line = format_config_update_line(
            &["C:\\".into(), "E:\\repo\\".into()],
            true,
            false,
            false,
            &["pc-main-a1b2c3".into()],
        );
        assert!(line.ends_with('\n'));
        let parsed: serde_json::Value = serde_json::from_str(line.trim()).unwrap();
        assert_eq!(parsed["type"], "config.update");
        assert_eq!(parsed["mirror_dir"], "C:\\");
        assert_eq!(parsed["work_roots"], json!(["C:\\", "E:\\repo"]));
        assert_eq!(parsed["allow_unrestricted_fs"], true);
        assert_eq!(parsed["allow_exec"], false);
        assert_eq!(parsed["read_only"], false);
        assert_eq!(parsed["legacy_ids"], json!(["pc-main-a1b2c3"]));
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
    }

    #[test]
    fn compute_target_dirs_supports_add_remove_and_legacy_dir() {
        let existing = vec!["/a".to_string(), "/b".to_string()];
        assert_eq!(
            compute_target_dirs(&existing, None, None, Some("/c/".into()), None, "/fb"),
            vec!["/a", "/b", "/c"]
        );
        assert_eq!(
            compute_target_dirs(&existing, None, None, Some("/a/".into()), None, "/fb"),
            vec!["/a", "/b"]
        );
        assert_eq!(
            compute_target_dirs(&existing, None, None, None, Some("/a".into()), "/fb"),
            vec!["/b"]
        );
        assert!(compute_target_dirs(&["/b".into()], None, None, None, Some("/b".into()), "/fb").is_empty());
        assert_eq!(
            compute_target_dirs(&existing, Some(vec!["/x/".into(), "/y".into(), "/x".into()]), None, None, None, "/fb"),
            vec!["/x", "/y"]
        );
        assert_eq!(compute_target_dirs(&[], None, None, None, None, "/fb/"), vec!["/fb"]);
    }

    #[test]
    fn store_roundtrip_preserves_multi_dir_and_unrestricted_profile() {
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
                allow_exec: false,
                allow_unrestricted_fs: true,
                legacy_ids: vec!["pc-abc-deadbe".into()],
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
