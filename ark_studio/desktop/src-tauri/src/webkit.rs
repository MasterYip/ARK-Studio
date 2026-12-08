// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Linux (WebKitGTK): how the app windows render.
//!
//! Settings › Window › Hardware acceleration: Auto (default), On or Off.
//! `ARK_WEBKIT_ACCEL=auto|1|0` overrides it (the older
//! `ARK_WEBKIT_SOFTWARE=1|0` still works, inverted).
//!
//! Three ways to render:
//! * Hardware: acceleration policy ALWAYS, WebGL on, 2D canvas acceleration
//!   on where the running WebKitGTK has it (2.46+). The graph views draw on a
//!   2D canvas every frame; a CPU-rasterized canvas is several times slower.
//! * Compat: as Hardware, but without WebKitGTK's DMA-BUF renderer
//!   (`WEBKIT_DISABLE_DMABUF_RENDERER=1`). The DMA-BUF renderer is the usual
//!   cause of frozen or blank windows with NVIDIA drivers before 555 (no
//!   explicit sync); without it frames are copied, so newer drivers keep it.
//!   (2.1.11 also put the 2D canvas on the CPU here: graphs then ran several
//!   times slower than in Firefox on the same machine. The watchdog covers a
//!   GPU canvas that hangs.)
//! * Software: no compositing mode, no DMA-BUF renderer, policy NEVER, 2D
//!   canvas on the CPU. Slow graphs, but it runs on any driver.
//!
//! Auto picks Compat with an NVIDIA driver older than 555 (or of unknown
//! version), Software in a virtual machine, Hardware otherwise. GPU compositing on a software GL
//! (Mesa llvmpipe: no usable GPU driver for the windows) is the slowest
//! choice of all: under Xvfb a frame of even a 10-node graph takes 27 ms at
//! devicePixelRatio 1 and 97 ms at 2, against 16 ms without compositing. So
//! the main window's page reports its WebGL renderer once (shell.js); a
//! software one switches Auto to Software at once (policy NEVER, live) and
//! from the next start on (desktop.json `webkitSoftGl`). In Auto the main
//! window also runs a watchdog: the page reports every frame it gets (shell.js heartbeat); when
//! the window is in front and no frame arrives for `STALL` the app records
//! the fallback in desktop.json and restarts once in Software mode.
//!
//! The environment variables are read by WebKitGTK when it starts, so they
//! are set in `init` before any window exists; the policy and the canvas
//! switch are applied to each webview (and again when the setting changes).

use std::sync::OnceLock;
use std::time::Duration;

use serde_json::{json, Value};

/// Environment override: auto, 1/on (hardware), 0/off (software).
pub const ACCEL_ENV: &str = "ARK_WEBKIT_ACCEL";
/// Older override (2.1.10): 1 renders on the CPU, 0 on the GPU.
pub const SOFTWARE_ENV: &str = "ARK_WEBKIT_SOFTWARE";
const DMABUF_ENV: &str = "WEBKIT_DISABLE_DMABUF_RENDERER";
const COMPOSITING_ENV: &str = "WEBKIT_DISABLE_COMPOSITING_MODE";

/// Variables (set by the user, a launcher or a desktop file) that make
/// WebKitGTK or Mesa render without the GPU or copy every frame.
pub const SLOW_ENVS: [&str; 3] = [COMPOSITING_ENV, DMABUF_ENV, "LIBGL_ALWAYS_SOFTWARE"];

/// The watchdog: no frame for this long while the window is in front.
pub const STALL: Duration = Duration::from_secs(12);
/// ... or no frame at all since the start (a window that never painted).
pub const FIRST_FRAME: Duration = Duration::from_secs(30);

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Mode {
    Auto,
    On,
    Off,
}

impl Mode {
    pub fn parse(value: &str) -> Option<Mode> {
        match value.trim().to_ascii_lowercase().as_str() {
            "auto" => Some(Mode::Auto),
            "on" | "1" | "true" | "yes" => Some(Mode::On),
            "off" | "0" | "false" | "no" => Some(Mode::Off),
            _ => None,
        }
    }

    /// The saved setting (empty or unknown: Auto).
    pub fn from_setting(value: &str) -> Mode {
        Mode::parse(value).unwrap_or(Mode::Auto)
    }

