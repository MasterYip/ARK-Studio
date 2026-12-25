// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/roadmap_proposal.test.mjs
// Scheduled roadmap suggestion acceptance (T-0818): Home card detection and
// navigation, Map > Roadmap current/proposed preview, stale warning, and
// accept_roadmap posting.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import vm from "node:vm";
import * as schedulesModel from "../../ark_studio/web/js/schedules-model.js";
const {
  isRoadmapProposalItem, parseMapQuery, pendingRoadmapRuns, roadmapAcceptBody,
  roadmapHighlightForView, roadmapMapHash, roadmapPreviewPending, roadmapProposalCopyKeys,
  roadmapProposalDiff, roadmapProposalDocument, roadmapProposalMeta, roadmapProposalRunId,
  roadmapProposalSourceKind, roadmapProposalState, roadmapProposalSummary, selectRoadmapProposal,
} = schedulesModel;

const WEB = path.resolve("ark_studio/web");
const read = (rel) => fs.readFileSync(path.join(WEB, rel), "utf8");
const meta = { run: "sr_abc", task: "st_1", scope: "", base_revision: 0 };

test("roadmap_proposal metadata is detected on needs, unit and feed cards", () => {
  assert.equal(isRoadmapProposalItem({ uid: "F-1", roadmap_proposal: meta }), true);
  assert.equal(isRoadmapProposalItem({ uid: "F-1", meta: { roadmap_proposal: meta } }), true);
  assert.equal(isRoadmapProposalItem({ uid: "F-1", rawItem: { roadmap_proposal: meta } }), true);
  assert.equal(isRoadmapProposalItem({ uid: "F-1", rawItem: { meta: { roadmap_proposal: meta } } }), true);
  assert.equal(isRoadmapProposalItem({ uid: "F-1", unit: { meta: { roadmap_proposal: meta } } }), true);
  assert.equal(roadmapProposalRunId({ uid: "F-1", roadmapProposal: meta }), "sr_abc");
  assert.equal(roadmapProposalMeta({ uid: "T-1", title: "Normal task" }), null);
  assert.equal(isRoadmapProposalItem({ uid: "T-1", title: "Normal task" }), false);
  assert.equal(isRoadmapProposalItem(null), false);
});

test("pendingRoadmapRuns keeps only unapplied ok roadmap suggest runs", () => {
  const runs = [
    { id: "sr_ready", mode: "suggest", status: "ok", can_apply_roadmap: true, review: "F-1" },
    { id: "sr_applied", mode: "suggest", status: "ok", can_apply_roadmap: true, review: "F-1", applied_at: "2026-12-19T00:00:00Z" },
    { id: "sr_plain", mode: "suggest", status: "ok", can_apply_roadmap: false, review: "F-2" },
    { id: "sr_failed", mode: "suggest", status: "failed", can_apply_roadmap: true, review: "F-1" },
    { id: "sr_running", mode: "suggest", status: "running", can_apply_roadmap: true, review: "F-1" },
    { id: "sr_noreview", mode: "suggest", status: "ok", can_apply_roadmap: true },
    { id: "sr_applymode", mode: "apply", status: "ok", can_apply_roadmap: true, review: "F-1" },
  ];
  assert.deepEqual(pendingRoadmapRuns({ runs }).map((run) => run.id), ["sr_ready"]);
  assert.deepEqual(pendingRoadmapRuns(runs).map((run) => run.id), ["sr_ready"]);
  assert.deepEqual(pendingRoadmapRuns({}), []);
});

test("preview selection prefers deep link, then project scope, and skips retired", () => {
  const project = { run: "sr_project", scope: "", review_status: "review", stale: false, proposed: { roadmap: { goal: "P" } } };
  const scoped = { run: "sr_scoped", scope: "topic:T-1", review_status: "review", stale: false, proposed: { roadmap: { goal: "S" } } };
  const retired = { run: "sr_back", scope: "", review_status: "active", stale: false, proposed: { roadmap: { goal: "R" } } };
  assert.equal(roadmapPreviewPending(project), true);
  assert.equal(roadmapPreviewPending(retired), false);
  assert.equal(roadmapPreviewPending({ ...project, applied_at: "2026-12-19T00:00:00Z" }), false);
  assert.equal(selectRoadmapProposal([scoped, project]).run, "sr_project");
  assert.equal(selectRoadmapProposal([scoped, project], "sr_scoped").run, "sr_scoped");
  assert.equal(selectRoadmapProposal([retired, scoped]).run, "sr_scoped");
  assert.equal(selectRoadmapProposal([retired]).run, "sr_back");
  assert.equal(selectRoadmapProposal([]), null);
});

