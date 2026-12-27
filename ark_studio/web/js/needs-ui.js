// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared pieces of "Needs you" (Home panel, views/overview.js) and Research › Review (views/review.js); pure parts live in needs-model.js.
import { h, fmtDate, fmtDateTime, relativeTime, richText, inlineRichText, typesetMath, typeColor, autoGrowTextarea } from "./dom.js"; import { isImeComposing } from "./ime-guard.js"; import { optionMarkdownNodes } from "./inline-md.js"; import { createClaimChecksCompact } from "./review-claims.js";
import { t, typeLabel } from "./i18n.js";
import { keepDraft, dropDraft } from "./drafts.js";
import { attachImagePaste } from "./image-paste.js";
import { icon } from "./icons.js"; import { isRoadmapProposalItem, openRoadmapProposalCard } from "./roadmap-proposal.js";
import { agentNameEl, openModal, toast, tWho } from "./components.js";
import { appendFolded } from "./show-more.js";
import { apiFor, authenticatedUrl, mediaUrl } from "./api.js";
import { openMediaLightbox } from "./image-viewer.js"; import { mediaLightboxKind } from "./image-viewer-model.js"; import { mediaSource } from "./editor-media.js";
import { attachImageContextMenu } from "./image-copy.js";
import { attachVideoPreview } from "./video-preview.js";
import { fileExtensionInfo } from "./media-ext.js";
import {
  borrowedSources, decisionOptions, groupExplain, groupNeeds, needsFilterActive, needsKind, needsLightboxItems,
  normalizeNeedsFilter, previewKind, runBatch, setNeedsGroupAll, toggleNeedsValue, NEEDS_FILTER_GROUPS,
  needsSeenBody, assignedClearKeys, assignedEntries, dropAssigned, dropReply, setReplyRead, visibleReplies, branchStatus, needsLayout, needsLayoutKey,
  lineLabel, foldTree, foldCommandOf, treeDepth, unseenCount, countBubble, treeItems,
  cardKeys, cardUnseen,
} from "./needs-model.js";
import { FOLD_ACTIONS, getShortcut, matchChord, shortcutLabel } from "./shortcuts.js";
import {
  anchorLabel, anchorUnit, resolveHeadingAnchor, changeSummary, changesText, clockLabel, diffBlocks, keyNumber, noteParts, richNoteParts, reviewCardText,
  isApprovalReview, reviewKindOf, reviewAcceptStatus, reviewSendBackStatus, reviewChipKey, reviewAcceptLabelKey,
  reviewAcceptTitleKey, reviewAcceptNoteKey, reviewAcceptedToastKey, reviewGroupChipKey, reviewOutcomeLabelKey,
} from "./review-model.js";
import { authorName, plainExcerpt, replyNotice, replyPayload, threadComments } from "./comments-model.js";
import { commentBody } from "./comments.js"; import { askAboutDecisionButton } from "./concept-help.js";
import { openReviewGroupCommentsModal } from "./review-comments.js";
import { openConversation } from "./agent-messages.js";
import { revealElement } from "./comment-reveal.js";
import { currentUsername, displayName } from "./users.js";
import { assigneeChip } from "./assignee.js"; import { assistantUndoButton, noticeWho } from "./assistant-notices.js"; import { noteNoticesRead, withKeptNotices } from "./assistant-notices-model.js"; import { attachNeedsAutoApproval, decorateNeedsOptionButtons } from "./auto-approval-ui.js";
import { preserveLineFoldScroll } from "./line-fold-scroll.js";
import { attachChipGroupMenu } from "./filter-chip-menu.js";
import { needsGroupAction } from "./filter-group-model.js";
import { tagTree } from "./tag-tree.js";
import { buildTagTree, subtreePaths } from "./tag-tree-model.js";
import { createMarkerStarButton } from "./marker-actions.js";
import { registerReviewNoteDialog } from "./unit-edit.js";

/** Fired on `document` after the needs list was reloaded (refreshNeeds). */
export const NEEDS_CHANGED = "ark:needs-changed";
// ------------------------------------------------------------- seen marks
// What the person has looked at, for the project picker's "new for review"
// badges (POST /api/needs/seen).  The list counts as seen once it was on
// screen for SEEN_AFTER_MS; an item once the inspector opened it.

/** Fired on `window` with {project, counts: {review_new, review_total}}. */
export const REVIEW_SEEN = "ark:review-seen";
const SEEN_AFTER_MS = 1000;
const SEEN_REPEAT_MS = 60000;
const lastSeen = new Map();   // project -> { sent: body last sent, at }

export function markNeedsSeen(ctx, body) {
  const project = ctx.S.project?.id || "";
  if (!body || !project) return;
  // The same list again within a minute (Home redraws on every change): once.
  const sent = JSON.stringify(body);
  const last = lastSeen.get(project);
  if (last?.sent === sent && Date.now() - last.at < SEEN_REPEAT_MS) return;
  lastSeen.set(project, { sent, at: Date.now() });
  apiFor(ctx).markNeedsSeen(body).then((counts) => {
    if (Array.isArray(counts?.new_keys)) setNeedsNew(ctx, counts.new_keys);
    window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project, counts } }));
  }).catch(() => { lastSeen.delete(project); /* read-only member or offline: no badge to clear */ });
}

// ------------------------------------------------------------ unseen
// ctx.S.needsNew = { project, keys: Set } — the items not opened yet
// (server: GET /api/needs/new).  The count bubbles are orange while their
// items include one of these, grey otherwise.

/** The unseen keys of the current project, or null while unknown. */
export function needsNewKeys(ctx) {
  const cached = ctx.S.needsNew;
  return cached && cached.project === needsProjectKey(ctx) ? cached.keys : null;
}

function setNeedsNew(ctx, keys) {
  const next = new Set(keys);
  const old = needsNewKeys(ctx);
  ctx.S.needsNew = { project: needsProjectKey(ctx), keys: next };
  if (!old || old.size !== next.size || [...next].some((k) => !old.has(k))) {
    document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
    ctx.syncNeedsBadge?.();
  }
}

// In-flight requests per project (the board across projects reads several).
const newRequests = new Map();
/** Reloads the unseen keys (after the list changed). */
export function refreshNeedsNew(ctx) {
  const project = needsProjectKey(ctx);
  if (newRequests.has(project)) return newRequests.get(project);
  const request = apiFor(ctx).needsNew().then((data) => {
    if (project === needsProjectKey(ctx) && Array.isArray(data?.new_keys)) setNeedsNew(ctx, data.new_keys);
  }).catch(() => { /* older server or offline: bubbles stay orange */ }).finally(() => { newRequests.delete(project); });
  newRequests.set(project, request);
  return request;
}

/**
 * "Mark as read / unread" (the person's opened marks, server side): read
 * marks the keys opened, unread forgets them so the dot and the orange
 * bubble come back.
 */
export async function setOpened(ctx, keys = [], opened = true) {
  if (!keys.length) return;
  try {
    const counts = await apiFor(ctx).markNeedsSeen(opened ? { items: keys, opened: keys } : { unopened: keys });
    if (Array.isArray(counts?.new_keys)) setNeedsNew(ctx, counts.new_keys);
    window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: ctx.S.project?.id || "", counts } }));
  } catch (err) { toast(err.message, "err"); }
}

/** The small orange dot of a card not opened yet (null when seen or unknown). */
export function unseenDot(ctx, keys) {
  return cardUnseen(keys, needsNewKeys(ctx))
    ? h("span", { class: "needs-unseen-dot", title: t("needs.unseen_dot"), "aria-label": t("needs.unseen_dot") }) : null;
}

/**
 * Right-click / long press on a card (the unit menu, unit-menu.js, which
 * reads `menuExtras` of the row): Mark as read or unread first.
 */
function attachSeenMenu(ctx, el, keys) {
  el.menuExtras = () => [cardUnseen(keys, needsNewKeys(ctx))
    ? { id: "needs-read", label: t("needs.mark_read"), icon: "check", onClick: () => setOpened(ctx, keys, true) }
    : { id: "needs-unread", label: t("needs.mark_unread"), icon: "eye", onClick: () => setOpened(ctx, keys, false) }];
  return el;
}

/** Marks a unit opened in the node details (and its review groups). */
export function markOpened(ctx, keys = []) {
  // Not deduplicated like the list's seen marks: opening again after
  // "Mark as unread" must count.
  if (keys.length && !keys.every((k) => !(needsNewKeys(ctx)?.has(k) ?? true))) setOpened(ctx, keys, true);
}

/** A count bubble span: orange while something in `items` is not opened, grey once all are. */
export function countBubbleEl(ctx, total, items, { cls = "needs-count", title } = {}) {
  const fresh = needsNewKeys(ctx);
  const b = countBubble(total, unseenCount(items, fresh), (n) => t("needs.new_n", { n }));
  return h("span", { class: `${cls} ${b.state === "seen" ? "seen" : "new"}`, dataset: { unseen: String(b.unseen) },
    title: title || (b.unseen ? t("needs.unseen_hint", { n: b.unseen }) : t("needs.all_seen_hint")) }, b.text);
}

/**
 * Marks the cards of `entries` (groupNeeds output) shown in `list` as seen
 * once `root` was on screen for a moment, and again when more rows appear.
 */
export function watchNeedsSeen(ctx, root, list, entries, { filtered = false, shownCount = null } = {}) {
  if (typeof IntersectionObserver === "undefined") return;
  let timer = 0;
  let visible = false;
  const send = () => {
    timer = 0;
    if (!visible || !root.isConnected || document.hidden) return;
    const shown = shownCount ? shownCount() : list ? list.children.length : 0;
    markNeedsSeen(ctx, needsSeenBody(entries, shown, { filtered }));
  };
  const arm = () => { clearTimeout(timer); timer = setTimeout(send, SEEN_AFTER_MS); };
  const observer = new IntersectionObserver((records) => {
    if (!root.isConnected) { observer.disconnect(); mutations?.disconnect(); clearTimeout(timer); return; }
    visible = records.some((record) => record.isIntersecting);
    if (visible) arm(); else clearTimeout(timer);
  }, { threshold: 0.1 });
  observer.observe(root);
  const mutations = list && typeof MutationObserver !== "undefined"
    ? new MutationObserver(() => { if (visible) arm(); }) : null;
  mutations?.observe(list, { childList: true });
}

export function needsProjectKey(ctx) {
  return String(ctx.S.project?.id || ctx.S.project?.name || "local");
}

// Reload the list from the server, update the topbar badge, then let each
// view that shows it redraw only itself (no full route change, so the page
// keeps its scroll position).
export async function refreshNeeds(ctx) {
  refreshAssigned(ctx);
  refreshNeedsNew(ctx);
  try {
    const data = await apiFor(ctx).project();
    ctx.S.needsYou = data.needs_you || [];
    if (data.summary && ctx.S.project) ctx.S.project = { ...ctx.S.project, ...data.summary };
    document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
    ctx.syncNeedsBadge?.();
  } catch (err) { toast(err.message, "err"); }
}

// ------------------------------------------------------- assigned to me
// Units others assigned to the person (needs-model.js assignedEntries).
// ctx.S.needsAssigned keeps the server's list; views show assignedEntries of
// it against the current Needs you list.
const assignedRequests = new Map(); // project -> request number

/** Reloads the person's assigned units (and replies), then redraws Needs you and the badge. */
export async function refreshAssigned(ctx, { remote = false } = {}) {
  refreshReplies(ctx, { remote });
  const project = ctx.S.project?.id || "";
  const request = (assignedRequests.get(project) || 0) + 1;
  assignedRequests.set(project, request);
  let items = [];
  try { items = (await apiFor(ctx).needsAssigned())?.items || []; } catch { return; /* offline or signed out: keep the list */ }
  if (request !== assignedRequests.get(project) || project !== (ctx.S.project?.id || "")) return;
  if (JSON.stringify(items) === JSON.stringify(ctx.S.needsAssigned || [])) return;
  ctx.S.needsAssigned = items;
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx, remote } }));
  ctx.syncNeedsBadge?.();
}

/** Clears one entry from Needs you (reads its notice too). */
export function clearAssigned(ctx, entry) {
  const keys = assignedClearKeys(entry);
  if (!keys.length) return;
  ctx.S.needsAssigned = dropAssigned(ctx.S.needsAssigned || [], entry.batch);
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  ctx.syncNeedsBadge?.();
  const project = ctx.S.project?.id || "";
  apiFor(ctx).markNeedsSeen({ clear: keys }).then((counts) => {
    window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project, counts } }));
  }).catch((err) => { toast(err.message, "err"); refreshAssigned(ctx); });
}

/** The "Assigned to me" block of Needs you, or null when nothing is assigned. */
export function assignedSection(ctx) {
  const entries = assignedEntries(ctx.S.needsAssigned || [], ctx.S.needsYou || []);
  if (!entries.length) return null;
  const row = (entry) => {
    // An agent's assignment by its session label (agent_labels.go).
    const by = entry.by_label ? agentNameEl(ctx, entry.by_label, entry) : entry.by_name || displayName(entry.by) || entry.by;
    const line = entry.units.length > 1 ? tWho("needs.assigned.many", by, { n: entry.units.length }, "by") : tWho("needs.assigned.one", by, {}, "by");
    return h("article", { class: `needs-assigned-row ${entry.new ? "new" : ""}`.trim(), dataset: { batch: entry.batch } },
      h("div", { class: "needs-assigned-head" },
        entry.new ? h("span", { class: "needs-assigned-new" }, t("needs.assigned.new")) : null,
        h("span", { class: "needs-assigned-by" }, ...line),
        entry.at ? h("span", { class: "needs-age", title: fmtDateTime(entry.at) }, relativeTime(entry.at)) : null,
        h("button", { class: "link needs-assigned-clear", type: "button", title: t("needs.assigned.clear_title"),
          onclick: () => clearAssigned(ctx, entry) }, t("needs.assigned.clear"))),
      h("div", { class: "needs-assigned-units" }, entry.units.map((unit) => h("button", {
        class: `needs-assigned-unit ${unit.new ? "new" : ""}`.trim(), type: "button", title: `${unit.uid} · ${unit.title}`,
        dataset: { unitRef: unit.uid }, onclick: () => ctx.openUnit(unit.uid),
      }, h("span", { class: "needs-uid" }, unit.uid), " ", unit.title))));
  };
  return h("div", { class: "needs-assigned", "aria-label": t("needs.assigned.title") },
    h("div", { class: "needs-assigned-title", title: t("needs.assigned.hint") }, t("needs.assigned.title"),
      h("span", { class: "needs-count" }, String(entries.reduce((n, e) => n + e.units.length, 0)))),
    entries.map(row));
}

