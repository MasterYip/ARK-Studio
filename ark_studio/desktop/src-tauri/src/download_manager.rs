// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//! The download manager (2.1.12): every file the app downloads, in one list
//! owned by the app instead of the page that started it.
//!
//! Pages hand downloads over (`queue_download`, web/js/download-link.js); the
//! older "Save as" route (`save_download`), page-made files and the webview's
//! own downloads are recorded here too. The app fetches the file itself with
//! the page's cookies, so a download keeps running when the page navigates
//! away or the window is closed to the tray. The tray and the Downloads window
//! (ui/downloads.html) show the list; it is kept in `downloads.json` in the
//! data folder (the last [`KEEP`] entries).
//!
//! This file has no Tauri in it: the list and its state machine ([`Book`]),
//! its file format, the streaming into a `.part` file with pause, resume
//! (HTTP ranges) and cancel ([`stream`]), and the tray badge ([`badge`]).
//! The glue (commands, jobs, tray, window) is in download_tasks.rs.
//!
//! States: queued -> downloading -> done | failed | cancelled, and
//! downloading/queued -> paused -> queued (resume). Failed and cancelled
//! downloads can be retried; cancel deletes the partial file.

use std::collections::HashMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU8, Ordering};

use serde::{Deserialize, Serialize};

/// Entries kept in the list (finished ones beyond this are dropped, oldest first).
pub const KEEP: usize = 50;
/// Downloads fetched at the same time; the rest wait as queued.
pub const MAX_ACTIVE: usize = 3;
/// Layout version of `downloads.json`.
const FILE_VERSION: u32 = 1;

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Status {
    #[default]
    Queued,
    Downloading,
    Paused,
    Done,
    Failed,
    Cancelled,
}

impl Status {
    /// Over: nothing runs or waits any more.
    pub fn finished(self) -> bool {
        matches!(self, Status::Done | Status::Failed | Status::Cancelled)
    }
}

/// How the file came: the manager fetched it ("app"), the page's own "Save
/// as" call fetched it ("page"; no pause), the webview downloaded it
/// ("webview"; no progress, no cancel) or the page made it ("bytes").
pub mod kind {
    pub const APP: &str = "app";
    pub const PAGE: &str = "page";
    pub const WEBVIEW: &str = "webview";
    pub const BYTES: &str = "bytes";
}

/// Error text of a download that was running when the app quit.
pub const INTERRUPTED: &str = "interrupted";

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Entry {
    pub id: u64,
    /// File name shown (the final one once known).
    pub name: String,
    /// What the page said it is (its title: project, view).
    pub source: String,
    /// The page's origin (scheme://host:port).
    pub origin: String,
    /// What Retry fetches again, without secret-looking query parameters
    /// ([`public_url`]); empty when it cannot be fetched again.
    pub url: String,
    pub kind: String,
    /// Destination; empty until the server named the file.
    pub path: PathBuf,
    pub received: u64,
    pub total: Option<u64>,
    /// Bytes per second (smoothed); not stored.
    #[serde(skip)]
    pub speed: u64,
    pub status: Status,
    /// Why it failed (the server's text, or [`INTERRUPTED`]).
    pub error: String,
    /// Unix milliseconds.
    pub started: u64,
    pub finished: u64,
    /// Last speed sample (ms, bytes); not stored.
    #[serde(skip)]
    sample: (u64, u64),
}

impl Entry {
    /// Retry can fetch it again (the manager's own downloads of an http(s) URL).
    pub fn retryable(&self) -> bool {
        matches!(self.kind.as_str(), kind::APP | kind::PAGE | kind::WEBVIEW)
            && (self.url.starts_with("http://") || self.url.starts_with("https://"))
    }

    /// Pause and resume: only downloads the manager runs itself.
    pub fn pausable(&self) -> bool {
        self.kind == kind::APP
    }

    /// Cancel: everything still running except the webview's own downloads.
    pub fn cancellable(&self) -> bool {
        self.kind != kind::WEBVIEW
    }

    pub fn part(&self) -> Option<PathBuf> {
        (!self.path.as_os_str().is_empty()).then(|| part_path(&self.path))
    }
}

/// `name.ext.part` next to the destination.
pub fn part_path(dest: &Path) -> PathBuf {
    let mut name = dest.file_name().map(|n| n.to_os_string()).unwrap_or_else(|| "download".into());
    name.push(".part");
    dest.with_file_name(name)
}

/// The URL without query parameters that look like credentials (kept in
/// the list file and never logged in full).
pub fn public_url(raw: &str) -> String {
    let Ok(mut url) = url::Url::parse(raw) else { return String::new() };
    let _ = url.set_password(None);
    let _ = url.set_username("");
    let secret = |k: &str| {
        let k = k.to_ascii_lowercase();
        ["token", "key", "secret", "sig", "signature", "auth", "password", "pass", "session", "credential", "code", "claim"]
            .iter()
            .any(|s| k == *s || k.ends_with(&format!("_{s}")) || k.ends_with(&format!("-{s}")) || k.starts_with("x-amz-"))
    };
    let kept: Vec<(String, String)> = url.query_pairs().filter(|(k, _)| !secret(k)).map(|(k, v)| (k.into_owned(), v.into_owned())).collect();
    if kept.is_empty() {
        url.set_query(None);
    } else {
        url.query_pairs_mut().clear().extend_pairs(kept);
    }
    url.set_fragment(None);
    url.to_string()
}

