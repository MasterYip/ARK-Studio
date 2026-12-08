// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Which pushed changes are this tab's own (live-sync.js, app.js).
//
// After a write the view already shows the result, so the delta that
// announces it does not rebuild the page.  A change from somewhere else that
// lands in the same moment must not be swallowed with it: a delta counts as
// this tab's own only when every unit in it is one the tab just wrote (or a
// topic, which every delta carries for its member counts).

/** How long a written unit counts as this tab's own (ms). */
export const OWN_WRITE_MS = 5000;

/** The unit ids (numeric, as strings) a write's path and reply name. */
export function writtenUnitIds(path, data) {
  const ids = new Set();
  const add = (value) => {
    const s = value === null || value === undefined ? "" : String(value);
    if (/^\d+$/.test(s)) ids.add(s);
  };
  for (const m of String(path || "").matchAll(/\/api\/units\/(\d+)(?=[/?]|$)/g)) add(m[1]);
  add(data?.unit?.id);
  for (const unit of Array.isArray(data?.units) ? data.units : []) add(unit?.id);
  add(data?.link?.source);
  add(data?.link?.target);
  add(data?.comment?.unit_id);
  return [...ids];
}

/** Remember `ids` as written now (drops entries older than OWN_WRITE_MS). */
export function rememberWrites(own, ids, now = Date.now()) {
  for (const [id, at] of own) if (now - at > OWN_WRITE_MS) own.delete(id);
  for (const id of ids) own.set(String(id), now);
  return own;
}

/**
 * True when a delta holds nothing but this tab's recent writes.  A reset
 * delta, or one without units, never counts as own (the view must catch up).
 */
export function deltaIsOwn(delta, own, now = Date.now()) {
  if (!delta || delta.reset) return false;
  const units = Array.isArray(delta.units) ? delta.units : [];
  const deleted = Array.isArray(delta.deleted) ? delta.deleted : [];
  const fresh = (id) => {
    const at = own.get(String(id));
    return at !== undefined && now - at <= OWN_WRITE_MS;
  };
  const mine = units.filter((unit) => unit?.type !== "topic");
  if (!mine.length && !deleted.length) return false;
  return mine.every((unit) => fresh(unit.id)) && deleted.every(fresh);
}