// ------------------------------------------------------- replies to me
// Replies to the person's comments (needs-model.js hasReplyOn and friends).
const repliesRequests = new Map(); // project -> request number

/** Reloads the replies to the person's comments, then redraws Needs you and the badge. */
export async function refreshReplies(ctx, { remote = false } = {}) {
  const project = ctx.S.project?.id || "";
  const request = (repliesRequests.get(project) || 0) + 1;
  repliesRequests.set(project, request);
  let items = [];
  try { items = (await apiFor(ctx).needsReplies())?.items || []; } catch { return; /* older server, offline or signed out */ }
  if (request !== repliesRequests.get(project) || project !== (ctx.S.project?.id || "")) return;
  if (JSON.stringify(items) === JSON.stringify(ctx.S.needsReplies || [])) return;
  ctx.S.needsReplies = items;
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx, remote } }));
  ctx.syncNeedsBadge?.();
}

function setRepliesNow(ctx, list) {
  ctx.S.needsReplies = list;
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  ctx.syncNeedsBadge?.();
}

function dropReplyNow(ctx, key) { setRepliesNow(ctx, dropReply(ctx.S.needsReplies || [], key)); }

/** Clears one reply from Needs you (it does not come back). */
export function clearReply(ctx, reply) {
  if (!reply?.key) return;
  dropReplyNow(ctx, reply.key);
  const project = ctx.S.project?.id || "";
  apiFor(ctx).markNeedsSeen({ clear: [reply.key] }).then((counts) => {
    window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project, counts } }));
  }).catch((err) => { toast(err.message, "err"); refreshReplies(ctx); });
}

/** Marks a reply notice read or unread again (the person's seen store); read ones leave the list. */
export async function setReplyReadState(ctx, reply, read = true, { undo = false } = {}) {
  if (!reply?.key) return; noteNoticesRead(needsProjectKey(ctx), [reply], [reply.key], read);
  setRepliesNow(ctx, setReplyRead(ctx.S.needsReplies || [], reply.key, read));
  const project = ctx.S.project?.id || "";
  try {
    const counts = await apiFor(ctx).markNeedsSeen(read ? { items: [reply.key] } : { unopened: [reply.key] });
    window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project, counts } }));
    if (undo) {
      toast(t("needs.replies.read_done"), "ok", {
        action: { label: t("needs.replies.mark_unread"), onClick: () => setReplyReadState(ctx, reply, false) },
        duration: 6000,
      });
    }
  } catch (err) { toast(err.message, "err"); refreshReplies(ctx); }
}

// Several notices at once (the Review page's selection, "Mark all read"):
// one POST /api/needs/seen per 200 keys (the server's limit), the lists
// updated at once.  Replies ("c:", "m:") read leave Needs you; assignments
// ("a:") read stay without their dot; cleared, both leave.
const SEEN_BATCH = 200;

async function postSeen(ctx, field, keys) {
  let counts = null;
  for (let i = 0; i < keys.length; i += SEEN_BATCH) {
    counts = await apiFor(ctx).markNeedsSeen({ [field]: keys.slice(i, i + SEEN_BATCH) });
  }
  window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: ctx.S.project?.id || "", counts } }));
}

function noticeKeys(keys = []) {
  const set = new Set(keys);
  return { set, uids: new Set(keys.filter((k) => k.startsWith("a:")).map((k) => k.slice(2))) };
}

/** Marks these reply, mention and assignment notices read. */
export async function markNoticesRead(ctx, keys = []) {
  if (!keys.length) return;
  const { set, uids } = noticeKeys(keys); noteNoticesRead(needsProjectKey(ctx), ctx.S.needsReplies, keys);
  ctx.S.needsReplies = (ctx.S.needsReplies || []).map((r) => (set.has(r?.key) ? { ...r, new: false } : r));
  ctx.S.needsAssigned = (ctx.S.needsAssigned || []).map((b) => ({ ...b, units: (b.units || []).map((u) => (uids.has(u.uid) ? { ...u, new: false } : u)) }));
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  ctx.syncNeedsBadge?.();
  try {
    await postSeen(ctx, "items", keys);
    toast(t("needs.read_n", { n: keys.length }), "ok");
  } catch (err) { toast(err.message, "err"); }
  refreshAssigned(ctx);
}

/** Clears these notices from Needs you (they come back with a new reply or assignment). */
export async function clearNotices(ctx, keys = []) {
  if (!keys.length) return;
  const { set, uids } = noticeKeys(keys);
  ctx.S.needsReplies = (ctx.S.needsReplies || []).filter((r) => !set.has(r?.key));
  ctx.S.needsAssigned = (ctx.S.needsAssigned || []).map((b) => ({ ...b, units: (b.units || []).filter((u) => !uids.has(u.uid)) }))
    .filter((b) => (b.units || []).length);
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  ctx.syncNeedsBadge?.();
  try {
    await postSeen(ctx, "clear", keys);
    toast(t("needs.cleared_n", { n: keys.length }), "ok");
  } catch (err) { toast(err.message, "err"); }
  refreshAssigned(ctx);
}

/** "Open": reads the notice, opens the node and scrolls its comments to the reply. */
export async function openReply(ctx, reply) {
  setReplyReadState(ctx, reply, true);
  if (reply.kind === "agent_reply") { // an agent's reply to a message: its conversation
    openConversation(reply.target, { unit: reply.uid || "", projectId: ctx.S.project?.id || "", label: replyNotice(reply).who });
    return;
  }
  if (reply.type === "review_group" || /^RG-\d+$/.test(reply.uid || "")) {
    try {
      const data = await apiFor(ctx).reviewGroup(reply.uid);
      if (data?.review) reviewGroupDialog(ctx, data.review, true);
    } catch (err) {
      toast(err?.message || t("common.error"), "err");
    }
    return;
  }
  await ctx.openUnit(reply.uid, null, {
    revealPane: true,
    ...(!reply.no_comment && reply.id != null ? { focusCommentId: reply.id } : {}),
  });
}

/**
 * One reply notice as a single line: who replied, on which node, the start
 * of the reply, then Open / Reply / Mark read.  A click on the line opens
 * it like Open; Reply answers on the thread below the line.
 */
export function replyRow(ctx, reply) {
  const n = replyNotice(reply);
  const who = noticeWho(reply, displayName(reply.author) && !n.agent ? displayName(reply.author) : n.who);
  const wrap = h("div", { class: `needs-reply-row${reply.kind === "mention" ? " mention" : ""}${reply.new ? "" : " read"}`, dataset: { replyKey: reply.key, unitRef: reply.uid } });
  let box = null;
  const closeBox = () => { box?.remove(); box = null; };
  const openBox = () => {
    if (box) { box.querySelector("textarea")?.focus(); return; }
    const area = h("textarea", { class: "textarea comments-input comment-reply-input", rows: "2",
      placeholder: t("comments.reply_placeholder", { name: who }), "aria-label": t("comments.reply_to", { name: who }) });
    keepDraft(area, `board:reply:${reply.uid || ""}:${reply.id ?? reply.key ?? ""}`, ctx.S.project?.id || "");
    attachImagePaste(area, { unit: reply.uid || "", project: ctx.S.project?.id || "" });
    const send = h("button", { class: "btn sm primary", type: "button", dataset: { replyAction: "send" } }, icon("send", "sm"), t("comments.reply_send"));
    const submit = async () => {
      const trimmed = area.value.trim();
      const payload = reply.kind === "owner_notice" && reply.no_comment
        ? (trimmed ? { body: trimmed, kind: "comment" } : null)
        : replyPayload(reply, area.value);
      if (!payload) { area.focus(); return; }
      send.disabled = true;
      try {
        if (reply.kind === "agent_reply") {
          // The next message of the same conversation; the notice is read.
          await apiFor(ctx).sendAgentMessage({ body: payload.body, target: reply.target || "mine", ...(reply.uid ? { unit: reply.uid } : {}) });
          await apiFor(ctx).markNeedsSeen({ items: [reply.key] }).catch(() => {});
        } else if (reply.type === "review_group" || /^RG-\d+$/.test(reply.uid || "")) {
          await apiFor(ctx).reviewGroupComment(reply.uid, { body: payload.body });
          await apiFor(ctx).markNeedsSeen({ items: [reply.key] }).catch(() => {});
        } else {
          await apiFor(ctx).addComment(reply.uid, payload);
          if (reply.kind === "owner_notice") await apiFor(ctx).markNeedsSeen({ items: [reply.key] }).catch(() => {});
        }
        dropDraft(area);
        toast(t("needs.replies.sent"), "ok");
        closeBox();
        dropReplyNow(ctx, reply.key);
        refreshReplies(ctx);
      } catch (err) { toast(err.message, "err"); send.disabled = false; }
    };
    send.addEventListener("click", submit);
    area.addEventListener("keydown", (event) => {
      if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !isImeComposing(event)) { event.preventDefault(); submit(); }
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeBox(); }
    });
    box = h("div", { class: "comment-reply-box" }, area,
      h("div", { class: "comment-reply-actions" }, h("span", { class: "muted comments-hint" }, t("comments.reply_hint")),
        h("button", { class: "btn sm ghost", type: "button", onclick: closeBox }, t("action.cancel")), send));
    wrap.appendChild(box);
    area.focus();
  };
  const stop = (fn) => (event) => { event.stopPropagation(); fn(); };
  const ownerAction = reply.kind === "owner_notice"
    && ["accepted", "sent_back", "decided"].includes(reply.action) ? reply.action : "";
  const verbText = ownerAction ? t(`needs.replies.owner_${ownerAction}_verb`)
    : reply.kind === "mention" ? t("needs.replies.mention_verb")
      : reply.kind === "agent_reply" ? t("needs.replies.agent_verb") : t("needs.replies.verb");
  const line = h("div", {
    class: "needs-reply-line", role: "button", tabindex: "0", title: plainExcerpt(reply.body, 400),
    onclick: () => openReply(ctx, reply),
    onkeydown: (event) => { if (event.key === "Enter" && event.target === event.currentTarget) { event.preventDefault(); openReply(ctx, reply); } },
  },
    reply.new ? h("span", { class: "needs-unseen-dot", "aria-hidden": "true" }) : null,
    h("span", { class: "needs-reply-text" },
      h("b", { class: `needs-reply-who${n.agent ? " agent" : ""}` }, n.agent ? icon("cpu", "sm") : null, n.row ? agentNameEl(ctx, n.who, n.row) : who),
      h("span", { class: "needs-reply-verb" }, verbText),
      n.uid ? h("span", { class: "needs-uid" }, n.uid) : null,
      n.title ? h("span", { class: "needs-reply-title" }, n.title) : null,
      n.excerpt ? h("span", { class: "needs-reply-excerpt" }, n.excerpt) : null),
    reply.at ? h("time", { class: "needs-age", title: fmtDateTime(reply.at) }, relativeTime(reply.at)) : null,
    h("span", { class: "needs-reply-actions" },
      h("button", { class: "link", type: "button", dataset: { replyAction: "open" }, onclick: stop(() => openReply(ctx, reply)) },
        t(reply.kind === "agent_reply" ? "conv.open" : "needs.replies.open")),
      h("button", { class: "link", type: "button", dataset: { replyAction: "reply" }, onclick: stop(openBox) }, t("needs.replies.reply")), assistantUndoButton(ctx, reply, () => refreshNeeds(ctx)),
      h("button", { class: "link", type: "button", title: t("needs.replies.read_title"), dataset: { replyAction: reply.new ? "read" : "unread" },
        onclick: stop(() => setReplyReadState(ctx, reply, reply.new, { undo: reply.new && !reply.by_assistant })) }, t(reply.new ? "needs.replies.mark_read" : "needs.replies.mark_unread"))));
  wrap.appendChild(line);
  return wrap;
}

const REPLIES_FOLD = "ark.needsRepliesOpen:";

/** The "Replies to my comments" block of Needs you (unread notices only, foldable), or null. */
export function repliesSection(ctx) {
  const replies = visibleReplies(withKeptNotices(needsProjectKey(ctx), ctx.S.needsReplies || []));
  if (!replies.length) return null;
  const key = REPLIES_FOLD + needsProjectKey(ctx);
  let open = true;
  try { open = localStorage.getItem(key) !== "0"; } catch { /* storage unavailable */ }
  const list = h("div", { class: "needs-reply-list", hidden: !open }, replies.map((reply) => replyRow(ctx, reply)));
  const chevron = h("span", { class: "needs-replies-chevron" }, icon(open ? "chevron" : "chevronRight", "sm"));
  const head = h("button", {
    class: "needs-assigned-title needs-replies-head", type: "button", title: t("needs.replies.hint"), "aria-expanded": String(open),
    onclick: () => {
      open = !open;
      try { localStorage.setItem(key, open ? "1" : "0"); } catch { /* storage unavailable */ }
      list.hidden = !open;
      head.setAttribute("aria-expanded", String(open));
      chevron.replaceChildren(icon(open ? "chevron" : "chevronRight", "sm"));
    },
  }, chevron, t("needs.replies.title"), h("span", { class: "needs-count" }, String(replies.length)));
  return h("div", { class: "needs-assigned needs-replies", "aria-label": t("needs.replies.title") }, head, list);
}