    pub fn as_str(self) -> &'static str {
        match self {
            Mode::Auto => "auto",
            Mode::On => "on",
            Mode::Off => "off",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Accel {
    Hardware,
    Compat,
    Software,
}

impl Accel {
    pub fn as_str(self) -> &'static str {
        match self {
            Accel::Hardware => "hardware",
            Accel::Compat => "compat",
            Accel::Software => "software",
        }
    }
}

/// What Auto looks at.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Host {
    /// The NVIDIA kernel driver is loaded (proprietary or open kernel module).
    pub nvidia: bool,
    /// Its version (major, minor) from /proc/driver/nvidia/version.
    pub nvidia_version: Option<(u32, u32)>,
    /// A virtual machine (name of the hypervisor when known).
    pub vm: Option<String>,
    pub wayland: bool,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Decision {
    pub mode: Mode,
    pub accel: Accel,
    /// "env", "setting", "watchdog", "softgl", "vm", "nvidia" or "default".
    pub reason: &'static str,
    /// The mode comes from the environment (the setting does not apply).
    pub env_forced: bool,
}

impl Decision {
    /// The main window's watchdog runs (Auto, something left to fall back to).
    pub fn watch(&self) -> bool {
        cfg!(target_os = "linux") && self.mode == Mode::Auto && self.accel != Accel::Software
    }
}

/// A boolean environment value; `None` for unset, empty or unknown text.
pub fn env_flag(value: Option<&str>) -> Option<bool> {
    match value?.trim().to_ascii_lowercase().as_str() {
        "1" | "true" | "yes" | "on" => Some(true),
        "0" | "false" | "no" | "off" => Some(false),
        _ => None,
    }
}

/// The environment's mode: `ARK_WEBKIT_ACCEL` first, then the older
/// `ARK_WEBKIT_SOFTWARE` (inverted).
pub fn env_mode(accel: Option<&str>, software: Option<&str>) -> Option<Mode> {
    if let Some(mode) = accel.and_then(Mode::parse) {
        return Some(mode);
    }
    env_flag(software).map(|sw| if sw { Mode::Off } else { Mode::On })
}

/// What earlier runs learned (desktop.json), for Auto.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Learned {
    /// The watchdog saw the window stop drawing with acceleration on.
    pub fallback: bool,
    /// WebGL ran on a software renderer (no usable GPU driver).
    pub soft_gl: bool,
}

/// The rendering for a mode (environment over setting) on this host.
pub fn decide(env: Option<Mode>, setting: Mode, learned: Learned, host: &Host) -> Decision {
    let (mode, env_forced) = match env {
        Some(m) => (m, true),
        None => (setting, false),
    };
    let chosen = if env_forced { "env" } else { "setting" };
    let (accel, reason) = match mode {
        Mode::On => (Accel::Hardware, chosen),
        Mode::Off => (Accel::Software, chosen),
        Mode::Auto if learned.fallback => (Accel::Software, "watchdog"),
        Mode::Auto if learned.soft_gl => (Accel::Software, "softgl"),
        Mode::Auto if host.vm.is_some() => (Accel::Software, "vm"),
        Mode::Auto if host.nvidia && host.nvidia_version.map_or(true, |v| v < NVIDIA_EXPLICIT_SYNC) => (Accel::Compat, "nvidia"),
        Mode::Auto => (Accel::Hardware, "default"),
    };
    Decision { mode, accel, reason, env_forced }
}

/// The hypervisor named by DMI, cpuinfo or the kernel release.
fn vm_name(read: &dyn Fn(&str) -> Option<String>) -> Option<String> {
    const DMI: [&str; 3] = ["/sys/class/dmi/id/sys_vendor", "/sys/class/dmi/id/product_name", "/sys/class/dmi/id/board_vendor"];
    const NAMES: [(&str, &str); 10] = [
        ("vmware", "VMware"),
        ("virtualbox", "VirtualBox"),
        ("innotek", "VirtualBox"),
        ("qemu", "QEMU"),
        ("kvm", "KVM"),
        ("bochs", "Bochs"),
        ("parallels", "Parallels"),
        ("xen", "Xen"),
        // Hyper-V: product "Virtual Machine" (vendor Microsoft, as on Surface laptops).
        ("virtual machine", "Hyper-V"),
        ("utm", "UTM"),
    ];
    for path in DMI {
        let Some(text) = read(path) else { continue };
        let text = text.to_ascii_lowercase();
        if let Some((_, name)) = NAMES.iter().find(|(needle, _)| text.contains(needle)) {
            return Some(name.to_string());
        }
    }
    if read("/proc/sys/kernel/osrelease").is_some_and(|r| r.to_ascii_lowercase().contains("microsoft")) {
        return Some("WSL".into());
    }
    let cpu_flags = read("/proc/cpuinfo")?;
    let flagged = cpu_flags
        .lines()
        .filter(|l| l.starts_with("flags"))
        .take(1)
        .any(|l| l.split_whitespace().any(|f| f == "hypervisor"));
    flagged.then(|| "VM".to_string())
}

