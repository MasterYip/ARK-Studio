// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { createVisibleUnitHydrator } from "../../ark_studio/web/js/feed/feed-hydrator.js";

test("createVisibleUnitHydrator deduplicates, respects maxItems/concurrency, and skips cached items", async () => {
  const fetched = [];
  let active = 0;
  let maxActive = 0;
  const cached = new Set(["p1\nT-2"]);

  const hydrate = createVisibleUnitHydrator({
    maxItems: 4,
    concurrency: 2,
    keyOf: (it) => `${it.projectId}\n${it.unitUid}`,
    isCached: (k) => cached.has(k),
    isAlive: () => true,
    fetchOne: async (it) => {
      active += 1;
      maxActive = Math.max(maxActive, active);
      await new Promise((r) => setTimeout(r, 15));
      fetched.push(`${it.projectId}:${it.unitUid}`);
      cached.add(`${it.projectId}\n${it.unitUid}`);
      active -= 1;
    },
  });

  const items = [
    { projectId: "p1", unitUid: "T-1" },
    { projectId: "p1", unitUid: "T-2" }, // already cached
    { projectId: "p1", unitUid: "T-1" }, // duplicate
    { projectId: "p1", unitUid: "T-3" },
    { projectId: "p1", unitUid: "" },    // missing uid
    { projectId: "p1", unitUid: "T-4" }, // beyond maxItems (4 items with uid: T-1, T-2, T-1, T-3)
  ];

  // Calling twice concurrently must not double-fetch in-flight items.
  hydrate(items);
  hydrate(items);

  await new Promise((r) => setTimeout(r, 120));
  assert.deepEqual(fetched, ["p1:T-1", "p1:T-3"]);
  assert.ok(maxActive <= 2, `expected concurrency <= 2, got ${maxActive}`);
});

test("createVisibleUnitHydrator stops cleanly when disconnected and tolerates errors", async () => {
  let alive = true;
  const calls = [];
  const hydrate = createVisibleUnitHydrator({
    maxItems: 6,
    concurrency: 1,
    fetchOne: async (it) => {
      calls.push(it.unitUid);
      if (it.unitUid === "T-1") throw new Error("network");
      alive = false;
    },
    isAlive: () => alive,
  });

  hydrate([
    { projectId: "p1", unitUid: "T-1" },
    { projectId: "p1", unitUid: "T-2" },
    { projectId: "p1", unitUid: "T-3" },
  ]);

  await new Promise((r) => setTimeout(r, 40));
  assert.deepEqual(calls, ["T-1", "T-2"]);
});
