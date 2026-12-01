import assert from "node:assert/strict";
import test from "node:test";

import { projectRows, projectStatus, memberCount } from "../../ark_studio/web/js/projects-list-model.js";

const projects = [
  { id: "a", name: "Alpha", permission: "admin", updated: "2026-11-20T00:00:00Z", grants: [{}, {}], team_grants: [{}], path: "/srv/a.ark" },
  { id: "b", name: "Beta", permission: "read", my_last_active_at: "2026-11-29T00:00:00Z", archived: true },
  { id: "c", name: "Gamma", permission: "write", updated: "2026-11-28T00:00:00Z", grants: [] },
  { id: "ark-demo", name: "Demo", permission: "admin", demo: true },
];

test("status, members and permission-based actions", () => {
  assert.equal(projectStatus({ archived: true }), "archived");
  assert.equal(projectStatus({ demo: true }), "demo");
  assert.equal(projectStatus({}), "active");
  assert.equal(memberCount(projects[0]), 3);
  assert.equal(memberCount(projects[1]), null);
  const rows = projectRows(projects, { openId: "c" });
  const by = Object.fromEntries(rows.map((row) => [row.id, row]));
  // Open project first, then by last activity, archived last.
  assert.deepEqual(rows.map((row) => row.id), ["c", "a", "ark-demo", "b"]);
  assert.deepEqual(by.a.actions, { open: true, export: true, archive: true });
  assert.deepEqual(by.b.actions, { open: true, export: true, archive: false });
  assert.deepEqual(by.c.actions, { open: false, export: true, archive: false });
  assert.equal(by["ark-demo"].actions.archive, false);
  assert.equal(by.b.lastActive, "2026-11-29T00:00:00Z");
  // Folders only in the admin list.
  assert.equal(by.a.location, "");
  assert.equal(projectRows(projects, { admin: true }).find((row) => row.id === "a").location, "/srv/a.ark");
});

test("local mode archives only the open project (requests act on it)", () => {
  const rows = projectRows(projects, { local: true, openId: "a" });
  assert.equal(rows.find((row) => row.id === "a").actions.archive, true);
  assert.equal(rows.find((row) => row.id === "c").actions.archive, false);
  assert.deepEqual(projectRows(null), []);
});