/// A new download.
#[derive(Clone, Debug, Default)]
pub struct New {
    pub name: String,
    pub source: String,
    pub origin: String,
    /// The full URL (kept in memory for Retry; stored without secrets).
    pub url: String,
    pub kind: String,
    pub path: PathBuf,
    pub status: Status,
    pub total: Option<u64>,
}

/// What a person can do with an entry (the Downloads window).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Action {
    Pause,
    Resume,
    Cancel,
    Retry,
    Remove,
}

impl Action {
    pub fn parse(s: &str) -> Option<Action> {
        Some(match s {
            "pause" => Action::Pause,
            "resume" => Action::Resume,
            "cancel" => Action::Cancel,
            "retry" => Action::Retry,
            "remove" => Action::Remove,
            _ => return None,
        })
    }
}

/// What the glue must do after an [`Action`].
#[derive(Debug, Default, PartialEq)]
pub struct Effect {
    /// The running job must stop (it ends the entry itself).
    pub signal: Option<u8>,
    /// Queued again: start jobs.
    pub schedule: bool,
    /// A partial file to delete.
    pub delete: Option<PathBuf>,
}

/// How a job ended.
#[derive(Debug, PartialEq, Eq)]
pub enum Outcome {
    Done,
    Paused,
    Cancelled,
    Failed(String),
}

/// The list, newest first.
#[derive(Debug, Default)]
pub struct Book {
    entries: Vec<Entry>,
    next: u64,
    /// Full URLs of this run (Retry before a restart keeps every parameter).
    urls: HashMap<u64, String>,
}

#[derive(Serialize, Deserialize)]
#[serde(default)]
struct FileLayout {
    version: u32,
    next: u64,
    downloads: Vec<Entry>,
}

impl Default for FileLayout {
    fn default() -> Self {
        FileLayout { version: FILE_VERSION, next: 0, downloads: Vec::new() }
    }
}

impl Book {
    /// Reads `downloads.json`. Downloads that were running when the app quit
    /// come back paused (the manager's own, with their partial file) or failed
    /// as interrupted; returns the partial files nothing can resume.
    pub fn load(raw: &[u8], exists: impl Fn(&Path) -> bool) -> (Book, Vec<PathBuf>) {
        let file: FileLayout = serde_json::from_slice(raw).unwrap_or_default();
        let mut orphans = Vec::new();
        let mut entries = file.downloads;
        for e in entries.iter_mut() {
            if !matches!(e.status, Status::Queued | Status::Downloading) {
                continue;
            }
            let part = e.part().filter(|p| exists(p));
            if e.status == Status::Downloading && e.pausable() && part.is_some() && e.retryable() {
                e.status = Status::Paused;
            } else if e.status == Status::Queued && e.retryable() && e.path.as_os_str().is_empty() {
                // never started: still waiting
            } else {
                orphans.extend(part);
                e.status = Status::Failed;
                e.error = INTERRUPTED.into();
            }
        }
        entries.retain(|e| e.id != 0);
        let next = entries.iter().map(|e| e.id).max().unwrap_or(0).max(file.next);
        let mut book = Book { entries, next, urls: HashMap::new() };
        orphans.extend(book.trim());
        (book, orphans)
    }

    /// The list file (at most [`KEEP`] entries).
    pub fn to_json(&self) -> Vec<u8> {
        let file = FileLayout { version: FILE_VERSION, next: self.next, downloads: self.entries.clone() };
        serde_json::to_vec_pretty(&file).unwrap_or_default()
    }

    pub fn entries(&self) -> &[Entry] {
        &self.entries
    }

    pub fn get(&self, id: u64) -> Option<&Entry> {
        self.entries.iter().find(|e| e.id == id)
    }

    fn get_mut(&mut self, id: u64) -> Option<&mut Entry> {
        self.entries.iter_mut().find(|e| e.id == id)
    }

    /// The URL to fetch for `id` (the full one of this run when known).
    pub fn fetch_url(&self, id: u64) -> Option<String> {
        self.urls.get(&id).cloned().or_else(|| self.get(id).map(|e| e.url.clone())).filter(|u| !u.is_empty())
    }

    /// Adds a download (newest first); returns its id and the partial files
    /// of entries dropped beyond [`KEEP`].
    pub fn add(&mut self, new: New, now: u64) -> (u64, Vec<PathBuf>) {
        self.next += 1;
        let id = self.next;
        let finished = if new.status.finished() { now } else { 0 };
        let received = if new.status == Status::Done { new.total.unwrap_or(0) } else { 0 };
        if !new.url.is_empty() {
            self.urls.insert(id, new.url.clone());
        }
        self.entries.insert(
            0,
            Entry {
                id,
                name: new.name,
                source: new.source,
                origin: new.origin,
                url: public_url(&new.url),
                kind: new.kind,
                path: new.path,
                received,
                total: new.total,
                status: new.status,
                started: now,
                finished,
                sample: (now, 0),
                ..Default::default()
            },
        );
        (id, self.trim())
    }

