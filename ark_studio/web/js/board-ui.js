// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The message board: everything that waits for the person, in one place
// (Execute › Board for the current project, #/myboard across projects).
// Kinds: decisions, reviews (and units assigned to the person), replies to
// their comments, and their agent sessions that wait (approval, finished,
// failed) with the last answer as a preview.  Every card acts in place:
// decide, accept / send back, reply, approve / continue the session.
// Writes go to the card's own project (api.js projectRequest), so the
// board across projects never switches the open project.
// Data: GET /api/me/board (myboard.go); pure parts in board-model.js.

import { keepDraft, dropDraft } from "./drafts.js";
import { attachImagePaste } from "./image-paste.js";
import { h, clear, fmtDate, fmtDateTime, relativeTime, autoGrowTextarea } from "./dom.js"; import { optionMarkdownNodes } from "./inline-md.js";
import { t, getLang, typeLabel } from "./i18n.js";
import { icon } from "./icons.js";
import { api, getMobileToken, projectApi, projectRequest } from "./api.js";
import { MOBILE_PERMISSION_STORAGE_KEY } from "./mobile-core.js";
import { agentNameEl, toast, tWho } from "./components.js";
import { commentBody } from "./comments.js";
import { revealComment } from "./comment-reveal.js";
import { plainExcerpt } from "./comments-model.js";
import {
  decisionOptions, groupNeedsTree, lineLabel, needsFacets, needsFacetValues, needsFilterActive, normalizeNeedsFilter, treeItems,
} from "./needs-model.js";
import {
  reviewAcceptLabelKey, reviewAcceptStatus, reviewAcceptedToastKey, reviewChipKey, reviewKindOf, reviewSendBackStatus,
} from "./review-model.js";
import { currentUsername, displayName } from "./users.js";
import { appendFolded } from "./show-more.js";
import { homeIsBoard } from "./home-flags.js";
import {
  NEEDS_CHANGED, branchesData, bulkAcceptDialog, closeNeedsFilters, markNoticesRead, needsFilterBar, refreshBranches, refreshNeedsNew, reviewGroupDialog, watchNeedsSeen,
} from "./needs-ui.js";
import {
  homeCenterPanel, kindChip, projectCenterEntries, redraw as redrawCenter, registerBoardSessionAdapter, renderCenterList,
} from "./home-center.js";
import { registerBoardPickerEntry } from "./project-picker.js";
import { entryCounts, filterByNeedsFilter, filterEntries, groupEntriesByKind, sortEntries } from "./home-center-model.js";
import { openConversation } from "./agent-messages.js";
import { openSetupReview } from "./views/setup-resources.js";
import { getCurveWindow, PULSE_WINDOW_CHANGED, runtimeCommandPanel } from "./home-widgets.js";
import { healthMeta, normalizeCurveWindow } from "./home-widgets-model.js";
import { applyTokenSeriesToPulse, fetchTokenSeriesWindow, tokenSeriesSessionId } from "./token-series-store.js";
import { preserveLineFoldScroll } from "./line-fold-scroll.js";
import {
  GLOBAL_BOARD_MODES, MESSAGE_KINDS, UNIFIED_GROUP_MODES, actorName, aggregateOverview, aggregateRuntimePulse, allBoardMessages, boardProjects,
  dropMessage, filterEntriesByProjects, filterKind, filterUnreadMessages, filterUnreadProjects, groupByKind, groupByLine,
  groupByProject, groupByProjectLine, messageCounts, normalizeGlobalBoardMode, normalizeSelectedProjects, normalizeUnifiedGroupMode, projectMessages,
  toggleSelectedProject, unifiedKindCounts,
} from "./board-model.js";
import { loadBoardPrefs as loadPrefs, saveBoardPrefs as savePrefs } from "./board-prefs.js";

const GROUP_MODES = ["kind", "line"]; // i18n-ignore: mode ids, labels come from t()
const KIND_ICON = { decision: "target", review: "check", assigned: "user", reply: "reply", session: "cpu" };
const FOLD_AT = 6; // cards per column or lane before "Show more"

/** A card list that grows with the page, long ones folded (no inner scroll). */
function cardList(cls, nodes, key) {
  const list = h("div", { class: cls });
  appendFolded(list, nodes, { limit: FOLD_AT, key });
  return list;
}
const enc = encodeURIComponent;

/** Writes on the card's project. */
function actionsFor(project) {
  const call = (path, options) => projectRequest(project, path, options);
  return {
    comment: (uid, body) => call(`/api/units/${enc(uid)}/comments`, { method: "POST", body }),
    reviewGroup: (id) => call(`/api/reviews/${enc(id)}`),
    reviewGroupComment: (id, body) => call(`/api/reviews/${enc(id)}/comments`, { method: "POST", body }),
    status: (uid, status) => call(`/api/units/${enc(uid)}`, { method: "PATCH", body: { status } }),
    seen: (body) => call("/api/needs/seen", { method: "POST", body, write: false }),
    approval: (sid, rid, decision) => call(`/api/agent-sessions/${enc(sid)}/approvals/${enc(rid)}`,
      { method: "POST", body: { decision, message: "" } }),
    // The answer only: the session keeps its own provider, model and access
    // (a running session refuses changes to them).
    continueSession: (sid, text) => call(`/api/agent-sessions/${enc(sid)}/continue`, {
      method: "POST", body: { text },
    }),
    // The next message of a conversation with an agent (routes_agentwatch.go).
    agentMessage: (body) => call("/api/agent-messages", { method: "POST", body }),
    markSessionsSeen: (ids) => call("/api/agent-sessions/notices", { method: "POST", body: { seen: ids }, write: false }),
  };
}

// ------------------------------------------------------------- board state
// Shared by the views: the last inbox per scope ("" = across projects).
const boards = new Map(); // scope -> { data, at, loading }

/** Loads the inbox for `project` ("" = every project), keeps it for the scope. */
export async function loadBoard(project = "", { fresh = false, pulseWindow = "" } = {}) {
  const win = normalizeCurveWindow(pulseWindow || getCurveWindow());
  const data = await api.meBoard({ project, fresh, pulseWindow: win });
  boards.set(project, { data, at: Date.now() });
  window.dispatchEvent(new CustomEvent("ark:myboard", { detail: { project, data } }));
  return data;
}

/** The last inbox of a scope, or null. */
export function cachedBoard(project = "") { return boards.get(project)?.data || null; }

// ------------------------------------------------------------- the board
/**
 * The message board of one or several projects.
 * opts: `project` ("" = every project, grouped by project), `ctx`,
 * `compact` (fewer controls, e.g. the global board's project sections),
 * `onOpenProject(project, hash)` to leave for a project.
 */
export function messageBoard(ctx, { project = "", title = "", onOpenProject = null } = {}) {
  const prefs = loadPrefs();
  const root = h("section", { class: "mb", dataset: { scope: project || "all" }, tabindex: "-1" });
  const head = h("div", { class: "mb-head" });
  const body = h("div", { class: "mb-body", role: "list" });
  root.append(head, body);
  let data = cachedBoard(project);

  const paint = () => {
    clear(head);
    clear(body);
    const projects = data?.projects || [];
    const all = projects.flatMap((p) => projectMessages(p));
    const scoped = filterUnreadMessages(all, Boolean(prefs.onlyUnread));
    const counts = messageCounts(scoped);
    const totalNew = messageCounts(all).new;
    const chip = (kind, n) => h("button", {
      class: `mb-chip kind-${kind}${prefs.kind === kind ? " on" : ""}`, type: "button", "aria-pressed": String(prefs.kind === kind),
      dataset: { kind }, onclick: () => { prefs.kind = kind; savePrefs(prefs); paint(); },
    }, kind === "all" ? null : icon(KIND_ICON[kind], "sm"), t(`mb.kind.${kind}`), h("b", null, String(n)));
    head.append(
      h("div", { class: "mb-title" },
        h("span", { class: "mb-title-text" }, title || t("mb.title")),
        totalNew ? h("span", { class: "mb-new", title: t("mb.new_hint") }, t("mb.new_n", { n: totalNew })) : null,
        h("button", { class: "icon-btn mb-refresh", type: "button", title: t("action.refresh"), "aria-label": t("action.refresh"),
          onclick: () => reload(true) }, icon("refresh", "sm"))),
      h("label", { class: `mb-unread-only${prefs.onlyUnread ? " is-on" : ""}`, "data-mb-unread-only": "" },
        h("input", {
          type: "checkbox",
          checked: Boolean(prefs.onlyUnread),
          onchange: (e) => { prefs.onlyUnread = Boolean(e.target.checked); savePrefs(prefs); paint(); },
        }),
        h("span", null, t("mb.only_unread"))),
      h("div", { class: "mb-chips", role: "toolbar", "aria-label": t("mb.filter") },
        chip("all", counts.total), ...MESSAGE_KINDS.map((k) => chip(k, counts[k] || 0))),
      h("div", { class: "mb-group segmented", role: "group", "aria-label": t("mb.group_by") },
        ...GROUP_MODES.map((g) => h("button", {
          class: `seg-btn${prefs.group === g ? " on" : ""}`, type: "button", "aria-pressed": String(prefs.group === g),
          onclick: () => { prefs.group = g; savePrefs(prefs); paint(); },
        }, t(`mb.group.${g}`)))));
    if (!data) { body.appendChild(h("div", { class: "mb-empty muted" }, t("action.loading"))); return; }
    const shown = filterKind(scoped, prefs.kind);
    if (!shown.length) {
      const emptyMsg = prefs.onlyUnread && all.length && !scoped.length
        ? t("mb.unread_empty")
        : (all.length ? t("mb.empty_kind") : t("mb.empty"));
      body.appendChild(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", emptyMsg,
        prefs.onlyUnread && all.length
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => { prefs.onlyUnread = false; savePrefs(prefs); paint(); },
          }, t("mb.show_all"))
          : null));
      return;
    }
    const card = (m) => messageCard(ctx, m, { onDone: (msg) => done(msg), onOpenProject, showProject: !project });
    if (prefs.group === "line") {
      for (const lane of groupByLine(shown)) {
        body.appendChild(h("div", { class: "mb-lane", role: "group", "aria-label": lane.line ? lineLabel(lane.line) : t("mb.no_line") },
          h("div", { class: "mb-lane-head" }, icon("git", "sm"), h("span", null, lane.line ? lineLabel(lane.line) : t("mb.no_line")),
            h("span", { class: "mb-count" }, String(lane.items.length))),
          cardList("mb-lane-cards", lane.items.map(card), `${project}|line|${lane.line}`)));
      }
      return;
    }
    const groups = groupByKind(shown).filter((g) => prefs.kind === "all" || g.kind === prefs.kind);
    body.appendChild(h("div", { class: `mb-cols${prefs.kind === "all" ? "" : " single"}` }, groups.map((g) => h("div", {
      class: `mb-col kind-${g.kind}`, role: "group", "aria-label": t(`mb.kind.${g.kind}`),
    },
      h("div", { class: "mb-col-head" }, icon(KIND_ICON[g.kind], "sm"), h("span", null, t(`mb.kind.${g.kind}`)),
        h("span", { class: "mb-count" }, String(g.items.length)),
        g.items.some((m) => m.new) ? h("span", { class: "mb-dot", title: t("mb.new_hint") }) : null),
      g.items.length ? cardList("mb-col-cards", g.items.map(card), `${project}|kind|${g.kind}`)
        : h("div", { class: "mb-col-cards" }, h("div", { class: "mb-col-empty muted" }, t("mb.col_empty")))))));
  };

  const done = (m) => {
    data = dropMessage(data, m.project, m.source, m.key);
    boards.set(project, { data, at: Date.now() });
    paint();
    setTimeout(() => reload(true), 600);
  };

  const reload = async (fresh = false) => {
    try {
      data = await loadBoard(project, { fresh });
      if (root.isConnected || !data) paint();
    } catch (err) {
      if (!data) { clear(body); body.appendChild(h("div", { class: "mb-empty muted" }, err.message)); }
    }
  };

  // Keyboard: j / k move between cards, Enter opens, r focuses the card's reply box.
  root.addEventListener("keydown", (event) => {
    if (event.target.closest("textarea, input")) return;
    const cards = [...root.querySelectorAll(".mb-card")];
    const at = cards.indexOf(document.activeElement?.closest(".mb-card"));
    if (event.key === "j" || event.key === "k") {
      event.preventDefault();
      const next = cards[Math.max(0, Math.min(cards.length - 1, at + (event.key === "j" ? 1 : -1)))] || cards[0];
      next?.focus();
    } else if (event.key === "r" && at >= 0) {
      event.preventDefault();
      cards[at].querySelector("textarea")?.focus();
    }
  });

  paint();
  reload(false);
  root.reload = reload;
  return root;
}

/** Opens a unit in the right-hand Inspector side drawer without leaving #/myboard. */
function findBoardScrollParent(el) {
  let node = el?.parentElement;
  while (node && node !== document.body && node !== document.documentElement) {
    const ov = getComputedStyle(node).overflowY;
    if ((ov === "auto" || ov === "scroll" || ov === "overlay") && node.scrollHeight > node.clientHeight + 1) {
      return node;
    }
    node = node.parentElement;
  }
  return document.scrollingElement || document.documentElement;
}

async function openUnitInSideDrawer(baseCtx, projectId, projectName, uid, anchor = null, opts = {}) {
  if (!uid || !baseCtx) return;
  const boardEl = document.querySelector(".myboard-page, .mb-global");
  const sp = boardEl ? findBoardScrollParent(boardEl) : null;
  const savedTop = sp ? sp.scrollTop : null;
  const restore = () => {
    if (sp && savedTop != null && Math.abs(sp.scrollTop - savedTop) > 1) sp.scrollTop = savedTop;
  };
  if (baseCtx.S?.project?.id === projectId || !projectId) {
    const res = await baseCtx.openUnit?.(uid, anchor, { revealPane: true, ...(opts || {}) });
    restore();
    return res;
  }
  if (baseCtx.switchProject) {
    await baseCtx.switchProject({ id: projectId, name: projectName || projectId }, {
      keepPage: true,
      silent: true,
      afterOpen: () => {
        baseCtx.openUnit?.(uid, anchor, { revealPane: true, ...(opts || {}) });
        restore();
      },
    });
    restore();
    return;
  }
  return openInProject(baseCtx, projectId, `#/editor/${enc(`unit:${uid}`)}`, projectName || projectId);
}

