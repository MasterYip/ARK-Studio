// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Links that leave the ARK window.
//!
//! target=_blank links, window.open() and (through shell.js) plain links to
//! other sites reach the main window's `on_new_window`; the URL goes to the
//! system: http(s) to the default browser, mailto: to the mail app. Every
//! other scheme (javascript:, data:, file:, custom app schemes) is dropped
//! here; local files open only through `open_local_path` (trusted folders,
//! or after asking).

use tauri::AppHandle;
use tauri_plugin_opener::OpenerExt;
use url::Url;

/// The URL to hand to the system, or None to drop the link.
pub fn system_target(url: &Url) -> Option<String> {
    match url.scheme() {
        "http" | "https" if url.host_str().is_some_and(|h| !h.is_empty()) => Some(url.to_string()),
        "mailto" if !url.path().trim().is_empty() => Some(url.to_string()),
        _ => None,
    }
}

/// `url` as a page of `server` (the remote ARK server the window shows), or
/// None when it is another site. The system browser has no session there and
/// would only show the server's "not signed in" answer, so such links stay in
/// the window. Same host and port, either scheme: agents often write the
/// server's address with http:// (also a bare http:// for an https server on
/// the default port); the result takes the server's scheme and port so the
/// window's cookie applies.
pub fn same_server(url: &Url, server: &Url) -> Option<Url> {
    if !matches!(url.scheme(), "http" | "https") || !matches!(server.scheme(), "http" | "https") {
        return None;
    }
    let (Some(host), Some(server_host)) = (url.host_str(), server.host_str()) else { return None };
    if !host.eq_ignore_ascii_case(server_host) {
        return None;
    }
    let port = url.port_or_known_default();
    let server_port = server.port_or_known_default();
    let upgraded = url.scheme() == "http" && url.port().is_none() && server.scheme() == "https" && server.port().is_none();
    if port != server_port && !upgraded {
        return None;
    }
    let mut out = url.clone();
    if out.scheme() != server.scheme() {
        out.set_scheme(server.scheme()).ok()?;
    }
    out.set_port(server.port()).ok()?;
    Some(out)
}

/// Opens `target` (already checked by `system_target`) with the system.
/// Debug builds with `ARK_DESKTOP_OPEN_LOG` set append it to that file
/// instead (link tests run without launching a browser).
pub fn open(app: &AppHandle, target: String) {
    #[cfg(debug_assertions)]
    if let Some(log) = std::env::var_os("ARK_DESKTOP_OPEN_LOG").filter(|v| !v.is_empty()) {
        use std::io::Write;
        if let Ok(mut f) = std::fs::OpenOptions::new().create(true).append(true).open(log) {
            let _ = writeln!(f, "{target}");
        }
        return;
    }
    if let Err(e) = app.opener().open_url(target, None::<&str>) {
        eprintln!("ark-studio: open link: {e}");
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn target(raw: &str) -> Option<String> {
        system_target(&Url::parse(raw).unwrap())
    }

    #[test]
    fn web_and_mail_links_go_to_the_system() {
        assert_eq!(target("https://github.com/MasterYip/ARK-Studio").as_deref(), Some("https://github.com/MasterYip/ARK-Studio"));
        assert_eq!(target("http://192.168.1.20:8891/#/home").as_deref(), Some("http://192.168.1.20:8891/#/home"));
        assert_eq!(target("HTTPS://Example.COM/a b").as_deref(), Some("https://example.com/a%20b"));
        assert_eq!(target("mailto:someone@example.com?subject=ARK").as_deref(), Some("mailto:someone@example.com?subject=ARK"));
    }

    fn same(raw: &str, server: &str) -> Option<String> {
        same_server(&Url::parse(raw).unwrap(), &Url::parse(server).unwrap()).map(|u| u.to_string())
    }

    #[test]
    fn links_to_the_shown_server_stay_in_the_window() {
        let server = "https://ark-direct.example.com:8443/";
        assert_eq!(
            same("http://ark-direct.example.com:8443/api/media/7/raw", server).as_deref(),
            Some("https://ark-direct.example.com:8443/api/media/7/raw")
        );
        assert_eq!(
            same("https://ARK-Direct.example.com:8443/?unit=T-0042#results", server).as_deref(),
            Some("https://ark-direct.example.com:8443/?unit=T-0042#results")
        );
        assert_eq!(same("http://ark.example.com/api/units/F-1", "https://ark.example.com/").as_deref(), Some("https://ark.example.com/api/units/F-1"));
        assert_eq!(same("https://ark.example.com:443/x", "https://ark.example.com").as_deref(), Some("https://ark.example.com/x"));
        assert_eq!(same("http://10.0.0.5:8891/#/home", "http://10.0.0.5:8891/").as_deref(), Some("http://10.0.0.5:8891/#/home"));
    }

    #[test]
    fn other_sites_and_ports_are_not_the_server() {
        let server = "https://ark-direct.example.com:8443/";
        assert_eq!(same("https://ark-direct.example.com/", server), None);
        assert_eq!(same("https://ark-direct.example.com:9000/", server), None);
        assert_eq!(same("https://github.com/MasterYip/ARK-Studio", server), None);
        assert_eq!(same("https://evil.example.com:8443/", server), None);
        assert_eq!(same("mailto:someone@ark-direct.example.com", server), None);
        assert_eq!(same("http://ark.example.com:8080/", "https://ark.example.com/"), None);
        assert_eq!(same("https://ark.example.com/", "http://ark.example.com/"), None);
    }

    #[test]
    fn other_schemes_are_dropped() {
        for raw in [
            "javascript:alert(1)",
            "data:text/html,<script>alert(1)</script>",
            "file:///C:/Windows/System32/calc.exe",
            "vscode://file/E:/x",
            "intent://scan/#Intent;scheme=zxing;end",
            "ms-settings:privacy",
            "about:blank",
            "blob:https://ark.example.com/1234",
            "ftp://example.com/file",
            "mailto:",
        ] {
            assert_eq!(target(raw), None, "{raw}");
        }
    }
}
