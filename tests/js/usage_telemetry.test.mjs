// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  KNOWN_UI_SURFACES,
  MAX_DWELL_MS,
  SESSION_GAP_MS,
  TELEMETRY_ENABLED_KEY,
  TELEMETRY_MAX_EVENTS,
  TELEMETRY_STORAGE_KEY,
  analyzeTelemetry,
  appendTelemetryEvent,
  detectViewportBucket,
  formatDurationMs,
  formatSpanMs,
  formatTelemetryJsonl,
  formatTelemetryMarkdown,
  sanitizeEvent,
  sanitizeRouteId,
} from "../../ark_studio/web/js/usage-telemetry-model.js";
import {
  clearTelemetryEvents,
  flushCurrentRouteDwell,
  getTelemetryEvents,
  isTelemetryEnabled,
  recordTelemetryAction,
  resolveClickTelemetry,
  saveTelemetryEvents,
  setTelemetryEnabled,
  syncTelemetryRoute,
} from "../../ark_studio/web/js/usage-telemetry.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

function memoryStorage({ maxBytes = Infinity } = {}) {
  const map = new Map();
  return {
    map,
    getItem(key) {
      return map.has(key) ? map.get(key) : null;
    },
    setItem(key, value) {
      const str = String(value);
      if (str.length > maxBytes) {
        const err = new Error("QuotaExceededError");
        err.name = "QuotaExceededError";
        throw err;
      }
      map.set(key, str);
    },
    removeItem(key) {
      map.delete(key);
    },
  };
}

function fakeElement({ matches = [], dataset = {}, classes = [], parent = null } = {}) {
  const set = new Set(matches);
  const classSet = new Set(classes);
  return {
    dataset,
    classList: {
      contains(c) { return classSet.has(c); },
    },
    closest(selector) {
      const parts = selector.split(",").map((s) => s.trim());
      for (const p of parts) {
        if (set.has(p)) return this;
      }
      return parent ? parent.closest(selector) : null;
    },
  };
}

test("sanitizeRouteId normalizes known routes and strips IDs, queries, paths, and secrets", () => {
  assert.equal(sanitizeRouteId("#/editor/T-0272"), "editor");
  assert.equal(sanitizeRouteId("#/editor/src/secret/notes.md?unit=T-999&token=xyz"), "editor");
  assert.equal(sanitizeRouteId("#/myboard"), "myboard");
  assert.equal(sanitizeRouteId("#/home"), "home");
  assert.equal(sanitizeRouteId("#/overview"), "home");
  assert.equal(sanitizeRouteId(""), "home");
  assert.equal(sanitizeRouteId("#/map"), "map");
  assert.equal(sanitizeRouteId("#/research/graph"), "map");
  assert.equal(sanitizeRouteId("#/execute/gpu"), "execute:gpu");
  assert.equal(sanitizeRouteId("#/execute/sessions"), "execute:sessions");
  assert.equal(sanitizeRouteId("#/execute/runs"), "execute:sessions");
  assert.equal(sanitizeRouteId("#/execute/files"), "editor");
  assert.equal(sanitizeRouteId("#/execute/secret-job-123"), "execute");
  assert.equal(sanitizeRouteId("#/settings/input"), "settings");
  assert.equal(sanitizeRouteId("#/settings?settings=gpu"), "settings");
  assert.equal(sanitizeRouteId("#/research/topic/my-confidential-paper"), "research:topic");
  assert.equal(sanitizeRouteId("#/research/review/all"), "research:review");
  assert.equal(sanitizeRouteId("#/output/distribution"), "output:distribution");
  assert.equal(sanitizeRouteId("#/assistant"), "assistant");
  assert.equal(sanitizeRouteId("#/join/super-secret-invite-token"), "other");
  assert.equal(sanitizeRouteId("#/pair/secret-code-123"), "other");
  assert.equal(sanitizeRouteId("#/some-unknown-slug/with-secret"), "other");
});

