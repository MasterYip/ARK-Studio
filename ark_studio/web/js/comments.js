// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Comments" section for one unit: the inspector (read and edit views) and
// Editor node tabs.  Comments are their own rows on the unit (server:
// Store.comments), so an agent rewriting the body cannot lose them.  People
// add comments here or from Home "Needs you"; agents answer with
// `agent_reply` comments that show threaded under the comment they answer.
// Anyone may answer any comment ("Reply": reply_to); the server tells the
// comment's author (an agent's session, or the person's Needs you).
// Bodies are Markdown (dom.js richText); long ones start folded.
// Nothing is deleted: a comment is resolved or reopened.

import { h, clear, fmtDateTime, relativeTime, richText, autoGrowTextarea } from "./dom.js";
import { isImeComposing, trackImeComposition } from "./ime-guard.js";
import { t } from "./i18n.js";
import { keepDraft, dropDraft } from "./drafts.js";
import { attachImagePaste } from "./image-paste.js";
import { icon } from "./icons.js";
import { api, apiFor } from "./api.js";
import { agentNameEl, toast } from "./components.js";
import { authorKind, authorName, computeDockedComposerHeight, isLongComment, openUserCount, replyPayload, sortCommentThreads, threadComments } from "./comments-model.js";
import { displayName, userAvatar, userName } from "./users.js";

/**
 * @param {object} unit  unit payload with `comments` (GET /api/units/<id>)
 * @param {object} opts  `heading` "h3" | "h4", `className` for the section
 *   frame, `onChange(comments)` after a write, `ctx` to refresh Home counts.
 */