// ------------------------------------------------------------- filters
// Category filters (type / kind / assignee), remembered per project and
// shared by Home and Review.  Each group is a drop-down of capsule chips
// with an "All" switch, like the Map filter rail.
let openGroup = "";

export function needsFilterFor(ctx, projectKey = needsProjectKey(ctx)) {
  const byProject = ctx.S.homeNeedsFilter ||= {};
  if (!(projectKey in byProject)) {
    let raw = {};
    try { raw = JSON.parse(localStorage.getItem(`ark.needsFilter:${projectKey}`) || "{}"); } catch { raw = {}; }
    byProject[projectKey] = normalizeNeedsFilter(raw);
  }
  return byProject[projectKey];
}

export function saveNeedsFilter(ctx, projectKey, next) {
  (ctx.S.homeNeedsFilter ||= {})[projectKey] = next;
  try { localStorage.setItem(`ark.needsFilter:${projectKey}`, JSON.stringify(next)); } catch { /* storage unavailable */ }
}

/** Closes any open filter drop-down on the next redraw. */
export function closeNeedsFilters() { openGroup = ""; }

function valueLabel(group, value) {
  if (group === "type") return typeLabel(value);
  if (group === "kind") return t(`needs.kind.${value}`);
  if (group === "branch") return value ? value.split("/").at(-1) : t("needs.branch.none");
  return value ? displayName(value) : t("assignee.none");
}

// The line group as a tree (tag-tree.js): a parent row shows or hides the
// lines below it; "" (no line) is a plain row under the tree.
function needsLineTree(values, filter, group, apply, foldKey) {
  const hidden = filter[group] || [];
  const roots = buildTagTree(values.filter((item) => item.value)
    .map((item) => ({ path: item.value, n: item.n, own: item.exact == null || item.exact > 0 })), { rolledUp: true, order: "name" });
  const all = values.map((item) => item.value);
  const loose = values.find((item) => !item.value);
  const isOn = (path) => !hidden.includes(path);
  // Lines listed only as the parent of others: hiding them changes nothing.
  const grouping = new Set(values.filter((item) => item.value && item.exact === 0).map((item) => item.value));
  const counted = values.filter((item) => !grouping.has(item.value));
  const shown = counted.filter((item) => isOn(item.value)).length;
  return tagTree({
    roots, isOn, foldKey,
    onToggle: (paths, on) => {
      const set = new Set(paths);
      const kept = hidden.filter((value) => !grouping.has(value));
      apply({ ...filter, [group]: on ? kept.filter((value) => !set.has(value)) : [...new Set([...kept, ...paths])] });
    },
    all: {
      label: t("filters.all"), checked: shown === counted.length, indeterminate: shown > 0 && shown < counted.length,
      onChange: (on) => apply(setNeedsGroupAll(filter, group, on, all)),
    },
    extra: loose ? [{
      key: "", label: t("needs.branch.none"), title: t("needs.branch.none_hint"), n: loose.n,
      on: isOn(""), toggle: () => apply(toggleNeedsValue(filter, group, "", all)),
    }] : [],
    rowMenu: (el, item) => {
      const subtree = subtreePaths(item);
      const next = (action) => {
        if (action === "only") return all.filter((value) => !subtree.includes(value));
        return needsGroupAction(filter, group, action, all, item.path)[group];
      };
      attachChipGroupMenu(el, {
        can: (action) => {
          const list = next(action);
          return list.length !== hidden.length || list.some((value) => !hidden.includes(value));
        },
        run: (action) => apply({ ...filter, [group]: next(action) }),
      });
    },
  });
}

/** The filter bar; `onChange(next)` stores and redraws; `foldKey`: where the line tree keeps its folded rows. */
export function needsFilterBar(facets, filter, onChange, { foldKey = "needs" } = {}) {
  const groupLabel = { type: t("filters.types"), kind: t("needs.filter.kind"), assignee: t("needs.filter.assignee"),
    branch: t("needs.filter.branch") };
  const bar = h("div", { class: "needs-filters", role: "group", "aria-label": t("needs.filter.label") });
  for (const group of NEEDS_FILTER_GROUPS) {
    const values = facets[group] || [];
    if (!values.length) continue;
    // Lines above others without items of their own only group them: not counted.
    const counted = group === "branch" ? values.filter((item) => !item.value || item.exact !== 0) : values;
    const hidden = (filter[group] || []).filter((value) => counted.some((item) => item.value === value));
    const shown = counted.length - hidden.length;
    const apply = (next) => {
      const pop = bar.querySelector(`.needs-filter[data-group="${group}"] .needs-filter-pop`);
      const prevTop = pop ? pop.scrollTop : 0;
      openGroup = `${foldKey}|${group}`;
      onChange(next);
      if (prevTop) {
        const nextPop = document.querySelector(`.needs-filter[data-group="${group}"][open] .needs-filter-pop`);
        if (nextPop) nextPop.scrollTop = prevTop;
      }
    };
    const allToggle = h("input", {
      type: "checkbox", checked: hidden.length === 0,
      "aria-label": `${t("filters.all")} ${groupLabel[group]}`,
      onchange: (event) => apply(setNeedsGroupAll(filter, group, event.target.checked, values.map((item) => item.value))),
    });
    allToggle.indeterminate = hidden.length > 0 && shown > 0;
    const chips = group === "branch" ? null : h("div", { class: "type-filter" }, values.map(({ value, n }) => {
      const on = !hidden.includes(value);
      const chip = h("button", {
        type: "button", class: `type-chip ${on ? "on" : ""}`.trim(), "aria-pressed": String(on),
        dataset: { group, value },
        onclick: () => apply(toggleNeedsValue(filter, group, value, values.map((item) => item.value))),
      }, group === "type" ? h("i", { style: { "--dot": typeColor(value) } }) : null,
      valueLabel(group, value), h("span", { class: "n" }, String(n)));
      // Only this / Select all / Invert (right click, long press, Alt+click).
      const all = values.map((item) => item.value);
      return attachChipGroupMenu(chip, {
        can: (action) => {
          const next = needsGroupAction(filter, group, action, all, value)[group];
          return next.length !== hidden.length || next.some((item) => !hidden.includes(item));
        },
        run: (action) => {
          const next = needsGroupAction(filter, group, action, all, value);
          apply(next);
        },
      });
    }));
    const details = h("details", {
      class: `needs-filter ${hidden.length ? "active" : ""}`.trim(), dataset: { group },
      open: openGroup === `${foldKey}|${group}` ? true : undefined,
    },
    h("summary", null, h("span", null, groupLabel[group]),
      h("b", null, hidden.length ? `${shown}/${counted.length}` : t("filters.all")), icon("chevron", "sm")),
    h("div", { class: `needs-filter-pop ${group === "branch" ? "tree" : ""}`.trim() },
      group === "branch" ? needsLineTree(values, filter, group, apply, foldKey)
        : [h("label", { class: "type-all-toggle" }, allToggle, t("filters.all")), chips]));
    details.addEventListener("toggle", () => {
      if (details.open) {
        openGroup = `${foldKey}|${group}`;
        // Keep the drop-down on screen: open it leftwards near the right edge.
        const pop = details.querySelector(".needs-filter-pop");
        pop.classList.remove("align-end");
        if (pop.getBoundingClientRect().right > document.documentElement.clientWidth - 8) pop.classList.add("align-end");
        bar.querySelectorAll("details[open]").forEach((other) => { if (other !== details) other.open = false; });
      } else if (openGroup === `${foldKey}|${group}`) openGroup = "";
    });
    bar.appendChild(details);
  }
  if (needsFilterActive(filter)) {
    bar.appendChild(h("button", { class: "link needs-filter-clear", type: "button",
      onclick: () => { openGroup = ""; onChange(normalizeNeedsFilter({})); } },
    t("filters.clear")));
  }
  return bar;
}

// Close an open filter drop-down on an outside click or Escape.
document.addEventListener("pointerdown", (event) => {
  const open = document.querySelector(".needs-filter[open]");
  if (open && !open.contains(event.target)) { open.open = false; openGroup = ""; }
});
document.addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  const open = document.querySelector(".needs-filter[open]");
  if (!open) return;
  event.stopPropagation();
  open.open = false; openGroup = ""; open.querySelector("summary")?.focus();
}, true);

// ---------------------------------------------------------------- row
// One compact row per item: kind + title + age, a two-line excerpt, small
// media thumbnails, then actions.  "Comment" leaves a note the agent reads
// without changing the status.  `select` adds a leading checkbox:
// `{ checked, onChange(checked) }`.
export function needsRow(ctx, item, { select = null, lines = [], plus = false, inline = false } = {}) {
  const kind = needsKind(item);
  const roadmapProposal = isRoadmapProposalItem(item);
  // Opens the unit, at the first place the review note points to in it.
  const first = (item.review_anchors || []).find((a) => a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === item.uid));
  const open = () => (roadmapProposal ? openRoadmapProposalCard(ctx, item) : first ? revealAnchor(ctx, first, item.uid) : ctx.openUnit(item.uid));
  const comment = h("button", { class: "btn sm ghost", type: "button", onclick: () => commentUnit(ctx, item) },
    icon("message", "sm"), t("needs.comment"));
  const reviewStage = kind === "review" ? reviewKindOf(item) : "";
  const primaryBtn = roadmapProposal ? h("button", { class: "btn sm primary", type: "button", dataset: { needsAction: "open-roadmap" }, onclick: open }, icon("route", "sm"), t("schedule.roadmap_review_open")) : kind === "decision"
    ? h("button", { class: "btn sm primary", type: "button", onclick: () => decideUnit(ctx, item) }, icon("check", "sm"), t("needs.decide"))
    : h("button", { class: "btn sm primary", type: "button", onclick: () => acceptUnit(ctx, item) }, icon("check", "sm"), t(reviewAcceptLabelKey(item)));
  const aaStrip = roadmapProposal ? null : attachNeedsAutoApproval(ctx, { uid: item.uid }, primaryBtn, kind === "decision" ? "decide" : "accept", { toast, onChanged: () => refreshNeeds(ctx) });
  const actions = roadmapProposal ? [primaryBtn] : inline ? [inlineComposer(ctx, item, kind, open)] : kind === "decision"
    ? [primaryBtn, h("button", { class: "btn sm ghost", type: "button", dataset: { needsAction: "abandon" }, onclick: () => abandonDecisionUnit(ctx, item) }, icon("x", "sm"), t("needs.abandon")), comment, askAboutDecisionButton(item), h("button", { class: "btn sm ghost", type: "button", onclick: open }, t("needs.open"))]
    : [primaryBtn, h("button", { class: "btn sm ghost", type: "button", onclick: () => sendBackUnit(ctx, item) }, icon("arrowLeft", "sm"), t("needs.send_back")), comment, h("button", { class: "btn sm ghost", type: "button", onclick: open }, t("needs.open"))];
  const media = (item.media || []).filter((m) => previewKind(m));
  // Unresolved user comments: what the agent still has to act on.
  const notes = item.comments_open || 0;
  // Previews from linked nodes are labelled; the node itself has none.
  const borrowed = !item.own_media;
  const noMedia = borrowed ? h("span", { class: "needs-no-media", title: t("needs.no_media_hint") },
    icon("image", "sm"), t("needs.no_media"),
    borrowedSources(media).length ? ` · ${t("needs.previews_from_links")}` : "") : null;
  const check = select ? h("input", {
    type: "checkbox", class: "needs-select", checked: Boolean(select.checked),
    "aria-label": t("review.select_item", { uid: item.uid, title: item.title || "" }),
    onchange: (event) => select.onChange(event.target.checked),
  }) : null;
  const keys = cardKeys(item);
  const dot = unseenDot(ctx, keys);
  const chipClass = reviewStage ? `needs-chip kind-review stage-${reviewStage}` : `needs-chip kind-${kind}`;
  const chipText = roadmapProposal ? t("schedule.roadmap_chip") : reviewStage ? t(reviewChipKey(item)) : t(`needs.kind.${kind}`);
  return attachSeenMenu(ctx, h("article", {
    class: `needs-row kind-${kind}${reviewStage ? ` stage-${reviewStage}` : ""}${roadmapProposal ? " roadmap-proposal-card" : ""} ${select?.checked ? "selected" : ""} ${dot ? "unseen" : ""}`.replace(/\s+/g, " ").trim(),
    dataset: reviewStage ? { unitRef: item.uid, needsKind: kind, reviewKind: reviewStage } : { unitRef: item.uid, needsKind: kind },
  },
    check,
    dot,
    h("span", { class: chipClass }, chipText),
    h("div", { class: "needs-main" },
      h("div", { class: "needs-line" },
        h("button", { class: "needs-title", type: "button", onclick: open, title: `${item.uid} · ${item.title}` },
          h("span", { class: "needs-uid" }, item.uid), " ", item.title),
        lineChips(ctx, lines, { plus }),
        notes ? h("span", { class: "needs-notes", title: t("needs.comments_open", { n: notes }), dataset: { open: notes } },
          icon("message", "sm"), String(notes)) : null,
        kind === "review" && item.review_round ? h("span", { class: "needs-round", dataset: { round: String(item.review_round) } },
          t("review_req.round", { n: item.review_round })) : null,
        h("span", { class: "needs-age", title: fmtDateTime(item.review_since || item.updated_at) },
          relativeTime(item.review_since || item.updated_at)),
        // The owner last, at the far right of the row.
        assigneeChip(item)),
      aaStrip,
      kind === "review" && "review_note" in item ? reviewFocus(ctx, item, open)
        : item.excerpt ? h("div", { class: "needs-excerpt", onclick: open }, item.excerpt_plain || stripMd(item.excerpt)) : null,
      kind === "review" ? previousRoundLine(item.review_prev) : null,
      kind === "review" ? changesToggle(ctx, item) : null,
      h("div", { class: "needs-foot" },
        media.length || noMedia ? h("div", { class: "needs-media-col" },
          media.length ? needsStrip(ctx, item, media) : null,
          noMedia) : null,
        h("div", { class: "needs-actions" }, actions)))), keys);
}

