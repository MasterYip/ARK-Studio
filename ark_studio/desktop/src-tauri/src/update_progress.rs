// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! Download progress of "Update and restart" (`check_update` in lib.rs).
//!
//! The updater reports every chunk it receives; this keeps the running
//! total, a smoothed speed and the phase (downloading, installing, failed),
//! and says when the pages should hear about it: at most every
//! `EMIT_EVERY` (about seven times a second), and always when the phase
//! changes. Pages read the same state with the `update_progress` command
//! (a page opened mid-download) and get every change through shell.js
//! (`__ARK_UPDATE_PROGRESS__`). No Tauri types here, so it is unit-tested.

use std::time::{Duration, Instant};

use serde_json::{json, Value};

/// The shortest gap between two progress events.
pub const EMIT_EVERY: Duration = Duration::from_millis(150);
/// The speed is measured over at least this much time.
const SPEED_WINDOW: Duration = Duration::from_millis(500);

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Phase {
    #[default]
    Idle,
    Downloading,
    Installing,
    Failed,
}

impl Phase {
    fn name(self) -> &'static str {
        match self {
            Phase::Idle => "idle",
            Phase::Downloading => "downloading",
            Phase::Installing => "installing",
            Phase::Failed => "failed",
        }
    }
}

#[derive(Debug, Default)]
pub struct Progress {
    phase: Phase,
    version: String,
    downloaded: u64,
    /// The size the server announced (None while unknown).
    total: Option<u64>,
    /// Bytes per second, smoothed.
    speed: f64,
    error: String,
    sample_at: Option<Instant>,
    sample_bytes: u64,
    last_emit: Option<Instant>,
}

impl Progress {
    /// A download or install is running (a second "Update" waits for it).
    pub fn busy(&self) -> bool {
        matches!(self.phase, Phase::Downloading | Phase::Installing)
    }

    /// The download of `version` starts.
    pub fn start(&mut self, version: &str, now: Instant) {
        *self = Progress {
            phase: Phase::Downloading,
            version: version.to_string(),
            sample_at: Some(now),
            last_emit: Some(now),
            ..Default::default()
        };
    }

    /// A chunk of `len` bytes arrived; `total` is the announced size.
    /// True when the pages should be told now.
    pub fn chunk(&mut self, len: usize, total: Option<u64>, now: Instant) -> bool {
        if self.phase != Phase::Downloading {
            return false;
        }
        self.downloaded = self.downloaded.saturating_add(len as u64);
        if let Some(total) = total.filter(|t| *t > 0) {
            self.total = Some(total);
        }
        let at = *self.sample_at.get_or_insert(now);
        let span = now.saturating_duration_since(at);
        if span >= SPEED_WINDOW {
            let rate = (self.downloaded - self.sample_bytes) as f64 / span.as_secs_f64();
            self.speed = if self.speed > 0.0 { self.speed * 0.6 + rate * 0.4 } else { rate };
            self.sample_at = Some(now);
            self.sample_bytes = self.downloaded;
        }
        match self.last_emit {
            Some(last) if now.saturating_duration_since(last) < EMIT_EVERY => false,
            _ => {
                self.last_emit = Some(now);
                true
            }
        }
    }

    /// The download finished: the installer runs next.
    pub fn installing(&mut self) {
        self.phase = Phase::Installing;
        if self.total.is_none() {
            self.total = Some(self.downloaded);
        }
        self.speed = 0.0;
    }

    /// The download or the install failed.
    pub fn failed(&mut self, error: &str) {
        self.phase = Phase::Failed;
        self.error = error.to_string();
        self.speed = 0.0;
    }

    /// Back to nothing to show (a new check, when nothing runs).
    pub fn reset(&mut self) {
        if !self.busy() {
            *self = Progress::default();
        }
    }

    /// Back to nothing to show, even mid-way (the check found no update).
    pub fn clear(&mut self) {
        *self = Progress::default();
    }