/// shell.js `glSpeed` at or above this (ms): a software rasterizer. A GPU
/// takes 1-3 ms, SwiftShader on a 2026 desktop CPU about 40.
/// The best of three runs: a GPU takes 1-3 ms, llvmpipe about 250 (CI),
/// SwiftShader about 40; a busy or just-woken GPU must not count as software.
pub const GL_SLOW_MS: f64 = 60.0;

/// NVIDIA drivers from 555 on support explicit sync (the DMA-BUF renderer works).
pub const NVIDIA_EXPLICIT_SYNC: (u32, u32) = (555, 0);

/// "NVRM version: NVIDIA UNIX x86_64 Kernel Module  550.120  ..." -> (550, 120).
pub fn nvidia_version(text: &str) -> Option<(u32, u32)> {
    let line = text.lines().find(|l| l.contains("NVRM"))?;
    line.split_whitespace().find_map(|word| {
        let mut parts = word.split('.');
        let major = parts.next()?.parse::<u32>().ok()?;
        let minor = parts.next()?.parse::<u32>().ok()?;
        (major >= 100).then_some((major, minor))
    })
}

/// The page's WebGL report: a software rasterizer by name (WebKitGTK masks
/// the name, other engines may not) or by the timed draw.
pub fn soft_gl(renderer: &str, gl_ms: Option<f64>) -> bool {
    let r = renderer.to_ascii_lowercase();
    ["llvmpipe", "softpipe", "swiftshader", "software rasterizer", "swrast", "lavapipe"].iter().any(|s| r.contains(s))
        || gl_ms.is_some_and(|ms| ms.is_finite() && ms >= GL_SLOW_MS)
}

/// Looks at the driver, the hypervisor and the session (paths injected for tests).
pub fn detect(exists: &dyn Fn(&str) -> bool, read: &dyn Fn(&str) -> Option<String>, env: &dyn Fn(&str) -> Option<String>) -> Host {
    let nvidia = ["/proc/driver/nvidia/version", "/sys/module/nvidia", "/sys/module/nvidia_drm"].iter().any(|p| exists(p));
    let wayland = env("WAYLAND_DISPLAY").is_some_and(|v| !v.trim().is_empty())
        || env("XDG_SESSION_TYPE").is_some_and(|v| v.trim().eq_ignore_ascii_case("wayland"));
    let nvidia_version = read("/proc/driver/nvidia/version").as_deref().and_then(nvidia_version);
    Host { nvidia, nvidia_version, vm: vm_name(read), wayland }
}

/// The variables of `SLOW_ENVS` that are set to something other than 0.
pub fn slow_envs(get: impl Fn(&str) -> Option<String>) -> Vec<&'static str> {
    SLOW_ENVS
        .iter()
        .copied()
        .filter(|name| get(name).is_some_and(|v| !v.trim().is_empty() && v.trim() != "0"))
        .collect()
}

/// The WebKitGTK variables a rendering mode sets (only those not set already).
pub fn env_for(accel: Accel, get: impl Fn(&str) -> Option<String>) -> Vec<(&'static str, &'static str)> {
    let wanted: &[&'static str] = match accel {
        Accel::Hardware => &[],
        Accel::Compat => &[DMABUF_ENV],
        Accel::Software => &[DMABUF_ENV, COMPOSITING_ENV],
    };
    wanted.iter().copied().filter(|name| get(name).is_none()).map(|name| (name, "1")).collect()
}

fn env(name: &str) -> Option<String> {
    std::env::var(name).ok()
}

/// Decided once at start (before any window): what the windows of this run use.
struct Startup {
    host: Host,
    decision: Decision,
    /// Slow variables the user or a launcher set (not ours).
    user_slow: Vec<&'static str>,
}

static STARTUP: OnceLock<Startup> = OnceLock::new();