    /// Drops the oldest entries that are not running beyond [`KEEP`];
    /// returns the partial files of dropped paused ones.
    pub fn trim(&mut self) -> Vec<PathBuf> {
        let mut parts = Vec::new();
        while self.entries.len() > KEEP {
            let Some(i) = self.entries.iter().rposition(|e| e.status.finished() || e.status == Status::Paused) else { break };
            let e = self.entries.remove(i);
            self.urls.remove(&e.id);
            if e.status == Status::Paused {
                parts.extend(e.part());
            }
        }
        parts
    }

    /// The next queued download to start, oldest first, while fewer than
    /// [`MAX_ACTIVE`] run.
    pub fn next_queued(&self) -> Option<u64> {
        let running = self.entries.iter().filter(|e| e.status == Status::Downloading).count();
        if running >= MAX_ACTIVE {
            return None;
        }
        self.entries.iter().rev().find(|e| e.status == Status::Queued).map(|e| e.id)
    }

    /// Queued -> downloading.
    pub fn begin(&mut self, id: u64, now: u64) -> bool {
        match self.get_mut(id) {
            Some(e) if e.status == Status::Queued => {
                e.status = Status::Downloading;
                e.error.clear();
                e.speed = 0;
                e.sample = (now, e.received);
                true
            }
            _ => false,
        }
    }

    /// A destination is taken by a download that is not over (its file or
    /// its `.part` must not be picked again).
    pub fn taken(&self, path: &Path) -> bool {
        self.entries.iter().any(|e| !e.status.finished() && e.path == path)
    }

    /// The server named the file: its destination.
    pub fn named(&mut self, id: u64, path: &Path) {
        if let Some(e) = self.get_mut(id) {
            e.path = path.to_path_buf();
            if let Some(n) = path.file_name() {
                e.name = n.to_string_lossy().into_owned();
            }
        }
    }

    /// Bytes so far; the speed is smoothed over samples at least 500 ms apart.
    pub fn progress(&mut self, id: u64, received: u64, total: Option<u64>, now: u64) {
        let Some(e) = self.get_mut(id) else { return };
        if e.status != Status::Downloading {
            return;
        }
        if received < e.received {
            // restarted from the beginning (the server ignored the range)
            e.sample = (now, received);
            e.speed = 0;
        }
        e.received = received;
        if total.is_some() {
            e.total = total;
        }
        let (t0, r0) = e.sample;
        let dt = now.saturating_sub(t0);
        if dt >= 500 {
            let now_speed = received.saturating_sub(r0) * 1000 / dt;
            e.speed = if e.speed == 0 { now_speed } else { (e.speed * 7 + now_speed * 3) / 10 };
            e.sample = (now, received);
        }
    }

    /// A job ended. Only a running download changes (a cancel or pause the
    /// person asked for may have ended it already).
    pub fn end(&mut self, id: u64, outcome: Outcome, now: u64) -> bool {
        let Some(e) = self.get_mut(id) else { return false };
        if e.status != Status::Downloading {
            return false;
        }
        e.speed = 0;
        match outcome {
            Outcome::Done => {
                e.status = Status::Done;
                e.total = Some(e.total.unwrap_or(e.received).max(e.received));
                e.finished = now;
            }
            Outcome::Paused => e.status = Status::Paused,
            Outcome::Cancelled => {
                e.status = Status::Cancelled;
                e.finished = now;
            }
            Outcome::Failed(err) => {
                e.status = Status::Failed;
                e.error = err;
                e.finished = now;
            }
        }
        true
    }

    /// A person's action on an entry; the error is shown as is.
    pub fn act(&mut self, id: u64, action: Action, now: u64) -> Result<Effect, String> {
        let e = self.get_mut(id).ok_or("This download is no longer in the list.")?;
        let mut fx = Effect::default();
        match (action, e.status) {
            (Action::Pause, Status::Downloading) if e.pausable() => fx.signal = Some(PAUSE),
            (Action::Pause, Status::Queued) if e.pausable() => e.status = Status::Paused,
            (Action::Resume, Status::Paused) => {
                e.status = Status::Queued;
                fx.schedule = true;
            }
            (Action::Cancel, Status::Downloading) if e.cancellable() => fx.signal = Some(CANCEL),
            (Action::Cancel, Status::Queued | Status::Paused) => {
                fx.delete = e.part();
                e.status = Status::Cancelled;
                e.finished = now;
                e.speed = 0;
            }
            (Action::Retry, Status::Failed | Status::Cancelled) if e.retryable() => {
                e.status = Status::Queued;
                e.kind = kind::APP.into();
                e.received = 0;
                e.total = None;
                e.error.clear();
                e.started = now;
                e.finished = 0;
                // a fresh name: the file may exist by now
                e.path = PathBuf::new();
                fx.schedule = true;
            }
            (Action::Remove, s) if s.finished() || s == Status::Paused => {
                if s == Status::Paused {
                    fx.delete = e.part();
                }
                self.entries.retain(|x| x.id != id);
                self.urls.remove(&id);
            }
            _ => return Err("Not possible for this download now.".into()),
        }
        Ok(fx)
    }

    /// "Clear finished": drops every entry that is over; returns how many.
    pub fn clear_finished(&mut self) -> usize {
        let before = self.entries.len();
        let urls = &mut self.urls;
        self.entries.retain(|e| {
            let keep = !e.status.finished();
            if !keep {
                urls.remove(&e.id);
            }
            keep
        });
        before - self.entries.len()
    }

