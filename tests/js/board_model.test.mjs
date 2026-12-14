// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/board_model.test.mjs
// Message board and task board helpers (board-model.js, server: myboard.go).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadModel() {
  const source = await readFile(new URL("../../ark_studio/web/js/board-model.js", import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: "board-model.js" });
  await module.link(() => { throw new Error("board-model must stay dependency-free"); });
  await module.evaluate();
  return module.namespace;
}

const m = await loadModel();
const plain = (v) => JSON.parse(JSON.stringify(v));

const project = {
  id: "prj_a", name: "Grasp",
  groups: {
    decision: [{ key: "u:D-1", uid: "D-1", title: "Pick loss", since: "2026-11-27T10:00:00.000000Z", new: true, lines: ["seg/loss"] }],
    review: [{ key: "u:T-2", uid: "T-2", title: "Ablation", since: "2026-11-28T09:00:00.000000Z", new: false, lines: ["seg/abl"] }],
    reply: [{ key: "c:9", id: 9, uid: "D-1", title: "Pick loss", at: "2026-11-28T08:00:00.000000Z", new: true }],
    session: [{ key: "s:x", id: "x", state: "done", title: "Sweep", at: "2026-11-26T08:00:00.000000Z", new: true, task_ref: "T-2" }],
    assigned: [{ key: "a:T-5", uid: "T-5", title: "Write intro", since: "2026-11-25T08:00:00.000000Z", new: false }],
  },
};

test("projectMessages flattens kinds, unseen first then newest", () => {
  const list = m.projectMessages(project);
  assert.deepEqual(plain(list.map((x) => x.key)), ["c:9", "u:D-1", "s:x", "u:T-2", "a:T-5"]);
  assert.equal(list.find((x) => x.key === "a:T-5").kind, "assigned");
  assert.equal(list.find((x) => x.key === "a:T-5").source, "assigned");
  assert.equal(list[0].project, "prj_a");
});

test("messageCounts and filterKind", () => {
  const list = m.projectMessages(project);
  assert.deepEqual(plain(m.messageCounts(list)), { total: 5, new: 3, decision: 1, review: 1, assigned: 1, reply: 1, session: 1 });
  assert.equal(m.filterKind(list, "review").length, 1);
  assert.equal(m.filterKind(list, "assigned").length, 1);
  assert.equal(m.filterKind(list, "all").length, 5);
});

test("groupByKind keeps empty columns in order", () => {
  const groups = m.groupByKind(m.projectMessages({ id: "p", groups: { reply: project.groups.reply } }));
  assert.deepEqual(plain(groups.map((g) => [g.kind, g.items.length])), [["decision", 0], ["review", 0], ["assigned", 0], ["reply", 1], ["session", 0]]);
});

test("groupByLine puts replies and sessions with their unit's line, no line last", () => {
  const lanes = m.groupByLine(m.projectMessages(project));
  const byLine = Object.fromEntries(lanes.map((l) => [l.line, l.items.map((x) => x.key)]));
  assert.deepEqual(plain(byLine["seg/loss"]), ["c:9", "u:D-1"]);
  assert.deepEqual(plain(byLine["seg/abl"]), ["s:x", "u:T-2"]);
  assert.equal(lanes[lanes.length - 1].line, "");
});

test("dropMessage removes one item of one project", () => {
  const data = { projects: [project, { id: "prj_b", groups: { reply: [{ key: "c:9" }] } }] };
  const next = m.dropMessage(data, "prj_a", "reply", "c:9");
  assert.equal(next.projects[0].groups.reply.length, 0);
  assert.equal(next.projects[1].groups.reply.length, 1);
  assert.equal(data.projects[0].groups.reply.length, 1, "input unchanged");
});

test("boardProjects drops empty projects and leads with unseen", () => {
  const quiet = { id: "prj_q", groups: { review: [{ key: "u:Q-1", since: "2026-11-28T12:00:00Z", new: false }] } };
  const empty = { id: "prj_e", groups: {} };
  const list = m.boardProjects({ projects: [quiet, empty, project] });
  assert.deepEqual(plain(list.map((e) => e.project.id)), ["prj_a", "prj_q"]);
  assert.deepEqual(plain(m.boardTotals({ projects: [quiet, project] })), { total: 6, new: 3 });
});

