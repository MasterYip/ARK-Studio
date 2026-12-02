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
import { h, clear, fmtDateTime, relativeTime, autoGrowTextarea } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api, projectApi, projectRequest } from "./api.js";
import { agentNameEl, toast, tWho } from "./components.js";
import { commentBody } from "./comments.js";
import { revealComment } from "./comment-reveal.js";
import { plainExcerpt } from "./comments-model.js";
import { decisionOptions, lineLabel } from "./needs-model.js";
import {
  reviewAcceptLabelKey, reviewAcceptStatus, reviewAcceptedToastKey, reviewChipKey, reviewKindOf, reviewSendBackStatus,
} from "./review-model.js";
import { currentUsername, displayName } from "./users.js";
import { appendFolded } from "./show-more.js";
import { homeIsBoard } from "./home-flags.js";
import { NEEDS_CHANGED, refreshBranches, refreshNeedsNew } from "./needs-ui.js";
import { homeCenterPanel, redraw as redrawCenter } from "./home-center.js";
import { openConversation } from "./agent-messages.js";
import { runtimeCommandPanel } from "./home-widgets.js";
import { healthMeta } from "./home-widgets-model.js";
import { MESSAGE_KINDS, actorName, dropMessage, filterKind, groupByKind, groupByLine, boardProjects, messageCounts, projectMessages } from "./board-model.js";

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
  };
}

// ------------------------------------------------------------- board state
// Shared by the views: the last inbox per scope ("" = across projects).
const boards = new Map(); // scope -> { data, at, loading }
const BOARD_PREFS = "ark.messageBoard";

function loadPrefs() {
  try { return { kind: "all", group: "kind", ...JSON.parse(localStorage.getItem(BOARD_PREFS) || "{}") }; } catch { return { kind: "all", group: "kind" }; }
}
function savePrefs(prefs) {
  try { localStorage.setItem(BOARD_PREFS, JSON.stringify(prefs)); } catch { /* storage unavailable */ }
}

