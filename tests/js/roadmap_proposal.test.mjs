// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/roadmap_proposal.test.mjs
// Scheduled roadmap suggestion acceptance (T-0818): Home card detection and
// navigation, Map > Roadmap current/proposed preview, stale warning, and
// accept_roadmap posting.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import {
  isRoadmapProposalItem, parseMapQuery, pendingRoadmapRuns, roadmapAcceptBody,
  roadmapMapHash, roadmapPreviewPending, roadmapProposalDocument, roadmapProposalMeta,
  roadmapProposalRunId, roadmapProposalState, roadmapProposalSummary, selectRoadmapProposal,
} from "../../ark_studio/web/js/schedules-model.js";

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
    laneDelta: 0, pointDelta: 0, goalChanged: true, changed: true,
  });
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
  assert.match(panel, /setDocument\?\.\(roadmapProposalDocument/);
  assert.match(panel, /data-roadmap-proposal-view/);
  assert.match(panel, /data-accept-roadmap/);
  assert.match(panel, /data-roadmap-proposal-state/);

  const map = read("js/views/map.js");
  assert.match(map, /createRoadmapProposalReview/);
  assert.match(map, /parseMapQuery/);
  assert.match(read("js/app.js"), /opts\.hash/);
  assert.match(read("js/graph-roadmap.js"), /setDocument\(doc\)/);

  const sw = read("sw.js");
  assert.match(sw, /const CACHE_VERSION = "ark-shell-v\d+"/);
  assert.match(sw, /"\.\/js\/roadmap-proposal\.js"/);
  assert.match(sw, /"\.\/css\/roadmap-proposal\.css"/);
  assert.match(read("index.html"), /css\/roadmap-proposal\.css/);

  const en = read("js/i18n-en.js");
  const zh = read("js/i18n-zh.js");
  for (const key of [
    "schedule.roadmap_review_title", "schedule.roadmap_review_open", "schedule.roadmap_toggle_current",
    "schedule.roadmap_toggle_proposed", "schedule.roadmap_accept", "schedule.roadmap_stale_warning",
    "schedule.roadmap_retired", "schedule.roadmap_chip",
  ]) {
    assert.ok(en.includes(`"${key}"`), `i18n-en missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `i18n-zh missing ${key}`);
  }
});
