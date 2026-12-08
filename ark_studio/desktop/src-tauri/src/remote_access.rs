// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! "Remote access is on" in the tray. Settings › Admin › Remote access of
//! the local server turns this computer's ARK into a small server reachable
//! through a Cloudflare tunnel (cloudflared runs as a child of ark-server, so
//! it lives exactly as long as the sidecar). While the tunnel has an address
//! the server keeps `remote-access.json` ({"on": true, "url": ...}) in the
//! private folder and removes it when remote access stops
//! (ark_studio/server/internal/server/remote_access.go); the sidecar monitor
//! reads it every few seconds.

use std::path::{Path, PathBuf};

use serde::Deserialize;

use crate::paths;

#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize)]
pub struct Status {
    #[serde(default)]
    pub on: bool,
    #[serde(default)]
    pub url: String,
}

/// The file the sidecar writes (it gets ARK_PRIVATE_DIR from sidecar.rs or
/// from this process's own environment).
pub fn state_file() -> PathBuf {
    std::env::var_os("ARK_PRIVATE_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(paths::private_dir)
        .join("remote-access.json")
}

/// The status in `text`, or None when remote access is off or the file is
/// not what the server writes.
pub fn parse(text: &str) -> Option<Status> {
    serde_json::from_str::<Status>(text).ok().filter(|s| s.on)
}

pub fn read(path: &Path) -> Option<Status> {
    std::fs::read_to_string(path).ok().and_then(|t| parse(&t))
}

/// The tray's line (menu item and tooltip).
pub fn tray_line(zh: bool) -> &'static str {
    if zh {
        "远程访问已开启"
    } else {
        "Remote access is on"
    }
}

/// The tooltip line: the tray line and the address (Windows cuts tooltips,
/// the caller trims the whole text).
pub fn tooltip_line(status: &Status, zh: bool) -> String {
    if status.url.is_empty() {
        tray_line(zh).to_string()
    } else {
        format!("{} · {}", tray_line(zh), status.url)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_an_active_status_counts() {
        let on = parse(r#"{"on":true,"url":"https://remote.example.com/"}"#).unwrap();
        assert_eq!(on.url, "https://remote.example.com/");
        assert!(parse(r#"{"on":false,"url":"https://x/"}"#).is_none());
        assert!(parse("").is_none());
        assert!(parse("not json").is_none());
        assert_eq!(parse(r#"{"on":true}"#), Some(Status { on: true, url: String::new() }));
    }

    #[test]
    fn tray_text_in_both_languages() {
        let s = Status { on: true, url: "https://a.example/".into() };
        assert_eq!(tooltip_line(&s, true), "远程访问已开启 · https://a.example/");
        assert_eq!(tooltip_line(&Status { on: true, url: String::new() }, false), "Remote access is on");
    }

    #[test]
    fn a_missing_file_is_off() {
        let dir = std::env::temp_dir().join(format!("ark-remote-access-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("remote-access.json");
        assert!(read(&file).is_none());
        std::fs::write(&file, r#"{"on":true,"url":"https://b.example/"}"#).unwrap();
        assert_eq!(read(&file).map(|s| s.url), Some("https://b.example/".to_string()));
        let _ = std::fs::remove_dir_all(&dir);
    }
}
