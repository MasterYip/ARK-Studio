// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Workbench "Git Graph" view: the current project's registered repositories,
// their branches and recent commits with lanes drawn as SVG from parent
// hashes.  Read-only: the server answers /api/project/git-graph and this
// module never runs Git or writes anything.
//
// The view is an official built-in, disabled until enabled in Settings ›
// Plugins (git-graph-plugin.js, git-graph-model.js).

import { h, clear, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import {
  normalizeGitGraph, viewGroups, branchNames, swimlaneLayout, filterRepoCommits,
} from "./git-graph-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";
const ROW_H = 30;
const LANE_W = 14;
const LIMITS = [50, 100, 200, 500];
const COLUMN_KEY = "ark.gitgraph.columns.v1";
const COLUMNS = [
  { key: "graph", label: "graph", min: 70 },
  { key: "description", label: "description", min: 160 },
  { key: "date", label: "date", min: 100 },
  { key: "author", label: "author", min: 100 },
  { key: "commit", label: "commit", min: 80 },
];

// SVG elements MUST be created in SVG_NS via createElementNS; using HTML
// createElement produces inert HTMLUnknownElements that paint nothing.
function svgEl(tag, attrs = {}, ...children) {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === "style" && typeof value === "object") {
      for (const [prop, raw] of Object.entries(value)) {
        if (raw !== null && raw !== undefined) el.style[prop] = String(raw);
      }
    } else {
      el.setAttribute(key, String(value));
    }
  }
  for (const child of children.flat(Infinity)) {
    if (child !== null && child !== undefined && child !== false) el.appendChild(child);
  }
  return el;
}

function repoLabel(repo) {
  return repo.name && repo.path && repo.name !== repo.path ? repo.name : repo.path;
}

function sourceLabel(source) {
  const key = `gitgraph.source.${source}`;
  const text = t(key);
  return text === key ? source : text;
}

function refBadge(ref) {
  return h("span", {
    class: `gg-ref ${ref.kind === "tag" ? "tag" : "branch"}`,
    title: `${ref.kind === "tag" ? t("gitgraph.ref.tag") : t("gitgraph.ref.branch")}: ${ref.name}`,
  }, ref.kind === "tag" ? icon("check", "sm") : icon("git", "sm"), h("span", null, ref.name));
}

function laneSvg(row, laneCount) {
  const gutter = 7;
  const width = gutter * 2 + Math.max(1, laneCount) * LANE_W;
  const mid = ROW_H / 2;
  const x = (lane) => gutter + lane * LANE_W + LANE_W / 2;
  const children = [];
  const stroke = (d, color) => {
    children.push(svgEl("path", {
      class: `gg-lane gg-color-${color}`, d, fill: "none", "stroke-width": "2", "stroke-linecap": "round",
    }));
  };
  const line = (lane, y1, y2, color) => {
    if (Math.abs(y2 - y1) < 0.5) return;
    stroke(`M${x(lane)} ${y1} L${x(lane)} ${y2}`, color);
  };
  const curve = (from, to, y1, y2, color) => {
    if (from === to) { line(from, y1, y2, color); return; }
    const x1 = x(from);
    const x2 = x(to);
    const bend = Math.max(6, (y2 - y1) * 0.55);
    stroke(`M${x1} ${y1} C${x1} ${y1 + bend} ${x2} ${y2 - bend} ${x2} ${y2}`, color);
  };

  // Pass-through and shifting lanes: locate each continuing input lane in
  // output directly so an inserted first-parent lane never desynchronises lanes
  // to its right.
  for (let i = 0; i < row.input.length; i += 1) {
    const node = row.input[i];
    if (node.id === row.commit.hash) continue;
    const to = row.output.findIndex((item) => item.id === node.id);
    if (to >= 0) {
      if (to === i) line(i, 0, ROW_H, node.color);
      else curve(i, to, 0, ROW_H, node.color);
    } else {
      line(i, 0, mid, node.color);
    }
  }

  // Current commit: incoming segment above the dot, then outgoing segments to
  // its first parent (curving if it merges into an existing lane) and any extra
  // merge parents.
  const inCurrent = row.circleIndex < row.input.length && row.input[row.circleIndex].id === row.commit.hash;
  if (inCurrent) line(row.circleIndex, 0, mid, row.circleColor);
  const parents = (row.commit.parents || []).filter(Boolean);
  const firstParent = row.parentLanes[0];
  if (firstParent && firstParent.lane >= 0) {
    curve(row.circleIndex, firstParent.lane, mid, ROW_H, row.circleColor);
  }
  for (const parent of row.parentLanes.slice(1)) {
    if (parent.lane >= 0) curve(row.circleIndex, parent.lane, mid, ROW_H, row.output[parent.lane]?.color ?? row.circleColor);
  }
  const isMerge = parents.length > 1;
  children.push(svgEl("circle", {
    class: `gg-dot${isMerge ? " gg-dot-merge" : ""} gg-color-${row.circleColor}`,
    cx: x(row.circleIndex), cy: mid, r: isMerge ? "4.2" : "3.8",
  }));
  return svgEl("svg", {
    class: "gg-graph", width, height: ROW_H, viewBox: `0 0 ${width} ${ROW_H}`,
    style: { width: `${width}px`, height: `${ROW_H}px` },
    "aria-hidden": "true", focusable: "false",
  }, ...children);
}

