// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Hardware- & runtime-adaptive muted autoplay for video previews.
// - Computes a safe ceiling from CPU cores, memory, viewport, and HTTP transport
//   (HTTP/2+3 & loopback scale up to 4 streams; HTTP/1.1 remote caps at 2 so
//   4/6 origin sockets always stay free for API calls and page reload).
// - Runs a closed-loop AIMD governor ONLY while videos are actively playing:
//   monitors rAF frame jank, video decoder dropped frames, stream stalls, and
//   recent API RTT; ramps up smoothly when headroom is ample and steps down
//   immediately on pressure.
// - Immediately aborts active streams on reload, manual sync, UI mode switch,
//   or route change so navigation never stalls.
import { syncState } from "./api.js";
import { isLoopbackHost } from "./rich-model.js";
import {
  isMultiplexedProtocol,
  videoPreviewBudget,
  stepAdaptiveBudget,
  pickPreviewCandidates,
} from "./video-preview-model.js";

const entries = new Map(); // Element -> state
const BOOT_QUIET_MS = 400;
const HEAVY_SYNC_THRESHOLD = 4; // Normal 1–3 background polls never interrupt playback.
const SAMPLE_WINDOW_MS = 2000;
const STALL_THRESHOLD_MS = 1200;
const bootAt = Date.now();
let seq = 0;
let observer = null;
let scheduleTimer = 0;
let idleHandle = 0;
let listenersInstalled = false;
let unloading = false;
let yieldUntil = 0;

// Adaptive governor runtime state
let adaptiveTarget = 0;
let lastScaleUpAt = 0;
let cooldownUntil = 0;
let lastReason = "init";
let lastVisibleCandidates = 0;
let cachedProtocol = null;

// Lightweight rAF telemetry (runs ONLY while >= 1 preview is playing)
let monitorRaf = 0;
let monitorWindowStart = 0;
let lastRafAt = 0;
let winMaxFrameMs = 0;
let winJankFrames = 0;

function detectProtocol() {
  if (cachedProtocol !== null) return cachedProtocol;
  try {
    const nav = performance?.getEntriesByType?.("navigation")?.[0];
    cachedProtocol = String(nav?.nextHopProtocol || "").toLowerCase();
  } catch {
    cachedProtocol = "";
  }
  return cachedProtocol;
}

function isHeavySyncBusy() {
  return unloading || Date.now() < yieldUntil || Number(syncState?.syncing || 0) >= HEAVY_SYNC_THRESHOLD;
}

function currentEnv() {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return { ceiling: 0, protocol: "", multiplexed: false, cores: 0, mem: 0 };
  }
  const conn = navigator?.connection || navigator?.mozConnection || navigator?.webkitConnection || null;
  const reducedMotion = Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches);
  const protocol = detectProtocol();
  const multiplexed = isMultiplexedProtocol(protocol);
  const cores = Number(navigator?.hardwareConcurrency) || 0;
  const mem = Number(navigator?.deviceMemory) || 0;
  const ceiling = videoPreviewBudget({
    visible: document.visibilityState !== "hidden",
    reducedMotion,
    saveData: Boolean(conn?.saveData),
    effectiveType: conn?.effectiveType || "",
    downlink: Number(conn?.downlink) || 0,
    deviceMemory: mem,
    hardwareConcurrency: cores,
    viewportWidth: window.innerWidth || 1280,
    isLoopback: isLoopbackHost(window.location?.hostname || ""),
    multiplexed,
    syncBusy: isHeavySyncBusy(),
  });
  return { ceiling, protocol, multiplexed, cores, mem };
}

function activeVideoStates() {
  const list = [];
  for (const state of entries.values()) {
    if (state.playing && state.video && state.target.isConnected) list.push(state);
  }
  return list;
}

function publishDiagnostics(env, activeCount) {
  if (typeof window === "undefined") return;
  window.__ARK_VIDEO_PREVIEW__ = {
    protocol: env.protocol || "unknown",
    multiplexed: env.multiplexed,
    cores: env.cores,
    deviceMemory: env.mem,
    ceiling: env.ceiling,
    target: adaptiveTarget,
    active: activeCount,
    visibleCandidates: lastVisibleCandidates,
    lastReason,
  };
}

function resetFrameWindow() {
  monitorWindowStart = 0;
  lastRafAt = 0;
  winMaxFrameMs = 0;
  winJankFrames = 0;
}