test("sanitizeEvent enforces strict allowlist and guarantees zero content leakage", () => {
  const dirty = {
    ts: 1700000000123.9,
    kind: "ui_action",
    target: "action:needs:accept",
    dwell_ms: 420.6,
    viewport: "mobile",
    ui_mode: "simple",
    variant: "unified",
    // Forbidden free-text / sensitive fields that must be stripped:
    title: "Confidential paper draft",
    body: "Secret experiment results",
    text: "User chat message",
    query: "password=123",
    project: "proj-secret-42",
    uid: "T-0272",
    url: "https://ark.internal/#/editor/T-0272",
  };
  const clean = sanitizeEvent(dirty);
  assert.deepEqual(clean, {
    ts: 1700000000123,
    kind: "ui_action",
    target: "action:needs:accept",
    dwell_ms: 421,
    viewport: "mobile",
    ui_mode: "simple",
    variant: "unified",
  });
  assert.deepEqual(Object.keys(clean).sort(), ["dwell_ms", "kind", "target", "ts", "ui_mode", "variant", "viewport"]);

  // Rejects invalid kinds and invalid targets (free text, uppercase, spaces, slashes, CJK, too long)
  assert.equal(sanitizeEvent({ kind: "custom", target: "route:home" }), null);
  assert.equal(sanitizeEvent({ kind: "route_view", target: "route:home with spaces" }), null);
  assert.equal(sanitizeEvent({ kind: "route_view", target: "route:home/T-0272" }), null);
  assert.equal(sanitizeEvent({ kind: "ui_action", target: "中文标题" }), null);
  assert.equal(sanitizeEvent({ kind: "ui_action", target: "a".repeat(65) }), null);
  assert.equal(sanitizeEvent(null), null);

  // Bounds dwell_ms and strips invalid variant / falls back viewport & ui_mode
  const bounded = sanitizeEvent({
    ts: 1700000000000,
    kind: "route_view",
    target: "route:home",
    dwell_ms: MAX_DWELL_MS * 10,
    viewport: "huge-monitor",
    ui_mode: "hacker",
    variant: "free text title should be stripped!",
  });
  assert.equal(bounded.dwell_ms, MAX_DWELL_MS);
  assert.equal(bounded.viewport, "desktop");
  assert.equal(bounded.ui_mode, "full");
  assert.equal("variant" in bounded, false);

  const negativeDwell = sanitizeEvent({
    ts: 1700000000000,
    kind: "route_view",
    target: "route:home",
    dwell_ms: -500,
  });
  assert.equal(negativeDwell.dwell_ms, 0);
});

test("appendTelemetryEvent acts as a pure ring buffer with oldest-first eviction", () => {
  const initial = [];
  let buf = initial;
  for (let i = 1; i <= 5; i += 1) {
    buf = appendTelemetryEvent(buf, {
      ts: 1000 * i,
      kind: "ui_action",
      target: `action:step_${i}`,
    }, 3);
  }
  assert.equal(initial.length, 0, "input array is not mutated");
  assert.equal(buf.length, 3);
  assert.deepEqual(buf.map((e) => e.target), ["action:step_3", "action:step_4", "action:step_5"]);

  // Invalid raw event leaves buffer unchanged
  const unchanged = appendTelemetryEvent(buf, { kind: "invalid", target: "bad target!" }, 3);
  assert.deepEqual(unchanged, buf);
});

