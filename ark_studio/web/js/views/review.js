// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Research › Review (#/research/review): everything that needs you on one
// page, Home's message center panel (every kind) with a checkbox per
// decision and review and actions on the selection; History (#/research/review/history) lists the nodes that needed
// you before and what came of them.  Rows, filters and dialogs are shared
// with Home (needs-ui.js); the pure parts are in needs-model.js.
import { h, clear, fmtDateTime, relativeTime } from "../dom.js";
import { t, typeLabel } from "../i18n.js";
import { icon } from "../icons.js";
import { agentNameEl, openModal, toast, tWho } from "../components.js";
import { api } from "../api.js";
import {
  needsHistoryTags, needsOutcomeTags, pruneSelection, reviewView, selectAll, selectedItems, selectionState,
  splitForReview, unitItems, filterNeeds, needsFacets, needsFilterActive, HISTORY_KINDS, historyCounts,
  normalizeHistoryKind,
} from "../needs-model.js";
import { mergeHistory } from "../history-model.js";
import { homeCenterPanel, kindChip } from "../home-center.js";
import {
  NEEDS_CHANGED, applyToEach, needsProjectKey, countBubbleEl, needsNewKeys, refreshNeedsNew, refreshAssigned,
  needsFilterBar, needsFilterFor, saveNeedsFilter, stripMd, markNoticesRead, clearNotices,
} from "../needs-ui.js";
import { reviewAcceptStatus, reviewOutcomeLabelKey, reviewSendBackStatus } from "../review-model.js";
import { assigneeChip } from "../assignee.js";

// The selection survives redraws (a filter change, an accept elsewhere) but
// only for items still listed; it is per project.
let selection = { project: "", uids: new Set() };
let mounted = null; // { host, ctx } of the page on screen

export function renderReview(host, ctx) {
  mounted = { host, ctx };
  // Assignments and replies are listed here too: read them fresh.
  refreshAssigned(ctx);
  draw(host, ctx);
}

function draw(host, ctx) {
  const view = reviewView(ctx.S.reviewView);
  const projectKey = needsProjectKey(ctx);
  if (selection.project !== projectKey) selection = { project: projectKey, uids: new Set() };
  clear(host);
  const all = ctx.S.needsYou || [];
  if (!needsNewKeys(ctx)) refreshNeedsNew(ctx);
  const tab = (id, label, n) => h("button", {
    class: `seg-btn ${view === id ? "on" : ""}`.trim(), type: "button", dataset: { reviewView: id },
    "aria-pressed": String(view === id),
    onclick: () => { if (view !== id) ctx.navigateWorkspace("research", id === "history" ? "review/history" : "review"); },
  }, label, n == null ? null : countBubbleEl(ctx, n, all, { cls: "review-tab-n" }));
  const page = h("div", { class: "page review-page", dataset: { view } },
    h("div", { class: "page-head", "data-ui-target": "view.review" },
      h("div", null,
        h("div", { class: "eyebrow" }, t("nav.research")),
        h("h1", { class: "page-title" }, t("review.title")),
        h("p", { class: "page-sub" }, view === "history" ? t("review.history_sub") : t("needs.hint"))),
      h("div", { class: "head-actions" },
        h("div", { class: "segmented review-switch", role: "group", "aria-label": t("review.title") },
          tab("waiting", t("needs.title"), all.length),
          tab("history", t("review.history"))))));
  host.appendChild(page);
  if (view === "history") historyView(page, ctx);
  else {
    waitingView(page, ctx);
    // The tab counts what the panel lists (every kind), as its own bubble does.
    const bubble = page.querySelector(".review-board .hc-head .needs-count");
    const tabN = page.querySelector('[data-review-view="waiting"] .review-tab-n');
    if (bubble && tabN) {
      tabN.textContent = bubble.textContent;
      tabN.classList.toggle("new", !bubble.classList.contains("seen"));
    }
  }
}

// Redraw after an action here or on another page of this tab.
document.addEventListener(NEEDS_CHANGED, () => {
  if (!mounted?.host.isConnected) { mounted = null; return; }
  if (reviewView(mounted.ctx.S.reviewView) !== "waiting") return;
  const y = window.scrollY;
  draw(mounted.host, mounted.ctx);
  window.scrollTo({ top: y });
});