function stopTelemetryMonitor() {
  if (monitorRaf && typeof cancelAnimationFrame === "function") {
    cancelAnimationFrame(monitorRaf);
  }
  monitorRaf = 0;
  resetFrameWindow();
}

function sampleDecoderAndStalls(activeList, now) {
  let droppedFrames = 0;
  let totalFrames = 0;
  let stalledStreams = 0;
  for (const state of activeList) {
    const v = state.video;
    if (!v) continue;
    if (state.waitingSince && (now - state.waitingSince) >= STALL_THRESHOLD_MS) {
      stalledStreams += 1;
    }
    try {
      const q = v.getVideoPlaybackQuality?.();
      if (q && Number.isFinite(q.totalVideoFrames)) {
        const dt = Math.max(0, q.totalVideoFrames - (state.lastTotalFrames || 0));
        const dd = Math.max(0, (q.droppedVideoFrames || 0) - (state.lastDroppedFrames || 0));
        state.lastTotalFrames = q.totalVideoFrames;
        state.lastDroppedFrames = q.droppedVideoFrames || 0;
        totalFrames += dt;
        droppedFrames += dd;
      }
    } catch { /* ignore unsupported playback quality API */ }
  }
  return { droppedFrames, totalFrames, stalledStreams };
}

function evaluateAdaptiveWindow() {
  const activeList = activeVideoStates();
  const env = currentEnv();
  if (!activeList.length || !env.ceiling || document.visibilityState === "hidden") {
    stopTelemetryMonitor();
    publishDiagnostics(env, activeList.length);
    return;
  }
  const now = Date.now();
  const { droppedFrames, totalFrames, stalledStreams } = sampleDecoderAndStalls(activeList, now);
  const recentApiMs = (syncState?.lastApiAt && (now - syncState.lastApiAt) < 8000)
    ? Number(syncState.lastApiMs || 0)
    : 0;
  const prevTarget = adaptiveTarget;
  const step = stepAdaptiveBudget({
    current: adaptiveTarget,
    ceiling: env.ceiling,
    waitingCandidates: lastVisibleCandidates,
    activeCount: activeList.length,
    now,
    lastScaleUpAt,
    cooldownUntil,
    maxFrameMs: winMaxFrameMs,
    jankFrames: winJankFrames,
    droppedFrames,
    totalFrames,
    stalledStreams,
    recentApiMs,
  });
  adaptiveTarget = step.target;
  lastScaleUpAt = step.lastScaleUpAt;
  cooldownUntil = step.cooldownUntil;
  lastReason = step.reason;
  publishDiagnostics(env, activeList.length);
  if (adaptiveTarget !== prevTarget) {
    scheduleReconcile(100);
  }
}

function ensureTelemetryMonitor() {
  if (monitorRaf || typeof requestAnimationFrame !== "function" || unloading) return;
  if (document.visibilityState === "hidden") return;
  if (!activeVideoStates().length) return;
  resetFrameWindow();
  const tick = (ts) => {
    monitorRaf = 0;
    if (unloading || document.visibilityState === "hidden" || !activeVideoStates().length) {
      resetFrameWindow();
      return;
    }
    if (!monitorWindowStart) {
      monitorWindowStart = ts;
      lastRafAt = ts;
    } else {
      const dt = ts - lastRafAt;
      lastRafAt = ts;
      // Ignore huge pauses (>1500ms) caused by OS sleep or tab switching.
      if (dt > 0 && dt < 1500) {
        if (dt > winMaxFrameMs) winMaxFrameMs = dt;
        if (dt > 55) winJankFrames += 1;
      }
      if ((ts - monitorWindowStart) >= SAMPLE_WINDOW_MS) {
        evaluateAdaptiveWindow();
        monitorWindowStart = ts;
        winMaxFrameMs = 0;
        winJankFrames = 0;
      }
    }
    if (!unloading && activeVideoStates().length) {
      monitorRaf = requestAnimationFrame(tick);
    }
  };
  monitorRaf = requestAnimationFrame(tick);
}

function releaseAllPreviews({ abort = false } = {}) {
  stopTelemetryMonitor();
  for (const state of entries.values()) {
    cancelDetach(state);
    state.waitingSince = 0;
    if (abort && state.mode === "thumb") teardownThumbVideo(state);
    else pauseEntry(state);
  }
}