// Decide / accept / send back in the row itself (Home's message center):
// a one-line note that grows on focus, the decision's options as quick
// picks, Ctrl+Enter for the main action.  Same writes as the dialogs
// (a comment of kind decided / accepted / sent_back, then the status).
const decisionBodies = new Map(); // project|uid|updated_at -> options, so a redraw does not ask again

export function inlineComposer(ctx, item, kind, open) {
  const decision = kind === "decision";
  const label = decision ? t("mb.decide_placeholder") : t("mb.review_placeholder");
  const note = h("textarea", { class: "textarea needs-inline-input", rows: "1", placeholder: label, "aria-label": label });
  keepDraft(note, `note:${kind}:${item.uid}`, ctx.S.project?.id || "");
  attachImagePaste(note, { unit: item.uid, project: ctx.S.project?.id || "" });
  // The box fits its text (one line when empty); focus does not resize it.
  autoGrowTextarea(note, { max: 320 });
  const picks = h("div", { class: "needs-inline-options", hidden: true });
  if (decision) {
    const key = `${ctx.S.project?.id || ""}|${item.uid}|${item.updated_at || ""}`;
    const show = (options) => {
      const sliced = options.slice(0, 6);
      const btns = sliced.map((o) => h("button", { class: "needs-inline-option", type: "button", title: o, onclick: () => { note.value = o; note.dispatchEvent(new Event("input")); note.focus(); } }, optionMarkdownNodes(o)));
      decorateNeedsOptionButtons(ctx, item.uid, btns, sliced);
      picks.replaceChildren(...btns);
      picks.hidden = !options.length;
    };
    if (decisionBodies.has(key)) show(decisionBodies.get(key));
    else {
      apiFor(ctx).unit(item.uid).then((data) => {
        const options = decisionOptions(data?.unit?.body || "");
        decisionBodies.set(key, options);
        show(options);
      }).catch(() => { /* quick picks are optional */ });
    }
  }
  const run = (fn) => async () => {
    const buttons = [...wrap.querySelectorAll("button")];
    buttons.forEach((b) => { b.disabled = true; });
    try { await fn(); } catch (err) { toast(err.message, "err"); } finally { buttons.forEach((b) => { b.disabled = false; }); }
  };
  const write = async (commentKind, status, done, { required = false } = {}) => {
    const text = note.value.trim();
    if (required && !text) { toast(decision ? t("hc.decide_required") : t("needs.reason_required"), "err"); note.focus(); return; }
    if (text) await apiFor(ctx).addComment(item.uid, { body: text, kind: commentKind });
    if (status) await apiFor(ctx).updateUnit(item.uid, { status });
    dropDraft(note);
    toast(t(done, { uid: item.uid }), "ok");
    refreshNeeds(ctx);
  };
  const primary = decision
    ? () => write("decided", "done", "needs.decided", { required: true })
    : () => write("accepted", reviewAcceptStatus(item), reviewAcceptedToastKey(item));
  note.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !isImeComposing(event)) { event.preventDefault(); run(primary)(); }
    if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); note.blur(); note.closest(".hc-item")?.focus(); }
  });
  const btn = (text, fn, { cls = "ghost", iconName = "", action = "" } = {}) => h("button", {
    class: `btn sm ${cls} needs-act-btn`, type: "button", title: text, "aria-label": text, dataset: { inlineAction: action }, onclick: run(fn),
  }, iconName ? icon(iconName, "sm") : null, h("span", { class: "needs-act-lbl" }, text));

  const openInspectorAt = async (section) => {
    if (ctx?.openUnit && item.uid) {
      await ctx.openUnit(item.uid, null, { revealPane: true, focusSection: section });
      return;
    }
    await open();
  };
  const commentCnt = Math.max(Number(item.comments) || 0, Number(item.comments_open) || 0);
  const mediaCnt = Array.isArray(item.media) ? item.media.length : 0;
  const cachedUnit = (ctx?.S?.units || []).find((u) => u && (u.uid === item.uid || u.id === item.id));
  const initialTags = Array.isArray(item.tags) && item.tags.length
    ? item.tags
    : (Array.isArray(cachedUnit?.tags) ? cachedUnit.tags : []);
  const commentTitle = commentCnt > 0 ? t("simple_feed.comments_n", { n: commentCnt }) : t("simple_feed.modal.tab_comments");
  const attachTitle = mediaCnt > 0 ? t("simple_feed.attachments_n", { n: mediaCnt }) : t("simple_feed.modal.tab_attachments");
  const starBtn = item.uid ? createMarkerStarButton({
    ctx,
    unitUid: item.uid,
    initialTags,
    onTagsUpdated: (nextTags) => { item.tags = nextTags; },
    className: "sf-util-btn sf-star-btn needs-util-btn",
    iconSize: "sm",
  }) : null;
  const utils = item.uid ? h("div", { class: "needs-inline-utils" },
    starBtn,
    h("button", {
      class: `sf-util-btn needs-util-btn${commentCnt > 0 ? "" : " is-empty"}`,
      type: "button",
      title: commentTitle,
      "aria-label": commentTitle,
      dataset: { inlineAction: "open-comments" },
      onclick: (ev) => { ev.stopPropagation(); openInspectorAt("comments"); },
    }, icon("message", "sm"), commentCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(commentCnt)) : null),
    h("button", {
      class: `sf-util-btn needs-util-btn${mediaCnt > 0 ? "" : " is-empty"}`,
      type: "button",
      title: attachTitle,
      "aria-label": attachTitle,
      dataset: { inlineAction: "open-attachments" },
      onclick: (ev) => { ev.stopPropagation(); openInspectorAt("media"); },
    }, icon("paperclip", "sm"), mediaCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(mediaCnt)) : null)) : null;

  const primaryInlineBtn = decision ? btn(t("needs.decide"), primary, { cls: "primary", iconName: "check", action: "decide" }) : btn(t(reviewAcceptLabelKey(item)), primary, { cls: "primary", iconName: "check", action: "accept" });
  attachNeedsAutoApproval(ctx, { uid: item.uid }, primaryInlineBtn, decision ? "decide" : "accept");
  const wrap = h("div", { class: "needs-inline" }, picks, note, h("div", { class: "needs-inline-actions" }, primaryInlineBtn,
    decision ? btn(t("needs.abandon"), () => write("sent_back", "abandoned", "needs.abandoned", { optional: true }), { iconName: "x", action: "abandon" }) : btn(t("needs.send_back"), () => write("sent_back", reviewSendBackStatus(item), "needs.sent_back", { required: true }), { iconName: "arrowLeft", action: "send-back" }),
    btn(t("needs.comment"), () => write("comment", null, "needs.commented", { required: true }), { iconName: "pen", action: "comment" }),
    decision ? askAboutDecisionButton(item, { compact: true }) : null, utils,
    h("span", { class: "needs-inline-hint muted" }, t("hc.submit_hint"))));
  return wrap;
}