test("analyzeTelemetry splits sessions at 30 min, aggregates dwell, transitions, and low-freq candidates", () => {
  const t0 = 1700000000000;
  const min = 60 * 1000;
  const events = [
    // Session 1
    { ts: t0, kind: "route_view", target: "route:myboard", dwell_ms: 40000, viewport: "desktop", ui_mode: "full" },
    // Consecutive identical route_view should collapse in transitions
    { ts: t0 + 10000, kind: "route_view", target: "route:myboard", dwell_ms: 20000, viewport: "desktop", ui_mode: "full" },
    { ts: t0 + 20000, kind: "ui_action", target: "action:needs:accept", viewport: "desktop", ui_mode: "full" },
    { ts: t0 + 30000, kind: "route_view", target: "route:editor", dwell_ms: 30000, viewport: "desktop", ui_mode: "full" },
    { ts: t0 + 40000, kind: "ui_action", target: "action:needs:accept", viewport: "desktop", ui_mode: "full" },
    // Exact 30 min gap stays in Session 1
    { ts: t0 + 40000 + SESSION_GAP_MS, kind: "route_view", target: "route:home", dwell_ms: 10000, viewport: "tablet", ui_mode: "simple" },
    // Session 2 (> 30 min gap after previous event)
    { ts: t0 + 40000 + SESSION_GAP_MS + SESSION_GAP_MS + 1000, kind: "route_view", target: "route:myboard", dwell_ms: 50000, viewport: "mobile", ui_mode: "simple" },
    { ts: t0 + 40000 + SESSION_GAP_MS + SESSION_GAP_MS + 5000, kind: "ui_action", target: "action:needs:accept", viewport: "mobile", ui_mode: "simple" },
    { ts: t0 + 40000 + SESSION_GAP_MS + SESSION_GAP_MS + 10000, kind: "route_view", target: "route:editor", dwell_ms: 50000, viewport: "mobile", ui_mode: "simple" },
    { ts: t0 + 40000 + SESSION_GAP_MS + SESSION_GAP_MS + 15000, kind: "ui_action", target: "action:palette:open", viewport: "mobile", ui_mode: "simple" },
  ];

  const report = analyzeTelemetry(events, { now: t0 + 120 * min });
  assert.equal(report.summary.totalEvents, 10);
  assert.equal(report.summary.routeViews, 6);
  assert.equal(report.summary.uiActions, 4);
  assert.equal(report.summary.sessionCount, 2);
  assert.equal(report.summary.totalDwellMs, 200000);
  assert.deepEqual(report.summary.viewportMix, { mobile: 4, tablet: 1, desktop: 5 });
  assert.deepEqual(report.summary.uiModeMix, { simple: 5, full: 5 });

  // Top routes sorted by totalDwellMs desc
  assert.equal(report.topRoutes[0].target, "route:myboard");
  assert.equal(report.topRoutes[0].visits, 3);
  assert.equal(report.topRoutes[0].totalDwellMs, 110000);
  assert.equal(report.topRoutes[0].avgDwellMs, Math.round(110000 / 3));
  assert.ok(Math.abs(report.topRoutes[0].dwellShare - 0.55) < 1e-6);

  assert.equal(report.topRoutes[1].target, "route:editor");
  assert.equal(report.topRoutes[1].totalDwellMs, 80000);
  assert.ok(Math.abs(report.topRoutes[1].dwellShare - 0.40) < 1e-6);

  // Top actions
  assert.equal(report.topActions[0].target, "action:needs:accept");
  assert.equal(report.topActions[0].count, 3);
  assert.equal(report.topActions[0].share, 0.75);

  // Transitions: consecutive route:myboard collapsed, never crosses session boundary
  const pairMbAccept = report.topTransitions.find((x) => x.path === "route:myboard -> action:needs:accept");
  assert.ok(pairMbAccept);
  assert.equal(pairMbAccept.count, 2);
  const selfLoop = report.topTransitions.find((x) => x.path === "route:myboard -> route:myboard");
  assert.equal(selfLoop, undefined, "consecutive identical routes must be collapsed");
  const crossSession = report.topTransitions.find((x) => x.path === "route:home -> route:myboard");
  assert.equal(crossSession, undefined, "transitions must not cross session boundaries");
  const tripleFlow = report.topTransitions.find((x) => x.path === "route:myboard -> action:needs:accept -> route:editor");
  assert.ok(tripleFlow);
  assert.equal(tripleFlow.length, 3);
  assert.equal(tripleFlow.count, 2);

  // Low-frequency candidates: totalEvents === 10, so <= 1 hits included (route:home = 1, action:palette:open = 1, route:map = 0)
  const lowTargets = new Map(report.lowFreqCandidates.map((c) => [c.target, c.count]));
  assert.equal(lowTargets.get("route:map"), 0);
  assert.equal(lowTargets.get("route:home"), 1);
  assert.equal(lowTargets.get("action:palette:open"), 1);
  assert.equal(lowTargets.has("route:myboard"), false);
  assert.equal(lowTargets.has("action:needs:accept"), false);
});