function installGlobalListeners() {
  if (listenersInstalled || typeof window === "undefined") return;
  listenersInstalled = true;
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") releaseAllPreviews({ abort: false });
    else {
      resetFrameWindow();
      scheduleReconcile(250);
    }
  });
  // Immediately abort every active preview socket on page reload/navigation
  // so WKWebView/Chrome never stalls reload behind video range streams.
  const onLeave = () => {
    unloading = true;
    releaseAllPreviews({ abort: true });
  };
  window.addEventListener("pagehide", onLeave);
  window.addEventListener("beforeunload", onLeave);
  window.addEventListener("pageshow", () => {
    unloading = false;
    resetFrameWindow();
    scheduleReconcile(350);
  });
  const yieldNow = (ms = 800) => {
    yieldUntil = Math.max(yieldUntil, Date.now() + ms);
    releaseAllPreviews({ abort: true });
    scheduleReconcile(ms + 80);
  };
  window.addEventListener("ark:manual-sync", () => yieldNow(1100));
  window.addEventListener("ark:ui-mode-changed", () => yieldNow(900));
  window.addEventListener("hashchange", () => yieldNow(650));
  // Only pause on genuine heavy bursts (>= 4 concurrent API requests); resume once settled.
  window.addEventListener("ark:syncing", () => {
    const n = Number(syncState?.syncing || 0);
    if (n >= HEAVY_SYNC_THRESHOLD) {
      releaseAllPreviews({ abort: false });
    } else if (n === 0 && entries.size > 0) {
      scheduleReconcile(220);
    }
  });
  window.addEventListener("resize", () => scheduleReconcile(180), { passive: true });
  document.addEventListener("scroll", () => scheduleReconcile(180), { capture: true, passive: true });
  const conn = navigator?.connection;
  conn?.addEventListener?.("change", () => scheduleReconcile(180));
}

function measureVisibility(el) {
  if (!el || !el.isConnected || typeof el.getBoundingClientRect !== "function") {
    return { visible: false, ratio: 0, midY: 0 };
  }
  const rect = el.getBoundingClientRect();
  if (rect.width <= 1 || rect.height <= 1) return { visible: false, ratio: 0, midY: 0 };
  let clipLeft = 0;
  let clipTop = 0;
  let clipRight = window.innerWidth || 1280;
  let clipBottom = window.innerHeight || 900;
  const strip = el.closest?.(".sf-media-strip, .needs-media, .inspector-media-track");
  if (strip && typeof strip.getBoundingClientRect === "function") {
    const sr = strip.getBoundingClientRect();
    clipLeft = Math.max(clipLeft, sr.left);
    clipTop = Math.max(clipTop, sr.top);
    clipRight = Math.min(clipRight, sr.right);
    clipBottom = Math.min(clipBottom, sr.bottom);
  }
  const interW = Math.max(0, Math.min(rect.right, clipRight) - Math.max(rect.left, clipLeft));
  const interH = Math.max(0, Math.min(rect.bottom, clipBottom) - Math.max(rect.top, clipTop));
  const area = rect.width * rect.height;
  const ratio = area > 0 ? (interW * interH) / area : 0;
  return {
    visible: ratio >= 0.15,
    ratio,
    midY: rect.top + rect.height / 2,
  };
}

function ensureObserver() {
  if (observer || typeof IntersectionObserver === "undefined") return observer;
  observer = new IntersectionObserver((ioEntries) => {
    let dirty = false;
    for (const io of ioEntries) {
      const state = entries.get(io.target);
      if (!state) continue;
      if (io.target.isConnected) state.seenConnected = true;
      state.visible = io.isIntersecting;
      state.ratio = io.intersectionRatio || 0;
      const rect = io.boundingClientRect;
      state.midY = rect ? rect.top + rect.height / 2 : 0;
      if (!io.isIntersecting) {
        pauseEntry(state);
        scheduleDetach(state);
      } else {
        cancelDetach(state);
      }
      dirty = true;
    }
    if (dirty) scheduleReconcile(160);
  }, { rootMargin: "20px 0px", threshold: [0, 0.2, 0.5] });
  return observer;
}

function cancelDetach(state) {
  if (state.detachTimer) {
    clearTimeout(state.detachTimer);
    state.detachTimer = 0;
  }
}

function scheduleDetach(state) {
  if (state.mode !== "thumb" || !state.video || state.detachTimer) return;
  state.detachTimer = setTimeout(() => {
    state.detachTimer = 0;
    if (state.visible && state.playing) return;
    teardownThumbVideo(state);
  }, 1200);
}