fn host() -> Host {
    if let Some(s) = STARTUP.get() {
        return s.host.clone();
    }
    if !cfg!(target_os = "linux") {
        return Host::default();
    }
    let read = |p: &str| std::fs::read_to_string(p).ok();
    let exists = |p: &str| std::path::Path::new(p).exists();
    detect(&exists, &read, &|n| env(n))
}

fn env_choice() -> Option<Mode> {
    env_mode(env(ACCEL_ENV).as_deref(), env(SOFTWARE_ENV).as_deref())
}

/// What the saved setting asks for now (the windows get it live; the
/// environment part needs a restart).
pub fn current(setting: &str, learned: Learned) -> Decision {
    decide(env_choice(), Mode::from_setting(setting), learned, &host())
}

/// The decision of this run (`init`), else `current`.
pub fn startup(setting: &str, learned: Learned) -> Decision {
    STARTUP.get().map(|s| s.decision).unwrap_or_else(|| current(setting, learned))
}

/// The main window's watchdog runs in this run (decided in `init`).
pub fn watching() -> bool {
    STARTUP.get().is_some_and(|s| s.decision.watch())
}

/// At start, before any thread or window: detect, decide, set WebKitGTK's
/// variables and write one line to the log.
pub fn init(setting: &str, learned: Learned) -> Decision {
    if let Some(s) = STARTUP.get() {
        return s.decision;
    }
    let host = host();
    let user_slow = slow_envs(env);
    let decision = decide(env_choice(), Mode::from_setting(setting), learned, &host);
    if cfg!(target_os = "linux") {
        for (name, value) in env_for(decision.accel, env) {
            std::env::set_var(name, value);
        }
        let vm = host.vm.as_deref().unwrap_or("no");
        eprintln!(
            "ark-studio: webkit: {} ({}; mode {}; nvidia {}; vm {vm}; wayland {})",
            decision.accel.as_str(),
            decision.reason,
            decision.mode.as_str(),
            host.nvidia,
            host.wayland
        );
        if !user_slow.is_empty() {
            eprintln!("ark-studio: webkit: {} set; rendering may fall back to the CPU", user_slow.join(", "));
        }
    }
    let _ = STARTUP.set(Startup { host, decision, user_slow });
    decision
}

/// Settings › Window: what applies here (`get_state`).
pub fn status(setting: &str, learned: Learned, renderer: &str) -> Value {
    let now = current(setting, learned);
    let run = startup(setting, learned);
    let host = host();
    let user_slow = STARTUP.get().map(|s| s.user_slow.clone()).unwrap_or_else(|| slow_envs(env));
    json!({
        "supported": cfg!(target_os = "linux"),
        "mode": now.mode.as_str(),
        "accel": now.accel.as_str(),
        "reason": now.reason,
        "envForced": now.env_forced,
        "running": run.accel.as_str(),
        "restartNeeded": cfg!(target_os = "linux") && run.accel != now.accel,
        "nvidia": host.nvidia,
        "vm": host.vm,
        "wayland": host.wayland,
        "renderer": renderer,
        "slowEnv": user_slow,
    })
}

/// The running WebKitGTK release ("2.50.4"); empty elsewhere.
pub fn webkit_version() -> String {
    #[cfg(target_os = "linux")]
    {
        extern "C" {
            fn webkit_get_major_version() -> u32;
            fn webkit_get_minor_version() -> u32;
            fn webkit_get_micro_version() -> u32;
        }
        // SAFETY: plain getters of the linked libwebkit2gtk-4.1.
        unsafe { format!("{}.{}.{}", webkit_get_major_version(), webkit_get_minor_version(), webkit_get_micro_version()) }
    }
    #[cfg(not(target_os = "linux"))]
    String::new()
}

/// What Settings › "Copy diagnostics" reports besides the host itself.
pub struct DiagnosticsInput {
    pub version: String,
    pub install: String,
    pub setting: String,
    pub learned: Learned,
    /// The page's WebGL report ("Apple GPU (1.4 ms)"), empty before it came.
    pub renderer: String,
    /// The main window's last frame-time samples (shell.js frameStats).
    pub frames: Vec<Value>,
    pub scale: f64,
    pub zoom: f64,
}