test("roadmapProposalSummary compares lanes, points and goal", () => {
  const preview = {
    current: { revision: 2, roadmap: {
      goal: "Old goal",
      lanes: [{ id: "l1", name: "主干" }, { id: "l2", name: "旧线" }],
      points: [{ id: "p1" }, { id: "p2" }],
    } },
    proposed: { base_revision: 2, roadmap: {
      goal: "New goal",
      lanes: [{ id: "l1", name: "主干" }, { id: "l3", name: "新线" }],
      points: [{ id: "p1" }, { id: "p3" }],
    } },
  };
  const sum = roadmapProposalSummary(preview);
  assert.deepEqual(sum, {
    currentLanes: 2, currentPoints: 2, proposedLanes: 2, proposedPoints: 2,
    addedLanes: 1, removedLanes: 1, addedPoints: 1, removedPoints: 1,
    addedBranches: 0, addedMerges: 0,
    laneDelta: 0, pointDelta: 0, goalChanged: true, changed: true,
  });
  const withBranchMerge = roadmapProposalSummary({
    current: { revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1", lane: "l1", from: [] }] } },
    proposed: {
      base_revision: 1,
      roadmap: {
        goal: "G",
        lanes: [{ id: "l1" }],
        points: [
          { id: "p1", lane: "l1", from: [] },
          { id: "b1", lane: "l1", branch_id: "alt", branch_name: "备选探索", from: ["p1"] },
          { id: "m1", lane: "l1", kind: "merge", from: ["p1", "b1"] },
        ],
      },
    },
  });
  assert.equal(withBranchMerge.addedBranches, 1);
  assert.equal(withBranchMerge.addedMerges, 1);
  const fresh = roadmapProposalSummary({ current: { revision: 0, roadmap: null }, proposed: { base_revision: 0, roadmap: { goal: "G", lanes: [{ id: "a" }], points: [{ id: "b" }] } } });
  assert.equal(fresh.addedLanes, 1);
  assert.equal(fresh.addedPoints, 1);
  assert.equal(fresh.goalChanged, false);
  assert.equal(fresh.changed, true);
  assert.equal(roadmapProposalSummary({}).changed, false);
});

test("roadmapProposalState distinguishes stale, applied and retired", () => {
  const base = { run: "sr_1", review_status: "review", stale: false, proposed: { roadmap: { goal: "G" } } };
  assert.deepEqual(roadmapProposalState(base).warningKey, "");
  const stale = roadmapProposalState({ ...base, stale: true, base_revision: 0, current_revision: 2 });
  assert.equal(stale.stale, true);
  assert.equal(stale.applied, false);
  assert.equal(stale.warningKey, "schedule.roadmap_stale_warning");
  const applied = roadmapProposalState({ ...base, stale: true, applied_at: "2026-12-19T00:00:00Z" });
  assert.equal(applied.applied, true);
  assert.equal(applied.stale, false);
  assert.equal(applied.warningKey, "schedule.roadmap_applied");
  const retired = roadmapProposalState({ ...base, review_status: "active" });
  assert.equal(retired.retired, true);
  assert.equal(retired.warningKey, "schedule.roadmap_retired");
  // Source-aware warning keys for agent and assistant proposals.
  assert.equal(roadmapProposalSourceKind({ source_kind: "agent", task: "s_1" }), "agent");
  assert.equal(roadmapProposalSourceKind({ task: "s_legacy" }), "agent");
  assert.equal(roadmapProposalSourceKind({ source_kind: "assistant" }), "assistant");
  assert.equal(roadmapProposalState({ ...base, source_kind: "agent", stale: true }).warningKey, "schedule.roadmap_stale_warning_agent");
  assert.equal(roadmapProposalState({ ...base, source_kind: "agent", review_status: "superseded" }).warningKey, "schedule.roadmap_retired_agent");
  assert.equal(roadmapProposalState({ ...base, source_kind: "assistant", stale: true }).warningKey, "schedule.roadmap_stale_warning_assistant");
  assert.equal(roadmapProposalState({ ...base, source_kind: "assistant", review_status: "superseded" }).warningKey, "schedule.roadmap_retired_assistant");
  assert.equal(roadmapProposalCopyKeys({ source_kind: "agent" }).subtitle, "schedule.roadmap_review_subtitle_agent");
  assert.equal(roadmapProposalCopyKeys({ source_kind: "assistant" }).subtitle, "schedule.roadmap_review_subtitle_assistant");
});

test("preview toggle returns the current or proposed roadmap document", () => {
  const current = { goal: "Current", lanes: [], points: [] };
  const proposed = { goal: "Proposed", lanes: [], points: [] };
  const preview = { current: { revision: 1, roadmap: current }, proposed: { base_revision: 1, roadmap: proposed } };
  assert.equal(roadmapProposalDocument(preview), current);
  assert.equal(roadmapProposalDocument(preview, "current"), current);
  assert.equal(roadmapProposalDocument(preview, "proposed"), proposed);
  assert.equal(roadmapProposalDocument({ current: { roadmap: null }, proposed: { roadmap: proposed } }, "current"), null);
  assert.equal(roadmapProposalDocument(null, "proposed"), null);
});

test("accept body and Map > Roadmap deep link helpers", () => {
  assert.deepEqual(roadmapAcceptBody("sr_1", "F-9"), { action: "accept_roadmap", run: "sr_1", unit: "F-9" });
  assert.deepEqual(roadmapAcceptBody("sr_1"), { action: "accept_roadmap", run: "sr_1" });
  const hash = roadmapMapHash("sr_1");
  assert.equal(hash, "#/map?roadmap=1&proposal=sr_1");
  assert.deepEqual(parseMapQuery(hash), { roadmap: true, proposal: "sr_1" });
  assert.deepEqual(parseMapQuery("#/map"), { roadmap: false, proposal: "" });
  assert.deepEqual(parseMapQuery("?proposal=sr_2&roadmap=1"), { roadmap: true, proposal: "sr_2" });
  assert.deepEqual(parseMapQuery("#/map?view=roadmap"), { roadmap: true, proposal: "" });
});

test("web wiring: Home jumps to Map, preview panel accepts with accept_roadmap, assets/i18n registered", () => {
  const needs = read("js/needs-ui.js");
  assert.match(needs, /isRoadmapProposalItem/);
  assert.match(needs, /openRoadmapProposalCard/);
  assert.match(needs, /roadmapProposal \? \[primaryBtn\] : inline \? \[inlineComposer/);

  const simple = read("js/views/simple-home.js");
  assert.match(simple, /openRoadmapProposalCard\(ctx, item, targetCtxFor\(item\)\)/);
  assert.match(simple, /roadmapProposalCardActions/);

  const panel = read("js/roadmap-proposal.js");
  assert.match(panel, /api\.scheduleRoadmapPreview/);
  assert.match(panel, /api\.schedulesPost\(roadmapAcceptBody/);
  assert.match(panel, /roadmapHighlightForView/);
  assert.match(panel, /setDocument\?\.\(roadmapProposalDocument\(p, view\), \{ highlight \}\)/);
  assert.match(panel, /data-roadmap-proposal-view/);
  assert.match(panel, /data-roadmap-proposal-highlight/);
  assert.match(panel, /data-accept-roadmap/);
  assert.match(panel, /data-roadmap-proposal-state/);

  const map = read("js/views/map.js");
  assert.match(map, /createRoadmapProposalReview/);
  assert.match(map, /parseMapQuery/);
  assert.match(map, /onCompleted:\s*\(\)\s*=>\s*\{[\s\S]*?window\.dispatchEvent\(new Event\("ark:revision"\)\)[\s\S]*?document\.dispatchEvent\(new CustomEvent\("ark:needs-changed",\s*\{\s*detail:\s*\{\s*ctx\s*\}\s*\}\)\)/);
  assert.match(read("js/app.js"), /opts\.hash/);
  assert.match(read("js/graph-roadmap.js"), /setDocument\(doc, opts = null\)/);

  const sw = read("sw.js");
  assert.match(sw, /const CACHE_VERSION = "ark-shell-v\d+"/);
  assert.match(sw, /"\.\/js\/roadmap-proposal\.js"/);
  assert.match(sw, /"\.\/css\/roadmap-proposal\.css"/);
  assert.match(read("index.html"), /css\/roadmap-proposal\.css/);

  const en = read("js/i18n-en.js");
  const zh = read("js/i18n-zh.js");
  for (const key of [
    "schedule.roadmap_review_title", "schedule.roadmap_review_open", "schedule.roadmap_toggle_current",
    "schedule.roadmap_toggle_proposed", "schedule.roadmap_accept", "schedule.roadmap_accept_stale_hint",
    "schedule.roadmap_review_subtitle_agent", "schedule.roadmap_review_subtitle_assistant",
    "schedule.roadmap_stale_warning", "schedule.roadmap_stale_warning_agent", "schedule.roadmap_stale_warning_assistant",
    "schedule.roadmap_rerun_hint", "schedule.roadmap_rerun_hint_agent", "schedule.roadmap_rerun_hint_assistant",
    "schedule.roadmap_retired", "schedule.roadmap_retired_agent", "schedule.roadmap_retired_assistant",
    "schedule.roadmap_chip",
    "schedule.roadmap_highlight_added", "schedule.roadmap_highlight_removed",
    "graph.roadmap.diff_added_legend", "graph.roadmap.diff_removed_legend",
    "graph.roadmap.diff_added_badge", "graph.roadmap.diff_removed_badge",
  ]) {
    assert.ok(en.includes(`"${key}"`), `i18n-en missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `i18n-zh missing ${key}`);
  }
});

test("T-0878: repeated ark:revision with identical preview payload skips banner rebuild and redundant setDocument", async () => {
  class MiniEl {
    constructor(tag) {
      this.tagName = String(tag).toUpperCase();
      this.children = [];
      this.parentNode = null;
      this.attrs = new Map();
      this.listeners = new Map();
      this.hidden = false;
      this._attached = false;
    }
    get isConnected() {
      let cur = this;
      while (cur) { if (cur._attached) return true; cur = cur.parentNode; }
      return false;
    }
    setAttribute(k, v) { this.attrs.set(k, String(v)); }
    getAttribute(k) { return this.attrs.get(k) ?? null; }
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    }
    appendChild(child) {
      if (child && typeof child === "object") { child.parentNode = this; this.children.push(child); }
      return child;
    }
    append(...items) { for (const it of items) this.appendChild(it); }
    remove() {
      if (!this.parentNode) return;
      this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
      this.parentNode = null;
    }
  }
  const winListeners = new Map();
  const window = {
    addEventListener(type, fn) {
      if (!winListeners.has(type)) winListeners.set(type, []);
      winListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = winListeners.get(type);
      if (list) winListeners.set(type, list.filter((f) => f !== fn));
    },
    dispatchEvent(ev) {
      for (const fn of [...(winListeners.get(ev.type) || [])]) fn(ev);
    },
  };
  let scheduled = [];
  const fakeSetTimeout = (fn) => { const id = scheduled.length + 1; scheduled.push({ id, fn, cleared: false }); return id; };
  const fakeClearTimeout = (id) => { const item = scheduled.find((s) => s.id === id); if (item) item.cleared = true; };
  const flushTimers = () => {
    const todo = scheduled.filter((s) => !s.cleared);
    scheduled = [];
    for (const item of todo) item.fn();
  };
  const h = (tag, props, ...children) => {
    const el = new MiniEl(tag);
    if (props && typeof props === "object" && !(props instanceof MiniEl) && !Array.isArray(props)) {
      for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2).toLowerCase(), v);
        else el.setAttribute(k, v === true ? "" : v);
      }
    } else if (props !== undefined) children.unshift(props);
    for (const c of children.flat(Infinity)) if (c !== null && c !== undefined && c !== false) el.appendChild(c);
    return el;
  };
  let clearCount = 0;
  const clear = (el) => { clearCount++; el.children = []; return el; };

  const previewPayload = () => ({
    run: "sr_same", task: "st_1", task_name: "Maintain roadmap", scope: "",
    base_revision: 1, current_revision: 1, stale: false, applied_at: null, applied_revision: 0,
    review_unit: "F-1", review_status: "review",
    current: { revision: 1, roadmap: { goal: "Current", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
    proposed: { base_revision: 1, roadmap: { goal: "Proposed", lanes: [{ id: "l1" }], points: [{ id: "p1" }, { id: "p2" }] } },
  });
  let schedulesCalls = 0, previewCalls = 0;
  const context = vm.createContext({
    window, location: { hash: "#/map?roadmap=1" }, console,
    setTimeout: fakeSetTimeout, clearTimeout: fakeClearTimeout,
    Event: class { constructor(type) { this.type = type; } },
  });
  const synthetic = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
  }, { context });
  const modules = {
    "./api.js": synthetic({
      api: {
        schedules: async () => {
          schedulesCalls++;
          return { runs: [{ id: "sr_same", mode: "suggest", status: "ok", can_apply_roadmap: true, review: "F-1" }] };
        },
        scheduleRoadmapPreview: async () => { previewCalls++; return previewPayload(); },
        schedulesPost: async () => ({}),
      },
    }),
    "./dom.js": synthetic({ h, clear }),
    "./i18n.js": synthetic({ t: (k) => k }),
    "./icons.js": synthetic({ icon: (n) => h("svg", { "data-icon": n }) }),
    "./schedules-model.js": synthetic(schedulesModel),
  };
  const mod = new vm.SourceTextModule(read("js/roadmap-proposal.js"), { context });
  await mod.link((spec) => { if (!modules[spec]) throw new Error(`unexpected import: ${spec}`); return modules[spec]; });
  await mod.evaluate();

  const setDocCalls = [];
  const review = mod.namespace.createRoadmapProposalReview({}, { setDocument(doc) { setDocCalls.push(doc); } });
  review.panel._attached = true;
  await review.reload();
  assert.equal(schedulesCalls, 1);
  assert.equal(previewCalls, 1);
  assert.equal(setDocCalls.length, 1);
  assert.equal(clearCount, 1);
  const firstBanner = review.panel.children[0];
  assert.ok(firstBanner, "banner rendered on initial load");

  // Dispatch repeated ark:revision events with identical payload.
  for (let i = 0; i < 2; i++) {
    window.dispatchEvent({ type: "ark:revision" });
    flushTimers();
    await new Promise((r) => setTimeout(r, 0));
  }
  assert.equal(schedulesCalls, 3, "revisions re-queried schedules");
  assert.equal(previewCalls, 3, "revisions re-queried preview");
  assert.equal(clearCount, 1, "banner host was NOT cleared on identical payload");
  assert.equal(review.panel.children[0], firstBanner, "banner DOM node preserved");
  assert.equal(setDocCalls.length, 1, "setDocument was NOT called redundantly");
  review.destroy();
});

test("createRoadmapProposalReview tailors buttons/copy by source_kind and disables Accept when stale", async () => {
  class FakeNode {
    constructor(tag) {
      this.tagName = String(tag || "").toUpperCase();
      this.attrs = new Map();
      this.children = [];
      this.textContent = "";
      this.hidden = false;
      this.disabled = false;
      this.title = "";
      this.style = {};
      this.dataset = {};
      this.className = "";
      this.isConnected = true;
    }
    setAttribute(k, v) {
      const s = String(v);
      this.attrs.set(k, s);
      if (k === "class") this.className = s;
      if (k === "disabled") this.disabled = true;
      if (k === "title") this.title = s;
    }
    getAttribute(k) { return this.attrs.has(k) ? this.attrs.get(k) : null; }
    append(...nodes) {
      for (const n of nodes.flat(Infinity)) {
        if (n === null || n === undefined || n === false) continue;
        this.children.push(typeof n === "string" || typeof n === "number" ? { tagName: "#TEXT", textContent: String(n), textAll: () => String(n) } : n);
      }
    }
    appendChild(n) { this.append(n); return n; }
    replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
    remove() { this.isConnected = false; }
    addEventListener() {}
    find(pred) {
      if (pred(this)) return this;
      for (const c of this.children) {
        if (c && typeof c.find === "function") {
          const hit = c.find(pred);
          if (hit) return hit;
        }
      }
      return null;
    }
    textAll() {
      if (this.tagName === "#TEXT") return this.textContent;
      return this.children.map((c) => (typeof c === "string" ? c : c.textAll?.() || c.textContent || "")).join(" ");
    }
  }

  const prev = {
    document: globalThis.document,
    window: globalThis.window,
    Node: globalThis.Node,
    HTMLElement: globalThis.HTMLElement,
    localStorage: globalThis.localStorage,
    location: globalThis.location,
  };
  const doc = {
    baseURI: "http://127.0.0.1:8765/",
    documentElement: { lang: "zh", dataset: {} },
    createElement: (tag) => new FakeNode(tag),
    createElementNS: (_ns, tag) => new FakeNode(tag),
    createTextNode: (txt) => {
      const n = new FakeNode("#text");
      n.textContent = String(txt);
      return n;
    },
    dispatchEvent() {},
  };
  const fakeLocal = new Map([["ark.lang", "zh"]]);
  globalThis.Node = FakeNode;
  globalThis.HTMLElement = FakeNode;
  globalThis.document = doc;
  globalThis.location = { hash: "#/map?roadmap=1", pathname: "/", search: "" };
  globalThis.localStorage = {
    getItem: (k) => (fakeLocal.has(k) ? fakeLocal.get(k) : null),
    setItem: (k, v) => fakeLocal.set(k, String(v)),
    removeItem: (k) => fakeLocal.delete(k),
  };
  globalThis.window = {
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {},
    location: globalThis.location,
  };

  try {
    const { setLang } = await import("../../ark_studio/web/js/i18n.js");
    await setLang("zh");
    const { api } = await import("../../ark_studio/web/js/api.js");
    const { createRoadmapProposalReview } = await import("../../ark_studio/web/js/roadmap-proposal.js");

    const origSchedules = api.schedules;
    const origPreview = api.scheduleRoadmapPreview;
    const sampleDoc = { goal: "G", lanes: [{ id: "l1", name: "Core" }], points: [{ id: "p1", lane: "l1" }] };

    const mountWith = async (preview) => {
      api.schedules = async () => ({
        runs: [{ id: preview.run, mode: "suggest", status: "ok", can_apply_roadmap: true, review: preview.review_unit }],
      });
      api.scheduleRoadmapPreview = async () => preview;
      const ctrl = createRoadmapProposalReview(
        { S: {}, openSettingsAt() {}, openUnit() {}, toast() {} },
        { setDocument() {} },
      );
      await ctrl.reload();
      return ctrl;
    };

    try {
      // 1. Schedule proposal (fresh): shows Schedules button, schedule subtitle, enabled Accept button.
      const schedFresh = await mountWith({
        run: "sr_sched1", task: "st_1", task_name: "每周路线图", source_kind: "schedule",
        scope: "", base_revision: 1, current_revision: 1, stale: false,
        review_unit: "F-1", review_status: "review",
        current: { revision: 1, roadmap: sampleDoc }, proposed: { base_revision: 1, roadmap: sampleDoc },
      });
      assert.ok(schedFresh.panel.find((n) => n.getAttribute("data-roadmap-open-schedules") === "1"), "schedule proposal should render Schedules button");
      const schedAccept = schedFresh.panel.find((n) => n.getAttribute("data-accept-roadmap") === "sr_sched1");
      assert.equal(schedAccept.disabled, false);
      assert.equal(schedAccept.title, "");
      assert.match(schedFresh.panel.textAll(), /定时任务/);
      schedFresh.destroy();

      // 2. Agent proposal (stale): hides Schedules button, uses agent copy (no "定时任务"), disables Accept with tooltip.
      const agentStale = await mountWith({
        run: "sr_agent1", task: "s_20261221abc", task_name: "Agent session", source_kind: "agent",
        scope: "", base_revision: 2, current_revision: 5, stale: true,
        review_unit: "F-2", review_status: "review",
        current: { revision: 5, roadmap: sampleDoc }, proposed: { base_revision: 2, roadmap: sampleDoc },
      });
      assert.equal(agentStale.panel.find((n) => n.getAttribute("data-roadmap-open-schedules") === "1"), null, "agent proposal must hide Schedules button");
      const agentAccept = agentStale.panel.find((n) => n.getAttribute("data-accept-roadmap") === "sr_agent1");
      assert.equal(agentAccept.disabled, true, "stale proposal must disable Accept button");
      assert.match(agentAccept.title, /v2.*v5/);
      const agentText = agentStale.panel.textAll();
      assert.match(agentText, /智能体会话/);
      assert.match(agentText, /对应会话/);
      assert.doesNotMatch(agentText, /定时任务/);
      agentStale.destroy();

      // 3. Assistant proposal (stale): hides Schedules button, uses Assistant copy (no "定时任务"), disables Accept with tooltip.
      const asstStale = await mountWith({
        run: "sr_asst1", task: "owner", task_name: "Assistant", source_kind: "assistant",
        scope: "", base_revision: 3, current_revision: 4, stale: true,
        review_unit: "F-3", review_status: "review",
        current: { revision: 4, roadmap: sampleDoc }, proposed: { base_revision: 3, roadmap: sampleDoc },
      });
      assert.equal(asstStale.panel.find((n) => n.getAttribute("data-roadmap-open-schedules") === "1"), null, "assistant proposal must hide Schedules button");
      const asstAccept = asstStale.panel.find((n) => n.getAttribute("data-accept-roadmap") === "sr_asst1");
      assert.equal(asstAccept.disabled, true, "stale assistant proposal must disable Accept button");
      assert.match(asstAccept.title, /v3.*v4/);
      const asstText = asstStale.panel.textAll();
      assert.match(asstText, /项目助手|助手对话/);
      assert.doesNotMatch(asstText, /定时任务/);
      asstStale.destroy();
    } finally {
      api.schedules = origSchedules;
      api.scheduleRoadmapPreview = origPreview;
    }
  } finally {
    globalThis.document = prev.document;
    globalThis.window = prev.window;
    globalThis.Node = prev.Node;
    globalThis.HTMLElement = prev.HTMLElement;
    globalThis.localStorage = prev.localStorage;
    globalThis.location = prev.location;
  }
});

test("createRoadmapProposalReview passes view-specific highlights and toggles legend chips cleanly", async () => {
  class MiniEl {
    constructor(tag) {
      this.tag = tag; this.attrs = {}; this.children = []; this.listeners = {};
      this.className = ""; this.hidden = false; this.isConnected = true;
    }
    append(...kids) { for (const k of kids.flat(Infinity)) if (k != null && k !== false) this.children.push(k); }
    remove() { this.isConnected = false; }
    findAll(pred, out = []) {
      if (pred(this)) out.push(this);
      for (const c of this.children) if (c instanceof MiniEl) c.findAll(pred, out);
      return out;
    }
    click() { this.listeners.click?.(); }
  }
  const h = (tag, props, ...kids) => {
    const el = new MiniEl(tag);
    if (props && typeof props === "object" && !(props instanceof MiniEl) && !Array.isArray(props)) {
      for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") el.className = v;
        else if (k === "onclick") el.listeners.click = v;
        else el.attrs[k] = String(v);
      }
    } else if (props !== undefined) kids.unshift(props);
    el.append(...kids);
    return el;
  };
  const clear = (el) => { el.children = []; return el; };

  async function mount(preview) {
    const calls = [];
    const roadmapPanel = { setDocument(doc, opts) { calls.push({ doc, opts }); } };
    const context = vm.createContext({ setTimeout, clearTimeout, console });
    const synthetic = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
      for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
    }, { context });
    const mods = {
      "./api.js": synthetic({
        api: {
          schedules: async () => ({ runs: [{ id: preview.run, mode: "suggest", status: "ok", can_apply_roadmap: true, review: "F-1" }] }),
          scheduleRoadmapPreview: async () => preview,
          schedulesPost: async () => ({}),
        },
      }),
      "./dom.js": synthetic({ clear, h }),
      "./i18n.js": synthetic({ t: (key) => key }),
      "./icons.js": synthetic({ icon: (name) => h("i", { "data-icon": name }) }),
      "./schedules-model.js": synthetic(schedulesModel),
    };
    const mod = new vm.SourceTextModule(read("js/roadmap-proposal.js"), { context });
    await mod.link((spec) => mods[spec]);
    await mod.evaluate();
    const ctrl = mod.namespace.createRoadmapProposalReview({}, roadmapPanel);
    await ctrl.reload();
    return { ctrl, calls };
  }

  const diffPreview = {
    run: "sr_diff", review_status: "review", stale: false, task_name: "Maintain roadmap",
    current: { revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }, { id: "l_drop" }], points: [{ id: "p1" }, { id: "p_drop" }] } },
    proposed: { base_revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }, { id: "l_add" }], points: [{ id: "p1" }, { id: "p_add" }] } },
  };
  const { ctrl, calls } = await mount(diffPreview);
  // Default view is "current": highlights removed points & lanes only.
  const firstCall = calls.at(-1);
  assert.equal(firstCall.doc, diffPreview.current.roadmap);
  assert.deepEqual([...firstCall.opts.highlight.removedPointIds], ["p_drop"]);
  assert.deepEqual([...firstCall.opts.highlight.removedLaneIds], ["l_drop"]);
  assert.equal(firstCall.opts.highlight.addedPointIds, undefined);
  let chip = ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-highlight"]);
  assert.equal(chip.length, 1);
  assert.equal(chip[0].attrs["data-roadmap-proposal-highlight"], "removed");

  // Switch to "proposed": highlights added points & lanes only.
  const propBtn = ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-view"] === "proposed")[0];
  propBtn.click();
  const propCall = calls.at(-1);
  assert.equal(propCall.doc, diffPreview.proposed.roadmap);
  assert.deepEqual([...propCall.opts.highlight.addedPointIds], ["p_add"]);
  assert.deepEqual([...propCall.opts.highlight.addedLaneIds], ["l_add"]);
  assert.equal(propCall.opts.highlight.removedPointIds, undefined);
  chip = ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-highlight"]);
  assert.equal(chip.length, 1);
  assert.equal(chip[0].attrs["data-roadmap-proposal-highlight"], "added");

  // Switch back to "current": restores removed highlight & chip.
  const curBtn = ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-view"] === "current")[0];
  curBtn.click();
  assert.equal(calls.at(-1).doc, diffPreview.current.roadmap);
  assert.deepEqual([...calls.at(-1).opts.highlight.removedPointIds], ["p_drop"]);
  assert.equal(ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-highlight"])[0].attrs["data-roadmap-proposal-highlight"], "removed");
  ctrl.destroy();

  // No-diff preview: passes null highlight and renders no highlight chip in either view.
  const samePreview = {
    run: "sr_same", review_status: "review", stale: false, task_name: "Maintain roadmap",
    current: { revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
    proposed: { base_revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
  };
  const same = await mount(samePreview);
  assert.equal(same.calls.at(-1).opts.highlight, null);
  assert.equal(same.ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-highlight"]).length, 0);
  same.ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-view"] === "proposed")[0].click();
  assert.equal(same.calls.at(-1).opts.highlight, null);
  assert.equal(same.ctrl.panel.findAll((el) => el.attrs["data-roadmap-proposal-highlight"]).length, 0);
  same.ctrl.destroy();

  // Sanity: imported pure diff helper stays consistent.
  assert.equal(roadmapProposalDiff(samePreview).hasChanges, false);
  assert.equal(roadmapHighlightForView(samePreview, "proposed"), null);
});
