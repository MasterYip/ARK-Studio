// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The project's activity data (GET /api/graph/activity?days=N&ignore_tags=...)
// shared by the graph's activity mode (graph-activity.js, project and topic
// graphs) and the filter rail's Time > Activity mode (graph-filter.js through
// graph-activity-model.js currentActivity).  One reply per project, window and
// tag-filter mode, reused for a minute; a newer reply that differs announces
// itself with the window event "ark:activity-data" so filters can re-apply.
import { api } from "./api.js";
import { S } from "./state.js";
import { currentUsername } from "./users.js";
import { activityIgnoreTagsParam, loadActivitySettings, setActivitySource } from "./graph-activity-model.js";

const MAX_AGE_MS = 60000;
const cache = new Map(); // "<project>|<days>|<ignoreTags>" -> {at, data, text, pending}

const defaultIgnoreTags = () => activityIgnoreTagsParam(activitySettings());
const keyOf = (days, ignoreTags = defaultIgnoreTags()) => `${S.project?.id ?? S.project?.slug ?? ""}|${days}|${ignoreTags}`;

/** The person's activity settings (per user in this browser). */
export function activitySettings() {
  return loadActivitySettings(globalThis.localStorage, currentUsername());
}

/** The last reply for `days` (and current tag-filter mode) in the current project, or null. */
export function cachedActivity(days, ignoreTags = defaultIgnoreTags()) {
  return cache.get(keyOf(days, ignoreTags))?.data || null;
}

/**
 * The reply for `days`: the cached one while it is younger than a minute,
 * unless `fresh` (the graph saw its nodes change).
 */
export function loadActivityData(days, { fresh = false, ignoreTags = defaultIgnoreTags() } = {}) {
  const key = keyOf(days, ignoreTags);
  const entry = cache.get(key);
  if (entry?.pending) return entry.pending;
  if (entry?.data && !fresh && Date.now() - entry.at < MAX_AGE_MS) return Promise.resolve(entry.data);
  const pending = api.graphActivity(days, { ignore_tags: ignoreTags }).then((reply) => {
    const data = reply && typeof reply === "object" ? reply : null;
    const text = JSON.stringify([Boolean(data?.filtered), data?.last || {}, data?.count || {}]);
    const changed = text !== entry?.text;
    cache.set(key, { at: Date.now(), data, text });
    if (changed) {
      try { globalThis.dispatchEvent?.(new CustomEvent("ark:activity-data", { detail: { days, ignoreTags } })); } catch { /* non-browser */ }
    }
    return data;
  }, (err) => {
    cache.set(key, { at: entry?.at || 0, data: entry?.data || null, text: entry?.text });
    throw err;
  });
  cache.set(key, { ...(entry || {}), pending });
  return pending;
}

setActivitySource(() => {
  const settings = activitySettings();
  return { settings, data: cachedActivity(settings.days, activityIgnoreTagsParam(settings)) };
});