function teardownThumbVideo(state) {
  const v = state.video;
  if (!v) return;
  try {
    v.pause();
    v.removeAttribute("src");
    v.load?.();
  } catch { /* ignore */ }
  v.remove();
  state.video = null;
  state.playing = false;
  state.waitingSince = 0;
  state.lastTotalFrames = 0;
  state.lastDroppedFrames = 0;
  state.target.classList.remove("is-preview-playing");
}

function pauseEntry(state) {
  state.playing = false;
  state.waitingSince = 0;
  if (state.mode === "thumb") {
    state.target.classList.remove("is-preview-playing");
    if (state.video) {
      state.video.classList.remove("is-playing");
      try { state.video.pause(); } catch { /* ignore */ }
    }
    return;
  }
  if (state.mode === "inline" && !state.userOwned) {
    state.programmaticPause = true;
    try { state.video.pause(); } catch { /* ignore */ }
    setTimeout(() => { state.programmaticPause = false; }, 0);
  }
}

function bindPlaybackStallTrackers(v, state) {
  const markWaiting = () => {
    if (state.playing && !state.waitingSince) state.waitingSince = Date.now();
  };
  const clearWaiting = () => {
    state.waitingSince = 0;
  };
  v.addEventListener("waiting", markWaiting);
  v.addEventListener("stalled", markWaiting);
  v.addEventListener("playing", clearWaiting);
  v.addEventListener("timeupdate", () => {
    if (v.currentTime > 0 && !v.paused) state.waitingSince = 0;
  });
}

function startThumbEntry(state) {
  if (state.failed || !state.src || unloading) return;
  cancelDetach(state);
  let v = state.video;
  if (!v) {
    v = document.createElement("video");
    v.className = "ark-auto-preview-video";
    v.dataset.arkAutoPreview = "1";
    // Set autoplay/muted/playsinline before src (WebKit/WKWebView requirement).
    v.autoplay = true;
    v.muted = true;
    v.defaultMuted = true;
    v.loop = true;
    v.playsInline = true;
    v.setAttribute("autoplay", "");
    v.setAttribute("muted", "");
    v.setAttribute("loop", "");
    v.setAttribute("playsinline", "");
    v.setAttribute("webkit-playsinline", "");
    // Only actively chosen thumbnails mount a <video>; use preload="auto" so
    // WebKit/WKWebView buffers past metadata and starts playing reliably.
    v.preload = "auto";
    if (state.poster) v.poster = state.poster;
    const markLive = () => {
      if (!state.visible || !state.playing) return;
      state.waitingSince = 0;
      v.classList.add("is-playing");
      state.target.classList.add("is-preview-playing");
    };
    bindPlaybackStallTrackers(v, state);
    v.addEventListener("playing", markLive);
    v.addEventListener("timeupdate", () => {
      if (v.currentTime > 0 && !v.paused) markLive();
    });
    v.addEventListener("canplay", () => {
      if (state.visible && state.playing && v.paused && !isHeavySyncBusy()) {
        v.play?.()?.catch?.(() => {});
      }
    });
    v.addEventListener("error", () => {
      state.failed = true;
      teardownThumbVideo(state);
      scheduleReconcile(120);
    }, { once: true });
    v.src = state.src;
    state.video = v;
    state.lastTotalFrames = 0;
    state.lastDroppedFrames = 0;
    state.target.appendChild(v);
  }
  state.playing = true;
  if (v.readyState >= 2 && !v.paused) {
    v.classList.add("is-playing");
    state.target.classList.add("is-preview-playing");
    return;
  }
  const p = v.play?.();
  if (p && typeof p.catch === "function") {
    p.catch(() => {
      if (v.readyState >= 3) {
        state.playing = false;
        state.target.classList.remove("is-preview-playing");
      }
    });
  }
}

function startInlineEntry(state) {
  if (state.failed || state.userOwned || state.userPaused || unloading) return;
  const v = state.video;
  if (!v) return;
  v.muted = true;
  v.defaultMuted = true;
  v.playsInline = true;
  v.loop = true;
  v.setAttribute("muted", "");
  v.setAttribute("playsinline", "");
  v.setAttribute("webkit-playsinline", "");
  if (v.preload === "metadata" || v.preload === "none") v.preload = "auto";
  v.dataset.arkAutoPreview = "1";
  state.playing = true;
  const p = v.play?.();
  if (p && typeof p.catch === "function") {
    p.catch(() => {
      if (v.readyState >= 3) state.playing = false;
    });
  }
}