export function stripMd(text) {
  return String(text || "")
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/^\s{0,3}(#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)/gm, "")
    .replace(/(\*\*|__|`|~~)/g, "")
    .replace(/\s+/g, " ").trim();
}

// Every preview, newest first, in one horizontal strip.  Clicking a thumbnail opens the media lightbox the
// graph uses for card thumbnails (zoomable images, video player, prev/next
// across every preview of the card, borrowed ones included, in strip order).
// Images show the server's small thumbnail (thumb_url), videos their poster
// frame (poster_url) as an image: no <video> element until the lightbox
// plays one.  Without a poster, a video element loads its first frame only
// once it is on screen (a hidden or scrolled-away row loads nothing): every
// review of a project with hundreds of videos each starting a media player
// froze the page.
function openLightboxMedia(item) {
  const src = mediaUrl(item);
  if (src) window.open(src, "_blank", "noopener");
}

function needsStrip(ctx, item, media) {
  const preview = (index) => openMediaLightbox({
    items: needsLightboxItems(media, (uid) => t("needs.from", { uid })),
    index, title: item.title || item.uid || "", srcOf: mediaUrl, onOpen: openLightboxMedia, onEdit: ctx?.openInEditor ? (m) => ctx.openInEditor(mediaSource(m, null), { preview: true }) : undefined,
  });
  const strip = h("div", { class: "needs-media" }, media.map((m, index) => needsThumb(ctx, m, index, preview)));
  strip.addEventListener("wheel", (event) => stripWheel(strip, event), { passive: false });
  for (const video of strip.querySelectorAll("video[data-src]")) observeVideo(video);
  return strip;
}

/**
 * The mouse wheel scrolls a preview strip sideways while it can move; at
 * either end the wheel goes back to the page, so a strip never traps it.
 * Returns true when the strip took the wheel.
 */
export function stripWheel(strip, event) {
  if (event.ctrlKey || Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return false;
  const max = strip.scrollWidth - strip.clientWidth;
  if (max <= 1) return false;
  const step = event.deltaMode === 1 ? event.deltaY * 16 : event.deltaMode === 2 ? event.deltaY * strip.clientWidth : event.deltaY;
  if ((step < 0 && strip.scrollLeft <= 0) || (step > 0 && strip.scrollLeft >= max - 1)) return false;
  event.preventDefault();
  strip.scrollLeft = Math.max(0, Math.min(max, strip.scrollLeft + step));
  return true;
}

// One observer for every lazy video on the page (root: the viewport, so a
// thumbnail clipped by its strip or in a hidden row does not count).
let videoObserver = null;
function observeVideo(video) {
  if (typeof IntersectionObserver === "undefined") { loadVideo(video); return; }
  videoObserver ||= new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue;
      videoObserver.unobserve(entry.target);
      loadVideo(entry.target);
    }
  }, { rootMargin: "200px 160px" });
  videoObserver.observe(video);
}

function loadVideo(video) {
  if (!video.dataset.src) return;
  video.src = video.dataset.src;
  video.removeAttribute("data-src");
}

/** The image a thumbnail shows: thumb_url / poster_url when the server has one. */
export function thumbSource(media, kind = previewKind(media)) {
  const own = kind === "image" ? media.thumb_url : media.poster_url;
  if (own && own !== media.raw_url) return authenticatedUrl(own);
  return kind === "image" ? mediaUrl(media) : "";
}

function needsThumb(ctx, media, index, preview) {
  const kind = previewKind(media);
  const src = mediaUrl(media);
  const label = media.caption || media.from?.title || media.kind || "";
  const from = media.from ? t("needs.from", { uid: media.from.uid }) : "";
  const title = [label, from].filter(Boolean).join(" · ");
  const still = thumbSource(media, kind);
  const lazyVideo = () => h("video", { "data-src": `${src}#t=0.1`, muted: true, playsinline: true, preload: "metadata" });
  let stage;
  if (kind === "image") {
    stage = h("img", { src: still, alt: label, loading: "lazy", decoding: "async", fetchpriority: "low" });
    // A thumbnail the server could not make: try original, else fall back to extension badge (never "?").
    let triedOrig = still === src;
    stage.addEventListener("error", () => {
      if (!triedOrig) {
        triedOrig = true;
        stage.src = src;
        return;
      }
      const extInfo = fileExtensionInfo(media);
      stage.replaceWith(h("span", { class: `needs-thumb-file is-ext-${extInfo.kind}` },
        h("span", { class: "sf-file-ext-badge" }, extInfo.label)));
    });
  } else if (kind === "video") {
    const poster = still ? h("img", { src: still, alt: label, loading: "lazy", decoding: "async" }) : lazyVideo();
    stage = h("span", { class: "needs-video" }, poster, h("span", { class: "needs-play", "aria-hidden": "true" }, icon("play", "sm")));
    if (src) attachVideoPreview(stage, { src, poster: still });
    if (still) { poster.addEventListener("error", () => { const video = lazyVideo(); poster.replaceWith(video); observeVideo(video); }, { once: true }); }
  } else {
    const extInfo = fileExtensionInfo(media);
    stage = h("span", { class: `needs-thumb-file is-ext-${extInfo.kind}` }, h("span", { class: "sf-file-ext-badge" }, extInfo.label));
  }
  const thumb = h("button", {
    class: `needs-thumb kind-${kind}${media.new ? " is-new" : ""}`, type: "button",
    title: media.new ? `${title} · ${t("review_req.new_media")}` : title,
    "aria-label": kind === "video" ? `${t("needs.play_video")}: ${title}` : title,
    onclick: () => preview(index),
  }, stage, media.new ? h("span", { class: "needs-new-badge" }, t("review_req.new_badge")) : null,
  h("span", { class: "needs-thumb-cap" }, label || from));
  if (kind === "image") attachImageContextMenu(thumb, () => ({ src: mediaUrl(media), kind: "image", caption: label }));
  if (!media.from) return thumb;
  // Borrowed from a linked node: say which, and link to it.
  const pid = ctx.S.project?.id || "";
  const href = `?${pid ? `project=${encodeURIComponent(pid)}&` : ""}unit=${encodeURIComponent(media.from.uid)}#/home`;
  return h("span", { class: "needs-thumb-wrap borrowed" }, thumb,
    h("a", {
      class: "needs-from", href,
      title: t("needs.from_title", { uid: media.from.uid, title: media.from.title || "" }),
      dataset: { unitRef: media.from.uid, ...(pid ? { project: pid } : {}) },
      onclick: (event) => { event.preventDefault(); ctx.openUnit(media.from.uid); },
    }, from));
}

// ------------------------------------------------------------ dialogs
// Each action writes one comment row on the unit (kind comment / sent_back /
// decided / accepted) and, except a plain comment, then sets the status.
// Comments are their own entries on the node, so agents rewriting the body
// cannot lose them; agents read the unresolved ones before they resume.
async function earlierComments(ctx, item) {
  try { return (await apiFor(ctx).unit(item.uid)).unit?.comments || []; } catch { return []; }
}

export function noteDialog(ctx, item, {
  title, action, label, kind, status, done, options = [], history = [], placeholder = "", optional = false, initial = "", onDone = null,
}) {
  const input = h("textarea", { class: "textarea", style: { minHeight: "72px" }, placeholder: placeholder || label, "aria-label": label, "data-mentions": "" });
  input.value = initial;
  attachImagePaste(input, { unit: item.uid, project: ctx.S.project?.id || "" });
  const threads = threadComments(history).slice(-5);
  const project = ctx.S.project?.id || "";
  const line = (c) => h("div", { class: `needs-history-item kind-${c.kind}${c.resolved ? " resolved" : ""}` },
    h("b", null, `${t(`comments.kind.${c.kind}`)} · ${displayName(authorName(c)) || t(`comments.author.${c.kind === "agent_reply" ? "agent" : "user"}`)} · ${fmtDate(c.created_at)}`),
    commentBody(c.body, { project }));
  const past = threads.length ? h("div", { class: "needs-history" },
    h("div", { class: "muted" }, t("needs.previous_notes")),
    threads.map((thread) => h("div", { class: "needs-history-thread" },
      line(thread.comment),
      thread.replies.map((reply) => h("div", { class: "needs-history-reply" }, line(reply)))))) : null;
  const optBtns = options.map((option) => h("button", { class: "btn sm ghost", type: "button", onclick: () => { input.value = option; input.focus(); } }, optionMarkdownNodes(option)));
  decorateNeedsOptionButtons(ctx, item?.uid, optBtns, options);
  const picks = options.length ? h("div", { class: "needs-options" }, optBtns) : null;
  openModal({
    title,
    body: h("div", null,
      past,
      h("div", { class: "field" }, h("label", null, label), picks, input)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: action, primary: true,
        onClick: async () => {
          const text = input.value.trim();
          if (!text && !optional) { toast(t("needs.reason_required"), "err"); input.focus(); return false; }
          try {
            if (text) await apiFor(ctx).addComment(item.uid, { body: text, kind });
            if (status) await apiFor(ctx).updateUnit(item.uid, { status });
            toast(t(done, { uid: item.uid }), "ok");
          } catch (err) { toast(err.message, "err"); return false; }
          onDone?.();
          refreshNeeds(ctx);
        },
      },
    ],
  });
}

// Approve (plan -> active) or Accept (delivery -> done); the note is optional.
export async function acceptUnit(ctx, item, { initial = "", onDone = null } = {}) {
  noteDialog(ctx, item, {
    title: t(reviewAcceptTitleKey(item), { uid: item.uid }), action: t(reviewAcceptLabelKey(item)), label: t(reviewAcceptNoteKey(item)),
    kind: "accepted", status: reviewAcceptStatus(item), done: reviewAcceptedToastKey(item), optional: true,
    history: await earlierComments(ctx, item), initial, onDone,
  });
}

export async function sendBackUnit(ctx, item, { initial = "", onDone = null } = {}) {
  noteDialog(ctx, item, {
    title: t("needs.send_back_title", { uid: item.uid }), action: t("needs.send_back"), label: t("needs.send_back_reason"),
    kind: "sent_back", status: reviewSendBackStatus(item), done: "needs.sent_back", history: await earlierComments(ctx, item),
    initial, onDone,
  });
}

export const abandonDecisionUnit = (ctx, item, opts = {}) => noteDialog(ctx, item, { title: t("needs.abandon_title", { uid: item.uid }), action: t("needs.abandon"), label: t("needs.abandon_reason"), kind: "sent_back", status: "abandoned", done: "needs.abandoned", optional: true, ...opts });
export async function decideUnit(ctx, item) {
  let unit = null;
  try { unit = (await apiFor(ctx).unit(item.uid)).unit; } catch { /* quick picks are optional */ }
  noteDialog(ctx, item, {
    title: t("needs.decide_title", { uid: item.uid }), action: t("needs.decide"), label: t("needs.decide_answer"),
    kind: "decided", status: "done", done: "needs.decided", options: decisionOptions(unit?.body),
    history: unit?.comments || [],
  });
}

// A comment keeps the status.
export async function commentUnit(ctx, item) {
  noteDialog(ctx, item, {
    title: t("needs.comment_title", { uid: item.uid }), action: t("needs.comment_save"), label: t("needs.comment_label"),
    kind: "comment", status: null, done: "needs.commented", history: await earlierComments(ctx, item),
    placeholder: t("needs.comment_placeholder"),
  });
}

/**
 * Applies one note (comment kind `kind`) and optionally a status to each item,
 * a few at a time, then shows a toast: `doneKey`/`failedKey` with {n, failed}.
 * With a status, the toast offers Undo, which puts each previous status back.
 * Resolves to runBatch's `{ done, failed }`.
 */
export async function applyToEach(ctx, items, { note = "", kind = "comment", status = null, doneKey, failedKey }) {
  const result = await runBatch(items, async (item) => {
    if (note) await apiFor(ctx).addComment(item.uid, { body: note, kind });
    const nextStatus = typeof status === "function" ? status(item) : status;
    if (nextStatus) await apiFor(ctx).updateUnit(item.uid, { status: nextStatus });
  });
  const { done, failed } = result;
  const undo = status && done.length ? {
    label: t("home.start.undo"),
    onClick: async () => {
      await runBatch(done, (item) => apiFor(ctx).updateUnit(item.uid, { status: item.status || "review" }));
      refreshNeeds(ctx);
    },
  } : null;
  if (failed.length) toast(t(failedKey, { n: done.length, failed: failed.length }), "err", { action: undo, duration: 8000 });
  else toast(t(doneKey, { n: done.length }), "ok", { action: undo, duration: 8000 });
  refreshNeeds(ctx);
  return result;
}

// Accept several reviews at once (Home): all shown reviews start selected;
// an optional note goes to each.  Undo puts the previous statuses back.
export function bulkAcceptDialog(ctx, items) {
  const boxes = items.map((item) => h("input", { type: "checkbox", checked: true, value: item.uid }));
  const count = h("span", { class: "muted needs-bulk-count" });
  const all = h("input", { type: "checkbox", checked: true });
  const selected = () => items.filter((_, i) => boxes[i].checked);
  const sync = () => {
    const n = selected().length;
    count.textContent = t("needs.bulk_selected", { n });
    all.checked = n === items.length;
    all.indeterminate = n > 0 && n < items.length;
  };
  boxes.forEach((box) => box.addEventListener("change", sync));
  all.addEventListener("change", () => { boxes.forEach((box) => { box.checked = all.checked; }); sync(); });
  const note = h("textarea", { class: "textarea", style: { minHeight: "56px" }, placeholder: t("needs.bulk_note"), "aria-label": t("needs.bulk_note"), "data-mentions": "", "data-project": ctx.S.project?.id || "" });
  attachImagePaste(note, { project: ctx.S.project?.id || "" }); // one note for several units: an image of the project
  sync();
  openModal({
    title: t("needs.bulk_title"),
    body: h("div", { class: "needs-bulk-dialog" },
      h("p", { class: "muted" }, t("needs.bulk_hint")),
      h("div", { class: "needs-bulk-head" }, h("label", null, all, t("needs.bulk_all")), count),
      h("div", { class: "needs-bulk-list" }, items.map((item, i) => h("label", { class: "needs-bulk-row", title: `${item.uid} · ${item.title}` },
        boxes[i], h("span", { class: "needs-uid" }, item.uid), h("span", { class: "needs-bulk-title" }, item.title)))),
      h("div", { class: "field" }, h("label", null, t("needs.bulk_note")), note)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("needs.bulk_action"), primary: true,
        onClick: async () => {
          const chosen = selected();
          if (!chosen.length) { toast(t("needs.bulk_none"), "err"); return false; }
          await applyToEach(ctx, chosen, {
            note: note.value.trim(), kind: "accepted", status: (item) => reviewAcceptStatus(item), doneKey: "needs.bulk_done", failedKey: "needs.bulk_failed",
          });
        },
      },
    ],
  });
}

// ------------------------------------------------------ review requests
// What to look at (the review note with its anchors, else the newest part of
// the body), the previous round's feedback and the changes since the
// person last decided (server: store/reviewrounds.go).

export function noteBlock(ctx, note, selfUid, anchors = [], opts = {}) {
  const byRaw = new Map((anchors || []).map((a) => [a.raw, a]));
  const mediaById = new Map();
  for (const m of opts.media || []) {
    if (m && m.id != null) mediaById.set(Number(m.id), m);
  }
  const project = opts.project || (ctx?.base && ctx.S?.project?.id !== ctx.base.S?.project?.id ? ctx.S?.project?.id || "" : "");
  const richOpts = project ? { project } : {};
  const nodes = richNoteParts(note).map((part) => {
    if (part.markdown != null) return inlineRichText(part.markdown, richOpts);
    const resolved = { ...part.anchor, ...(byRaw.get(part.anchor.raw) || {}) };
    if (resolved.kind === "media" && !resolved.media_item && resolved.media != null) {
      const matched = mediaById.get(Number(resolved.media));
      if (matched) {
        resolved.media_item = {
          id: matched.id,
          raw_url: matched.raw_url || matched.url,
          caption: matched.caption || "",
          preview_kind: matched.isVideo ? "video" : (matched.isImage ? "image" : ""),
          unit: selfUid || "",
        };
      } else {
        const rawUrl = project
          ? `/api/media/${encodeURIComponent(String(resolved.media))}/raw?ark_project=${encodeURIComponent(project)}`
          : `/api/media/${encodeURIComponent(String(resolved.media))}/raw`;
        resolved.media_item = {
          id: resolved.media,
          raw_url: rawUrl,
          caption: resolved.label || "",
          preview_kind: resolved.start != null ? "video" : "image",
          unit: selfUid || "",
        };
      }
    }
    const chip = anchorChip(ctx, resolved, selfUid);
    if (part.wrap === "strong") return h("strong", null, chip);
    if (part.wrap === "em") return h("em", null, chip);
    if (part.wrap === "del") return h("del", null, chip);
    return chip;
  });
  return nodes;
}

// A heading anchor whose slug no longer matches but the server resolved to
// the closest heading (`approx`) is a working link with a hint; only one
// with no plausible heading is shown broken.
export function anchorChip(ctx, anchor, selfUid = "") {
  const broken = anchor.ok === false;
  const label = anchorLabel(anchor, selfUid);
  const nearest = !broken && anchor.approx ? t("review_req.anchor_nearest", { heading: anchor.heading || anchor.slug }) : "";
  return h("button", {
    class: `review-anchor kind-${anchor.kind}${broken ? " broken" : ""}${nearest ? " approx" : ""}`, type: "button",
    title: broken ? `${anchor.raw} · ${anchor.problem || t("review_req.anchor_missing")}` : nearest ? `${anchor.raw} · ${nearest}` : anchor.raw,
    dataset: { anchor: anchor.raw },
    onclick: (event) => { event.stopPropagation(); revealAnchor(ctx, anchor, selfUid); },
  }, icon(anchor.kind === "media" ? (anchor.start != null ? "play" : "image") : "link", "sm"), label);
}

function reviewFocus(ctx, item, open) {
  const text = reviewCardText(item, t);
  if (text.note) {
    const noteTextEl = h("span", { class: "needs-note-text" }, noteBlock(ctx, text.note, item.uid, item.review_anchors, { media: item.media }));
    queueMicrotask(() => typesetMath(noteTextEl));
    return h("div", { class: "needs-note", dataset: { note: "1" } },
      h("b", { class: "needs-note-label" }, text.lead),
      noteTextEl);
  }
  const focus = text.focus || stripMd(item.excerpt);
  return h("div", { class: "needs-note missing", dataset: { note: "0" } },
    h("span", { class: "needs-note-label" }, text.lead),
    focus ? h("span", { class: "needs-excerpt", onclick: open }, focus) : null);
}

function previousRoundLine(prev) {
  if (!prev || (!prev.outcome && !(prev.comments || []).length)) return null;
  const outcome = prev.outcome ? t(reviewOutcomeLabelKey(prev.outcome, prev)) : "";
  const comments = (prev.comments || []).slice(-3);
  return h("div", { class: "needs-prev", dataset: { open: String(prev.open || 0) } },
    h("span", { class: "needs-prev-head" },
      prev.round ? t("review_req.prev_round", { n: prev.round }) : t("review_req.prev_feedback"),
      outcome ? ` · ${outcome}` : ""),
    comments.map((c) => h("span", {
      class: `needs-prev-item ${c.resolved ? "resolved" : "open"}`,
      title: `${displayName(authorName(c)) || ""} · ${fmtDateTime(c.created_at)}`,
    }, h("i", { "aria-label": c.resolved ? t("review_req.resolved") : t("review_req.unresolved") },
      c.resolved ? "✓" : "●"), " ", stripMd(c.body))));
}

function changesLabel(changes, base) { return changesText(changes, base, t); }

function clearEl(el) { while (el.firstChild) el.firstChild.remove(); }

// A toggle under the card: loads the line diff on first open.
function changesToggle(ctx, item) {
  const sum = changeSummary(item.review_changes);
  if (!sum) return null;
  const panel = h("div", { class: "needs-diff", hidden: true });
  let loaded = false;
  const button = h("button", {
    class: `link needs-changes ${sum.empty ? "empty" : ""}`.trim(), type: "button", "aria-expanded": "false",
    disabled: sum.empty, dataset: { added: String(sum.added), removed: String(sum.removed), media: String(sum.media) },
    onclick: async () => {
      const open = panel.hidden;
      panel.hidden = !open;
      button.setAttribute("aria-expanded", String(open));
      if (!open || loaded) return;
      loaded = true;
      panel.append(h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
      try {
        const info = await apiFor(ctx).unitReview(item.uid);
        clearEl(panel);
        panel.append(diffView(ctx, info));
      } catch (err) {
        clearEl(panel);
        panel.append(h("div", { class: "empty sm" }, t("error.load"), " ", err.message));
        loaded = false;
      }
    },
  }, icon("clock", "sm"), changesLabel(item.review_changes, item.review_base));
  return h("div", { class: "needs-changes-wrap" }, button, panel);
}

/** The line diff and the new attachments of a review (GET .../review). */
export function diffView(ctx, info) {
  const blocks = diffBlocks(info?.diff?.hunks);
  const media = (info?.media_new || []).filter((m) => previewKind(m));
  const body = h("div", { class: "review-diff" });
  const project = ctx.S.project?.id || "";
  appendFolded(body, blocks.map((block) => {
    if (block.op === "skip") return h("div", { class: "review-diff-skip" }, t("review_req.unchanged_lines", { n: block.n }));
    if (block.op === "add") return h("div", { class: "review-diff-add" }, richText(block.text, project ? { project } : {}));
    if (block.op === "del") return h("div", { class: "review-diff-del" }, block.text);
    return h("div", { class: "review-diff-same" }, block.text);
  }), { limit: 40 }); // a long diff folds instead of scrolling inside the page
  if (!blocks.length) body.append(h("div", { class: "empty sm" }, t("review_req.no_text_changes")));
  return h("div", { class: "review-diff-wrap" }, body,
    media.length ? h("div", { class: "review-diff-media" },
      h("div", { class: "muted" }, t("review_req.new_files", { n: media.length })),
      needsStrip(ctx, { uid: info.uid, title: info.title }, media)) : null);
}

// ----------------------------------------------------- anchor navigation
// Opens the unit an anchor points to and scrolls its panel to the heading
// or {#id} block, with a short highlight; media anchors open the lightbox
// (videos at the given time, paused at the end of a range).
export async function revealAnchor(ctx, anchor, selfUid = "") {
  if (anchor.kind === "media") { openMediaAnchor(anchor, ctx); return; }
  const uid = anchorUnit(anchor, selfUid);
  if (!uid) return;
  const crossProject = Boolean(ctx?.base && ctx.base.S?.project?.id !== ctx.S?.project?.id);
  await ctx.openUnit(uid, null, { readOnly: true, revealPane: true });
  if (anchor.kind !== "heading" || !anchor.slug) return;
  const deadline = Date.now() + (crossProject ? 8000 : 2500);
  const all = () => [...document.querySelectorAll(".drawer [data-anchor], .nd-preview [data-anchor], .editor-node-preview [data-anchor]")];
  const find = () => all().find((el) => el.dataset.anchor === anchor.slug);
  let target = find();
  while (!target && Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 80));
    target = find();
  }
  if (!target) {
    // The body changed since: the closest heading the link still means.
    const els = all();
    const hit = resolveHeadingAnchor(anchor.slug, anchor.label || "", els.map((el) => ({
      id: el.dataset.anchor, text: /^H[1-6]$/.test(el.tagName) ? el.textContent.trim() : "",
    })));
    target = hit ? els.find((el) => el.dataset.anchor === hit.id) : null;
    if (target) toast(t("review_req.anchor_nearest", { heading: hit.text || hit.id }));
  }
  if (!target) { toast(t("review_req.anchor_missing"), "err"); return; }
  // Kept under the panel's top while images and diagrams above it load.
  const slug = target.dataset.anchor;
  revealElement(() => all().find((el) => el.dataset.anchor === slug) || target, { flashClass: "anchor-flash", flashMs: 2000 });
}

