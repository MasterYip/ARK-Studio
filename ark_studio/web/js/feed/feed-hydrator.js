// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Bounded, deduplicated background unit hydrator for Reading / Waterfall / Hot cards.
// Ensures Star/Bookmark, Comment, and Attachment counts reflect authoritative full-unit
// state without blocking initial render or storming the server.

export function createVisibleUnitHydrator({
  maxItems = 24,
  concurrency = 4,
  keyOf = (item) => `${item?.projectId || ""}\n${item?.unitUid || ""}`,
  isCached = () => false,
  isAlive = () => true,
  fetchOne,
} = {}) {
  const inFlight = new Set();

  return function hydrate(items) {
    if (!Array.isArray(items) || !items.length || typeof fetchOne !== "function") return;
    const queue = [];
    let inspected = 0;
    for (const item of items) {
      if (!item?.unitUid) continue;
      if (inspected >= maxItems) break;
      inspected += 1;
      const key = keyOf(item);
      if (!key || inFlight.has(key) || isCached(key, item)) continue;
      inFlight.add(key);
      queue.push({ item, key });
    }
    if (!queue.length) return;

    let cursor = 0;
    const workerCount = Math.min(concurrency, queue.length);
    const runWorker = async () => {
      while (cursor < queue.length) {
        const entry = queue[cursor];
        cursor += 1;
        if (!entry) continue;
        if (!isAlive() || isCached(entry.key, entry.item)) {
          inFlight.delete(entry.key);
          continue;
        }
        try {
          await fetchOne(entry.item);
        } catch {
          // Non-fatal: card keeps its initial summary counts and retries on direct click.
        } finally {
          inFlight.delete(entry.key);
        }
      }
    };
    for (let i = 0; i < workerCount; i += 1) void runWorker();
  };
}