test("taskBoard merges statuses into five columns and hides old done", () => {
  const now = Date.parse("2026-11-28T00:00:00Z");
  const tasks = [
    { uid: "T-1", status: "inbox", updated_at: "2026-11-27T00:00:00Z" },
    { uid: "T-2", status: "open", updated_at: "2026-11-26T00:00:00Z" },
    { uid: "T-3", status: "active", updated_at: "2026-11-27T00:00:00Z" },
    { uid: "T-4", status: "done", updated_at: "2026-11-20T00:00:00Z" },
    { uid: "T-5", status: "done", updated_at: "2026-10-01T00:00:00Z" },
  ];
  const board = m.taskBoard(tasks, { now });
  assert.deepEqual(plain(board.columns.map((c) => [c.id, c.items.map((u) => u.uid)])),
    [["todo", ["T-1", "T-2"]], ["active", ["T-3"]], ["review", []], ["blocked", []], ["done", ["T-4"]]]);
  assert.equal(board.hiddenDone, 1);
  assert.equal(board.byStatus.done, 2);
  assert.equal(board.total, 5);
});

test("taskLanes splits by line, no line last, with done counts", () => {
  const now = Date.parse("2026-11-28T00:00:00Z");
  const tasks = [
    { uid: "T-1", status: "open", tags: ["branch:b/x"], updated_at: "2026-11-27T00:00:00Z" },
    { uid: "T-2", status: "done", tags: ["branch:b/x"], updated_at: "2026-11-27T00:00:00Z" },
    { uid: "T-3", status: "active", tags: [], updated_at: "2026-11-27T00:00:00Z" },
    { uid: "T-4", status: "review", tags: ["branch:a"], updated_at: "2026-11-27T00:00:00Z" },
  ];
  const lanes = m.taskLanes(m.taskBoard(tasks, { now }));
  assert.deepEqual(plain(lanes.map((l) => [l.line, l.total, l.done])), [["a", 1, 0], ["b/x", 2, 1], ["", 1, 0]]);
});

test("taskProgress counts children, else the status step", () => {
  const units = [{ uid: "T-9", parents: ["T-1"], status: "done" }, { uid: "T-8", parents: [{ uid: "T-1" }], status: "open" }];
  const kids = m.childrenIndex(units);
  assert.deepEqual(plain(m.taskProgress({ uid: "T-1", status: "active" }, kids)), { mode: "children", done: 1, total: 2, ratio: 0.5 });
  assert.equal(m.taskProgress({ uid: "T-2", status: "review" }, kids).done, 2);
  assert.equal(m.taskProgress({ uid: "T-2", status: "blocked" }, kids).done, 1);
  assert.equal(m.unitLine({ tags: ["x", "branch:seg/loss"] }), "seg/loss");
  assert.equal(m.unitLine({}), "");
});

test("latestNote prefers the newest dated line of the excerpt", () => {
  assert.equal(m.latestNote({ excerpt: "Plan: sweep seeds. 2026-11-27 seed 3 fixed, rerun queued" }), "2026-11-27 seed 3 fixed, rerun queued");
  assert.equal(m.latestNote({ excerpt: "## Goal **fast** loader" }), "Goal fast loader");
});

test("actorName reads actors and falls back for the browser actor", () => {
  assert.equal(m.actorName("agent:ana/codex"), "codex");
  assert.equal(m.actorName("human:web:ana"), "ana");
  assert.equal(m.actorName("human:ui", "lin"), "lin");
  assert.equal(m.actorName("bob"), "bob");
  assert.equal(m.actorName("", "x"), "x");
});