/// GPUs by DRM card: "NVIDIA [nvidia]", "Intel [i915]" (vendor id, kernel driver).
fn gpus() -> Vec<String> {
    let Ok(dir) = std::fs::read_dir("/sys/class/drm") else { return Vec::new() };
    let mut out = Vec::new();
    for entry in dir.flatten() {
        let name = entry.file_name().to_string_lossy().to_string();
        if !name.starts_with("card") || name.contains('-') {
            continue;
        }
        let dev = entry.path().join("device");
        let vendor = std::fs::read_to_string(dev.join("vendor")).unwrap_or_default();
        let vendor = match vendor.trim() {
            "0x10de" => "NVIDIA".to_string(),
            "0x8086" => "Intel".to_string(),
            "0x1002" => "AMD".to_string(),
            "" => "unknown".to_string(),
            other => other.to_string(),
        };
        let device = std::fs::read_to_string(dev.join("device")).unwrap_or_default();
        let driver = std::fs::read_link(dev.join("driver")).ok().and_then(|p| p.file_name().map(|n| n.to_string_lossy().to_string())).unwrap_or_default();
        out.push(format!("{vendor} {} [{driver}]", device.trim()));
    }
    out.sort();
    out
}

fn first_line(path: &str, prefix: &str) -> String {
    let text = std::fs::read_to_string(path).unwrap_or_default();
    text.lines()
        .find(|l| l.starts_with(prefix))
        .map(|l| l.trim_start_matches(prefix).trim_matches('"').trim().to_string())
        .unwrap_or_default()
}

/// The text Settings copies: rendering mode and why, WebKitGTK, GPU and
/// driver, session, relevant environment, frame times. No paths or tokens.
pub fn diagnostics(input: &DiagnosticsInput) -> String {
    let now = current(&input.setting, input.learned);
    let run = startup(&input.setting, input.learned);
    let host = host();
    let yes = |b: bool| if b { "yes" } else { "no" };
    let var = |n: &str| env(n).filter(|v| !v.is_empty());
    let mut out = Vec::new();
    out.push(format!("ARK Studio {} ({}), {}", input.version, input.install, std::env::consts::OS));
    out.push(format!("OS: {}; kernel {}", first_line("/etc/os-release", "PRETTY_NAME="), first_line("/proc/sys/kernel/osrelease", "")));
    out.push(format!("WebKitGTK: {}", webkit_version()));
    out.push(format!(
        "Hardware acceleration: setting {}, now {} ({}), this run started {}{}",
        Mode::from_setting(&input.setting).as_str(),
        now.accel.as_str(),
        now.reason,
        run.accel.as_str(),
        if now.env_forced { ", set by ARK_WEBKIT_ACCEL/ARK_WEBKIT_SOFTWARE" } else { "" }
    ));
    out.push(format!(
        "Remembered: window stopped drawing {}, software GL {}",
        yes(input.learned.fallback),
        yes(input.learned.soft_gl)
    ));
    let flag = |n: &str| var(n).is_some_and(|v| v.trim() != "0");
    out.push(format!(
        "This run: compositing {}, DMA-BUF renderer {}, 2D canvas on the GPU {}",
        if flag(COMPOSITING_ENV) { "off" } else { "on" },
        if flag(DMABUF_ENV) { "off" } else { "on" },
        yes(run.accel != Accel::Software)
    ));
    let nv = match (host.nvidia, host.nvidia_version) {
        (false, _) => "none".to_string(),
        (true, Some((a, b))) => format!("{a}.{b}"),
        (true, None) => "loaded, version unknown".to_string(),
    };
    out.push(format!("GPUs: {}; NVIDIA driver: {nv}; VM: {}", gpus().join(", "), host.vm.as_deref().unwrap_or("no")));
    out.push(format!(
        "Session: {} (Wayland {}), desktop {}, GDK_BACKEND {}",
        var("XDG_SESSION_TYPE").unwrap_or_else(|| "?".into()),
        yes(host.wayland),
        var("XDG_CURRENT_DESKTOP").unwrap_or_else(|| "?".into()),
        var("GDK_BACKEND").unwrap_or_else(|| "default".into())
    ));
    const ENVS: [&str; 10] = [
        "WEBKIT_DISABLE_DMABUF_RENDERER",
        "WEBKIT_DISABLE_COMPOSITING_MODE",
        "LIBGL_ALWAYS_SOFTWARE",
        "WEBKIT_SKIA_ENABLE_CPU_RENDERING",
        "GDK_SCALE",
        "GDK_DPI_SCALE",
        "__GLX_VENDOR_LIBRARY_NAME",
        "__NV_PRIME_RENDER_OFFLOAD",
        "MESA_LOADER_DRIVER_OVERRIDE",
        "ARK_WEBKIT_ACCEL",
    ];
    let set: Vec<String> = ENVS.iter().filter_map(|n| var(n).map(|v| format!("{n}={v}"))).collect();
    out.push(format!("Environment: {}", if set.is_empty() { "none of the rendering variables".to_string() } else { set.join(" ") }));
    out.push(format!("WebGL: {}", if input.renderer.is_empty() { "not reported yet" } else { &input.renderer }));
    out.push(format!("Window scale {}, page zoom {}", input.scale, input.zoom));
    if input.frames.is_empty() {
        out.push("Frame times: none yet (the main window reports every 20 s while shown)".into());
    } else {
        let lines: Vec<String> = input
            .frames
            .iter()
            .map(|f| format!("{}/{}/{} ms {}", f["p50"], f["p90"], f["max"], f["route"].as_str().unwrap_or("")))
            .collect();
        out.push(format!("Frame times p50/p90/max (main window, oldest first): {}", lines.join("; ")));
    }
    out.join("\n")
}

