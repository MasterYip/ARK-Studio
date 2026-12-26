// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Inline VS Code–style Commit Detail row for Git Graph (T-1010):
// Renders directly beneath the clicked commit row while continuing every active
// output swimlane vertically through the left graph column so branch rails
// never break.  Provides two-pane metadata (hash copy, clickable parent jump,
// author/committer/date/refs, scrollable full body) + changed files tree/flat
// view with +/- line stats.
import { h, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { GIT_GRAPH_LANE_W, repoDeviceId } from "./git-graph-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";
export const ROW_H = 30;

export function repoLabel(repo) {
  return repo.name && repo.path && repo.name !== repo.path ? repo.name : repo.path;
}

export function deviceLabel(repo) {
  return repo.host_label || repo.host_id || (repo.is_local ? t("gitgraph.device.local") : t("gitgraph.device.remote"));
}

export function sourceLabel(source) {
  const key = `gitgraph.source.${source}`;
  const text = t(key);
  return text === key ? source : text;
}

export function refBadge(ref) {
  const kind = ref.kind === "tag" ? "tag" : (ref.kind === "remote" ? "remote" : "branch");
  const titleKey = kind === "tag" ? "gitgraph.ref.tag" : (kind === "remote" ? "gitgraph.ref.remote" : "gitgraph.ref.branch");
  const ic = kind === "tag" ? "check" : (kind === "remote" ? "monitor" : "git");
  return h("span", {
    class: `gg-ref ${kind}`,
    title: `${t(titleKey)}: ${ref.name}`,
  }, icon(ic, "sm"), h("span", null, ref.name));
}

export function laneSvg(row, laneCount) {
  const gutter = 7;
  const width = gutter * 2 + Math.max(1, laneCount) * GIT_GRAPH_LANE_W;
  const mid = ROW_H / 2;
  const x = (lane) => gutter + lane * GIT_GRAPH_LANE_W + GIT_GRAPH_LANE_W / 2;
  const children = [];
  const stroke = (d, color) => {
    children.push(svgEl("path", {
      class: `gg-lane gg-color-${color}`, d, fill: "none", "stroke-width": "2",
      "stroke-linecap": "round", "shape-rendering": "geometricPrecision",
    }));
  };
  const line = (lane, y1, y2, color) => {
    if (Math.abs(y2 - y1) < 0.5) return;
    stroke(`M${x(lane)} ${y1} L${x(lane)} ${y2}`, color);
  };
  const curve = (from, to, y1, y2, color) => {
    if (from === to) { line(from, y1, y2, color); return; }
    const x1 = x(from), x2 = x(to);
    const bend = Math.max(6, (y2 - y1) * 0.55);
    stroke(`M${x1} ${y1} C${x1} ${y1 + bend} ${x2} ${y2 - bend} ${x2} ${y2}`, color);
  };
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
  const inCurrent = row.circleIndex < row.input.length && row.input[row.circleIndex].id === row.commit.hash;
  if (inCurrent) line(row.circleIndex, 0, mid, row.circleColor);
  const parents = (row.commit.parents || []).filter(Boolean);
  const firstParent = row.parentLanes[0];
  if (firstParent && firstParent.lane >= 0) curve(row.circleIndex, firstParent.lane, mid, ROW_H, row.circleColor);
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

export function buildDeviceSwitcher(group, onSelectDevice) {
  if (group.devices.length > 1) {
    return h("div", {
      class: "gg-device-switch", role: "group", "aria-label": t("gitgraph.device.switch"),
      dataset: { repoKey: group.repoKey },
    }, ...group.devices.map((dev) => {
      const id = repoDeviceId(dev);
      const active = id === group.activeDeviceId;
      const label = deviceLabel(dev);
      return h("button", {
        class: `gg-device-btn${active ? " on" : ""}${dev.ok ? "" : " is-unreachable"}`,
        type: "button",
        "aria-pressed": active ? "true" : "false",
        title: dev.ok ? `${label} · ${dev.path}` : `${label} · ${t("gitgraph.device.unreachable")} · ${dev.path}`,
        dataset: { deviceId: id, reachable: dev.ok ? "1" : "0" },
        onclick: () => { if (!active) onSelectDevice?.(id); },
      },
        h("span", { class: `gg-device-dot ${dev.ok ? "ok" : "off"}`, "aria-hidden": "true" }),
        h("span", null, label));
    }));
  }
  const dev = group.repo;
  if (!dev.host_label && !dev.host_id) return null;
  return h("span", {
    class: `gg-device-pill${dev.ok ? "" : " is-unreachable"}`,
    title: dev.ok ? deviceLabel(dev) : `${deviceLabel(dev)} · ${t("gitgraph.device.unreachable")}`,
  },
    h("span", { class: `gg-device-dot ${dev.ok ? "ok" : "off"}`, "aria-hidden": "true" }),
    h("span", null, deviceLabel(dev)));
}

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

/**
 * CSS background gradients for the detail row's left graph cell so vertical
 * swimlane continuation rails span 100% of the table row height seamlessly in
 * every browser (including WKWebView/Safari where `<svg height="100%">` inside
 * a table cell collapses to its viewBox height).
 */
export function continuationRailStyle(row, laneCount, laneW = GIT_GRAPH_LANE_W) {
  const gutter = 7;
  const cellPadLeft = 8;
  const output = row?.output || [];
  if (!output.length) return {};
  const images = [];
  const positions = [];
  const sizes = [];
  for (let lane = 0; lane < output.length; lane += 1) {
    const color = `var(--gg-lane-c${output[lane].color}, var(--accent, #3b82f6))`;
    const xCenter = cellPadLeft + gutter + lane * laneW + laneW / 2;
    images.push(`linear-gradient(${color}, ${color})`);
    positions.push(`${xCenter - 1}px 0`);
    sizes.push("2px 100%");
  }
  return {
    backgroundImage: images.join(", "),
    backgroundPosition: positions.join(", "),
    backgroundSize: sizes.join(", "),
    backgroundRepeat: "no-repeat",
  };
}

/**
 * Vertically stretchable swimlane continuation SVG placed inside the inline
 * detail row's left graph cell.  Draws vertical rails for every output lane of
 * `row` at identical X coordinates to the commit row above and next row below.
 */
export function continuationLaneSvg(row, laneCount, laneW = GIT_GRAPH_LANE_W) {
  const gutter = 7;
  const width = gutter * 2 + Math.max(1, laneCount) * laneW;
  const x = (lane) => gutter + lane * laneW + laneW / 2;
  const rails = (row?.output || []).map((node, lane) => svgEl("line", {
    class: `gg-lane gg-color-${node.color}`,
    x1: x(lane), y1: 0, x2: x(lane), y2: 10,
    "stroke-width": "2",
    "vector-effect": "non-scaling-stroke",
  }));
  return svgEl("svg", {
    class: "gg-graph gg-graph-cont",
    width,
    height: "100%",
    viewBox: `0 0 ${width} 10`,
    preserveAspectRatio: "none",
    style: { width: `${width}px`, height: "100%" },
    "aria-hidden": "true",
    focusable: "false",
  }, ...rails);
}

function groupFilesByDir(files) {
  const groups = new Map();
  for (const file of files || []) {
    const slash = file.path.lastIndexOf("/");
    const dir = slash >= 0 ? file.path.slice(0, slash) : "";
    const base = slash >= 0 ? file.path.slice(slash + 1) : file.path;
    if (!groups.has(dir)) groups.set(dir, []);
    groups.get(dir).push({ ...file, dir, base });
  }
  return [...groups.entries()].sort((a, b) => a[0].localeCompare(b[0]));
}

function fileStatsEl(file) {
  if (file.binary) return h("span", { class: "gg-file-stat binary" }, t("gitgraph.detail.binary"));
  return h("span", { class: "gg-file-stat" },
    h("span", { class: "add" }, `+${file.additions}`),
    h("span", { class: "sep" }, "|"),
    h("span", { class: "del" }, `-${file.deletions}`));
}

function fileItemRow(file, { showDir = false, onOpen = null } = {}) {
  const st = String(file.status || "M").toUpperCase();
  const label = showDir ? file.path : (file.base || file.path);
  const renameTip = file.old_path ? `${file.old_path} → ${file.path}` : file.path;
  const openHint = `${renameTip} — ${t("gitgraph.diff.open_hint")}`;
  return h("button", {
    class: "gg-file-row gg-file-btn",
    type: "button",
    title: openHint,
    "aria-label": openHint,
    dataset: { fileStatus: st, filePath: file.path },
    onclick: (ev) => { ev?.stopPropagation?.(); onOpen?.(); },
  },
    h("span", { class: `gg-file-status st-${st.toLowerCase()}` }, st),
    h("span", { class: "gg-file-name" }, label),
    fileStatsEl(file));
}

function renderFilesPane(detailState, { treeMode, onToggleTree, onClose, onOpenFile }) {
  const detail = detailState?.data || null;
  const files = detail?.files || [];
  const stats = detail?.stats || null;
  const headSummary = stats
    ? h("span", { class: "gg-files-summary" },
      t("gitgraph.detail.files_summary", { n: stats.files }),
      h("span", { class: "gg-file-stat" },
        h("span", { class: "add" }, `+${stats.additions}`),
        h("span", { class: "sep" }, "|"),
        h("span", { class: "del" }, `-${stats.deletions}`)))
    : h("span", { class: "gg-files-summary" }, t("gitgraph.detail.files"));

  const controls = h("div", { class: "gg-detail-controls" },
    h("button", {
      class: `icon-btn xs gg-tree-toggle${treeMode ? " on" : ""}`,
      type: "button",
      title: treeMode ? t("gitgraph.detail.view_flat") : t("gitgraph.detail.view_tree"),
      "aria-label": treeMode ? t("gitgraph.detail.view_flat") : t("gitgraph.detail.view_tree"),
      "aria-pressed": treeMode ? "true" : "false",
      onclick: (ev) => { ev?.stopPropagation?.(); onToggleTree?.(); },
    }, icon(treeMode ? "list" : "folder", "sm")),
    h("button", {
      class: "icon-btn xs gg-detail-close",
      type: "button",
      title: t("action.close"),
      "aria-label": t("action.close"),
      onclick: (ev) => { ev?.stopPropagation?.(); onClose?.(); },
    }, icon("x", "sm")));

  let listContent = null;
  if (detailState?.loading) {
    listContent = h("div", { class: "gg-files-state" }, h("span", { class: "spinner" }), t("gitgraph.detail.loading_files"));
  } else if (detailState?.error) {
    listContent = h("div", { class: "gg-files-state error" }, icon("alert", "sm"), detailState.error);
  } else if (!files.length) {
    listContent = h("div", { class: "gg-files-state muted" }, t("gitgraph.detail.no_files"));
  } else if (treeMode) {
    listContent = h("div", { class: "gg-files-tree" },
      ...groupFilesByDir(files).map(([dir, items]) => h("div", { class: "gg-file-group" },
        dir ? h("div", { class: "gg-file-dir", title: dir }, icon("folder", "sm"), h("span", null, dir.replace(/\//g, " / "))) : null,
        ...items.map((item) => fileItemRow(item, { showDir: false, onOpen: () => onOpenFile?.(item, files) })))),
      stats?.truncated ? h("div", { class: "gg-files-state muted" }, t("gitgraph.detail.files_truncated")) : null);
  } else {
    listContent = h("div", { class: "gg-files-flat" },
      ...files.map((item) => fileItemRow(item, { showDir: true, onOpen: () => onOpenFile?.(item, files) })),
      stats?.truncated ? h("div", { class: "gg-files-state muted" }, t("gitgraph.detail.files_truncated")) : null);
  }

  return h("div", { class: "gg-detail-files" },
    h("div", { class: "gg-detail-files-head" }, headSummary, controls),
    listContent);
}

/** Build the VS Code–style inline commit detail `<tr>` inserted below a commit row. */
export function buildInlineDetailRow({
  repo,
  row,
  laneCount,
  colSpan,
  detailState = null,
  loadedHashes = null,
  treeMode = true,
  refBadge = null,
  onClose = null,
  onJumpParent = null,
  onCopyHash = null,
  onToggleTree = null,
  onOpenFileDiff = null,
}) {
  const commit = row.commit;
  const detail = detailState?.data || null;
  const committer = detail?.committer || commit.committer || "";
  const committerEmail = detail?.committer_email || commit.committer_email || "";
  const body = detail?.body || "";

  const parentEls = commit.parents.length
    ? h("span", { class: "gg-parents" }, ...commit.parents.map((hash) => {
      const inList = !loadedHashes || loadedHashes.has(hash);
      return h("button", {
        class: `gg-parent-link${inList ? "" : " is-outside"}`,
        type: "button",
        dataset: { parentHash: hash },
        title: inList ? t("gitgraph.detail.jump_parent", { hash: hash.slice(0, 12) }) : t("gitgraph.detail.parent_outside"),
        onclick: (ev) => { ev?.stopPropagation?.(); onJumpParent?.(hash); },
      }, hash);
    }))
    : h("span", { class: "muted" }, t("gitgraph.detail.no_parents"));

  const hashCopyBtn = h("button", {
    class: "icon-btn xs gg-copy-hash",
    type: "button",
    title: t("gitgraph.detail.copy_hash"),
    "aria-label": t("gitgraph.detail.copy_hash"),
    onclick: (ev) => { ev?.stopPropagation?.(); onCopyHash?.(commit.hash, ev.currentTarget); },
  }, icon("copy", "sm"));

  const metaPane = h("div", { class: "gg-detail-meta" },
    h("dl", { class: "gg-detail-grid" },
      h("dt", null, t("gitgraph.detail.hash")),
      h("dd", { class: "gg-detail-hash-dd" }, h("code", { class: "gg-detail-hash" }, commit.hash), hashCopyBtn),
      h("dt", null, t("gitgraph.detail.parents")),
      h("dd", null, parentEls),
      h("dt", null, t("gitgraph.detail.author")),
      h("dd", null, commit.author || "—", commit.author_email ? h("span", { class: "muted" }, ` <${commit.author_email}>`) : null),
      committer ? h("dt", null, t("gitgraph.detail.committer")) : null,
      committer ? h("dd", null, committer, committerEmail ? h("span", { class: "muted" }, ` <${committerEmail}>`) : null) : null,
      h("dt", null, t("gitgraph.detail.date")),
      h("dd", null, fmtDateTime(commit.date)),
      commit.refs?.length && refBadge ? h("dt", null, t("gitgraph.detail.refs")) : null,
      commit.refs?.length && refBadge ? h("dd", null, h("span", { class: "gg-refs" }, ...commit.refs.map(refBadge))) : null),
    h("div", { class: "gg-detail-message" },
      h("div", { class: "gg-detail-subject" }, commit.subject || t("gitgraph.no_subject")),
      body ? h("pre", { class: "gg-detail-body" }, body) : null));

  const filesPane = renderFilesPane(detailState, {
    treeMode,
    onToggleTree,
    onClose,
    onOpenFile: (file, allFiles) => onOpenFileDiff?.(repo, commit, file, allFiles),
  });

  return h("tr", {
    class: "gg-detail-row",
    role: "row",
    dataset: { detailFor: commit.hash, repo: repo.path },
  },
    h("td", {
      class: "gg-graph-cell gg-detail-graph-cell",
      role: "gridcell",
      style: continuationRailStyle(row, laneCount),
    }, continuationLaneSvg(row, laneCount)),
    h("td", { class: "gg-detail-cell", colspan: String(Math.max(1, colSpan)), role: "gridcell" },
      h("div", { class: "gg-detail-card" }, metaPane, filesPane)));
}
