// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/video_preview.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function load() {
  const source = await readFile(new URL("../../ark_studio/web/js/video-preview-model.js", import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: "video-preview-model.js" });
  await mod.link(() => { throw new Error("video-preview-model must stay dependency-free"); });
  await mod.evaluate();
  return mod.namespace;
}

const m = await load();

test("isMultiplexedProtocol identifies HTTP/2 and HTTP/3 transports", () => {
  assert.equal(m.isMultiplexedProtocol("h2"), true);
  assert.equal(m.isMultiplexedProtocol("h3"), true);
  assert.equal(m.isMultiplexedProtocol("h3-29"), true);
  assert.equal(m.isMultiplexedProtocol("http/1.1"), false);
  assert.equal(m.isMultiplexedProtocol(""), false);
});

test("videoPreviewBudget scales ceiling by hardware specs and HTTP multiplexing", () => {
  // High-spec desktop (>=8 cores) over HTTP/2 or loopback scales up to 4 concurrent streams.
  assert.equal(m.videoPreviewBudget({ visible: true, multiplexed: true, viewportWidth: 1440, deviceMemory: 8, hardwareConcurrency: 10, effectiveType: "4g", downlink: 10 }), 4);
  assert.equal(m.videoPreviewBudget({ visible: true, isLoopback: true, viewportWidth: 1440, deviceMemory: 0, hardwareConcurrency: 8 }), 4);
  // Mid-spec desktop (4 cores) over HTTP/2 or loopback caps at 3.
  assert.equal(m.videoPreviewBudget({ visible: true, multiplexed: true, viewportWidth: 1440, deviceMemory: 8, hardwareConcurrency: 4 }), 3);
  // HTTP/1.1 remote ALWAYS caps at 2 even on high-core desktops so 4/6 origin sockets stay free.
  assert.equal(m.videoPreviewBudget({ visible: true, isLoopback: false, multiplexed: false, viewportWidth: 1440, deviceMemory: 16, hardwareConcurrency: 16, effectiveType: "4g", downlink: 10 }), 2);
  // Compact viewports: 2 on fast transport + >=6 cores, 1 on HTTP/1.1 remote.
  assert.equal(m.videoPreviewBudget({ visible: true, multiplexed: true, viewportWidth: 390, hardwareConcurrency: 8 }), 2);
  assert.equal(m.videoPreviewBudget({ visible: true, multiplexed: false, isLoopback: false, viewportWidth: 390, hardwareConcurrency: 8 }), 1);
  // Entry hardware caps at 1; constrained / hidden / slow net / syncBusy yields 0.
  assert.equal(m.videoPreviewBudget({ visible: true, isLoopback: true, viewportWidth: 1440, deviceMemory: 2, hardwareConcurrency: 4 }), 1);
  assert.equal(m.videoPreviewBudget({ visible: true, isLoopback: true, viewportWidth: 1440, deviceMemory: 8, hardwareConcurrency: 2 }), 1);
  assert.equal(m.videoPreviewBudget({ visible: true, isLoopback: true, syncBusy: true }), 0);
  assert.equal(m.videoPreviewBudget({ visible: false, isLoopback: true }), 0);
  assert.equal(m.videoPreviewBudget({ reducedMotion: true, isLoopback: true }), 0);
  assert.equal(m.videoPreviewBudget({ saveData: true, isLoopback: true }), 0);
  assert.equal(m.videoPreviewBudget({ effectiveType: "3g", isLoopback: true }), 0);
  assert.equal(m.videoPreviewBudget({ downlink: 1.0, isLoopback: true }), 0);
  assert.equal(m.videoPreviewBudget({ deviceMemory: 1, isLoopback: true }), 0);
});