test("T-0264 filterUnreadMessages and filterUnreadProjects filter only when enabled", () => {
  const msgs = [
    { key: "review:T-1", new: true },
    { key: "review:T-2", new: false },
    { key: "decision:D-1", new: true },
  ];
  assert.equal(m.filterUnreadMessages(msgs, false).length, 3);
  assert.deepEqual(m.filterUnreadMessages(msgs, true).map((x) => x.key), ["review:T-1", "decision:D-1"]);

  const entries = [
    { project: { id: "p1" }, messages: [{ key: "a", new: false }] },
    { project: { id: "p2" }, messages: [{ key: "b", new: true }, { key: "c", new: false }] },
    { project: { id: "p3" }, messages: [] },
  ];
  assert.equal(m.filterUnreadProjects(entries, false).length, 3);
  assert.deepEqual(m.filterUnreadProjects(entries, true).map((e) => e.project.id), ["p2"]);
});

test("T-0269 global board modes, allBoardMessages, unifiedKindCounts, and groupByProject", () => {
  assert.equal(m.normalizeGlobalBoardMode("unified"), "unified");
  assert.equal(m.normalizeGlobalBoardMode("projects"), "projects");
  assert.equal(m.normalizeGlobalBoardMode("lanes"), "lanes");
  assert.equal(m.normalizeGlobalBoardMode("bogus"), "unified");
  assert.equal(m.normalizeUnifiedGroupMode("line"), "line");
  assert.equal(m.normalizeUnifiedGroupMode("project"), "project-line");
  assert.equal(m.normalizeUnifiedGroupMode("project-line"), "project-line");
  assert.equal(m.normalizeUnifiedGroupMode("unknown"), "project-line");

  const board = {
    projects: [
      {
        id: "p1", name: "Alpha",
        groups: {
          decision: [{ uid: "D-1", title: "Pick A", lines: ["vision"], since: "2026-12-03T08:00:00Z", new: true }],
          review: [{ uid: "T-1", title: "Review 1", lines: ["vision"], since: "2026-12-03T07:00:00Z", new: false }],
          reply: [{ id: 10, uid: "T-1", kind: "mention", at: "2026-12-03T09:00:00Z", new: true }],
        },
      },
      {
        id: "p2", name: "Beta",
        groups: {
          session: [{ id: "s1", state: "waiting", lines: ["audio"], at: "2026-12-03T09:30:00Z", new: true }],
          assigned: [{ uid: "T-9", title: "Assigned task", since: "2026-12-03T06:00:00Z", new: false }],
        },
      },
    ],
  };

  const all = m.allBoardMessages(board);
  assert.equal(all.length, 5);
  assert.equal(all[0].project, "p2"); // newest unseen first
  assert.equal(m.allBoardMessages(board, { onlyUnread: true }).length, 3);
  assert.equal(m.allBoardMessages(board, { project: "p1" }).length, 3);

  const counts = m.unifiedKindCounts(all);
  assert.equal(counts.all, 5);
  assert.equal(counts.new, 3);
  assert.equal(counts.decision, 1);
  assert.equal(counts.decision_new, 1);
  assert.equal(counts.review, 1);
  assert.equal(counts.review_new, 0);
  assert.equal(counts.reply, 1);
  assert.equal(counts.mention, 1);
  assert.equal(counts.session, 1);
  assert.equal(counts.assigned, 1);

  const byProj = m.groupByProject(all);
  assert.deepEqual(byProj.map((g) => g.project), ["p1", "p2"]); // p1 has 2 unseen, p2 has 1 unseen
  assert.equal(byProj[0].items.length, 3);
  assert.equal(byProj[1].items.length, 2);

  // Two-level Project -> Research Line hierarchy
  const byProjLine = m.groupByProjectLine(all);
  assert.deepEqual(byProjLine.map((g) => g.project), ["p1", "p2"]);
  assert.deepEqual(byProjLine[0].lines.map((l) => l.line), ["vision"]); // reply on T-1 inherits "vision"
  assert.equal(byProjLine[0].lines[0].items.length, 3);
  assert.deepEqual(byProjLine[1].lines.map((l) => l.line), ["audio", ""]); // no-line last
});