// ------------------------------------------------------------- cards
/** One message card with its inline actions. */
export function messageCard(ctx, m, { onDone = () => {}, onOpenProject = null, showProject = false } = {}) {
  const item = m.item;
  const act = actionsFor(m.project);
  // A project's ctx on the board across projects names the app's as `base`.
  const app = ctx?.base || ctx;
  const card = h("article", {
    class: `mb-card kind-${m.kind} src-${m.source}${m.kind === "session" ? ` state-${item.state}` : ""}${m.new ? " new" : ""}`, tabindex: "0", role: "listitem",
    dataset: { key: m.key, project: m.project, unitRef: item.uid || "" },
  });
  const isGroupReply = m.kind === "reply" && (item.type === "review_group" || /^RG-\d+$/.test(item.uid || ""));
  const openUnit = async () => {
    if (!item.uid) return;
    if (isGroupReply) {
      try {
        const data = await act.reviewGroup(item.uid);
        const targetCtx = projectCtx(ctx, { id: m.project, name: m.projectName });
        if (data?.review) reviewGroupDialog(targetCtx, data.review, true);
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
      }
      act.seen({ items: [item.key] }).then(() => onDone(m)).catch(() => {});
      return;
    }
    const here = app?.S?.project?.id === m.project;
    if (app?.openUnit) {
      await openUnitInSideDrawer(app, m.project, m.projectName || m.project, item.uid, null, { revealPane: true });
    } else {
      await onOpenProject?.(m.project, `#/editor/${enc(`unit:${item.uid}`)}`);
    }
    // A reply notice: read once opened, and the comments scroll to it.
    if (m.kind === "reply") {
      if (!item.no_comment && item.id != null) revealComment(item.id, { waitMs: here ? 6000 : 15000 });
      act.seen({ items: [item.key] }).then(() => onDone(m)).catch(() => {});
    }
  };
  const openSession = () => {
    if (m.kind === "session" && app?.openSessionInSidebar?.(item.id, { projectId: m.project })) return;
    const select = () => {
      if (app?.S && m.kind === "session") { app.S.selectedSessionId = item.id; app.S.sessionThreadMode = "thread"; }
    };
    if (app?.S?.project?.id === m.project) {
      select();
      location.hash = "#/execute/sessions";
    } else {
      (onOpenProject || ctx?.openProject)?.(m.project, "#/execute/sessions", { afterOpen: select });
    }
  };
  // An agent's reply to the person's message: its conversation in the
  // Sessions sidebar (the card's project first; reading it reads the notice).
  const agentReply = m.kind === "reply" && item.kind === "agent_reply";
  const isSetup = item.kind === "setup" || item.target_kind === "setup";
  let openingSetup = false;
  const openSetup = async () => {
    if (openingSetup) return;
    openingSetup = true;
    const pid = m.project && m.project !== app?.S?.project?.id ? m.project : "";
    const targetApi = pid ? projectApi(pid) : api;
    try {
      const state = await targetApi.setupState();
      openSetupReview(state, () => {
        onDone(m);
        document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { project: m.project } }));
      }, { projectId: pid });
    } catch (err) {
      toast(err?.message || t("simple_feed.error"), "err");
    } finally {
      openingSetup = false;
    }
  };
  const openConv = async () => {
    if (app?.S?.project?.id !== m.project) {
      await (onOpenProject || ctx?.openProject)?.(m.project, "#/home");
      for (let i = 0; i < 60 && app?.S?.project?.id !== m.project; i += 1) await new Promise((resolve) => setTimeout(resolve, 250));
    }
    openConversation(item.target, { unit: item.uid || "", projectId: m.project, label: item.author_label || item.author_name || "" });
    act.seen({ items: [item.key] }).then(() => onDone(m)).catch(() => {});
  };
  card.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && event.target === card) { event.preventDefault(); (isSetup ? openSetup : m.kind === "session" ? openSession : agentReply ? openConv : openUnit)(); }
  });
  const busy = (fn) => async (event) => {
    const btn = event?.currentTarget;
    if (btn) btn.disabled = true;
    try { await fn(); } catch (err) { toast(err.message, "err"); }
    finally { if (btn) btn.disabled = false; }
  };
  const seenNow = () => { card.classList.remove("new"); card.querySelector(".mb-dot")?.remove(); card.querySelector('[data-mb-action="read"]')?.remove(); };
  const markRead = async () => {
    if (m.kind === "session") await act.markSessionsSeen([item.id]);
    else if (m.kind === "reply") await act.seen({ items: [item.key] });
    else await act.seen({ items: item.keys || [item.key], opened: item.keys || [item.key] });
  };

  // Head: kind, project, uid + title, who, when, new dot.
  // An agent by its session label, the session id beside (agent_labels.go).
  const whoLabel = m.kind === "reply" ? item.author_label : m.kind === "session" ? "" : item.by_label;
  const who = whoLabel || (item.by_assistant ? t("needs.replies.assistant") : m.kind === "reply" ? (item.author_label || item.author_name || item.author)
    : m.kind === "session" ? "" : item.by_name || displayName(actorName(item.by, item.assignee)) || actorName(item.by, item.assignee));
  const whoNode = whoLabel ? agentNameEl(ctx, whoLabel, item) : who;
  const reviewStage = !isSetup && m.kind === "review" && m.source !== "assigned" ? reviewKindOf(item) : "";
  const ownerNoticeAction = m.kind === "reply" && item.kind === "owner_notice"
    && ["accepted", "sent_back", "decided"].includes(item.action) ? item.action : "";
  const badgeKey = isSetup ? "mb.badge.setup"
    : m.source === "assigned" ? "mb.badge.assigned"
      : m.kind === "session" ? `mb.badge.session_${item.state}`
        : ownerNoticeAction ? `mb.badge.owner_${ownerNoticeAction}`
          : item.kind === "mention" ? "mb.badge.mention"
            : agentReply ? "mb.badge.agent_reply"
              : reviewStage ? reviewChipKey(item) : `mb.badge.${m.kind}`;
  const badgeIcon = isSetup ? "shield"
    : agentReply ? "cpu"
      : ownerNoticeAction === "sent_back" ? "arrowLeft"
        : ownerNoticeAction ? "check" : KIND_ICON[m.kind];
  card.appendChild(h("div", { class: "mb-card-head" },
    m.new ? h("span", { class: "mb-dot", title: t("mb.new_hint"), "aria-label": t("mb.new_hint") }) : null,
    h("span", { class: `mb-kind kind-${m.kind}${reviewStage ? ` stage-${reviewStage}` : ""}` }, icon(badgeIcon, "sm"), t(badgeKey)),
    showProject ? (onOpenProject
      ? h("button", { class: "mb-proj is-link", type: "button", title: t("mb.enter_project"), onclick: () => onOpenProject(m.project, "#/home") }, m.projectName)
      : h("span", { class: "mb-proj" }, m.projectName)) : null,
    m.at ? h("time", { class: "mb-time", title: fmtDateTime(m.at) }, relativeTime(m.at)) : null));
  const displayTitle = isSetup
    ? (() => {
      const layers = Array.isArray(item.layers) ? item.layers : [];
      if (layers.includes("project") && layers.includes("user")) return t("simple_feed.setup.title_both");
      if (layers.includes("user")) return t("simple_feed.setup.title_user");
      return t("simple_feed.setup.title_project");
    })()
    : m.title;
  card.appendChild(h("button", { class: "mb-card-title", type: "button", onclick: isSetup ? openSetup : m.kind === "session" ? openSession : agentReply && !item.uid ? openConv : openUnit,
    title: item.uid ? `${item.uid} · ${displayTitle}` : displayTitle },
  item.uid ? h("span", { class: "mb-uid" }, item.uid) : null, " ", displayTitle));
  const meta = h("div", { class: "mb-meta" },
    who ? h("span", { class: "mb-who" }, ...tWho(m.kind === "reply" ? (ownerNoticeAction ? `mb.owner_${ownerNoticeAction}_by` : item.kind === "mention" ? "mb.mention_by" : agentReply ? "mb.agent_reply_by" : "mb.reply_by")
      : m.source === "assigned" ? "mb.assigned_by" : "mb.by", whoNode)) : null,
    ...m.lines.slice(0, 2).map((line) => h("span", { class: "mb-line", title: lineLabel(line) }, icon("git", "sm"), lineLabel(line))),
    item.count > 1 ? h("span", { class: "mb-extra" }, t("mb.members", { n: item.count })) : null);
  if (meta.childNodes.length) card.appendChild(meta);

  // Body and actions per kind.
  // The answer box keeps its text across refreshes (drafts.js) until sent.
  const drafts = [];
  const input = (placeholder) => {
    const el = h("textarea", { class: "textarea mb-input", rows: "1", placeholder, "aria-label": placeholder });
    keepDraft(el, `board:${m.kind}:${item.uid || ""}:${item.id ?? item.key ?? ""}`, m.project || "");
    // Images: attached to the card's unit (a message without one: the project).
    // A session's answer goes to its agent as text, so it takes none here.
    if (m.kind !== "session") attachImagePaste(el, { unit: item.uid || "", project: m.project || "" });
    // The box fits its text (one line when empty); focus does not resize it.
    autoGrowTextarea(el, { max: 320 });
    drafts.push(el);
    return el;
  };
  const sent = () => drafts.forEach(dropDraft);
  const row = (...children) => h("div", { class: "mb-actions" }, ...children);
  const btn = (label, onClick, { primary = false, iconName = "", data = "" } = {}) => h("button", {
    class: `btn sm${primary ? " primary" : " ghost"}`, type: "button", dataset: data ? { mbAction: data } : {}, onclick: busy(onClick),
  }, iconName ? icon(iconName, "sm") : null, label);
  const ctrlEnter = (el, fn) => el.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) { event.preventDefault(); fn(); }
  });

  if (m.kind === "decision") {
    // The lead of the decision: its body before the options list.
    const lead = String(item.body || "").split(/^\s*(?:#{1,6}\s*options?\b|\*\*options?\*\*|options?\s*:)/im)[0];
    const text = plainExcerpt(lead || item.excerpt || "", 220);
    if (text) card.appendChild(h("p", { class: "mb-excerpt" }, text));
    const answer = input(t("mb.decide_placeholder"));
    const options = decisionOptions(item.body || "");
    const decide = async () => {
      const value = answer.value.trim();
      if (value) await act.comment(item.uid, { body: value, kind: "decided" });
      await act.status(item.uid, "done");
      sent();
      toast(t("needs.decided", { uid: item.uid }), "ok");
      onDone(m);
    };
    if (options.length) {
      card.appendChild(h("div", { class: "mb-options" }, options.map((o) => h("button", {
        class: "mb-option", type: "button", onclick: () => { answer.value = o; answer.dispatchEvent(new Event("input")); answer.focus(); },
      }, optionMarkdownNodes(o)))));
    }
    ctrlEnter(answer, () => decide().catch((err) => toast(err.message, "err")));
    card.append(answer, row(btn(t("mb.decide"), decide, { primary: true, iconName: "check", data: "decide" }),
      btn(t("mb.open"), async () => openUnit(), { data: "open" }), m.new ? btn(t("mb.read"), async () => { await markRead(); seenNow(); }, { data: "read" }) : null));
  } else if (m.kind === "review" || m.kind === "assigned") {
    const text = plainExcerpt(item.excerpt || "", 200);
    if (text) card.appendChild(h("p", { class: "mb-excerpt" }, text));
    if (isSetup) {
      card.appendChild(row(btn(t("start.review"), openSetup, { primary: true, iconName: "shield", data: "setup-review" })));
    } else if (m.source === "assigned" || item.kind === "review_group") {
      card.appendChild(row(btn(t("mb.open"), async () => { openUnit(); await markRead(); seenNow(); }, { primary: true, data: "open" }),
        m.source === "assigned"
          ? btn(t("needs.assigned.clear"), async () => { await act.seen({ clear: [item.key] }); onDone(m); }, { data: "clear" })
          : null));
    } else {
      const autoMembers = item.kind === "auto_group" && Array.isArray(item.members) && item.members.length > 1
        ? item.members.filter((mm) => mm?.uid)
        : [];
      if (autoMembers.length > 1) {
        const openMember = async (uid) => {
          const targetCtx = projectCtx(ctx, { id: m.project, name: m.projectName });
          await targetCtx.openUnit(uid, null, { revealPane: true });
        };
        card.appendChild(h("div", { class: "mb-auto-members" },
          ...autoMembers.map((mm) => h("button", {
            type: "button",
            class: "mb-auto-member-chip",
            title: `${mm.uid} · ${mm.title || ""}`.trim(),
            onclick: () => openMember(mm.uid),
          }, h("code", null, mm.uid), h("span", null, mm.title || mm.uid)))));
      }
      const note = input(t("mb.review_placeholder"));
      const targetMembers = autoMembers.length > 1 ? autoMembers : [item];
      const accept = async () => {
        const value = note.value.trim();
        for (const tm of targetMembers) {
          if (value) await act.comment(tm.uid, { body: value, kind: "accepted" });
          await act.status(tm.uid, reviewAcceptStatus(tm));
        }
        sent();
        toast(t(reviewAcceptedToastKey(item), { uid: targetMembers.map((tm) => tm.uid).join(", ") }), "ok");
        onDone(m);
      };
      const sendBack = async () => {
        const value = note.value.trim();
        if (!value) { toast(t("needs.reason_required"), "err"); note.focus(); return; }
        for (const tm of targetMembers) {
          await act.comment(tm.uid, { body: value, kind: "sent_back" });
          await act.status(tm.uid, reviewSendBackStatus(tm));
        }
        sent();
        toast(t("needs.sent_back", { uid: targetMembers.map((tm) => tm.uid).join(", ") }), "ok");
        onDone(m);
      };
      ctrlEnter(note, () => accept().catch((err) => toast(err.message, "err")));
      card.append(note, row(btn(t(reviewAcceptLabelKey(item)), accept, { primary: true, iconName: "check", data: "accept" }),
        btn(t("needs.send_back"), sendBack, { iconName: "arrowLeft", data: "send-back" }),
        btn(t("mb.open"), async () => openUnit(), { data: "open" })));
    }
  } else if (agentReply) {
    // An agent answered the person's message: Reply sends the next message
    // of the same conversation; Open conversation; Mark read.
    if (item.parent?.body) card.appendChild(h("div", { class: "mb-quote" }, t("mb.your_message", { text: plainExcerpt(item.parent.body, 120) })));
    card.appendChild(commentBody(item.body || "", { cls: "comment-body mb-rich mb-preview", project: m.project || "" }));
    const answer = input(t("conv.placeholder", { name: who }));
    const send = async () => {
      const value = answer.value.trim();
      if (!value) { answer.focus(); return; }
      await act.agentMessage({ body: value, target: item.target || "mine", ...(item.uid ? { unit: item.uid } : {}) });
      await act.seen({ items: [item.key] }).catch(() => {});
      sent();
      toast(t("agent_msg.sent_queue"), "ok");
      onDone(m);
    };
    ctrlEnter(answer, () => send().catch((err) => toast(err.message, "err")));
    card.append(answer, row(btn(t("mb.reply"), send, { primary: true, iconName: "send", data: "reply" }),
      btn(t("conv.open"), async () => openConv(), { data: "open" }),
      m.new ? btn(t("mb.read"), async () => { await markRead(); seenNow(); onDone(m); }, { data: "read" }) : null));
  } else if (m.kind === "reply") {
    if (item.parent?.body) card.appendChild(h("div", { class: "mb-quote" }, `${t("needs.replies.yours")}: ${plainExcerpt(item.parent.body, 120)}`));
    const replyText = plainExcerpt(item.body, 200);
    if (replyText) card.appendChild(h("p", { class: "mb-excerpt" }, replyText));
    const answer = input(t("comments.reply_placeholder", { name: who }));
    const send = async () => {
      const value = answer.value.trim();
      if (!value) { answer.focus(); return; }
      if (isGroupReply) {
        await act.reviewGroupComment(item.uid, { body: value });
        await act.seen({ items: [item.key] }).catch(() => {});
      } else if (item.kind === "owner_notice" && item.no_comment) {
        await act.comment(item.uid, { body: value, kind: "comment" });
        await act.seen({ items: [item.key] }).catch(() => {});
      } else {
        await act.comment(item.uid, { body: value, kind: "comment", reply_to: item.id });
        if (item.kind === "owner_notice") await act.seen({ items: [item.key] }).catch(() => {});
      }
      sent();
      toast(t("needs.replies.sent"), "ok");
      onDone(m);
    };
    ctrlEnter(answer, () => send().catch((err) => toast(err.message, "err")));
    card.append(answer, row(btn(t("mb.reply"), send, { primary: true, iconName: "send", data: "reply" }),
      btn(t("mb.open"), async () => openUnit(), { data: "open" }),
      btn(t("needs.replies.clear"), async () => { await act.seen({ clear: [item.key] }); onDone(m); }, { data: "clear" })));
  } else if (m.kind === "session" && item.state === "waiting") {
    // The agent ended its turn with questions (server: sessions/waiting.go):
    // the questions, or the decisions it filed (listed as decisions
    // already), then the answer box, Open session and Mark handled.
    const open = (item.decisions || []).filter((d) => d.open);
    if (open.length) {
      card.appendChild(h("div", { class: "mb-questions muted" }, t("needs.agent_q.decisions", { n: open.length }), " ",
        open.map((d) => h("button", { class: "link needs-uid", type: "button", title: d.title,
          onclick: () => (ctx?.S?.project?.id === m.project ? ctx.openUnit(d.uid, null, { revealPane: true }) : onOpenProject?.(m.project, `#/editor/${enc(`unit:${d.uid}`)}`)) }, d.uid))));
    } else {
      const questions = (item.questions?.length ? item.questions : [item.reason]).filter(Boolean).slice(0, 5);
      if (questions.length) card.appendChild(h("ul", { class: "mb-questions" }, questions.map((q) => h("li", null, q))));
    }
    const answer = input(t("needs.agent_q.reply_placeholder", { name: m.title }));
    const send = async () => {
      const value = answer.value.trim();
      if (!value) { answer.focus(); return; }
      await act.continueSession(item.id, value, item);
      await act.markSessionsSeen([item.id]).catch(() => {});
      sent();
      toast(t("needs.agent_q.sent"), "ok");
      onDone(m);
    };
    ctrlEnter(answer, () => send().catch((err) => toast(err.message, "err")));
    card.append(answer, row(btn(t("needs.agent_q.reply"), send, { primary: true, iconName: "send", data: "reply" }),
      btn(t("mb.open_session"), async () => openSession(), { data: "open" }),
      btn(t("needs.agent_q.handled"), async () => { await markRead(); onDone(m); }, { data: "handled" })));
  } else if (m.kind === "session") {
    if (item.reason) card.appendChild(h("div", { class: `mb-reason state-${item.state}` }, icon(item.state === "error" ? "alert" : "info", "sm"), item.reason));
    const preview = item.preview || {};
    if (preview.prompt) card.appendChild(h("div", { class: "mb-quote" }, t("mb.you_asked", { text: plainExcerpt(preview.prompt, 120) })));
    if (preview.text) card.appendChild(commentBody(preview.text, { cls: "comment-body mb-rich mb-preview", project: m.project || "" }));
    if (item.state === "approval") {
      for (const ap of item.approvals || []) {
        card.appendChild(h("div", { class: "mb-approval" },
          h("code", null, ap.tool || ""), " ", h("span", null, ap.description || ""),
          row(btn(t("mb.approve"), async () => { await act.approval(item.id, ap.id, "approve"); toast(t("mb.approved"), "ok"); onDone(m); }, { primary: true, iconName: "check", data: "approve" }),
            btn(t("mb.deny"), async () => { await act.approval(item.id, ap.id, "deny"); toast(t("mb.denied"), "ok"); onDone(m); }, { iconName: "ban", data: "deny" }))));
      }
      card.appendChild(row(btn(t("mb.open_session"), async () => openSession(), { data: "open" })));
    } else {
      const next = input(t("mb.continue_placeholder"));
      const go = async () => {
        const value = next.value.trim();
        if (!value) { next.focus(); return; }
        await act.continueSession(item.id, value, item);
        await act.markSessionsSeen([item.id]).catch(() => {});
        sent();
        toast(t("mb.continued"), "ok");
        onDone(m);
      };
      ctrlEnter(next, () => go().catch((err) => toast(err.message, "err")));
      card.append(next, row(btn(t("mb.continue"), go, { primary: true, iconName: "send", data: "continue" }),
        btn(t("mb.open_session"), async () => openSession(), { data: "open" }),
        btn(t("mb.read"), async () => { await markRead(); onDone(m); }, { data: "read" })));
    }
  }
  return card;
}

// ------------------------------------------------------------- across projects
/** Opens `project` and then `hash` in it (the board's links into a project). */
export async function openInProject(ctx, project, hash = "#/home", name = "", { beforeOpen = null, afterOpen = null } = {}) {
  if (ctx?.S?.project?.id !== project && ctx?.switchProject) {
    await ctx.switchProject({ id: project, name: name || project }, { targetHash: hash, beforeOpen, afterOpen });
    if (hash && location.hash !== hash) location.hash = hash;
    return;
  }
  if (typeof beforeOpen === "function") beforeOpen();
  if (typeof afterOpen === "function") afterOpen();
  if (hash) location.hash = hash;
}

/**
 * The personal board: every project of the person with something waiting or
 * active runtime (agents/GPU), laid out as half-screen command cards (2 columns
 * on desktop, 1 column below).  Each card shows a health badge, compact live
 * runtime widgets (action strip + agents + GPU) and its Needs you stream.
 * Hovering a card warms that project's cache so clicking enters seamlessly.
 */
export function globalBoard(ctx, { onModeChange = null, simpleMode = false, createSimpleFeed = null } = {}) {
  const root = h("section", { class: `mb mb-global${simpleMode ? " is-simple" : ""}`, tabindex: "-1" });
  const head = h("div", { class: "mb-head" });
  const body = h("div", { class: "mb-global-body" });
  root.append(head, body);
  let simpleWrap = null;
  let simpleTopSlot = null;
  let simpleMonitorSlot = null;
  let simpleLinesSlot = null;
  let simpleFeedEl = null;
  // Pin item & project ordering during live interactions (unread -> read) and reset on explicit refresh / re-entry.
  let pinnedEntryOrder = null; // Map<uKey, rankIndex>
  let pinnedProjOrder = null;  // Map<projectId, rankIndex>
  let pendingFreshSync = false;
  let paintDebounceTimer = 0;
  const schedulePaint = (delayMs = 80) => {
    if (paintDebounceTimer) clearTimeout(paintDebounceTimer);
    paintDebounceTimer = setTimeout(() => {
      paintDebounceTimer = 0;
      if (root.isConnected) paint();
    }, delayMs);
  };
  const stabilizeUnifiedEntries = (sorted) => {
    if (!sorted.length) return sorted;
    if (!pinnedEntryOrder) {
      pinnedEntryOrder = new Map(sorted.map((e, i) => [e.uKey || e.key, i]));
      return sorted;
    }
    for (const e of sorted) {
      const k = e.uKey || e.key;
      if (!pinnedEntryOrder.has(k)) pinnedEntryOrder.set(k, pinnedEntryOrder.size);
    }
    return sorted.slice().sort((a, b) => (pinnedEntryOrder.get(a.uKey || a.key) ?? 0) - (pinnedEntryOrder.get(b.uKey || b.key) ?? 0));
  };
  const stabilizeProjGroups = (groups) => {
    if (!groups.length) return groups;
    if (!pinnedProjOrder) {
      pinnedProjOrder = new Map(groups.map((g, i) => [g.project, i]));
      return groups;
    }
    for (const g of groups) {
      if (!pinnedProjOrder.has(g.project)) pinnedProjOrder.set(g.project, pinnedProjOrder.size);
    }
    return groups.slice().sort((a, b) => (pinnedProjOrder.get(a.project) ?? 0) - (pinnedProjOrder.get(b.project) ?? 0));
  };
  let data = cachedBoard("");
  const prefs = loadPrefs();
  const foldKey = `ark.globalBoardFold:${currentUsername() || "-"}`;
  let folded;
  try { folded = new Set(JSON.parse(localStorage.getItem(foldKey) || "[]")); } catch { folded = new Set(); }
  const saveFolds = () => { try { localStorage.setItem(foldKey, JSON.stringify([...folded])); } catch { /* storage unavailable */ } };
  const setFolded = (keys, on, anchorEl = null, foldId = "") => {
    for (const k of keys) if (on) folded.add(k); else folded.delete(k);
    saveFolds();
    const sel = foldId ? `[data-fold-key="${CSS.escape(foldId)}"]` : "";
    preserveLineFoldScroll({ anchorEl, anchorSelector: sel, containerEl: root, focusSelector: sel ? `${sel} .needs-branch-fold, ${sel} .mb-project-fold` : "", rerender: paint });
  };
  const onOpenProject = (pid, hash = "#/home", opts = {}) => {
    const proj = (data?.projects || []).find((p) => p.id === pid);
    return openInProject(ctx, pid, hash, proj?.name || pid, opts);
  };
  const onCardDone = (m) => {
    if (!data) return;
    data = dropMessage(data, m.project, m.source, m.key);
    boards.set("", { data, at: Date.now() });
    paint();
    setTimeout(() => reload(true), 600);
  };
  const countBubbleEl = (items) => {
    const unseen = items.filter((m) => m.new).length;
    return h("span", {
      class: `needs-count ${unseen ? "new" : "seen"}${items.length ? "" : " zero"}`,
      dataset: { unseen: String(unseen) },
      title: unseen ? t("needs.unseen_hint", { n: unseen }) : t("needs.all_seen_hint"),
    }, String(items.length));
  };

  const fmtNum = (n) => Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
  const barPct = (value, max) => (!value ? 0 : Math.max(8, Math.round((value / max) * 100)));
  const unifiedTrendEl = (ov, onOpenMap) => {
    const days = ov?.days || [];
    if (!days.length) return null;
    const max = Math.max(1, ...days.map((d) => Math.max(d.created || 0, d.completed || 0)));
    const totalCreated = days.reduce((s, d) => s + (Number(d.created) || 0), 0);
    const totalDone = days.reduce((s, d) => s + (Number(d.completed) || 0), 0);
    const bars = h("div", {
      class: "ov-bars", role: "img",
      "aria-label": t("home.trend_aria", { c: totalCreated, d: totalDone }),
    }, days.map((d) => h("div", {
      class: "ov-day", title: t("home.day_tip", { date: fmtDate(d.date), c: d.created || 0, d: d.completed || 0 }),
      dataset: { date: d.date },
    },
      h("span", { class: "ov-bar created", style: { height: `${barPct(d.created, max)}%` } }),
      h("span", { class: "ov-bar done", style: { height: `${barPct(d.completed, max)}%` } }))));
    const first = days[0]?.date;
    return h("button", {
      class: "ov-trend", type: "button", dataset: { kpi: "trend" },
      title: t("home.trend_title_14"),
      onclick: () => onOpenMap?.(),
    },
      h("div", { class: "ov-trend-head" },
        h("span", { class: "ov-kpi-k" }, t("home.trend")),
        h("span", { class: "ov-legend" },
          h("span", { class: "ov-key created" }), t("home.created"),
          h("b", { dataset: { total: "created" } }, fmtNum(totalCreated)),
          h("span", { class: "ov-key done" }), t("home.completed"),
          h("b", { dataset: { total: "done" } }, fmtNum(totalDone)))),
      bars,
      h("div", { class: "ov-axis" }, h("span", null, first ? fmtDate(first) : ""), h("span", null, t("home.today"))));
  };

  const unifiedHeroBackdrop = () => {
    const ns = "http://www.w3.org/2000/svg";
    const el = (tag, attrs = {}) => {
      const n = document.createElementNS(ns, tag);
      for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
      return n;
    };
    const pts = [
      [250, 26, 7, "var(--accent)"], [305, 58, 9, "var(--accent)"], [368, 34, 7, "var(--green)"],
      [415, 76, 10, "var(--accent)"], [282, 114, 8, "var(--purple, #8b5cf6)"], [352, 104, 11, "var(--accent)"],
      [430, 134, 8, "var(--green)"], [322, 162, 9, "var(--amber)"], [392, 174, 8, "var(--accent)"],
      [258, 166, 6, "var(--green)"], [456, 48, 6, "var(--purple, #8b5cf6)"], [464, 104, 7, "var(--amber)"],
    ];
    const edges = [
      [0, 1], [1, 2], [1, 5], [2, 3], [3, 5], [3, 6], [4, 5], [4, 7],
      [5, 6], [5, 7], [5, 8], [6, 8], [7, 8], [7, 9], [2, 10], [3, 11], [6, 11],
    ];
    const svg = el("svg", { class: "mb-hero-svg", viewBox: "0 0 490 205", preserveAspectRatio: "xMaxYMid slice", "aria-hidden": "true" });
    for (const [a, b] of edges) {
      svg.appendChild(el("line", {
        x1: pts[a][0], y1: pts[a][1], x2: pts[b][0], y2: pts[b][1],
        stroke: "var(--accent)", "stroke-opacity": "0.18", "stroke-width": "1.3",
      }));
    }
    for (const [cx, cy, r, col] of pts) {
      svg.appendChild(el("circle", { cx, cy, r: r + 3.5, fill: col, "fill-opacity": "0.11" }));
      svg.appendChild(el("circle", { cx, cy, r, fill: "var(--card)", stroke: col, "stroke-opacity": "0.55", "stroke-width": "1.5" }));
      svg.appendChild(el("circle", { cx, cy, r: Math.max(2, r * 0.32), fill: col, "fill-opacity": "0.7" }));
    }
    return h("div", { class: "hero-graph mb-hero-backdrop", "aria-hidden": "true", inert: true }, svg);
  };

  const kindMinisEl = (items) => {
    const c = messageCounts(items);
    const active = MESSAGE_KINDS.filter((k) => c[k]);
    if (!active.length) return null;
    return h("span", { class: "hc-minis" }, active.map((k) => h("span", {
      class: `hc-mini kind-${k}`, title: t(`mb.kind.${k}`),
    }, icon(KIND_ICON[k], "sm"), String(c[k]))));
  };

  const buildViewSwitch = (viewMode) => h("div", {
    class: "mb-view-switch segmented", role: "group", "aria-label": t("mb.view_mode"), dataset: { mbViewMode: viewMode },
  }, ...GLOBAL_BOARD_MODES.map((mode) => h("button", {
    class: `seg-btn${viewMode === mode ? " on" : ""}`,
    type: "button",
    "aria-pressed": String(viewMode === mode),
    dataset: { viewMode: mode },
    onclick: () => {
      if (prefs.viewMode === mode) return;
      prefs.viewMode = mode;
      savePrefs(prefs);
      paint();
    },
  }, t(`mb.view.${mode}`))));

  const buildUnreadToggle = (onlyUnread) => h("label", {
    class: `mb-unread-only${onlyUnread ? " is-on" : ""}`, "data-mb-unread-only": "",
  },
    h("input", {
      type: "checkbox",
      checked: onlyUnread,
      onchange: (e) => { prefs.onlyUnread = Boolean(e.target.checked); savePrefs(prefs); paint(); },
    }),
    h("span", null, t("mb.only_unread")));

  const syncSessionsBtns = () => {
    const open = Boolean(ctx.isSessionSidebarOpen?.());
    for (const btn of root.querySelectorAll("[data-mb-sessions-toggle]")) {
      btn.classList.toggle("is-on", open);
      btn.setAttribute("aria-pressed", String(open));
    }
  };
  let sessionsListenerMounted = false;
  const onWorkbenchChanged = () => {
    if (root.isConnected) sessionsListenerMounted = true;
    else if (sessionsListenerMounted) {
      window.removeEventListener("ark:workbench-changed", onWorkbenchChanged);
      return;
    }
    syncSessionsBtns();
  };
  window.addEventListener("ark:workbench-changed", onWorkbenchChanged);

  const buildSessionsBtn = (runningCount = 0) => {
    const open = Boolean(ctx.isSessionSidebarOpen?.());
    const count = Math.max(0, Number(runningCount) || 0);
    return h("button", {
      class: `mb-sessions-btn${open ? " is-on" : ""}${count > 0 ? " has-running" : ""}`,
      type: "button",
      "aria-pressed": String(open),
      "data-mb-sessions-toggle": "",
      title: t("mb.sessions_btn_hint"),
      onclick: () => {
        if (ctx.toggleSessionSidebar) ctx.toggleSessionSidebar();
        else ctx.openSessionSidebar?.();
        syncSessionsBtns();
      },
    },
      icon("message", "sm"),
      h("span", null, t("mb.sessions_btn")),
      count > 0 ? h("span", { class: "mb-sessions-badge", title: t("mb.sessions_running_n", { n: count }) }, String(count)) : null);
  };

  // Multi-select project filter popover (persists open across live re-renders while checking boxes).
  let filterOpen = false;
  let filterSearch = "";
  let filterPopoverEl = null;
  let filterAnchorBtn = null;
  let filterLatestEntries = [];
  let filterLatestOnlyUnread = false;

  const setSelectedProjects = (next, availableIds) => {
    prefs.selectedProjects = normalizeSelectedProjects(next, availableIds);
    prefs.unifiedProject = "all"; // i18n-ignore: sentinel id
    savePrefs(prefs);
    paint();
  };

  const positionFilterPopover = () => {
    if (!filterPopoverEl || !filterAnchorBtn || !filterAnchorBtn.isConnected) return;
    const rect = filterAnchorBtn.getBoundingClientRect();
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 800;
    const width = Math.min(340, Math.max(268, vw - 24));
    filterPopoverEl.style.width = `${width}px`;
    const left = Math.max(12, Math.min(rect.left, vw - width - 12));
    const spaceBelow = vh - rect.bottom - 14;
    const spaceAbove = rect.top - 14;
    const openUp = spaceBelow < 260 && spaceAbove > spaceBelow;
    filterPopoverEl.style.left = `${Math.round(left)}px`;
    if (openUp) {
      filterPopoverEl.style.top = "";
      filterPopoverEl.style.bottom = `${Math.round(vh - rect.top + 6)}px`;
    } else {
      filterPopoverEl.style.bottom = "";
      filterPopoverEl.style.top = `${Math.round(rect.bottom + 6)}px`;
    }
  };

  const onFilterOutsideClick = (event) => {
    if (!filterOpen) return;
    if (!root.isConnected) { closeFilterPopover(); return; }
    if (filterPopoverEl?.contains(event.target)) return;
    if (filterAnchorBtn?.contains(event.target)) return;
    closeFilterPopover();
  };
  const onFilterKeydown = (event) => {
    if (event.key === "Escape" && filterOpen) {
      event.preventDefault();
      closeFilterPopover();
      filterAnchorBtn?.focus();
    }
  };
  const onFilterViewportChange = () => {
    if (!filterOpen) return;
    if (!root.isConnected) { closeFilterPopover(); return; }
    positionFilterPopover();
  };

  function closeFilterPopover() {
    filterOpen = false;
    if (filterPopoverEl) {
      filterPopoverEl.remove();
      filterPopoverEl = null;
    }
    if (filterAnchorBtn) filterAnchorBtn.setAttribute("aria-expanded", "false");
    document.removeEventListener("pointerdown", onFilterOutsideClick, true);
    document.removeEventListener("keydown", onFilterKeydown, true);
    window.removeEventListener("resize", onFilterViewportChange);
    window.removeEventListener("scroll", onFilterViewportChange, true);
    window.removeEventListener("hashchange", closeFilterPopover);
  }

  function renderFilterPopover() {
    if (!filterOpen) return;
    if (!root.isConnected || !filterAnchorBtn?.isConnected) { closeFilterPopover(); return; }
    const allEntries = filterLatestEntries;
    const onlyUnread = filterLatestOnlyUnread;
    const availableIds = allEntries.map((e) => e.project.id);
    const selected = normalizeSelectedProjects(prefs.selectedProjects, availableIds);
    const selectedSet = selected === null ? new Set(availableIds) : new Set(selected);
    const selectedCount = selectedSet.size;
    const totalCount = allEntries.length;
    const unreadIds = allEntries
      .filter((e) => e.messages.some((m) => m.new))
      .map((e) => e.project.id);

    if (!filterPopoverEl) {
      filterPopoverEl = h("div", {
        class: "mb-proj-popover",
        role: "dialog",
        "aria-label": t("mb.filter_project_title"),
        dataset: { mbProjPopover: "1" },
      });
      document.body.appendChild(filterPopoverEl);
      document.addEventListener("pointerdown", onFilterOutsideClick, true);
      document.addEventListener("keydown", onFilterKeydown, true);
      window.addEventListener("resize", onFilterViewportChange);
      window.addEventListener("scroll", onFilterViewportChange, true);
      window.addEventListener("hashchange", closeFilterPopover);
    }

    const prevList = filterPopoverEl.querySelector(".mb-proj-list");
    const prevScrollTop = prevList ? prevList.scrollTop : 0;
    const hadSearchFocus = document.activeElement?.classList?.contains("mb-proj-search");
    const selStart = hadSearchFocus ? document.activeElement.selectionStart : null;

    clear(filterPopoverEl);
    const q = filterSearch.trim().toLowerCase();
    const visibleEntries = q
      ? allEntries.filter(({ project }) => `${project.name || ""} ${project.id || ""}`.toLowerCase().includes(q))
      : allEntries;

    const searchInput = allEntries.length >= 6
      ? h("input", {
        class: "input mb-proj-search",
        type: "search",
        value: filterSearch,
        placeholder: t("mb.filter_project_search"),
        "aria-label": t("mb.filter_project_search"),
        oninput: (e) => {
          filterSearch = e.target.value || "";
          renderFilterPopover();
        },
      })
      : null;

    const listEl = h("div", { class: "mb-proj-list", role: "listbox", "aria-multiselectable": "true" },
      visibleEntries.length
        ? visibleEntries.map(({ project, messages }) => {
          const checked = selectedSet.has(project.id);
          const c = messageCounts(filterUnreadMessages(messages, onlyUnread));
          const hm = healthMeta(project.pulse?.health || (c.total ? "attention" : "idle"));
          return h("div", { class: `mb-proj-row${checked ? " is-checked" : ""}`, dataset: { project: project.id } },
            h("label", { class: "mb-proj-option" },
              h("input", {
                type: "checkbox",
                checked,
                onchange: () => {
                  setSelectedProjects(toggleSelectedProject(prefs.selectedProjects, project.id, availableIds), availableIds);
                },
              }),
              h("span", { class: `hw-dot ${hm.tone}` }),
              h("span", { class: "mb-proj-option-name", title: project.name || project.id }, project.name || project.id),
              h("span", { class: "mb-proj-option-meta" },
                c.new ? h("span", { class: "mb-new" }, t("mb.new_n", { n: c.new })) : null,
                h("span", { class: "mb-count" }, String(c.total)))),
            h("button", {
              class: "mb-proj-only",
              type: "button",
              title: `${t("mb.filter_project_only")} · ${project.name || project.id}`,
              onclick: (e) => {
                e.preventDefault();
                e.stopPropagation();
                setSelectedProjects([project.id], availableIds);
              },
            }, t("mb.filter_project_only")));
        })
        : h("div", { class: "mb-proj-empty muted" }, t("mb.filter_project_no_match")));

    filterPopoverEl.append(...[
      h("div", { class: "mb-proj-pop-head" },
        h("div", { class: "mb-proj-pop-title-wrap" },
          h("span", { class: "mb-proj-pop-title" }, t("mb.filter_project_title")),
          h("span", { class: "mb-proj-pop-count" }, t("mb.filter_project_selected", { selected: selectedCount, total: totalCount }))),
        h("button", {
          class: "icon-btn mb-proj-pop-close",
          type: "button",
          title: t("action.close"),
          "aria-label": t("action.close"),
          onclick: () => closeFilterPopover(),
        }, icon("x", "sm"))),
      searchInput,
      h("div", { class: "mb-proj-quick" },
        h("button", {
          class: `mb-proj-quick-btn${selected === null ? " is-on" : ""}`,
          type: "button",
          onclick: () => setSelectedProjects(null, availableIds),
        }, t("mb.filter_project_select_all")),
        unreadIds.length
          ? h("button", {
            class: "mb-proj-quick-btn",
            type: "button",
            onclick: () => setSelectedProjects(unreadIds, availableIds),
          }, t("mb.filter_project_unread"))
          : null,
        h("button", {
          class: `mb-proj-quick-btn${selected !== null && selected.length === 0 ? " is-on" : ""}`,
          type: "button",
          onclick: () => setSelectedProjects([], availableIds),
        }, t("mb.filter_project_clear"))),
      listEl,
      h("div", { class: "mb-proj-pop-foot" },
        selected !== null
          ? h("button", {
            class: "btn sm ghost",
            type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects"))
          : h("span", null),
        h("button", {
          class: "btn sm primary",
          type: "button",
          onclick: () => closeFilterPopover(),
        }, t("mb.filter_project_done"))),
    ].filter(Boolean));

    listEl.scrollTop = prevScrollTop;
    positionFilterPopover();
    if (hadSearchFocus && searchInput) {
      searchInput.focus();
      if (selStart !== null) searchInput.setSelectionRange(selStart, selStart);
    }
  }

  const buildProjectFilterBtn = (allEntries, onlyUnread) => {
    filterLatestEntries = allEntries;
    filterLatestOnlyUnread = onlyUnread;
    if (allEntries.length <= 1) {
      filterAnchorBtn = null;
      if (filterOpen) closeFilterPopover();
      return null;
    }
    const availableIds = allEntries.map((e) => e.project.id);
    const selected = normalizeSelectedProjects(prefs.selectedProjects, availableIds);
    const isFiltered = selected !== null;
    const selectedCount = isFiltered ? selected.length : allEntries.length;
    const selectedNames = isFiltered
      ? allEntries.filter((e) => selected.includes(e.project.id)).map((e) => e.project.name || e.project.id)
      : [];
    const btn = h("button", {
      class: `mb-proj-filter-btn${isFiltered ? " is-on" : ""}${filterOpen ? " is-open" : ""}`,
      type: "button",
      "aria-haspopup": "dialog",
      "aria-expanded": String(filterOpen),
      dataset: { mbProjectFilter: isFiltered ? `${selectedCount}/${allEntries.length}` : "all" },
      title: isFiltered && selectedNames.length
        ? `${t("mb.filter_project_title")}: ${selectedNames.join(", ")}`
        : t("mb.filter_project_title"),
      onclick: (e) => {
        e.stopPropagation();
        filterAnchorBtn = btn;
        if (filterOpen) {
          closeFilterPopover();
        } else {
          filterOpen = true;
          btn.setAttribute("aria-expanded", "true");
          btn.classList.add("is-open");
          renderFilterPopover();
        }
      },
    },
      icon("filter", "sm"),
      h("span", { class: "mb-proj-filter-label" }, t("mb.filter_project")),
      h("span", { class: "mb-proj-filter-badge" }, isFiltered ? `${selectedCount}/${allEntries.length}` : t("mb.filter_project_all")),
      icon("chevron", "sm"));
    filterAnchorBtn = btn;
    return btn;
  };

  const paintUnified = (allEntries, onlyUnread) => {
    const projectMap = new Map(allEntries.map((e) => [e.project.id, e.project]));
    const availableIds = allEntries.map((e) => e.project.id);
    const selectedProjects = normalizeSelectedProjects(prefs.selectedProjects, availableIds);
    const isFiltered = selectedProjects !== null;
    const scopedEntries = filterEntriesByProjects(allEntries, selectedProjects);
    const scopedProjects = scopedEntries.map((e) => e.project);
    const dropDoneSessions = (list) => list.filter((m) => {
      if (m?.kind !== "session") return true;
      const st = String(m.item?.state || m.item?.status || "").toLowerCase();
      return st !== "done" && st !== "completed";
    });
    const scopedAllUnfilteredRead = dropDoneSessions(allBoardMessages(data || {}, { onlyUnread: false, projects: selectedProjects }));
    const scopedAll = dropDoneSessions(allBoardMessages(data || {}, { onlyUnread, projects: selectedProjects }));
    const scopedCounts = messageCounts(scopedAllUnfilteredRead);
    const visibleWithMsgs = filterUnreadProjects(scopedEntries, onlyUnread).length;
    const counts = unifiedKindCounts(scopedAll);
    const kindFilter = prefs.unifiedKind && (prefs.unifiedKind === "all" || MESSAGE_KINDS.includes(prefs.unifiedKind))
      ? prefs.unifiedKind
      : "all";
    const shown = filterKind(scopedAll, kindFilter);
    const groupMode = normalizeUnifiedGroupMode(prefs.unifiedGroup);

    const wrap = h("div", { class: "mb-unified-wrap mb-unified-home ov-page" });
    const singleProjObj = isFiltered && selectedProjects.length === 1 ? projectMap.get(selectedProjects[0]) : null;
    const fallbackPid = singleProjObj?.id || scopedEntries[0]?.project?.id || ctx?.S?.project?.id || "";
    const aggOv = aggregateOverview(scopedProjects);
    const pulsedProjects = scopedProjects.filter((p) => p?.pulse);
    const topTokenSeries = !isFiltered ? (data?.token_series || null) : null;
    const aggPulse = (pulsedProjects.length || topTokenSeries)
      ? aggregateRuntimePulse(pulsedProjects, { tokenSeries: topTokenSeries })
      : null;
    const scopeKey = isFiltered ? selectedProjects.join(",") || "none" : "all"; // i18n-ignore: internal cache key

    const sessionProjMap = new Map();
    for (const it of aggPulse?.agents?.items || []) if (it.id && it.project_id) sessionProjMap.set(it.id, it.project_id);
    for (const s of aggPulse?.token_series?.sessions || []) { const sid = tokenSeriesSessionId(s); if (sid && s.project_id) sessionProjMap.set(sid, s.project_id); }
    const resolvePid = (item) => item?.project_id || fallbackPid;
    const focusUnifiedNeeds = (kind) => {
      if (simpleFeedEl?.focusChannel && simpleFeedEl.focusChannel(kind)) {
        return;
      }
      const target = {
        approval: "review",
        acceptance: "review",
        decision: "decision",
        replies: "reply",
        session: "session",
        assigned: "assigned",
      }[kind] || "all";
      if (prefs.unifiedKind !== target) {
        prefs.unifiedKind = target;
        savePrefs(prefs);
        paint();
      }
      requestAnimationFrame(() => {
        root.querySelector(".mb-unified-panel")?.scrollIntoView({ block: "start", behavior: "smooth" });
      });
    };

    const sharedRuntimeOpts = aggPulse ? {
      pulse: aggPulse,
      ov: aggOv.hasData ? aggOv : null,
      stats: aggOv.stats,
      projectId: `unified:${scopeKey}`,
      compact: false,
      trendEl: aggOv.hasData ? unifiedTrendEl(aggOv, () => { if (fallbackPid) onOpenProject(fallbackPid, "#/map"); }) : null,
      onOpenSession: (sid, item) => {
        const pid = item?.project_id || sessionProjMap.get(sid) || fallbackPid;
        if (ctx.openSessionInSidebar?.(sid, { projectId: pid })) return;
        if (!pid) return;
        onOpenProject(pid, "#/execute/sessions", {
          afterOpen: () => { ctx.S.selectedSessionId = sid; ctx.S.sessionThreadMode = "thread"; },
        });
      },
      onOpenSessions: () => {
        if (ctx.canOpenSessionSidebar?.()) { ctx.openSessionSidebar?.(); return; }
        if (fallbackPid) onOpenProject(fallbackPid, "#/execute/sessions");
      },
      onOpenUnit: (uid, item) => {
        const pid = resolvePid(item);
        const pname = item?.project_name || projectMap.get(pid)?.name || pid;
        if (pid && uid) openUnitInSideDrawer(ctx, pid, pname, uid);
      },
      onOpenGpu: (job) => {
        const pid = resolvePid(job);
        if (pid) onOpenProject(pid, "#/execute/gpu");
      },
      onOpenDevices: () => { if (fallbackPid) onOpenProject(fallbackPid, "#/execute/resources"); }, onOpenDeviceSettings: () => (ctx.openSettingsAt ? ctx.openSettingsAt("mobile") : (fallbackPid && onOpenProject(fallbackPid, "#/execute/resources"))),
      onOpenReview: focusUnifiedNeeds,
      onOpenMap: () => { if (fallbackPid) onOpenProject(fallbackPid, "#/map"); },
      onTokenSeriesUpdated: (ts) => { if (!isFiltered && data && ts) data.token_series = ts; },
      onRefreshPulse: async ({ window: win, fresh = false } = {}) => {
        if (win && !fresh) {
          const fast = await fetchTokenSeriesWindow(`unified:${scopeKey}`, win);
          if (fast.supported && fast.tokenSeries) {
            if (!isFiltered && data) data.token_series = fast.tokenSeries;
            return { tokenSeries: fast.tokenSeries };
          }
        }
        return reload(Boolean(fresh), win);
      },
    } : null;

    // 1. Top Home-equivalent row (.ov-top): pinned flush to the top of the page.
    // All MyBoard header copy & controls (including multi-select project filter) live directly inside the Hero card.
    const heroCard = h("section", { class: "hero ov-head mb-unified-hero" },
      unifiedHeroBackdrop(),
      h("div", { class: "hero-content" },
        h("div", { class: "hero-kicker mb-hero-kicker" },
          h("span", { class: "dot" }),
          h("span", null, singleProjObj ? t("overview.hero_kicker") : t("mb.global_eyebrow")),
          h("span", { class: "dot-sep" }, "·"),
          h("span", { class: "mb-hero-summary" }, t("mb.global_summary", { n: visibleWithMsgs })),
          scopedCounts.new ? h("span", { class: "mb-new" }, t("mb.new_n", { n: scopedCounts.new })) : null,
          h("button", {
            class: "icon-btn mb-refresh", type: "button",
            title: t("action.refresh"), "aria-label": t("action.refresh"),
            onclick: () => reload(true),
          }, icon("refresh", "sm"))),
        h("h1", { class: "ov-title", title: t("mb.global_sub") }, singleProjObj ? (singleProjObj.name || singleProjObj.id) : t("mb.global_title")),
        h("div", { class: "hero-meta" },
          h("div", { class: "hero-meta-pills" },
            isFiltered
              ? h("span", { class: "pill mb-hero-filter-pill" }, t("mb.projects_selected_n", { selected: scopedEntries.length, total: allEntries.length }))
              : h("span", { class: "pill" }, t("mb.projects_n", { n: fmtNum(scopedEntries.length) })),
            aggOv.hasData ? h("span", { class: "pill" }, `${fmtNum(aggOv.stats.total)} ${t("overview.stats.total")}`) : null,
            aggOv.hasData ? h("span", { class: "pill" }, `${fmtNum(aggOv.stats.links)} ${t("common.links")}`) : null,
            aggOv.hasData ? h("span", { class: "pill" }, `${fmtNum(aggOv.stats.by_type.claim)} ${typeLabel("claim")}`) : null,
            aggOv.hasData ? h("span", { class: "pill" }, `${fmtNum(aggOv.stats.by_type.task)} ${typeLabel("task")}`) : null),
          aggOv.updated ? h("div", { class: "hero-meta-sub" },
            h("span", { class: "muted" }, `${t("overview.updated")} ${relativeTime(aggOv.updated)}`)) : null),
        h("div", { class: "hero-actions ov-actions mb-hero-actions" },
          simpleMode ? null : buildViewSwitch("unified"),
          buildProjectFilterBtn(allEntries, onlyUnread),
          buildUnreadToggle(onlyUnread),
          buildSessionsBtn(aggPulse?.agents?.running || 0),
          singleProjObj ? h("button", {
            class: "ghost-btn hero-secondary", type: "button",
            onclick: () => onOpenProject(singleProjObj.id, "#/home"),
          }, icon("overview", "sm"), t("mb.enter_project")) : null,
          fallbackPid ? h("button", {
            class: "ghost-btn hero-secondary", type: "button",
            onclick: () => onOpenProject(fallbackPid, "#/map"),
          }, icon("map", "sm"), t("overview.map_short")) : null)));

    const topRow = h("div", { class: "ov-top mb-unified-top" },
      heroCard,
      sharedRuntimeOpts ? runtimeCommandPanel(ctx, { ...sharedRuntimeOpts, layout: "summary" }) : null);
    const monitorDeckEl = (!simpleMode && sharedRuntimeOpts)
      ? runtimeCommandPanel(ctx, { ...sharedRuntimeOpts, layout: "monitors" })
      : null;
    if (!simpleMode && typeof createSimpleFeed !== "function") {
      wrap.appendChild(topRow);
      if (monitorDeckEl) wrap.appendChild(monitorDeckEl);
    }

    // 3. Home-layout Needs You panel (hc-panel): strictly aligned 1:1 with NeedsYou
    //    (inline previews, review highlights, anchors, rounds, diff badges, filters,
    //     bulk accept, mark-all-read, and right-hand Inspector drawer on click).
    const pCtxMap = new Map();
    let loadingNeedsCount = 0;
    const rawCenterEntries = [];
    const allNeedsUnits = [];
    const pendingLoads = [];
    for (const { project } of scopedEntries) {
      const p = projectCtx(ctx, project);
      pCtxMap.set(project.id, p);
      if (!p.loaded || p.stale) {
        loadingNeedsCount += 1;
        pendingLoads.push(ensureProjectNeeds(p).catch(() => {}));
      }
      if (p.loaded) {
        const list = projectCenterEntries(p, { onlyUnread: false, sessions: project.groups?.session || [] });
        for (const e of list) {
          rawCenterEntries.push({
            ...e,
            project: project.id,
            projectName: project.name || project.id,
            pCtx: p,
            uKey: `${project.id}\u0001${e.key}`,
          });
        }
        allNeedsUnits.push(...(p.S.needsYou || []));
      }
    }
    if (pendingLoads.length) {
      Promise.allSettled(pendingLoads).then(() => {
        if (root.isConnected && (simpleMode || normalizeGlobalBoardMode(prefs.viewMode) === "unified")) schedulePaint(40);
      });
    }
    const allCenterEntries = stabilizeUnifiedEntries(sortEntries(rawCenterEntries));
    const readScopedEntries = onlyUnread ? allCenterEntries.filter((e) => Boolean(e.new)) : allCenterEntries;
    const uFilter = normalizeNeedsFilter(prefs.unifiedFilter || {});
    const uFiltered = needsFilterActive(uFilter);
    const filteredCenterEntries = filterByNeedsFilter(readScopedEntries, uFilter, needsFacetValues);
    const facets = needsFacets([
      ...allNeedsUnits,
      ...allCenterEntries
        .filter((e) => e.kind !== "decision" && e.kind !== "review")
        .map((e) => ({ type: e.data?.type || "", branches: e.branches })),
    ]);
    const needsOnlyFacets = needsFacets(allNeedsUnits);
    facets.kind = needsOnlyFacets.kind;
    facets.assignee = needsOnlyFacets.assignee;
    const centerCounts = entryCounts(filteredCenterEntries);
    const shownEntries = filterEntries(filteredCenterEntries, kindFilter);
    const setUnifiedFilter = (next) => {
      prefs.unifiedFilter = normalizeNeedsFilter(next);
      savePrefs(prefs);
      paint();
    };

    // Unread notices across selected projects (for "Mark all read" in header).
    const unreadNoticesByProj = new Map();
    for (const e of shownEntries) {
      if ((e.kind === "reply" || e.kind === "assigned") && e.new) {
        if (!unreadNoticesByProj.has(e.project)) unreadNoticesByProj.set(e.project, { pCtx: e.pCtx, keys: [] });
        unreadNoticesByProj.get(e.project).keys.push(e.key);
      }
    }
    const totalUnreadNotices = [...unreadNoticesByProj.values()].reduce((n, g) => n + g.keys.length, 0);
    const markAllUnifiedNoticesRead = async () => {
      await Promise.all([...unreadNoticesByProj.values()].map(({ pCtx, keys }) => markNoticesRead(pCtx, keys)));
      paint();
    };

    // Single-project bulk accept in panel header (multi-project also offers per-project bulk accept on each project head).
    const singleProjCtx = singleProjObj ? pCtxMap.get(singleProjObj.id) : null;
    const singleReviewable = singleProjCtx
      ? (singleProjCtx.S.needsYou || []).filter((item) => item.status === "review" && item.kind !== "review_group" && item.type !== "decision")
      : [];

    const bubbleCountsSource = loadingNeedsCount > 0 && !allCenterEntries.length ? scopedAll : filteredCenterEntries;
    const panel = h("section", {
      class: "panel needs-panel hc-panel mb-unified-panel",
      "aria-label": t("mb.unified_title"),
      tabindex: "-1",
      dataset: { mode: groupMode, kind: kindFilter, hcProject: scopeKey },
    },
      h("div", { class: "panel-head hc-head" },
        h("h3", { title: t("mb.hint") }, t("mb.unified_title"), countBubbleEl(bubbleCountsSource)),
        h("span", { class: "needs-head-actions" },
          singleReviewable.length > 1 ? h("button", {
            class: "link needs-bulk", type: "button",
            onclick: () => bulkAcceptDialog(singleProjCtx, singleReviewable),
          }, t("needs.bulk_accept")) : null,
          totalUnreadNotices > 1 ? h("button", {
            class: "link needs-read-all", type: "button", title: t("needs.read_all_title"),
            onclick: () => markAllUnifiedNoticesRead(),
          }, t("needs.read_all_n", { n: totalUnreadNotices })) : null,
          singleProjObj ? h("button", {
            class: "link", type: "button",
            onclick: () => onOpenProject(singleProjObj.id, "#/home"),
          }, t("mb.enter_project")) : null,
          isFiltered ? h("button", {
            class: "link", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects")) : null)),
      h("div", { class: "hc-bar" },
        h("div", { class: "hc-chips", role: "toolbar", "aria-label": t("mb.filter") },
          ["all", ...MESSAGE_KINDS].map((k) => kindChip(k, allCenterEntries.length ? centerCounts : counts, kindFilter, (next) => { // i18n-ignore: kind ids, labels from t()
            prefs.unifiedKind = next;
            savePrefs(prefs);
            paint();
          })))));

    // Full NeedsYou filter bar (type / kind / assignee) + group-by switch + multi-level fold bar
    const tools = h("div", { class: "hc-tools mb-unified-tools" });
    if (allCenterEntries.length) {
      tools.appendChild(needsFilterBar(facets, uFilter, setUnifiedFilter, { foldKey: `needs:unified:${scopeKey}` }));
    }
    const foldMeta = []; // [{ key, depth }]
    const right = h("div", { class: "hc-tools-right" },
      h("div", { class: "segmented hc-mode", role: "group", "aria-label": t("mb.group_by"), title: t("hc.keys") },
        ...UNIFIED_GROUP_MODES.map((g) => h("button", {
          class: `seg-btn${groupMode === g ? " on" : ""}`, type: "button", "aria-pressed": String(groupMode === g),
          dataset: { mode: g },
          onclick: () => { prefs.unifiedGroup = g; savePrefs(prefs); paint(); },
        }, t(`mb.group.${g}`)))));
    tools.appendChild(right);
    panel.appendChild(tools);

    // Watch seen marks per project (identical to Home NeedsYou)
    for (const [pid, pCtx] of pCtxMap.entries()) {
      if (!pCtx.loaded) continue;
      const pNeeds = shownEntries
        .filter((e) => e.project === pid && (e.kind === "decision" || e.kind === "review"))
        .map((e) => ({ kind: "item", item: e.data }));
      if (pNeeds.length) {
        watchNeedsSeen(pCtx, panel, null, pNeeds, {
          filtered: uFiltered || kindFilter !== "all" || onlyUnread || isFiltered,
          shownCount: () => pNeeds.length,
        });
      }
    }

    const finishUnifiedMount = (unifiedPanel) => {
      if (typeof createSimpleFeed === "function") {
        if (!simpleWrap) {
          simpleTopSlot = h("div", { class: "mb-simple-top-slot" });
          simpleMonitorSlot = h("div", { class: "mb-simple-monitor-slot" });
          simpleLinesSlot = h("div", { class: "mb-simple-lines-slot" });
          simpleFeedEl = createSimpleFeed({ renderLinesView: () => simpleLinesSlot });
          simpleWrap = h("div", {
            class: `mb-unified-wrap mb-unified-home ov-page${simpleMode ? " mb-simple-wrap" : " mb-full-feed-wrap"}`,
          }, simpleTopSlot, simpleMonitorSlot, simpleFeedEl);
        }
        simpleTopSlot.replaceChildren(topRow);
        if (monitorDeckEl) {
          simpleMonitorSlot.hidden = false;
          simpleMonitorSlot.replaceChildren(monitorDeckEl);
        } else {
          simpleMonitorSlot.hidden = true;
          clear(simpleMonitorSlot);
        }
        simpleLinesSlot.replaceChildren(unifiedPanel);
        if (simpleWrap.parentElement !== body || body.childElementCount !== 1) {
          body.replaceChildren(simpleWrap);
        }
        const needsByProject = new Map();
        for (const [pid, p] of pCtxMap) {
          if (p.loaded && Array.isArray(p.S?.needsYou)) needsByProject.set(pid, p.S.needsYou);
        }
        const freshSync = pendingFreshSync;
        pendingFreshSync = false;
        simpleFeedEl?.syncExternalBoard?.({ data, selectedProjects, onlyUnread, fresh: freshSync, needsByProject });
        return;
      }
      wrap.appendChild(unifiedPanel);
      body.replaceChildren(wrap);
    };

    if (!shownEntries.length) {
      const noProjectsPicked = isFiltered && selectedProjects.length === 0;
      if (loadingNeedsCount > 0 && !noProjectsPicked) {
        panel.appendChild(h("div", { class: "empty sm hc-empty muted" }, t("action.loading")));
        finishUnifiedMount(panel);
        return;
      }
      const emptyMsg = noProjectsPicked
        ? t("mb.filter_project_empty")
        : (onlyUnread && allCenterEntries.length && !readScopedEntries.length
          ? t("mb.unread_empty")
          : (uFiltered && readScopedEntries.length && !filteredCenterEntries.length
            ? t("needs.filter.empty")
            : (allCenterEntries.length ? t("mb.empty_kind") : t("mb.global_empty"))));
      panel.appendChild(h("div", { class: "empty sm hc-empty" }, icon("check", "sm"), " ", emptyMsg,
        uFiltered
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => { closeNeedsFilters(); setUnifiedFilter({}); },
          }, t("filters.clear")) : null,
        !noProjectsPicked && onlyUnread && allCenterEntries.length
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => { prefs.onlyUnread = false; savePrefs(prefs); paint(); },
          }, t("mb.show_all")) : null,
        isFiltered
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects")) : null));
      finishUnifiedMount(panel);
      return;
    }

    // Helper: render mixed-project entries preserving full NeedsYou cards + project pill badge
    const renderMixedCenterList = (entries, { linesOf, plus, limit, foldKey }) => {
      const list = h("div", { class: "hc-list mb-unified-list" });
      // Group entries by project while keeping overall sort order for contiguous runs
      const runs = [];
      for (const e of entries) {
        const last = runs[runs.length - 1];
        if (last && last.project === e.project) last.items.push(e);
        else runs.push({ project: e.project, projectName: e.projectName, pCtx: e.pCtx, items: [e] });
      }
      runs.forEach((run, idx) => {
        const sub = renderCenterList(run.pCtx, run.items, {
          linesOf,
          plus,
          limit,
          foldKey: `${foldKey}:${run.project}:${idx}`,
          projectBadge: run.projectName,
          onOpenProject: () => onOpenProject(run.project, "#/home"),
        });
        while (sub.firstChild) list.appendChild(sub.firstChild);
      });
      return list;
    };

    // Helper: render a Home Needs You multi-level recursive research line node with REAL NeedsYou cards
    const renderLineTreeNode = (projectId, pCtx, node, depthOffset, showProj) => {
      const depth = Math.min((node.depth || 0) + depthOffset, 4);
      const isLoose = !node.key;
      const fk = `ug:lt:${projectId || "all"}:${node.key || "_"}`;
      foldMeta.push({ key: fk, depth });
      const isFolded = folded.has(fk);
      const allNodeEntries = treeItems(node).map((w) => w.entry);
      const headEl = h("div", { class: `needs-branch-head${isLoose ? " loose" : ""}`, dataset: { branch: node.key || "", foldKey: fk } },
        h("button", {
          class: "needs-branch-fold", type: "button", "aria-expanded": String(!isFolded),
          "aria-label": isLoose ? t("mb.no_line") : node.label,
          onclick: (ev) => setFolded([fk], !isFolded, ev.currentTarget?.closest?.(".needs-branch-head"), fk),
        }, icon(isFolded ? "chevronRight" : "chevron", "sm")),
        icon("git", "sm"),
        h("span", { class: "needs-branch-name", title: isLoose ? t("mb.no_line") : lineLabel(node.name || node.key) },
          isLoose ? t("mb.no_line") : node.label),
        countBubbleEl(allNodeEntries),
        kindMinisEl(allNodeEntries));
      const sec = h("section", {
        class: `needs-branch depth-${depth}${isFolded ? " folded" : ""}`,
        dataset: { branch: node.key || "", project: projectId || "" },
      }, headEl);
      if (!isFolded) {
        if (node.items.length) {
          const items = node.items.map((w) => w.entry);
          const listEl = showProj
            ? renderMixedCenterList(items, {
              linesOf: (e) => node.extra[e.uKey || e.key] || [],
              plus: true,
              limit: 4,
              foldKey: `u:lt:${projectId || "all"}:${node.key || "_"}`,
            })
            : renderCenterList(pCtx, items, {
              linesOf: (e) => node.extra[e.key] || [],
              plus: true,
              limit: 4,
              foldKey: `u:lt:${projectId}:${node.key || "_"}`,
            });
          sec.appendChild(listEl);
        }
        for (const child of node.children || []) {
          sec.appendChild(renderLineTreeNode(projectId, pCtx, child, depthOffset, showProj));
        }
      }
      return sec;
    };

    if (groupMode === "project-line") {
      // Multi-level Home Needs You tree: Depth 0 = Project, Depth 1..N = Nested Research Lines (with real branch hierarchy)
      const byProj = new Map();
      for (const e of shownEntries) {
        if (!byProj.has(e.project)) byProj.set(e.project, { project: e.project, projectName: e.projectName, pCtx: e.pCtx, items: [] });
        byProj.get(e.project).items.push(e);
      }
      const projGroups = stabilizeProjGroups([...byProj.values()].sort((a, b) => {
        const an = a.items.filter((x) => x.new).length;
        const bn = b.items.filter((x) => x.new).length;
        return (bn - an) || a.projectName.localeCompare(b.projectName);
      }));
      const treeWrap = h("div", { class: "needs-branches hc-lines mb-unified-tree" });
      for (const pg of projGroups) {
        const pfk = `ug:p:${pg.project}`;
        foldMeta.push({ key: pfk, depth: 0 });
        const projFolded = folded.has(pfk);
        const projObj = projectMap.get(pg.project);
        const hm = healthMeta(projObj?.pulse?.health || (pg.items.length ? "attention" : "idle"));
        const wrapped = pg.items.map((e) => ({ uid: e.key, branches: e.branches || [], review_since: e.at, entry: e }));
        const tree = groupNeedsTree(wrapped, branchesData(pg.pCtx)?.items || []);
        const collectMeta = (n) => {
          const d = Math.min((n.depth || 0) + 1, 4);
          foldMeta.push({ key: `ug:lt:${pg.project}:${n.key || "_"}`, depth: d });
          for (const c of n.children || []) collectMeta(c);
        };
        if (projFolded) {
          for (const r of tree.nodes) collectMeta(r);
          if (tree.loose) foldMeta.push({ key: `ug:lt:${pg.project}:_`, depth: 1 });
        }
        const projReviewable = (pg.pCtx.S.needsYou || []).filter((item) => item.status === "review" && item.kind !== "review_group" && item.type !== "decision");
        const projHead = h("div", { class: "needs-branch-head mb-unified-project-head", dataset: { project: pg.project, foldKey: pfk } },
          h("button", {
            class: "needs-branch-fold", type: "button", "aria-expanded": String(!projFolded),
            "aria-label": pg.projectName,
            onclick: (ev) => setFolded([pfk], !projFolded, ev.currentTarget?.closest?.(".needs-branch-head"), pfk),
          }, icon(projFolded ? "chevronRight" : "chevron", "sm")),
          h("span", { class: `hw-dot ${hm.tone}` }),
          h("button", {
            class: "mb-unified-group-name", type: "button",
            onclick: () => onOpenProject(pg.project, "#/home"),
          }, pg.projectName),
          countBubbleEl(pg.items),
          kindMinisEl(pg.items),
          projReviewable.length > 1 && !singleProjObj ? h("button", {
            class: "link mb-unified-bulk", type: "button",
            onclick: () => bulkAcceptDialog(pg.pCtx, projReviewable),
          }, t("needs.bulk_accept")) : null,
          h("button", {
            class: "link mb-unified-open", type: "button",
            onclick: () => onOpenProject(pg.project, "#/home"),
          }, t("mb.enter_project")));
        const projSec = h("section", {
          class: `needs-branch depth-0 mb-unified-project${projFolded ? " folded" : ""}`,
          dataset: { project: pg.project },
        }, projHead);
        if (!projFolded) {
          for (const node of tree.nodes) projSec.appendChild(renderLineTreeNode(pg.project, pg.pCtx, node, 1, false));
          if (tree.loose) projSec.appendChild(renderLineTreeNode(pg.project, pg.pCtx, { ...tree.loose, children: [], depth: 0 }, 1, false));
        }
        treeWrap.appendChild(projSec);
      }
      panel.appendChild(treeWrap);
    } else if (groupMode === "line") {
      // Multi-level research line tree across projects with full NeedsYou cards
      const wrapped = shownEntries.map((e) => ({ uid: e.uKey, branches: e.branches || [], review_since: e.at, entry: e }));
      const tree = groupNeedsTree(wrapped, []);
      const treeWrap = h("div", { class: "needs-branches hc-lines mb-unified-tree" });
      for (const node of tree.nodes) treeWrap.appendChild(renderLineTreeNode("all", null, node, 0, true));
      if (tree.loose) treeWrap.appendChild(renderLineTreeNode("all", null, { ...tree.loose, children: [], depth: 0 }, 0, true));
      panel.appendChild(treeWrap);
    } else {
      const groups = MESSAGE_KINDS
        .map((kind) => ({ kind, items: shownEntries.filter((e) => e.kind === kind) }))
        .filter((g) => g.items.length);
      const kindsWrap = h("div", { class: "hc-kinds mb-unified-kinds" });
      for (const g of groups) {
        const fk = `ug:k:${g.kind}`;
        foldMeta.push({ key: fk, depth: 0 });
        const isFolded = folded.has(fk);
        kindsWrap.appendChild(h("section", {
          class: `hc-kind kind-${g.kind}${isFolded ? " folded" : ""}`,
          dataset: { kind: g.kind },
        },
          h("div", { class: "hc-kind-head mb-unified-kind-head", dataset: { foldKey: fk } },
            h("button", {
              class: "mb-project-fold", type: "button", "aria-expanded": String(!isFolded),
              onclick: (ev) => setFolded([fk], !isFolded, ev.currentTarget?.closest?.(".hc-kind-head"), fk),
            }, icon(isFolded ? "chevronRight" : "chevron", "sm")),
            icon(KIND_ICON[g.kind], "sm"),
            h("span", null, t(`mb.kind.${g.kind}`)),
            countBubbleEl(g.items)),
          !isFolded ? renderMixedCenterList(g.items, {
            linesOf: (e) => e.branches || [],
            plus: false,
            limit: 8,
            foldKey: `u:kind:${g.kind}`,
          }) : null));
      }
      panel.appendChild(kindsWrap);
    }

    if (loadingNeedsCount > 0) {
      panel.appendChild(h("div", { class: "mb-unified-loading muted" }, t("action.loading")));
    }

    if (foldMeta.length > 1) {
      const uniqueMeta = [...new Map(foldMeta.map((x) => [x.key, x])).values()];
      const allKeys = uniqueMeta.map((x) => x.key);
      const maxDepth = Math.min(3, Math.max(0, ...uniqueMeta.map((x) => x.depth)) + 1);
      const applyFoldLevel = (level) => {
        for (const { key, depth } of uniqueMeta) {
          if (depth >= level - 1) folded.add(key);
          else folded.delete(key);
        }
        saveFolds();
        preserveLineFoldScroll({ containerEl: root, rerender: paint });
      };
      right.appendChild(h("div", { class: "needs-fold-bar mb-fold-bar", role: "group", "aria-label": t("needs.fold.label") },
        h("button", { class: "btn sm ghost", type: "button", "data-fold": "unfold", title: t("topic.unfold_all"), onclick: () => setFolded(allKeys, false) },
          icon("arrowDown", "sm"), h("span", { class: "fold-label" }, t("topic.unfold_all"))),
        h("button", { class: "btn sm ghost", type: "button", "data-fold": "fold", title: t("topic.fold_all"), onclick: () => setFolded(allKeys, true) },
          icon("arrowRight", "sm"), h("span", { class: "fold-label" }, t("topic.fold_all"))),
        ...Array.from({ length: maxDepth > 1 ? maxDepth : 0 }, (_, i) => h("button", {
          class: "btn sm ghost", type: "button", dataset: { foldLevel: String(i + 1) }, title: t("topic.fold_level_hint", { n: i + 1 }),
          onclick: () => applyFoldLevel(i + 1),
        }, `L${i + 1}`))));
    }

    finishUnifiedMount(panel);
  };

  const paintLanes = (onlyUnread, selectedProjects, availableIds) => {
    const isFiltered = selectedProjects !== null;
    const allMsgs = allBoardMessages(data || {}, { onlyUnread: false, projects: selectedProjects });
    const scoped = filterUnreadMessages(allMsgs, onlyUnread);
    if (!scoped.length) {
      if (isFiltered && selectedProjects.length === 0) {
        body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.filter_project_empty"),
          h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects"))));
        return;
      }
      if (onlyUnread && allMsgs.length) {
        body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.unread_empty"),
          h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => { prefs.onlyUnread = false; savePrefs(prefs); paint(); },
          }, t("mb.show_all"))));
        return;
      }
      body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.global_empty"),
        isFiltered
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects")) : null));
      return;
    }
    const groups = groupByKind(scoped);
    const cols = h("div", { class: "mb-cols mb-lanes-wrap" }, groups.map((g) => {
      const fk = `lane:${g.kind}`;
      const isFolded = folded.has(fk);
      return h("div", {
        class: `mb-col kind-${g.kind}${isFolded ? " folded" : ""}`,
        role: "group",
        "aria-label": t(`mb.kind.${g.kind}`),
      },
        h("div", { class: "mb-col-head" },
          h("button", {
            class: "mb-project-fold", type: "button", "aria-expanded": String(!isFolded),
            onclick: () => setFolded([fk], !isFolded),
          }, icon(isFolded ? "chevronRight" : "chevron", "sm")),
          icon(KIND_ICON[g.kind], "sm"),
          h("span", null, t(`mb.kind.${g.kind}`)),
          h("span", { class: "mb-count" }, String(g.items.length)),
          g.items.some((m) => m.new) ? h("span", { class: "mb-dot", title: t("mb.new_hint") }) : null),
        !isFolded
          ? (g.items.length
            ? cardList("mb-col-cards", g.items.map((m) => messageCard(ctx, m, { onDone: onCardDone, onOpenProject, showProject: true })), `global|lane|${g.kind}`)
            : h("div", { class: "mb-col-cards" }, h("div", { class: "mb-col-empty muted" }, t("mb.col_empty"))))
          : null);
    }));
    body.replaceChildren(cols);
  };

  const paint = () => {
    const scrollParent = root.isConnected ? findBoardScrollParent(root) : null;
    const savedScrollTop = scrollParent ? scrollParent.scrollTop : null;
    const restoreScroll = () => {
      if (scrollParent && savedScrollTop != null && Math.abs(scrollParent.scrollTop - savedScrollTop) > 1) {
        scrollParent.scrollTop = savedScrollTop;
      }
    };
    const onlyUnread = Boolean(prefs.onlyUnread);
    const viewMode = simpleMode ? "unified" : normalizeGlobalBoardMode(prefs.viewMode);
    root.dataset.viewMode = viewMode;
    onModeChange?.(viewMode);
    const allEntries = boardProjects(data || {});
    const availableIds = allEntries.map((e) => e.project.id);
    const selectedProjects = normalizeSelectedProjects(prefs.selectedProjects, availableIds);
    const isFiltered = selectedProjects !== null;
    const projectScopedEntries = filterEntriesByProjects(allEntries, selectedProjects);
    const totalCounts = messageCounts(projectScopedEntries.flatMap((e) => e.messages));
    const entries = filterUnreadProjects(projectScopedEntries, onlyUnread);
    const ids = entries.map((e) => e.project.id);
    const projFoldKeys = ids.map((id) => `p:${id}`);
    const laneFoldKeys = MESSAGE_KINDS.map((k) => `lane:${k}`);

    // In unified mode, Hero is pinned directly at the top and hosts all header controls.
    head.hidden = viewMode === "unified" && Boolean(data);
    if (!head.hidden) {
      head.replaceChildren(...[
        h("div", { class: "mb-title" },
          h("span", { class: "mb-title-text" }, t("mb.global_summary", { n: entries.length })),
          totalCounts.new ? h("span", { class: "mb-new" }, t("mb.new_n", { n: totalCounts.new })) : null,
          h("button", { class: "icon-btn mb-refresh", type: "button", title: t("action.refresh"), "aria-label": t("action.refresh"),
            onclick: () => reload(true) }, icon("refresh", "sm"))),
        buildViewSwitch(viewMode),
        buildProjectFilterBtn(allEntries, onlyUnread),
        buildUnreadToggle(onlyUnread),
        buildSessionsBtn(allEntries.reduce((sum, e) => sum + (Number(e.project.pulse?.agents?.running) || 0), 0)),
        (viewMode === "projects" && entries.length > 1) || viewMode === "lanes"
          ? h("div", { class: "needs-fold-bar mb-fold-bar", role: "group", "aria-label": t("needs.fold.label") },
            h("button", {
              class: "btn sm ghost", type: "button", "data-fold": "unfold", title: t("topic.unfold_all"),
              onclick: () => setFolded(viewMode === "lanes" ? laneFoldKeys : projFoldKeys, false),
            }, icon("arrowDown", "sm"), h("span", { class: "fold-label" }, t("topic.unfold_all"))),
            h("button", {
              class: "btn sm ghost", type: "button", "data-fold": "fold", title: t("topic.fold_all"),
              onclick: () => setFolded(viewMode === "lanes" ? laneFoldKeys : projFoldKeys, true),
            }, icon("arrowRight", "sm"), h("span", { class: "fold-label" }, t("topic.fold_all"))))
          : null,
      ].filter(Boolean));
    } else {
      clear(head);
    }
    if (!data) { body.replaceChildren(h("div", { class: "mb-empty muted" }, t("action.loading"))); restoreScroll(); return; }
    if (viewMode === "unified") {
      paintUnified(allEntries, onlyUnread);
      if (!(simpleFeedEl?.isConnected && simpleFeedEl.isReadingOrWaterfall?.())) restoreScroll();
      if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
      return;
    }
    if (viewMode === "lanes") {
      paintLanes(onlyUnread, selectedProjects, availableIds);
      restoreScroll();
      if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
      return;
    }
    if (!entries.length) {
      if (isFiltered && selectedProjects.length === 0) {
        body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.filter_project_empty"),
          h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects"))));
        restoreScroll();
        if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
        return;
      }
      if (onlyUnread && projectScopedEntries.length) {
        body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.unread_empty"),
          h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => { prefs.onlyUnread = false; savePrefs(prefs); paint(); },
          }, t("mb.show_all"))));
        restoreScroll();
        if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
        return;
      }
      body.replaceChildren(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.global_empty"),
        isFiltered
          ? h("button", {
            class: "btn sm ghost mb-show-all-btn", type: "button",
            onclick: () => setSelectedProjects(null, availableIds),
          }, t("mb.all_projects")) : null));
      restoreScroll();
      if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
      return;
    }
    const grid = h("div", { class: `mb-project-grid ${entries.length <= 1 ? "is-single" : "is-masonry"}`.trim() });
    const useCols = entries.length >= 2;
    const cols = useCols ? [h("div", { class: "mb-project-col" }), h("div", { class: "mb-project-col" })] : null;
    const colWeight = [0, 0];
    if (cols) grid.append(...cols);
    for (const { project, messages } of entries) {
      const c = messageCounts(messages);
      const isFolded = folded.has(`p:${project.id}`);
      const hm = healthMeta(project.pulse?.health || (c.total ? "attention" : "idle"));
      const section = h("section", {
        class: `mb-project mb-project-card${isFolded ? " folded" : ""}`,
        dataset: { project: project.id, health: hm.id },
        onpointerenter: () => ctx.prefetchProject?.scheduleHover?.(project.id),
        onpointerleave: () => ctx.prefetchProject?.cancelHover?.(project.id),
        onfocusin: () => ctx.prefetchProject?.scheduleHover?.(project.id),
      },
        h("div", { class: "mb-project-head" },
          h("button", { class: "mb-project-fold", type: "button", "aria-expanded": String(!isFolded),
            "aria-label": project.name || project.id, onclick: () => setFolded([`p:${project.id}`], !isFolded) },
          icon(isFolded ? "chevronRight" : "chevron", "sm")),
          h("span", { class: `hw-health-badge tone-${hm.tone} mb-health-pill`, dataset: { health: hm.id } },
            h("span", { class: `hw-dot ${hm.tone}` }),
            t(hm.labelKey)),
          h("button", { class: "mb-project-name", type: "button", onclick: () => openInProject(ctx, project.id, "#/home", project.name) }, project.name || project.id),
          c.new ? h("span", { class: "mb-new" }, t("mb.new_n", { n: c.new })) : null,
          h("span", { class: "mb-project-counts" }, MESSAGE_KINDS.filter((k) => c[k]).map((k) => h("span", { class: `mb-mini kind-${k}`, title: t(`mb.kind.${k}`) },
            icon(KIND_ICON[k], "sm"), String(c[k])))),
          h("button", { class: "btn sm primary mb-project-open", type: "button", onclick: () => openInProject(ctx, project.id, homeIsBoard() ? "#/home" : "#/execute/board", project.name) },
            t("mb.enter_project"), icon("chevronRight", "sm"))));
      if (!isFolded) {
        if (project.pulse) {
          section.appendChild(h("div", { class: "mb-project-pulse" }, runtimeCommandPanel(ctx, {
            pulse: project.pulse,
            projectId: project.id,
            compact: true,
            onOpenSession: (sid) => {
              if (ctx.openSessionInSidebar?.(sid, { projectId: project.id })) return;
              openInProject(ctx, project.id, "#/execute/sessions", project.name, {
                afterOpen: () => { ctx.S.selectedSessionId = sid; ctx.S.sessionThreadMode = "thread"; },
              });
            },
            onOpenSessions: () => {
              if (ctx.canOpenSessionSidebar?.()) { ctx.openSessionSidebar?.(); return; }
              openInProject(ctx, project.id, "#/execute/sessions", project.name);
            },
            onOpenUnit: (uid) => openUnitInSideDrawer(ctx, project.id, project.name, uid),
            onOpenGpu: () => openInProject(ctx, project.id, "#/execute/gpu", project.name),
            onOpenDevices: () => openInProject(ctx, project.id, "#/execute/resources", project.name),
            onOpenReview: (kind) => {
              const target = {
                approval: "review", acceptance: "review", decision: "decision",
                replies: "reply", session: "session", assigned: "assigned",
              }[kind] || kind || "";
              const panel = section.querySelector(".hc-panel");
              if (panel && target) {
                panel.scrollIntoView({ block: "start", behavior: "smooth" });
                const btn = panel.querySelector(`.hc-chip[data-kind="${target}"]`);
                if (btn) {
                  if (btn.getAttribute("aria-pressed") !== "true") btn.click();
                  return;
                }
              }
              openInProject(ctx, project.id, target ? `#/research/review?kind=${enc(target)}` : "#/research/review", project.name);
            },
            onOpenMap: () => openInProject(ctx, project.id, "#/map", project.name),
            onTokenSeriesUpdated: (ts) => { if (project?.pulse && ts) project.pulse = applyTokenSeriesToPulse(project.pulse, ts); },
            onRefreshPulse: async ({ window: win, fresh = false } = {}) => {
              if (win && !fresh) {
                const fast = await fetchTokenSeriesWindow(project.id, win);
                if (fast.supported && fast.tokenSeries) return { tokenSeries: fast.tokenSeries };
              }
              return reload(Boolean(fresh), win);
            },
          })));
        }
        if (messages.length) section.appendChild(projectSlot(ctx, project, { onlyUnread }));
      }
      if (cols) {
        const targetIdx = colWeight[0] <= colWeight[1] ? 0 : 1;
        cols[targetIdx].appendChild(section);
        colWeight[targetIdx] += isFolded ? 1 : (3 + Math.min(8, messages.length));
      } else {
        grid.appendChild(section);
      }
    }
    body.replaceChildren(grid);
    restoreScroll();
    if (filterOpen) requestAnimationFrame(() => renderFilterPopover());
    // Warm the top 3 projects in the background for 0ms seamless entry (T-0242).
    if (ids.length && ctx.prefetchProject?.prefetchTop) {
      const kickPrefetch = () => ctx.prefetchProject.prefetchTop(ids, { exclude: ctx.S?.project?.id || "" });
      if (typeof requestIdleCallback === "function") requestIdleCallback(kickPrefetch, { timeout: 1500 });
      else setTimeout(kickPrefetch, 120);
    }
  };

  root.addEventListener("keydown", (event) => {
    if (event.target.closest("textarea, input, select")) return;
    if (normalizeGlobalBoardMode(prefs.viewMode) === "projects") return;
    const cards = [...root.querySelectorAll(".mb-card")];
    const at = cards.indexOf(document.activeElement?.closest(".mb-card"));
    if (event.key === "j" || event.key === "k") {
      event.preventDefault();
      const next = cards[Math.max(0, Math.min(cards.length - 1, at + (event.key === "j" ? 1 : -1)))] || cards[0];
      next?.focus();
    } else if (event.key === "r" && at >= 0) {
      event.preventDefault();
      cards[at].querySelector("textarea")?.focus();
    }
  });

  const boardSig = (boardData) => boardProjects(boardData || {}).map(({ project, messages }) => {
    const c = messageCounts(messages);
    const tokBuckets = project.pulse?.token_series?.buckets || [];
    const tokSum = simpleMode ? 0 : tokBuckets.reduce((s, b) => s + (Number(b?.total) || 0), 0);
    const tokWin = simpleMode ? "" : (project.pulse?.token_series?.window_label || project.pulse?.agents?.token_curve?.window_label || "");
    const pulseSig = project.pulse
      ? `${project.pulse.health || ""}:${project.pulse.needs_breakdown?.total ?? ""}:${project.pulse.needs_breakdown?.unread ?? ""}:${project.pulse.agents?.running ?? ""}:${project.pulse.agents?.waiting ?? ""}:${tokWin}:${simpleMode ? 0 : tokBuckets.length}:${tokSum}`
      : "";
    return `${project.id}|${c.total}|${c.new}|${MESSAGE_KINDS.map((k) => c[k] || 0).join(",")}|${pulseSig}`;
  }).join(";");
  let lastSig = data ? boardSig(data) : "";
  let reloadSeq = 0;
  let inFlightReload = null;

  // `remote`: a change from elsewhere.  The data is read fresh from the
  // server, but the pinned order, open cards and scroll position stay and the
  // board repaints only when something it shows changed (`boardSig`).  A
  // person's own refresh (`fresh`, Sync now) still resets the order and
  // repaints whole.
  const reload = async (fresh = false, pulseWindow = "", { remote = false } = {}) => {
    const force = fresh && !remote;
    if (force) {
      pinnedEntryOrder = null;
      pinnedProjOrder = null;
      pendingFreshSync = true;
    }
    const targetWin = normalizeCurveWindow(pulseWindow || getCurveWindow());
    if (inFlightReload && inFlightReload.win === targetWin) {
      // Never let a background remote poll supersede an in-flight manual refresh.
      if (remote && !inFlightReload.remote && inFlightReload.fresh) {
        return inFlightReload.promise;
      }
      if (inFlightReload.fresh === Boolean(fresh) && inFlightReload.remote === Boolean(remote)) {
        return inFlightReload.promise;
      }
    }
    const seq = ++reloadSeq;
    const run = (async () => {
      try {
        // Fresh data from the server either way: `force` only says how to paint.
        const next = await loadBoard("", { fresh: Boolean(fresh) || Boolean(remote), pulseWindow: targetWin });
        if (seq !== reloadSeq) return;
        // Background project update while user is browsing reading/waterfall:
        // update channel badges immediately, auto-apply only when resting at top,
        // otherwise keep `data`, feed DOM and scroll untouched behind a refresh pill.
        if (remote && simpleFeedEl?.isConnected && simpleFeedEl.isReadingOrWaterfall?.()) {
          const applied = Boolean(simpleFeedEl.notifyRemoteUpdate?.({ boardData: next }));
          if (applied) {
            data = next;
            lastSig = boardSig(data);
          }
          return applied;
        }
        data = next;
        const entries = boardProjects(data || {});
        const staleCtxs = [];
        for (const { project, messages } of entries) {
          const p = projectCtxs.get(project.id);
          const sig = messages.map((m) => `${m.key}@${m.at || ""}@${m.new ? 1 : 0}`).join("|");
          if (p && (force || p.sig !== sig)) {
            p.stale = true;
            staleCtxs.push(p);
          }
          if (p) p.sig = sig;
        }
        const nextSig = boardSig(data);
        const hasView = Boolean(body.querySelector(".mb-project-grid, .mb-unified-wrap, .mb-lanes-wrap, .mb-simple-wrap"));
        const playingInlineVideo = [...root.querySelectorAll("video")].some((v) => !v.paused && !v.ended && v.dataset.arkAutoPreview !== "1");
        if (!force && hasView && nextSig === lastSig) {
          if (normalizeGlobalBoardMode(prefs.viewMode) === "projects") {
            for (const p of staleCtxs) {
              loadProjectNeeds(p).then(() => redrawCenter(p)).catch(() => {});
            }
          }
          return false;
        } else if (!playingInlineVideo || force) {
          lastSig = nextSig;
          paint();
          return true;
        }
        return false;
      } catch (err) {
        if (seq === reloadSeq && !data) {
          clear(body);
          body.appendChild(h("div", { class: "mb-empty muted" }, err.message));
        }
      } finally {
        if (inFlightReload?.seq === seq) inFlightReload = null;
      }
    })();
    inFlightReload = { seq, fresh: Boolean(fresh), remote: Boolean(remote), win: targetWin, promise: run };
    return run;
  };

  const onPulseWindowChanged = (event) => {
    if (root.isConnected === false) {
      window.removeEventListener?.(PULSE_WINDOW_CHANGED, onPulseWindowChanged);
      return;
    }
    if (event?.detail?.handledInPlace) return;
    reload(false, event?.detail?.window || getCurveWindow());
  };
  window.addEventListener?.(PULSE_WINDOW_CHANGED, onPulseWindowChanged);

  paint();
  const desiredWin = getCurveWindow();
  const cachedMismatch = Boolean(data?.projects?.some((p) => {
    const w = p?.pulse?.token_series?.window_label || p?.pulse?.agents?.token_curve?.window_label;
    return w && normalizeCurveWindow(w) !== desiredWin;
  }));
  reload(cachedMismatch, desiredWin);
  root.reload = reload;
  activeGlobalBoardReload = (fresh = false, opts = {}) => (root.isConnected ? reload(fresh, "", opts) : null);
  activeGlobalBoardRepaint = () => {
    if (root.isConnected && (simpleMode || normalizeGlobalBoardMode(prefs.viewMode) === "unified")) schedulePaint(80);
  };
  if (ctx) ctx.refreshMyBoard = activeGlobalBoardReload;
  return root;
}

