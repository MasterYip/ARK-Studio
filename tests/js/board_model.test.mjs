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