export function commentsSection(unit, {
  heading = "h4", className = "link-section", onChange = null, ctx = null, review = null, hideHeading = false, foldThreads = true, sort = "default", adapter = null,
} = {}) {
  const client = apiFor(ctx);
  const project = adapter?.project ?? (ctx?.projectId || ctx?.S?.project?.id || unit?.project_id || "");
  const targetId = adapter?.id ?? unit.id;
  const targetRef = adapter?.ref ?? unit.uid ?? targetId;
  const draftKey = adapter?.draftKey ?? `comment:${targetId}`;
  const pasteOpts = adapter?.pasteOpts ?? (project ? { unit: unit.id, project } : { unit: unit.id });
  const canReply = adapter?.canReply ?? true;
  const canResolve = adapter?.canResolve ?? true;
  const addComment = adapter?.addComment ?? (async (payload) => (await client.addComment(unit.id, payload))?.comments || []);
  const resolveComment = adapter?.resolveComment ?? (async (commentId, resolved) => (await client.resolveComment(unit.id, commentId, resolved))?.comments || []);
  const syncNeeds = adapter?.syncNeeds ?? (() => {
    // Home "Needs you" shows unresolved counts; keep them in step without
    // redrawing the page under the open panel.
    if (ctx?.applyProject && (ctx.S?.needsYou || []).some((item) => item.id === unit.id)) {
      client.project().then((data) => ctx.applyProject(data, { render: false })).catch(() => {});
    }
  });
  let comments = Array.isArray(unit.comments) ? unit.comments : [];
  const count = h("span", { class: "count comments-count" });
  const openBadge = h("span", { class: "comments-open-badge" });
  const list = h("div", { class: "comments-list" });
  const input = h("textarea", {
    class: "textarea comments-input", rows: "2", "data-mentions": "", "data-project": project,
    placeholder: t("comments.placeholder"), "aria-label": t("comments.add"),
  });
  keepDraft(input, draftKey);
  attachImagePaste(input, pasteOpts);
  const addBtn = h("button", { class: "btn sm primary", type: "button", dataset: { commentAction: "add" } }, icon("message", "sm"), t("comments.add"));

  const changed = (fresh, { notifyEvent = true } = {}) => {
    comments = fresh;
    unit.comments = fresh;
    paint();
    onChange?.(fresh, { notifyEvent });
    if (notifyEvent && typeof window !== "undefined") {
      try {
        window.dispatchEvent(new CustomEvent("ark:comments-changed", {
          detail: { uid: targetRef, id: targetId, comments: fresh, origin: "ui" },
        }));
      } catch { /* non-browser */ }
    }
    if (notifyEvent) syncNeeds(fresh);
  };

  const submit = async () => {
    const text = input.value.trim();
    if (!text) { input.focus(); return; }
    addBtn.disabled = true;
    try {
      const fresh = await addComment({ body: text, kind: "comment" });
      dropDraft(input);
      input.value = "";
      changed(Array.isArray(fresh) ? fresh : []);
      toast(t("comments.added"), "ok");
    } catch (err) {
      toast(err.message, "err");
    } finally {
      addBtn.disabled = false;
    }
  };
  const inputIme = trackImeComposition(input);
  addBtn.addEventListener("click", submit);
  input.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !isImeComposing(event, inputIme)) { event.preventDefault(); submit(); }
  });

  // One reply box at a time, under the thread it answers.
  let replying = null; // { id, box }
  const closeReply = () => { replying?.box.remove(); replying = null; };
  const openReply = (comment, threadEl) => {
    if (replying?.id === comment.id) { replying.box.querySelector("textarea")?.focus(); return; }
    closeReply();
    const who = commentAuthorLabel(comment);
    const area = h("textarea", {
      class: "textarea comments-input comment-reply-input", rows: "2", "data-mentions": "", "data-project": project,
      placeholder: t("comments.reply_placeholder", { name: who }), "aria-label": t("comments.reply_to", { name: who }),
    });
    keepDraft(area, `reply:${targetId}:${comment.id}`);
    attachImagePaste(area, pasteOpts);
    const send = h("button", { class: "btn sm primary", type: "button", dataset: { commentAction: "send-reply" } },
      icon("send", "sm"), t("comments.reply_send"));
    const cancel = h("button", { class: "btn sm ghost", type: "button", onclick: closeReply }, t("action.cancel"));
    const submitReply = async () => {
      const payload = replyPayload(comment, area.value);
      if (!payload) { area.focus(); return; }
      send.disabled = true;
      try {
        const fresh = await addComment(payload);
        dropDraft(area);
        replying = null;
        changed(Array.isArray(fresh) ? fresh : []);
        toast(t("comments.replied"), "ok");
      } catch (err) {
        toast(err.message, "err");
        send.disabled = false;
      }
    };
    const areaIme = trackImeComposition(area);
    send.addEventListener("click", submitReply);
    area.addEventListener("keydown", (event) => {
      if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !isImeComposing(event, areaIme)) { event.preventDefault(); submitReply(); }
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeReply(); }
    });
    const box = h("div", { class: "comment-reply-box", dataset: { replyTo: String(comment.id) } },
      h("div", { class: "comment-reply-to muted" }, icon("reply", "sm"), t("comments.reply_to", { name: who })),
      area,
      h("div", { class: "comment-reply-actions" },
        h("span", { class: "muted comments-hint" }, t("comments.reply_hint")), cancel, send));
    threadEl.appendChild(box);
    replying = { id: comment.id, box };
    autoGrowTextarea(area, { max: 320 });
    area.focus();
  };

  const toggle = async (comment, button) => {
    button.disabled = true;
    try {
      const fresh = await resolveComment(comment.id, !comment.resolved);
      changed(Array.isArray(fresh) ? fresh : []);
    } catch (err) {
      toast(err.message, "err");
      button.disabled = false;
    }
  };

  const item = (comment, reply = false, threadEl = null) => {
    const who = authorKind(comment);
    const open = who === "user" && !comment.resolved;
    const name = authorName(comment);
    const resolveBtn = (canResolve && who === "user") ? h("button", {
      class: "btn sm ghost comment-resolve", type: "button",
      dataset: { commentAction: comment.resolved ? "reopen" : "resolve" },
      title: comment.resolved ? t("comments.reopen_hint") : t("comments.resolve_hint"),
      onclick: (event) => toggle(comment, event.currentTarget),
    }, icon(comment.resolved ? "refresh" : "check", "sm"), comment.resolved ? t("comments.reopen") : t("comments.resolve")) : null;
    // A reply to the person's comment they already read: Mark unread brings
    // its notice back to Needs you.
    const notice = (ctx?.S?.needsReplies || []).find((r) => r.id === comment.id);
    const unreadBtn = notice && !notice.new ? h("button", {
      class: "btn sm ghost comment-unread", type: "button", title: t("needs.replies.unread_title"), dataset: { commentAction: "unread" },
      onclick: async (event) => {
        const button = event.currentTarget;
        button.disabled = true;
        try {
          await client.markNeedsSeen({ unopened: [notice.key] });
          ctx.S.needsReplies = (ctx.S.needsReplies || []).map((r) => (r.key === notice.key ? { ...r, new: true } : r));
          document.dispatchEvent(new CustomEvent("ark:needs-changed", { detail: { ctx } }));
          ctx.syncNeedsBadge?.();
          button.remove();
        } catch (err) { toast(err.message, "err"); button.disabled = false; }
      },
    }, icon("eye", "sm"), t("needs.replies.mark_unread")) : null;
    const replyBtn = (canReply && threadEl) ? h("button", {
      class: "btn sm ghost comment-reply", type: "button", title: t("comments.reply_hint_title"),
      dataset: { commentAction: "reply" },
      onclick: () => openReply(comment, threadEl),
    }, icon("reply", "sm"), t("comments.reply")) : null;
    const rgBadge = (comment.review_group_id && adapter?.id !== comment.review_group_id)
      ? h("span", {
        class: "comment-rg-tag",
        title: t("comments.from_review_group", { id: comment.review_group_id }),
      }, t("comments.review_group_badge", { id: comment.review_group_id }))
      : null;
    return h("article", {
      class: `comment author-${who} kind-${comment.kind}${open ? " open" : ""}${comment.resolved ? " resolved" : ""}${reply ? " reply" : ""}`,
      dataset: { commentId: comment.id, kind: comment.kind },
    },
      h("div", { class: "comment-head" },
        h("span", { class: `comment-chip author-${who}`, title: name || undefined },
          who === "agent" ? icon("cpu", "sm")
            : (name && name !== "user" ? userAvatar(name, { size: "xs", title: false }) : icon("user", "sm")),
          name && name !== "user" && name !== "agent"
            ? (who === "user" ? userName(name) : comment.author_label ? agentNameEl(ctx, name, comment) : name)
            : t(`comments.author.${who}`)),
        h("span", { class: `comment-kind kind-${comment.kind}` }, t(`comments.kind.${comment.kind}`)),
        rgBadge,
        comment.resolved ? h("span", { class: "comment-state", title: fmtDateTime(comment.resolved_at) }, t("comments.resolved")) : null,
        h("time", { class: "comment-time", title: fmtDateTime(comment.created_at) }, relativeTime(comment.created_at)),
        unreadBtn, replyBtn, resolveBtn),
      commentBody(comment.body, project ? { project } : {}));
  };

  let sectionCollapsed = false;
  const collapseBtn = h("button", {
    class: "link comments-section-toggle",
    type: "button",
    hidden: true,
    "aria-expanded": "true",
    onclick: () => setSectionCollapsed(!sectionCollapsed),
  });
  const setSectionCollapsed = (collapsed) => {
    sectionCollapsed = Boolean(collapsed);
    section.classList.toggle("is-collapsed", sectionCollapsed);
    list.hidden = sectionCollapsed;
    collapseBtn.setAttribute("aria-expanded", sectionCollapsed ? "false" : "true");
    collapseBtn.textContent = t(sectionCollapsed ? "comments.expand_section" : "comments.collapse_section");
  };

  const renderThreadEl = (thread) => {
    const threadEl = h("div", { class: "comment-thread", dataset: { threadId: String(thread.comment.id) } });
    threadEl.append(item(thread.comment, false, threadEl));
    const replies = thread.replies || [];
    if (replies.length) {
      const REPLY_KEEP_TAIL = 2;
      const repliesBox = h("div", { class: "comment-replies" });
      if (replies.length > REPLY_KEEP_TAIL) {
        const hiddenReplies = replies.slice(0, replies.length - REPLY_KEEP_TAIL);
        const shownReplies = replies.slice(replies.length - REPLY_KEEP_TAIL);
        const foldedWrap = h("div", {
          class: "comment-replies-folded",
          hidden: true,
          "data-folded-group": "replies",
        }, ...hiddenReplies.map((r) => item(r, true, threadEl)));
        const foldBtn = h("button", {
          class: "link comment-fold-btn",
          type: "button",
          "aria-expanded": "false",
          "data-fold-toggle": "replies",
          onclick: () => {
            const opening = foldedWrap.hidden;
            foldedWrap.hidden = !opening;
            foldBtn.setAttribute("aria-expanded", opening ? "true" : "false");
            foldBtn.textContent = opening
              ? t("comments.hide_replies")
              : t("comments.show_more_replies", { n: hiddenReplies.length });
          },
        }, t("comments.show_more_replies", { n: hiddenReplies.length }));
        repliesBox.append(foldBtn, foldedWrap, ...shownReplies.map((r) => item(r, true, threadEl)));
      } else {
        repliesBox.append(...replies.map((r) => item(r, true, threadEl)));
      }
      threadEl.append(repliesBox);
    }
    return threadEl;
  };

  const paint = () => {
    clear(list);
    const threads = sortCommentThreads(threadComments(comments), sort);
    count.textContent = String(comments.length);
    const n = openUserCount(comments);
    openBadge.textContent = n ? t("comments.open_count", { n }) : "";
    openBadge.hidden = !n;
    collapseBtn.hidden = !threads.length;
    collapseBtn.textContent = t(sectionCollapsed ? "comments.expand_section" : "comments.collapse_section");
    if (!threads.length) {
      list.appendChild(h("p", { class: "muted comments-empty" }, t("comments.empty")));
      return;
    }
    replying = null; // a redraw (a write) closes the reply box
    const THREAD_KEEP = 4;
    if (foldThreads && threads.length > THREAD_KEEP) {
      const keepIdx = new Set();
      // Keep the newest 3 threads plus any unresolved user threads visible by default.
      for (let i = Math.max(0, threads.length - 3); i < threads.length; i += 1) keepIdx.add(i);
      threads.forEach((th, idx) => {
        if (authorKind(th.comment) === "user" && !th.comment.resolved) keepIdx.add(idx);
      });
      const foldedThreads = [];
      const visibleThreads = [];
      threads.forEach((th, idx) => {
        if (keepIdx.has(idx)) visibleThreads.push(th);
        else foldedThreads.push(th);
      });
      if (foldedThreads.length) {
        const foldedWrap = h("div", {
          class: "comment-threads-folded",
          hidden: true,
          "data-folded-group": "threads",
        }, ...foldedThreads.map(renderThreadEl));
        const foldBtn = h("button", {
          class: "link comment-fold-btn comment-threads-fold-btn",
          type: "button",
          "aria-expanded": "false",
          "data-fold-toggle": "threads",
          onclick: () => {
            const opening = foldedWrap.hidden;
            foldedWrap.hidden = !opening;
            foldBtn.setAttribute("aria-expanded", opening ? "true" : "false");
            foldBtn.textContent = opening
              ? t("comments.hide_threads")
              : t("comments.show_more_threads", { n: foldedThreads.length });
          },
        }, t("comments.show_more_threads", { n: foldedThreads.length }));
        list.append(foldBtn, foldedWrap, ...visibleThreads.map(renderThreadEl));
        return;
      }
    }
    for (const thread of threads) {
      list.appendChild(renderThreadEl(thread));
    }
  };

  // Top-edge resize handle shown when `.comments-add` is bottom-docked inside
  // a split comments pane (T-0408): dragging UP expands the textarea upward and
  // dragging DOWN shrinks it downward, avoiding the inverted browser bottom-right
  // resize grip when anchored to the bottom of a flex column.
  const resizeHandle = h("div", {
    class: "comments-add-resizer",
    role: "separator",
    tabIndex: 0,
    "aria-orientation": "horizontal",
    "aria-label": t("comments.resize_input"),
    title: t("comments.resize_input"),
  }, h("span", { class: "comments-add-resizer-bar", "aria-hidden": "true" }));

  const composerBounds = () => {
    const cs = typeof window !== "undefined" && window.getComputedStyle ? window.getComputedStyle(input) : null;
    const minH = Math.max(44, parseFloat(cs?.minHeight) || 44);
    const secH = section?.getBoundingClientRect?.().height || 0;
    const maxH = secH > 0 ? Math.max(minH + 80, Math.min(480, Math.floor(secH * 0.65))) : 420;
    return { minHeight: minH, maxHeight: maxH };
  };
  const applyComposerHeight = (px) => {
    input.style.height = `${px}px`;
    resizeHandle.setAttribute("aria-valuenow", String(px));
  };
  resizeHandle.addEventListener("pointerdown", (event) => {
    if (event.button !== 0 && event.pointerType !== "touch") return;
    event.preventDefault();
    const startY = event.clientY;
    const startHeight = input.getBoundingClientRect().height || 64;
    const { minHeight, maxHeight } = composerBounds();
    resizeHandle.classList.add("is-dragging");
    resizeHandle.setPointerCapture?.(event.pointerId);
    const onMove = (ev) => {
      const next = computeDockedComposerHeight({
        startHeight,
        deltaY: ev.clientY - startY,
        minHeight,
        maxHeight,
      });
      applyComposerHeight(next);
    };
    const stop = () => {
      resizeHandle.classList.remove("is-dragging");
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
  });
  resizeHandle.addEventListener("dblclick", () => {
    input.style.height = "";
    resizeHandle.removeAttribute("aria-valuenow");
  });
  resizeHandle.addEventListener("keydown", (event) => {
    if (event.key !== "ArrowUp" && event.key !== "ArrowDown" && event.key !== "Home") return;
    event.preventDefault();
    if (event.key === "Home") {
      input.style.height = "";
      resizeHandle.removeAttribute("aria-valuenow");
      return;
    }
    const { minHeight, maxHeight } = composerBounds();
    const cur = input.getBoundingClientRect().height || minHeight;
    const deltaY = event.key === "ArrowUp" ? -24 : 24;
    applyComposerHeight(computeDockedComposerHeight({ startHeight: cur, deltaY, minHeight, maxHeight }));
  });

  const section = h("section", { class: `${className} comments-section`.trim(), dataset: { unitRef: targetRef } },
    hideHeading ? null : h("div", { class: "comments-head-row" },
      h(heading, null, t("comments.title"), count, openBadge),
      collapseBtn),
    list,
    h("div", { class: "comments-add" },
      resizeHandle,
      input,
      h("span", { class: "muted comments-hint" }, t("comments.hint")),
      // One row: Accept / Send back (a unit in review) and Add comment.  The
      // text typed above is the accept note, the send-back reason or the
      // comment (`review`: { accept(text, clear), sendBack(text, clear) }).
      h("div", { class: "comments-actions", dataset: review ? { reviewActions: unit.uid } : {} },
        ...decideButtons(unit, review, input, addBtn, changed, client),
        // Accept / Send back reopen the panel: the draft goes too, or the new
        // box would bring the text back.
        ...commentActionButtons(review, addBtn, () => input.value.trim(), () => dropDraft(input)))));
  section.expandSection = () => { if (sectionCollapsed) setSectionCollapsed(false); };
  section.setComments = (fresh) => changed(Array.isArray(fresh) ? fresh : [], { notifyEvent: false });
  paint();
  return section;
}

