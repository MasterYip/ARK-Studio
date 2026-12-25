// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home as the message center: everything that waits for the person in the
// open project, in one panel, by research line (default) or by kind.
// Five kinds, each with its chip and its actions in place:
//   决策 decisions        options or free text, Decide (needs-ui.js inlineComposer)
//   验收 reviews          the review note, Accept / Send back
//   分配给我 assigned     units others assigned to the person: Open / Clear
//   回复 replies          replies to the person's comments and "@name"
//                         mentions, one line each, Open / Reply / Mark read
//                         (needs-ui.js replyRow)
//   Agent sessions        finished, failed or asking for approval: the last
//                         exchange, Continue / Approve (board-ui.js messageCard)
// Needs you's filters (type / 种类 / assignee / line) apply too.
// The line tree, its fold keys, unseen dots and grey / orange bubbles are
// Needs you's (needs-ui.js lineTreeSections).  Lists grow with the page and
// fold behind "Show more" (no inner scroll).  Keys: j / k move between
// items, Enter opens, Ctrl+Enter submits the note being written.
// Pure parts: home-center-model.js.  Switch: home-flags.js.
import { h, relativeTime, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { simpleFeedOptions, simpleModeActive } from "./simple-mode-ui.js";
import { icon } from "./icons.js";
import { apiFor } from "./api.js";
import { agentNameEl, toast, tWho } from "./components.js";
import { appendFoldedLazy } from "./show-more.js";
import { SESSION_NOTICES } from "./session-notices.js";
import { displayName } from "./users.js";
import { openContextMenu } from "./context-menu.js";
import { renameSessionItem } from "./rename-dialogs.js";
import { canCap } from "./capabilities.js";
import {
  bulkAcceptDialog, branchesData, lineFoldBar, lineTreeSections, needsEntryCard, needsNewKeys,
  needsFilterBar, needsFilterFor, needsProjectKey, saveNeedsFilter, closeNeedsFilters,
  refreshAssigned, refreshBranches, refreshNeedsNew, registerLineTree, replyRow, watchNeedsSeen, REVIEW_SEEN, markNoticesRead,
} from "./needs-ui.js";
import { withKeptNotices } from "./assistant-notices-model.js";
import { sharedAutoApprovalTracker, AUTO_APPROVAL_CHANGED } from "./auto-approval-ui.js";
import {
  cardKeys, cardUnseen, countBubble, groupNeeds, groupNeedsTree, lineLabel, treeItems, needsFacets, needsFacetValues,
  needsFilterActive, normalizeNeedsFilter,
} from "./needs-model.js";
import {
  CENTER_KINDS, centerEntries, entryCounts, filterByNeedsFilter, filterEntries, groupEntriesByKind, normalizeKind, normalizeMode, sortEntries,
  stepIndex, unitLinesIndex,
} from "./home-center-model.js";
import { createBookmarksPanelController } from "./feed/feed-bookmarks-view.js";
import { createHistoryPanelController } from "./feed/feed-history-view.js";

const panelUtilityTab = new Map(); // panelKey -> "" | "bookmarks" | "history"

const KIND_ICON = { decision: "target", review: "check", assigned: "user", reply: "reply", session: "cpu" };
const PREFS = "ark.homeCenter";
const LINE_FOLD_AT = 4;  // items per line before "Show more" (as Needs you)
const KIND_FOLD_AT = 8;  // items per kind before "Show more"
const SESSION_TTL = 30000;

function loadPrefs() {
  try {
    const p = JSON.parse(localStorage.getItem(PREFS) || "{}");
    return { kind: normalizeKind(p.kind), mode: normalizeMode(p.mode) };
  } catch { return { kind: "all", mode: "line" }; }
}
function savePrefs(p) { try { localStorage.setItem(PREFS, JSON.stringify(p)); } catch { /* storage unavailable */ } }

// ------------------------------------------------------------ sessions
// The person's waiting sessions of this project come from the message
// board endpoint (GET /api/me/board?project=), cached per project.
// Registered by board-ui.js so home-center.js does not import board-ui.js in a cycle.
let boardAdapter = null;
export function registerBoardSessionAdapter(adapter) {
  boardAdapter = adapter || null;
}

const sessionLoads = new Map(); // project -> { at, promise }

function boardSessions(ctx) {
  const project = ctx.S.project?.id || "";
  if (!project) return { items: [], loading: false };
  const data = boardAdapter?.cachedBoard?.(project) || null;
  const last = sessionLoads.get(project);
  if (!last || (Date.now() - last.at > SESSION_TTL && !last.promise)) {
    const entry = { at: Date.now(), promise: null };
    entry.promise = (boardAdapter?.loadBoard?.(project, { fresh: Boolean(last) }) || Promise.resolve(null))
      .then(() => { if (ctx.S.project?.id === project) redraw(ctx); })
      .catch(() => { /* older server or signed out: no sessions */ })
      .finally(() => { entry.promise = null; });
    sessionLoads.set(project, entry);
  }
  const p = (data?.projects || []).find((x) => x.id === project);
  return { items: p?.groups?.session || [], loading: !data };
}

/** Forget the cached sessions (after an action) and load them again. */
function reloadSessions(ctx) {
  sessionLoads.delete(ctx.S.project?.id || "");
  boardSessions(ctx);
}

// Waiting sessions (an agent asking the person) change with the session
// notices: reload them when the notices move.
addEventListener(SESSION_NOTICES, () => {
  for (const { ctx } of panels.values()) if (panelOf(ctx)) reloadSessions(ctx);
});

// ------------------------------------------------------------ lines
// Replies, assignments and sessions are about a unit; they sit under its
// lines.  Known from Needs you and the loaded units; others are asked once
// (GET /api/units/<uid>) and the panel redraws when they arrive.
const unitLines = new Map(); // project|uid -> lines (asked: null while pending)

function linesIndex(ctx, entriesUids) {
  const project = ctx.S.project?.id || "";
  const out = unitLinesIndex(ctx.S.units || []);
  for (const item of ctx.S.needsYou || []) if (item?.uid && Array.isArray(item.branches) && item.branches.length) out.set(item.uid, item.branches);
  const missing = [];
  for (const uid of entriesUids) {
    if (!uid || out.has(uid)) continue;
    const key = `${project}|${uid}`;
    if (unitLines.has(key)) { if (unitLines.get(key)) out.set(uid, unitLines.get(key)); continue; }
    unitLines.set(key, null);
    missing.push(uid);
  }
  if (missing.length) {
    Promise.all(missing.map((uid) => apiFor(ctx).unit(uid).then((data) => {
      const lines = unitLinesIndex([data?.unit || {}]).get(uid) || [];
      unitLines.set(`${project}|${uid}`, lines);
      return lines.length;
    }).catch(() => 0))).then((found) => { if (found.some(Boolean) && ctx.S.project?.id === project) redraw(ctx); });
  }
  return out;
}

// ------------------------------------------------------------ panel
// One panel per project on screen: Home shows the open project's, the
// board across projects (board-ui.js globalBoard) one per project, each
// with its own ctx (ctx.api for the project's requests).
const panels = new Map(); // project key -> { ctx, opts }
const panelPrefs = new Map(); // project key -> { kind, mode } (multi-project #/myboard isolation)
const panelOrder = new Map(); // project key -> Map<entryKey, rankIndex> (stabilizes order during in-place redraws)
let consumedReviewKindHash = "";

/** Clears pinned order for a project (called on page entry or explicit refresh). */
export function resetPanelOrder(projectKey = "") {
  if (projectKey) panelOrder.delete(projectKey);
  else panelOrder.clear();
}

function stabilizePanelEntries(panelKey, sorted, preserveOrder) {
  if (!preserveOrder || !panelOrder.has(panelKey)) {
    panelOrder.set(panelKey, new Map(sorted.map((e, i) => [e.key, i])));
    return sorted;
  }
  const order = panelOrder.get(panelKey);
  for (const e of sorted) {
    if (!order.has(e.key)) order.set(e.key, order.size);
  }
  return sorted.slice().sort((a, b) => (order.get(a.key) ?? 0) - (order.get(b.key) ?? 0));
}

function hashReviewKind() {
  try {
    const hash = String(location.hash || "");
    const q = hash.split("?")[1] || "";
    const k = new URLSearchParams(q).get("kind");
    return k ? { hash, kind: normalizeKind(k) } : null;
  } catch { return null; }
}

function panelOf(ctx) {
  const key = needsProjectKey(ctx);
  return document.querySelector(`.hc-panel[data-hc-project="${CSS.escape(key)}"]`);
}

/** Redraws the project's panel on screen in place (keeps the focused item). */
export function redraw(ctx) {
  if (!ctx) return;
  const panel = panelOf(ctx);
  if (!panel) return;
  const focusKey = panel.contains(document.activeElement) ? document.activeElement?.closest?.(".hc-item")?.dataset.key || "" : "";
  const savedOpts = panels.get(needsProjectKey(ctx))?.opts || {};
  const next = homeCenterPanel(ctx, { ...savedOpts, _preserveOrder: true });
  panel.replaceWith(next);
  if (focusKey) next.querySelector(`.hc-item[data-key="${CSS.escape(focusKey)}"]`)?.focus({ preventScroll: true });
}

/** Redraws every panel on screen (a kind or layout choice applies to all). */
function redrawAll() {
  for (const { ctx } of panels.values()) redraw(ctx);
}

/**
 * The message center panel.  opts.lead: rows that lead the list (the
 * setup confirmation, failed scheduled tasks), built by the caller.
 * Research › Review shows the same panel with a checkbox per decision and
 * review: opts.select `{ has(uid), onChange(uids, on) }`, opts.barLead(items)
 * and opts.afterTools(items) (select all, the bulk bar; `items`: the
 * decisions and reviews shown, then the notices shown as `{ uid: key,
 * kind: "notice", notice: "reply" | "assigned" }`), opts.headExtra(items,
 * head) (a line's box, the same items of the line)
 * and opts.inReview (no link to the Review page).
 */
export function homeCenterPanel(ctx, opts = {}) {
  const panelKey = needsProjectKey(ctx);
  // Keep current page session's pinned order across unread->read clicks and layout switches;
  // re-order only when resetPanelOrder() ran on page entry/refresh or _resetOrder is passed.
  const preserveOrder = opts._resetOrder ? false : (Boolean(opts._preserveOrder) || panelOrder.has(panelKey));
  const { _preserveOrder, _resetOrder, ...storedOpts } = opts;
  panels.set(panelKey, { ctx, opts: storedOpts });
  liveRows = new Set();
  rowProject = panelKey;
  rowSelect = opts.select || null;
  const S = ctx.S;
  const isMultiProject = Boolean(ctx?.base);
  const prefs = isMultiProject
    ? (panelPrefs.get(panelKey) || (() => { const init = loadPrefs(); panelPrefs.set(panelKey, init); return init; })())
    : loadPrefs();
  if (opts.inReview && !isMultiProject) {
    const hk = hashReviewKind();
    if (hk && hk.hash !== consumedReviewKindHash) {
      consumedReviewKindHash = hk.hash;
      prefs.kind = hk.kind;
      savePrefs(prefs);
    }
  }
  const fresh = needsNewKeys(ctx);
  if (!fresh) refreshNeedsNew(ctx);
  const aaPid = S.project?.id || "";
  if (aaPid) {
    sharedAutoApprovalTracker.refresh([aaPid]).then((changed) => {
      if (changed) redraw(ctx);
    }).catch(() => {});
  }
  if (!homeCenterPanel._aaBound && typeof document !== "undefined") {
    homeCenterPanel._aaBound = true;
    document.addEventListener(AUTO_APPROVAL_CHANGED, (ev) => {
      const pid = String(ev?.detail?.project || "");
      const targets = pid ? [pid] : [...new Set([...panels.values()].map((p) => p?.ctx?.S?.project?.id).filter(Boolean))];
      if (!targets.length) return;
      sharedAutoApprovalTracker.refresh(targets).then((changed) => {
        if (changed) redrawAll();
      }).catch(() => {});
    });
  }
  const sessions = boardSessions(ctx);
  const uids = [
    ...(S.needsReplies || []).map((r) => r?.uid),
    ...(S.needsAssigned || []).flatMap((b) => (b?.units || []).map((u) => u.uid)),
    ...sessions.items.map((x) => x.task_ref),
  ];
  const all = stabilizePanelEntries(panelKey, sortEntries(centerEntries({
    needs: S.needsYou || [],
    assigned: S.needsAssigned || [],
    replies: withKeptNotices(panelKey, S.needsReplies || []),
    sessions: sessions.items,
    linesOf: linesIndex(ctx, uids),
    isNew: (item) => cardUnseen(cardKeys(item), fresh),
  })), preserveOrder);
  const scopedAll = opts.onlyUnread ? all.filter((e) => Boolean(e.new)) : all;
  // Needs you's filters (type / 种类 / assignee / line), per person and project.
  const projectKey = needsProjectKey(ctx);
  const filter = needsFilterFor(ctx, projectKey);
  const filtered = needsFilterActive(filter);
  const entries = filterByNeedsFilter(scopedAll, filter, needsFacetValues);
  const needsItems = S.needsYou || [];
  const facets = needsFacets([...needsItems, ...all.filter((e) => e.kind !== "decision" && e.kind !== "review")
    .map((e) => ({ type: e.data?.type || "", branches: e.branches }))]);
  const needsOnly = needsFacets(needsItems);
  facets.kind = needsOnly.kind;
  facets.assignee = needsOnly.assignee;
  const counts = entryCounts(entries);
  const shown = filterEntries(entries, prefs.kind);
  const rerender = () => redraw(ctx);
  const set = (patch) => {
    Object.assign(prefs, patch);
    if (isMultiProject) {
      panelPrefs.set(panelKey, prefs);
      rerender();
    } else {
      savePrefs(prefs);
      redrawAll();
    }
  };
  const setFilter = (next) => { saveNeedsFilter(ctx, projectKey, next); rerender(); };

  // The decisions and reviews on screen (seen marks, Review's selection).
  const needsShown = shown.filter((e) => e.kind === "decision" || e.kind === "review").map((e) => e.data);
  // Replies, mentions and assignments shown: Review selects them too; "Mark all read" reads them.
  const noticesShown = noticeItems(shown);
  const unreadNotices = shown.filter((e) => (e.kind === "reply" || e.kind === "assigned") && e.new).map((e) => e.key);

  // Head: title + bubble, kind filter, layout switch, links.
  const activeUtil = panelUtilityTab.get(panelKey) || "";
  const chip = (kind) => kindChip(kind, counts, activeUtil ? "" : prefs.kind, (next) => { panelUtilityTab.delete(panelKey); set({ kind: next }); });
  const utilBtn = (tab, ic, titleKey) => h("button", {
    type: "button",
    class: `hc-chip hc-chip-icon${activeUtil === tab ? " on" : ""}`,
    "aria-pressed": String(activeUtil === tab),
    dataset: { kind: tab },
    title: t(titleKey),
    "aria-label": t(titleKey),
    onclick: () => {
      if (activeUtil === tab) panelUtilityTab.delete(panelKey);
      else panelUtilityTab.set(panelKey, tab);
      rerender();
    },
  }, icon(activeUtil === tab && ic === "star" ? "starFilled" : ic, "xs"));
  const reviewable = (S.needsYou || []).filter((item) => item.status === "review" && item.kind !== "review_group" && item.type !== "decision");
  const panel = h("section", { class: `panel needs-panel hc-panel${opts.inReview ? " review-board" : ""}`, "aria-label": t("needs.title"), tabindex: "-1", dataset: { mode: prefs.mode, kind: prefs.kind, hcProject: panelKey } },
    h("div", { class: "panel-head hc-head" },
      h("h3", { title: t("mb.hint") }, t("needs.title"), bubble(entries, filtered ? all.length : 0)),
      h("span", { class: "needs-head-actions" },
        reviewable.length > 1 && simpleFeedOptions(simpleModeActive(ctx)).showBulkAccept ? h("button", { class: "link needs-bulk", type: "button", onclick: () => bulkAcceptDialog(ctx, reviewable) }, t("needs.bulk_accept")) : null,
        unreadNotices.length > 1 ? h("button", { class: "link needs-read-all", type: "button", title: t("needs.read_all_title"),
          onclick: () => markNoticesRead(ctx, unreadNotices) }, t("needs.read_all_n", { n: unreadNotices.length })) : null,
        opts.inReview ? null : h("button", { class: "link needs-view-all", type: "button", title: t("needs.view_all_title"),
          onclick: () => ctx.navigateWorkspace("research", "review") }, t("needs.view_all")))),
    // Row 1: the kinds (empty ones dimmed and, when narrow, hidden; only
    // icon and count when very narrow).
    h("div", { class: "hc-bar" },
      opts.barLead ? opts.barLead([...needsShown, ...noticesShown]) : null,
      h("div", { class: "hc-chips", role: "toolbar", "aria-label": t("mb.filter") },
        ...["all", ...CENTER_KINDS].map(chip), // i18n-ignore: kind ids, labels from t()
        utilBtn("bookmarks", "star", "bookmarks.tab_title"),
        utilBtn("history", "clock", "history.tab_title")))); // i18n-ignore: kind ids, labels from t()
  // Row 2: Needs you's filters, then the layout switch (its tooltip names
  // the keys: j / k, Enter, Ctrl+Enter) and, by line, the fold buttons.
  const tools = h("div", { class: "hc-tools" });
  if (all.length) tools.appendChild(needsFilterBar(facets, filter, setFilter, { foldKey: `needs:${projectKey}` }));
  const right = h("div", { class: "hc-tools-right" },
    h("div", { class: "segmented hc-mode", role: "group", "aria-label": t("hc.mode"), title: t("hc.keys") },
      ...["line", "kind"].map((mode) => h("button", { // i18n-ignore: mode ids, labels from t()
        class: `seg-btn${prefs.mode === mode ? " on" : ""}`, type: "button", "aria-pressed": String(prefs.mode === mode),
        dataset: { mode }, title: t("hc.keys"), onclick: () => set({ mode }),
      }, t(`mb.group.${mode}`)))));
  tools.appendChild(right);
  panel.appendChild(tools);
  const after = opts.afterTools ? opts.afterTools([...needsShown, ...noticesShown]) : null;
  if (after) panel.appendChild(after);
  for (const row of opts.lead || []) if (row) panel.appendChild(row);

  if (activeUtil === "bookmarks" || activeUtil === "history") {
    const pid = String(ctx.projectId || ctx.S?.project?.id || "");
    const ctrl = activeUtil === "bookmarks"
      ? createBookmarksPanelController({
        ctx, projectScoped: true, getCurrentProjectId: () => pid,
        targetCtxFor: () => ctx, onOpenUnit: (u) => u?.uid && ctx.openUnit?.(u.uid),
      })
      : createHistoryPanelController({
        projectScoped: true, getCurrentProjectId: () => pid,
        onOpenUnit: (u) => u?.uid && ctx.openUnit?.(u.uid, null, u.focusCommentId != null ? { focusCommentId: u.focusCommentId } : undefined),
      });
    panel.appendChild(ctrl.element);
    ctrl.ensureLoaded();
    return panel;
  }

  // Seen marks for the decisions and reviews on screen (the badge; replies
  // are read only with their own notice).
  // One entry per item is enough for the seen keys (no grouping pass).
  watchNeedsSeen(ctx, panel, null, needsShown.map((item) => ({ kind: "item", item })),
    { filtered: filtered || prefs.kind !== "all" || Boolean(opts.onlyUnread), shownCount: () => needsShown.length });

  if (!shown.length) {
    panel.appendChild(h("div", { class: "empty sm hc-empty" }, icon("check", "sm"), " ",
      opts.onlyUnread && !scopedAll.length && all.length
        ? t("mb.unread_empty")
        : (all.length ? (filtered && !entries.length ? t("needs.filter.empty") : t("mb.empty_kind")) : t("needs.empty")),
      filtered ? h("button", { class: "link needs-filter-clear", type: "button",
        onclick: () => { closeNeedsFilters(); setFilter(normalizeNeedsFilter({})); } }, t("filters.clear")) : null,
      sessions.loading ? h("span", { class: "muted" }, ` · ${t("hc.loading_sessions")}`) : null));
    attachKeys(panel);
    return panel;
  }
  const body = prefs.mode === "kind"
    ? byKind(ctx, shown, panelKey, preserveOrder)
    : byLine(ctx, shown, rerender, opts.headExtra, panelKey, preserveOrder);
  pruneRows(panelKey);
  // The line tree's fold buttons join the filters' row.
  const foldBar = body.querySelector(":scope > .needs-fold-bar");
  if (foldBar) right.appendChild(foldBar);
  panel.appendChild(body);
  attachKeys(panel);
  return panel;
}

/**
 * Builds native Needs You entries for a single project's ctx (`pCtx`),
 * reusing home-center's exact sorting, unseen keys, lines index, and sessions.
 * Shared with Global MyBoard's unified Home-aligned mode (T-0269 R6).
 */
export function projectCenterEntries(pCtx, { onlyUnread = false, sessions = null } = {}) {
  const S = pCtx.S;
  const fresh = needsNewKeys(pCtx);
  if (!fresh) refreshNeedsNew(pCtx);
  const sessItems = Array.isArray(sessions) ? sessions : boardSessions(pCtx).items;
  const uids = [
    ...(S.needsReplies || []).map((r) => r?.uid),
    ...(S.needsAssigned || []).flatMap((b) => (b?.units || []).map((u) => u.uid)),
    ...sessItems.map((x) => x.task_ref),
  ];
  const all = sortEntries(centerEntries({
    needs: S.needsYou || [],
    assigned: S.needsAssigned || [],
    replies: withKeptNotices(needsProjectKey(pCtx), S.needsReplies || []),
    sessions: sessItems,
    linesOf: linesIndex(pCtx, uids),
    isNew: (item) => cardUnseen(cardKeys(item), fresh),
  }));
  return onlyUnread ? all.filter((e) => Boolean(e.new)) : all;
}

/**
 * Renders native Needs You entries for `pCtx` into a `.hc-list` with lazy folding,
 * keeping full media previews, review highlights, review anchors, review groups,
 * inline composers, reply rows, and session cards.
 */
export function renderCenterList(pCtx, entries, {
  linesOf = (e) => e.branches,
  plus = false,
  limit = LINE_FOLD_AT,
  foldKey = "",
  projectBadge = "",
  onOpenProject = null,
} = {}) {
  const prevProject = rowProject;
  const prevSelect = rowSelect;
  rowProject = needsProjectKey(pCtx);
  rowSelect = null;
  const specs = renderEntries(pCtx, entries, linesOf, plus);
  rowProject = prevProject;
  rowSelect = prevSelect;
  const list = h("div", { class: "hc-list" });
  const build = (spec) => {
    const el = buildRow(spec);
    if (projectBadge) {
      const host = el.querySelector(".needs-top, .hc-row, .mb-card-head");
      if (host && !host.querySelector(".mb-unified-proj-tag")) {
        const tag = onOpenProject
          ? h("button", {
            class: "mb-proj is-link mb-unified-proj-tag", type: "button",
            title: t("mb.enter_project"),
            onclick: (ev) => { ev.stopPropagation(); onOpenProject(); },
          }, projectBadge)
          : h("span", { class: "mb-proj mb-unified-proj-tag" }, projectBadge);
        host.insertBefore(tag, host.firstChild);
      }
    }
    return el;
  };
  appendFoldedLazy(list, specs, build, { limit, key: foldKey });
  return list;
}

/**
 * One kind chip: icon, label, count, an orange dot while one is unseen.
 * `counts`: `{ all, new, <kind>, <kind>_new, mention }`; a second click on
 * the chip that is on goes back to "all".  Shared with Research › Review.
 */
export function kindChip(kind, counts, current, onPick) {
  const n = (kind === "all" ? counts.all : counts[kind]) || 0;
  const unseen = kind === "all" ? counts.new : counts[`${kind}_new`];
  const mention = kind === "reply" ? counts.mention || 0 : 0;
  return h("button", {
    class: `hc-chip kind-${kind}${current === kind ? " on" : ""}${n ? "" : " zero"}`, type: "button", "aria-pressed": String(current === kind),
    dataset: { kind }, title: mention ? `${t("mb.kind.reply")} · ${t("hc.mention_n", { n: mention })}` : t(`mb.kind.${kind}`),
    "aria-label": t(`mb.kind.${kind}`),
    onclick: () => onPick(current === kind && kind !== "all" ? "all" : kind),
  }, kind === "all" ? null : icon(KIND_ICON[kind], "sm"), h("span", { class: "hc-chip-label" }, t(`mb.kind.${kind}`)), h("b", null, String(n)),
  mention ? h("span", { class: "hc-chip-sub" }, `· @ ${mention}`) : null,
  unseen ? h("span", { class: "hc-chip-dot", "aria-label": t("needs.new_n", { n: unseen }) }) : null);
}

/** A count bubble for entries: orange while one is unseen, grey once all are; "12/32" when a filter hides some. */
function bubble(entries, total = 0) {
  const unseen = entries.filter((e) => e.new).length;
  const b = countBubble(entries.length, unseen, (n) => t("needs.new_n", { n }));
  return h("span", { class: `needs-count ${b.state === "seen" ? "seen" : "new"}${entries.length ? "" : " zero"}`, dataset: { unseen: String(b.unseen) },
    title: b.unseen ? t("needs.unseen_hint", { n: b.unseen }) : t("needs.all_seen_hint") }, total ? `${entries.length}/${total}` : b.text);
}

// ------------------------------------------------------------ by line
function byLine(ctx, entries, rerender, headExtra = null, panelKey = needsProjectKey(ctx), preserveOrder = false) {
  refreshBranches(ctx);
  // The line tree takes items with `uid`, `branches` and a time.
  const wrapped = entries.map((e) => ({ uid: e.key, branches: e.branches, review_since: e.at, entry: e }));
  const tree = groupNeedsTree(wrapped, branchesData(ctx)?.items || []);
  const nodes = new Map();
  const walk = (n) => { nodes.set(n.key, n); (n.children || []).forEach(walk); };
  tree.nodes.forEach(walk);
  if (tree.loose) nodes.set("", { ...tree.loose, children: [] });
  const cards = (node) => {
    const list = h("div", { class: "hc-list" });
    const rawItems = node.items.map((w) => w.entry);
    const items = preserveOrder ? rawItems : sortEntries(rawItems);
    appendFoldedLazy(list, renderEntries(ctx, items, (e) => node.extra[e.key] || [], true), buildRow, { limit: LINE_FOLD_AT, key: `hc-line:${panelKey}:${node.key}` });
    return list;
  };
  const wrap = h("div", { class: "needs-branches hc-lines" }, lineFoldBar(ctx, tree, rerender), lineTreeSections(ctx, tree, {
    cards, rerender,
    // A line's box (Review): the decisions and reviews of the line and the lines below it.
    headExtra: headExtra ? (node, head) => {
      const items = treeItems(node).map((w) => w.entry);
      headExtra([...items.filter((e) => e.kind === "decision" || e.kind === "review").map((e) => e.data), ...noticeItems(items)], head);
    } : null,
  }));
  // The heads' bubbles count this panel's entries (all four kinds).
  for (const head of wrap.querySelectorAll(".needs-branch-head")) {
    const node = nodes.get(head.dataset.branch || "");
    const old = head.querySelector(".needs-count");
    if (node && old) old.replaceWith(bubble(treeItems({ children: [], ...node }).map((w) => w.entry)));
    if (node) head.insertBefore(kindMinis(treeItems({ children: [], ...node }).map((w) => w.entry)), old ? head.querySelector(".needs-count")?.nextSibling || null : null);
  }
  registerLineTree(wrap, ctx, tree, rerender);
  return wrap;
}

/** Small per-kind counts in a line head ("2 决策 · 1 回复"). */
function kindMinis(entries) {
  const c = entryCounts(entries);
  return h("span", { class: "hc-minis" }, CENTER_KINDS.filter((k) => c[k]).map((k) => h("span", {
    class: `hc-mini kind-${k}`, title: t(`mb.kind.${k}`),
  }, icon(KIND_ICON[k], "sm"), String(c[k]))));
}

// ------------------------------------------------------------ by kind
function byKind(ctx, entries, panelKey = needsProjectKey(ctx), preserveOrder = false) {
  const out = h("div", { class: "hc-kinds" });
  const groups = preserveOrder
    ? CENTER_KINDS.map((kind) => ({ kind, items: entries.filter((e) => e.kind === kind) })).filter((g) => g.items.length)
    : groupEntriesByKind(entries);
  for (const group of groups) {
    const list = h("div", { class: "hc-list" });
    appendFoldedLazy(list, renderEntries(ctx, group.items, (e) => e.branches, false), buildRow, { limit: KIND_FOLD_AT, key: `hc-kind:${panelKey}:${group.kind}` });
    out.appendChild(h("section", { class: `hc-kind kind-${group.kind}`, dataset: { kind: group.kind } },
      h("div", { class: "hc-kind-head" }, icon(KIND_ICON[group.kind], "sm"), h("span", null, t(`mb.kind.${group.kind}`)), bubble(group.items)),
      list));
  }
  return out;
}

// ------------------------------------------------------------ items
// Rows are built when shown (show-more.js appendFoldedLazy) and kept across
// renders while what they show is the same (live sync redraws Home on every
// change): the same element, with whatever the person typed in its box.
const rowCache = new Map(); // project + signature -> element
let liveRows = new Set();
let rowProject = ""; // the project of the panel being built (signatures start with it)
let rowSelect = null;  // Review's selection while its panel is built

/** The row of a `{ sig, build }` row spec: the cached element or a new one. */
function buildRow(spec) {
  let el = rowCache.get(spec.sig);
  if (!el) { el = spec.build(); rowCache.set(spec.sig, el); }
  return el;
}

function pruneRows(project) {
  const prefix = `${project}\u0001`;
  for (const sig of rowCache.keys()) if (sig.startsWith(prefix) && !liveRows.has(sig)) rowCache.delete(sig);
}

// groupNeeds pairs every review with every other: keep the last answer per
// block of items, so a live-sync redraw with the same items does not pay again.
const groupCache = new Map(); // signature -> groupNeeds result
function groupedNeeds(items) {
  const key = rowProject + "|" + items.map((m) => `${m.uid}@${m.updated_at || ""}@${m.status || ""}`).join("|");
  let out = groupCache.get(key);
  if (!out) {
    if (groupCache.size > 64) groupCache.clear();
    out = groupNeeds(items);
    groupCache.set(key, out);
  }
  return out;
}

function needsSig(m) {
  return [m.uid, m.updated_at, m.status, m.title, m.kind, m.review_note, m.review_round, m.review_changes, m.comments, m.comments_open,
    m.assignee_effective,
    (m.media || []).map((x) => [x.id, x.raw_url || "", x.poster_url || "", x.thumb_url || ""]),
    (m.review_anchors || []).map((a) => [a.kind || "", a.slug || "", a.start ?? "", a.end ?? "", a.media_item?.raw_url || ""]),
    (m.members || []).map(needsSig)];
}

/**
 * Row specs `{ sig, build }` for `entries` (already sorted): decisions and
 * reviews as Needs you cards with the note box in the row (delivery and
 * review groups kept whole), the rest by kind.  `linesOf(entry)`: line
 * chips to show (the other lines in the by-line view, every line in the
 * by-kind view).
 */
function renderEntries(ctx, entries, linesOf, plus) {
  const select = rowSelect;
  const spec = (sig, build) => {
    const key = `${rowProject}\u0001${JSON.stringify(sig)}`;
    liveRows.add(key);
    return { sig: key, build };
  };
  const out = [];
  const isNeeds = (e) => e.kind === "decision" || e.kind === "review";
  const needs = entries.filter(isNeeds);
  const byUid = new Map(needs.map((e) => [e.data.uid, e]));
  const done = new Set();
  for (const e of entries) {
    if (done.has(e.key)) continue;
    if (isNeeds(e)) {
      // The needs entries of this block, grouped like Needs you.
      const block = needs.filter((x) => x.kind === e.kind && !done.has(x.key));
      for (const g of groupedNeeds(block.map((x) => x.data))) {
        const members = g.kind === "group" ? g.members : [g.item];
        const first = byUid.get(members[0].uid);
        members.forEach((m) => done.add(byUid.get(m.uid)?.key));
        const lines = linesOf(first);
        const isNew = members.some((m) => byUid.get(m.uid)?.new);
        const picked = select ? members.map((m) => select.has(m.uid)) : null;
        const aaSig = members.map((m) => {
          const r = sharedAutoApprovalTracker.getForItem(
            m?.kind === "review_group" ? { targetKind: "review_group", reviewGroupId: m.id } : { uid: m.uid },
            ctx?.S?.project?.id || "",
          );
          return r ? `${r.id}:${r.status}:${r.decision}:${r.updated_at || ""}` : "";
        });
        out.push(spec(["n", first.key, members.map(needsSig), lines, plus, isNew, picked, aaSig],
          () => centerItem(first, needsEntryCard(ctx, g, { lines, plus, inline: true, select }))));
      }
      continue;
    }
    done.add(e.key);
    const d = e.data || {};
    const picked = select ? select.has(e.key) : null;
    const check = select && (e.kind === "reply" || e.kind === "assigned") ? select : null;
    if (e.kind === "reply") out.push(spec(["r", e.key, e.new, e.at, d.body, picked], () => centerItem(e, replyRow(ctx, d), { chip: true, select: check })));
    else if (e.kind === "assigned") {
      const lines = linesOf(e);
      out.push(spec(["a", e.key, e.new, e.at, d.title, lines, picked], () => centerItem(e, assignedRow(ctx, e, lines), { chip: true, select: check })));
    } else if (e.kind === "session") {
      out.push(spec(["s", e.key, d.state, e.at, d.reason, d.questions, d.decisions, (d.approvals || []).map((a) => a.id), d.preview?.text, e.branches],
        () => withRenameMenu(ctx, e, centerItem(e, sessionCard(ctx, e)))));
    }
  }
  return out;
}

/**
 * The focusable wrapper of one row: kind chip (when the row has none), keys.
 * `e`: `{ kind, key, uid, new, sub }`.  Shared with Research › Review.
 */
export function centerItem(e, row, { chip = false, select = null } = {}) {
  const sub = ["mention", "agent_reply", "owner_accepted", "owner_sent_back", "owner_decided"].includes(e.sub) ? e.sub : "";
  // Review's checkbox on a reply or assignment (decisions and reviews carry theirs in the row).
  const check = select ? h("input", {
    type: "checkbox", class: "needs-select hc-select", checked: select.has(e.key),
    "aria-label": t("review.select_item", { uid: e.uid || "", title: e.data?.title || "" }),
    onchange: (event) => select.onChange([e.key], event.target.checked),
  }) : null;
  const el = h("div", {
    class: `hc-item kind-${e.kind}${sub ? ` sub-${sub}` : ""}${e.new ? " unseen" : ""}${check?.checked ? " selected" : ""}`, tabindex: "0", role: "listitem",
    dataset: { key: e.key, kind: e.kind, unitRef: e.uid || "" },
  },
  check,
  chip ? h("span", { class: `needs-chip hc-kind-chip kind-${e.kind}` }, sub ? t(`mb.badge.${sub}`) : t(`mb.kind.${e.kind}`)) : null,
  row);
  return el;
}

/** The reply and assignment entries of `entries` as selectable items (uid: the notice key). */
function noticeItems(entries) {
  return entries.filter((e) => e.kind === "reply" || e.kind === "assigned").map((e) => ({ uid: e.key, kind: "notice", notice: e.kind }));
}

/** A unit assigned to the person: who, when, Open / Clear. */
function assignedRow(ctx, e, lines) {
  const u = e.data;
  // An agent's assignment by its session label (agent_labels.go).
  const who = u.by_label ? agentNameEl(ctx, u.by_label, u) : u.by_name || displayName(u.by) || u.by || "";
  const clear = async () => {
    try {
      await apiFor(ctx).markNeedsSeen({ clear: [u.key || `a:${u.uid}`] });
      ctx.S.needsAssigned = (ctx.S.needsAssigned || []).map((b) => ({ ...b, units: (b.units || []).filter((x) => x.uid !== u.uid) }));
      redraw(ctx);
      refreshAssigned(ctx);
      window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: ctx.S.project?.id || "" } }));
    } catch (err) { toast(err.message, "err"); }
  };
  return h("article", { class: `hc-row hc-assigned${e.new ? " new" : ""}`, dataset: { unitRef: u.uid } },
    e.new ? h("span", { class: "needs-unseen-dot", title: t("needs.unseen_dot") }) : null,
    h("button", { class: "hc-title", type: "button", title: `${u.uid} · ${u.title || ""}`, onclick: () => ctx.openUnit(u.uid) },
      h("span", { class: "needs-uid" }, u.uid), " ", u.title || ""),
    ...(lines || []).slice(0, 2).map((line) => h("span", { class: "hc-line", title: lineLabel(line) }, icon("git", "sm"), lineLabel(line).split(" › ").pop())),
    who ? h("span", { class: "hc-who" }, ...tWho("hc.assigned_by", who)) : null,
    e.at ? h("time", { class: "needs-age", title: fmtDateTime(e.at) }, relativeTime(e.at)) : null,
    h("span", { class: "hc-row-actions" },
      h("button", { class: "link", type: "button", dataset: { inlineAction: "open" }, onclick: () => ctx.openUnit(u.uid) }, t("hc.assigned_open")),
      h("button", { class: "link", type: "button", title: t("needs.assigned.clear_title"), dataset: { inlineAction: "clear" }, onclick: clear }, t("needs.assigned.clear"))));
}

