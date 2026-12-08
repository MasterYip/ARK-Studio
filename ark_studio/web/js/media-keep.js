// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The node details panel is rebuilt whenever newer data for the open node
// arrives (live sync, cache revalidation, an edit elsewhere).  A rebuilt
// <video> starts over: a playing video stops, one that was still loading
// begins again.  The players of the old panel are kept instead and moved
// into the new one when their address is unchanged.  The move happens in
// the same task as the rebuild, so the engine never pauses them.

const KEEP_SELECTOR = ".inspector-body-media > video, .inspector-body-media > audio, .thumb-video > video";

/** Identity of a player: element name and its src attribute as written. */
export function mediaKey(el) {
  const name = String(el?.localName || "").toLowerCase();
  const src = el?.getAttribute?.("src") || "";
  return name && src ? `${name} ${src}` : "";
}

/**
 * Players of the open panels of node `unitId` ({ key -> [elements] }, in
 * document order).  Players that showed the "can't be played" note are left
 * out so a rebuilt panel shows the note again.
 */
export function collectLiveMedia(roots, unitId) {
  const pool = new Map();
  if (unitId == null) return pool;
  for (const root of roots || []) {
    for (const el of root?.querySelectorAll?.(KEEP_SELECTOR) || []) {
      const drawer = el.closest?.(".drawer");
      if (!drawer || drawer.dataset?.unitId !== String(unitId)) continue;
      if (el.dataset?.mediaFailed) continue;
      const key = mediaKey(el);
      if (!key) continue;
      if (!pool.has(key)) pool.set(key, []);
      pool.get(key).push(el);
    }
  }
  return pool;
}

/** The kept player for a freshly built one (same name and src), or the fresh one. */
export function reuseMedia(pool, fresh) {
  const list = pool?.get(mediaKey(fresh));
  const kept = list?.shift();
  if (!kept) return fresh;
  // Attributes that come from the node's data (label) follow the new render.
  for (const name of ["title", "alt"]) {
    const value = fresh.getAttribute?.(name);
    if (value == null) kept.removeAttribute?.(name);
    else kept.setAttribute?.(name, value);
  }
  return kept;
}
