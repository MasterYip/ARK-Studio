// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// VS Code–style Unified / Split Diff Viewer modal for Git Graph (T-1018).
// Opens when clicking any changed file inside an expanded commit detail row,
// supports Split / Unified mode toggle (remembered in localStorage), Prev/Next
// file stepping within the commit, Esc & backdrop close, and graceful states
// for binary, empty, rename-only, truncated, loading and error responses.
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { buildSplitDiffRows, normalizeCommitFileDiff } from "./git-graph-model.js";

const DIFF_MODE_KEY = "ark.gitgraph.diffMode.v1";
const NARROW_BREAKPOINT = 760;

function loadDiffMode(initial) {
  if (initial === "split" || initial === "unified") return initial;
  try {
    const saved = globalThis.localStorage?.getItem(DIFF_MODE_KEY);
    if (saved === "split" || saved === "unified") return saved;
  } catch { /* storage disabled */ }
  return "split";
}

function saveDiffMode(mode) {
  try {
    globalThis.localStorage?.setItem(DIFF_MODE_KEY, mode);
  } catch { /* storage disabled */ }
}

function isNarrowViewport() {
  try {
    const w = Number(globalThis.window?.innerWidth) || 0;
    return w > 0 && w < NARROW_BREAKPOINT;
  } catch {
    return false;
  }
}

function fileKeyOf(repoPath, hash, file) {
  return `${repoPath}\n${hash}\n${file?.path || ""}\n${file?.old_path || ""}`;
}

function statusOf(file, diff) {
  return String(diff?.status || file?.status || "M").trim().toUpperCase().slice(0, 1) || "M";
}

function renderUnifiedTable(diff) {
  const tbody = h("tbody");
  for (const hunk of diff.hunks) {
    tbody.appendChild(h("tr", { class: "gg-diff-hunk-row" },
      h("td", { class: "gg-diff-hunk-cell", colspan: "4" }, hunk.header || "@@")));
    for (const line of hunk.lines) {
      const cls = line.type === "add" ? "is-add"
        : (line.type === "del" ? "is-del" : (line.type === "no_newline" ? "is-no-newline" : "is-context"));
      const sign = line.type === "add" ? "+" : (line.type === "del" ? "-" : (line.type === "no_newline" ? "\\" : " "));
      const text = line.type === "no_newline" ? (line.text || t("gitgraph.diff.no_newline")) : line.text;
      tbody.appendChild(h("tr", { class: `gg-diff-line ${cls}`, dataset: { lineType: line.type } },
        h("td", { class: "gg-diff-ln old", "aria-hidden": "true" }, line.old_line > 0 ? String(line.old_line) : ""),
        h("td", { class: "gg-diff-ln new", "aria-hidden": "true" }, line.new_line > 0 ? String(line.new_line) : ""),
        h("td", { class: "gg-diff-sign", "aria-hidden": "true" }, sign),
        h("td", { class: "gg-diff-code" }, text)));
    }
  }
  return h("div", { class: "gg-diff-unified", dataset: { diffLayout: "unified" } },
    h("table", { class: "gg-diff-table is-unified" }, tbody));
}

function splitCellRow(cell) {
  if (!cell) {
    return h("div", { class: "gg-diff-srow is-empty", dataset: { lineType: "empty" } },
      h("span", { class: "gg-diff-sln", "aria-hidden": "true" }, ""),
      h("span", { class: "gg-diff-ssign", "aria-hidden": "true" }, ""),
      h("span", { class: "gg-diff-scode" }, ""));
  }
  const cls = cell.type === "add" ? "is-add"
    : (cell.type === "del" ? "is-del" : (cell.type === "no_newline" ? "is-no-newline" : "is-context"));
  const sign = cell.type === "add" ? "+" : (cell.type === "del" ? "-" : (cell.type === "no_newline" ? "\\" : " "));
  const text = cell.type === "no_newline" ? (cell.text || t("gitgraph.diff.no_newline")) : cell.text;
  return h("div", { class: `gg-diff-srow ${cls}`, dataset: { lineType: cell.type } },
    h("span", { class: "gg-diff-sln", "aria-hidden": "true" }, cell.line > 0 ? String(cell.line) : ""),
    h("span", { class: "gg-diff-ssign", "aria-hidden": "true" }, sign),
    h("span", { class: "gg-diff-scode" }, text));
}

function renderSplitPanes(diff) {
  const rows = buildSplitDiffRows(diff.hunks);
  const leftRows = [];
  const rightRows = [];
  for (const row of rows) {
    if (row.kind === "hunk") {
      leftRows.push(h("div", { class: "gg-diff-shunk" }, row.header || "@@"));
      rightRows.push(h("div", { class: "gg-diff-shunk is-mirror", "aria-hidden": "true" }, "\u00a0"));
    } else {
      leftRows.push(splitCellRow(row.left));
      rightRows.push(splitCellRow(row.right));
    }
  }
  return h("div", { class: "gg-diff-split", dataset: { diffLayout: "split" } },
    h("div", { class: "gg-diff-pane is-left", "aria-label": t("gitgraph.diff.old_side") },
      h("div", { class: "gg-diff-pane-inner" }, ...leftRows)),
    h("div", { class: "gg-diff-pane is-right", "aria-label": t("gitgraph.diff.new_side") },
      h("div", { class: "gg-diff-pane-inner" }, ...rightRows)));
}