test("stepAdaptiveBudget ramps up smoothly on healthy frames and drops fast on jank/drops/stalls/API latency", () => {
  // Smooth playback with extra visible videos ramps 2 -> 3 -> 4.
  const up1 = m.stepAdaptiveBudget({
    current: 2, ceiling: 4, waitingCandidates: 4, activeCount: 2,
    now: 10000, lastScaleUpAt: 4000, cooldownUntil: 0,
    maxFrameMs: 18, jankFrames: 0, droppedFrames: 0, totalFrames: 60, stalledStreams: 0, recentApiMs: 120,
  });
  assert.equal(up1.target, 3);
  assert.equal(up1.reason, "scale-up");

  // Does not ramp up if no extra visible videos need slots.
  const hold = m.stepAdaptiveBudget({
    current: 3, ceiling: 4, waitingCandidates: 3, activeCount: 3,
    now: 16000, lastScaleUpAt: 10000, cooldownUntil: 0,
    maxFrameMs: 18, jankFrames: 0, droppedFrames: 0, totalFrames: 60, stalledStreams: 0, recentApiMs: 100,
  });
  assert.equal(hold.target, 3);
  assert.equal(hold.reason, "steady");

  // Mild pressure (decoder drop or high API RTT) steps down by 1 and sets cooldown.
  const mild = m.stepAdaptiveBudget({
    current: 4, ceiling: 4, waitingCandidates: 5, activeCount: 4,
    now: 20000, lastScaleUpAt: 10000, cooldownUntil: 0,
    maxFrameMs: 30, jankFrames: 0, droppedFrames: 8, totalFrames: 50, stalledStreams: 0, recentApiMs: 200,
  });
  assert.equal(mild.target, 3);
  assert.equal(mild.reason, "mild-pressure");
  assert.ok(mild.cooldownUntil > 20000);

  // Severe pressure (frame stall or API spike) halves concurrency immediately.
  const severe = m.stepAdaptiveBudget({
    current: 4, ceiling: 4, waitingCandidates: 5, activeCount: 4,
    now: 25000, lastScaleUpAt: 10000, cooldownUntil: 0,
    maxFrameMs: 140, jankFrames: 2, droppedFrames: 0, totalFrames: 60, stalledStreams: 0, recentApiMs: 100,
  });
  assert.equal(severe.target, 2);
  assert.equal(severe.reason, "severe-pressure");

  // Extreme sustained jank pauses briefly (0) until cooldown expires.
  const extreme = m.stepAdaptiveBudget({
    current: 1, ceiling: 4, waitingCandidates: 3, activeCount: 1,
    now: 30000, lastScaleUpAt: 10000, cooldownUntil: 0,
    maxFrameMs: 220, jankFrames: 6, droppedFrames: 0, totalFrames: 40, stalledStreams: 0, recentApiMs: 100,
  });
  assert.equal(extreme.target, 0);
  assert.equal(extreme.reason, "extreme-jank");
  assert.ok(extreme.cooldownUntil > 30000);
});

test("pickPreviewCandidates prioritizes hovered or center-of-viewport items and keeps currently playing items stable", () => {
  const items = [
    { id: "top", src: "/v1.mp4", visible: true, ratio: 0.6, midY: 120, playing: false },
    { id: "mid", src: "/v2.mp4", visible: true, ratio: 0.8, midY: 440, playing: false },
    { id: "bot", src: "/v3.mp4", visible: true, ratio: 0.7, midY: 780, playing: false },
    { id: "off", src: "/v4.mp4", visible: false, ratio: 0, midY: 450, playing: false },
    { id: "err", src: "/v5.mp4", visible: true, ratio: 0.9, midY: 450, failed: true },
    { id: "paused", src: "/v6.mp4", visible: true, ratio: 0.9, midY: 450, userPaused: true },
  ];
  assert.deepEqual([...m.pickPreviewCandidates(items, 1, 900)], ["mid"]);

  const hoveredItems = items.map((x) => (x.id === "top" ? { ...x, hovered: true } : x));
  assert.deepEqual([...m.pickPreviewCandidates(hoveredItems, 1, 900)], ["top"]);

  const withHysteresis = [
    { id: "a", src: "/a.mp4", visible: true, ratio: 0.8, midY: 380, playing: true },
    { id: "b", src: "/b.mp4", visible: true, ratio: 0.8, midY: 440, playing: false },
  ];
  assert.deepEqual([...m.pickPreviewCandidates(withHysteresis, 1, 900)], ["a"]);
});