// ------------------------------------------------------------- waiting
// Home's message center panel (home-center.js), every kind it shows:
// decisions, reviews, replies and mentions, units assigned to you, agent
// sessions waiting on you, with the same chips, filters, line tree, folds
// and rows (note box in place, drafts kept).  The Review page adds a
// checkbox per decision and review, select all, a box per line, and the
// bulk bar for the selection.
function waitingView(page, ctx) {
  const redraw = () => draw(mounted?.host || page.parentElement, ctx);
  let units = [];
  const select = {
    has: (uid) => selection.uids.has(uid),
    onChange: (uids, on) => {
      for (const uid of uids) if (on) selection.uids.add(uid); else selection.uids.delete(uid);
      redraw();
      // The page is redrawn: keep focus on the box that was toggled.
      const ref = CSS.escape(uids[0]);
      document.querySelector(`.review-board .needs-row[data-unit-ref="${ref}"] .needs-select, .review-board .hc-item[data-key="${ref}"] > .hc-select`)?.focus();
    },
  };
  const panel = homeCenterPanel(ctx, {
    inReview: true,
    select,
    // Select all: the decisions, reviews, replies and assignments shown
    // (review groups are decided on their own card).
    barLead: (shown) => {
      units = unitItems(shown);
      // Rows hidden by a filter leave the selection: actions apply to what is shown.
      selection.uids = pruneSelection(selection.uids, units);
      const state = selectionState(selection.uids, units);
      const allBox = h("input", {
        type: "checkbox", class: "review-select-all", checked: state.all, disabled: !units.length,
        "aria-label": t("review.select_all_n", { n: units.length }),
        onchange: (event) => {
          selection.uids = selectAll(selection.uids, units, event.target.checked);
          redraw();
          document.querySelector(".review-select-all")?.focus();
        },
      });
      allBox.indeterminate = state.some;
      return h("label", { class: "review-all" }, allBox, h("span", null, t("needs.bulk_all")));
    },
    afterTools: () => {
      const chosen = selectedItems(selection.uids, units);
      return chosen.length ? bulkBar(ctx, chosen, redraw) : null;
    },
    // A line's box selects what the line and the lines below it list.
    headExtra: (items, head) => {
      const groupUnits = unitItems(items);
      const groupState = selectionState(selection.uids, groupUnits);
      const name = head.querySelector(".needs-branch-name")?.textContent || t("needs.branch.none");
      const groupBox = h("input", {
        type: "checkbox", class: "review-select-group", checked: groupState.all, disabled: !groupUnits.length,
        "aria-label": t("review.select_group", { name }),
        onchange: (event) => { selection.uids = selectAll(selection.uids, groupUnits, event.target.checked); redraw(); },
      });
      groupBox.indeterminate = groupState.some;
      head.prepend(groupBox);
    },
  });
  page.appendChild(panel);
}

// Sticky bar over the list while something is selected.  Accept / Send
// back take the reviews (decisions each need their own answer), Comment the
// decisions and reviews; Mark read / Clear the replies, mentions and
// assignments (one request, needs-ui.js markNoticesRead / clearNotices).
function bulkBar(ctx, chosen, redraw) {
  const notices = chosen.filter((item) => item.kind === "notice");
  const units = chosen.filter((item) => item.kind !== "notice");
  const { reviews, decisions } = splitForReview(units);
  const clearSelection = () => { selection.uids = new Set(); redraw(); };
  const skipped = decisions.length && reviews.length
    ? h("span", { class: "review-skip", dataset: { skipped: String(decisions.length) } },
      t("review.skip_decisions", { n: decisions.length }))
    : null;
  const onlyDecisions = !reviews.length;
  const keys = notices.map((item) => item.uid);
  return h("div", { class: "review-bulk", role: "region", "aria-label": t("review.selection") },
    h("b", { class: "review-bulk-n", "aria-live": "polite" }, t("needs.bulk_selected", { n: chosen.length })),
    skipped,
    h("span", { class: "review-bulk-actions" },
      units.length ? h("button", {
        class: "btn sm primary", type: "button", disabled: onlyDecisions, dataset: { bulk: "accept" },
        title: onlyDecisions ? t("review.only_decisions") : undefined,
        onclick: () => acceptSelected(ctx, reviews, decisions, clearSelection),
      }, icon("check", "sm"), t("needs.accept")) : null,
      units.length ? h("button", {
        class: "btn sm", type: "button", disabled: onlyDecisions, dataset: { bulk: "send-back" },
        title: onlyDecisions ? t("review.only_decisions") : undefined,
        onclick: () => sendBackSelected(ctx, reviews, decisions, clearSelection),
      }, icon("arrowLeft", "sm"), t("needs.send_back")) : null,
      units.length ? h("button", {
        class: "btn sm", type: "button", dataset: { bulk: "comment" },
        onclick: () => commentSelected(ctx, units, clearSelection),
      }, icon("message", "sm"), t("needs.comment")) : null,
      notices.length ? h("button", {
        class: `btn sm${units.length ? "" : " primary"}`, type: "button", dataset: { bulk: "read" },
        title: t("needs.read_selected_title"),
        onclick: () => { selection.uids = new Set(); markNoticesRead(ctx, keys); },
      }, icon("check", "sm"), t("needs.read_selected", { n: notices.length })) : null,
      notices.length ? h("button", {
        class: "btn sm", type: "button", dataset: { bulk: "dismiss" }, title: t("needs.clear_selected_title"),
        onclick: () => { selection.uids = new Set(); clearNotices(ctx, keys); },
      }, t("needs.clear_selected", { n: notices.length })) : null,
      h("button", { class: "link review-clear", type: "button", dataset: { bulk: "clear" }, onclick: clearSelection },
        t("review.clear"))));
}

