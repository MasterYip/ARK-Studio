// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure hardware-ceiling, closed-loop adaptive governor, and viewport-priority
// model for muted video preview autoplay.
// DOM-free and dependency-free so Node tests can import it directly.

const SLOW_NETWORK_TYPES = new Set(["slow-2g", "2g", "3g"]);

/**
 * Returns true when the browser negotiates a multiplexed HTTP transport
 * (HTTP/2 or HTTP/3), which avoids HTTP/1.1's 6-socket-per-origin ceiling.
 */
export function isMultiplexedProtocol(protocol = "") {
  const p = String(protocol || "").trim().toLowerCase();
  return p === "h2" || p === "h2c" || p === "h3" || p.startsWith("h3-") || p.startsWith("spdy");
}

/**
 * Computes the maximum safe concurrent preview ceiling given hardware specs,
 * transport multiplexing, network quality, visibility, and heavy-sync state.
 * - Hidden / reduced motion / saveData / slow net / heavy sync / <2 cores or <2 GB: 0
 * - Entry hardware (<=2 cores or <4 GB): 1
 * - Compact viewport (<760px): 2 on loopback/h2 (>=6 cores or unknown), 1 on HTTP/1.1 remote
 * - Desktop HTTP/1.1 remote: hard cap 2 (always leaves 4/6 origin sockets free)
 * - Desktop loopback or HTTP/2+3: scales by hardware (2 -> 3 -> 4 for >=8 cores)
 */
export function videoPreviewBudget({
  visible = true,
  reducedMotion = false,
  saveData = false,
  effectiveType = "",
  downlink = 0,
  deviceMemory = 0,
  hardwareConcurrency = 0,
  viewportWidth = 1280,
  isLoopback = false,
  multiplexed = false,
  syncBusy = false,
} = {}) {
  if (!visible || reducedMotion || saveData || syncBusy) return 0;
  const net = String(effectiveType || "").toLowerCase();
  if (net && SLOW_NETWORK_TYPES.has(net)) return 0;
  if (Number(downlink) > 0 && Number(downlink) < 1.5) return 0;
  const mem = Number(deviceMemory) || 0;
  const cores = Number(hardwareConcurrency) || 0;
  if ((mem > 0 && mem < 2) || (cores > 0 && cores < 2)) return 0;
  if ((mem > 0 && mem < 4) || (cores > 0 && cores <= 2)) return 1;
  const fastTransport = Boolean(isLoopback || multiplexed);
  if (Number(viewportWidth) > 0 && Number(viewportWidth) < 760) {
    if (!fastTransport) return 1;
    return (cores === 0 || cores >= 6) ? 2 : 1;
  }
  if (!fastTransport) return 2;
  if (cores >= 8 && (mem === 0 || mem >= 8)) return 4;
  if ((cores === 0 || cores >= 4) && (mem === 0 || mem >= 4)) return 3;
  return 2;
}

/**
 * Closed-loop AIMD governor that dynamically adjusts live preview concurrency
 * within [0, ceiling] using real-time main-thread frame timing, video decoder
 * dropped-frame ratios, stream stalls, and recent API latency.
 * Starts conservatively at min(2, ceiling), ramps up +1 only when more visible
 * videos are waiting and every metric is smooth, and drops fast on jank/stalls.
 */
export function stepAdaptiveBudget({
  current = 0,
  ceiling = 0,
  waitingCandidates = 0,
  activeCount = 0,
  now = 0,
  lastScaleUpAt = 0,
  cooldownUntil = 0,
  maxFrameMs = 0,
  jankFrames = 0,
  droppedFrames = 0,
  totalFrames = 0,
  stalledStreams = 0,
  recentApiMs = 0,
} = {}) {
  const cap = Math.max(0, Math.floor(Number(ceiling) || 0));
  if (cap <= 0) {
    return { target: 0, reason: "ceiling-zero", cooldownUntil, lastScaleUpAt };
  }
  const initial = Math.min(2, cap);
  let cur = Math.floor(Number(current) || 0);
  if (cur <= 0) {
    // Only stay paused at 0 while an extreme-jank cooldown is still active.
    if (now < cooldownUntil) {
      return { target: 0, reason: "extreme-cooldown", cooldownUntil, lastScaleUpAt };
    }
    cur = initial;
  }
  if (cur > cap) cur = cap;

  const dropRatio = totalFrames >= 20 ? droppedFrames / totalFrames : 0;
  const extremeJank = activeCount > 0 && jankFrames >= 6 && maxFrameMs >= 180;
  if (extremeJank) {
    return {
      target: 0,
      reason: "extreme-jank",
      cooldownUntil: now + 10000,
      lastScaleUpAt,
    };
  }

  const severePressure = activeCount > 0 && (
    maxFrameMs >= 120
    || jankFrames >= 4
    || (dropRatio >= 0.22 && droppedFrames >= 6)
    || stalledStreams >= 2
    || recentApiMs >= 1600
  );
  if (severePressure) {
    const next = Math.max(1, Math.floor(cur / 2));
    return {
      target: next,
      reason: "severe-pressure",
      cooldownUntil: now + 10000,
      lastScaleUpAt,
    };
  }

  const mildPressure = activeCount > 0 && (
    maxFrameMs >= 65
    || jankFrames >= 2
    || (dropRatio >= 0.12 && droppedFrames >= 4)
    || stalledStreams >= 1
    || recentApiMs >= 900
  );
  if (mildPressure) {
    const next = Math.max(1, cur - 1);
    return {
      target: next,
      reason: "mild-pressure",
      cooldownUntil: now + 8000,
      lastScaleUpAt,
    };
  }

  const smooth = maxFrameMs < 42
    && jankFrames === 0
    && dropRatio < 0.05
    && stalledStreams === 0
    && recentApiMs < 500;
  if (
    smooth
    && activeCount > 0
    && cur < cap
    && waitingCandidates > cur
    && now >= cooldownUntil
    && (now - lastScaleUpAt) >= 4000
  ) {
    return {
      target: Math.min(cap, cur + 1),
      reason: "scale-up",
      cooldownUntil,
      lastScaleUpAt: now,
    };
  }

  return { target: cur, reason: "steady", cooldownUntil, lastScaleUpAt };
}

/**
 * Selects up to `budget` candidate IDs to play right now, prioritizing hovered
 * or visible previews closest to the vertical center of the viewport with
 * hysteresis for already-playing previews so minor scrolling does not thrash.
 */
export function pickPreviewCandidates(candidates = [], budget = 0, viewportHeight = 900) {
  const cap = Math.max(0, Math.floor(Number(budget) || 0));
  if (!cap) return new Set();
  const centerY = (Number(viewportHeight) || 900) / 2;
  const eligible = [];
  for (const item of candidates) {
    if (!item || !item.id || !item.src || item.failed || item.userPaused) continue;
    if (!item.visible || Number(item.ratio || 0) < 0.15) continue;
    const midY = Number.isFinite(item.midY) ? item.midY : centerY;
    const dist = Math.abs(midY - centerY);
    const hoverBonus = item.hovered ? -2000 : 0;
    const hysteresis = item.playing ? -140 : 0;
    const priorityBonus = item.priority ? -120 : 0;
    eligible.push({ id: item.id, score: dist + hoverBonus + hysteresis + priorityBonus });
  }
  eligible.sort((a, b) => (a.score - b.score) || String(a.id).localeCompare(String(b.id)));
  const selected = new Set();
  for (let i = 0; i < eligible.length && i < cap; i += 1) selected.add(eligible[i].id);
  return selected;
}