// One ctx per project on the board across projects: its own state (Needs
// you list, unseen keys, lines, filters), its requests on the project, and
// "open" leaving for the project.  `base` is the app's ctx.
const projectCtxs = new Map(); // project id -> ctx
let projectCtxUser = "";
let activeGlobalBoardReload = null;
let activeGlobalBoardRepaint = null;
let boardReloadTimer = 0;

function scheduleGlobalBoardReload() {
  clearTimeout(boardReloadTimer);
  boardReloadTimer = setTimeout(() => { activeGlobalBoardReload?.(true); }, 350);
}

function effectiveProjectPermission(ctx, project) {
  let readOnlyMobile = false;
  try {
    if (getMobileToken() && localStorage.getItem(MOBILE_PERMISSION_STORAGE_KEY) === "read_only") {
      readOnlyMobile = true;
    }
  } catch { /* storage unavailable */ }
  if (readOnlyMobile || ctx?.S?.session?.mobile_permission === "read_only" || project?.may_review === false) {
    return "read";
  }
  return "write";
}

export function clearProjectCtxs() {
  projectCtxs.clear();
  projectCtxUser = "";
}

export function projectCtx(ctx, project) {
  const user = ctx?.S?.session?.user || currentUsername() || "";
  if (projectCtxUser !== user) {
    projectCtxs.clear();
    projectCtxUser = user;
  }
  const id = project.id;
  const name = project.name || id;
  let p = projectCtxs.get(id);
  if (!p) {
    const here = () => p.base?.S?.project?.id === id;
    const inProject = async (fn) => {
      if (!here() && p.base?.switchProject) await p.base.switchProject({ id, name: p.S.project.name });
      return fn();
    };
    p = {
      base: ctx,
      S: {
        project: { id, name },
        session: { ...(ctx.S?.session || {}), project_permission: effectiveProjectPermission(ctx, project), project_capabilities: null },
        needsYou: [], needsAssigned: [], needsReplies: [], units: [],
      },
      api: projectApi(id),
      loaded: false,
      stale: false,
      toast: ctx.toast || toast,
      syncNeedsBadge: (...args) => p.base?.syncNeedsBadge?.(...args),
      openUnit: (uid, anchor = null, opts = {}) => openUnitInSideDrawer(p.base, id, p.S.project.name, uid, anchor, opts),
      openInEditor: (source, opts = {}) => (here()
        ? p.base.openInEditor?.(source, opts)
        : (source?.uid
          ? openInProject(p.base, id, `#/editor/${enc(`unit:${source.uid}`)}`, p.S.project.name)
          : inProject(() => p.base.openInEditor?.(source, opts)))),
      openUnitInEditor: (unit, opts = {}) => {
        const uid = String(unit?.uid || unit?.id || "");
        return here()
          ? p.base.openUnitInEditor?.(unit, opts)
          : (uid ? openInProject(p.base, id, `#/editor/${enc(`unit:${uid}`)}`, p.S.project.name) : null);
      },
      locateInMap: (uid) => (here()
        ? p.base.locateInMap?.(uid)
        : openInProject(p.base, id, "#/map", p.S.project.name, { afterOpen: () => p.base.locateInMap?.(uid) })),
      navigateWorkspace: (ws, sub = "") => openInProject(p.base, id, `#/${ws}${sub ? `/${sub}` : ""}`, p.S.project.name),
      navigate: (...args) => inProject(() => p.base.navigate?.(...args)),
      openTopic: (...args) => inProject(() => p.base.openTopic?.(...args)),
      openSettingsAt: (...args) => inProject(() => p.base.openSettingsAt?.(...args)),
      openProject: (pid, hash, opts) => {
        const targetId = pid || id;
        const targetName = targetId === id
          ? p.S.project.name
          : (p.base?.S?.projects || []).find((pr) => pr.id === targetId)?.name || targetId;
        return openInProject(p.base, targetId, hash, targetName, opts);
      },
    };
    projectCtxs.set(id, p);
  }
  p.base = ctx;
  p.toast = ctx.toast || toast;
  p.S.project = { id, name };
  p.S.session = { ...(ctx.S?.session || {}), project_permission: effectiveProjectPermission(ctx, project), project_capabilities: null };
  return p;
}