// One dialog for Accept / Send back / Comment on the selection.
function selectionDialog({ title, hint, label, required, action, onRun }) {
  const input = h("textarea", { class: "textarea", style: { minHeight: "72px" }, placeholder: label, "aria-label": label, "data-mentions": "" });
  openModal({
    title,
    body: h("div", { class: "review-dialog" },
      hint ? h("p", { class: "muted" }, hint) : null,
      h("div", { class: "field" }, h("label", null, label), input)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: action, primary: true,
        onClick: async () => {
          const text = input.value.trim();
          if (required && !text) { toast(t("needs.reason_required"), "err"); input.focus(); return false; }
          await onRun(text);
        },
      },
    ],
  });
  setTimeout(() => input.focus(), 30);
}

function skipHint(decisions) {
  return decisions.length ? t("review.skip_decisions", { n: decisions.length }) : "";
}

function acceptSelected(ctx, reviews, decisions, done) {
  selectionDialog({
    title: t("review.accept_title", { n: reviews.length }), hint: skipHint(decisions),
    label: t("needs.bulk_note"), required: false, action: t("needs.bulk_action"),
    onRun: async (note) => {
      done();
      await applyToEach(ctx, reviews, {
        note, kind: "accepted", status: (item) => reviewAcceptStatus(item), doneKey: "needs.bulk_done", failedKey: "needs.bulk_failed",
      });
    },
  });
}

function sendBackSelected(ctx, reviews, decisions, done) {
  selectionDialog({
    title: t("review.send_back_title", { n: reviews.length }), hint: skipHint(decisions),
    label: t("review.reason_each"), required: true, action: t("needs.send_back"),
    onRun: async (note) => {
      done();
      await applyToEach(ctx, reviews, {
        note, kind: "sent_back", status: (item) => reviewSendBackStatus(item), doneKey: "review.sent_back_n", failedKey: "review.sent_back_failed",
      });
    },
  });
}

function commentSelected(ctx, items, done) {
  selectionDialog({
    title: t("review.comment_title", { n: items.length }), hint: "",
    label: t("review.comment_each"), required: true, action: t("needs.comment_save"),
    onRun: async (note) => {
      done();
      await applyToEach(ctx, items, { note, kind: "comment", doneKey: "review.commented_n", failedKey: "review.comment_failed" });
    },
  });
}

// ------------------------------------------------------------- history
// What needed you and what came of it, newest first: decisions and reviews
// with an outcome (the needs: tags; the same set, with the ones still
// waiting, is one click away on the Map), and the replies, mentions and
// assignments you dealt with (GET /api/needs/history: answered, resolved,
// read, cleared, done).  Kind chips as on the waiting list; the type,
// assignee and line filters are kept apart from it.
const HISTORY_LIMIT = 200;
const HISTORY_KIND_PREF = "ark.reviewHistoryKind";

function storedHistoryKind() {
  try { return normalizeHistoryKind(localStorage.getItem(HISTORY_KIND_PREF) || ""); } catch { return "all"; }
}