/// Applies the rendering to one window's webview (live: WebKitGTK re-reads
/// its settings; the environment part stays as it was at start).
#[cfg(target_os = "linux")]
pub fn apply(w: &tauri::WebviewWindow, accel: Accel) {
    let result = w.with_webview(move |pw| {
        use webkit2gtk::glib::prelude::ObjectExt;
        use webkit2gtk::{HardwareAccelerationPolicy, SettingsExt, WebViewExt};
        let Some(settings) = WebViewExt::settings(&pw.inner()) else { return };
        let gpu = accel != Accel::Software;
        let gpu_canvas = gpu;
        settings.set_hardware_acceleration_policy(if gpu {
            HardwareAccelerationPolicy::Always
        } else {
            HardwareAccelerationPolicy::Never
        });
        // The 3D graph needs WebGL either way (software WebGL in CPU mode).
        settings.set_enable_webgl(true);
        // WebKitGTK 2.46+ only; webkit2gtk-rs has no binding for it yet.
        const CANVAS: &str = "enable-2d-canvas-acceleration";
        if settings.find_property(CANVAS).is_some() {
            settings.set_property(CANVAS, gpu_canvas);
        }
        let effective = settings.hardware_acceleration_policy();
        if gpu && effective != HardwareAccelerationPolicy::Always {
            eprintln!("ark-studio: webkit: hardware acceleration unavailable here (policy {effective:?})");
        }
    });
    if let Err(e) = result {
        eprintln!("ark-studio: webkit: {e}");
    }
}

#[cfg(not(target_os = "linux"))]
pub fn apply(_w: &tauri::WebviewWindow, _accel: Accel) {}

/// The main window's watchdog: frames reported by the page (`beat`) against
/// the time the window spends in front (`tick`).
#[derive(Debug, Default)]
pub struct Stall {
    beats: u64,
    idle: Duration,
    /// The page is in a blocking dialog (alert/confirm/prompt).
    paused: bool,
    fired: bool,
}

impl Stall {
    /// A frame arrived (`pause`: the page is about to block in a dialog).
    pub fn beat(&mut self, pause: bool) {
        self.beats += 1;
        self.idle = Duration::ZERO;
        self.paused = pause;
    }

