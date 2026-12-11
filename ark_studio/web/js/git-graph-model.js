// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of the built-in Git Graph view: the official toggle, response
// normalization, branch reachability and lane assignment.  DOM-free so
// Node's test runner can import it (tests/js/git_graph.test.mjs).

export const GIT_GRAPH_VIEW_ID = "gitgraph";
// Official views are off until the person enables them (per browser).
export const GIT_GRAPH_ENABLED_KEY = "ark.plugins.official.git-graph";

function storageOf(storage) {
  if (storage) return storage;
  try {
    return globalThis.localStorage || null;
  } catch {
    return null;
  }
}

export function isGitGraphEnabled(storage = null) {
  const store = storageOf(storage);
  if (!store) return false;
  try { return store.getItem(GIT_GRAPH_ENABLED_KEY) === "1"; } catch { return false; }
}

export function setGitGraphEnabled(on, storage = null) {
  const store = storageOf(storage);
  if (!store) return;
  try {
    if (on) store.setItem(GIT_GRAPH_ENABLED_KEY, "1");
    else store.removeItem(GIT_GRAPH_ENABLED_KEY);
  } catch { /* storage disabled */ }
}

const str = (value) => (typeof value === "string" ? value : "");
const strList = (value) => (Array.isArray(value) ? value.filter((item) => typeof item === "string") : []);

function normalizeRef(raw) {
  if (!raw || typeof raw !== "object") return null;
  const name = str(raw.name).trim();
  if (!name) return null;
  return { name, kind: str(raw.kind) === "tag" ? "tag" : "branch" };
}

function normalizeCommit(raw) {
  if (!raw || typeof raw !== "object") return null;
  const hash = str(raw.hash).trim();
  if (!hash) return null;
  return {
    hash,
    short: str(raw.short) || hash.slice(0, 12),
    parents: strList(raw.parents),
    author: str(raw.author),
    author_email: str(raw.author_email),
    date: str(raw.date),
    subject: str(raw.subject),
    refs: (Array.isArray(raw.refs) ? raw.refs : []).map(normalizeRef).filter(Boolean),
  };
}

function normalizeRepo(raw) {
  if (!raw || typeof raw !== "object") return null;
  const path = str(raw.path).trim();
  if (!path) return null;
  const branches = (Array.isArray(raw.branches) ? raw.branches : [])
    .filter((item) => item && typeof item === "object" && str(item.name))
    .map((item) => ({
      name: str(item.name),
      tip: str(item.tip),
      short: str(item.short) || str(item.tip).slice(0, 12),
      current: Boolean(item.current),
    }));
  const tags = (Array.isArray(raw.tags) ? raw.tags : [])
    .filter((item) => item && typeof item === "object" && str(item.name))
    .map((item) => ({ name: str(item.name), tip: str(item.tip), short: str(item.short) || str(item.tip).slice(0, 12) }));
  return {
    name: str(raw.name) || path.split(/[\\/]/).filter(Boolean).pop() || path,
    path,
    root: str(raw.root) || path,
    kind: str(raw.kind) || "repository",
    sources: strList(raw.sources),
    ok: raw.ok !== false,
    error: str(raw.error),
    branch: str(raw.branch),
    detached: Boolean(raw.detached),
    head: str(raw.head),
    branches,
    tags,
    commits: (Array.isArray(raw.commits) ? raw.commits : []).map(normalizeCommit).filter(Boolean),
  };
}

/** Validate a server answer without trusting its shape. */
export function normalizeGitGraph(raw) {
  const source = raw && typeof raw === "object" ? raw : {};
  const limit = Number.isInteger(source.limit) && source.limit > 0 ? source.limit : 0;
  const repos = (Array.isArray(source.repos) ? source.repos : []).map(normalizeRepo).filter(Boolean);
  return { generated_at: str(source.generated_at), limit, repos };
}

/** The commits reachable from `tip` through the loaded parents. */
export function reachableCommits(commits, tip) {
  if (!tip) return [];
  const byHash = new Map((commits || []).map((commit) => [commit.hash, commit]));
  const seen = new Set();
  const stack = [tip];
  while (stack.length) {
    const hash = stack.pop();
    if (!hash || seen.has(hash)) continue;
    const commit = byHash.get(hash);
    if (!commit) continue;
    seen.add(hash);
    for (const parent of commit.parents || []) stack.push(parent);
  }
  return (commits || []).filter((commit) => seen.has(commit.hash));
}

/**
 * Commits of a repo, optionally only those reachable from a branch tip.
 * A branch this repo does not have shows nothing (the group says why).
 */
export function filterRepoCommits(repo, branch = "") {
  if (!repo || !repo.ok) return [];
  if (!branch) return repo.commits.slice();
  const found = (repo.branches || []).find((item) => item.name === branch);
  if (!found) return [];
  return reachableCommits(repo.commits, found.tip);
}

/** Unique branch names across repos, in a stable alphabetical order. */
export function branchNames(repos) {
  const seen = new Set();
  const out = [];
  for (const repo of repos || []) {
    for (const branch of repo.branches || []) {
      if (seen.has(branch.name)) continue;
      seen.add(branch.name);
      out.push(branch.name);
    }
  }
  return out.sort((a, b) => a.localeCompare(b));
}