export function openMediaAnchor(anchor, ctx = null) {
  const item = anchor.media_item;
  if (!item) { toast(t("review_req.anchor_missing"), "err"); return; }
  const detected = item.preview_kind || previewKind(item) || mediaLightboxKind(item);
  const kind = detected !== "file" ? detected : (anchor.start != null ? "video" : (item.is_image === false || item.url ? "file" : "image"));
  const timeLabel = anchor.start != null
    ? `${clockLabel(anchor.start)}${anchor.end != null ? `–${clockLabel(anchor.end)}` : ""}`
    : "";
  openMediaLightbox({
    items: [{ ...item, kind, startTime: anchor.start, endTime: anchor.end, timeLabel }],
    index: 0, title: item.caption || item.unit || "", srcOf: mediaUrl, onOpen: openLightboxMedia, onEdit: ctx?.openInEditor ? (m) => ctx.openInEditor(mediaSource(m, null), { preview: true }) : undefined,
  });
  if (kind !== "video" || anchor.start == null) return;
  const seek = (tries = 0) => {
    const videos = [...document.querySelectorAll(".iv-media-overlay video, .iv-overlay video")];
    const video = videos[videos.length - 1];
    if (!video) { if (tries < 30) setTimeout(() => seek(tries + 1), 60); return; }
    if (timeLabel) video.title = timeLabel;
    if (video.dataset.anchorSeekBound) return;
    video.dataset.anchorSeekBound = "1";
    const start = () => { video.currentTime = anchor.start; video.play?.()?.catch?.(() => {}); };
    if (video.readyState >= 1) start(); else video.addEventListener("loadedmetadata", start, { once: true });
    if (anchor.end != null) {
      const stop = () => {
        if (video.currentTime >= anchor.end) { video.pause(); video.removeEventListener("timeupdate", stop); }
      };
      video.addEventListener("timeupdate", stop);
    }
  };
  seek();
}

// ------------------------------------------------------------ cards
// The list as cards: single items, units of one delivery shown together
// (needs-model.js groupNeeds) and review groups agents submitted.
// `select` (Review page): `{ has(uid), onChange(uids, on) }`.
export function needsCards(ctx, items, { select = null } = {}) {
  return groupNeeds(items).map((entry) => needsEntryCard(ctx, entry, { select }));
}

/** The card for one groupNeeds() entry. */
export function needsEntryCard(ctx, entry, { select = null, lines = null, plus = false, inline = false } = {}) {
  if (entry.kind === "group") return deliveryCard(ctx, entry, { select });
  if (entry.item.kind === "review_group") return reviewGroupCard(ctx, entry.item);
  // `lines`: the line chips to show (default: the item's own lines).
  const shown = lines || (Array.isArray(entry.item.branches) ? entry.item.branches : []);
  return needsRow(ctx, entry.item, select ? {
    lines: shown, plus, inline, select: { checked: select.has(entry.item.uid), onChange: (on) => select.onChange([entry.item.uid], on) },
  } : { lines: shown, plus, inline });
}

// One compact row per member: uid, the claim, its headline number, the
// independent review verdict, what changed; clicking opens the member at
// the first place its note points to.
function memberTable(ctx, members, { outcome = false, reviewKind = "" } = {}) {
  return h("div", { class: "needs-members", role: "table" }, members.map((m) => {
    const anchors = m.review_anchors || m.anchors || [];
    const first = anchors.find((a) => a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === m.uid));
    const open = () => (first ? revealAnchor(ctx, first, m.uid) : ctx.openUnit(m.uid));
    const changes = changeSummary(m.review_changes || m.changes);
    const number = keyNumber(m.title);
    const note = m.note || m.review_note || "";
    // The whole row opens the member (a phone has no hover target for the
    // narrow title button); anchors and buttons inside keep their own action.
    const onRow = (event) => { if (!event.target.closest?.("button, a, .review-anchor")) open(); };
    return h("div", { class: `needs-member${m.outcome ? ` outcome-${m.outcome}` : ""}`, role: "row", dataset: { unitRef: m.uid }, onclick: onRow },
      h("button", { class: "needs-member-open", type: "button", onclick: open, title: `${m.uid} · ${m.title}` },
        h("span", { class: "needs-uid" }, m.uid),
        outcome && m.outcome ? h("span", { class: `needs-chip outcome-${m.outcome}` }, t(reviewOutcomeLabelKey(m.outcome, m.review_kind || reviewKind))) : null,
        h("span", { class: "needs-member-title" }, m.title)),
      h("span", { class: "needs-member-number", title: number ? t("review_req.key_number") : undefined }, number),
      h("span", { class: "needs-member-verdict", title: m.verdict ? t("review_req.verdict") : undefined }, m.verdict || ""),
      h("span", { class: "needs-member-changes", title: changes ? changesLabel(m.review_changes || m.changes, m.review_base || m.base) : undefined },
        changes && !changes.empty ? `+${changes.added} −${changes.removed}${changes.media ? ` · ${t("review_req.new_files", { n: changes.media })}` : ""}` : ""),
      note ? h("span", { class: "needs-member-note" }, noteBlock(ctx, note, m.uid, anchors)) : null);
  }));
}

function explainLine(group) {
  const why = groupExplain(group);
  const parts = [];
  if (why.parents.length) parts.push(t("review_req.why_parent", { uid: why.parents.join(", ") }));
  if (why.linked) parts.push(t("review_req.why_linked"));
  if (why.delivery) parts.push(t("review_req.why_delivery", { name: why.delivery.replace(/^(branch|commit):/, "") }));
  else parts.push(t("review_req.why_window", { n: Math.max(1, why.minutes) }));
  return h("div", { class: "needs-group-why", title: t("review_req.why_hint") }, icon("info", "sm"), parts.join(" · "));
}

function groupCountLabel(members) {
  const types = new Set(members.map((m) => m.type));
  return types.size === 1
    ? t("review_req.n_of_type", { n: members.length, type: typeLabel([...types][0]) })
    : t("review_req.n_units", { n: members.length });
}

// Units of one delivery that each went to review on their own.
function deliveryCard(ctx, group, { select = null } = {}) {
  const members = group.members;
  const uids = members.map((m) => m.uid);
  const expanded = h("div", { class: "needs-group-rows", hidden: true });
  let built = false;
  const label = h("span", null, t("review_req.one_by_one"));
  const toggle = h("button", {
    class: "btn sm ghost needs-group-expand", type: "button", "aria-expanded": "false",
    onclick: () => {
      const open = expanded.hidden;
      expanded.hidden = !open;
      toggle.setAttribute("aria-expanded", String(open));
      label.textContent = open ? t("review_req.collapse") : t("review_req.one_by_one");
      if (open && !built) {
        built = true;
        expanded.append(...members.map((m) => needsRow(ctx, m, select ? {
          select: { checked: select.has(m.uid), onChange: (on) => select.onChange([m.uid], on) },
        } : {})));
      }
    },
  }, icon("list", "sm"), label);
  const all = select ? h("input", {
    type: "checkbox", class: "needs-select", checked: uids.every((uid) => select.has(uid)),
    "aria-label": t("review.select_item", { uid: group.title, title: groupCountLabel(members) }),
    onchange: (event) => select.onChange(uids, event.target.checked),
  }) : null;
  if (all) all.indeterminate = !all.checked && uids.some((uid) => select.has(uid));
  const newest = members.reduce((max, m) => ((m.review_since || m.updated_at || "") > max ? (m.review_since || m.updated_at) : max), "");
  const keys = [...new Set(members.flatMap((m) => cardKeys(m)))];
  const dot = unseenDot(ctx, keys);
  return attachSeenMenu(ctx, h("article", {
    class: `needs-row needs-group kind-review ${dot ? "unseen" : ""}`.trim(), dataset: { unitRef: group.primary.uid, needsKind: "review", group: group.key },
  },
  all,
  dot,
  h("span", { class: "needs-chip kind-review" }, t("review_req.delivery")),
  h("div", { class: "needs-main" },
    h("div", { class: "needs-line" },
      h("button", {
        class: "needs-title", type: "button", title: group.parent ? `${group.parent.uid} · ${group.parent.title}` : group.title,
        onclick: () => ctx.openUnit(group.parent?.uid || group.primary.uid),
      }, group.title, " ", h("span", { class: "needs-group-count" }, `· ${groupCountLabel(members)}`)),
      h("span", { class: "needs-age", title: fmtDateTime(newest) }, relativeTime(newest))),
    explainLine(group),
    memberTable(ctx, members),
    h("div", { class: "needs-foot" },
      h("div", { class: "needs-actions" },
        h("button", { class: "btn sm primary", type: "button", onclick: () => groupDecideDialog(ctx, { title: group.title, members, accept: true }) },
          icon("check", "sm"), t("review_req.accept_all")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => groupDecideDialog(ctx, { title: group.title, members, accept: false }) },
          icon("arrowLeft", "sm"), t("needs.send_back")),
        toggle)),
    expanded)), keys);
}