/** Reads a project's Needs you list, assignments and replies into its ctx. */
async function loadProjectNeeds(p) {
  const [data, assigned, replies] = await Promise.all([
    p.api.project(),
    p.api.needsAssigned().catch(() => null),
    p.api.needsReplies().catch(() => null),
  ]);
  p.S.needsYou = data?.needs_you || [];
  if (assigned) p.S.needsAssigned = assigned.items || [];
  if (replies) p.S.needsReplies = replies.items || [];
  p.loaded = true;
  p.stale = false;
  refreshNeedsNew(p);
  refreshBranches(p);
}

/** Deduped loader for a project's Needs you data (safe to call on repeated paints). */
function ensureProjectNeeds(p) {
  if (p.loadingPromise) return p.loadingPromise;
  p.loadingPromise = loadProjectNeeds(p).finally(() => { p.loadingPromise = null; });
  return p.loadingPromise;
}

/** A project's section body: its Needs you panel (read first when needed). */
function projectSlot(ctx, project, { onlyUnread = false } = {}) {
  const p = projectCtx(ctx, project);
  const slot = h("div", { class: "mb-project-body" });
  const show = () => { clear(slot); slot.appendChild(homeCenterPanel(p, { onlyUnread })); };
  if (p.loaded) show();
  else slot.appendChild(h("div", { class: "mb-empty muted" }, t("action.loading")));
  if (!p.loaded || p.stale) {
    ensureProjectNeeds(p).then(() => { if (slot.isConnected) show(); })
      .catch((err) => { if (slot.isConnected && !p.loaded) { clear(slot); slot.appendChild(h("div", { class: "mb-empty muted" }, err.message)); } });
  }
  return slot;
}