test("aggregateRuntimePulse merges needs, all running agent curves, shared GPU servers and devices", () => {
  const agg = m.aggregateRuntimePulse([
    {
      id: "p1", name: "Alpha",
      pulse: {
        health: "attention",
        needs_breakdown: { approval: 1, approval_unread: 1, decision: 2, decision_unread: 1, total: 3, unread: 2 },
        agents: {
          running: 2, waiting: 1, errored: 0, stalled: 0, total: 3,
          items: [
            { id: "s_run_1", title: "Alpha Run 1", state: "running", tokens: 5000, last_at: "2026-12-03T10:00:00Z" },
            { id: "s_run_0tok", title: "Alpha Fresh Run", state: "running", tokens: 0, last_at: "2026-12-03T10:05:00Z" },
          ],
        },
        token_series: {
          window_min: 60, bucket_min: 5,
          buckets: [
            { at: "2026-12-03T09:55:00Z", total: 1000, cache_read: 200, events: 2 },
            { at: "2026-12-03T10:00:00Z", total: 2000, cache_read: 400, events: 4 },
          ],
          sessions: [
            { id: "s_run_1", title: "Alpha Run 1", state: "running", tokens_1h: 3000, buckets: [1000, 2000] },
          ],
        },
        gpu: {
          configured: true, enabled: true, running: 1, queued: 1, failed: 0,
          items: [{ id: "j1", name: "train-a", status: "running", server_name: "gpu-01" }],
          servers: [{
            name: "gpu-01", occupied_by_us: true,
            slots: [
              { index: 0, util_pct: 80, own_util_pct: 80, mem_pct: 60, own_mem_pct: 60, ours: true, tasks: ["T-1"] },
              { index: 1, util_pct: 5, own_util_pct: 0, mem_pct: 5, own_mem_pct: 0, ours: false, tasks: [] },
            ],
          }],
        },
        devices: {
          items: [{ id: "d1", label: "gpu-01", kind: "gpu-server", state: "online", running_jobs: 1 }],
        },
      },
    },
    {
      id: "p2", name: "Beta",
      pulse: {
        health: "alert",
        needs_breakdown: { acceptance: 4, acceptance_unread: 3, total: 4, unread: 3 },
        agents: {
          running: 1, waiting: 0, errored: 1, stalled: 0, total: 2,
          items: [
            { id: "s_run_2", title: "Beta Run", state: "running", tokens: 9000, last_at: "2026-12-03T10:02:00Z" },
            { id: "s_err_1", title: "Beta Err", state: "error", tokens: 1200, last_at: "2026-12-03T09:50:00Z" },
          ],
        },
        token_series: {
          window_min: 60, bucket_min: 5,
          buckets: [
            { at: "2026-12-03T09:55:00Z", total: 500, cache_read: 100, events: 1 },
            { at: "2026-12-03T10:00:00Z", total: 4000, cache_read: 800, events: 6 },
          ],
          sessions: [
            { id: "s_run_2", title: "Beta Run", state: "running", tokens_1h: 4500, buckets: [500, 4000] },
          ],
        },
        gpu: {
          configured: true, enabled: true, running: 1, queued: 0, failed: 1,
          items: [{ id: "j2", name: "eval-b", status: "running", server_name: "gpu-01" }],
          servers: [{
            name: "gpu-01", occupied_by_us: true,
            slots: [
              { index: 0, util_pct: 80, own_util_pct: 0, mem_pct: 60, own_mem_pct: 0, ours: false, tasks: [] },
              { index: 1, util_pct: 70, own_util_pct: 70, mem_pct: 50, own_mem_pct: 50, ours: true, tasks: ["T-2"] },
            ],
          }],
        },
        devices: {
          items: [
            { id: "d1", label: "gpu-01", kind: "gpu-server", state: "online", running_jobs: 1 },
            { id: "d2", label: "pc-01", kind: "worker", state: "online", running_jobs: 0 },
          ],
        },
      },
    },
  ]);

  // Health & needs totals
  assert.equal(agg.health, "alert");
  assert.equal(agg.needs_breakdown.total, 7);
  assert.equal(agg.needs_breakdown.unread, 5);
  assert.equal(agg.needs_breakdown.approval, 1);
  assert.equal(agg.needs_breakdown.acceptance, 4);
  assert.equal(agg.needs_breakdown.decision, 2);

  // Agents & token curves: ALL 3 running sessions (including 0-tok fresh running session!) appear
  assert.equal(agg.agents.running, 3);
  assert.equal(agg.agents.errored, 1);
  assert.deepEqual(agg.token_series.buckets.map((b) => b.total), [1500, 6000]);
  assert.deepEqual(agg.token_series.sessions.map((s) => s.id), ["s_run_2", "s_run_1", "s_run_0tok"]);
  assert.equal(agg.token_series.sessions[0].project_name, "Beta");
  assert.equal(agg.token_series.sessions[2].project_name, "Alpha");
  // Color index synced between agent items and token curves
  const colorMap = new Map(agg.token_series.sessions.map((s) => [s.id, s.color_index]));
  for (const it of agg.agents.items) {
    if (colorMap.has(it.id)) assert.equal(it.color_index, colorMap.get(it.id));
  }

  // GPU server deduplicated & slot ownership merged across projects
  assert.equal(agg.gpu.servers.length, 1);
  assert.equal(agg.gpu.total_gpus, 2);
  assert.equal(agg.gpu.ours_gpus, 2);
  assert.equal(agg.gpu.free_gpus, 0);
  assert.equal(agg.gpu.running, 2);
  assert.equal(agg.gpu.queued, 1);
  assert.equal(agg.gpu.failed, 1);

  // Devices deduplicated & running_jobs summed
  assert.equal(agg.devices.total, 2);
  assert.equal(agg.devices.online, 2);
  assert.equal(agg.devices.workers, 1);
  assert.equal(agg.devices.items.find((d) => d.id === "d1").running_jobs, 2);
});