/** Who wrote the comment, as the reply box names them. */
function commentAuthorLabel(comment) {
  const who = authorKind(comment);
  const name = authorName(comment);
  if (!name || name === "user" || name === "agent") return t(`comments.author.${who}`);
  return who === "user" ? displayName(name) || name : name;
}

/**
 * A comment body as Markdown ([[UID]] refs, links, code, math, diagrams;
 * sanitised like every rich text).  A long one starts folded with
 * "Show more" under it.
 */
export function commentBody(body = "", { cls = "comment-body", project = "" } = {}) {
  const content = richText(body || "", project ? { project } : {});
  const wrap = h("div", { class: `${cls} rich-wrap`, dataset: project ? { project } : undefined }, content);
  if (!isLongComment(body)) return wrap;
  wrap.classList.add("folded");
  const more = h("button", { class: "link comment-more", type: "button", "aria-expanded": "false" }, t("comments.show_more"));
  more.addEventListener("click", () => {
    const folded = wrap.classList.toggle("folded");
    more.textContent = folded ? t("comments.show_more") : t("comments.show_less");
    more.setAttribute("aria-expanded", folded ? "false" : "true");
  });
  return h("div", { class: "comment-body-frame" }, wrap, more);
}

/**
 * An open decision gets "Mark decided" and "Dismiss" before Add comment:
 * typed text (optional) is recorded as decided/sent_back and the node closes.
 */
