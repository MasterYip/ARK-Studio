// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Notices of what the person's own Assistant accepted or decided for them
// (T-0717; `by_assistant` items of GET /api/needs/replies,
// store/owner_notices.go).  One marked read stays in the list, without its
// dot, until the person goes to another page, changes project or reloads.
const kept = new Map(); // project key -> Set of notice keys read on this page
const pageOf = (hash) => String(hash || "").split("?")[0];
let page = pageOf(globalThis.location?.hash);

globalThis.addEventListener?.("hashchange", () => {
  if (pageOf(location.hash) === page) return; // only its parameters (an opened node)
  page = pageOf(location.hash);
  kept.clear();
});
globalThis.addEventListener?.("ark:project-switched", () => kept.clear());

/** Remembers that these notices were read here (`read` false: unread again). */
export function noteNoticesRead(project, replies = [], keys = [], read = true) {
  const set = kept.get(project) || new Set();
  for (const r of replies || []) {
    if (!r?.by_assistant || !keys.includes(r.key)) continue;
    if (read) set.add(r.key); else set.delete(r.key);
  }
  kept.set(project, set);
}

/** The replies with those read on this page marked `kept`, so lists still show them. */
export function withKeptNotices(project, replies = []) {
  const set = kept.get(project);
  return set?.size ? replies.map((r) => (r && !r.new && set.has(r.key) ? { ...r, kept: true } : r)) : replies;
}