test("aggregateOverview merges Hero stats, KPIs and 14-day trend bars across projects", () => {
  const ov = m.aggregateOverview([
    {
      id: "p1",
      overview: {
        stats: { total: 100, links: 140, by_type: { claim: 12, task: 50 } },
        kpis: { active: { now: 10 }, review: { now: 3 }, blocked: { now: 1 }, overdue: { now: 0 }, open: { now: 22 } },
        days: [
          { date: "2026-12-02", created: 4, completed: 2 },
          { date: "2026-12-03", created: 6, completed: 5 },
        ],
        updated: "2026-12-03T10:00:00Z",
      },
    },
    {
      id: "p2",
      overview: {
        stats: { total: 40, links: 60, by_type: { claim: 4, task: 18 } },
        kpis: { active: { now: 5 }, review: { now: 2 }, blocked: { now: 2 }, overdue: { now: 1 }, open: { now: 11 } },
        days: [
          { date: "2026-12-02", created: 3, completed: 1 },
          { date: "2026-12-03", created: 2, completed: 4 },
        ],
        updated: "2026-12-03T11:30:00Z",
      },
    },
  ]);
  assert.equal(ov.hasData, true);
  assert.equal(ov.projectCount, 2);
  assert.equal(ov.stats.total, 140);
  assert.equal(ov.stats.links, 200);
  assert.equal(ov.stats.by_type.claim, 16);
  assert.equal(ov.stats.by_type.task, 68);
  assert.equal(ov.kpis.active.now, 15);
  assert.equal(ov.kpis.review.now, 5);
  assert.equal(ov.kpis.blocked.now, 3);
  assert.equal(ov.kpis.overdue.now, 1);
  assert.equal(ov.kpis.open.now, 33);
  assert.deepEqual(ov.days, [
    { date: "2026-12-02", created: 7, completed: 3 },
    { date: "2026-12-03", created: 8, completed: 9 },
  ]);
  assert.equal(ov.updated, "2026-12-03T11:30:00Z");
});

