//! Linux (WebKitGTK): GPU rendering of the app windows.
//!
//! The windows ask WebKitGTK for hardware acceleration explicitly: policy
//! ALWAYS (older WebKitGTK releases defaulted to ON_DEMAND, which leaves
//! compositing mode for pages without 3D layers), WebGL on, and 2D canvas
//! acceleration on where the running WebKitGTK has it (2.46+). The graph
//! views draw on a 2D canvas every frame, so a CPU-rasterized canvas makes
//! them several times slower than on Windows (WebView2).
//!
//! Some GPU/driver combinations show blank windows with acceleration on.
//! `ARK_WEBKIT_SOFTWARE=1` (or Settings › Window › "Turn off hardware
//! acceleration") renders on the CPU instead; `ARK_WEBKIT_SOFTWARE=0` forces
//! acceleration on whatever the setting says.

use serde_json::{json, Value};

/// Environment override: 1/true/yes/on renders on the CPU, 0/false/no/off on the GPU.
pub const SOFTWARE_ENV: &str = "ARK_WEBKIT_SOFTWARE";

/// Variables (set by the user, a launcher or a desktop file) that make
/// WebKitGTK or Mesa render without the GPU or copy every frame.
pub const SLOW_ENVS: [&str; 3] = ["WEBKIT_DISABLE_COMPOSITING_MODE", "WEBKIT_DISABLE_DMABUF_RENDERER", "LIBGL_ALWAYS_SOFTWARE"];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Accel {
    Hardware,
    Software,
}

/// A boolean environment value; `None` for unset, empty or unknown text.
pub fn env_flag(value: Option<&str>) -> Option<bool> {
    match value?.trim().to_ascii_lowercase().as_str() {
        "1" | "true" | "yes" | "on" => Some(true),
        "0" | "false" | "no" | "off" => Some(false),
        _ => None,
    }
}

/// The environment override wins over the saved setting.
pub fn choose(env: Option<&str>, setting_software: bool) -> Accel {
    match env_flag(env).unwrap_or(setting_software) {
        true => Accel::Software,
        false => Accel::Hardware,
    }
}

/// The variables of `SLOW_ENVS` that are set to something other than 0.
pub fn slow_envs(get: impl Fn(&str) -> Option<String>) -> Vec<&'static str> {
    SLOW_ENVS
        .iter()
        .copied()
        .filter(|name| get(name).is_some_and(|v| !v.trim().is_empty() && v.trim() != "0"))
        .collect()
}

fn env(name: &str) -> Option<String> {
    std::env::var(name).ok()
}

/// The rendering mode for windows created now.
pub fn current(setting_software: bool) -> Accel {
    choose(env(SOFTWARE_ENV).as_deref(), setting_software)
}

/// Settings › Window: what applies here (`get_state`).
pub fn status(setting_software: bool) -> Value {
    json!({
        "supported": cfg!(target_os = "linux"),
        "software": current(setting_software) == Accel::Software,
        "envForced": env_flag(env(SOFTWARE_ENV).as_deref()).is_some(),
        "slowEnv": slow_envs(env),
    })
}

/// Applies the mode to one window's webview (live: WebKitGTK re-reads its settings).
#[cfg(target_os = "linux")]
pub fn apply(w: &tauri::WebviewWindow, accel: Accel) {
    let result = w.with_webview(move |pw| {
        use webkit2gtk::glib::prelude::ObjectExt;
        use webkit2gtk::{HardwareAccelerationPolicy, SettingsExt, WebViewExt};
        let Some(settings) = WebViewExt::settings(&pw.inner()) else { return };
        let hardware = accel == Accel::Hardware;
        settings.set_hardware_acceleration_policy(if hardware {
            HardwareAccelerationPolicy::Always
        } else {
            HardwareAccelerationPolicy::Never
        });
        // The 3D graph needs WebGL either way (software WebGL in CPU mode).
        settings.set_enable_webgl(true);
        // WebKitGTK 2.46+ only; webkit2gtk-rs has no binding for it yet.
        const CANVAS: &str = "enable-2d-canvas-acceleration";
        if settings.find_property(CANVAS).is_some() {
            settings.set_property(CANVAS, hardware);
        }
        let effective = settings.hardware_acceleration_policy();
        if hardware && effective != HardwareAccelerationPolicy::Always {
            eprintln!("ark-studio: webkit: hardware acceleration unavailable here (policy {effective:?})");
        }
    });
    if let Err(e) = result {
        eprintln!("ark-studio: webkit: {e}");
    }
}

#[cfg(not(target_os = "linux"))]
pub fn apply(_w: &tauri::WebviewWindow, _accel: Accel) {}

/// One line in the log at start when something forces slow rendering.
pub fn log_startup(setting_software: bool) {
    if !cfg!(target_os = "linux") {
        return;
    }
    if current(setting_software) == Accel::Software {
        eprintln!("ark-studio: webkit: hardware acceleration turned off ({SOFTWARE_ENV} or Settings)");
    }
    let slow = slow_envs(env);
    if !slow.is_empty() {
        eprintln!("ark-studio: webkit: {} set; rendering may fall back to the CPU", slow.join(", "));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn env_flag_parses_common_spellings() {
        for v in ["1", "true", "YES", " on "] {
            assert_eq!(env_flag(Some(v)), Some(true), "{v}");
        }
        for v in ["0", "false", "No", "off"] {
            assert_eq!(env_flag(Some(v)), Some(false), "{v}");
        }
        assert_eq!(env_flag(None), None);
        assert_eq!(env_flag(Some("")), None);
        assert_eq!(env_flag(Some("maybe")), None);
    }

    #[test]
    fn env_override_wins_over_setting() {
        assert_eq!(choose(None, false), Accel::Hardware);
        assert_eq!(choose(None, true), Accel::Software);
        assert_eq!(choose(Some("1"), false), Accel::Software);
        assert_eq!(choose(Some("0"), true), Accel::Hardware);
        // Unknown text falls back to the setting.
        assert_eq!(choose(Some("auto"), true), Accel::Software);
        assert_eq!(choose(Some(""), false), Accel::Hardware);
    }

    #[test]
    fn slow_envs_lists_only_active_variables() {
        let get = |name: &str| match name {
            "WEBKIT_DISABLE_DMABUF_RENDERER" => Some("1".to_string()),
            "WEBKIT_DISABLE_COMPOSITING_MODE" => Some("0".to_string()),
            "LIBGL_ALWAYS_SOFTWARE" => Some(" ".to_string()),
            _ => None,
        };
        assert_eq!(slow_envs(get), vec!["WEBKIT_DISABLE_DMABUF_RENDERER"]);
        assert!(slow_envs(|_| None).is_empty());
    }
}
