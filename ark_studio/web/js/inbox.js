// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Inbox: things pushed to ARK from outside (InfoHub, chat, scripts) wait
// here, outside any project, until the person files them.  The Assistant
// proposes a project, parent node, line and agent session for each; the
// person accepts, edits or rejects, and an accepted item is sent into that
// session (server: routes_inbox.go, inbox_triage.go, inbox_deliver.go).
// Opened from the top-bar button, the project menu and ?inbox=<id> links.
import { h, clear, relativeTime, fmtDate } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api, syncState } from "./api.js";
import { openModal, toast } from "./components.js";
import { keepDraft, dropDraft } from "./drafts.js";
import {
  INBOX_GROUPS, FILE_TYPES, sourceName, isOpen, filterItems, acceptable, draftFor, acceptBody,
  confidenceLevel, confidencePercent, thresholdPercent, autoOutcome, sessionsFor, proposedSession, THRESHOLD,
  badgeState, readState, linkedItem, againBody, againDraftKey, recentGuidance, isSubmitKey, AGAIN_NOTE_MAX,
  issueText, reasonKey,
} from "./inbox-model.js";

// ------------------------------------------------------------ top-bar button
// The badge is coloured with the unread count, grey with the open count once
// everything open was read (inbox-model.js badgeState).  The server announces
// Inbox changes on the event stream ("inbox", live-sync.js); the count is
// read again then, debounced, and when the page is shown again.  A slow poll
// is left only for a page whose stream is down.

let unseen = 0;
let openCount = 0;
let polling = null;
let linkChecked = false;
let changeTimer = 0;
let changeHidden = false;
const CHANGE_SETTLE_MS = 600;
// The open Inbox view (one at a time): reloads itself on a change.
let liveView = null;

function badgeTitle(b) {
  if (b.state === "new") return t("inbox.button_unseen", { n: b.n });
  if (b.state === "seen") return t("inbox.button_open", { n: b.n });
  return t("inbox.title");
}

function paintBadges() {
  const b = badgeState(unseen, openCount);
  for (const el of document.querySelectorAll(".inbox-top-btn .inbox-badge")) {
    el.textContent = b.text;
    el.hidden = !b.text;
    el.classList.toggle("seen", b.state === "seen");
  }
  for (const el of document.querySelectorAll(".inbox-top-btn")) el.title = badgeTitle(b);
}

function setCounts(data) {
  if (data?.unseen !== undefined) unseen = Number(data.unseen) || 0;
  if (data?.open !== undefined) openCount = Number(data.open) || 0;
  paintBadges();
}

export async function refreshInboxCount() {
  try {
    setCounts(await api.inboxCount());
  } catch { paintBadges(); /* signed out, phone or offline: keep the last count */ }
}

// The Inbox changed on the server: the count, and an open Inbox view.
function inboxChanged() {
  if (document.hidden) { changeHidden = true; return; }
  clearTimeout(changeTimer);
  changeTimer = setTimeout(() => {
    changeTimer = 0;
    if (liveView) liveView.reload();
    else refreshInboxCount();
  }, CHANGE_SETTLE_MS);
}

function startPolling() {
  if (polling) return;
  // Only while the event stream is down (live-sync.js then polls too).
  polling = setInterval(() => { if (!document.hidden && !syncState.live) refreshInboxCount(); }, 60000);
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    if (changeHidden) { changeHidden = false; inboxChanged(); } else refreshInboxCount();
  });
  window.addEventListener("ark:inbox-changed", inboxChanged);
  refreshInboxCount();
}

/** The top-bar Inbox button (a `top-ctl`), with the unread or open count. */
export function inboxButton(ctx) {
  startPolling();
  if (!linkChecked) {
    linkChecked = true;
    const id = linkedItem(location.search);
    if (id) setTimeout(() => openInbox(ctx, { focus: id }), 0);
  }
  const b = badgeState(unseen, openCount);
  return h("button", {
    class: "icon-btn top-ctl inbox-top-btn", type: "button", "aria-label": t("inbox.title"),
    title: badgeTitle(b),
    onclick: () => openInbox(ctx),
  }, icon("inbox"), h("span", { class: `inbox-badge ${b.state === "seen" ? "seen" : ""}`.trim(), hidden: !b.text }, b.text));
}

// ------------------------------------------------------------ the view