    /// `dt` passed; `watched`: the main window is shown, not minimized and
    /// focused (a hidden page gets no frames). True once: fall back now.
    pub fn tick(&mut self, dt: Duration, watched: bool) -> bool {
        if self.fired || self.paused || !watched {
            return false;
        }
        self.idle += dt;
        let limit = if self.beats > 0 { STALL } else { FIRST_FRAME };
        if self.idle >= limit {
            self.fired = true;
        }
        self.fired
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const FELL: Learned = Learned { fallback: true, soft_gl: false };

    #[test]
    fn nvidia_driver_version_decides_compat() {
        let proprietary = "NVRM version: NVIDIA UNIX x86_64 Kernel Module  550.120  Fri Sep 13 10:10:01 UTC 2024
GCC version:  gcc version 13.2.0";
        assert_eq!(nvidia_version(proprietary), Some((550, 120)));
        let open = "NVRM version: NVIDIA UNIX Open Kernel Module for x86_64  570.86.16  Release Build  (dvs-builder@U16-I3-B03-4-3)";
        assert_eq!(nvidia_version(open), Some((570, 86)));
        assert_eq!(nvidia_version("garbage"), None);
        let old = Host { nvidia: true, nvidia_version: Some((535, 183)), ..Host::default() };
        let new = Host { nvidia: true, nvidia_version: Some((570, 86)), ..Host::default() };
        let unknown = Host { nvidia: true, ..Host::default() };
        assert_eq!(decide(None, Mode::Auto, Learned::default(), &old).accel, Accel::Compat);
        assert_eq!(decide(None, Mode::Auto, Learned::default(), &unknown).accel, Accel::Compat);
        let d = decide(None, Mode::Auto, Learned::default(), &new);
        assert_eq!((d.accel, d.reason), (Accel::Hardware, "default"));
        let read = |p: &str| (p == "/proc/driver/nvidia/version").then(|| proprietary.to_string());
        let host = detect(&|p| p == "/proc/driver/nvidia/version", &read, &|_| None);
        assert_eq!(host.nvidia_version, Some((550, 120)));
    }

    #[test]
    fn software_gl_turns_auto_to_the_cpu() {
        for r in ["llvmpipe (LLVM 15.0.7, 256 bits)", "Mesa softpipe", "Google SwiftShader", "Software Rasterizer", "lavapipe"] {
            assert!(soft_gl(r, None), "{r}");
        }
        for r in ["NVIDIA GeForce RTX 4060 Laptop GPU/PCIe/SSE2", "Mesa Intel(R) UHD Graphics 620 (KBL GT2)", "AMD Radeon Graphics (radeonsi, renoir)", "Apple GPU", ""] {
            assert!(!soft_gl(r, None), "{r}");
            assert!(!soft_gl(r, Some(2.0)), "{r}");
        }
        // WebKitGTK says "Apple GPU" whatever runs: the timed draw decides.
        assert!(soft_gl("Apple GPU", Some(248.0)));
        assert!(!soft_gl("Apple GPU", Some(20.0)), "a slow GPU is not software");
        assert!(soft_gl("Apple GPU", Some(GL_SLOW_MS)));
        assert!(!soft_gl("Apple GPU", Some(f64::NAN)));
        let soft = Learned { fallback: false, soft_gl: true };
        let d = decide(None, Mode::Auto, soft, &Host { nvidia: true, ..Host::default() });
        assert_eq!((d.accel, d.reason), (Accel::Software, "softgl"));
        assert_eq!(decide(None, Mode::On, soft, &Host::default()).accel, Accel::Hardware);
    }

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
    fn env_mode_prefers_accel_and_inverts_the_older_variable() {
        assert_eq!(env_mode(Some("0"), None), Some(Mode::Off));
        assert_eq!(env_mode(Some("1"), Some("1")), Some(Mode::On));
        assert_eq!(env_mode(Some("auto"), None), Some(Mode::Auto));
        assert_eq!(env_mode(None, Some("1")), Some(Mode::Off));
        assert_eq!(env_mode(None, Some("0")), Some(Mode::On));
        assert_eq!(env_mode(Some("maybe"), None), None);
        assert_eq!(env_mode(None, None), None);
    }

    #[test]
    fn auto_falls_back_on_risky_hosts() {
        let plain = Host::default();
        let nvidia = Host { nvidia: true, ..Host::default() };
        let vm = Host { vm: Some("QEMU".into()), ..Host::default() };
        assert_eq!(decide(None, Mode::Auto, Learned::default(), &plain).accel, Accel::Hardware);
        let d = decide(None, Mode::Auto, Learned::default(), &nvidia);
        assert_eq!((d.accel, d.reason), (Accel::Compat, "nvidia"));
        assert!(d.watch() == cfg!(target_os = "linux"));
        assert_eq!(decide(None, Mode::Auto, Learned::default(), &vm).accel, Accel::Software);
        // The watchdog's earlier fallback wins in Auto only.
        let d = decide(None, Mode::Auto, FELL, &plain);
        assert_eq!((d.accel, d.reason), (Accel::Software, "watchdog"));
        assert!(!d.watch());
        assert_eq!(decide(None, Mode::On, FELL, &nvidia).accel, Accel::Hardware);
        assert_eq!(decide(None, Mode::Off, Learned::default(), &plain).accel, Accel::Software);
    }

    #[test]
    fn environment_wins_over_setting() {
        let nvidia = Host { nvidia: true, ..Host::default() };
        let d = decide(Some(Mode::On), Mode::Off, FELL, &nvidia);
        assert_eq!((d.accel, d.reason, d.env_forced), (Accel::Hardware, "env", true));
        assert!(!d.watch());
        let d = decide(Some(Mode::Off), Mode::On, Learned::default(), &Host::default());
        assert_eq!((d.accel, d.env_forced), (Accel::Software, true));
        assert_eq!(decide(Some(Mode::Auto), Mode::Off, Learned::default(), &nvidia).accel, Accel::Compat);
    }

    #[test]
    fn detect_reads_driver_hypervisor_and_session() {
        let none = |_: &str| None;
        let host = detect(&|p| p == "/sys/module/nvidia", &none, &|n| (n == "XDG_SESSION_TYPE").then(|| "wayland".into()));
        assert_eq!(host, Host { nvidia: true, nvidia_version: None, vm: None, wayland: true });
        let read = |p: &str| (p == "/sys/class/dmi/id/sys_vendor").then(|| "QEMU\n".to_string());
        assert_eq!(detect(&|_| false, &read, &none).vm.as_deref(), Some("QEMU"));
        let surface = |p: &str| match p {
            "/sys/class/dmi/id/sys_vendor" => Some("Microsoft Corporation\n".to_string()),
            "/sys/class/dmi/id/product_name" => Some("Surface Laptop 5\n".to_string()),
            "/proc/cpuinfo" => Some("processor\t: 0\nflags\t\t: fpu vme sse2\n".to_string()),
            _ => None,
        };
        assert_eq!(detect(&|_| false, &surface, &none).vm, None);
        let hyperv = |p: &str| (p == "/sys/class/dmi/id/product_name").then(|| "Virtual Machine".to_string());
        assert_eq!(detect(&|_| false, &hyperv, &none).vm.as_deref(), Some("Hyper-V"));
        let flagged = |p: &str| (p == "/proc/cpuinfo").then(|| "flags\t\t: fpu hypervisor sse2\n".to_string());
        assert_eq!(detect(&|_| false, &flagged, &none).vm.as_deref(), Some("VM"));
        let wsl = |p: &str| (p == "/proc/sys/kernel/osrelease").then(|| "5.15.0-microsoft-standard-WSL2".to_string());
        assert_eq!(detect(&|_| false, &wsl, &none).vm.as_deref(), Some("WSL"));
    }

    #[test]
    fn env_for_sets_only_missing_variables() {
        assert!(env_for(Accel::Hardware, |_| None).is_empty());
        assert_eq!(env_for(Accel::Compat, |_| None), vec![(DMABUF_ENV, "1")]);
        assert_eq!(env_for(Accel::Software, |_| None), vec![(DMABUF_ENV, "1"), (COMPOSITING_ENV, "1")]);
        // A value the user set (even 0) is left alone.
        let set = |n: &str| (n == DMABUF_ENV).then(|| "0".to_string());
        assert_eq!(env_for(Accel::Software, set), vec![(COMPOSITING_ENV, "1")]);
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

    #[test]
    fn mode_setting_round_trips() {
        for m in [Mode::Auto, Mode::On, Mode::Off] {
            assert_eq!(Mode::from_setting(m.as_str()), m);
        }
        assert_eq!(Mode::from_setting(""), Mode::Auto);
        assert_eq!(Mode::from_setting("gpu"), Mode::Auto);
    }

    #[test]
    fn watchdog_fires_once_after_a_stall_in_front() {
        let s1 = Duration::from_secs(1);
        let mut w = Stall::default();
        // No frame yet: the longer first-frame limit.
        for _ in 0..29 {
            assert!(!w.tick(s1, true));
        }
        w.beat(false);
        for _ in 0..11 {
            assert!(!w.tick(s1, true));
        }
        // Time with the window hidden or in the background does not count.
        for _ in 0..100 {
            assert!(!w.tick(s1, false));
        }
        assert!(w.tick(s1, true));
        assert!(!w.tick(s1, true), "fires once");
    }

    #[test]
    fn watchdog_waits_while_the_page_is_in_a_dialog() {
        let s1 = Duration::from_secs(1);
        let mut w = Stall::default();
        w.beat(true);
        for _ in 0..100 {
            assert!(!w.tick(s1, true));
        }
        w.beat(false);
        for _ in 0..11 {
            assert!(!w.tick(s1, true));
        }
        assert!(w.tick(s1, true));
    }
}
