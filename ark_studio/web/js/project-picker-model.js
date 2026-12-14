// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Project picker model (T-0034): personal pins and hidden projects, the
// order of the cards and the grid's keyboard moves.  Dependency-free so the
// node tests load it as is.
//
// Order: pinned projects first, in the order they were pinned; then the
// rest by the person's own recent activity (my_activity from GET
// /api/projects), ties by the last time they were active there (or, for a
// project they never touched, its own update time), then by name.  Hidden
// projects leave the grid for a collapsed "Hidden (N)" section, in the same
// order.  With the "Created by me" filter on (prefs.only_mine), both the
// grid and the hidden section keep only projects the server marks
// created_by_me (the viewer's own account created them; legacy projects
// without a known creator are not the viewer's).  Archived projects (the
// server lists them with archived: true) leave both for a collapsed
// "Archived (N)" section, whatever their pin or hidden state.

export const PROJECT_PREFS_KEY = "ark.projectPicker.v1";
export const MAX_PROJECT_PREF_IDS = 200; // settings.maxProjectPrefIDs (Go)
const MAX_ID_LENGTH = 200;

function idList(value) {
  const out = [];
  const seen = new Set();
  for (const id of Array.isArray(value) ? value : []) {
    // eslint-disable-next-line no-control-regex
    if (typeof id !== "string" || !id || [...id].length > MAX_ID_LENGTH || /[\u0000-\u001f\u007f-\u009f]/.test(id)) continue;
    if (seen.has(id)) continue;
    seen.add(id);
    out.push(id);
    if (out.length >= MAX_PROJECT_PREF_IDS) break;
  }
  return out;
}

/**
 * {pinned, hidden} (+ only_mine: true when the "Created by me" filter is
 * on): deduplicated ids; an id is never both (hidden wins, like the server).
 */
export function normalizeProjectPrefs(raw) {
  const hidden = idList(raw?.hidden);
  const isHidden = new Set(hidden);
  const out = { pinned: idList(raw?.pinned).filter((id) => !isHidden.has(id)), hidden };
  if (raw?.only_mine === true) out.only_mine = true;
  return out;
}

export function prefsEmpty(prefs) {
  return !prefs?.pinned?.length && !prefs?.hidden?.length && prefs?.only_mine !== true;
}

/** Pin (to the end of the pin order) or unpin; pinning also unhides. */
export function togglePinned(prefs, id) {
  const p = normalizeProjectPrefs(prefs);
  if (p.pinned.includes(id)) return { ...p, pinned: p.pinned.filter((x) => x !== id) };
  return { ...p, pinned: [...p.pinned, id], hidden: p.hidden.filter((x) => x !== id) };
}

/** Hide or unhide; hiding also unpins. */
export function toggleHidden(prefs, id) {
  const p = normalizeProjectPrefs(prefs);
  if (p.hidden.includes(id)) return { ...p, hidden: p.hidden.filter((x) => x !== id) };
  return { ...p, pinned: p.pinned.filter((x) => x !== id), hidden: [...p.hidden, id] };
}

/** Turn the "Created by me" filter on or off (`on` forces a state). */
export function setOnlyMine(prefs, on) {
  const { only_mine: _was, ...rest } = normalizeProjectPrefs(prefs);
  return on ? { ...rest, only_mine: true } : rest;
}

function stampMs(value) {
  const ms = value ? Date.parse(value) : NaN;
  return Number.isFinite(ms) ? ms : 0;
}

/** When the person was last active in the project (else when it changed). */
export function lastActiveMs(project) {
  return stampMs(project?.my_last_active_at) || stampMs(project?.updated) || stampMs(project?.created);
}