test("analyzeTelemetry lowFreqCandidates only flags 0-hit surfaces when totalEvents < 10", () => {
  const report = analyzeTelemetry([
    { ts: 1000, kind: "route_view", target: "route:home", dwell_ms: 5000 },
  ]);
  const lowTargets = new Map(report.lowFreqCandidates.map((c) => [c.target, c.count]));
  assert.equal(lowTargets.has("route:home"), false);
  assert.equal(lowTargets.get("route:map"), 0);
});

test("formatTelemetryMarkdown & formatTelemetryJsonl produce clean structured outputs", () => {
  const events = [
    { ts: 1700000000000, kind: "route_view", target: "route:myboard", dwell_ms: 65000, viewport: "desktop", ui_mode: "full" },
    { ts: 1700000065000, kind: "ui_action", target: "action:needs:accept", viewport: "desktop", ui_mode: "full", title: "MUST NOT LEAK" },
    { ts: 1700000070000, kind: "route_view", target: "route:editor", dwell_ms: 35000, viewport: "desktop", ui_mode: "full" },
  ];
  const report = analyzeTelemetry(events, { now: 1700000105000 });

  const mdZh = formatTelemetryMarkdown(report, { lang: "zh" });
  assert.match(mdZh, /# ARK Studio 使用轨迹分析报告/);
  assert.match(mdZh, /`route:myboard`/);
  assert.match(mdZh, /`action:needs:accept`/);
  assert.match(mdZh, /`route:myboard` → `action:needs:accept`/);
  assert.equal(mdZh.includes("MUST NOT LEAK"), false);

  const mdEn = formatTelemetryMarkdown(report, { lang: "en", resolveLabel: (k) => (k === "route:myboard" ? "MyBoard" : k) });
  assert.match(mdEn, /# ARK Studio Usage Trajectory Report/);
  assert.match(mdEn, /MyBoard \(`route:myboard`\)/);
  assert.equal(mdEn.includes("MUST NOT LEAK"), false);

  const jsonl = formatTelemetryJsonl([...events, { kind: "bad", target: "bad" }]);
  const lines = jsonl.split("\n");
  assert.equal(lines.length, 3);
  for (const line of lines) {
    const obj = JSON.parse(line);
    assert.equal("title" in obj, false);
    assert.ok(obj.kind === "route_view" || obj.kind === "ui_action");
  }
});

test("storage opt-in default false, quota pruning drops oldest 25%, and clear works", () => {
  const storage = memoryStorage();
  assert.equal(isTelemetryEnabled(storage), false);
  assert.equal(recordTelemetryAction("action:needs:accept", "", { storage }), false);
  assert.equal(getTelemetryEvents(storage).length, 0);

  setTelemetryEnabled(true, storage);
  assert.equal(storage.getItem(TELEMETRY_ENABLED_KEY), "1");
  assert.equal(isTelemetryEnabled(storage), true);
  assert.equal(recordTelemetryAction("action:needs:accept", "", { storage }), true);
  assert.equal(getTelemetryEvents(storage).length, 1);

  clearTelemetryEvents(storage);
  assert.equal(getTelemetryEvents(storage).length, 0);

  // Quota error triggers graceful 25% oldest pruning
  const sample = [];
  for (let i = 1; i <= 20; i += 1) {
    sample.push({
      ts: 1700000000000 + i * 1000,
      kind: "ui_action",
      target: `action:item_${i}`,
      dwell_ms: 0,
      viewport: "desktop",
      ui_mode: "full",
    });
  }
  const fullLen = JSON.stringify(sample).length;
  const tightStorage = memoryStorage({ maxBytes: Math.floor(fullLen * 0.65) });
  assert.equal(saveTelemetryEvents(sample, tightStorage), true);
  const kept = getTelemetryEvents(tightStorage);
  assert.ok(kept.length > 0 && kept.length < 20);
  // Newest event must survive; oldest must be pruned
  assert.equal(kept[kept.length - 1].target, "action:item_20");
  assert.notEqual(kept[0].target, "action:item_1");
  assert.equal(TELEMETRY_STORAGE_KEY, "ark.usageTelemetry.v1.events");
  assert.equal(TELEMETRY_MAX_EVENTS, 5000);
});

test("resolveClickTelemetry maps explicit attributes and core UI controls without reading text", () => {
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({
      matches: ["[data-telemetry]"],
      dataset: { telemetry: "action:custom:ping", telemetryVariant: "Fast Mode" },
    })),
    { target: "action:custom:ping", variant: "fast_mode" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({
      matches: [".mb-view-switch [data-view-mode]"],
      dataset: { viewMode: "unified" },
    })),
    { target: "action:myboard:view_mode", variant: "unified" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".mb-proj-filter-btn"] })),
    { target: "action:myboard:filter_project", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".mb-card-title"] })),
    { target: "action:myboard:open_inspector", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-mb-action]"], dataset: { mbAction: "accept" } })),
    { target: "action:needs:accept", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-inline-action]"], dataset: { inlineAction: "send-back" } })),
    { target: "action:needs:send_back", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-mb-action]"], dataset: { mbAction: "decide" } })),
    { target: "action:needs:decide", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-mb-action]"], dataset: { mbAction: "reply" } })),
    { target: "action:needs:reply", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".needs-bulk"] })),
    { target: "action:needs:bulk_accept", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".hw-var-btn"], dataset: { variant: "token-curve" } })),
    { target: "action:widget:switch_variant", variant: "token-curve" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".hw-cg-btn"], dataset: { curveGroup: "model" } })),
    { target: "action:widget:curve_group", variant: "model" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-status-toggle"] })),
    { target: "action:wb:toggle_pane", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-act"], dataset: { workspace: "settings" } })),
    { target: "action:wb:activity_tab", variant: "settings" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".ui-mode-settings-card"], dataset: { uiModeOption: "simple" } })),
    { target: "action:ui_mode:switch", variant: "simple" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".search-btn"] })),
    { target: "action:palette:open", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".create-btn"] })),
    { target: "action:create:new", variant: "" },
  );
  assert.equal(resolveClickTelemetry(fakeElement({ matches: [".unrelated-text"] })), null);
});

