// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Privacy-preserving anonymous usage analytics via GA4 Measurement Protocol
//! (pure HTTPS JSON, zero third-party SDKs, T-1019 / D-0878 / D-0879).
//!
//! Credentials are injected strictly at compile time via `ARK_GA4_MEASUREMENT_ID`
//! and `ARK_GA4_API_SECRET` environment variables (GitHub Actions Secrets on
//! official releases). Unconfigured local or OSS builds perform zero network
//! requests. Users can opt out at any time from Settings › About.

use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde_json::{json, Value};
use tauri::AppHandle;

use crate::proxy::ProxyConfig;

/// Default GA4 Measurement Protocol endpoint.
pub const GA4_ENDPOINT: &str = "https://www.google-analytics.com/mp/collect";
/// Send at most one `app_launch` ping per 24 hours per install.
pub const THROTTLE_SECS: u64 = 24 * 60 * 60;
const REQUEST_TIMEOUT: Duration = Duration::from_secs(5);

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Config {
    pub measurement_id: String,
    pub api_secret: String,
    pub endpoint: String,
}

impl Config {
    /// Compile-time release configuration from `ARK_GA4_MEASUREMENT_ID` and
    /// `ARK_GA4_API_SECRET`. Returns `None` when either value is absent or blank.
    pub fn from_build_env() -> Option<Self> {
        Self::new(
            option_env!("ARK_GA4_MEASUREMENT_ID").unwrap_or(""),
            option_env!("ARK_GA4_API_SECRET").unwrap_or(""),
            GA4_ENDPOINT,
        )
    }

    pub fn new(measurement_id: &str, api_secret: &str, endpoint: &str) -> Option<Self> {
        let mid = measurement_id.trim();
        let sec = api_secret.trim();
        let ep = endpoint.trim();
        if mid.is_empty() || sec.is_empty() || ep.is_empty() {
            return None;
        }
        Some(Self {
            measurement_id: mid.to_string(),
            api_secret: sec.to_string(),
            endpoint: ep.to_string(),
        })
    }

    pub fn request_url(&self) -> Result<reqwest::Url, String> {
        let mut u = reqwest::Url::parse(&self.endpoint).map_err(|e| e.to_string())?;
        u.query_pairs_mut()
            .append_pair("measurement_id", &self.measurement_id)
            .append_pair("api_secret", &self.api_secret);
        Ok(u)
    }
}

/// Generates a random anonymous RFC-4122 v4 UUID (never derived from hardware IDs).
pub fn new_client_id() -> String {
    let mut b = [0u8; 16];
    let _ = getrandom::getrandom(&mut b);
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    format!(
        "{:02x}{:02x}{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}{:02x}{:02x}{:02x}{:02x}",
        b[0], b[1], b[2], b[3], b[4], b[5], b[6], b[7],
        b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15],
    )
}

pub fn should_report(enabled: bool, last_sent: u64, now_secs: u64) -> bool {
    enabled && (last_sent == 0 || now_secs.saturating_sub(last_sent) >= THROTTLE_SECS)
}

/// Strictly allowlisted anonymous payload: never includes server URLs, project
/// names, file paths, prompts, or user identifiers.
pub fn build_launch_payload(
    client_id: &str,
    app_version: &str,
    platform: &str,
    arch: &str,
    install_kind: &str,
    locale: &str,
) -> Value {
    json!({
        "client_id": client_id,
        "non_personalized_ads": true,
        "events": [{
            "name": "app_launch",
            "params": {
                "app_version": app_version,
                "platform": platform,
                "arch": arch,
                "install_kind": install_kind,
                "locale": locale,
                "engagement_time_msec": 100
            }
        }]
    })
}

pub async fn send_payload(cfg: &Config, proxy_cfg: &ProxyConfig, payload: &Value) -> Result<(), String> {
    let url = cfg.request_url()?;
    let client = crate::proxy::client_builder(
        reqwest::Client::builder().timeout(REQUEST_TIMEOUT),
        proxy_cfg,
    )
    .build()
    .map_err(|e| e.to_string())?;
    let resp = client.post(url).json(payload).send().await.map_err(|e| e.to_string())?;
    if !resp.status().is_success() {
        return Err(format!("analytics HTTP {}", resp.status().as_u16()));
    }
    Ok(())
}

fn unix_now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

fn coarse_locale() -> &'static str {
    if crate::system_zh() { "zh" } else { "en" }
}