/** Loads the inbox for `project` ("" = every project), keeps it for the scope. */
export async function loadBoard(project = "", { fresh = false } = {}) {
  const data = await api.meBoard({ project, fresh });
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
    const counts = messageCounts(all);
    const chip = (kind, n) => h("button", {
      class: `mb-chip kind-${kind}${prefs.kind === kind ? " on" : ""}`, type: "button", "aria-pressed": String(prefs.kind === kind),
      dataset: { kind }, onclick: () => { prefs.kind = kind; savePrefs(prefs); paint(); },
    }, kind === "all" ? null : icon(KIND_ICON[kind], "sm"), t(`mb.kind.${kind}`), h("b", null, String(n)));
    head.append(
      h("div", { class: "mb-title" },
        h("span", { class: "mb-title-text" }, title || t("mb.title")),
        counts.new ? h("span", { class: "mb-new", title: t("mb.new_hint") }, t("mb.new_n", { n: counts.new })) : null,
        h("button", { class: "icon-btn mb-refresh", type: "button", title: t("action.refresh"), "aria-label": t("action.refresh"),
          onclick: () => reload(true) }, icon("refresh", "sm"))),
      h("div", { class: "mb-chips", role: "toolbar", "aria-label": t("mb.filter") },
        chip("all", counts.total), ...MESSAGE_KINDS.map((k) => chip(k, counts[k] || 0))),
      h("div", { class: "mb-group segmented", role: "group", "aria-label": t("mb.group_by") },
        ...GROUP_MODES.map((g) => h("button", {
          class: `seg-btn${prefs.group === g ? " on" : ""}`, type: "button", "aria-pressed": String(prefs.group === g),
          onclick: () => { prefs.group = g; savePrefs(prefs); paint(); },
        }, t(`mb.group.${g}`)))));
    if (!data) { body.appendChild(h("div", { class: "mb-empty muted" }, t("action.loading"))); return; }
    const shown = filterKind(all, prefs.kind);
    if (!shown.length) {
      body.appendChild(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", all.length ? t("mb.empty_kind") : t("mb.empty")));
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

// ------------------------------------------------------------- cards
/** One message card with its inline actions. */
export function messageCard(ctx, m, { onDone = () => {}, onOpenProject = null, showProject = false } = {}) {
  const item = m.item;
  const act = actionsFor(m.project);
  const card = h("article", {
    class: `mb-card kind-${m.kind} src-${m.source}${m.kind === "session" ? ` state-${item.state}` : ""}${m.new ? " new" : ""}`, tabindex: "0", role: "listitem",
    dataset: { key: m.key, project: m.project, unitRef: item.uid || "" },
  });
  const openUnit = async () => {
    if (!item.uid) return;
    const here = ctx?.S?.project?.id === m.project;
    if (here) await ctx.openUnit(item.uid);
    else await onOpenProject?.(m.project, `#/editor/${enc(`unit:${item.uid}`)}`);
    // A reply notice: read once opened, and the comments scroll to it.
    if (m.kind === "reply") {
      revealComment(item.id, { waitMs: here ? 6000 : 15000 });
      act.seen({ items: [item.key] }).then(() => onDone(m)).catch(() => {});
    }
  };
  // A project's ctx on the board across projects names the app's as `base`.
  const app = ctx?.base || ctx;
  const openSession = () => {
    if (app?.S && m.kind === "session") { app.S.selectedSessionId = item.id; app.S.sessionThreadMode = "thread"; }
    if (app?.S?.project?.id === m.project) location.hash = "#/execute/sessions";
    else (onOpenProject || ctx?.openProject)?.(m.project, "#/execute/sessions");
  };
  // An agent's reply to the person's message: its conversation in the
  // Sessions sidebar (the card's project first; reading it reads the notice).
  const agentReply = m.kind === "reply" && item.kind === "agent_reply";
  const openConv = async () => {
    if (app?.S?.project?.id !== m.project) {
      await (onOpenProject || ctx?.openProject)?.(m.project, "#/home");
      for (let i = 0; i < 60 && app?.S?.project?.id !== m.project; i += 1) await new Promise((resolve) => setTimeout(resolve, 250));
    }
    openConversation(item.target, { unit: item.uid || "", projectId: m.project, label: item.author_label || item.author_name || "" });
    act.seen({ items: [item.key] }).then(() => onDone(m)).catch(() => {});
  };
  card.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && event.target === card) { event.preventDefault(); (m.kind === "session" ? openSession : agentReply ? openConv : openUnit)(); }
  });
  const busy = (fn) => async (event) => {
    const btn = event?.currentTarget;
    if (btn) btn.disabled = true;
    try { await fn(); } catch (err) { toast(err.message, "err"); if (btn) btn.disabled = false; }
  };
  const seenNow = () => { card.classList.remove("new"); card.querySelector(".mb-dot")?.remove(); card.querySelector('[data-mb-action="read"]')?.remove(); };
  const markRead = async () => {
    if (m.kind === "session") await api.markSessionsSeen([item.id]);
    else if (m.kind === "reply") await act.seen({ items: [item.key] });
    else await act.seen({ items: item.keys || [item.key], opened: item.keys || [item.key] });
  };

  // Head: kind, project, uid + title, who, when, new dot.
  // An agent by its session label, the session id beside (agent_labels.go).
  const whoLabel = m.kind === "reply" ? item.author_label : m.kind === "session" ? "" : item.by_label;
  const who = whoLabel || (m.kind === "reply" ? (item.author_label || item.author_name || item.author)
    : m.kind === "session" ? "" : item.by_name || displayName(actorName(item.by, item.assignee)) || actorName(item.by, item.assignee));
  const whoNode = whoLabel ? agentNameEl(ctx, whoLabel, item) : who;
  const reviewStage = m.kind === "review" && m.source !== "assigned" ? reviewKindOf(item) : "";
  const badgeKey = m.source === "assigned" ? "mb.badge.assigned"
    : m.kind === "session" ? `mb.badge.session_${item.state}`
      : item.kind === "mention" ? "mb.badge.mention"
        : agentReply ? "mb.badge.agent_reply"
          : reviewStage ? reviewChipKey(item) : `mb.badge.${m.kind}`;
  card.appendChild(h("div", { class: "mb-card-head" },
    m.new ? h("span", { class: "mb-dot", title: t("mb.new_hint"), "aria-label": t("mb.new_hint") }) : null,
    h("span", { class: `mb-kind kind-${m.kind}${reviewStage ? ` stage-${reviewStage}` : ""}` }, icon(agentReply ? "cpu" : KIND_ICON[m.kind], "sm"), t(badgeKey)),
    showProject ? h("span", { class: "mb-proj" }, m.projectName) : null,
    m.at ? h("time", { class: "mb-time", title: fmtDateTime(m.at) }, relativeTime(m.at)) : null));
  card.appendChild(h("button", { class: "mb-card-title", type: "button", onclick: m.kind === "session" ? openSession : agentReply && !item.uid ? openConv : openUnit,
    title: item.uid ? `${item.uid} · ${m.title}` : m.title },
  item.uid ? h("span", { class: "mb-uid" }, item.uid) : null, " ", m.title));
  const meta = h("div", { class: "mb-meta" },
    who ? h("span", { class: "mb-who" }, ...tWho(m.kind === "reply" ? (item.kind === "mention" ? "mb.mention_by" : agentReply ? "mb.agent_reply_by" : "mb.reply_by")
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
      }, o))));
    }
    ctrlEnter(answer, () => decide().catch((err) => toast(err.message, "err")));
    card.append(answer, row(btn(t("mb.decide"), decide, { primary: true, iconName: "check", data: "decide" }),
      btn(t("mb.open"), async () => openUnit(), { data: "open" }), m.new ? btn(t("mb.read"), async () => { await markRead(); seenNow(); }, { data: "read" }) : null));
  } else if (m.kind === "review" || m.kind === "assigned") {
    const text = plainExcerpt(item.excerpt || "", 200);
    if (text) card.appendChild(h("p", { class: "mb-excerpt" }, text));
    if (m.source === "assigned" || item.kind === "review_group") {
      card.appendChild(row(btn(t("mb.open"), async () => { openUnit(); await markRead(); seenNow(); }, { primary: true, data: "open" }),
        m.source === "assigned"
          ? btn(t("needs.assigned.clear"), async () => { await act.seen({ clear: [item.key] }); onDone(m); }, { data: "clear" })
          : null));
    } else {
      const note = input(t("mb.review_placeholder"));
      const accept = async () => {
        const value = note.value.trim();
        if (value) await act.comment(item.uid, { body: value, kind: "accepted" });
        await act.status(item.uid, reviewAcceptStatus(item));
        sent();
        toast(t(reviewAcceptedToastKey(item), { uid: item.uid }), "ok");
        onDone(m);
      };
      const sendBack = async () => {
        const value = note.value.trim();
        if (!value) { toast(t("needs.reason_required"), "err"); note.focus(); return; }
        await act.comment(item.uid, { body: value, kind: "sent_back" });
        await act.status(item.uid, reviewSendBackStatus(item));
        sent();
        toast(t("needs.sent_back", { uid: item.uid }), "ok");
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
    card.appendChild(commentBody(item.body || "", { cls: "comment-body mb-rich mb-preview" }));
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
    card.appendChild(h("p", { class: "mb-excerpt" }, plainExcerpt(item.body, 200)));
    const answer = input(t("comments.reply_placeholder", { name: who }));
    const send = async () => {
      const value = answer.value.trim();
      if (!value) { answer.focus(); return; }
      await act.comment(item.uid, { body: value, kind: "comment", reply_to: item.id });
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
          onclick: () => (ctx?.S?.project?.id === m.project ? ctx.openUnit(d.uid) : onOpenProject?.(m.project, `#/editor/${enc(`unit:${d.uid}`)}`)) }, d.uid))));
    } else {
      const questions = (item.questions?.length ? item.questions : [item.reason]).filter(Boolean).slice(0, 5);
      if (questions.length) card.appendChild(h("ul", { class: "mb-questions" }, questions.map((q) => h("li", null, q))));
    }
    const answer = input(t("needs.agent_q.reply_placeholder", { name: m.title }));
    const send = async () => {
      const value = answer.value.trim();
      if (!value) { answer.focus(); return; }
      await act.continueSession(item.id, value, item);
      await api.markSessionsSeen([item.id]).catch(() => {});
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
    if (preview.text) card.appendChild(commentBody(preview.text, { cls: "comment-body mb-rich mb-preview" }));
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
        await api.markSessionsSeen([item.id]).catch(() => {});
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
export function globalBoard(ctx) {
  const root = h("section", { class: "mb mb-global", tabindex: "-1" });
  const head = h("div", { class: "mb-head" });
  const body = h("div", { class: "mb-global-body" });
  root.append(head, body);
  let data = cachedBoard("");
  const foldKey = `ark.globalBoardFold:${currentUsername() || "-"}`;
  let folded;
  try { folded = new Set(JSON.parse(localStorage.getItem(foldKey) || "[]")); } catch { folded = new Set(); }
  const saveFolds = () => { try { localStorage.setItem(foldKey, JSON.stringify([...folded])); } catch { /* storage unavailable */ } };
  const setFolded = (ids, on) => {
    for (const id of ids) if (on) folded.add(`p:${id}`); else folded.delete(`p:${id}`);
    saveFolds();
    paint();
  };

  const paint = () => {
    clear(head);
    clear(body);
    const entries = boardProjects(data || {});
    const counts = messageCounts(entries.flatMap((e) => e.messages));
    const ids = entries.map((e) => e.project.id);
    head.append(
      h("div", { class: "mb-title" },
        h("span", { class: "mb-title-text" }, t("mb.global_summary", { n: entries.length })),
        counts.new ? h("span", { class: "mb-new" }, t("mb.new_n", { n: counts.new })) : null,
        h("button", { class: "icon-btn mb-refresh", type: "button", title: t("action.refresh"), "aria-label": t("action.refresh"),
          onclick: () => reload(true) }, icon("refresh", "sm"))),
      entries.length > 1 ? h("div", { class: "needs-fold-bar mb-fold-bar", role: "group", "aria-label": t("needs.fold.label") },
        h("button", { class: "btn sm ghost", type: "button", "data-fold": "unfold", title: t("topic.unfold_all"), onclick: () => setFolded(ids, false) },
          icon("arrowDown", "sm"), h("span", { class: "fold-label" }, t("topic.unfold_all"))),
        h("button", { class: "btn sm ghost", type: "button", "data-fold": "fold", title: t("topic.fold_all"), onclick: () => setFolded(ids, true) },
          icon("arrowRight", "sm"), h("span", { class: "fold-label" }, t("topic.fold_all")))) : "");
    if (!data) { body.appendChild(h("div", { class: "mb-empty muted" }, t("action.loading"))); return; }
    if (!entries.length) { body.appendChild(h("div", { class: "mb-empty" }, icon("check", "sm"), " ", t("mb.global_empty"))); return; }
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
            "aria-label": project.name || project.id, onclick: () => setFolded([project.id], !isFolded) },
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
            onOpenSession: (sid) => openInProject(ctx, project.id, "#/execute/sessions", project.name, {
              afterOpen: () => { ctx.S.selectedSessionId = sid; ctx.S.sessionThreadMode = "thread"; },
            }),
            onOpenUnit: (uid) => openInProject(ctx, project.id, `#/editor/${enc(`unit:${uid}`)}`, project.name),
            onOpenGpu: () => openInProject(ctx, project.id, "#/execute/gpu", project.name),
            onOpenDevices: () => openInProject(ctx, project.id, "#/execute/resources", project.name),
            onOpenReview: () => openInProject(ctx, project.id, "#/research/review", project.name),
            onOpenMap: () => openInProject(ctx, project.id, "#/map", project.name),
          })));
        }
        if (messages.length) section.appendChild(projectSlot(ctx, project));
      }
      if (cols) {
        const targetIdx = colWeight[0] <= colWeight[1] ? 0 : 1;
        cols[targetIdx].appendChild(section);
        colWeight[targetIdx] += isFolded ? 1 : (3 + Math.min(8, messages.length));
      } else {
        grid.appendChild(section);
      }
    }
    body.appendChild(grid);
    // Warm the top 3 projects in the background for 0ms seamless entry (T-0242).
    if (ids.length && ctx.prefetchProject?.prefetchTop) {
      const kickPrefetch = () => ctx.prefetchProject.prefetchTop(ids, { exclude: ctx.S?.project?.id || "" });
      if (typeof requestIdleCallback === "function") requestIdleCallback(kickPrefetch, { timeout: 1500 });
      else setTimeout(kickPrefetch, 120);
    }
  };

  const reload = async (fresh = false) => {
    try {
      data = await loadBoard("", { fresh });
      // A section reads its project again when what waits there changed
      // (or on Refresh).
      for (const { project, messages } of boardProjects(data || {})) {
        const p = projectCtxs.get(project.id);
        const sig = messages.map((m) => `${m.key}@${m.at || ""}@${m.new ? 1 : 0}`).join("|");
        if (p && (fresh || p.sig !== sig)) p.stale = true;
        if (p) p.sig = sig;
      }
      paint();
    } catch (err) {
      if (!data) { clear(body); body.appendChild(h("div", { class: "mb-empty muted" }, err.message)); }
    }
  };
  paint();
  reload(false);
  root.reload = reload;
  return root;
}