export function createGitGraphPanel({
  fetchGraph = null, repoPath: initialRepo = "", branch: initialBranch = "", limit: initialLimit = 100,
  fullscreen = false,
} = {}) {
  let data = normalizeGitGraph(null);
  let loaded = false;
  let loadedAt = 0;
  let loading = false;
  let error = "";
  let limit = Number(initialLimit) || 100;
  let repoPath = String(initialRepo || "");
  let branch = String(initialBranch || "");
  let selectedKey = "";
  let rowEls = new Map();
  let widths = loadColumnWidths();

  const root = h("div", { class: "gg-panel", role: "region", "aria-label": t("gitgraph.title") });
  const toolbarHost = h("div", { class: "gg-toolbar" });
  const statusHost = h("div", { class: "gg-status", role: "status", "aria-live": "polite" });
  const bodyHost = h("div", { class: "gg-body" });
  const detailHost = h("div", { class: "gg-detail-host", "aria-live": "polite" });
  root.append(toolbarHost, statusHost, bodyHost, detailHost);

  const load = fetchGraph || ((count) => api.gitGraph(count));
  const repoPool = () => (repoPath ? data.repos.filter((repo) => repo.path === repoPath) : data.repos);
  const branchPool = () => branchNames(repoPool());

  function selectedCommit() {
    if (!selectedKey) return null;
    const [path, hash] = selectedKey.split("\n");
    const repo = data.repos.find((item) => item.path === path);
    const commit = repo?.commits.find((item) => item.hash === hash);
    return repo && commit ? { repo, commit } : null;
  }

  function select(row) {
    selectedKey = `${row.repo.path}\n${row.commit.hash}`;
    for (const [key, el] of rowEls) {
      const on = key === selectedKey;
      el.classList.toggle("on", on);
      el.setAttribute("aria-selected", on ? "true" : "false");
    }
    paintDetail();
  }

  function rowsInOrder() {
    return [...rowEls.values()];
  }

  function focusRow(index) {
    const rows = rowsInOrder();
    if (!rows.length) return;
    const at = Math.max(0, Math.min(rows.length - 1, index));
    rows[at].focus();
  }

  function rowFor(group, row, laneCount) {
    const { repo, commit } = { repo: group.repo, commit: row.commit };
    const key = `${repo.path}\n${commit.hash}`;
    const refs = commit.refs.length
      ? h("span", { class: "gg-refs" }, ...commit.refs.slice(0, 6).map(refBadge))
      : null;
    const tr = h("tr", {
      class: "gg-row", tabindex: "0", role: "row",
      "aria-selected": key === selectedKey ? "true" : "false",
      "aria-label": `${commit.short} ${commit.subject || ""}`.trim(),
      dataset: { hash: commit.hash, repo: repo.path },
      onclick: () => select({ repo, commit }),
      onkeydown: (event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          select({ repo, commit });
        } else if (event.key === "ArrowDown") {
          event.preventDefault();
          focusRow(rowsInOrder().indexOf(tr) + 1);
        } else if (event.key === "ArrowUp") {
          event.preventDefault();
          focusRow(rowsInOrder().indexOf(tr) - 1);
        } else if (event.key === "Home") {
          event.preventDefault();
          focusRow(0);
        } else if (event.key === "End") {
          event.preventDefault();
          focusRow(rowsInOrder().length - 1);
        }
      },
    },
      h("td", { class: "gg-graph-cell", role: "gridcell" }, laneSvg(row, laneCount)),
      h("td", { class: "gg-desc-cell", role: "gridcell" },
        h("div", { class: "gg-desc" },
          refs,
          h("span", { class: "gg-subject" }, commit.subject || t("gitgraph.no_subject")))),
      h("td", { class: "gg-date", role: "gridcell" }, h("time", { datetime: commit.date || "" }, fmtDateTime(commit.date))),
      h("td", { class: "gg-author", role: "gridcell", title: commit.author_email || commit.author }, commit.author || "—"),
      h("td", { class: "gg-commit", role: "gridcell" }, h("code", { class: "gg-hash", title: commit.hash }, commit.short)));
    if (key === selectedKey) tr.classList.add("on");
    rowEls.set(key, tr);
    return tr;
  }

  function repoSection(group) {
    const repo = group.repo;
    const sources = (repo.sources || []).map((source) => h("span", { class: "gg-source" }, sourceLabel(source)));
    const head = h("div", { class: "gg-repo-head" },
      h("span", { class: "gg-repo-icon" }, icon("git", "sm")),
      h("b", { class: "gg-repo-name" }, repoLabel(repo)),
      h("span", { class: "gg-repo-branch", title: t("gitgraph.current_branch") },
        icon("git", "sm"),
        repo.branch || (repo.detached ? t("gitgraph.detached") : t("gitgraph.no_branch"))),
      ...sources,
      h("span", { class: "gg-repo-path", title: repo.path }, repo.path));
    const section = h("section", { class: "gg-repo", dataset: { repo: repo.path } }, head);
    if (!repo.ok) {
      section.appendChild(h("div", { class: "gg-empty error" }, icon("alert", "sm"),
        h("span", null, t("gitgraph.repo_error", { repo: repoLabel(repo), error: repo.error || t("gitgraph.unknown_error") }))));
      return section;
    }
    if (group.empty === "no_commits") {
      section.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_commits"))));
      return section;
    }
    if (group.empty === "branch") {
      section.appendChild(h("div", { class: "gg-empty" }, icon("filter", "sm"),
        h("span", null, t("gitgraph.empty.branch", { branch }))));
      return section;
    }
    const layout = swimlaneLayout(group.commits);
    const colWidth = (key) => {
      if (key === "graph") return Math.max(widths.graph, layout.laneCount * LANE_W + 14);
      return widths[key] || 0;
    };
    const columnHead = (key, label, cls = "") => h("th", { scope: "col", class: cls, dataset: { col: key } },
      label,
      h("span", {
        class: "gg-col-resizer", role: "separator", "aria-orientation": "vertical",
        "aria-label": t("gitgraph.column_resize", { column: label }),
        dataset: { col: key }, onpointerdown: (event) => startColumnResize(event, key),
      }));
    const table = h("table", { class: "gg-table", role: "grid", "aria-label": t("gitgraph.table_aria", { repo: repoLabel(repo) }) },
      h("colgroup", null, ...COLUMNS.map((col) => h("col", {
        dataset: { col: col.key }, style: colWidth(col.key) ? { width: `${colWidth(col.key)}px` } : {},
      }))),
      h("thead", null, h("tr", null,
        columnHead("graph", t("gitgraph.column.graph"), "gg-graph-cell"),
        columnHead("description", t("gitgraph.column.description")),
        columnHead("date", t("gitgraph.column.date"), "gg-date"),
        columnHead("author", t("gitgraph.column.author"), "gg-author"),
        columnHead("commit", t("gitgraph.column.commit"), "gg-commit"))),
      h("tbody", null, ...layout.rows.map((row) => rowFor(group, row, layout.laneCount))));
    syncTableWidth(table);
    section.appendChild(table);
    return section;
  }

  // Full-screen floating graph: a second panel in a modal shell, so the
  // small view keeps its state and the large one can fetch its own deeper
  // limit.  Esc or the backdrop closes it.
  let fs = null;
  function closeFullscreen() {
    if (!fs) return;
    const { overlay, keydown, previous } = fs;
    document.removeEventListener("keydown", keydown, true);
    overlay.remove();
    document.body.classList.remove("gg-fs-open");
    fs = null;
    previous?.focus?.();
  }

  function openFullscreen() {
    if (fs || typeof document === "undefined" || !document.body) return;
    const previous = document.activeElement;
    const full = createGitGraphPanel({
      fetchGraph: load, repoPath, branch, limit, fullscreen: true,
    });
    const close = h("button", {
      class: "icon-btn", type: "button", title: t("gitgraph.fullscreen_close"),
      "aria-label": t("gitgraph.fullscreen_close"), onclick: closeFullscreen,
    }, icon("x", "sm"));
    const overlay = h("div", {
      class: "gg-fs-overlay", role: "presentation",
      onclick: (event) => { if (event.target === overlay) closeFullscreen(); },
    }, h("div", {
      class: "gg-fs-dialog", role: "dialog", "aria-modal": "true",
      "aria-label": t("gitgraph.fullscreen"),
    },
      h("div", { class: "gg-fs-head" },
        h("b", null, t("gitgraph.fullscreen")),
        h("span", { class: "gg-fs-hint" }, t("gitgraph.fullscreen_hint")),
        close),
      full.el));
    const keydown = (event) => {
      if (event.key === "Escape") { event.preventDefault(); closeFullscreen(); }
    };
    document.addEventListener("keydown", keydown, true);
    document.body.appendChild(overlay);
    document.body.classList.add("gg-fs-open");
    fs = { overlay, keydown, previous };
    close.focus?.();
    Promise.resolve(full.shown()).catch(() => {});
  }

  function loadColumnWidths() {
    const base = { graph: 126, description: 0, date: 136, author: 150, commit: 92 };
    try {
      const saved = JSON.parse(localStorage.getItem(COLUMN_KEY) || "null");
      for (const col of COLUMNS) if (Number(saved?.[col.key]) >= col.min) base[col.key] = Number(saved[col.key]);
    } catch { /* storage disabled */ }
    return base;
  }

  function saveColumnWidths() {
    try { localStorage.setItem(COLUMN_KEY, JSON.stringify(widths)); } catch { /* storage disabled */ }
  }

  function syncTableWidth(table) {
    const fixed = COLUMNS.reduce((sum, col) => sum + (widths[col.key] || 0), 0);
    const min = Math.max(760, fixed + (widths.description ? 0 : 160));
    table.style.minWidth = `${min}px`;
    table.style.width = widths.description ? `${min}px` : "100%";
  }

  function applyColumnWidth(key, px) {
    const col = COLUMNS.find((item) => item.key === key);
    if (!col) return;
    widths[key] = Math.max(col.min, Math.round(px));
    for (const el of root.querySelectorAll(`col[data-col="${key}"]`)) el.style.width = `${widths[key]}px`;
    for (const table of root.querySelectorAll("table.gg-table")) syncTableWidth(table);
    saveColumnWidths();
  }

  function startColumnResize(event, key) {
    const th = event.currentTarget?.closest("th");
    if (!th) return;
    event.preventDefault();
    event.stopPropagation();
    event.currentTarget.setPointerCapture?.(event.pointerId);
    const startX = event.clientX;
    const startWidth = th.getBoundingClientRect().width;
    const move = (moveEvent) => applyColumnWidth(key, startWidth + moveEvent.clientX - startX);
    const up = () => {
      document.removeEventListener("pointermove", move, true);
      document.removeEventListener("pointerup", up, true);
      document.removeEventListener("pointercancel", up, true);
      document.body.classList.remove("gg-col-resizing");
    };
    document.body.classList.add("gg-col-resizing");
    document.addEventListener("pointermove", move, true);
    document.addEventListener("pointerup", up, true);
    document.addEventListener("pointercancel", up, true);
  }

  function selectControl({ value, label, options, onchange, extraClass = "" }) {
    const select = h("select", {
      class: `input sm gg-select ${extraClass}`.trim(), "aria-label": label, value,
      onchange: (event) => onchange(event.target.value),
    }, ...options.map((option) => h("option", {
      value: option.value, selected: option.value === value, title: option.title || "",
    }, option.label)));
    return select;
  }

  function paintToolbar() {
    clear(toolbarHost);
    const repos = data.repos.map((repo) => ({
      value: repo.path, label: repoLabel(repo), title: repo.path,
    }));
    const branches = branchPool().map((name) => ({ value: name, label: name }));
    toolbarHost.append(...[
      h("label", { class: "gg-field" }, h("span", null, t("gitgraph.repo")),
        selectControl({
          value: repoPath, label: t("gitgraph.repo"),
          options: [{ value: "", label: t("gitgraph.all_repos") }, ...repos],
          onchange: (value) => { repoPath = value; branch = ""; selectedKey = ""; paint(); },
        })),
      h("label", { class: "gg-field" }, h("span", null, t("gitgraph.branch")),
        selectControl({
          value: branch, label: t("gitgraph.branch"),
          options: [{ value: "", label: t("gitgraph.all_branches") }, ...branches],
          onchange: (value) => { branch = value; selectedKey = ""; paint(); },
        })),
      h("label", { class: "gg-field gg-limit" }, h("span", null, t("gitgraph.limit")),
        selectControl({
          value: String(limit), label: t("gitgraph.limit"),
          options: LIMITS.map((n) => ({ value: String(n), label: String(n) })),
          onchange: (value) => { limit = Number(value) || 100; refresh(true); },
        })),
      h("span", { class: "gg-spacer" }),
      fullscreen ? null : h("button", {
        class: "icon-btn gg-fs-open-btn", type: "button", title: t("gitgraph.fullscreen_open"),
        "aria-label": t("gitgraph.fullscreen_open"), onclick: openFullscreen,
      }, icon("maximize", "sm")),
      h("button", {
        class: "icon-btn", type: "button", title: t("action.refresh"), "aria-label": t("action.refresh"),
        disabled: loading, onclick: () => refresh(true),
      }, icon("refresh", "sm")),
    ].filter(Boolean));
  }

  function paintStatus(groups) {
    clear(statusHost);
    if (loading) {
      statusHost.appendChild(h("span", { class: "gg-loading" }, h("span", { class: "spinner" }), t("gitgraph.loading")));
      return;
    }
    if (error) return;
    const count = groups.reduce((sum, group) => sum + group.commits.length, 0);
    statusHost.appendChild(h("span", null, t("gitgraph.repo_count", { n: groups.length })));
    statusHost.appendChild(h("span", { class: "gg-sep" }, "·"));
    statusHost.appendChild(h("span", null, t("gitgraph.commits_count", { n: count })));
  }

  function paintBody(groups) {
    clear(bodyHost);
    rowEls = new Map();
    if (error) {
      bodyHost.appendChild(h("div", { class: "gg-empty error" }, icon("alert", "sm"),
        h("div", null, h("b", null, t("gitgraph.error_title")), h("div", null, t("gitgraph.error", { error }))),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => refresh(true) }, t("action.retry"))));
      return;
    }
    if (!loaded) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, h("span", { class: "spinner" }), t("gitgraph.loading")));
      return;
    }
    if (!data.repos.length) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_repos"))));
      return;
    }
    if (!groups.length) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_repo"))));
      return;
    }
    for (const group of groups) bodyHost.appendChild(repoSection(group));
  }

  function paintDetail() {
    clear(detailHost);
    const picked = selectedCommit();
    if (!picked) {
      detailHost.appendChild(h("div", { class: "gg-detail-empty" }, icon("info", "sm"), t("gitgraph.detail.none")));
      return;
    }
    const { repo, commit } = picked;
    const parentList = commit.parents.length
      ? h("span", { class: "gg-parents" }, ...commit.parents.map((hash) => h("code", { title: hash }, hash.slice(0, 12))))
      : h("span", { class: "muted" }, t("gitgraph.detail.no_parents"));
    detailHost.appendChild(h("div", { class: "gg-detail" },
      h("div", { class: "gg-detail-head" },
        h("b", null, t("gitgraph.detail.title")),
        h("span", { class: "gg-detail-repo" }, repoLabel(repo))),
      h("div", { class: "gg-detail-subject" }, commit.subject || t("gitgraph.no_subject")),
      h("dl", { class: "gg-detail-grid" },
        h("dt", null, t("gitgraph.detail.hash")), h("dd", null, h("code", null, commit.hash)),
        h("dt", null, t("gitgraph.detail.parents")), h("dd", null, parentList),
        h("dt", null, t("gitgraph.detail.author")), h("dd", null, commit.author || "—",
          commit.author_email ? h("span", { class: "muted" }, ` <${commit.author_email}>`) : null),
        h("dt", null, t("gitgraph.detail.date")), h("dd", null, fmtDateTime(commit.date)),
        h("dt", null, t("gitgraph.detail.refs")), h("dd", null,
          commit.refs.length ? h("span", { class: "gg-refs" }, ...commit.refs.map(refBadge)) : h("span", { class: "muted" }, "—")))));
  }

  function paint() {
    const groups = viewGroups(data, { repoPath, branch });
    if (selectedKey) {
      const [path, hash] = selectedKey.split("\n");
      const repo = data.repos.find((item) => item.path === path);
      if (!repo || !filterRepoCommits(repo, branch).some((commit) => commit.hash === hash)) selectedKey = "";
    }
    paintToolbar();
    paintStatus(groups);
    paintBody(groups);
    paintDetail();
  }

  function refresh(force = false) {
    if (loading) return Promise.resolve();
    if (loaded && !force) return Promise.resolve();
    loading = true;
    error = "";
    paint();
    return Promise.resolve()
      .then(() => load(limit))
      .then((raw) => {
        data = normalizeGitGraph(raw);
        loaded = true;
        loadedAt = Date.now();
        if (repoPath && !data.repos.some((repo) => repo.path === repoPath)) repoPath = "";
        if (branch && !branchPool().includes(branch)) branch = "";
        if (selectedKey) {
          const [path] = selectedKey.split("\n");
          if (!data.repos.some((repo) => repo.path === path)) selectedKey = "";
        }
      })
      .catch((err) => {
        error = err?.message || String(err);
      })
      .finally(() => {
        loading = false;
        paint();
      });
  }

  function shown() {
    // First show loads; a view shown again later (or after a project switch)
    // refreshes, but a quick tab switch keeps the current answer.
    if (!loaded) return refresh(false);
    if (error || Date.now() - loadedAt > 30_000) return refresh(true);
    return Promise.resolve();
  }

  paint();

  return {
    el: root,
    refresh,
    shown,
    get loaded() { return loaded; },
    get state() { return { repoPath, branch, limit, selected: selectedKey, data }; },
  };
}