    /// Paused downloads show the size of their partial file (it may have
    /// grown after the list was last written).
    pub fn paused_sizes(&mut self, size: impl Fn(&Path) -> Option<u64>) {
        for e in self.entries.iter_mut().filter(|e| e.status == Status::Paused) {
            if let Some(n) = e.part().and_then(|p| size(&p)) {
                e.received = n;
            }
        }
    }

    /// Running and waiting downloads (the tray), newest first.
    pub fn active(&self) -> impl Iterator<Item = &Entry> {
        self.entries.iter().filter(|e| matches!(e.status, Status::Queued | Status::Downloading | Status::Paused))
    }

    /// Progress of everything that runs: (count, fraction when every running
    /// download knows its size).
    pub fn summary(&self) -> (usize, Option<f64>) {
        let running: Vec<&Entry> = self.entries.iter().filter(|e| matches!(e.status, Status::Queued | Status::Downloading)).collect();
        if running.is_empty() {
            return (0, None);
        }
        let mut done = 0u64;
        let mut total = 0u64;
        for e in &running {
            match e.total {
                Some(t) if t > 0 => {
                    done += e.received.min(t);
                    total += t;
                }
                _ => return (running.len(), None),
            }
        }
        (running.len(), Some(done as f64 / total as f64))
    }
}

/// Percent for a row (None: size unknown).
pub fn percent(e: &Entry) -> Option<u8> {
    match (e.status, e.total) {
        (Status::Done, _) => Some(100),
        (_, Some(t)) if t > 0 => Some(((e.received.min(t) as f64 / t as f64) * 100.0).floor() as u8),
        _ => None,
    }
}

// ------------------------------------------------------------ streaming

pub const RUN: u8 = 0;
pub const PAUSE: u8 = 1;
pub const CANCEL: u8 = 2;

/// A running job's stop switch: [`Control::stop`] wakes the job even while
/// it waits for the network.
#[derive(Default)]
pub struct Control {
    flag: AtomicU8,
    wake: tokio::sync::Notify,
}

impl Control {
    pub fn stop(&self, how: u8) {
        self.flag.store(how, Ordering::SeqCst);
        self.wake.notify_one();
    }

    pub fn state(&self) -> u8 {
        self.flag.load(Ordering::SeqCst)
    }

    /// Runs `fut` unless the job is stopped first (None: stopped).
    pub async fn or_stop<F: std::future::Future>(&self, fut: F) -> Option<F::Output> {
        if self.state() != RUN {
            return None;
        }
        let stop = std::pin::pin!(self.wake.notified());
        let fut = std::pin::pin!(fut);
        match futures_util::future::select(fut, stop).await {
            futures_util::future::Either::Left((out, _)) => Some(out),
            futures_util::future::Either::Right(_) => None,
        }
    }
}

/// Where a response starts: `offset` when it answers a range request with
/// that range (206 and a matching Content-Range), else 0. The total size
/// comes from Content-Range or Content-Length.
pub fn range_start(status: u16, content_range: Option<&str>, content_length: Option<u64>, offset: u64) -> Result<(u64, Option<u64>), String> {
    if status != 206 {
        return Ok((0, content_length));
    }
    // "bytes 100-199/200" (or "/*")
    let spec = content_range.and_then(|v| v.trim().strip_prefix("bytes ")).unwrap_or("");
    let (range, size) = spec.split_once('/').unwrap_or((spec, "*"));
    let start = range.split_once('-').and_then(|(a, _)| a.trim().parse::<u64>().ok());
    if start != Some(offset) {
        return Err("The server sent a different part of the file.".into());
    }
    let total = size.trim().parse::<u64>().ok().or_else(|| content_length.map(|l| l + offset));
    Ok((offset, total))
}

/// Why [`stream`] stopped early.
#[derive(Debug, PartialEq, Eq)]
pub enum Stop {
    Paused,
    Cancelled,
    Failed(String),
}

/// Streams a successful `response` into `dest`'s `.part` file, from
/// `start` (appended to the partial file of a paused download) or from the
/// beginning, then moves it over `dest`. `progress(received, total)` runs
/// after each chunk. Paused: the partial file stays for resume; cancelled
/// or failed: it is deleted.
pub async fn stream(
    mut response: reqwest::Response,
    dest: &Path,
    start: u64,
    total: Option<u64>,
    control: &Control,
    mut progress: impl FnMut(u64, Option<u64>),
) -> Result<u64, Stop> {
    let part = part_path(dest);
    let disk = |e: std::io::Error| Stop::Failed(format!("{}: {e}", dest.display()));
    let mut file = if start > 0 {
        std::fs::OpenOptions::new().append(true).open(&part).map_err(disk)?
    } else {
        std::fs::File::create(&part).map_err(disk)?
    };
    let mut received = start;
    let drop_part = |file: std::fs::File| {
        drop(file);
        let _ = std::fs::remove_file(&part);
    };
    progress(received, total);
    loop {
        let next = match control.or_stop(response.chunk()).await {
            Some(n) => n,
            None => {
                return Err(match control.state() {
                    PAUSE => {
                        let _ = file.flush();
                        Stop::Paused
                    }
                    _ => {
                        drop_part(file);
                        Stop::Cancelled
                    }
                })
            }
        };
        match next {
            Ok(Some(chunk)) => {
                if let Err(e) = file.write_all(&chunk) {
                    drop_part(file);
                    return Err(disk(e));
                }
                received += chunk.len() as u64;
                progress(received, total);
            }
            Ok(None) => break,
            Err(e) => {
                drop_part(file);
                return Err(Stop::Failed(crate::downloads::net_error(&e)));
            }
        }
    }
    if let Some(t) = total.filter(|t| received < *t) {
        drop_part(file);
        return Err(Stop::Failed(format!("the connection closed after {received} of {t} bytes")));
    }
    let synced = file.sync_all();
    drop(file);
    if let Err(e) = synced.and_then(|_| std::fs::rename(&part, dest)) {
        let _ = std::fs::remove_file(&part);
        return Err(disk(e));
    }
    Ok(received)
}