test("viewport and duration formatting helpers work across edge cases", () => {
  assert.equal(detectViewportBucket(390), "mobile");
  assert.equal(detectViewportBucket(768), "tablet");
  assert.equal(detectViewportBucket(1440), "desktop");
  assert.equal(formatDurationMs(0, "en"), "0s");
  assert.equal(formatDurationMs(45000, "en"), "45s");
  assert.equal(formatDurationMs(125000, "en"), "2m 5s");
  assert.equal(formatDurationMs(3660000, "zh"), "1小时1分");
  assert.equal(formatSpanMs(15000, "en"), "< 1m");
  assert.equal(formatSpanMs(90 * 60 * 1000, "en"), "1h 30m");
  assert.equal(formatSpanMs(26 * 60 * 60 * 1000, "zh"), "1天2小时");
});

test("bilingual i18n keys for telemetry and KNOWN_UI_SURFACES have 100% EN/ZH parity", () => {
  const enKeys = Object.keys(EN).filter((k) => k.startsWith("telemetry.")).sort();
  const zhKeys = Object.keys(ZH).filter((k) => k.startsWith("telemetry.")).sort();
  assert.ok(enKeys.length >= 50, "telemetry i18n keys present");
  assert.deepEqual(enKeys, zhKeys, "EN and ZH telemetry keys must match exactly");
  for (const surface of KNOWN_UI_SURFACES) {
    assert.ok(EN[surface.labelKey], `missing EN label for ${surface.labelKey}`);
    assert.ok(ZH[surface.labelKey], `missing ZH label for ${surface.labelKey}`);
  }
  const targets = new Set(KNOWN_UI_SURFACES.map((s) => s.target));
  assert.equal(targets.has("route:research"), false, "unreachable bare route:research removed");
  assert.equal(targets.has("route:execute"), false, "unreachable bare route:execute removed");
  assert.equal(targets.has("action:feed:channel"), true);
  assert.equal(targets.has("action:nav:settings"), true);
});