function reconcileNow() {
  const now = Date.now();
  for (const [el, state] of entries) {
    if (el.isConnected) {
      state.seenConnected = true;
      continue;
    }
    if (state.seenConnected || (now - state.createdAt > 5000)) {
      cancelDetach(state);
      if (state.mode === "thumb") teardownThumbVideo(state);
      observer?.unobserve(el);
      entries.delete(el);
    }
  }
  const bootRemaining = BOOT_QUIET_MS - (now - bootAt);
  if (bootRemaining > 0) {
    scheduleReconcile(bootRemaining);
    return;
  }
  const yieldRemaining = yieldUntil - now;
  if (yieldRemaining > 0) {
    for (const state of entries.values()) pauseEntry(state);
    scheduleReconcile(yieldRemaining + 40);
    return;
  }
  const env = currentEnv();
  if (!env.ceiling) {
    stopTelemetryMonitor();
    for (const state of entries.values()) pauseEntry(state);
    publishDiagnostics(env, 0);
    return;
  }
  // Initialize or clamp live target within [0, ceiling].
  if (adaptiveTarget <= 0) {
    if (now < cooldownUntil) {
      for (const state of entries.values()) pauseEntry(state);
      scheduleReconcile(cooldownUntil - now + 60);
      publishDiagnostics(env, 0);
      return;
    }
    adaptiveTarget = Math.min(2, env.ceiling);
    lastReason = "initial";
  } else if (adaptiveTarget > env.ceiling) {
    adaptiveTarget = env.ceiling;
  }

  const viewportHeight = window.innerHeight || 900;
  const candidates = [];
  for (const state of entries.values()) {
    if (state.userOwned || !state.target.isConnected) continue;
    const m = measureVisibility(state.target);
    state.visible = m.visible;
    state.ratio = m.ratio;
    state.midY = m.midY;
    if (!m.visible) {
      pauseEntry(state);
      scheduleDetach(state);
    } else {
      cancelDetach(state);
      candidates.push(state);
    }
  }
  lastVisibleCandidates = candidates.length;
  const chosen = pickPreviewCandidates(candidates, adaptiveTarget, viewportHeight);
  let activeCount = 0;
  for (const state of entries.values()) {
    if (state.userOwned || !state.target.isConnected) continue;
    if (chosen.has(state.id)) {
      if (state.mode === "thumb") startThumbEntry(state);
      else startInlineEntry(state);
      if (state.playing) activeCount += 1;
    } else {
      pauseEntry(state);
      scheduleDetach(state);
    }
  }
  publishDiagnostics(env, activeCount);
  if (activeCount > 0) ensureTelemetryMonitor();
  else stopTelemetryMonitor();
}

function scheduleReconcile(delayMs = 160) {
  if (typeof window === "undefined" || unloading) return;
  if (scheduleTimer) clearTimeout(scheduleTimer);
  if (idleHandle && typeof cancelIdleCallback === "function") {
    cancelIdleCallback(idleHandle);
    idleHandle = 0;
  }
  const run = () => {
    scheduleTimer = 0;
    if (typeof requestIdleCallback === "function" && delayMs > 0) {
      idleHandle = requestIdleCallback(() => {
        idleHandle = 0;
        reconcileNow();
      }, { timeout: 240 });
    } else {
      reconcileNow();
    }
  };
  if (delayMs <= 0) run();
  else scheduleTimer = setTimeout(run, delayMs);
}

/**
 * Upgrades a video thumbnail container (Reading Feed, Waterfall, Needs You,
 * Inspector carousel) to muted looping autoplay when visible and within
 * the dynamic performance budget.
 */
