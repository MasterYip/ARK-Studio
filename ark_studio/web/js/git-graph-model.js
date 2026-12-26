// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of the built-in Git Graph view (T-0559 / T-1010): official toggle,
// multi-device response normalization, same-repo unification & unreachable-last
// sorting, remote branch filtering, dynamic swimlane layout, and responsive
// auto column width planning.  DOM-free so Node's test runner can import it.

export const GIT_GRAPH_VIEW_ID = "gitgraph";
export const GIT_GRAPH_ENABLED_KEY = "ark.plugins.official.git-graph";
export const GIT_GRAPH_MAX_LANES = 24;
export const GIT_GRAPH_LANE_W = 14;
export const GIT_GRAPH_COLUMNS = Object.freeze([
  { key: "graph", min: 44, max: 220, defaultWidth: 64 },
  { key: "description", min: 140, max: 1600, defaultWidth: 0 },
  { key: "date", min: 96, max: 240, defaultWidth: 156 },
  { key: "author", min: 88, max: 260, defaultWidth: 138 },
  { key: "commit", min: 76, max: 140, defaultWidth: 104 },
]);

function storageOf(storage) {
  if (storage) return storage;
  try { return globalThis.localStorage || null; } catch { return null; }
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
const intVal = (value) => (typeof value === "number" && Number.isFinite(value) ? Math.max(0, Math.round(value)) : 0);

function normalizeRef(raw) {
  if (!raw || typeof raw !== "object") return null;
  const name = str(raw.name).trim();
  if (!name) return null;
  const rawKind = str(raw.kind);
  const kind = rawKind === "tag" ? "tag" : (rawKind === "remote" ? "remote" : "branch");
  return { name, kind, remote: kind === "remote" ? str(raw.remote) : "" };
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
    committer: str(raw.committer),
    committer_email: str(raw.committer_email),
    committer_date: str(raw.committer_date),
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
      remote: false,
    }));
  const remoteBranches = (Array.isArray(raw.remote_branches) ? raw.remote_branches : [])
    .filter((item) => item && typeof item === "object" && str(item.name))
    .map((item) => ({
      name: str(item.name),
      remoteName: str(item.remote) || str(item.name).split("/")[0] || "",
      tip: str(item.tip),
      short: str(item.short) || str(item.tip).slice(0, 12),
      current: false,
      remote: true,
    }));
  const tags = (Array.isArray(raw.tags) ? raw.tags : [])
    .filter((item) => item && typeof item === "object" && str(item.name))
    .map((item) => ({ name: str(item.name), tip: str(item.tip), short: str(item.short) || str(item.tip).slice(0, 12) }));
  const ok = raw.ok !== false;
  const reachable = raw.reachable !== undefined ? Boolean(raw.reachable) : ok;
  const resource = str(raw.resource).trim();
  const repoKey = str(raw.repo_key).trim() || resource || path;
  const hostId = str(raw.host_id).trim();
  const hostLabel = str(raw.host_label).trim() || hostId;
  const availability = str(raw.availability).trim() || (ok ? "ok" : "error");
  return {
    name: str(raw.name) || path.split(/[\\/]/).filter(Boolean).pop() || path,
    path,
    root: str(raw.root) || path,
    kind: str(raw.kind) || "repository",
    sources: strList(raw.sources),
    resource,
    repo_key: repoKey,
    host_id: hostId,
    host_label: hostLabel,
    is_local: raw.is_local !== undefined ? Boolean(raw.is_local) : ok,
    ok,
    reachable,
    availability,
    error_kind: str(raw.error_kind).trim() || (ok ? "" : availability),
    error: str(raw.error),
    branch: str(raw.branch),
    detached: Boolean(raw.detached),
    head: str(raw.head),
    branches,
    remote_branches: remoteBranches,
    tags,
    commits: (Array.isArray(raw.commits) ? raw.commits : []).map(normalizeCommit).filter(Boolean),
  };
}

/** Validate a server /api/project/git-graph answer without trusting its shape. */
export function normalizeGitGraph(raw) {
  const source = raw && typeof raw === "object" ? raw : {};
  const limit = Number.isInteger(source.limit) && source.limit > 0 ? source.limit : 0;
  const repos = (Array.isArray(source.repos) ? source.repos : []).map(normalizeRepo).filter(Boolean);
  return {
    generated_at: str(source.generated_at),
    limit,
    include_remotes: source.include_remotes !== false,
    local_host_id: str(source.local_host_id),
    repos,
  };
}