test("T-0511: syncTelemetryRoute settles dwell across SPA pushState/replaceState transitions", () => {
  const storage = memoryStorage();
  setTelemetryEnabled(true, storage);
  clearTelemetryEvents(storage);

  assert.equal(syncTelemetryRoute("#/settings/experimental", { storage, now: 1000 }), true);
  // Identical route is ignored without duplicating
  assert.equal(syncTelemetryRoute("#/settings/about", { storage, now: 3000 }), false);
  // Leaving settings via pushState/replaceState settles settings dwell (12s) and records editor
  assert.equal(syncTelemetryRoute("#/editor/T-0511", { storage, now: 13000 }), true);
  assert.equal(syncTelemetryRoute("#/home", { storage, now: 28000 }), true);
  flushCurrentRouteDwell({ finalize: true, storage, now: 33000 });

  const events = getTelemetryEvents(storage);
  assert.equal(events.length, 3);
  assert.deepEqual(events.map((e) => [e.target, e.dwell_ms]), [
    ["route:settings", 12000],
    ["route:editor", 15000],
    ["route:home", 5000],
  ]);
});

test("T-0511: Simple Feed controls, footer split, mode switch, and active widget dedup", () => {
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-action]"], dataset: { sfAction: "accept" } })),
    { target: "action:needs:accept", variant: "simple_feed" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-action]"], dataset: { sfAction: "open-comments" } })),
    { target: "action:feed:open_comments", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-action]"], dataset: { sfAction: "open-attachments" } })),
    { target: "action:feed:open_attachments", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-action]"], dataset: { sfAction: "toggle-marker" } })),
    { target: "action:feed:toggle_bookmark", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".sf-card-title"] })),
    { target: "action:feed:open_detail", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-channel]"], dataset: { sfChannel: "bookmarks" } })),
    { target: "action:feed:channel", variant: "bookmarks" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["button[data-sf-layout]"], dataset: { sfLayout: "waterfall" } })),
    { target: "action:feed:layout", variant: "waterfall" },
  );
  // Outer feed region with data-sf-layout must NOT misfire layout telemetry
  assert.equal(
    resolveClickTelemetry(fakeElement({ matches: [".sf-feed-region"], dataset: { sfLayout: "reading" } })),
    null,
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: ["[data-sf-ai-toggle]"] })),
    { target: "action:feed:ai_search_toggle", variant: "" },
  );
  const filterWrap = fakeElement({ matches: ["[data-sf-filter-dd]"], dataset: { sfFilterDd: "branch" } });
  const filterBtn = fakeElement({ matches: ["[data-sf-filter-dd] button"], parent: filterWrap });
  assert.deepEqual(
    resolveClickTelemetry(filterBtn),
    { target: "action:feed:filter", variant: "branch" },
  );

  // Activity bar footer split vs regular workspace tab
  const foot = fakeElement({ matches: [".wb-activity-foot"] });
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-act"], classes: ["wb-foot-btn", "about-act-btn"], dataset: { aboutButton: "" }, parent: foot })),
    { target: "action:nav:about", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-act"], classes: ["account-btn"], parent: foot })),
    { target: "action:nav:account", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-act"], classes: ["wb-foot-btn"], dataset: { workspace: "settings" }, parent: foot })),
    { target: "action:nav:settings", variant: "" },
  );
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-act"], dataset: { workspace: "editor" } })),
    { target: "action:wb:activity_tab", variant: "editor" },
  );

  // Status toggle carries layout variant
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".wb-status-toggle"], dataset: { layout: "left" } })),
    { target: "action:wb:toggle_pane", variant: "left" },
  );

  // Settings footer Simple -> Full switch
  assert.deepEqual(
    resolveClickTelemetry(fakeElement({ matches: [".settings-simple-switch"], classes: ["settings-simple-switch"] })),
    { target: "action:ui_mode:switch", variant: "full" },
  );

  // Already-active widget variant & curve group buttons are ignored
  assert.equal(
    resolveClickTelemetry(fakeElement({ matches: [".hw-var-btn"], classes: ["is-active"], dataset: { variant: "curve" } })),
    null,
  );
  assert.equal(
    resolveClickTelemetry(fakeElement({ matches: [".hw-cg-btn"], classes: ["is-active"], dataset: { curveGroup: "agent" } })),
    null,
  );
});