test("groupTokenSeries splits sessions by provider, model, and project with independent peaks", async () => {
  const hw = await import("../../ark_studio/web/js/home-widgets-model.js");
  const sessions = [
    { id: "s1", title: "Big", provider: "antigravity", model: "gemini-3-pro", project_id: "p1", project_name: "ARK", state: "running", tokens_1h: 2800000, buckets: [0, 2500000, 300000] },
    { id: "s2", title: "Small", provider: "claude", model: "claude-sonnet", project_id: "p2", project_name: "FPS", state: "running", tokens_1h: 1700, buckets: [500, 1200, 0] },
    { id: "s3", title: "Second", provider: "antigravity", model: "gemini-3-flash", project_id: "p2", project_name: "FPS", state: "idle", tokens_1h: 4000, buckets: [1000, 2000, 1000] },
  ];
  const byProv = hw.groupTokenSeries(sessions, "provider", { bucketLen: 3 });
  assert.deepEqual(byProv.map((g) => g.label), ["Antigravity", "Claude"]);
  assert.equal(byProv[0].sessions.length, 2);
  assert.equal(byProv[0].peak, 2502000);
  assert.equal(byProv[1].sessions.length, 1);
  assert.equal(byProv[1].peak, 1200); // independent scale, not squashed by 2.5M!

  const byProj = hw.groupTokenSeries(sessions, "project", { bucketLen: 3 });
  assert.deepEqual(byProj.map((g) => g.label), ["ARK", "FPS"]);
  assert.equal(byProj[1].sessions.length, 2);

  // Regression: literal "None" / "null" provider strings (from pyjson.Str(nil)) must fall back to platform/model
  const withNone = hw.groupTokenSeries([
    { id: "s4", title: "A", provider: "None", platform: "antigravity", model: "gemini-4-neon-high", state: "running", tokens_1h: 1000, buckets: [1000] },
    { id: "s5", title: "B", provider: "None", platform: "", model: "claude-opus-4", state: "idle", tokens_1h: 500, buckets: [500] },
  ], "provider", { bucketLen: 1 });
  assert.deepEqual(withNone.map((g) => g.label), ["Antigravity", "Claude"]);
});

test("T-0269 R5 multi-select project filter helpers (normalize, toggle, filterEntries, allBoardMessages)", () => {
  const avail = ["p1", "p2", "p3"];
  assert.equal(m.normalizeSelectedProjects(null, avail), null);
  assert.equal(m.normalizeSelectedProjects("all", avail), null);
  assert.deepEqual(m.normalizeSelectedProjects("p2", avail), ["p2"]);
  assert.deepEqual(m.normalizeSelectedProjects(["p1", "p2", "p1"], avail), ["p1", "p2"]);
  // All available selected collapses to null (unfiltered)
  assert.equal(m.normalizeSelectedProjects(["p1", "p2", "p3"], avail), null);
  // Explicit empty array stays empty (none selected)
  assert.deepEqual(m.normalizeSelectedProjects([], avail), []);
  // Stale IDs that no longer exist fall back to null (all)
  assert.equal(m.normalizeSelectedProjects(["deleted_1"], avail), null);

  // Toggle from all -> removes one project
  const afterUncheck = m.toggleSelectedProject(null, "p2", avail);
  assert.deepEqual(afterUncheck, ["p1", "p3"]);
  // Toggle back -> collapses back to null (all)
  assert.equal(m.toggleSelectedProject(afterUncheck, "p2", avail), null);
  // Toggle another off -> leaves single project
  assert.deepEqual(m.toggleSelectedProject(afterUncheck, "p3", avail), ["p1"]);

  const data = {
    projects: [
      { id: "p1", name: "One", groups: { decision: [{ uid: "D-1", title: "A", new: true, since: "2026-12-03T10:00:00Z" }] } },
      { id: "p2", name: "Two", groups: { review: [{ uid: "T-2", title: "B", new: false, since: "2026-12-03T11:00:00Z" }] } },
      { id: "p3", name: "Three", groups: { decision: [{ uid: "D-3", title: "C", new: true, since: "2026-12-03T12:00:00Z" }] } },
    ],
  };
  const entries = m.boardProjects(data);
  assert.deepEqual(m.filterEntriesByProjects(entries, null).map((e) => e.project.id).sort(), ["p1", "p2", "p3"]);
  assert.deepEqual(m.filterEntriesByProjects(entries, ["p1", "p3"]).map((e) => e.project.id).sort(), ["p1", "p3"]);
  assert.deepEqual(m.filterEntriesByProjects(entries, []).map((e) => e.project.id), []);

  assert.deepEqual(m.allBoardMessages(data, { projects: ["p1", "p3"] }).map((x) => x.project).sort(), ["p1", "p3"]);
  assert.deepEqual(m.allBoardMessages(data, { projects: [] }), []);
});