/** Validate a server /api/project/git-graph/commit detail payload. */
export function normalizeCommitDetail(raw) {
  if (!raw || typeof raw !== "object") return null;
  const hash = str(raw.hash).trim();
  if (!hash) return null;
  const files = (Array.isArray(raw.files) ? raw.files : [])
    .filter((f) => f && typeof f === "object" && str(f.path))
    .map((f) => ({
      path: str(f.path),
      old_path: str(f.old_path),
      status: str(f.status) || "M",
      additions: intVal(f.additions),
      deletions: intVal(f.deletions),
      binary: Boolean(f.binary),
    }));
  const st = raw.stats && typeof raw.stats === "object" ? raw.stats : {};
  return {
    repo_path: str(raw.repo_path),
    hash,
    short: str(raw.short) || hash.slice(0, 12),
    parents: strList(raw.parents),
    author: str(raw.author),
    author_email: str(raw.author_email),
    date: str(raw.date),
    committer: str(raw.committer),
    committer_email: str(raw.committer_email),
    committer_date: str(raw.committer_date),
    subject: str(raw.subject),
    body: str(raw.body),
    stats: {
      files: intVal(st.files) || files.length,
      additions: intVal(st.additions),
      deletions: intVal(st.deletions),
      truncated: Boolean(st.truncated),
    },
    files,
  };
}

/** Stable identifier for one device copy inside a unified repository item. */
export function repoDeviceId(repo) {
  if (!repo) return "";
  return `${repo.host_id || (repo.is_local ? "local" : "remote")}::${repo.path}`;
}

function normRepoPath(p) {
  return String(p || "").trim().replace(/\\/g, "/").replace(/\/+$/, "");
}

/**
 * Resolve a resource jump target (`{ repoKey, path, hostId }`) against unified
 * Git Graph repository groups, returning `{ repoKey, deviceId }` or `null`.
 */