// An action in a section (accept, decide, reply, filters, unseen marks)
// fires Needs you's change event with that section's ctx: redraw its panel.
document.addEventListener(NEEDS_CHANGED, (event) => {
  const p = event.detail?.ctx;
  if (p?.base && projectCtxs.get(p.S?.project?.id) === p) {
    redrawCenter(p);
    activeGlobalBoardRepaint?.();
    scheduleGlobalBoardReload();
  }
});

window.addEventListener("ark:session-prefs-changed", () => {
  boards.clear();
  loadBoard("", { fresh: true }).catch(() => {});
});

// ------------------------------------------------------------- entry points
let badgeLoadAt = 0;
function refreshBadgeData() {
  if (Date.now() - badgeLoadAt < 60000) return;
  badgeLoadAt = Date.now();
  loadBoard("").catch(() => { /* signed out or offline: no badge */ });
}

function newCount() {
  const data = cachedBoard("");
  return data ? boardProjects(data).reduce((n, e) => n + e.messages.filter((m) => m.new).length, 0) : 0;
}

function syncBadge(el) {
  const n = newCount();
  el.textContent = n > 99 ? "99+" : String(n);
  el.hidden = !n;
}

/** The top bar button to the board across projects, with the unseen count. */
export function boardButton() {
  const badge = h("span", { class: "tab-badge board-badge", hidden: true });
  const button = h("button", {
    class: "icon-btn top-ctl board-top-btn", type: "button", title: t("mb.global_title"), "aria-label": t("mb.global_title"),
    onclick: () => { location.hash = "#/myboard"; },
  }, icon("overview"), badge);
  syncBadge(badge);
  const onInbox = () => { if (!button.isConnected) { window.removeEventListener("ark:myboard", onInbox); return; } syncBadge(badge); };
  window.addEventListener("ark:myboard", onInbox);
  refreshBadgeData();
  return button;
}

/** The project picker's first entry: the board across projects. */
export function boardPickerEntry(onOpen = null) {
  const badge = h("span", { class: "project-card-new", hidden: true });
  const el = h("button", {
    class: "project-board-entry", type: "button",
    onclick: () => { onOpen?.(); location.hash = "#/myboard"; },
  },
    icon("overview", "sm"),
    h("span", { class: "project-board-text" },
      h("span", { class: "project-board-name" }, t("mb.global_title")),
      h("span", { class: "project-board-desc" }, t("mb.picker_desc"))),
    badge);
  // The picker is rebuilt on every open: the listener ends with its entry.
  let shown = false;
  const sync = () => {
    if (el.isConnected) shown = true;
    else if (shown) { window.removeEventListener("ark:myboard", sync); return; }
    const n = newCount(); badge.textContent = t("mb.new_n", { n }); badge.hidden = !n;
  };
  sync();
  window.addEventListener("ark:myboard", sync);
  refreshBadgeData();
  return el;
}

registerBoardPickerEntry(boardPickerEntry);
registerBoardSessionAdapter({ cachedBoard, loadBoard, messageCard });