export function attachVideoPreview(container, { src = "", poster = "", priority = false } = {}) {
  if (!container || !src || typeof window === "undefined") return;
  installGlobalListeners();
  container.classList.add("ark-video-preview-host");
  const prev = entries.get(container);
  if (prev) {
    if (prev.src === src) {
      prev.poster = poster || prev.poster;
      prev.priority = Boolean(priority);
      scheduleReconcile(160);
      return;
    }
    cancelDetach(prev);
    teardownThumbVideo(prev);
    observer?.unobserve(container);
    entries.delete(container);
  }
  const state = {
    id: `vp-${++seq}`,
    mode: "thumb",
    target: container,
    src,
    poster,
    priority: Boolean(priority),
    visible: false,
    ratio: 0,
    midY: 0,
    hovered: false,
    playing: false,
    failed: false,
    userOwned: false,
    userPaused: false,
    video: null,
    detachTimer: 0,
    waitingSince: 0,
    lastTotalFrames: 0,
    lastDroppedFrames: 0,
    seenConnected: Boolean(container.isConnected),
    createdAt: Date.now(),
  };
  const host = container.closest?.("button, a") || container;
  host.addEventListener("pointerenter", () => {
    state.hovered = true;
    scheduleReconcile(80);
  });
  host.addEventListener("pointerleave", () => {
    state.hovered = false;
    scheduleReconcile(180);
  });
  entries.set(container, state);
  const obs = ensureObserver();
  if (obs) obs.observe(container);
  scheduleReconcile(200);
}

/**
 * Attaches viewport-prioritized muted autoplay to an existing inline `<video>`
 * element (Markdown `.rich-video`, Topic/Node inline players, Editor preview).
 */
export function attachInlineVideoAutoplay(video) {
  if (!video || video.dataset?.arkAutoPreviewBound === "1" || typeof window === "undefined") return;
  installGlobalListeners();
  video.dataset.arkAutoPreviewBound = "1";
  const state = {
    id: `vi-${++seq}`,
    mode: "inline",
    target: video,
    src: video.getAttribute("src") || video.currentSrc || "inline",
    priority: true,
    visible: false,
    ratio: 0,
    midY: 0,
    hovered: false,
    playing: false,
    failed: false,
    userOwned: false,
    userPaused: false,
    programmaticPause: false,
    video,
    waitingSince: 0,
    lastTotalFrames: 0,
    lastDroppedFrames: 0,
    seenConnected: Boolean(video.isConnected),
    createdAt: Date.now(),
  };
  bindPlaybackStallTrackers(video, state);
  const takeOwnership = () => {
    state.userOwned = true;
    delete video.dataset.arkAutoPreview;
  };
  video.addEventListener("pointerdown", takeOwnership);
  video.addEventListener("volumechange", () => {
    if (!video.muted && video.volume > 0) takeOwnership();
  });
  video.addEventListener("pause", () => {
    if (!state.programmaticPause && state.playing) {
      state.userPaused = true;
      state.playing = false;
      delete video.dataset.arkAutoPreview;
    }
  });
  video.addEventListener("play", () => {
    if (state.userOwned) {
      state.userPaused = false;
      state.playing = true;
    }
  });
  video.addEventListener("canplay", () => {
    if (state.visible && state.playing && !state.userOwned && video.paused && !isHeavySyncBusy()) {
      video.play?.()?.catch?.(() => {});
    }
  });
  video.addEventListener("error", () => {
    state.failed = true;
    state.playing = false;
  }, { once: true });
  entries.set(video, state);
  const obs = ensureObserver();
  if (obs) obs.observe(video);
  scheduleReconcile(200);
}

/**
 * Convenience helper for rich Markdown containers (`.rich-body`, comments,
 * topic content, node inspector): binds every `.rich-video` inside `root`.
 */
export function attachRichVideos(root) {
  if (!root || typeof root.querySelectorAll !== "function") return;
  for (const video of root.querySelectorAll("video.rich-video")) {
    attachInlineVideoAutoplay(video);
  }
}

/**
 * Best-effort autoplay for a single explicitly opened video viewer (Editor tab,
 * Session artifact viewer, Node media stage) when device/network headroom allows.
 * Falls back to muted autoplay if the browser rejects unmuted autoplay.
 */
export function tryAutoplayVideo(video) {
  if (!video || !currentEnv().ceiling) return;
  video.playsInline = true;
  video.setAttribute?.("playsinline", "");
  video.setAttribute?.("webkit-playsinline", "");
  const attempt = () => {
    if (!video.isConnected || !video.paused || unloading) return;
    const p = video.play?.();
    if (p && typeof p.catch === "function") {
      p.catch(() => {
        if (!video.isConnected || !video.paused || unloading) return;
        video.muted = true;
        video.defaultMuted = true;
        video.setAttribute?.("muted", "");
        video.play?.()?.catch?.(() => {});
      });
    }
  };
  if (typeof queueMicrotask === "function") queueMicrotask(attempt);
  else setTimeout(attempt, 0);
}