export function resolveGitGraphTarget(groups, target = null) {
  if (!Array.isArray(groups) || !groups.length || !target || typeof target !== "object") return null;
  const wantKey = str(target.repoKey).trim();
  const wantPath = str(target.path).trim();
  const wantNormPath = normRepoPath(wantPath || wantKey);
  const hasHost = target.hostId !== undefined && target.hostId !== null;
  const wantHost = hasHost ? str(target.hostId).trim() : "";

  const matchesPath = (dev, raw, norm) => Boolean(
    (raw && (dev.path === raw || dev.root === raw))
    || (norm && (normRepoPath(dev.path) === norm || normRepoPath(dev.root) === norm)),
  );

  let group = wantKey ? groups.find((g) => g.repoKey === wantKey) : null;
  if (!group && wantPath) {
    group = groups.find((g) => g.devices.some((d) => matchesPath(d, wantPath, wantNormPath)));
  }
  if (!group && wantKey) {
    group = groups.find((g) => g.devices.some((d) => matchesPath(d, wantKey, normRepoPath(wantKey))));
  }
  if (!group) return null;

  const devs = Array.isArray(group.devices) ? group.devices : [];
  let dev = null;
  if (hasHost && wantPath) {
    dev = devs.find((d) => (wantHost ? d.host_id === wantHost : d.is_local) && matchesPath(d, wantPath, wantNormPath));
  }
  if (!dev && hasHost) {
    dev = devs.find((d) => (wantHost ? d.host_id === wantHost : d.is_local));
  }
  if (!dev && wantPath) {
    dev = devs.find((d) => matchesPath(d, wantPath, wantNormPath));
  }
  dev ||= devs[0] || group.repo || null;
  return { repoKey: group.repoKey, deviceId: dev ? repoDeviceId(dev) : "" };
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

function visibleRefsOf(commit, showRemotes) {
  const refs = Array.isArray(commit?.refs) ? commit.refs : [];
  return showRemotes ? refs : refs.filter((ref) => ref.kind !== "remote");
}

function matchesSearch(commit, needle) {
  if (!needle) return true;
  const q = needle.toLowerCase();
  if (str(commit.subject).toLowerCase().includes(q)) return true;
  if (str(commit.hash).toLowerCase().includes(q)) return true;
  if (str(commit.author).toLowerCase().includes(q)) return true;
  if ((commit.refs || []).some((ref) => str(ref.name).toLowerCase().includes(q))) return true;
  return false;
}

/**
 * Commits of a repo, filtered by optional branch (local or remote when
 * showRemotes=true), showRemotes flag, and optional search string.
 */
export function filterRepoCommits(repo, branch = "", { showRemotes = true, search = "" } = {}) {
  if (!repo || !repo.ok) return [];
  let base = repo.commits.slice();
  if (branch) {
    const pool = showRemotes
      ? [...(repo.branches || []), ...(repo.remote_branches || [])]
      : [...(repo.branches || [])];
    const found = pool.find((item) => item.name === branch);
    if (!found) return [];
    base = reachableCommits(base, found.tip);
  } else if (!showRemotes && (repo.remote_branches || []).length) {
    // When remote branches are hidden, drop commits only reachable from remote tips
    // if local tips/HEAD exist; keep all if repo has no local refs (e.g. bare/detached).
    const localTips = [
      ...(repo.branches || []).map((b) => b.tip),
      ...(repo.tags || []).map((tg) => tg.tip),
      repo.head,
    ].filter(Boolean);
    if (localTips.length) {
      const keep = new Set();
      for (const tip of localTips) {
        for (const c of reachableCommits(base, tip)) keep.add(c.hash);
      }
      base = base.filter((c) => keep.has(c.hash));
    }
  }
  const q = str(search).trim();
  const mapped = base.map((commit) => (
    showRemotes ? commit : { ...commit, refs: visibleRefsOf(commit, false) }
  ));
  return q ? mapped.filter((c) => matchesSearch(c, q)) : mapped;
}

/** Unique branch names across repos (local + optional remote), alphabetically. */
export function branchNames(repos, { showRemotes = true } = {}) {
  const seen = new Set();
  const out = [];
  for (const repo of repos || []) {
    for (const branch of repo.branches || []) {
      if (!seen.has(branch.name)) { seen.add(branch.name); out.push(branch.name); }
    }
    if (showRemotes) {
      for (const branch of repo.remote_branches || []) {
        if (!seen.has(branch.name)) { seen.add(branch.name); out.push(branch.name); }
      }
    }
  }
  return out.sort((a, b) => a.localeCompare(b));
}

function repoKindRank(kind) {
  return kind === "repository" ? 0 : (kind === "task_space" ? 1 : 2);
}

function sortDeviceCopies(copies) {
  return [...copies].sort((a, b) => {
    if (a.ok !== b.ok) return a.ok ? -1 : 1;
    if (a.is_local !== b.is_local) return a.is_local ? -1 : 1;
    const la = a.host_label || a.host_id || "";
    const lb = b.host_label || b.host_id || "";
    if (la !== lb) return la.localeCompare(lb);
    return a.path.localeCompare(b.path);
  });
}

function emptyReasonFor(repo, commits, { branch = "", search = "" } = {}) {
  if (!repo.ok) return repo.availability === "device_unreachable" ? "device_unreachable" : "error";
  if (!repo.commits.length) return "no_commits";
  if (branch && !commits.length) return "branch";
  if (str(search).trim() && !commits.length) return "search";
  return "";
}

/**
 * Unify repositories sharing the same repo_key across multiple devices into
 * single items with a device switcher list, sorting completely unreachable
 * repositories strictly to the bottom (T-1010).
 */
export function unifyRepoGroups(raw, { repoKey = "", branch = "", showRemotes = true, selectedDevices = {}, search = "" } = {}) {
  const byKey = new Map();
  for (const repo of raw?.repos || []) {
    const key = repo.repo_key || repo.resource || repo.path;
    if (!byKey.has(key)) byKey.set(key, []);
    byKey.get(key).push(repo);
  }
  const unified = [];
  for (const [key, copies] of byKey.entries()) {
    if (repoKey && key !== repoKey && !copies.some((c) => c.path === repoKey)) continue;
    const devices = sortDeviceCopies(copies);
    const chosenId = selectedDevices?.[key] || "";
    const active = devices.find((d) => repoDeviceId(d) === chosenId) || devices[0];
    const anyReachable = devices.some((d) => d.ok);
    const commits = filterRepoCommits(active, branch, { showRemotes, search });
    unified.push({
      repoKey: key,
      name: active.name,
      kind: active.kind,
      devices,
      activeDeviceId: repoDeviceId(active),
      repo: active,
      anyReachable,
      commits,
      empty: emptyReasonFor(active, commits, { branch, search }),
    });
  }
  unified.sort((a, b) => {
    if (a.anyReachable !== b.anyReachable) return a.anyReachable ? -1 : 1;
    const ra = repoKindRank(a.kind), rb = repoKindRank(b.kind);
    if (ra !== rb) return ra - rb;
    return a.name.localeCompare(b.name) || a.repoKey.localeCompare(b.repoKey);
  });
  return unified;
}

/** Legacy per-path viewGroups helper (kept backward-compatible; reachable first). */
export function viewGroups(raw, { repoPath = "", branch = "", showRemotes = true, search = "" } = {}) {
  const repos = (raw?.repos || [])
    .filter((repo) => !repoPath || repo.path === repoPath || repo.repo_key === repoPath)
    .slice()
    .sort((a, b) => (a.ok === b.ok ? 0 : (a.ok ? -1 : 1)));
  return repos.map((repo) => {
    const commits = filterRepoCommits(repo, branch, { showRemotes, search });
    return { repo, commits, empty: emptyReasonFor(repo, commits, { branch, search }) };
  });
}

/**
 * Responsive auto column width plan (T-1010 / P1-5):
 * Computes visible columns and pixel widths from actual container width + repo
 * laneCount so narrow sidebars never force horizontal overflow, `graph` hugs
 * actual lane width, and `description` stays fluid.
 */
export function computeColumnPlan(containerWidth = 900, { laneCount = 1, userWidths = {} } = {}) {
  const width = Math.max(240, Math.round(Number(containerWidth) || 900));
  const autoGraph = Math.max(44, Math.min(220, Math.max(1, Number(laneCount) || 1) * GIT_GRAPH_LANE_W + 18));
  const hidden = new Set();
  if (width < 680) hidden.add("author");
  if (width < 480) hidden.add("date");
  if (width < 360) hidden.add("commit");

  const widths = {};
  let fixedSum = 0;
  for (const col of GIT_GRAPH_COLUMNS) {
    if (hidden.has(col.key)) { widths[col.key] = 0; continue; }
    if (col.key === "description") {
      widths.description = Number(userWidths.description) >= col.min ? Math.round(Number(userWidths.description)) : 0;
      continue;
    }
    const raw = Number(userWidths[col.key]);
    const base = col.key === "graph"
      ? (raw >= col.min ? Math.max(raw, autoGraph) : autoGraph)
      : (raw >= col.min ? raw : col.defaultWidth);
    const clamped = Math.max(col.min, Math.min(col.max, Math.round(base)));
    widths[col.key] = clamped;
    fixedSum += clamped;
  }
  const visibleColumns = GIT_GRAPH_COLUMNS.filter((c) => !hidden.has(c.key)).map((c) => c.key);
  const descMin = widths.description || 140;
  const minTableWidth = widths.description
    ? Math.max(width, fixedSum + widths.description)
    : Math.min(width, fixedSum + descMin);
  return {
    widths,
    hidden,
    visibleColumns,
    colSpan: Math.max(1, visibleColumns.length - 1),
    minTableWidth,
    fluidDescription: !widths.description,
    compact: width < 480,
    narrow: width < 680,
  };
}

/** Simple lane assignment from parent hashes, in log order. */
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
 * VS Code Source Control Graph swimlanes (T-0559 / T-1010 P2-1).
 * Tracks up to `maxLanes` (default 24) concurrent lanes and records
 * `overflowParents` whenever an octopus merge exceeds the lane cap so the UI
 * never drops parent history silently.
 */
export function swimlaneLayout(commits, { maxLanes = GIT_GRAPH_MAX_LANES } = {}) {
  const rows = [];
  const cap = Math.max(2, Number(maxLanes) || GIT_GRAPH_MAX_LANES);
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
    const output = input.filter((_, at) => at !== index);
    let overflowParents = 0;
    if (parents.length) {
      const first = parents[0];
      const existing = output.findIndex((node) => node.id === first);
      if (existing < 0) {
        if (output.length < cap) {
          const at = Math.min(circleIndex, output.length);
          output.splice(at, 0, { id: first, color: circleColor });
        } else {
          overflowParents += 1;
        }
      }
      for (const parent of parents.slice(1)) {
        if (output.some((node) => node.id === parent)) continue;
        if (output.length >= cap) { overflowParents += 1; continue; }
        output.push({ id: parent, color: colorOf(parent) });
      }
    }
    rows.push({
      commit, input, output, circleIndex, circleColor, overflowParents,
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

const nullableLine = (value) => (typeof value === "number" && Number.isFinite(value) && value >= 0 ? Math.round(value) : null);

/** Validate a server /api/project/git-graph/diff payload (T-1018). */
export function normalizeCommitFileDiff(raw) {
  if (!raw || typeof raw !== "object") return null;
  const hash = str(raw.hash).trim();
  const path = str(raw.path);
  const status = (str(raw.status).trim().toUpperCase() || "M").slice(0, 1);
  const hunks = (Array.isArray(raw.hunks) ? raw.hunks : [])
    .filter((hunk) => hunk && typeof hunk === "object")
    .map((hunk) => ({
      header: str(hunk.header),
      old_start: intVal(hunk.old_start),
      old_count: intVal(hunk.old_count),
      new_start: intVal(hunk.new_start),
      new_count: intVal(hunk.new_count),
      lines: (Array.isArray(hunk.lines) ? hunk.lines : [])
        .filter((line) => line && typeof line === "object")
        .map((line) => {
          const rawType = str(line.type);
          const type = rawType === "add" || rawType === "del" || rawType === "no_newline" ? rawType : "context";
          return {
            type,
            old_line: nullableLine(line.old_line),
            new_line: nullableLine(line.new_line),
            text: str(line.text),
          };
        }),
    }));
  return {
    repo_path: str(raw.repo_path),
    hash,
    short: str(raw.short) || hash.slice(0, 12),
    path,
    old_path: str(raw.old_path),
    status,
    binary: Boolean(raw.binary),
    truncated: Boolean(raw.truncated),
    additions: intVal(raw.additions),
    deletions: intVal(raw.deletions),
    hunks,
  };
}

/**
 * Pair unified diff hunks into aligned side-by-side Split Diff rows (T-1018).
 * Returns a flat array of:
 *   - `{ kind: "hunk", header, old_start, old_count, new_start, new_count }`
 *   - `{ kind: "pair", left: cell|null, right: cell|null }`
 * where each cell is `{ type: "context"|"del"|"add"|"no_newline", line: number|null, text: string }`.
 */
export function buildSplitDiffRows(hunks) {
  const rows = [];
  for (const hunk of Array.isArray(hunks) ? hunks : []) {
    if (!hunk || typeof hunk !== "object") continue;
    rows.push({
      kind: "hunk",
      header: str(hunk.header),
      old_start: intVal(hunk.old_start),
      old_count: intVal(hunk.old_count),
      new_start: intVal(hunk.new_start),
      new_count: intVal(hunk.new_count),
    });
    const lines = Array.isArray(hunk.lines) ? hunk.lines : [];
    let i = 0;
    let lastType = "";
    while (i < lines.length) {
      const cur = lines[i];
      if (!cur || typeof cur !== "object") { i += 1; continue; }
      if (cur.type === "context") {
        rows.push({
          kind: "pair",
          left: { type: "context", line: nullableLine(cur.old_line), text: str(cur.text) },
          right: { type: "context", line: nullableLine(cur.new_line), text: str(cur.text) },
        });
        lastType = "context";
        i += 1;
        continue;
      }
      if (cur.type === "no_newline") {
        const cell = { type: "no_newline", line: null, text: str(cur.text) };
        rows.push({
          kind: "pair",
          left: lastType === "add" ? null : cell,
          right: lastType === "del" ? null : cell,
        });
        i += 1;
        continue;
      }
      // Collect contiguous change block (dels followed by adds, or pure adds/dels).
      const dels = [];
      const adds = [];
      while (i < lines.length && lines[i]?.type === "del") {
        dels.push(lines[i]);
        lastType = "del";
        i += 1;
      }
      while (i < lines.length && lines[i]?.type === "add") {
        adds.push(lines[i]);
        lastType = "add";
        i += 1;
      }
      const n = Math.max(dels.length, adds.length);
      for (let k = 0; k < n; k += 1) {
        const d = dels[k];
        const a = adds[k];
        rows.push({
          kind: "pair",
          left: d ? { type: "del", line: nullableLine(d.old_line), text: str(d.text) } : null,
          right: a ? { type: "add", line: nullableLine(a.new_line), text: str(a.text) } : null,
        });
      }
    }
  }
  return rows;
}