// ------------------------------------------------------------ tray badge

/// ARK's accent (desktop.css --accent) and the badge's track.
const ACCENT: [u8; 3] = [0x25, 0x63, 0xeb];
const TRACK: [u8; 3] = [0xd5, 0xde, 0xec];

/// The tray icon with a progress badge in its lower right corner: a pie
/// filled to `fraction`, or (size unknown) a quarter turned by `frame`.
/// `rgba` is `width` x `height` RGBA pixels.
pub fn badge(rgba: &[u8], width: u32, height: u32, fraction: Option<f64>, frame: u8) -> Vec<u8> {
    let mut out = rgba.to_vec();
    let (w, h) = (width as f64, height as f64);
    let size = w.min(h);
    let r = size * 0.29;
    let (cx, cy) = (w - r - size * 0.02, h - r - size * 0.02);
    let ring = (size * 0.06).max(1.0);
    let full = std::f64::consts::TAU;
    let (from, to) = match fraction {
        Some(f) => (0.0, f.clamp(0.0, 1.0) * full),
        None => {
            let a = (frame % 4) as f64 * full / 4.0;
            (a, a + full / 4.0)
        }
    };
    for y in 0..height {
        for x in 0..width {
            let dx = x as f64 + 0.5 - cx;
            let dy = y as f64 + 0.5 - cy;
            let d = (dx * dx + dy * dy).sqrt();
            if d > r {
                continue;
            }
            // clockwise from 12 o'clock
            let mut angle = dx.atan2(-dy);
            if angle < 0.0 {
                angle += full;
            }
            let inside = if to - from >= full {
                true
            } else if to <= full {
                angle >= from && angle < to
            } else {
                angle >= from || angle < to - full
            };
            let color = if d > r - ring { [255, 255, 255] } else if inside { ACCENT } else { TRACK };
            let i = ((y * width + x) * 4) as usize;
            if i + 3 < out.len() {
                out[i..i + 3].copy_from_slice(&color);
                out[i + 3] = 255;
            }
        }
    }
    out
}