/**
 * Open a modal previewing the unified or side-by-side split diff for a changed
 * file in a commit, with Prev/Next navigation across `files`.
 */
export function openGitGraphDiffModal({
  repo,
  commit,
  file,
  files = [],
  fetchDiff = null,
  initialMode = "",
  onClose = null,
} = {}) {
  if (typeof document === "undefined" || !document.body || !repo || !commit || !file) return null;

  const list = Array.isArray(files) && files.length ? files.slice() : [file];
  let currentIndex = list.findIndex((f) => f.path === file.path && (f.old_path || "") === (file.old_path || ""));
  if (currentIndex < 0) currentIndex = 0;

  let mode = loadDiffMode(initialMode);
  if (!initialMode && mode === "split" && isNarrowViewport()) mode = "unified";

  const cache = new Map();
  let closed = false;
  let reqSeq = 0;

  const loadDiff = fetchDiff || ((path, hash, fPath, oldPath) => (
    typeof api.gitGraphDiff === "function" ? api.gitGraphDiff(path, hash, fPath, oldPath) : Promise.resolve(null)
  ));

  const previousFocus = document.activeElement;
  const headHost = h("div", { class: "gg-diff-head" });
  const bodyHost = h("div", { class: "gg-diff-body" });
  const dialog = h("div", {
    class: "gg-diff-dialog",
    role: "dialog",
    "aria-modal": "true",
    "aria-label": t("gitgraph.diff.title"),
  }, headHost, bodyHost);

  const overlay = h("div", {
    class: "gg-diff-overlay",
    role: "presentation",
    dataset: { ggDiffModal: "1" },
    onclick: (ev) => { if (ev.target === overlay) close(); },
  }, dialog);

  function currentFile() {
    return list[currentIndex] || file;
  }

  function close() {
    if (closed) return;
    closed = true;
    document.removeEventListener("keydown", onKeydown, true);
    overlay.remove?.();
    if (!overlay.remove && overlay.parentNode) overlay.parentNode.removeChild?.(overlay);
    if (Array.isArray(document.body.children)) {
      const idx = document.body.children.indexOf(overlay);
      if (idx >= 0) document.body.children.splice(idx, 1);
    }
    document.body.classList?.remove?.("gg-diff-open");
    previousFocus?.focus?.();
    onClose?.();
  }

  function onKeydown(ev) {
    if (ev.key === "Escape") {
      ev.preventDefault();
      ev.stopPropagation?.();
      close();
    }
  }

  function setMode(nextMode) {
    if (nextMode !== "split" && nextMode !== "unified") return;
    if (mode === nextMode) return;
    mode = nextMode;
    saveDiffMode(mode);
    paint();
  }

  function openIndex(idx) {
    if (idx < 0 || idx >= list.length || idx === currentIndex) return;
    currentIndex = idx;
    ensureCurrentDiff();
    paint();
  }

  function ensureCurrentDiff(force = false) {
    const f = currentFile();
    const key = fileKeyOf(repo.path, commit.hash, f);
    const existing = cache.get(key);
    if (!force && existing && (existing.loading || existing.data)) return;
    const seq = ++reqSeq;
    cache.set(key, { loading: true, data: null, error: "" });
    Promise.resolve()
      .then(() => loadDiff(repo.path, commit.hash, f.path, f.old_path || ""))
      .then((raw) => {
        const normalized = normalizeCommitFileDiff(raw);
        cache.set(key, { loading: false, data: normalized, error: "" });
      })
      .catch((err) => {
        cache.set(key, { loading: false, data: null, error: err?.message || String(err) });
      })
      .finally(() => {
        if (!closed && seq === reqSeq && key === fileKeyOf(repo.path, commit.hash, currentFile())) paint();
      });
  }

  function paintHead(entry) {
    clear(headHost);
    const f = currentFile();
    const diff = entry?.data || null;
    const st = statusOf(f, diff);
    const oldPath = diff?.old_path || f.old_path || "";
    const curPath = diff?.path || f.path || "";
    const pathText = oldPath && oldPath !== curPath ? `${oldPath} → ${curPath}` : curPath;
    const isBinary = Boolean(diff ? diff.binary : f.binary);
    const additions = diff ? diff.additions : (Number(f.additions) || 0);
    const deletions = diff ? diff.deletions : (Number(f.deletions) || 0);

    const fileMeta = h("div", { class: "gg-diff-title" },
      h("span", { class: `gg-file-status st-${st.toLowerCase()}`, dataset: { diffStatus: st } }, st),
      h("span", { class: "gg-diff-path", title: pathText }, pathText),
      h("code", { class: "gg-diff-commit", title: commit.hash }, commit.short || commit.hash.slice(0, 12)),
      isBinary
        ? h("span", { class: "gg-file-stat binary" }, t("gitgraph.detail.binary"))
        : h("span", { class: "gg-file-stat" },
          h("span", { class: "add" }, `+${additions}`),
          h("span", { class: "sep" }, "|"),
          h("span", { class: "del" }, `-${deletions}`)));

    const nav = list.length > 1
      ? h("div", { class: "gg-diff-nav", role: "group" },
        h("button", {
          class: "icon-btn xs gg-diff-prev",
          type: "button",
          disabled: currentIndex <= 0,
          title: t("gitgraph.diff.prev_file"),
          "aria-label": t("gitgraph.diff.prev_file"),
          onclick: () => openIndex(currentIndex - 1),
        }, icon("chevronLeft", "sm")),
        h("span", { class: "gg-diff-counter" },
          t("gitgraph.diff.file_counter", { index: currentIndex + 1, total: list.length })),
        h("button", {
          class: "icon-btn xs gg-diff-next",
          type: "button",
          disabled: currentIndex >= list.length - 1,
          title: t("gitgraph.diff.next_file"),
          "aria-label": t("gitgraph.diff.next_file"),
          onclick: () => openIndex(currentIndex + 1),
        }, icon("chevronRight", "sm")))
      : null;

    const modeSwitch = h("div", {
      class: "gg-diff-mode-switch",
      role: "group",
      "aria-label": t("gitgraph.diff.mode_group"),
    },
      h("button", {
        class: `gg-diff-mode-btn${mode === "split" ? " on" : ""}`,
        type: "button",
        "aria-pressed": mode === "split" ? "true" : "false",
        dataset: { diffMode: "split" },
        onclick: () => setMode("split"),
      }, icon("columns", "sm"), h("span", null, t("gitgraph.diff.mode_split"))),
      h("button", {
        class: `gg-diff-mode-btn${mode === "unified" ? " on" : ""}`,
        type: "button",
        "aria-pressed": mode === "unified" ? "true" : "false",
        dataset: { diffMode: "unified" },
        onclick: () => setMode("unified"),
      }, icon("list", "sm"), h("span", null, t("gitgraph.diff.mode_unified"))));

    const closeBtn = h("button", {
      class: "icon-btn xs gg-diff-close",
      type: "button",
      title: t("gitgraph.diff.close"),
      "aria-label": t("gitgraph.diff.close"),
      onclick: close,
    }, icon("x", "sm"));

    headHost.append(fileMeta, h("div", { class: "gg-diff-actions" }, nav, modeSwitch, closeBtn));
  }

  function paintBody(entry) {
    clear(bodyHost);
    const f = currentFile();
    if (!entry || entry.loading) {
      bodyHost.appendChild(h("div", { class: "gg-diff-state" },
        h("span", { class: "spinner" }),
        h("span", null, t("gitgraph.diff.loading"))));
      return;
    }
    if (entry.error) {
      bodyHost.appendChild(h("div", { class: "gg-diff-state is-error" },
        icon("alert", "sm"),
        h("span", null, t("gitgraph.diff.error", { error: entry.error })),
        h("button", {
          class: "btn sm ghost",
          type: "button",
          onclick: () => { ensureCurrentDiff(true); paint(); },
        }, t("action.retry"))));
      return;
    }
    const diff = entry.data;
    if (!diff) {
      bodyHost.appendChild(h("div", { class: "gg-diff-state" },
        icon("file", "sm"),
        h("span", null, t("gitgraph.diff.empty"))));
      return;
    }
    if (diff.binary) {
      bodyHost.appendChild(h("div", { class: "gg-diff-state is-binary", dataset: { diffBinary: "1" } },
        icon("file", "sm"),
        h("span", null, t("gitgraph.diff.binary_notice"))));
      return;
    }
    if (diff.truncated) {
      bodyHost.appendChild(h("div", { class: "gg-diff-banner is-warn", dataset: { diffTruncated: "1" } },
        icon("alert", "sm"),
        h("span", null, t("gitgraph.diff.truncated"))));
    }
    if (!diff.hunks.length) {
      const msgKey = statusOf(f, diff) === "R" ? "gitgraph.diff.rename_no_changes" : "gitgraph.diff.empty";
      bodyHost.appendChild(h("div", { class: "gg-diff-state" },
        icon("file", "sm"),
        h("span", null, t(msgKey))));
      return;
    }
    bodyHost.appendChild(mode === "split" ? renderSplitPanes(diff) : renderUnifiedTable(diff));
  }

  function paint() {
    const key = fileKeyOf(repo.path, commit.hash, currentFile());
    const entry = cache.get(key) || null;
    paintHead(entry);
    paintBody(entry);
  }

  document.addEventListener("keydown", onKeydown, true);
  document.body.appendChild(overlay);
  document.body.classList?.add?.("gg-diff-open");
  ensureCurrentDiff();
  paint();
  headHost.querySelector?.(".gg-diff-close")?.focus?.();

  return {
    overlay,
    close,
    setMode,
    openIndex,
    get state() {
      return {
        closed,
        mode,
        index: currentIndex,
        total: list.length,
        file: currentFile(),
      };
    },
  };
}
