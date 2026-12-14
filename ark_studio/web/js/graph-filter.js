// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { assigneeMatches } from "./filter-store.js";
import { activityFilterValue, activityScores, currentActivity } from "./graph-activity-model.js";

const asciiFold = (text) => String(text || "").replace(/[A-Z]/g, (c) => c.toLowerCase());
const CJK_RE = /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af]/;
const CJK_TO_ASCII_RE = /([\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af])([a-z0-9])/g;
const ASCII_TO_CJK_RE = /([a-z0-9])([\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af])/g;
const values = (value) => Array.isArray(value) ? value : String(value || "").split(",").filter(Boolean);
const enabled = (value) => [true, 1, "1", "true", "yes"].includes(value);
const compare = (a, b) => a === b ? 0 : a == null ? -1 : b == null ? 1 : a < b ? -1 : 1;

function likePattern(query) {
  return new RegExp([...asciiFold(query)].map((c) => c === "%" ? "[\\s\\S]*"
    : c === "_" ? "[\\s\\S]" : c.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(""), "u");
}

function tokenizeGraphQuery(raw) {
  const folded = asciiFold(String(raw || "")
    .replace(/[！-～]/g, (ch) => String.fromCharCode(ch.charCodeAt(0) - 0xFEE0))
    .replace(/　/g, " "))
    .trim();
  if (!folded) return [];
  if (folded.includes("%")) return [folded];
  const separated = folded
    .replace(CJK_TO_ASCII_RE, "$1 $2")
    .replace(ASCII_TO_CJK_RE, "$1 $2")
    .replace(/[^\p{L}\p{N}_.:-]+/gu, " ")
    .replace(/[-_:.]{2,}/g, " ")
    .replace(/(^|[^a-z0-9])[-_:.]+/g, "$1 ")
    .replace(/[-_:.]+($|[^a-z0-9])/g, " $1")
    .trim();
  if (!separated) return [folded];
  return [...new Set(separated.split(/\s+/).filter(Boolean))];
}

function cleanFallbackPattern(tok) {
  if (!tok) return null;
  if (CJK_RE.test(tok)) return tok.length >= 2 ? likePattern(tok) : null;
  if (tok.length < 2) return null;
  if (tok.length <= 3 && /^[a-z0-9]+$/.test(tok)) {
    return new RegExp(`(?:^|[^a-z0-9])${tok.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?:$|[^a-z0-9])`, "u");
  }
  return likePattern(tok);
}

const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/;

/**
 * A time value in epoch ms (NaN if absent or unreadable).  A date-only value
 * is a calendar day in the viewer's timezone: its first ms, or its last with
 * `endOfDay`.  Timestamps keep their own offset.
 */
export function timeMs(value, endOfDay = false) {
  const text = String(value ?? "").trim();
  if (!text) return NaN;
  if (DATE_ONLY.test(text)) {
    const [year, month, day] = text.split("-").map(Number);
    return endOfDay ? new Date(year, month - 1, day, 23, 59, 59, 999).getTime()
      : new Date(year, month - 1, day).getTime();
  }
  return Date.parse(text);
}

/**
 * Where a node sits on the time axis: its planned dates (start_at / end_at)
 * when it has either.  With `activity` (topic pages) a node without planned
 * dates counts from created_at to updated_at instead.  `start` / `end` are
 * ms (NaN when missing); `startAt` / `endAt` the values they came from.
 */
export function nodeTimeSpan(node, { activity = false } = {}) {
  const planned = { startAt: node?.start_at || null, endAt: node?.end_at || null, source: "planned" };
  const span = planned.startAt || planned.endAt || !activity ? planned
    : { startAt: node?.created_at || null, endAt: node?.updated_at || node?.created_at || null, source: "activity" };
  const start = timeMs(span.startAt), end = timeMs(span.endAt, true);
  if (!Number.isFinite(start) && !Number.isFinite(end)) return { start, end, startAt: null, endAt: null, source: null };
  return { ...span, start, end };
}

/** A Min. links value: a whole number >= 0 (0 = no filter). */
export function minLinksOf(value) {
  const n = Math.floor(Number(value));
  return Number.isFinite(n) && n > 0 ? Math.min(n, 1_000_000) : 0;
}

/** Map node id -> number of edges touching it (in + out; a self-link once). */
export function linkCounts(edges = []) {
  const out = new Map();
  for (const edge of edges || []) {
    out.set(edge.source, (out.get(edge.source) || 0) + 1);
    if (edge.target !== edge.source) out.set(edge.target, (out.get(edge.target) || 0) + 1);
  }
  return out;
}

export class GraphFilterIndex {
  /** `activityTime`: undated nodes count by created/updated time (see nodeTimeSpan). */
  constructor(snapshot, { activityTime = false } = {}) {
    this.activityTime = Boolean(activityTime);
    this.edges = snapshot.edges || [];
    this.rows = (snapshot.nodes || []).map((node) => ({
      node, tags: new Set(node.tags || []),
      namespaces: new Set((node.tags || []).map((tag) => tag.includes(":") ? tag.split(":", 1)[0] : "tag")),
      search: [node.title, node.uid, node.search_body ?? node.body ?? node.excerpt, (node.tags || []).join(" ")].map(asciiFold),
    }));
    this.byId = new Map(this.rows.map((row) => [row.node.id, row]));
    this.neighbors = new Map();
    // Links per node: every edge of the snapshot that touches it, incoming
    // and outgoing, whatever the current filters show (a self-link counts once).
    this.degree = linkCounts(this.edges);
    for (const edge of this.edges) {
      for (const [a, b] of [[edge.source, edge.target], [edge.target, edge.source]]) {
        if (!this.neighbors.has(a)) this.neighbors.set(a, new Set());
        this.neighbors.get(a).add(b);
      }
    }
    this.orders = new Map();
    // A lite snapshot (GET /api/graph/snapshot?bodies=0) has no search_body;
    // text queries need attachBodies() first (GET /api/graph/bodies).
    this.hasBodies = snapshot.bodies !== false;
  }

  /**
   * A unit saved in this tab: update its row (fields the snapshot node
   * already has) so the next filter pass sees it.  Returns false if absent.
   */
  updateNode(unit) {
    const row = unit ? this.byId.get(unit.id) : null;
    if (!row) return false;
    for (const key of Object.keys(unit)) if (key in row.node) row.node[key] = unit[key];
    row.tags = new Set(row.node.tags || []);
    row.namespaces = new Set((row.node.tags || []).map((tag) => tag.includes(":") ? tag.split(":", 1)[0] : "tag"));
    row.search[0] = asciiFold(row.node.title);
    if (typeof unit.body === "string" && row.search[2] != null) row.search[2] = asciiFold(unit.body);
    row.search[3] = asciiFold((row.node.tags || []).join(" "));
    this.orders.clear();
    this._activityGen = (this._activityGen || 0) + 1;
    return true;
  }

  /**
   * Activity score (0..1) of every node of the index, from the current
   * activity data and settings (graph-activity-model.js).  Kept while the
   * data, the settings and the minute stay the same, so the facet passes
   * of one filter change share it.
   */
  activityScores(now = Date.now()) {
    const { data, settings } = currentActivity();
    const key = `${JSON.stringify(settings)}|${Math.floor(now / 60000)}|${this.rows.length}`;
    const memo = this._activityMemo;
    if (memo && memo.data === data && memo.key === key && memo.gen === this._activityGen) return memo.scores;
    const scores = activityScores(this.rows.map((row) => row.node), data, settings, now);
    this._activityMemo = { data, key, gen: this._activityGen, scores };
    return scores;
  }

  /** Links of a node (in + out) in the whole snapshot. */
  degreeOf(id) {
    return this.degree.get(id) || 0;
  }

  /** Largest link count among the nodes (of `types`, if given): the Min. links slider's end. */
  maxDegree(types = null) {
    const wanted = types?.length ? new Set(types) : null;
    let max = 0;
    for (const { node } of this.rows) {
      if (wanted && !wanted.has(node.type)) continue;
      max = Math.max(max, this.degreeOf(node.id));
    }
    return max;
  }

  /**
   * Filter-rail counts in the shape of GET /api/units?facets=1: each group
   * ignores its own filter.  Used where the server cannot apply the query
   * (topic pages, and Min. links, which only the browser knows).
   * `linkTypes`: the types whose link counts set `links_max`.
   */
  facets(query = {}, me = "", { linkTypes = null } = {}) {
    const candidates = (...keys) => this.filter({ ...query, context: 0, reveal: undefined,
      ...Object.fromEntries(keys.map((key) => [key, undefined])) }, me, { all: true }).nodes;
    const counts = (nodes, field) => {
      const out = Object.create(null);
      for (const node of nodes) if (node[field]) out[node[field]] = (out[node[field]] || 0) + 1;
      return { ...out };
    };
    const tags = new Map(), namespaces = Object.create(null), unset = Object.create(null);
    const tagged = candidates("tags", "tags_unset");
    for (const node of tagged) for (const tag of node.tags || []) {
      if (/^(type|status|importance):/.test(tag)) continue;
      tags.set(tag, (tags.get(tag) || 0) + 1);
    }
    for (const [tag, count] of tags) {
      const at = tag.indexOf(":");
      const namespace = at < 0 ? "tag" : tag.slice(0, at), value = at < 0 ? tag : tag.slice(at + 1);
      (namespaces[namespace] ||= []).push({ tag, namespace, value, count });
    }
    for (const [ns, list] of Object.entries(namespaces)) {
      list.sort((a, b) => b.count - a.count || a.value.localeCompare(b.value));
      unset[ns] = tagged.filter((node) => !(node.tags || []).some((tag) => ns === "tag" ? !tag.includes(":") : tag.startsWith(ns + ":"))).length;
    }
    const assigned = candidates("assignee", "assignees");
    const time = this.timeExtent();
    return { types: counts(candidates("types", "types_none", "origins"), "type"),
      statuses: counts(candidates("statuses"), "status"), importance: counts(candidates("importance"), "importance"),
      namespaces: { ...namespaces }, unset: { ...unset }, assignees: counts(assigned, "assignee_effective"),
      unassigned: assigned.filter((node) => !node.assignee_effective && !node.assignee).length,
      links_max: this.maxDegree(linkTypes),
      time };
  }

  /**
   * Earliest and latest time over every node of the index (whatever the
   * filters show), compared as ms: {min, max} keep the original values so
   * a date-only max still means the end of that day.  `undated`: nodes with
   * no time at all.
   */
  timeExtent() {
    let min = null, max = null, minMs = Infinity, maxMs = -Infinity, undated = 0;
    for (const { node } of this.rows) {
      const span = nodeTimeSpan(node, { activity: this.activityTime });
      if (!span.source) { undated++; continue; }
      for (const value of [span.startAt, span.endAt]) {
        const first = timeMs(value), last = timeMs(value, true);
        if (Number.isFinite(first) && first < minMs) { minMs = first; min = value; }
        if (Number.isFinite(last) && last > maxMs) { maxMs = last; max = value; }
      }
    }
    return { min, max, undated };
  }

  /** Add full bodies for text search ({bodies: [[id, body], ...]}). */
  attachBodies(data) {
    for (const [id, body] of data?.bodies || []) {
      const row = this.byId.get(id);
      if (row) row.search[2] = asciiFold(body);
    }
    this.hasBodies = true;
  }

  ordered(sort = "updated") {
    if (this.orders.has(sort)) return this.orders.get(sort);
    const priority = (n) => ({ p0: 0, p1: 1, p2: 2 }[n.importance] ?? 3);
    const order = (a, b) => {
      if (sort === "title") return compare(asciiFold(a.title), asciiFold(b.title));
      if (sort === "type") return compare(a.type, b.type) || compare(asciiFold(a.title), asciiFold(b.title));
      if (sort === "start" || sort === "end") {
        const field = sort === "start" ? "start_at" : "end_at";
        const other = sort === "start" ? "end_at" : "start_at";
        return compare(a[field] == null, b[field] == null) || compare(a[field], b[field]) || compare(a[other], b[other]);
      }
      if (sort === "importance") return compare(priority(a), priority(b)) || compare(b.updated_at, a.updated_at);
      const field = sort === "created" ? "created_at" : "updated_at";
      return compare(b[field], a[field]) || compare(b.id, a.id);
    };
    const rows = [...this.rows].sort((a, b) => order(a.node, b.node) || compare(a.node.id, b.node.id));
    this.orders.set(sort, rows);
    return rows;
  }

  filter(query = {}, me = "", { all = false } = {}) {
    const types = new Set(values(query.types)), origins = new Set(values(query.origins));
    const statuses = new Set(values(query.statuses)), importance = new Set(values(query.importance));
    const groups = new Map();
    for (const tag of values(query.tags)) {
      const ns = tag.includes(":") ? tag.split(":", 1)[0] : "tag";
      if (!groups.has(ns)) groups.set(ns, new Set());
      groups.get(ns).add(tag);
    }
    const unset = new Set(values(query.tags_unset));
    const namespaces = [...new Set([...groups.keys(), ...unset])];
    const qTrim = query.q?.trim() || "";
    const qTokens = qTrim ? tokenizeGraphQuery(qTrim) : [];
    const pattern = qTrim && qTokens.length <= 1 ? likePattern(qTrim) : null;
    const tokenPatterns = qTokens.length > 1 ? qTokens.map(likePattern) : null;
    const fallbackPatterns = qTokens.length > 1 ? qTokens.map(cleanFallbackPattern).filter(Boolean) : null;
    const from = query.from, to = query.to, today = new Date().toISOString().slice(0, 10);
    // Bounds and node times compare as ms, so date-only values and timestamps mix.
    const fromMs = from ? timeMs(from) : -Infinity, toMs = to ? timeMs(to, true) : Infinity;
    const inRange = (ms) => Number.isFinite(ms) && ms >= fromMs && ms <= toMs;
    const activity = this.activityTime;
    const assignees = values(query.assignee || query.assignees);
    const minLinks = minLinksOf(query.min_links ?? query.minLinks);
    // Time > Activity (browser only, like Min. links): score >= threshold.
    const activityMin = activityFilterValue(query.activity_min);
    const scores = activityMin ? this.activityScores() : null;
    const matchesBase = ({ node: n, tags, namespaces: ownNamespaces }) => {
      if (enabled(query.types_none)) return false;
      if ((types.size || origins.size) && !types.has(n.type) && !origins.has(n.origin)) return false;
      if (statuses.size && !statuses.has(n.status)) return false;
      if (importance.size && !importance.has(n.importance)) return false;
      if (enabled(query.roots) && n.parents?.length) return false;
      if (!assigneeMatches(n, assignees, me)) return false;
      if (from || to) {
        const span = nodeTimeSpan(n, { activity });
        if (!inRange(span.start) && !inRange(span.end)) return false;
      }
      if (enabled(query.has_dates) && !n.start_at && !n.end_at) return false;
      if (query.created_since && n.created_at < query.created_since) return false;
      if (query.updated_since && n.updated_at < query.updated_since) return false;
      if (minLinks && this.degreeOf(n.id) < minLinks) return false;
      if (scores && (scores.get(n.id) ?? 0) < activityMin - 1e-9) return false;
      if (enabled(query.overdue) && !(n.end_at && n.end_at < today && !["done", "abandoned", "archived"].includes(n.status))) return false;
      for (const ns of namespaces) {
        const wanted = groups.get(ns);
        if (!(wanted && [...wanted].some((tag) => tags.has(tag))) && !(unset.has(ns) && !ownNamespaces.has(ns))) return false;
      }
      return true;
    };
    const orderedRows = this.ordered(query.sort);
    const baseRows = orderedRows.filter(matchesBase);
    let matched = baseRows;
    if (pattern) {
      matched = baseRows.filter(({ search }) => search.some((text) => pattern.test(text)));
    } else if (tokenPatterns) {
      matched = baseRows.filter(({ search }) => tokenPatterns.every((re) => search.some((text) => re.test(text))));
      if (!matched.length && fallbackPatterns?.length) {
        matched = baseRows.filter(({ search }) => fallbackPatterns.some((re) => search.some((text) => re.test(text))));
      }
    }
    const rawLimit = Number(query.limit);
    const hasExplicitLimit = !all && Number.isFinite(rawLimit) && rawLimit > 0;
    const limit = hasExplicitLimit ? Math.max(1, Math.floor(rawLimit)) : matched.length;
    let pool = matched;
    if (hasExplicitLimit && matched.length > limit && query.sort && query.sort !== "updated" && query.sort !== "created") {
      pool = [...matched].sort((a, b) => compare(b.node.updated_at, a.node.updated_at) || compare(b.node.id, a.node.id));
    }
    const selected = pool.slice(0, limit).map((row) => row.node);
    const ids = new Set(selected.map((n) => n.id));
    const extra = new Set();
    if (enabled(query.context)) {
      // Only neighbors of direct matches, never neighbors of newly added context.
      for (const id of ids) for (const other of this.neighbors.get(id) || []) {
        if (!ids.has(other) && this.byId.has(other)) extra.add(other);
      }
    }
    const context = [...extra].sort((a, b) => a - b).slice(0, 120);
    for (const id of context) ids.add(id);
    // `reveal` (uids or ids, "Locate in research map"): shown even when the
    // filters or the node limit leave them out, marked with why.
    const revealed = [];
    const wanted = new Set(values(query.reveal).map(String));
    if (wanted.size) {
      const matchedIds = new Set(matched.map((row) => row.node.id));
      for (const row of this.rows) {
        const n = row.node;
        if (ids.has(n.id) || !(wanted.has(String(n.uid)) || wanted.has(String(n.id)))) continue;
        ids.add(n.id);
        revealed.push({ node: n, reason: matchedIds.has(n.id) ? "limit" : "filter" });
      }
    }
    const edges = this.edges.filter((edge) => ids.has(edge.source) && ids.has(edge.target));
    const degree = new Map();
    for (const edge of edges) {
      degree.set(edge.source, (degree.get(edge.source) || 0) + 1);
      degree.set(edge.target, (degree.get(edge.target) || 0) + 1);
    }
    const shown = (node, extraFields) => {
      const { search_body, ...display } = node;
      return { ...display, ...extraFields, degree: degree.get(node.id) || 0 };
    };
    const nodes = [
      ...selected.map((node) => shown(node, { context: false })),
      ...context.map((id) => shown(this.byId.get(id).node, { context: true })),
      ...revealed.map(({ node, reason }) => shown(node, { context: false, revealed: reason })),
    ];
    return { nodes, edges, context_count: context.length, total: matched.length, revealed_count: revealed.length };
  }
}