function decideButtons(unit, review, input, addBtn, changed, client = api) {
  if (review || unit.type !== "decision" || unit.status === "done" || unit.status === "abandoned") return [];
  const runDecision = async (btn, otherBtn, kind, status, toastKey) => {
    btn.disabled = true;
    otherBtn.disabled = true;
    try {
      const text = input.value.trim();
      let comments = unit.comments || [];
      if (text) comments = (await client.addComment(unit.id, { body: text, kind })).comments || comments;
      await client.updateUnit(unit.id, { status });
      unit.status = status;
      dropDraft(input);
      btn.remove();
      otherBtn.remove();
      addBtn.classList.add("primary");
      changed(comments);
      toast(t(toastKey, { uid: unit.uid }), "ok");
    } catch (err) {
      toast(err.message, "err");
      btn.disabled = false;
      otherBtn.disabled = false;
    }
  };
  const decideBtn = h("button", { class: "btn sm primary", type: "button", dataset: { commentAction: "decide" } },
    icon("check", "sm"), t("needs.decide"));
  const abandonBtn = h("button", { class: "btn sm", type: "button", dataset: { commentAction: "abandon" } },
    icon("x", "sm"), t("needs.abandon"));
  addBtn.classList.remove("primary");
  decideBtn.addEventListener("click", () => runDecision(decideBtn, abandonBtn, "decided", "done", "needs.decided"));
  abandonBtn.addEventListener("click", () => runDecision(abandonBtn, decideBtn, "sent_back", "abandoned", "needs.abandoned"));
  return [decideBtn, abandonBtn];
}

/** The buttons of the comment row, in order (Accept, Send back, Add comment). */
export function commentActionButtons(review, addBtn, text = () => "", clearInput = () => {}) {
  addBtn.className = review ? "btn sm" : "btn sm primary";
  if (!review) return [addBtn];
  return [
    h("button", { class: "btn sm primary", type: "button", dataset: { reviewAction: "accept" },
      onclick: () => review.accept(text(), clearInput) }, icon("check", "sm"), review.acceptLabel || t("needs.accept")),
    h("button", { class: "btn sm", type: "button", dataset: { reviewAction: "send-back" },
      onclick: () => review.sendBack(text(), clearInput) }, icon("arrowLeft", "sm"), t("needs.send_back")),
    addBtn,
  ];
}