// Accept / send back several members (a fallback group): the checked ones
// take the action; the others stay as they are.
function groupDecideDialog(ctx, { title, members, accept }) {
  const boxes = members.map((m) => h("input", { type: "checkbox", checked: true, value: m.uid }));
  const label = accept ? t("needs.bulk_note") : t("review.reason_each");
  const note = h("textarea", { class: "textarea", style: { minHeight: "56px" }, placeholder: label, "aria-label": label, "data-mentions": "", "data-project": ctx.S.project?.id || "" });
  attachImagePaste(note, { project: ctx.S.project?.id || "" });
  openModal({
    title: `${accept ? t("review_req.accept_all") : t("needs.send_back")} · ${title}`,
    body: h("div", { class: "needs-bulk-dialog" },
      h("p", { class: "muted" }, accept ? t("review_req.accept_all_hint") : t("review_req.send_back_hint")),
      h("div", { class: "needs-bulk-list" }, members.map((m, i) => h("label", { class: "needs-bulk-row", title: `${m.uid} · ${m.title}` },
        boxes[i], h("span", { class: "needs-uid" }, m.uid), h("span", { class: "needs-bulk-title" }, m.title)))),
      h("div", { class: "field" }, h("label", null, label), note)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: accept ? t("needs.bulk_action") : t("needs.send_back"), primary: true,
        onClick: async () => {
          const chosen = members.filter((_, i) => boxes[i].checked);
          const text = note.value.trim();
          if (!chosen.length) { toast(t("needs.bulk_none"), "err"); return false; }
          if (!accept && !text) { toast(t("needs.reason_required"), "err"); note.focus(); return false; }
          await applyToEach(ctx, chosen, accept
            ? { note: text, kind: "accepted", status: (item) => reviewAcceptStatus(item), doneKey: "needs.bulk_done", failedKey: "needs.bulk_failed" }
            : { note: text, kind: "sent_back", status: (item) => reviewSendBackStatus(item), doneKey: "review.sent_back_n", failedKey: "review.sent_back_failed" });
        },
      },
    ],
  });
}
// A review group an agent submitted (store/reviewgroups.go).
function reviewGroupCard(ctx, group) {
  const members = group.members || [];
  const pending = members.filter((m) => !m.outcome);
  const comments = (group.comments || []).filter((c) => c.kind !== "agent_reply");
  const keys = cardKeys(group);
  const dot = unseenDot(ctx, keys);
  const stage = reviewKindOf(group);
  const rgAcceptBtn = h("button", { class: "btn sm primary", type: "button", disabled: !pending.length, onclick: () => reviewGroupDialog(ctx, group, true) }, icon("check", "sm"), t(reviewAcceptLabelKey(group)));
  const aaStrip = attachNeedsAutoApproval(ctx, { targetKind: "review_group", reviewGroupId: group.id }, rgAcceptBtn, "accept", { toast, onChanged: () => refreshNeeds(ctx) });
  const claimWidget = createClaimChecksCompact(group.claim_checks, { compact: true });
  return attachSeenMenu(ctx, h("article", {
    class: `needs-row needs-group review-group kind-review stage-${stage} ${dot ? "unseen" : ""}`.trim(),
    dataset: { unitRef: group.id, needsKind: "review", reviewKind: stage, reviewGroup: group.id },
  },
  dot,
  h("span", { class: `needs-chip kind-review stage-${stage}` }, t(reviewGroupChipKey(group))),
  h("div", { class: "needs-main" },
    h("div", { class: "needs-line" },
      h("span", { class: "needs-title", title: group.title }, group.title, " ",
        h("span", { class: "needs-group-count" }, `· ${groupCountLabel(members)}`)),
      group.comments_open ? h("span", { class: "needs-notes", title: t("needs.comments_open", { n: group.comments_open }) },
        icon("message", "sm"), String(group.comments_open)) : null,
      h("span", { class: "needs-round" }, t("review_req.round", { n: group.round || 1 })),
      h("span", { class: "needs-age", title: fmtDateTime(group.opened_at) }, relativeTime(group.opened_at))),
    aaStrip,
    group.summary ? h("div", { class: "needs-group-summary" }, stripMd(group.summary)) : null,
    group.review_note
      ? h("div", { class: "needs-note" }, h("b", { class: "needs-note-label" }, t("review_req.look_here")),
        h("span", { class: "needs-note-text" }, noteBlock(ctx, group.review_note, "", group.anchors)))
      : h("div", { class: "needs-note missing" }, h("span", { class: "needs-note-label" }, t("review_req.no_note"))),
    claimWidget ? h("div", { class: "needs-claim-compact" }, claimWidget.pill, claimWidget.detail) : null,
    comments.length ? h("div", { class: "needs-prev" }, comments.slice(-3).map((c) => h("span", {
      class: `needs-prev-item ${c.resolved ? "resolved" : "open"}`, title: `${displayName(authorName(c)) || ""} · ${fmtDateTime(c.created_at)}`,
    }, h("i", null, c.resolved ? "✓" : "●"), " ", stripMd(c.body)))) : null,
    memberTable(ctx, members, { outcome: true, reviewKind: stage }),
    h("div", { class: "needs-foot" },
      h("div", { class: "needs-actions" },
        rgAcceptBtn,
        h("button", { class: "btn sm ghost", type: "button", disabled: !pending.length,
          onclick: () => reviewGroupDialog(ctx, group, false) }, icon("arrowLeft", "sm"), t("needs.send_back")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => reviewGroupComment(ctx, group) },
          icon("message", "sm"), t("needs.comment")))))), keys);
}

// Accept / Approve: checked members are accepted (or approved -> active),
// unchecked ones sent back (with the note).  Send back: every pending member goes back.
export function reviewGroupDialog(ctx, group, accept) {
  const pending = (group.members || []).filter((m) => !m.outcome);
  const boxes = pending.map((m) => h("input", { type: "checkbox", checked: true, value: m.uid }));
  const approval = isApprovalReview(group);
  const acceptLabel = t(reviewAcceptLabelKey(group));
  const label = accept ? t(reviewAcceptNoteKey(group)) : t("needs.send_back_reason");
  const note = h("textarea", { class: "textarea", style: { minHeight: "56px" }, placeholder: label, "aria-label": label, "data-mentions": "", "data-project": ctx.S.project?.id || "" });
  attachImagePaste(note, { project: ctx.S.project?.id || "" });
  const hintKey = accept
    ? (approval ? "review_req.group_approve_hint" : "review_req.group_accept_hint")
    : (approval ? "review_req.group_approve_send_back_hint" : "review_req.group_send_back_hint");
  openModal({
    title: `${accept ? acceptLabel : t("needs.send_back")} · ${group.title}`,
    body: h("div", { class: "needs-bulk-dialog" },
      h("p", { class: "muted" }, t(hintKey)),
      accept ? h("div", { class: "needs-bulk-list" }, pending.map((m, i) => h("label", { class: "needs-bulk-row", title: `${m.uid} · ${m.title}` },
        boxes[i], h("span", { class: "needs-uid" }, m.uid), h("span", { class: "needs-bulk-title" }, m.title)))) : null,
      h("div", { class: "field" }, h("label", null, label), note)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: accept ? acceptLabel : t("needs.send_back"), primary: true,
        onClick: async () => {
          const text = note.value.trim();
          const back = accept ? pending.filter((_, i) => !boxes[i].checked) : pending;
          if (back.length && !text) { toast(t("review_req.reason_for_back"), "err"); note.focus(); return false; }
          const members = {};
          back.forEach((m) => { members[m.uid] = "send_back"; });
          try {
            const out = await apiFor(ctx).decideReviewGroup(group.id, { action: accept ? "accept" : "send_back", note: text, members });
            const closedKey = approval ? "review_req.group_approved" : "review_req.group_closed";
            toast(out?.closed ? t(closedKey, { title: group.title }) : t("review_req.group_decided", { title: group.title }), "ok");
          } catch (err) { toast(err.message, "err"); return false; }
          refreshNeeds(ctx);
        },
      },
    ],
  });
}

export function reviewGroupComment(ctx, group, opts = {}) {
  return openReviewGroupCommentsModal(ctx, group, {
    ...opts,
    onRefresh: () => { opts.onRefresh?.(); refreshNeeds(ctx); },
  });
}

// ------------------------------------------------------- unit panel
// The inspector's review section for a unit in review: round, note with
// anchors, previous round, changes since the last review, and the note's
// editor (a person can say what to look at too).
// Research › Review with the group's card in view.
function revealGroupCard(ctx, id) {
  ctx.navigateWorkspace?.("research", "review");
  return revealElement(() => {
    const el = document.querySelector(`.review-list [data-review-group="${CSS.escape(id)}"]`);
    if (el) el.dataset.anchor = id;
    return el;
  }, { flashClass: "anchor-flash", flashMs: 2000, waitMs: 4000 });
}

export function reviewPanel(ctx, unit) {
  if (unit?.status !== "review" && !(unit?.review_groups || []).length) return null;
  const host = h("section", { class: "read-section review-panel", dataset: { unit: unit.uid } },
    h("h4", null, t("review_req.panel_title")),
    h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
  apiFor(ctx).unitReview(unit.uid).then((info) => {
    if (!info.in_review) {
      if (!(info.groups || []).length) { host.remove(); return; }
      host.replaceChildren(h("h4", null, t("review_req.panel_title")));
      info.groups.forEach((g) => host.append(h("div", { class: "review-panel-group" },
        h("button", { class: "link", type: "button", dataset: { reviewGroup: g.id }, onclick: () => revealGroupCard(ctx, g.id) },
          t("review_req.in_group", { title: g.title, id: g.id })))));
      return;
    }
    const stage = reviewKindOf(info);
    unit.review_kind = stage;
    host.replaceChildren(h("h4", null, t("review_req.panel_title"),
      h("span", { class: `needs-chip kind-review stage-${stage}` }, t(reviewChipKey(info))),
      info.round ? h("span", { class: "needs-round" }, t("review_req.round", { n: info.round })) : null));
    host.append(info.note
      ? h("div", { class: "needs-note" }, h("b", { class: "needs-note-label" }, t("review_req.look_here")),
        h("span", { class: "needs-note-text" }, noteBlock(ctx, info.note, unit.uid, info.anchors)))
      : h("div", { class: "needs-note missing" }, h("span", { class: "needs-note-label" }, t("review_req.no_note"))));
    const claimWidget = createClaimChecksCompact(info.claim_checks, { compact: true });
    if (claimWidget) host.append(h("div", { class: "needs-claim-compact" }, claimWidget.pill, claimWidget.detail));
    host.append(h("button", { class: "link review-note-edit", type: "button", onclick: () => editNoteDialog(ctx, unit, info) },
      t("review_req.edit_note")));
    const prev = previousRoundLine(info.previous);
    if (prev) host.append(prev);
    (info.groups || []).forEach((g) => host.append(h("div", { class: "review-panel-group" },
      h("button", {
        class: "link", type: "button", dataset: { reviewGroup: g.id },
        onclick: () => revealGroupCard(ctx, g.id),
      }, t("review_req.in_group", { title: g.title, id: g.id })))));
    if (info.diff) {
      const changes = { added: info.diff.added, removed: info.diff.removed, media: (info.media_new || []).length };
      const sum = changeSummary(changes);
      const panel = diffView(ctx, info);
      panel.hidden = true;
      const button = h("button", {
        class: "link needs-changes", type: "button", "aria-expanded": "false", disabled: sum.empty,
        onclick: () => { panel.hidden = !panel.hidden; button.setAttribute("aria-expanded", String(!panel.hidden)); },
      }, icon("clock", "sm"), changesLabel(changes, info.base));
      host.append(h("div", { class: "needs-changes-wrap" }, button, panel));
    }
  }).catch(() => host.remove());
  return host;
}

/** The review note dialog (also offered after a person sets a unit to review). */
export function openReviewNoteDialog(ctx, unit, note = "") { editNoteDialog(ctx, unit, { note }); }
registerReviewNoteDialog(openReviewNoteDialog);

function editNoteDialog(ctx, unit, info) {
  const input = h("textarea", { class: "textarea", style: { minHeight: "72px" }, maxlength: 500,
    placeholder: t("review_req.note_placeholder"), "aria-label": t("review_req.look_here"), "data-mentions": "", "data-project": ctx.S.project?.id || "" });
  input.value = info.note || "";
  openModal({
    title: t("review_req.edit_note_title", { uid: unit.uid }),
    body: h("div", null, h("p", { class: "muted" }, t("review_req.note_hint")), input),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("action.save"), primary: true,
        onClick: async () => {
          try {
            const out = await apiFor(ctx).updateUnit(unit.uid, { review_note: input.value.trim() });
            const warnings = (out?.review_warnings || []).filter((w) => !w.approx);
            if (warnings.length) toast(t("review_req.anchor_warnings", { n: warnings.length, first: warnings[0].anchor }), "err", { duration: 6000 });
            else toast(t("review_req.note_saved"), "ok");
          } catch (err) { toast(err.message, "err"); return false; }
          refreshNeeds(ctx);
          ctx.openUnit?.(unit.uid, null, { readOnly: true });
        },
      },
    ],
  });
}

// ------------------------------------------------------------ lines
// Lines of work ("branch:<name>" tags; server store/branches.go).  Needs you
// items carry their line names; GET /api/project/branches says how each
// line is doing.  ctx.S.branches = { project, at, data } (the last answer).
const BRANCHES_FRESH_MS = 15000;
const branchesRequests = new Map(); // project -> in-flight request

/** The project's lines (the cached answer, or null while none was read). */
export function branchesData(ctx) {
  const cached = ctx.S.branches;
  return cached && cached.project === needsProjectKey(ctx) ? cached.data : null;
}

/**
 * Reads the lines again when the cached answer is older than a few seconds
 * (or `force`), then redraws Needs you if anything changed.
 */
export function refreshBranches(ctx, { force = false } = {}) {
  const project = needsProjectKey(ctx);
  const cached = ctx.S.branches;
  const pending = branchesRequests.get(project) || null;
  if (!force && cached?.project === project && Date.now() - cached.at < BRANCHES_FRESH_MS) return pending;
  if (pending && !force) return pending;
  const request = apiFor(ctx).branches().then((data) => {
    if (project !== needsProjectKey(ctx)) return;
    const changed = JSON.stringify(data) !== JSON.stringify(ctx.S.branches?.data);
    ctx.S.branches = { project, at: Date.now(), data };
    if (changed) document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  }).catch(() => { /* offline or an older server: Needs you stays as it is */ })
    .finally(() => { if (branchesRequests.get(project) === request) branchesRequests.delete(project); });
  branchesRequests.set(project, request);
  return request;
}

/** Small chips naming lines (Needs you rows; "+name" in grouped lists). */
export function lineChips(ctx, lines = [], { plus = false } = {}) {
  const valid = (lines || []).filter((name) => typeof name === "string" && name && !["null", "none", "undefined"].includes(name.toLowerCase()));
  if (!valid.length) return null;
  return h("span", { class: "needs-lines" }, valid.map((name) => h("button", {
    // Quiet metadata: the line's last part, the full path in the tooltip.
    class: "needs-line-chip", type: "button", title: `${lineLabel(name)} · ${t("needs.branch.open", { name })}`,
    dataset: { branch: name },
    onclick: (event) => { event.stopPropagation(); openBranch(ctx, name); },
  }, `${plus ? "+" : ""}${name.split("/").at(-1)}`)));
}

/** Opens a line's topic page: its stored topic, else the automatic one. */
export function openBranch(ctx, name) {
  const info = (branchesData(ctx)?.items || []).find((b) => b.name === name);
  const prefix = branchesData(ctx)?.prefix || "branch";
  const ref = info?.ref || `${prefix}:${name}`;
  ctx.openTopic?.(ref);
}