/// Fire-and-forget startup report on an async background task. Never blocks
/// startup and silently ignores network errors.
pub(crate) fn spawn_launch_report(app: &AppHandle) {
    let Some(cfg) = Config::from_build_env() else {
        return;
    };
    let now = unix_now();
    let (client_id, proxy_cfg) = {
        let st = crate::state(app);
        let mut s = st.settings.lock().unwrap();
        if !should_report(s.analytics_enabled, s.analytics_last_sent, now) {
            return;
        }
        if s.analytics_client_id.trim().is_empty() {
            s.analytics_client_id = new_client_id();
        }
        let cid = s.analytics_client_id.clone();
        let p = s.proxy.clone();
        // Record timestamp optimistically so offline retries stay throttled to 24h.
        s.analytics_last_sent = now;
        let _ = s.save();
        (cid, p)
    };
    let version = app.package_info().version.to_string();
    let payload = build_launch_payload(
        &client_id,
        &version,
        crate::platform(),
        std::env::consts::ARCH,
        crate::install_kind(),
        coarse_locale(),
    );
    tauri::async_runtime::spawn(async move {
        let _ = send_payload(&cfg, &proxy_cfg, &payload).await;
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{Read, Write};
    use std::net::TcpListener;

    #[test]
    fn config_rejects_blank_credentials() {
        assert!(Config::new("", "secret", GA4_ENDPOINT).is_none());
        assert!(Config::new("G-TEST1234", "  ", GA4_ENDPOINT).is_none());
        let cfg = Config::new(" G-TEST1234 ", " sec_123 ", GA4_ENDPOINT).unwrap();
        let url = cfg.request_url().unwrap();
        assert_eq!(url.host_str(), Some("www.google-analytics.com"));
        assert_eq!(url.path(), "/mp/collect");
        assert!(url.query().unwrap().contains("measurement_id=G-TEST1234"));
        assert!(url.query().unwrap().contains("api_secret=sec_123"));
    }

    #[test]
    fn throttle_and_opt_out_gate_reporting() {
        assert!(!should_report(false, 0, 10_000));
        assert!(should_report(true, 0, 10_000));
        assert!(!should_report(true, 10_000, 10_000 + THROTTLE_SECS - 1));
        assert!(should_report(true, 10_000, 10_000 + THROTTLE_SECS));
    }

    #[test]
    fn client_id_is_random_uuid_v4() {
        let a = new_client_id();
        let b = new_client_id();
        assert_eq!(a.len(), 36);
        assert_ne!(a, b);
        assert_eq!(a.as_bytes()[14] as char, '4');
    }

    #[test]
    fn payload_contains_only_allowlisted_anonymous_fields() {
        let p = build_launch_payload("cid-1", "2.5.2", "linux", "x86_64", "deb", "zh");
        assert_eq!(p["client_id"], "cid-1");
        assert_eq!(p["non_personalized_ads"], true);
        let ev = &p["events"][0];
        assert_eq!(ev["name"], "app_launch");
        let params = ev["params"].as_object().unwrap();
        let mut keys: Vec<&str> = params.keys().map(String::as_str).collect();
        keys.sort();
        assert_eq!(keys, vec!["app_version", "arch", "engagement_time_msec", "install_kind", "locale", "platform"]);
    }

    #[test]
    fn send_payload_posts_json_to_endpoint() {
        let _ = rustls::crypto::ring::default_provider().install_default();
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let srv = std::thread::spawn(move || {
            let (mut stream, _) = listener.accept().unwrap();
            let mut buf = [0u8; 4096];
            let n = stream.read(&mut buf).unwrap();
            let req = String::from_utf8_lossy(&buf[..n]).to_string();
            let _ = stream.write_all(b"HTTP/1.1 204 No Content\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
            req
        });
        let cfg = Config::new("G-TEST0001", "sec-xyz", &format!("http://{addr}/mp/collect")).unwrap();
        let payload = build_launch_payload("cid-42", "2.5.2", "windows", "x86_64", "nsis", "en");
        let mut proxy = ProxyConfig::default();
        proxy.mode = "direct".into();
        let rt = tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap();
        rt.block_on(send_payload(&cfg, &proxy, &payload)).unwrap();
        let raw = srv.join().unwrap();
        assert!(raw.starts_with("POST /mp/collect?measurement_id=G-TEST0001&api_secret=sec-xyz "));
        assert!(raw.contains("\"app_launch\""));
        assert!(raw.contains("\"cid-42\""));
    }
}