/// What the tray badge shows, to skip redrawing the same picture:
/// None (no badge), or an eighth step of the progress / a spinner frame.
pub fn badge_key(summary: (usize, Option<f64>), frame: u8) -> Option<(u8, bool)> {
    match summary {
        (0, _) => None,
        (_, Some(f)) => Some(((f.clamp(0.0, 1.0) * 8.0).floor() as u8, true)),
        (_, None) => Some((frame % 4, false)),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn new(name: &str) -> New {
        New {
            name: name.into(),
            source: "ARK_Develop".into(),
            origin: "https://ark.example.com".into(),
            url: format!("https://ark.example.com/api/export?project=p1&token=s3cret&name={name}"),
            kind: kind::APP.into(),
            ..Default::default()
        }
    }

    #[test]
    fn a_download_runs_through_its_states() {
        let mut b = Book::default();
        let (id, dropped) = b.add(new("a.zip"), 1000);
        assert!(dropped.is_empty());
        assert_eq!(b.get(id).unwrap().status, Status::Queued);
        assert_eq!(b.next_queued(), Some(id));
        assert!(b.begin(id, 1000));
        assert!(!b.begin(id, 1000), "only once");
        b.named(id, Path::new("/dl/ARK_Develop.ark.zip"));
        assert_eq!(b.get(id).unwrap().name, "ARK_Develop.ark.zip");
        assert!(b.taken(Path::new("/dl/ARK_Develop.ark.zip")));
        b.progress(id, 500, Some(2000), 1600);
        assert_eq!(percent(b.get(id).unwrap()), Some(25));
        assert_eq!(b.summary(), (1, Some(0.25)));
        assert!(b.end(id, Outcome::Done, 2000));
        let e = b.get(id).unwrap();
        assert_eq!((e.status, e.finished, e.total), (Status::Done, 2000, Some(2000)));
        assert!(!b.taken(Path::new("/dl/ARK_Develop.ark.zip")), "a finished file may be named again (as name (1))");
        assert!(!b.end(id, Outcome::Failed("late".into()), 2100), "ended once");
        assert_eq!(b.summary(), (0, None));
    }

    #[test]
    fn at_most_three_run_at_once_oldest_first() {
        let mut b = Book::default();
        let ids: Vec<u64> = (0..5).map(|i| b.add(new(&format!("{i}.zip")), i).0).collect();
        let mut started = Vec::new();
        while let Some(id) = b.next_queued() {
            b.begin(id, 10);
            started.push(id);
        }
        assert_eq!(started, ids[..MAX_ACTIVE].to_vec());
        b.end(ids[0], Outcome::Failed("x".into()), 20);
        assert_eq!(b.next_queued(), Some(ids[3]));
    }

    #[test]
    fn pause_resume_cancel_retry_remove() {
        let mut b = Book::default();
        let (id, _) = b.add(new("a.zip"), 0);
        b.begin(id, 0);
        b.named(id, Path::new("/dl/a.zip"));
        // pausing a running download signals its job, which ends it
        assert_eq!(b.act(id, Action::Pause, 1).unwrap().signal, Some(PAUSE));
        assert_eq!(b.get(id).unwrap().status, Status::Downloading);
        b.progress(id, 300, Some(1000), 1);
        b.end(id, Outcome::Paused, 2);
        assert_eq!(b.get(id).unwrap().status, Status::Paused);
        assert!(b.act(id, Action::Pause, 3).is_err());
        assert!(b.act(id, Action::Retry, 3).is_err(), "resume, not retry");
        // resume keeps the bytes (the job asks for the rest)
        assert!(b.act(id, Action::Resume, 4).unwrap().schedule);
        assert_eq!((b.get(id).unwrap().status, b.get(id).unwrap().received), (Status::Queued, 300));
        // cancel while queued or paused: no job runs, the partial file goes
        let fx = b.act(id, Action::Cancel, 5).unwrap();
        assert_eq!(fx.delete, Some(PathBuf::from("/dl/a.zip.part")));
        assert_eq!(b.get(id).unwrap().status, Status::Cancelled);
        // retry starts over under a fresh name
        assert!(b.act(id, Action::Retry, 6).unwrap().schedule);
        let e = b.get(id).unwrap();
        assert_eq!((e.status, e.received, e.total, e.path.as_os_str().is_empty()), (Status::Queued, 0, None, true));
        assert!(b.act(id, Action::Remove, 7).is_err(), "cancel first");
        b.begin(id, 8);
        assert_eq!(b.act(id, Action::Cancel, 9).unwrap().signal, Some(CANCEL));
        b.end(id, Outcome::Cancelled, 10);
        assert_eq!(b.act(id, Action::Remove, 11).unwrap(), Effect::default());
        assert!(b.get(id).is_none());
        assert!(b.act(id, Action::Retry, 12).is_err());
    }

    #[test]
    fn what_each_kind_allows() {
        let mut b = Book::default();
        let (web, _) = b.add(New { kind: kind::WEBVIEW.into(), status: Status::Downloading, ..new("w.zip") }, 0);
        assert!(b.act(web, Action::Cancel, 1).is_err(), "the webview's own download cannot be stopped");
        assert!(b.act(web, Action::Pause, 1).is_err());
        let (page, _) = b.add(New { kind: kind::PAGE.into(), status: Status::Downloading, ..new("p.zip") }, 0);
        assert!(b.act(page, Action::Pause, 1).is_err(), "no pause for the Save as route");
        assert_eq!(b.act(page, Action::Cancel, 1).unwrap().signal, Some(CANCEL));
        let (bytes, _) = b.add(New { kind: kind::BYTES.into(), url: String::new(), status: Status::Done, total: Some(5), ..new("run.log") }, 0);
        let e = b.get(bytes).unwrap();
        assert_eq!((e.status, e.received), (Status::Done, 5));
        assert!(!e.retryable());
        let (blob, _) = b.add(New { kind: kind::WEBVIEW.into(), url: "blob:http://127.0.0.1:1/x".into(), status: Status::Failed, ..new("b") }, 0);
        assert!(b.act(blob, Action::Retry, 1).is_err(), "a blob: URL cannot be fetched again");
        b.end(web, Outcome::Failed("x".into()), 2);
        assert!(b.act(web, Action::Retry, 3).unwrap().schedule, "the webview's URL can");
        assert_eq!(b.get(web).unwrap().kind, kind::APP, "fetched by the manager this time");
    }

    #[test]
    fn speed_is_smoothed() {
        let mut b = Book::default();
        let (id, _) = b.add(new("a"), 0);
        b.begin(id, 0);
        b.progress(id, 100, None, 200);
        assert_eq!(b.get(id).unwrap().speed, 0, "too early for a sample");
        b.progress(id, 1000, None, 1000);
        assert_eq!(b.get(id).unwrap().speed, 1000);
        b.progress(id, 3000, None, 2000);
        assert_eq!(b.get(id).unwrap().speed, (1000 * 7 + 2000 * 3) / 10);
        b.end(id, Outcome::Paused, 2100);
        assert_eq!(b.get(id).unwrap().speed, 0);
    }

    #[test]
    fn the_list_keeps_fifty_and_never_drops_running_ones() {
        let mut b = Book::default();
        let (running, _) = b.add(new("running"), 0);
        b.begin(running, 0);
        let (paused, _) = b.add(new("paused"), 1);
        b.begin(paused, 1);
        b.named(paused, Path::new("/dl/paused.zip"));
        b.end(paused, Outcome::Paused, 1);
        let mut dropped = Vec::new();
        for i in 0..KEEP {
            let (id, d) = b.add(New { status: Status::Done, ..new(&format!("{i}")) }, 10 + i as u64);
            assert!(id > paused);
            dropped.extend(d);
        }
        assert_eq!(b.entries().len(), KEEP);
        assert!(b.get(running).is_some(), "running: kept");
        assert!(b.get(paused).is_none(), "the oldest not running goes first");
        assert_eq!(dropped, vec![PathBuf::from("/dl/paused.zip.part")]);
        assert_eq!(b.clear_finished(), KEEP - 1);
        assert_eq!(b.entries().len(), 1);
    }

    #[test]
    fn the_list_file_survives_a_restart() {
        let mut b = Book::default();
        let (done, _) = b.add(New { status: Status::Done, path: "/dl/done.zip".into(), total: Some(9), ..new("done.zip") }, 1);
        let (paused, _) = b.add(new("paused.zip"), 2);
        b.begin(paused, 2);
        b.named(paused, Path::new("/dl/paused.zip"));
        b.end(paused, Outcome::Paused, 3);
        let (cut, _) = b.add(new("cut.zip"), 4);
        b.begin(cut, 4);
        b.named(cut, Path::new("/dl/cut.zip"));
        let (gone, _) = b.add(new("gone.zip"), 5);
        b.begin(gone, 5);
        b.named(gone, Path::new("/dl/gone.zip"));
        let (waiting, _) = b.add(new("waiting.zip"), 6);
        let (page, _) = b.add(New { kind: kind::PAGE.into(), status: Status::Downloading, path: "/dl/page.zip".into(), ..new("page.zip") }, 7);
        let raw = b.to_json();
        let text = String::from_utf8(raw.clone()).unwrap();
        assert!(!text.contains("s3cret"), "no secrets in the list file");
        assert!(text.contains("project=p1"));

        let parts = ["/dl/paused.zip.part", "/dl/cut.zip.part", "/dl/page.zip.part"];
        let (back, orphans) = Book::load(&raw, |p| parts.iter().any(|x| Path::new(x) == p));
        let st = |id| back.get(id).unwrap().status;
        assert_eq!(st(done), Status::Done);
        assert_eq!(st(paused), Status::Paused);
        assert_eq!(st(cut), Status::Paused, "running at quit, partial file there: resume");
        assert_eq!((st(gone), back.get(gone).unwrap().error.as_str()), (Status::Failed, INTERRUPTED));
        assert_eq!(st(waiting), Status::Queued);
        assert_eq!(st(page), Status::Failed, "the Save as route cannot resume");
        assert_eq!(orphans, vec![PathBuf::from("/dl/page.zip.part")]);
        assert_eq!(back.fetch_url(cut).as_deref(), Some("https://ark.example.com/api/export?project=p1&name=cut.zip"));
        assert_eq!(b.fetch_url(cut).as_deref(), Some("https://ark.example.com/api/export?project=p1&token=s3cret&name=cut.zip"), "this run: the full URL");
        // ids keep counting up
        let mut back = back;
        assert!(back.add(new("x"), 9).0 > page);
        // a broken or missing file is an empty list
        assert!(Book::load(b"{not json", |_| false).0.entries().is_empty());
        assert!(Book::load(b"", |_| false).0.entries().is_empty());
    }

    #[test]
    fn public_urls() {
        assert_eq!(public_url("https://u:p@h.example/a?b=1&token=x&access_token=y&X-Amz-Signature=z#f"), "https://h.example/a?b=1");
        assert_eq!(public_url("https://h.example/api/export?format=project&project=p1"), "https://h.example/api/export?format=project&project=p1");
        assert_eq!(public_url("https://h.example/f?sig=1"), "https://h.example/f");
        assert_eq!(public_url("blob:http://127.0.0.1:1/4f"), "blob:http://127.0.0.1:1/4f");
        assert_eq!(public_url("not a url"), "");
    }

    #[test]
    fn ranges() {
        assert_eq!(range_start(200, None, Some(10), 0), Ok((0, Some(10))));
        assert_eq!(range_start(200, None, Some(10), 4), Ok((0, Some(10))), "range ignored: from the start");
        assert_eq!(range_start(206, Some("bytes 4-9/10"), Some(6), 4), Ok((4, Some(10))));
        assert_eq!(range_start(206, Some("bytes 4-9/*"), Some(6), 4), Ok((4, Some(10))));
        assert!(range_start(206, Some("bytes 0-9/10"), Some(10), 4).is_err());
        assert!(range_start(206, None, Some(10), 4).is_err());
    }

    #[test]
    fn badge_draws_a_pie_in_the_corner() {
        let (w, h) = (64u32, 64u32);
        let icon = vec![9u8; (w * h * 4) as usize];
        let px = |img: &[u8], x: u32, y: u32| {
            let i = ((y * w + x) * 4) as usize;
            [img[i], img[i + 1], img[i + 2]]
        };
        let half = badge(&icon, w, h, Some(0.5), 0);
        assert_eq!(half.len(), icon.len());
        assert_eq!(px(&half, 2, 2), [9, 9, 9], "the icon itself is untouched");
        let r = 64.0 * 0.29;
        let (cx, cy) = (64.0 - r - 1.28, 64.0 - r - 1.28);
        let right = ((cx + r / 2.0) as u32, cy as u32);
        let left = ((cx - r / 2.0) as u32, cy as u32);
        assert_eq!(px(&half, right.0, right.1), ACCENT, "the right half is filled");
        assert_eq!(px(&half, left.0, left.1), TRACK, "the left half is not");
        let full = badge(&icon, w, h, Some(1.0), 0);
        assert_eq!(px(&full, left.0, left.1), ACCENT);
        let spin = badge(&icon, w, h, None, 2);
        let below = (cx as u32 - 1, (cy + r / 2.0) as u32);
        assert_eq!(px(&spin, below.0, below.1), ACCENT, "frame 2: the quarter from 6 o'clock");
        assert_eq!(px(&spin, right.0, right.1), TRACK);
        assert_eq!(badge_key((0, None), 1), None);
        assert_eq!(badge_key((2, Some(0.5)), 1), Some((4, true)));
        assert_eq!(badge_key((1, None), 5), Some((1, false)));
    }

    // stream() against a local HTTP server: whole file, resume with a
    // range, pause, cancel and a cut connection.
    fn serve(responses: Vec<Vec<u8>>) -> (String, std::sync::mpsc::Receiver<String>) {
        use std::io::Read;
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let (tx, rx) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            for resp in responses {
                let (mut s, _) = listener.accept().unwrap();
                let mut buf = [0u8; 4096];
                let n = s.read(&mut buf).unwrap_or(0);
                let _ = tx.send(String::from_utf8_lossy(&buf[..n]).to_string());
                let _ = s.write_all(&resp);
            }
        });
        (format!("http://{addr}/file.bin"), rx)
    }

    fn http_response(status: &str, headers: &str, body: &[u8]) -> Vec<u8> {
        let mut out = format!("HTTP/1.1 {status}\r\n{headers}Connection: close\r\n\r\n").into_bytes();
        out.extend_from_slice(body);
        out
    }

    #[test]
    fn stream_pause_resume_cancel() {
        let rt = tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap();
        let body: Vec<u8> = (0..200_000u32).map(|i| (i % 251) as u8).collect();
        let full = http_response("200 OK", &format!("Content-Length: {}\r\n", body.len()), &body);
        let rest = &body[1000..];
        let ranged = http_response(
            "206 Partial Content",
            &format!("Content-Length: {}\r\nContent-Range: bytes 1000-{}/{}\r\n", rest.len(), body.len() - 1, body.len()),
            rest,
        );
        let cut = http_response("200 OK", "Content-Length: 1000\r\n", &[7u8; 10]);
        let (url, requests) = serve(vec![full.clone(), ranged, full, cut]);
        let dir = std::env::temp_dir().join(format!("ark-dm-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let _ = rustls::crypto::ring::default_provider().install_default();
        let client = reqwest::Client::builder().no_proxy().build().unwrap();
        rt.block_on(async {
            // 1. paused after the first chunk: the partial file stays
            let dest = dir.join("file.bin");
            let control = Control::default();
            let resp = client.get(&url).send().await.unwrap();
            let got = stream(resp, &dest, 0, Some(body.len() as u64), &control, |r, _| {
                if r > 0 {
                    control.stop(PAUSE);
                }
            })
            .await;
            assert_eq!(got, Err(Stop::Paused));
            assert!(!dest.exists());
            let part = part_path(&dest);
            assert!(part.is_file(), "kept for resume");
            // keep exactly the first 1000 bytes, as if paused there
            std::fs::write(&part, &body[..1000]).unwrap();
            let _ = requests.recv().unwrap();

            // 2. resume with a range: appended, then moved into place
            let control = Control::default();
            let resp = client.get(&url).header("Range", "bytes=1000-").send().await.unwrap();
            let cr = resp.headers().get("content-range").and_then(|v| v.to_str().ok()).map(String::from);
            let (start, total) = range_start(resp.status().as_u16(), cr.as_deref(), resp.content_length(), 1000).unwrap();
            assert_eq!((start, total), (1000, Some(body.len() as u64)));
            let mut seen = Vec::new();
            let n = stream(resp, &dest, start, total, &control, |r, t| seen.push((r, t))).await.unwrap();
            assert_eq!(n, body.len() as u64);
            assert_eq!(std::fs::read(&dest).unwrap(), body);
            assert_eq!(seen.first(), Some(&(1000, total)));
            assert!(!part.exists());
            assert!(requests.recv().unwrap().to_ascii_lowercase().contains("range: bytes=1000-"));

            // 3. cancelled while waiting: no file left
            let dest = dir.join("cancel.bin");
            let control = Control::default();
            control.stop(CANCEL);
            let resp = client.get(&url).send().await.unwrap();
            assert_eq!(stream(resp, &dest, 0, None, &control, |_, _| {}).await, Err(Stop::Cancelled));
            assert!(!dest.exists() && !part_path(&dest).exists());
            assert_eq!(control.or_stop(async { 1 }).await, None);

            // 4. the connection closes early: failed, no file
            let dest = dir.join("cut.bin");
            let resp = client.get(&url).send().await.unwrap();
            match stream(resp, &dest, 0, Some(1000), &Control::default(), |_, _| {}).await {
                Err(Stop::Failed(_)) => {}
                other => panic!("cut connection: {other:?}"),
            }
            assert!(!dest.exists() && !part_path(&dest).exists());
        });
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_stop_wakes_a_waiting_job() {
        let rt = tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap();
        let control = std::sync::Arc::new(Control::default());
        let c2 = control.clone();
        std::thread::spawn(move || {
            std::thread::sleep(std::time::Duration::from_millis(50));
            c2.stop(PAUSE);
        });
        let waited = rt.block_on(control.or_stop(futures_util::future::pending::<()>()));
        assert_eq!(waited, None);
        assert_eq!(control.state(), PAUSE);
    }
}