/** The status badge of a line ("已停滞" ...); null for a plain active line. */
export function branchBadge(info) {
  const status = branchStatus(info || {});
  if (!info || status === "active") return null;
  return h("span", { class: `branch-badge status-${status}`, title: t(`branch.status.${status}_hint`, { days: info.stalled_days || 3 }) },
    t(`branch.status.${status}`));
}

/** The head of one line's section in Needs you: name, status, last activity, count, topic link. */
// A tree node (needs-model.js groupNeedsTree) shows its own name part, the
// rolled-up status / count / last activity and a fold switch.
export function branchSectionHead(ctx, section, count, { fold = null } = {}) {
  const info = section.info;
  const loose = !section.key;
  const status = section.status || info?.status || "";
  const last = section.last || info?.last_activity || "";
  return h("div", {
    class: `needs-branch-head ${loose ? "loose" : ""} ${status === "stalled" ? "stalled" : ""}`.replace(/\s+/g, " ").trim(),
    dataset: { branch: section.key },
  },
  fold ? h("button", {
    class: "needs-branch-fold", type: "button", "aria-expanded": String(fold.open), onclick: fold.toggle,
    title: lineLabel(section.key),
  }, icon(fold.open ? "chevron" : "chevronRight", "sm")) : null,
  h("span", { class: "needs-branch-name", title: loose ? t("needs.branch.none_hint") : info?.tag || lineLabel(section.key) },
    loose ? t("needs.branch.none") : section.label || lineLabel(section.name)),
  // The rolled-up status (a parent with an active sub-line is not "done").
  loose ? null : branchBadge(status ? { ...(info || {}), status } : info),
  countBubbleEl(ctx, count, section.children ? treeItems(section) : section.items || []),
  last ? h("span", { class: "needs-branch-last", title: fmtDateTime(last) }, t("needs.branch.last", { age: relativeTime(last) })) : null,
  loose ? h("button", {
    class: "link needs-branch-topic", type: "button", title: t("needs.branch.sort_hint"), dataset: { settingsLines: "1" },
    onclick: () => ctx.openSettingsAt?.("lines"),
  }, t("needs.branch.sort")) : h("button", {
    class: "link needs-branch-topic", type: "button", title: t("needs.branch.topic_hint"),
    onclick: () => openBranch(ctx, section.name),
  }, t("needs.branch.view")));
}

/**
 * Needs you by line as a tree (needs-model.js groupNeedsTree): each line
 * a section with its head, `cards(node)` (its own items) and the lines
 * below it, folded per person and project.  `headExtra(node, head)` may
 * add to a head (the Review page's group checkbox).
 */
export function lineTreeSections(ctx, tree, { cards, headExtra = null, rerender }) {
  const folded = loadLineFolds(ctx);
  const section = (node) => {
    const open = !folded.has(node.key);
    const head = branchSectionHead(ctx, node, node.total ?? node.items.length,
      node.key ? { fold: { open, toggle: (ev) => runLineFold(ctx, tree, { cmd: "toggle", focus: node.key }, rerender, { anchorEl: ev?.currentTarget?.closest?.(".needs-branch-head") || null }) } } : {});
    head.tabIndex = 0;
    headExtra?.(node, head);
    const el = h("section", { class: `needs-branch depth-${Math.min(node.depth || 0, 4)}`, dataset: { branch: node.key } }, head);
    if (open) {
      if (node.items.length) el.appendChild(cards(node));
      for (const child of node.children || []) el.appendChild(section(child));
    }
    return el;
  };
  const out = tree.nodes.map(section);
  if (tree.loose) out.push(section({ ...tree.loose, children: [], depth: 0 }));
  return out;
}

// ------------------------------------------------- line tree folding
// Folds like the Editor outline, with its configurable keys (shortcuts.js
// FOLD_ACTIONS: Ctrl+K Ctrl+0 / Ctrl+K Ctrl+J / Ctrl+K Ctrl+1-7 /
// Ctrl+Shift+[ ]) while focus is in the list, and ← / → on a group head.
// Folds are remembered per person and project.
const foldTrees = new WeakMap(); // .needs-branches element -> { ctx, tree, rerender }
let foldChordState = null;

function lineFoldKey(ctx) {
  return `ark.lineFold:${currentUsername() || "-"}:${needsProjectKey(ctx)}`;
}

export function loadLineFolds(ctx) {
  try { return new Set(JSON.parse(localStorage.getItem(lineFoldKey(ctx)) || "[]")); } catch { return new Set(); }
}

/** Runs a fold command (needs-model.js foldTree), saves it, redraws and keeps focus on the line. */
export function runLineFold(ctx, tree, command, rerender, { anchorEl = null, containerEl = null } = {}) {
  const next = foldTree(loadLineFolds(ctx), tree, command);
  try { localStorage.setItem(lineFoldKey(ctx), JSON.stringify([...next])); } catch { /* storage unavailable */ }
  const projectKey = needsProjectKey(ctx);
  const containerSelector = projectKey ? `.hc-panel[data-hc-project="${CSS.escape(projectKey)}"]` : "";
  const findScope = () => (containerSelector && document.querySelector(containerSelector)) || document.querySelector(".needs-panel") || document;
  const headSel = command.focus != null ? `.needs-branch-head[data-branch="${CSS.escape(command.focus)}"]` : "";
  const beforeAnchor = anchorEl || (headSel ? findScope().querySelector(headSel) : null);
  preserveLineFoldScroll({
    anchorEl: beforeAnchor,
    containerEl: containerEl || beforeAnchor?.closest?.(".hc-panel, .needs-panel, .needs-branches") || findScope(),
    containerSelector,
    focusBranchKey: command.focus,
    focusSelector: headSel,
    rerender,
    findAnchorAfter: headSel ? () => findScope().querySelector(headSel) : null,
  });
}

/** The fold toolbar: Expand all / Collapse all / L1-L3 (as the topic outline). */
export function lineFoldBar(ctx, tree, rerender) {
  const depth = Math.min(3, treeDepth(tree));
  const run = (command, ev) => runLineFold(ctx, tree, command, rerender, { containerEl: ev?.currentTarget?.closest?.(".hc-panel, .needs-panel, .needs-branches") || null });
  return h("div", { class: "needs-fold-bar", role: "group", "aria-label": t("needs.fold.label"), title: t("needs.fold.keys") },
    h("button", { class: "btn sm ghost", type: "button", "data-fold": "unfold", title: t("topic.unfold_all"), "aria-label": t("topic.unfold_all"),
      onclick: (ev) => run({ cmd: "unfoldAll" }, ev) }, icon("arrowDown", "sm"), h("span", { class: "fold-label" }, t("topic.unfold_all"))),
    h("button", { class: "btn sm ghost", type: "button", "data-fold": "fold", title: t("topic.fold_all"), "aria-label": t("topic.fold_all"),
      onclick: (ev) => run({ cmd: "foldAll" }, ev) }, icon("arrowRight", "sm"), h("span", { class: "fold-label" }, t("topic.fold_all"))),
    ...Array.from({ length: depth > 1 ? depth : 0 }, (_, i) => h("button", {
      class: "btn sm ghost", type: "button", dataset: { foldLevel: String(i + 1) }, title: t("topic.fold_level_hint", { n: i + 1 }),
      onclick: (ev) => run({ cmd: "showLevel", level: i + 1 }, ev),
    }, `L${i + 1}`)));
}

/** Registers the tree a `.needs-branches` element shows, for the keys and the palette. */
export function registerLineTree(el, ctx, tree, rerender) {
  el.tabIndex = -1;
  foldTrees.set(el, { ctx, tree, rerender });
}

function focusedLineTree() {
  const el = document.activeElement?.closest?.(".needs-branches");
  return el && foldTrees.has(el) ? foldTrees.get(el) : null;
}

/** The line tree on screen (palette commands), or null. */
export function visibleLineTree() {
  const el = [...document.querySelectorAll(".needs-branches")].find((item) => item.isConnected && foldTrees.has(item));
  return el ? foldTrees.get(el) : null;
}

function foldSpecs() {
  return Object.fromEntries(FOLD_ACTIONS.map((action) => [action.id, getShortcut(action.id)]));
}

function endFoldChord() {
  if (!foldChordState) return;
  clearTimeout(foldChordState.timer);
  foldChordState = null;
}

document.addEventListener("keydown", (event) => {
  if (["Control", "Shift", "Alt", "Meta"].includes(event.key)) return; // i18n-ignore: key names
  if (event.target?.closest?.("input, textarea, select, [contenteditable='true']")) return;
  const current = foldChordState ? foldChordState.tree : focusedLineTree();
  if (!current) return;
  const head = document.activeElement?.closest?.(".needs-branch-head");
  const focus = document.activeElement?.closest?.(".needs-branch")?.dataset.branch || "";
  const run = (command) => runLineFold(current.ctx, current.tree, { ...command, focus: command.focus ?? focus }, current.rerender, { anchorEl: head || null });
  if (foldChordState) {
    const { combo } = foldChordState;
    endFoldChord();
    event.preventDefault();
    event.stopImmediatePropagation();
    const found = matchChord(event, foldSpecs(), combo);
    const command = found.type === "match" ? foldCommandOf(found.id) : null;
    if (command) run(command); else toast(t("editor.chord_unknown", { keys: shortcutLabel(combo) }));
    return;
  }
  if (head && !event.ctrlKey && !event.metaKey && !event.altKey && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
    event.preventDefault();
    run({ cmd: event.key === "ArrowLeft" ? "fold" : "unfold", focus: head.dataset.branch || "" });
    return;
  }
  const found = matchChord(event, foldSpecs(), "");
  if (found.type === "match") {
    const command = foldCommandOf(found.id);
    if (!command) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    run(command);
  } else if (found.type === "prefix") {
    event.preventDefault();
    event.stopImmediatePropagation();
    const timer = setTimeout(() => {
      const combo = foldChordState?.combo;
      endFoldChord();
      // Alone, Ctrl+K still opens the command palette.
      if (combo && combo === getShortcut("palette")) window.dispatchEvent(new CustomEvent("ark:open-palette"));
    }, 1000);
    foldChordState = { combo: found.combo, timer, tree: current };
    toast(t("editor.chord_wait", { keys: shortcutLabel(found.combo) }), "", { duration: 1000 });
  }
}, true);

/** Palette commands for the line tree on screen (Home or Review). */
export function needsPaletteCommands() {
  const current = visibleLineTree();
  if (!current) return [];
  const cat = t("needs.title");
  return FOLD_ACTIONS.filter((action) => foldCommandOf(action.id) && !["editorFold", "editorUnfold"].includes(action.id)).map((action) => ({
    id: `needs-${action.id}`, label: t(action.labelKey, action.labelParams), cat, keys: shortcutLabel(getShortcut(action.id)),
    run: () => runLineFold(current.ctx, current.tree, foldCommandOf(action.id), current.rerender),
  }));
}

// ------------------------------------------------- layout (shared)
// Home's Needs you and Research › Review show the same layout: by line
// (default) or one list, remembered per person and project.

/** "branch" | "flat" for this person and project. */
export function storedNeedsLayout(ctx) {
  try { return needsLayout(localStorage.getItem(needsLayoutKey(currentUsername() || "", needsProjectKey(ctx)))); } catch { return "branch"; }
}

/** The By line / One list switch; `onChange()` redraws. */
export function needsLayoutToggle(ctx, onChange) {
  const layout = storedNeedsLayout(ctx);
  return h("button", {
    class: "link needs-layout", type: "button", dataset: { layout },
    title: layout === "branch" ? t("needs.layout.flat_hint") : t("needs.layout.branch_hint"),
    onclick: () => {
      try { localStorage.setItem(needsLayoutKey(currentUsername() || "", needsProjectKey(ctx)), layout === "branch" ? "flat" : "branch"); } catch { /* storage unavailable */ }
      onChange();
    },
  }, layout === "branch" ? t("needs.layout.flat") : t("needs.layout.branch"));
}

// ------------------------------------------------- scheduled tasks
// Failed scheduled Assistant tasks (GET /api/project/schedules "failing")
// lead Needs you; ctx.S.scheduleFailing = { project, at, items }.
const schedulesRequests = new Map(); // project -> in-flight request

export function refreshScheduleFailing(ctx) {
  const project = needsProjectKey(ctx);
  const cached = ctx.S.scheduleFailing;
  const pending = schedulesRequests.get(project) || null;
  if ((cached?.project === project && Date.now() - cached.at < 60000) || pending) return pending;
  const request = apiFor(ctx).schedules().then((data) => {
    if (project !== needsProjectKey(ctx)) return;
    const items = data.failing || [];
    const changed = JSON.stringify(items) !== JSON.stringify(ctx.S.scheduleFailing?.items || []);
    ctx.S.scheduleFailing = { project, at: Date.now(), items };
    if (changed) document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx } }));
  }).catch(() => { ctx.S.scheduleFailing = { project, at: Date.now(), items: [] }; })
    .finally(() => { schedulesRequests.delete(project); });
  schedulesRequests.set(project, request);
  return request;
}

/** The rows of failed scheduled tasks for Needs you (null when none). */
export function scheduleFailingRows(ctx) {
  const cached = ctx.S.scheduleFailing;
  const items = cached?.project === needsProjectKey(ctx) ? cached.items || [] : [];
  if (!items.length) return null;
  return h("div", { class: "needs-schedule-failing", "aria-label": t("schedule.title") }, items.map((item) =>
    h("article", { class: "needs-schedule-row", dataset: { schedule: item.id } },
      h("span", { class: "needs-chip kind-failed" }, t("schedule.status.failed")),
      h("span", { class: "needs-schedule-text" }, t("schedule.failed_line", { name: item.name, error: item.error || "" })),
      item.at ? h("span", { class: "needs-age", title: fmtDateTime(item.at) }, relativeTime(item.at)) : null,
      h("button", { class: "link", type: "button", onclick: () => ctx.openSettingsAt?.("schedules") }, t("schedule.open_settings")))));
}
