// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import { formatBytes, projectRows, projectStatus, memberCount } from "../../ark_studio/web/js/projects-list-model.js";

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

test("storage sizes and byte formatting", () => {
  assert.equal(formatBytes(0), "0 B");
  assert.equal(formatBytes(512), "512 B");
  assert.equal(formatBytes(1024), "1 KB");
  assert.equal(formatBytes(1536), "1.5 KB");
  assert.equal(formatBytes(14.3 * 1024 * 1024), "14.3 MB");
  assert.equal(formatBytes(null), "—");
  const rows = projectRows([
    { id: "s1", name: "Sized", permission: "admin", db_bytes: 2048, attachments_bytes: 4096, size_bytes: 6144 },
    { id: "s2", name: "NoSize", permission: "read" },
  ]);
  const s1 = rows.find((r) => r.id === "s1");
  const s2 = rows.find((r) => r.id === "s2");
  assert.equal(s1.dbBytes, 2048);
  assert.equal(s1.attachmentsBytes, 4096);
  assert.equal(s1.sizeBytes, 6144);
  assert.equal(s2.sizeBytes, null);
});