// One ctx per project on the board across projects: its own state (Needs
// you list, unseen keys, lines, filters), its requests on the project, and
// "open" leaving for the project.  `base` is the app's ctx.
const projectCtxs = new Map(); // project id -> ctx

function projectCtx(ctx, project) {
  const id = project.id;
  const name = project.name || id;
  let p = projectCtxs.get(id);
  if (!p) {
    const here = () => ctx.S?.project?.id === id;
    const inProject = async (fn) => {
      if (!here() && ctx.switchProject) await ctx.switchProject({ id, name });
      return fn();
    };
    p = {
      S: { project: { id, name }, needsYou: [], needsAssigned: [], needsReplies: [], units: [] },
      api: projectApi(id),
      loaded: false,
      stale: false,
      openUnit: (uid, ...rest) => (here() ? ctx.openUnit(uid, ...rest) : openInProject(ctx, id, `#/editor/${enc(`unit:${uid}`)}`, name)),
      navigateWorkspace: (ws, sub = "") => openInProject(ctx, id, `#/${ws}${sub ? `/${sub}` : ""}`, name),
      navigate: (...args) => inProject(() => ctx.navigate?.(...args)),
      openTopic: (...args) => inProject(() => ctx.openTopic?.(...args)),
      openSettingsAt: (...args) => inProject(() => ctx.openSettingsAt?.(...args)),
      openProject: (pid, hash) => openInProject(ctx, pid, hash, name),
    };
    projectCtxs.set(id, p);
  }
  p.base = ctx;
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

/** A project's section body: its Needs you panel (read first when needed). */
function projectSlot(ctx, project) {
  const p = projectCtx(ctx, project);
  const slot = h("div", { class: "mb-project-body" });
  const show = () => { clear(slot); slot.appendChild(homeCenterPanel(p, {})); };
  if (p.loaded) show();
  else slot.appendChild(h("div", { class: "mb-empty muted" }, t("action.loading")));
  if (!p.loaded || p.stale) {
    loadProjectNeeds(p).then(() => { if (slot.isConnected) show(); })
      .catch((err) => { if (slot.isConnected && !p.loaded) { clear(slot); slot.appendChild(h("div", { class: "mb-empty muted" }, err.message)); } });
  }
  return slot;
}

// An action in a section (accept, decide, reply, filters, unseen marks)
// fires Needs you's change event with that section's ctx: redraw its panel.
document.addEventListener(NEEDS_CHANGED, (event) => {
  const p = event.detail?.ctx;
  if (p?.base && projectCtxs.get(p.S?.project?.id) === p) redrawCenter(p);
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