function historyView(page, ctx) {
  const openMap = h("button", { class: "link review-open-map", type: "button",
    onclick: () => ctx.navigate("map", null, { tags: needsHistoryTags() }) }, icon("map", "sm"), t("review.open_map"));
  const body = h("div", { class: "review-history-body" }, h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
  page.appendChild(h("section", { class: "panel review-history-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("review.history")), openMap),
    body));
  Promise.all([
    api.units({ tags: needsOutcomeTags(), limit: HISTORY_LIMIT, slim: 1, sort: "outcome" }),
    api.needsHistory().catch(() => ({ items: [], review_groups: [] })), // an older server: decisions and reviews only
  ]).then(([data, notices]) => {
    if (!body.isConnected) return;
    const units = data?.items || data?.units || [];
    const entries = mergeHistory(units, notices?.items || [], notices?.review_groups || []);
    const total = Number(data?.total || units.length);
    const paint = () => {
      clear(body);
      if (!entries.length) { body.appendChild(h("div", { class: "empty sm" }, t("review.history_empty"))); return; }
      const projectKey = `${needsProjectKey(ctx)}|history`;
      const filter = needsFilterFor(ctx, projectKey);
      const filtered = filterNeeds(entries, filter);
      const kind = storedHistoryKind();
      const shown = kind === "all" ? filtered : filtered.filter((e) => e.kind === kind);
      const counts = historyCounts(filtered);
      const facets = needsFacets(entries);
      facets.kind = []; // the chips choose the kind
      body.append(
        h("div", { class: "hc-bar" },
          h("div", { class: "hc-chips", role: "toolbar", "aria-label": t("mb.filter") },
            ["all", ...HISTORY_KINDS].map((k) => kindChip(k, counts, kind, (next) => { // i18n-ignore: kind ids
              try { localStorage.setItem(HISTORY_KIND_PREF, next); } catch { /* storage unavailable */ }
              paint();
            })))),
        h("div", { class: "hc-tools" }, needsFilterBar(facets, filter, (next) => { saveNeedsFilter(ctx, projectKey, next); paint(); },
          { foldKey: `history:${projectKey}` })));
      const list = h("div", { class: "review-history" });
      body.appendChild(list);
      if (!shown.length) list.appendChild(h("div", { class: "empty sm" }, needsFilterActive(filter) ? t("needs.filter.empty") : t("review.history_kind_empty")));
      else list.append(...shown.map((e) => historyRow(ctx, e)));
      if (total > units.length) {
        body.appendChild(h("div", { class: "muted review-history-more" }, t("review.history_more", { n: units.length, total })));
      }
    };
    paint();
  }).catch((err) => {
    if (!body.isConnected) return;
    clear(body);
    body.appendChild(h("div", { class: "empty sm" }, t("error.load"), " ", err.message));
  });
}

function historyRow(ctx, e) {
  const isGroup = e.sub === "review_group";
  const outcome = e.kind === "decision" || e.kind === "review";
  const stateLabel = outcome
    ? (e.state === "partial" ? t("review.hstate.partial")
      : (e.state ? t(e.kind === "review" ? reviewOutcomeLabelKey(e.state, e) : `needs.value.${e.state}`) : ""))
    : t(`review.hstate.${e.state}`);
  const whoName = e.whoRow ? agentNameEl(ctx, e.whoName, e.whoRow) : e.whoName;
  const who = outcome ? null
    : tWho(e.kind === "assigned" ? "mb.assigned_by" : e.sub === "mention" ? "mb.mention_by" : "mb.reply_by", whoName);
  const members = isGroup && Array.isArray(e.members) ? e.members : [];
  const kindText = isGroup ? t("history.kind.review_group") : (e.sub === "mention" ? t("mb.badge.mention") : t(`mb.kind.${e.kind}`));
  const primaryUid = isGroup ? (members[0]?.uid || "") : e.uid;
  const membersEl = isGroup && members.length ? h("span", { class: "hist-members review-history-members" },
    ...members.map((m) => {
      const mOut = String(m?.outcome || "");
      const mTone = mOut === "sent-back" || mOut === "sent_back" ? "warn" : (mOut === "accepted" ? "ok" : "");
      const mGlyph = mTone === "warn" ? "↩" : (mTone === "ok" ? "✓" : "");
      return h("button", {
        type: "button",
        class: `hist-member-pill${mTone ? ` is-${mTone}` : ""}`,
        title: m?.title ? `${m.uid} · ${m.title}` : m.uid,
        onclick: (ev) => { ev.stopPropagation(); ctx.openUnit(m.uid); },
      }, h("span", { class: "hist-member-uid" }, m.uid), mGlyph ? h("span", { class: "hist-member-mark", "aria-hidden": "true" }, mGlyph) : null);
    })) : null;
  return h("div", { class: `review-history-row kind-${e.kind}${isGroup ? " is-group" : ""}`, dataset: { unitRef: e.uid, kind: e.kind, key: e.key, state: e.state } },
    h("span", { class: `needs-chip hc-kind-chip kind-${e.kind}` }, kindText),
    stateLabel ? h("span", { class: `needs-chip outcome-${e.state}` }, stateLabel) : null,
    h("button", { class: "needs-title", type: "button", title: `${e.uid} · ${e.title}`,
      onclick: () => primaryUid && ctx.openUnit(primaryUid, null, e.kind === "reply" && e.commentId != null ? { focusCommentId: e.commentId } : undefined) },
      h("span", { class: "needs-uid" }, e.uid), " ", e.title),
    membersEl,
    e.body ? h("span", { class: "review-history-body-text muted", title: e.body }, stripMd(e.body)) : null,
    who ? h("span", { class: "review-history-who muted" }, ...who) : (isGroup ? h("span", { class: "review-history-type muted" }, t("history.group_members_count", { n: members.length })) : h("span", { class: "review-history-type muted" }, typeLabel(e.type))),
    outcome && !isGroup ? assigneeChip({ assignee_effective: e.assignee_effective, assignee: e.assignee_effective }) : null,
    h("span", { class: "needs-age", title: fmtDateTime(e.at) }, relativeTime(e.at)));
}