    /// What pages get: {phase, version, downloaded, total, speed, error}.
    pub fn snapshot(&self) -> Value {
        json!({
            "phase": self.phase.name(),
            "version": self.version,
            "downloaded": self.downloaded,
            "total": self.total,
            "speed": self.speed.round() as u64,
            "error": self.error,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn counts_bytes_and_keeps_the_total() {
        let t0 = Instant::now();
        let mut p = Progress::default();
        assert!(!p.busy());
        p.start("2.1.8", t0);
        assert!(p.busy());
        p.chunk(1000, Some(4000), t0 + Duration::from_millis(200));
        p.chunk(1000, None, t0 + Duration::from_millis(400));
        let s = p.snapshot();
        assert_eq!(s["phase"], "downloading");
        assert_eq!(s["version"], "2.1.8");
        assert_eq!(s["downloaded"], 2000);
        assert_eq!(s["total"], 4000);
    }

    #[test]
    fn unknown_total_stays_null_until_installing() {
        let t0 = Instant::now();
        let mut p = Progress::default();
        p.start("2.1.8", t0);
        p.chunk(500, None, t0);
        p.chunk(500, Some(0), t0);
        assert_eq!(p.snapshot()["total"], Value::Null);
        p.installing();
        let s = p.snapshot();
        assert_eq!(s["phase"], "installing");
        assert_eq!(s["total"], 1000);
        assert_eq!(s["speed"], 0);
        assert!(p.busy());
    }

    #[test]
    fn throttles_events() {
        let t0 = Instant::now();
        let mut p = Progress::default();
        p.start("2.1.8", t0);
        // Right after the start event: wait.
        assert!(!p.chunk(10, Some(100), t0 + Duration::from_millis(50)));
        assert!(p.chunk(10, Some(100), t0 + Duration::from_millis(160)));
        assert!(!p.chunk(10, Some(100), t0 + Duration::from_millis(200)));
        assert!(!p.chunk(10, Some(100), t0 + Duration::from_millis(300)));
        assert!(p.chunk(10, Some(100), t0 + Duration::from_millis(320)));
        // Many chunks in one second: at most about seven events.
        let mut sent = 0;
        for i in 0..1000u64 {
            if p.chunk(1, Some(100_000), t0 + Duration::from_millis(1000 + i)) {
                sent += 1;
            }
        }
        assert!((6..=7).contains(&sent), "{sent} events in a second");
    }

    #[test]
    fn measures_speed() {
        let t0 = Instant::now();
        let mut p = Progress::default();
        p.start("2.1.8", t0);
        assert_eq!(p.snapshot()["speed"], 0);
        p.chunk(500_000, None, t0 + Duration::from_millis(500));
        assert_eq!(p.snapshot()["speed"], 1_000_000);
        p.chunk(250_000, None, t0 + Duration::from_millis(1000));
        // Smoothed: 1 MB/s, then 0.5 MB/s.
        assert_eq!(p.snapshot()["speed"], 800_000);
    }

    #[test]
    fn failure_and_reset() {
        let t0 = Instant::now();
        let mut p = Progress::default();
        p.start("2.1.8", t0);
        p.reset();
        assert!(p.busy(), "no reset while downloading");
        p.failed("connection reset");
        assert!(!p.busy());
        assert!(!p.chunk(10, None, t0), "late chunks after a failure are ignored");
        let s = p.snapshot();
        assert_eq!(s["phase"], "failed");
        assert_eq!(s["error"], "connection reset");
        p.reset();
        assert_eq!(p.snapshot()["phase"], "idle");
        p.start("", t0);
        p.clear();
        assert!(!p.busy());
        // A new attempt starts from zero.
        p.start("2.1.8", t0);
        assert_eq!(p.snapshot()["downloaded"], 0);
        assert_eq!(p.snapshot()["error"], "");
    }
}