// Right-click on a waiting session: "Rename session" (rename-dialogs.js).
function withRenameMenu(ctx, e, el) {
  const id = e.data?.id || "";
  if (!id || !canCap(ctx.S.session, "run_agents")) return el;
  el.addEventListener("contextmenu", (event) => {
    if (event.target.closest("textarea, input")) return;
    event.preventDefault();
    const item = renameSessionItem(ctx, {
      id, title: e.data.title || "", project: ctx.S.project?.id || "", onDone: () => { reloadSessions(ctx); setTimeout(() => redraw(ctx), 50); },
    });
    openContextMenu({ x: event.clientX, y: event.clientY, items: [item] });
  });
  return el;
}

/** A waiting session: the message board card (preview, Continue / Approve). */
function sessionCard(ctx, e) {
  const project = ctx.S.project || {};
  const m = { kind: "session", source: "session", key: e.key, project: project.id || "", projectName: project.name || "",
    item: e.data, at: e.at, new: e.new, lines: e.branches, title: e.data.title || e.data.id };
  return boardAdapter?.messageCard?.(ctx, m, { onDone: () => { reloadSessions(ctx); setTimeout(() => redraw(ctx), 50); } }) || null;
}

// ------------------------------------------------------------ keys
/** j / k between items, Enter opens, r writes in the item.  Shared with Research › Review. */
export function attachKeys(panel) {
  panel.addEventListener("keydown", (event) => {
    if (event.target.closest("textarea, input, select")) return;
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const items = [...panel.querySelectorAll(".hc-item")];
    const current = document.activeElement?.closest?.(".hc-item");
    const at = items.indexOf(current);
    if (event.key === "j" || event.key === "k") {
      event.preventDefault();
      const next = items[stepIndex(at, event.key === "j" ? 1 : -1, items.length)];
      next?.focus();
      next?.scrollIntoView({ block: "nearest" });
    } else if (event.key === "Enter" && current && event.target === current) {
      event.preventDefault();
      current.querySelector(".needs-title, .needs-group-title, .needs-reply-line, .mb-card-title, .hc-title, button")?.click();
    } else if (event.key === "r" && current) {
      // r: write in the item (the note box, or the reply box of a reply).
      event.preventDefault();
      const box = current.querySelector("textarea");
      if (box) box.focus(); else current.querySelector('[data-reply-action="reply"]')?.click();
    }
  });
}
// Needs you's change event redraws this panel too (views/overview.js
// listener, which keeps the row in view).