function scrollParent(el) {
  for (let node = el?.parentElement; node; node = node.parentElement) {
    const style = getComputedStyle(node);
    if (/(auto|scroll)/.test(style.overflowY) && node.scrollHeight > node.clientHeight) return node;
  }
  return null;
}

const readLabel = (state) => t(state === "new" ? "inbox.unread" : "inbox.read_open");

function option(value, label, selected) {
  return h("option", { value, selected: selected ? true : undefined }, label);
}

export function openInbox(ctx, { focus = "" } = {}) {
  const state = { group: "open", source: "", project: "", query: "", data: null, editing: "", again: "", busy: false };
  const list = h("div", { class: "inbox-list", "aria-live": "polite" });
  const notice = h("div");
  const toolbar = h("div", { class: "inbox-toolbar" });
  const prefsRow = h("div", { class: "inbox-prefs" });
  const body = h("div", { class: "inbox-view" }, notice, toolbar, list, prefsRow);

  const projectName = (id) => state.data?.projects?.find((p) => p.id === id)?.name || id || "";
  const sessionDetail = (s) => {
    const bits = [s.platform_label || s.platform, s.status ? t(`tasks.status.${s.status}`) : ""].filter(Boolean);
    return bits.join(t("inbox.session.sep"));
  };
  const providerLabel = (id) => (id ? (id === "claude" ? "Claude Code" : id) : ""); // i18n-ignore: product name
  const agentLabel = (value) => {
    if (!value) return t("inbox.agent.none");
    if (value === "mine") return t("inbox.agent.mine");
    return value.replace(/^label:/, "").replace(/^token:/, "");
  };

  async function load() {
    try {
      state.data = await api.inbox({ status: state.group });
    } catch (err) {
      clear(list);
      list.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message)));
      return;
    }
    setCounts(state.data);
    render();
  }

  // A change from elsewhere (an item pushed or filed on another device, a
  // new proposal): read the list again and repaint it in place, keeping the
  // scroll position and the search field.  An open edit or "Propose again"
  // form, a running action or a field being typed in holds the repaint until
  // it is done.
  let reloadTimer = 0;
  async function liveReload() {
    clearTimeout(reloadTimer);
    if (!body.isConnected) return;
    const active = document.activeElement;
    const search = toolbar.querySelector("input[type=search]");
    // Text being typed (not the search field, which the repaint keeps).
    const typing = active && body.contains(active) && active !== search
      && (active.tagName === "TEXTAREA" || (active.tagName === "INPUT" && /^(text|url|number)$/i.test(active.type) && active.value));
    if (state.busy || state.editing || state.again || typing) {
      reloadTimer = setTimeout(liveReload, 1500);
      return;
    }
    let data;
    try { data = await api.inbox({ status: state.group }); } catch { return; }
    if (!body.isConnected || state.editing || state.again) return;
    state.data = data;
    setCounts(data);
    const scroller = scrollParent(list);
    const top = scroller?.scrollTop || 0;
    if (search && document.activeElement === search) {
      // Keep the field (and its caret) the person is typing in.
      renderNotice();
      renderList();
    } else {
      render();
    }
    if (scroller) scroller.scrollTop = top;
  }
  const view = { reload: liveReload };
  liveView = view;

  // Read state: an open item counts as read once its card was on screen for
  // a moment (READ_AFTER_MS); "Mark unread" keeps it unread for this visit.
  const keepUnread = new Set();
  const pendingRead = new Set();
  let readFlush = 0;
  const READ_AFTER_MS = 1000;
  const readTimers = new Map();
  const observer = typeof IntersectionObserver === "function" ? new IntersectionObserver((entries) => {
    for (const entry of entries) {
      const id = entry.target.dataset.inboxId;
      if (entry.isIntersecting && entry.intersectionRatio >= 0.5) {
        if (!readTimers.has(id)) readTimers.set(id, setTimeout(() => { readTimers.delete(id); markRead(id); }, READ_AFTER_MS));
      } else {
        clearTimeout(readTimers.get(id));
        readTimers.delete(id);
      }
    }
  }, { threshold: [0, 0.5] }) : null;

  function watchRead(el, item) {
    if (!observer || readState(item) !== "new" || keepUnread.has(item.id)) return;
    observer.observe(el);
  }

  function markRead(id) {
    if (document.hidden || !body.isConnected) return;
    const item = (state.data?.items || []).find((x) => x.id === id);
    if (!item || item.seen || keepUnread.has(id)) return;
    item.seen = true;
    repaintRead(item);
    pendingRead.add(id);
    clearTimeout(readFlush);
    readFlush = setTimeout(flushRead, 300);
  }

  async function flushRead() {
    clearTimeout(readFlush);
    const ids = [...pendingRead];
    pendingRead.clear();
    if (!ids.length) return;
    try {
      await api.inboxSeen(ids);
    } catch { /* offline: the items stay unread on the server */ }
    refreshInboxCount();
  }

  async function toggleRead(item) {
    const read = !item.seen;
    if (read) keepUnread.delete(item.id); else keepUnread.add(item.id);
    item.seen = read;
    repaintRead(item);
    try {
      if (read) await api.inboxSeen([item.id]);
      else await api.inboxItem(item.id, "unseen", {});
    } catch (err) { toast(err.message, "err"); }
    refreshInboxCount();
  }

  // The card's dot, border and Mark read/unread button follow item.seen in
  // place (no repaint: an open form in the card stays).
  function repaintRead(item) {
    const el = list.querySelector(`[data-inbox-id="${item.id}"]`);
    if (!el) return;
    const st = readState(item);
    el.classList.toggle("unseen", st === "new");
    const dot = el.querySelector(".inbox-read-dot");
    if (dot) {
      dot.className = `inbox-read-dot ${st}`;
      dot.title = readLabel(st);
      dot.setAttribute("aria-label", dot.title);
    }
    el.querySelector("[data-inbox-read]")?.replaceWith(readButton(item));
    if (st === "new") watchRead(el, item);
    else observer?.unobserve(el);
  }

  function readButton(item) {
    return h("button", { class: "btn ghost sm", type: "button", "data-inbox-read": item.id, onclick: () => toggleRead(item) },
      icon(item.seen ? "inbox" : "eye", "sm"), t(item.seen ? "inbox.mark_unread" : "inbox.mark_read"));
  }

  function renderToolbar() {
    clear(toolbar);
    const tabs = h("div", { class: "segmented inbox-tabs", role: "tablist" }, ...INBOX_GROUPS.map((group) => h("button", {
      class: `seg-btn ${state.group === group ? "on" : ""}`.trim(), type: "button", role: "tab",
      "aria-selected": state.group === group ? "true" : "false",
      onclick: () => { state.group = group; state.editing = ""; state.again = ""; load(); },
    }, t(`inbox.group.${group}`), group === "open" && state.data?.open ? h("span", { class: "pill sm" }, String(state.data.open)) : null)));
    const sources = state.data?.sources || [];
    const source = h("select", { class: "select sm", "aria-label": t("inbox.filter.source"),
      onchange: (e) => { state.source = e.target.value; render(); } },
    option("", t("inbox.filter.all_sources"), !state.source),
    ...sources.map((s) => option(s, sourceName(s), state.source === s)));
    const project = h("select", { class: "select sm", "aria-label": t("inbox.filter.project"),
      onchange: (e) => { state.project = e.target.value; render(); } },
    option("", t("inbox.filter.all_projects"), !state.project),
    ...(state.data?.projects || []).map((p) => option(p.id, p.name, state.project === p.id)));
    const search = h("input", { class: "input sm", type: "search", placeholder: t("inbox.filter.search"), value: state.query,
      oninput: (e) => { state.query = e.target.value; renderList(); updateBulkActions(); } });
    const unrelatedItems = () => shown().filter((item) => isOpen(item) && item.proposal?.unrelated);
    const acceptList = h("span");
    const rejectList = h("span");
    const acceptButton = h("button", { class: "btn primary sm", type: "button",
      onclick: () => acceptMany(acceptable(shown())) }, icon("check", "sm"), acceptList);
    const rejectButton = h("button", { class: "btn ghost sm", type: "button",
      onclick: () => rejectUnrelated(unrelatedItems()) }, icon("ban", "sm"), rejectList);
    function updateBulkActions() {
      const ready = acceptable(shown()).length;
      const unrelated = unrelatedItems().length;
      acceptButton.disabled = !ready || state.busy;
      acceptList.textContent = t("inbox.accept_all", { n: ready });
      rejectButton.hidden = !unrelated;
      rejectButton.disabled = state.busy;
      rejectList.textContent = t("inbox.reject_unrelated", { n: unrelated });
    }
    updateBulkActions();
    const actions = h("div", { class: "inbox-actions" });
    if (state.group === "open") {
      actions.append(
        h("button", { class: "btn ghost sm", type: "button", disabled: state.busy, onclick: triage }, icon("sparkles", "sm"), t("inbox.triage")),
        acceptButton, rejectButton);
    }
    actions.append(h("button", { class: "btn ghost sm", type: "button", onclick: addByHand }, icon("plus", "sm"), t("inbox.add")));
    toolbar.append(tabs, h("div", { class: "inbox-filters" }, source, project, search), actions);
  }

  function renderNotice() {
    clear(notice);
    if (state.data && !state.data.model) {
      notice.appendChild(h("div", { class: "settings-note inbox-note" }, icon("info", "sm"), h("div", null, t("inbox.no_model"))));
    }
    if (state.data && !(state.data.projects || []).length) {
      notice.appendChild(h("div", { class: "settings-note inbox-note" }, icon("alert", "sm"), h("div", null, t("inbox.no_projects"))));
    }
  }

  let thresholdTimer = null;
  function renderPrefs() {
    clear(prefsRow);
    const prefs = state.data?.prefs || {};
    const pct = thresholdPercent(prefs.threshold);
    const auto = h("input", { type: "checkbox", checked: prefs.auto_apply ? true : undefined,
      onchange: () => savePrefs({ auto_apply: auto.checked }, true) });
    const value = h("span", { class: "inbox-threshold-value" }, `${pct}%`);
    const hint = h("span", { class: "muted inbox-prefs-hint" }, t(prefs.auto_apply ? "inbox.auto_hint_on" : "inbox.auto_hint_off", { pct }));
    const slider = h("input", {
      type: "range", class: "inbox-threshold-range", min: THRESHOLD.min, max: THRESHOLD.max, step: THRESHOLD.step, value: pct,
      disabled: prefs.auto_apply ? undefined : true, "aria-label": t("inbox.auto_threshold"),
      oninput: () => {
        const next = thresholdPercent(slider.value);
        value.textContent = `${next}%`;
        hint.textContent = t("inbox.auto_hint_on", { pct: next });
        if (state.data?.prefs) state.data.prefs.threshold = next / 100;
        if (!state.editing && !state.again) renderList(); // the cards' markers follow the slider
        clearTimeout(thresholdTimer);
        thresholdTimer = setTimeout(() => savePrefs({ threshold: next / 100 }, false), 500);
      },
    });
    prefsRow.append(
      h("label", { class: "filter-check" }, auto, h("span", null, t("inbox.auto_apply"))),
      h("label", { class: `inbox-threshold ${prefs.auto_apply ? "" : "off"}`.trim() },
        h("span", { class: "muted" }, t("inbox.auto_threshold")), slider, value),
      hint, h("span", { class: "muted inbox-prefs-hint" }, t("inbox.calibration")));
  }

  async function savePrefs(patch, repaint) {
    try {
      const data = await api.inboxPrefs({ ...(state.data?.prefs || {}), ...patch });
      state.data.prefs = data.prefs;
      if (repaint) { renderPrefs(); renderList(); }
      toast(t("inbox.prefs_saved"), "ok");
    } catch (err) { toast(err.message, "err"); }
  }

  const shown = () => filterItems(state.data?.items || [], state);

  function render() {
    renderNotice();
    renderToolbar();
    renderList();
    renderPrefs();
  }

  function renderList() {
    observer?.disconnect();
    for (const timer of readTimers.values()) clearTimeout(timer);
    readTimers.clear();
    clear(list);
    const items = shown();
    if (!items.length) {
      list.appendChild(h("div", { class: "empty sm inbox-empty" }, icon("inbox"),
        h("div", null, t(state.group === "open" ? "inbox.empty_open" : "inbox.empty_other"))));
      return;
    }
    for (const item of items) {
      const el = card(item);
      list.appendChild(el);
      watchRead(el, item);
    }
    if (focus) {
      const el = list.querySelector(`[data-inbox-id="${focus}"]`);
      if (el) { el.classList.add("focus"); el.scrollIntoView({ block: "center" }); }
      focus = "";
    }
  }

  function meta(item) {
    const bits = [h("span", { class: "pill sm inbox-source" }, sourceName(item.source))];
    if (item.via) bits.push(h("span", { class: "muted" }, t("inbox.via", { label: item.via })));
    const who = [item.channel, item.sender].filter(Boolean).join(" · ");
    if (who) bits.push(h("span", { class: "muted" }, who));
    bits.push(h("span", { class: "muted", title: item.received_at }, relativeTime(item.received_at)));
    if (item.due_at) bits.push(h("span", { class: "pill sm" }, icon("calendar", "sm"), fmtDate(item.due_at)));
    if (item.source_url) {
      bits.push(h("a", { href: item.source_url, target: "_blank", rel: "noopener noreferrer", class: "inbox-link" },
        icon("external", "sm"), t("inbox.source_link")));
    }
    return h("div", { class: "inbox-meta" }, ...bits);
  }

  function deliveryText(d) {
    if (!d || !d.mode || d.mode === "none") return d?.message ? t("inbox.delivered.message", { target: agentLabel(d.message) }) : "";
    const title = d.session_title || d.session || "";
    let text = "";
    if (d.status === "sent") text = t(d.how === "start" ? "inbox.delivered.new" : "inbox.delivered.session", { title });
    else if (d.status === "queued") text = t("inbox.delivered.queued", { title });
    else if (d.status === "skipped") text = t("inbox.delivered.skipped");
    else text = t("inbox.delivered.failed", { error: d.error || "" });
    if (d.message) text += ` ${t("inbox.delivered.message", { target: agentLabel(d.message) })}`;
    return text;
  }

  function proposalBox(item) {
    const p = item.proposal;
    if (item.status === "filed") {
      const sent = deliveryText(item.delivery);
      const failed = item.delivery && (item.delivery.status === "failed" || item.delivery.status === "skipped");
      return h("div", { class: "inbox-proposal filed" }, icon("check", "sm"),
        h("span", null, t("inbox.filed_as", { uid: item.filed_uid || "", project: item.filed_project_name || item.filed_project || "" })),
        sent ? h("span", { class: failed ? "inbox-delivery warn" : "inbox-delivery" }, sent) : null);
    }
    if (item.status === "rejected") {
      return h("div", { class: "inbox-proposal rejected" }, icon("ban", "sm"), h("span", null, t("inbox.rejected")));
    }
    if (!p) {
      return h("div", { class: "inbox-proposal empty" }, icon("clock", "sm"),
        h("span", null, item.project ? t("inbox.for_project", { project: projectName(item.project) }) : t("inbox.waiting")));
    }
    const origin = t(p.issue?.kept ? "inbox.by_kept" : p.by === "heuristic" ? "inbox.by_heuristic" : "inbox.by_assistant");
    if (p.unrelated) {
      const issue = issueText(p);
      return h("div", { class: "inbox-proposal" }, h("b", null, t("inbox.unrelated")),
        h("div", { class: "inbox-proposal-why muted" }, origin, p.reason ? " · " + p.reason : ""),
        issue ? h("div", { class: "inbox-proposal-issue" }, t(issue.key, issue.vars)) : null);
    }
    const level = confidenceLevel(p.confidence);
    const parts = [h("b", null, p.project_name || projectName(p.project))];
    if (p.parent) parts.push(h("span", null, " › ", h("code", null, p.parent), p.parent_title ? ` ${p.parent_title}` : ""));
    if (p.line) {
      parts.push(h("span", { class: "pill sm", title: p.line }, p.line_name || p.line,
        p.new_line ? h("span", { class: "muted" }, ` · ${t("inbox.new_line")}`) : null));
    }
    parts.push(h("span", { class: "pill sm" }, t(`type.${p.type}`) || p.type));
    const sess = proposedSession(p, state.data?.sessions);
    if (sess) {
      const detail = sess.gone ? t("inbox.session.gone") : sessionDetail(sess);
      parts.push(h("span", { class: `pill sm inbox-session ${sess.gone ? "gone" : ""}`.trim(), title: sess.id }, icon("terminal", "sm"),
        t("inbox.session.to", { title: sess.title }), detail ? h("span", { class: "muted" }, ` (${detail})`) : null));
    } else if (p.session === "new") {
      parts.push(h("span", { class: "pill sm inbox-session" }, icon("terminal", "sm"),
        t("inbox.session.new_with", { provider: providerLabel(p.provider) || t("inbox.session.default_provider") })));
    } else if (p.agent) {
      parts.push(h("span", { class: "pill sm" }, icon("cpu", "sm"), agentLabel(p.agent)));
    }
    const pct = confidencePercent(p.confidence);
    const outcome = autoOutcome(p, state.data?.prefs);
    const threshold = thresholdPercent(state.data?.prefs?.threshold);
    const marker = {
      auto: () => t(p.session === "new" ? "inbox.marker.auto_new" : (sess || p.agent ? "inbox.marker.auto_send" : "inbox.marker.auto"), { pct: threshold }),
      below: () => t("inbox.marker.below", { pct: threshold }),
      rule: () => t("inbox.marker.rule"),
      manual: () => t("inbox.marker.manual"),
    }[outcome];
    const issue = issueText(p);
    const reason = reasonKey(p) ? t(reasonKey(p)) : p.reason;
    return h("div", { class: "inbox-proposal" },
      h("div", { class: "inbox-proposal-main" }, icon("sparkles", "sm"), ...parts),
      h("div", { class: "inbox-proposal-why muted" },
        h("span", { class: `pill sm conf-${level}`, title: t("inbox.conf.title") },
          pct === null ? t(`inbox.conf.${level}`) : t("inbox.conf.with_pct", { level: t(`inbox.conf.${level}`), pct })),
        marker ? h("span", { class: `inbox-marker ${outcome}` }, marker()) : null,
        h("span", null, origin),
        reason ? h("span", null, reason) : null),
      issue ? h("div", { class: "inbox-proposal-issue" }, icon("alert", "sm"),
        h("span", null, t(issue.key, issue.vars), issue.kept ? ` ${t("inbox.issue.kept")}` : "")) : null);
  }

  function editForm(item) {
    const d = draftFor(item);
    const projects = state.data?.projects || [];
    const project = h("select", { class: "select" }, option("", t("inbox.edit.choose_project"), !d.project),
      ...projects.map((p) => option(p.id, p.name, p.id === d.project)));
    const parent = h("input", { class: "input", value: d.parent, placeholder: t("inbox.edit.parent_placeholder"), maxlength: 40 });
    const line = h("input", { class: "input", value: d.line, placeholder: t("inbox.edit.line_placeholder"), maxlength: 120 });
    const type = h("select", { class: "select" }, ...FILE_TYPES.map((x) => option(x, t(`type.${x}`) || x, x === d.type)));
    const title = h("input", { class: "input", value: d.title, maxlength: 200 });
    const agents = state.data?.agents || [];
    const agent = h("select", { class: "select" }, option("", t("inbox.agent.none"), !d.agent),
      ...agents.map((a) => option(a.value, a.value === "mine" ? t("inbox.agent.mine") : a.label, a.value === d.agent)));
    const session = h("select", { class: "select", "data-field": "session" });
    const providers = state.data?.providers || [];
    const provider = h("select", { class: "select", "data-field": "provider" },
      ...providers.map((id) => option(id, providerLabel(id), id === (d.provider || providers[0]))));
    const providerField = h("div", { class: "field" }, h("label", null, t("inbox.edit.provider")), provider);
    const fillSessions = (keep) => {
      const pid = project.value;
      const list = sessionsFor(state.data?.sessions, pid);
      const canLaunch = !!projects.find((p) => p.id === pid)?.can_launch;
      const want = list.some((s) => s.id === keep) || (keep === "new" && canLaunch) ? keep : "";
      clear(session);
      session.append(option("", t("inbox.session.none"), !want),
        ...list.map((s) => option(s.id, `${s.title || s.id} (${sessionDetail(s)})`, s.id === want)));
      if (canLaunch) session.append(option("new", t("inbox.session.new"), want === "new"));
      session.value = want;
      providerField.hidden = session.value !== "new" || !providers.length;
    };
    fillSessions(d.session);
    project.addEventListener("change", () => fillSessions(session.value));
    session.addEventListener("change", () => { providerField.hidden = session.value !== "new" || !providers.length; });
    const field = (label, el) => h("div", { class: "field" }, h("label", null, label), el);
    return h("div", { class: "inbox-edit" },
      h("div", { class: "inbox-edit-grid" },
        field(t("inbox.edit.project"), project), field(t("inbox.edit.type"), type),
        field(t("inbox.edit.parent"), parent), field(t("inbox.edit.line"), line),
        field(t("inbox.edit.title"), title), field(t("inbox.edit.session"), session), providerField,
        field(t("inbox.edit.agent"), agent)),
      h("div", { class: "inbox-edit-actions" },
        h("button", { class: "btn ghost sm", type: "button", onclick: () => { state.editing = ""; renderList(); } }, t("action.cancel")),
        h("button", { class: "btn primary sm", type: "button", onclick: () => accept(item, acceptBody(item, {
          project: project.value, parent: parent.value, line: line.value, type: type.value, title: title.value, agent: agent.value,
          session: session.value, provider: session.value === "new" ? provider.value : d.provider,
        })) }, icon("check", "sm"), t("inbox.edit.accept"))));
  }

  function card(item) {
    const open = isOpen(item);
    const actions = h("div", { class: "inbox-card-actions" });
    if (open) {
      actions.append(
        h("button", { class: "btn primary sm", type: "button", disabled: item.proposal?.unrelated || !(item.proposal?.project || item.project),
          title: item.proposal?.project || item.project ? "" : t("inbox.edit.choose_project"),
          onclick: () => accept(item, {}) }, icon("check", "sm"), t("inbox.accept")),
        h("button", { class: "btn ghost sm", type: "button", onclick: () => { state.editing = item.id; state.again = ""; renderList(); } },
          icon("edit", "sm"), t("inbox.edit")),
        h("button", { class: "btn ghost sm", type: "button", "data-inbox-again": item.id,
          onclick: () => { state.again = item.id; state.editing = ""; againFocus = true; renderList(); } }, icon("refresh", "sm"), t("inbox.again")),
        readButton(item),
        h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "reject") }, icon("ban", "sm"), t("inbox.reject")));
    } else if (item.status === "rejected") {
      actions.append(
        h("button", { class: "btn ghost sm", type: "button", onclick: () => op(item, "reopen") }, icon("refresh", "sm"), t("inbox.reopen")),
        h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "delete") }, icon("trash", "sm"), t("inbox.delete")));
    } else {
      actions.append(h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "delete") }, icon("trash", "sm"), t("inbox.remove")));
    }
    const excerpt = String(item.body || "").trim();
    const asking = open && state.again === item.id;
    let tail = actions;
    if (open && state.editing === item.id) tail = editForm(item);
    else if (asking) tail = againForm(item);
    const read = readState(item);
    const dot = read ? h("span", { class: `inbox-read-dot ${read}`, title: readLabel(read), "aria-label": readLabel(read), role: "img" }) : null;
    return h("article", { class: `inbox-card ${read === "new" ? "unseen" : ""} status-${item.status}`.trim(), "data-inbox-id": item.id },
      h("div", { class: "inbox-card-head" }, h("h4", null, dot, item.title), meta(item)),
      excerpt ? h("p", { class: "inbox-body" }, excerpt.length > 420 ? `${excerpt.slice(0, 420)}…` : excerpt) : null,
      asking && item.proposal ? h("div", { class: "inbox-again-prev muted" }, t("inbox.again_prev")) : null,
      proposalBox(item),
      guidanceList(item),
      tail);
  }

  // The notes the person added when asking for a new suggestion: the
  // Assistant reads them on every later suggestion, the reviewer sees them here.
  function guidanceList(item) {
    const notes = recentGuidance(item);
    if (!notes.length) return null;
    return h("div", { class: "inbox-guidance" },
      h("div", { class: "inbox-guidance-title muted" }, icon("message", "sm"), t("inbox.guidance.title")),
      ...notes.map((g) => h("div", { class: "inbox-guidance-item" },
        h("span", { class: "inbox-guidance-note" }, g.note),
        h("span", { class: "muted inbox-guidance-by", title: g.at || "" },
          t("inbox.guidance.by", { who: g.by || "", when: relativeTime(g.at) })))));
  }

  // "Propose again" with an optional note that steers the new suggestion.
  let againFocus = false;
  function againForm(item) {
    const area = h("textarea", { class: "textarea inbox-again-note", rows: 3, maxlength: AGAIN_NOTE_MAX,
      placeholder: t("inbox.again_placeholder"), "aria-label": t("inbox.again_label") });
    keepDraft(area, againDraftKey(item), "inbox");
    const cancel = () => { state.again = ""; renderList(); };
    const go = h("button", { class: "btn primary sm", type: "button" }, icon("refresh", "sm"), t("inbox.again"));
    const submit = async () => {
      if (go.disabled) return;
      go.disabled = true;
      go.replaceChildren(h("span", { class: "spinner" }), t("inbox.again"));
      try {
        const res = await api.inboxItem(item.id, "triage", againBody(area.value));
        if (res?.running) toast(t("inbox.again_running"));
        dropDraft(area);
        state.again = "";
        await load();
      } catch (err) {
        toast(err.message, "err");
        go.disabled = false;
        go.replaceChildren(icon("refresh", "sm"), t("inbox.again"));
      }
    };
    go.addEventListener("click", submit);
    area.addEventListener("keydown", (event) => {
      if (isSubmitKey(event)) { event.preventDefault(); event.stopPropagation(); submit(); }
      else if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); cancel(); }
    });
    if (againFocus) { againFocus = false; setTimeout(() => area.focus(), 0); }
    return h("div", { class: "inbox-again" },
      h("label", { class: "inbox-again-label" }, t("inbox.again_label")),
      area,
      h("div", { class: "inbox-again-foot" },
        h("span", { class: "muted inbox-again-hint" }, t("inbox.again_hint")),
        h("div", { class: "inbox-edit-actions" },
          h("button", { class: "btn ghost sm", type: "button", onclick: cancel }, t("action.cancel")),
          go)));
  }

  async function accept(item, body) {
    try {
      const data = await api.inboxItem(item.id, "accept", body);
      const sent = deliveryText(data.unit?.delivery);
      const bad = ["failed", "skipped"].includes(data.unit?.delivery?.status);
      toast(t("inbox.accepted", { uid: data.unit?.uid || "", project: projectName(data.unit?.project) }) + (sent ? ` ${sent}` : ""), bad ? "warn" : "ok");
      state.editing = "";
      await load();
    } catch (err) { toast(err.message, "err"); }
  }

  async function rejectUnrelated(items) {
    state.busy = true;
    renderToolbar();
    try {
      let failed = 0;
      for (const item of items) {
        try { await api.inboxItem(item.id, "reject", { if_unrelated: true }); }
        catch { failed++; }
      }
      if (failed) toast(t("inbox.failed_many", { n: failed }), "err");
    } finally {
      state.busy = false;
      await load();
    }
  }

  async function acceptMany(items) {
    state.busy = true;
    renderToolbar();
    try {
      const data = await api.inboxAcceptMany(items.map((x) => x.id));
      const failed = (data.results || []).filter((r) => !r.ok);
      toast(t("inbox.accepted_many", { n: data.filed || 0 }) + (failed.length ? ` ${t("inbox.failed_many", { n: failed.length })}` : ""),
        failed.length ? "err" : "ok");
    } catch (err) { toast(err.message, "err"); }
    state.busy = false;
    await load();
  }

  async function op(item, name) {
    try {
      await api.inboxItem(item.id, name, {});
      if (name === "reject") toast(t("inbox.rejected_toast"), "ok");
      await load();
    } catch (err) { toast(err.message, "err"); }
  }

  async function triage() {
    state.busy = true;
    renderToolbar();
    try {
      await api.inboxTriage();
      toast(t("inbox.triage_started"), "ok");
      setTimeout(load, 4000);
      setTimeout(load, 15000);
    } catch (err) { toast(err.message, "err"); }
    state.busy = false;
    renderToolbar();
  }

  function addByHand() {
    const title = h("input", { class: "input", maxlength: 200, placeholder: t("inbox.add_title") });
    const text = h("textarea", { class: "input", rows: 4, placeholder: t("inbox.add_body") });
    const link = h("input", { class: "input", type: "url", placeholder: "https://" }); // i18n-ignore: URL scheme
    openModal({
      title: t("inbox.add"),
      body: h("div", { class: "stack" }, title, text, link),
      actions: [
        { label: t("action.cancel"), ghost: true },
        {
          label: t("inbox.add_go"), primary: true,
          onClick: async () => {
            try {
              await api.inboxAdd({ title: title.value, body: text.value, source_url: link.value.trim() || undefined });
            } catch (err) { toast(err.message, "err"); return false; }
            toast(t("inbox.added"), "ok");
            setTimeout(() => openInbox(ctx), 0);
          },
        },
      ],
    });
  }

  openModal({
    title: t("inbox.title"), body, wide: true,
    onClose: () => {
      if (liveView === view) liveView = null;
      clearTimeout(reloadTimer);
      observer?.disconnect();
      flushRead();
      refreshInboxCount();
    },
  });
  list.appendChild(h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
  load();
}