/**
 * What the view draws: one group per visible repo with its filtered commits
 * and an empty reason ("error", "no_commits", "branch") for the empty state.
 */
export function viewGroups(raw, { repoPath = "", branch = "" } = {}) {
  const repos = (raw?.repos || []).filter((repo) => !repoPath || repo.path === repoPath);
  return repos.map((repo) => {
    const commits = filterRepoCommits(repo, branch);
    let empty = "";
    if (!repo.ok) empty = "error";
    else if (!repo.commits.length) empty = "no_commits";
    else if (branch && !commits.length) empty = "branch";
    return { repo, commits, empty };
  });
}

/**
 * Simple lane assignment from parent hashes, in log order.
 * `rows[i]`: { commit, lane, before, after, parentLanes } where before/after
 * are the hashes each lane waits for above/below the row; `parentLanes`
 * links the commit to the lanes of its parents.  Indexes stay stable, so a
 * row's SVG can draw pass-through lanes and forks at fixed x positions.
 */
export function laneLayout(commits, { maxLanes = 12 } = {}) {
  const rows = [];
  const lanes = [];
  let width = 1;
  const cap = Math.max(1, Number(maxLanes) || 12);
  const snapshot = () => lanes.map((hash) => hash || "");

  for (const commit of commits || []) {
    if (!commit || !commit.hash) continue;
    let lane = lanes.indexOf(commit.hash);
    if (lane < 0) {
      lane = lanes.indexOf(null);
      if (lane < 0) {
        if (lanes.length >= cap) lane = cap - 1;
        else { lane = lanes.length; lanes.push(commit.hash); }
      }
      if (lane >= lanes.length) continue;
      lanes[lane] = commit.hash;
    }
    const before = snapshot();
    const parents = (commit.parents || []).filter(Boolean);
    const parentLanes = [];

    if (parents.length) {
      const first = parents[0];
      const existing = lanes.indexOf(first);
      if (existing >= 0 && existing !== lane) {
        lanes[lane] = null;
        parentLanes.push({ hash: first, lane: existing });
      } else {
        lanes[lane] = first;
        parentLanes.push({ hash: first, lane });
      }
      for (const parent of parents.slice(1)) {
        let at = lanes.indexOf(parent);
        if (at < 0) {
          at = lanes.indexOf(null);
          if (at < 0) {
            if (lanes.length >= cap) continue;
            at = lanes.length;
            lanes.push(parent);
          } else {
            lanes[at] = parent;
          }
        }
        if (!parentLanes.some((item) => item.lane === at)) parentLanes.push({ hash: parent, lane: at });
      }
    } else {
      lanes[lane] = null;
    }

    const after = snapshot();
    while (lanes.length && lanes[lanes.length - 1] === null) lanes.pop();
    width = Math.max(width, before.length, after.length, lane + 1);
    rows.push({ commit, lane, before, after, parentLanes });
  }
  return { rows, laneCount: Math.min(width, cap) };
}

/**
 * VS Code Source Control Graph swimlanes.  Each row keeps the input lanes
 * (above the commit) and output lanes (below it); the renderer draws vertical
 * pass-through lines and curves between the two, so a branch keeps its colour
 * as lanes shift.  Ported from `scmHistory.ts` (toISCMHistoryItemViewModelArray).
 */
export function swimlaneLayout(commits, { maxLanes = 12 } = {}) {
  const rows = [];
  const cap = Math.max(2, Number(maxLanes) || 12);
  const colors = new Map();
  let nextColor = 0;
  const colorOf = (hash) => {
    if (!colors.has(hash)) colors.set(hash, nextColor++ % 8);
    return colors.get(hash);
  };
  let previous = [];
  for (const commit of commits || []) {
    if (!commit || !commit.hash) continue;
    const input = previous.map((node) => ({ ...node }));
    const index = input.findIndex((node) => node.id === commit.hash);
    const circleIndex = index >= 0 ? index : Math.min(input.length, cap - 1);
    const parents = (commit.parents || []).filter(Boolean);
    const circleColor = index >= 0 ? input[index].color : colorOf(commit.hash);
    // The commit leaves its lane; its first parent takes that place.
    const output = input.filter((_, at) => at !== index);
    if (parents.length) {
      const first = parents[0];
      const existing = output.findIndex((node) => node.id === first);
      if (existing < 0 && output.length < cap) {
        const at = Math.min(circleIndex, output.length);
        output.splice(at, 0, { id: first, color: circleColor });
      }
      for (const parent of parents.slice(1)) {
        if (output.length >= cap) break;
        if (output.some((node) => node.id === parent)) continue;
        output.push({ id: parent, color: colorOf(parent) });
      }
    }
    rows.push({
      commit, input, output, circleIndex, circleColor,
      parentLanes: parents.map((parent) => ({ hash: parent, lane: output.findLastIndex((node) => node.id === parent) })),
    });
    previous = output;
  }
  const laneCount = Math.min(cap, rows.reduce((max, row) => Math.max(max, row.input.length, row.output.length, row.circleIndex + 1), 1));
  return { rows, laneCount };
}

/** A short display date; the caller formats with its own locale. */
export function commitDate(commit) {
  const time = Date.parse(commit?.date || "");
  return Number.isFinite(time) ? new Date(time) : null;
}