function score(project) {
  const n = Number(project?.my_activity);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

export function compareByActivity(a, b) {
  return score(b) - score(a)
    || lastActiveMs(b) - lastActiveMs(a)
    || String(a?.name || "").localeCompare(String(b?.name || ""), undefined, { sensitivity: "base" })
    || String(a?.id || "").localeCompare(String(b?.id || ""));
}

/** True when the server lists the project as archived. */
export function isArchived(project) {
  return project?.archived === true;
}

/**
 * The open project after a reply's summary: a summary without "archived"
 * means the project is not archived (any more), so the old marks go.
 */
export function mergeProjectSummary(project, summary) {
  if (!summary) return project;
  const { archived: _a, archived_at: _at, archived_by: _by, ...rest } = project || {};
  return { ...rest, ...summary };
}

/** The list with one project's archived flag set or cleared. */
export function withArchivedFlag(projects, id, archived) {
  if (!Array.isArray(projects) || !id) return projects;
  return projects.map((p) => {
    if (p?.id !== id) return p;
    const { archived: _a, ...rest } = p;
    return archived ? { ...rest, archived: true } : rest;
  });
}

/** {shown, hidden, archived} project lists in picker order. */
export function arrangeProjects(projects, prefs) {
  const p = normalizeProjectPrefs(prefs);
  const pinAt = new Map(p.pinned.map((id, index) => [id, index]));
  const isHidden = new Set(p.hidden);
  const listed = (projects || []).filter((item) => item && item.id != null);
  // Only a list that says who created what can be filtered (older servers do not).
  const onlyMine = p.only_mine === true && listed.some((item) => "created_by_me" in item);
  const mine = onlyMine ? listed.filter((item) => item.created_by_me === true) : listed;
  const items = mine.filter((item) => !isArchived(item));
  const archived = mine.filter(isArchived).sort(compareByActivity);
  const pinned = items.filter((item) => pinAt.has(item.id)).sort((a, b) => pinAt.get(a.id) - pinAt.get(b.id));
  const rest = items.filter((item) => !pinAt.has(item.id) && !isHidden.has(item.id)).sort(compareByActivity);
  const hidden = items.filter((item) => isHidden.has(item.id)).sort(compareByActivity);
  return { shown: [...pinned, ...rest], hidden, archived };
}

// Go-only members of GET /api/projects (server project_people.go & project_reviews.go).
const PEOPLE_KEYS = [
  "creator", "created_by_me", "last_actor",
  "review_new", "review_total",
  "session_waiting", "session_error", "session_unread",
];
// last_actor names the change behind "updated" when its time is at most this
// much before it, or LAST_ACTOR_LAG_MS after it (same tolerance as the server).
const LAST_ACTOR_LEAD_MS = 60_000;
const LAST_ACTOR_LAG_MS = 5_000;

const sameUser = (a, b) => Boolean(a) && Boolean(b) && String(a).toLowerCase() === String(b).toLowerCase();

/**
 * Who a card names: {creator, updater}, each null or {user, name, me,
 * agent}.  `me` is the viewer's username; agent is the agent's label
 * ("MasterYip/视频字体") when an agent made the change.  A last_actor that
 * does not match the project's "updated" (an older list merged with a newer
 * one) is left out.
 */
export function cardPeople(project, me = "") {
  const c = project?.creator;
  const creator = c && c.user ? { user: c.user, name: c.name || c.user, me: project.created_by_me === true || sameUser(c.user, me), agent: null } : null;
  const a = project?.last_actor;
  let updater = null;
  if (a && (a.user || a.agent)) {
    const at = stampMs(a.at), updated = stampMs(project.updated);
    if (at && updated && at >= updated - LAST_ACTOR_LEAD_MS && at <= updated + LAST_ACTOR_LAG_MS) {
      updater = { user: a.user || "", name: a.name || a.user || "", me: !a.agent && sameUser(a.user, me), agent: a.agent || null };
    }
  }
  return { creator, updater };
}

/**
 * The card's two people strings.  `t` is i18n's t, `when` formats a time
 * (dom.js relativeTime); `name(user, fallback)` is the display name.
 * creator: "MasterYip 创建" / "Created by MasterYip" or ""; time: the
 * footer, "ChenZiyan 更新于 4分钟前" / "Updated 4 min ago by ChenZiyan",
 * else the footer the picker showed before.
 */
export function cardPeopleText(project, { t, when, me = "", name = (user, fallback) => fallback || user } = {}) {
  const { creator, updater } = cardPeople(project, me);
  const who = (p) => p.agent || name(p.user, p.name);
  const creatorText = !creator ? ""
    : creator.me ? t("project.picker.created_by_me") : t("project.picker.created_by", { name: who(creator) });
  let time = "";
  if (updater) {
    time = updater.me ? t("project.picker.updated_by_me", { time: when(project.updated) })
      : t("project.picker.updated_by", { name: who(updater), time: when(project.updated) });
  } else if (project?.my_last_active_at) {
    time = t("project.picker.active", { time: when(project.my_last_active_at) });
  } else {
    const changed = project?.updated || project?.created;
    time = changed ? t("project.picker.updated", { time: when(changed) }) : "";
  }
  return { creator: creatorText, time, people: { creator, updater } };
}

/**
 * Bootstrap replies list the projects without the per-person activity; keep
 * what the last GET /api/projects said for the ids both lists know.
 */
export function withKnownActivity(next, previous) {
  if (!Array.isArray(next)) return next;
  // Bootstrap lists also lack creator / last_actor and the review badges (GET /api/projects only).
  const known = new Map((previous || []).filter((p) => p && "my_activity" in p).map((p) => [p.id, p]));
  return next.map((p) => {
    const old = p && !("my_activity" in p) ? known.get(p.id) : null;
    if (!old) return p;
    const out = { ...p, my_activity: old.my_activity, my_last_active_at: old.my_last_active_at };
    for (const key of PEOPLE_KEYS) if (!(key in p) && key in old) out[key] = old[key];
    return out;
  });
}

/**
 * A project list shown from memory is refreshed in the background.  The
 * cards already on screen keep their places (new projects go last, removed
 * ones drop out), so a click aimed at a card never lands on another project.
 * Returns null when nothing visible changed.
 */
export function refreshedProjectRows(shown, fresh) {
  const key = (items) => JSON.stringify((items || []).map((p) => [p.id, p.name, p.description, p.path, p.demo,
    p.my_last_active_at || null, p.updated || null, p.creator || null, p.last_actor || null, p.created_by_me === true,
    p.review_new ?? null, p.review_total ?? null,
    p.session_waiting ?? null, p.session_error ?? null, p.session_unread ?? null,
    isArchived(p)]));
  const place = new Map((shown || []).map((p, index) => [p.id, index]));
  const ordered = [...(fresh || [])].map((p, index) => ({ p, index }))
    .sort((a, b) => (place.get(a.p.id) ?? Infinity) - (place.get(b.p.id) ?? Infinity) || a.index - b.index)
    .map((item) => item.p);
  return key(ordered) === key(shown) ? null : ordered;
}

/** Number of grid columns from the cards' top offsets (cards of one row share it). */
export function columnsFromTops(tops) {
  if (!tops?.length) return 1;
  let n = 0;
  while (n < tops.length && Math.abs(tops[n] - tops[0]) < 2) n += 1;
  return Math.max(1, n);
}

/**
 * The card a key moves to in a grid of `count` cards and `columns` columns
 * (row-major), or -1 when the key is not a grid move.  No wrapping; Down
 * into a shorter last row lands on its last card.
 */
export function gridMove(index, key, count, columns) {
  if (count <= 0 || index < 0) return -1;
  const cols = Math.max(1, Math.floor(columns) || 1);
  const last = count - 1;
  switch (key) {
    case "ArrowRight": return Math.min(index + 1, last);
    case "ArrowLeft": return Math.max(index - 1, 0);
    case "ArrowDown": {
      if (index + cols <= last) return index + cols;
      return Math.floor(index / cols) < Math.floor(last / cols) ? last : index;
    }
    case "ArrowUp": return index - cols >= 0 ? index - cols : index;
    case "Home": return 0;
    case "End": return last;
    default: return -1;
  }
}

/**
 * Pins and hidden projects, saved with the account when there is a savable
 * profile (PATCH /api/me prefs.projects, `save(value)` resolves to the
 * stored value) and always cached in `storage` (the fallback without one).
 * Updates apply at once; a failed save rolls back and calls onError.
 */
export function createProjectPrefsStore({ storage = null, save = null, onError = null } = {}) {
  let prefs = normalizeProjectPrefs(null);
  let persist = false;
  let seq = 0;
  const listeners = new Set();
  const readLocal = () => {
    try { return JSON.parse(storage?.getItem(PROJECT_PREFS_KEY) || "null"); } catch { return null; }
  };
  const writeLocal = (value) => {
    try { storage?.setItem(PROJECT_PREFS_KEY, JSON.stringify(value)); } catch { /* storage disabled */ }
  };
  const set = (value) => {
    prefs = normalizeProjectPrefs(value);
    writeLocal(prefs);
    for (const fn of listeners) fn(prefs);
  };
  return {
    init(profile) {
      persist = Boolean(save && profile && !profile.permissions?.read_only);
      const fromAccount = persist && profile.prefs?.projects;
      prefs = normalizeProjectPrefs(fromAccount || readLocal());
      if (fromAccount) writeLocal(prefs);
    },
    get: () => prefs,
    persisted: () => persist,
    subscribe(fn) { listeners.add(fn); return () => listeners.delete(fn); },
    async update(change) {
      const previous = prefs;
      set(typeof change === "function" ? change(prefs) : change);
      if (!persist) return true;
      const mine = ++seq;
      try {
        const stored = await save(prefsEmpty(prefs) ? null : prefs);
        if (mine === seq) set(stored || {});
        return true;
      } catch (err) {
        if (mine === seq) set(previous);
        onError?.(err);
        return false;
      }
    },
  };
}

// ------------------------------------------------------- review badges
// GET /api/projects review_new / review_total (server project_reviews.go):
// Needs you cards with something the person has not seen, and all cards.

/** {fresh, total, sessionWaiting, sessionError, sessionUnread} of one listed project. */
export function reviewBadge(project = {}) {
  const fresh = Math.max(0, Math.floor(Number(project?.review_new) || 0));
  const total = Math.max(fresh, Math.floor(Number(project?.review_total) || 0));
  const sessionWaiting = Math.max(0, Math.floor(Number(project?.session_waiting) || 0));
  const sessionError = Math.max(0, Math.floor(Number(project?.session_error) || 0));
  const sessionUnread = Math.max(sessionWaiting + sessionError, Math.floor(Number(project?.session_unread) || 0));
  return { fresh, total, sessionWaiting, sessionError, sessionUnread };
}

/** New review cards in every active, visible, non-demo listed project except `currentId`. */
export function otherProjectsNew(projects = [], currentId = "", prefs = null) {
  const list = prefs
    ? arrangeProjects(projects, prefs).shown
    : (Array.isArray(projects) ? projects : []).filter((p) => p && !isArchived(p));
  return list
    .filter((p) => p && p.id !== currentId && !isArchived(p) && p.demo !== true && p.id !== "ark-demo")
    .reduce((sum, p) => sum + reviewBadge(p).fresh, 0);
}

/** The list with one project's badge replaced (after POST /api/needs/seen). */
export function withReviewBadge(projects = [], id = "", counts = {}) {
  const { review_new: fresh, review_total: total } = counts || {};
  if (!Array.isArray(projects) || !id || !Number.isFinite(Number(fresh))) return projects;
  return projects.map((p) => {
    if (p?.id !== id) return p;
    const next = { ...p, review_new: Number(fresh), review_total: Number(total) || 0 };
    for (const key of ["session_waiting", "session_error", "session_unread"]) {
      if (counts && key in counts && Number.isFinite(Number(counts[key]))) {
        next[key] = Math.max(0, Math.floor(Number(counts[key])));
      }
    }
    return next;
  });
}

/**
 * Applies live session-notice counts ({waiting, errors, done}) for one project
 * by shifting review_new / review_total by the delta from the project's previous
 * session_unread, preserving non-session Needs-you review counts.
 */
export function withSessionUnread(projects = [], id = "", counts = {}) {
  if (!Array.isArray(projects) || !id) return projects;
  const waiting = Math.max(0, Math.floor(Number(counts?.waiting) || 0));
  const errors = Math.max(0, Math.floor(Number(counts?.errors) || 0));
  const done = Math.max(0, Math.floor(Number(counts?.done) || 0));
  const nextUnread = waiting + errors + done;
  let changed = false;
  const next = projects.map((p) => {
    if (p?.id !== id) return p;
    const prevWaiting = Math.max(0, Math.floor(Number(p.session_waiting) || 0));
    const prevError = Math.max(0, Math.floor(Number(p.session_error) || 0));
    const prevUnread = Math.max(0, Math.floor(Number(p.session_unread) || 0));
    if (prevWaiting === waiting && prevError === errors && prevUnread === nextUnread) return p;
    changed = true;
    const delta = nextUnread - prevUnread;
    const nextFresh = Math.max(0, Math.floor(Number(p.review_new) || 0) + delta);
    const nextTotal = Math.max(nextFresh, Math.floor(Number(p.review_total) || 0) + delta);
    return {
      ...p,
      review_new: nextFresh,
      review_total: nextTotal,
      session_waiting: waiting,
      session_error: errors,
      session_unread: nextUnread,
    };
  });
  return changed ? next : projects;
}