test("aggregateRuntimePulse preserves 7d/30d token series windows and MyBoard/Home pulse_window wiring", async () => {
  const hw = await import("../../ark_studio/web/js/home-widgets-model.js");
  const buckets120 = Array.from({ length: 120 }, (_, i) => ({
    at: new Date(Date.UTC(2026, 10, 5) + i * 6 * 3600_000).toISOString(),
    total: i === 119 ? 4000 : 100,
    cache_read: 0,
    events: 1,
  }));
  const agg = m.aggregateRuntimePulse([
    {
      id: "p1", name: "Alpha",
      pulse: {
        health: "healthy",
        agents: { running: 1, total: 1, subagents_running: 2, bg_tasks_running: 1, items: [{ id: "s1", title: "A", state: "running", tokens: 15900 }] },
        token_series: {
          window_label: "30d",
          window_min: 43200,
          bucket_min: 360,
          buckets: buckets120,
          sessions: [{ id: "s1", title: "A", state: "running", tokens_1h: 15900, buckets: buckets120.map((b) => b.total) }],
        },
      },
    },
    {
      id: "p2", name: "Beta",
      pulse: {
        health: "healthy",
        agents: { running: 1, total: 1, subagents_running: 1, bg_tasks_running: 2, items: [{ id: "s2", title: "Fresh", state: "running", tokens: 0 }] },
        token_series: {
          window_label: "30d",
          window_min: 43200,
          bucket_min: 360,
          buckets: buckets120.map((b) => ({ ...b, total: 50 })),
          sessions: [],
        },
      },
    },
  ]);
  assert.equal(agg.agents.subagents_running, 3);
  assert.equal(agg.agents.bg_tasks_running, 3);
  assert.equal(agg.token_series.window_min, 43200);
  assert.equal(agg.token_series.bucket_min, 360);
  assert.equal(agg.token_series.buckets.length, 120);
  assert.equal(agg.token_series.buckets[119].total, 4050);
  assert.equal(agg.token_series.sessions.find((s) => s.id === "s2").buckets.length, 120);
  const norm = hw.normalizePulse(agg);
  assert.equal(norm.agents.subagents_running, 3);
  assert.equal(norm.agents.bg_tasks_running, 3);
  assert.equal(norm.token_series.window_label, "30d");
  assert.equal(norm.agents.token_curve.window_label, "30d");
  assert.equal(norm.token_series.bucket_min, 360);

  // Verify MyBoard + Overview + App pulse_window wiring is intact.
  const apiSrc = await readFile(new URL("../../ark_studio/web/js/api.js", import.meta.url), "utf8");
  assert.match(apiSrc, /meBoard:\s*\(\{\s*project\s*=\s*"",\s*fresh\s*=\s*false,\s*pulseWindow\s*=\s*""\s*\}/);
  assert.match(apiSrc, /pulse_window:\s*pulseWindow\s*\|\|\s*undefined/);

  const boardUiSrc = await readFile(new URL("../../ark_studio/web/js/board-ui.js", import.meta.url), "utf8");
  assert.match(boardUiSrc, /api\.meBoard\(\{\s*project,\s*fresh,\s*pulseWindow:/);
  assert.match(boardUiSrc, /fetchTokenSeriesWindow/);
  assert.match(boardUiSrc, /onRefreshPulse:\s*async\s*\(\{\s*window:\s*win,\s*fresh\s*=\s*false\s*\}\s*=\s*\{\}\)/);
  assert.match(boardUiSrc, /PULSE_WINDOW_CHANGED/);

  const overviewSrc = await readFile(new URL("../../ark_studio/web/js/views/overview.js", import.meta.url), "utf8");
  assert.match(overviewSrc, /fetchTokenSeriesWindow/);
  assert.match(overviewSrc, /api\.overview\(\s*\{\s*noCache:\s*true\s*\}/);

  const appSrc = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  assert.match(appSrc, /pulse_window:\s*getCurveWindow\(\)/);
});
