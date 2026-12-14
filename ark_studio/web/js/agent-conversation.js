// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// A conversation with an agent ARK did not start, inside the Sessions
// sidebar (session-sidebar.js): the person's messages to one target ("any
// of my agents", a token, an agent of the Agents card, a host) and what came
// back (replies, the agent's comments on the referenced nodes, its
// questions), drawn like a session thread, and a composer that sends the
// next message.  No process controls: ARK does not run these agents.
//
// The server keeps the conversation (routes_agentconv.go); the view reads
// it again on the session list tick while it shows (THREAD_POLL_MS), with
// the last version, so an unchanged thread costs a tiny reply.

import { h, clear, relativeTime, fmtDateTime, unitReference } from "./dom.js";
import { isImeComposing, trackImeComposition } from "./ime-guard.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { assistantRichText } from "./assistant-response.js";
import { MESSAGE_MAX } from "./agent-messages-model.js";
import { agentNameEl, tWho } from "./components.js";
import { attachImagePaste, textWithImages } from "./image-paste.js";
import { createSessionJumpPill } from "./session-jump-pill.js";
import {
  THREAD_POLL_MS, LIST_POLL_MS, MAX_REFS, CONVERSATION_READ, targetLabel, threadBlocks, blockSignature, prependPage,
  conversationList, sendProblem, sendPayload, agentName, refLabel, hostNames, conversationPresence,
} from "./agent-conversation-model.js";

const UNIT_REF = /\b([A-Z]{1,4}-\d{3,5})\b/g;
const STATE_ICON = { sent: "clock", delivered: "check", seen: "eye", replied: "reply" };

function linkedText(text) {
  const value = String(text || "");
  const out = [];
  let last = 0;
  for (const match of value.matchAll(UNIT_REF)) {
    out.push(value.slice(last, match.index), unitReference(match[1]));
    last = match.index + match[0].length;
  }
  out.push(value.slice(last));
  return out;
}

/**
 * An online / offline dot with "Online" or "Last online …"
 * (conversationPresence), for the Sessions list and the sidebar head.
 */
export function presenceMark(seen) {
  if (!seen) return null;
  const text = seen.online ? t("conv.online") : t("conv.last_seen", { when: relativeTime(seen.lastSeen) });
  return h("span", { class: `ssb-presence ${seen.online ? "online" : "away"}`, title: seen.lastSeen ? fmtDateTime(seen.lastSeen) : undefined,
    dataset: { extPresence: seen.online ? "online" : "away" } },
  h("span", { class: `support-dot ${seen.online ? "online" : "away"}`, "aria-hidden": "true" }), text);
}

/**
 * The conversation part of the Sessions sidebar.  `candidates()` lists the
 * nodes the person looks at (the session composer's suggestions);
 * `visible()` tells whether the view shows; `onList()` runs when the
 * conversation list changed (the switcher repaints).
 */
export function createAgentConversation(ctx, { candidates = () => [], visible = () => true, onList = () => {} } = {}) {
  let target = "";
  let list = [];
  let listAt = 0;
  let listLoading = null;
  const pending = [];
  let tokens = null;
  let latest = [];   // the latest page
  let older = [];    // pages the person loaded with "Earlier messages"
  let version = "";
  let more = false;
  let before = 0;
  let loadedFor = "";
  let error = "";
  let fetching = false;
  let fetchedAt = 0;
  let busy = false;
  let pickerOpen = false;
  const refs = new Map();     // target -> [uid]
  const drafts = new Map();   // target -> text
  const nodes = new Map();    // block key -> { signature, node }

  // ------------------------------------------------------------------ DOM
  const column = h("div", { class: "ssb-column" });
  const earlier = h("button", { class: "ssb-earlier", type: "button", hidden: true, onclick: () => loadOlder() });
  const thread = h("div", { class: "ssb-thread", role: "log", "aria-live": "polite", dataset: { extThread: "" } }, earlier, column);
  const jumpPill = createSessionJumpPill({ thread, className: "ssb-jump" });
  const threadWrap = h("div", { class: "ssb-thread-wrap" }, thread, jumpPill.el);
  const chips = h("div", { class: "ssb-chips" });
  const picker = h("div", { class: "ssb-picker", hidden: true });
  const input = h("textarea", { class: "ssb-input", rows: "2", maxlength: String(MESSAGE_MAX), "aria-label": t("conv.composer_label"),
    dataset: { extInput: "" } });
  attachImagePaste(input); // pasted images: images of the project (D-0062)
  const sendButton = h("button", { class: "sw-send ssb-send", type: "button", dataset: { extSend: "" } });
  const hint = h("span", { class: "ssb-muted ssb-mode" });
  const composer = h("div", { class: "ssb-composer", dataset: { extComposer: "" } }, picker, chips, input,
    h("div", { class: "ssb-foot" }, hint, h("span", { class: "spacer" }), sendButton));
  const el = h("div", { class: "ssb-ext", hidden: true, dataset: { agentConversation: "" } }, threadWrap, composer);

  // ------------------------------------------------------------ the list
  function labelOf(value) {
    const info = targetLabel(value, { tokens: tokens || [], hosts: hostNames(list) });
    return t(info.key, { name: info.label });
  }

  function conversations() {
    return conversationList(list, pending);
  }

  async function refreshList(force = false) {
    if (listLoading) return listLoading;
    if (!force && Date.now() - listAt < LIST_POLL_MS) return null;
    listAt = Date.now();
    listLoading = (async () => {
      try {
        if (!tokens) tokens = await api.agentTokens().then((r) => r.tokens || []).catch(() => []);
        const data = await api.agentConversations();
        const next = data.conversations || [];
        if (JSON.stringify(next) !== JSON.stringify(list)) { list = next; onList(); }
      } catch { /* signed out, offline or an older server: no conversations */ } finally { listLoading = null; }
    })();
    return listLoading;
  }

  // ------------------------------------------------------------ the thread
  async function fetchThread({ seen = false } = {}) {
    if (!target || fetching) return;
    const want = target;
    fetching = true;
    fetchedAt = Date.now();
    try {
      const data = await api.agentConversationThread(want, { known: loadedFor === want ? version : "", seen });
      if (seen) window.dispatchEvent(new CustomEvent(CONVERSATION_READ, { detail: { target: want } }));
      if (want !== target) return;
      error = "";
      if (!data.unchanged) {
        const changed = loadedFor === want && data.version !== version;
        latest = data.items || [];
        // Older pages the person loaded stay; the first read sets the cursor.
        if (loadedFor !== want || !older.length) { more = Boolean(data.more); before = data.before || 0; }
        version = data.version || "";
        loadedFor = want;
        paint();
        // New replies while the person looks: read them (Needs you, the board).
        if (changed && visible() && !seen) { fetching = false; await fetchThread({ seen: true }); }
        refreshList(true);
      }
    } catch (err) {
      if (want === target) { error = err.message; paint(); }
    } finally {
      fetching = false;
    }
  }

  function items() {
    return prependPage(latest, older);
  }

  async function loadOlder() {
    if (!target || !before) return;
    const want = target;
    const height = thread.scrollHeight;
    try {
      const data = await api.agentConversationThread(want, { before });
      if (want !== target) return;
      older = prependPage(older, data.items || []);
      more = Boolean(data.more);
      before = data.before || 0;
      jumpPill.setStickToBottom(false);
      paint();
      thread.scrollTop += thread.scrollHeight - height;
      jumpPill.sync();
    } catch (err) { ctx.toast?.(err.message, "err"); }
  }

  // An agent of this account appeared or went on- or offline (live-sync.js):
  // read the list now.  The listener ends once the view left the page.
  let onPage = false;
  const onAgents = () => {
    if (el.isConnected) onPage = true;
    else if (onPage) { window.removeEventListener("ark:agents-changed", onAgents); return; }
    refreshList(true);
  };
  if (typeof window !== "undefined") window.addEventListener("ark:agents-changed", onAgents);

  /** On the session list tick: read the open conversation again (and the list, now and then). */
  function tick() {
    if (!visible()) return;
    refreshList();
    if (target && !fetching && Date.now() - fetchedAt >= THREAD_POLL_MS) fetchThread().catch(() => {});
  }

  // ------------------------------------------------------------ painting
  function stateLine(block) {
    const key = `conv.state.${block.state}`;
    return h("div", { class: `ssb-ext-state state-${block.state}`, title: block.at ? fmtDateTime(block.at) : "", dataset: { msgState: block.state } },
      icon(STATE_ICON[block.state] || "check", "sm"), t(key), block.at ? h("span", null, " · ", relativeTime(block.at)) : null);
  }

  function refChips(uids) {
    if (!uids.length) return null;
    return h("div", { class: "ssb-ext-refs" }, ...uids.map((uid) => unitReference(uid)));
  }

  // The agent of a block: its session label with the session id beside.
  function whoOf(block) {
    return block.byRow ? agentNameEl(ctx, block.by, block.byRow) : block.by;
  }

  function agentHead(block, verb = "") {
    return h("div", { class: "ssb-ext-who" }, h("span", { class: "ssb-ext-badge", title: t("conv.external_hint") }, icon("cpu", "sm"), whoOf(block) || labelOf(target)),
      verb ? h("span", { class: "ssb-muted" }, verb) : null,
      block.unit?.uid && block.kind !== "ask" ? unitReference(block.unit.uid) : null,
      h("span", { class: "spacer" }),
      block.at ? h("time", { class: "ssb-muted", title: fmtDateTime(block.at) }, relativeTime(block.at)) : null);
  }

  function renderBlock(block) {
    if (block.kind === "user") {
      return h("div", { class: "ssb-msg ssb-user ssb-ext-user", dataset: { key: block.key } },
        h("div", { class: "sw-bubble" }, ...textWithImages(block.text, linkedText)), refChips(block.refs), stateLine(block));
    }
    if (block.kind === "ask") {
      return h("div", { class: "ssb-note warn ssb-ext-ask", dataset: { key: block.key } }, icon("info", "sm"),
        h("span", null, ...tWho("conv.asks", whoOf(block)), " ", block.unit?.uid ? unitReference(block.unit.uid) : null, " ", block.text,
          block.unit?.status && block.unit.status !== "open" ? h("span", { class: "ssb-muted" }, ` · ${block.unit.status}`) : null));
    }
    const verb = block.kind === "comment" ? t("conv.commented") : "";
    return h("div", { class: `ssb-msg ssb-assistant ssb-ext-agent${block.kind === "comment" ? " ssb-ext-comment" : ""}`, dataset: { key: block.key } },
      agentHead(block, verb), h("div", { class: "sw-prose" }, assistantRichText(block.text)));
  }

  function paint() {
    if (el.hidden) return;
    const follow = jumpPill.stickToBottom;
    if (loadedFor !== target) {
      nodes.clear();
      clear(column);
      earlier.hidden = true;
      column.appendChild(error
        ? h("div", { class: "ssb-note err", role: "alert" }, icon("alert", "sm"), h("span", null, error))
        : h("div", { class: "ssb-empty" }, h("span", { class: "spinner" }), t("tasks.thread.loading")));
      jumpPill.setDisabled(true);
      return;
    }
    earlier.hidden = !more;
    earlier.textContent = more ? t("conv.earlier") : "";
    const blocks = threadBlocks(items());
    if (!blocks.length) {
      nodes.clear();
      clear(column);
      column.appendChild(h("div", { class: "ssb-empty" }, icon("message", "lg"), h("b", null, t("conv.empty_title", { name: labelOf(target) })),
        h("div", null, t("conv.empty_hint"))));
      jumpPill.setDisabled(true);
      return;
    }
    if (column.firstChild && !nodes.size) clear(column);
    const desired = [];
    const seen = new Set();
    for (const block of blocks) {
      seen.add(block.key);
      const signature = blockSignature(block);
      let entry = nodes.get(block.key);
      if (!entry || entry.signature !== signature) {
        const node = renderBlock(block);
        if (entry?.node?.parentNode === column) entry.node.replaceWith(node);
        entry = { signature, node };
        nodes.set(block.key, entry);
      }
      desired.push(entry.node);
    }
    for (const key of [...nodes.keys()]) if (!seen.has(key)) nodes.delete(key);
    let ref = column.firstChild;
    for (const node of desired) {
      if (node === ref) ref = ref.nextSibling;
      else column.insertBefore(node, ref);
    }
    while (ref) { const next = ref.nextSibling; column.removeChild(ref); ref = next; }
    const last = blocks[blocks.length - 1];
    jumpPill.observeTail(last ? `${last.key}:${blockSignature(last)}` : "", { follow, disabled: false });
  }

  // ------------------------------------------------------------ composer
  function attached() { return refs.get(target) || []; }
  function setRefs(next) { refs.set(target, next.slice(0, MAX_REFS)); paintComposer(); }
  function attach(uid) { if (uid && !attached().includes(uid)) setRefs([...attached(), uid]); }

  function paintPicker() {
    clear(picker);
    picker.hidden = !pickerOpen;
    if (!pickerOpen) return;
    const taken = new Set(attached());
    const search = h("input", { class: "input ssb-picker-search", type: "search", placeholder: t("session.context.search_units_placeholder"),
      "aria-label": t("session.context.search_units") });
    const rows = h("div", { class: "ssb-picker-list" });
    let asked = 0;
    const fill = async () => {
      const query = search.value.trim().toLowerCase();
      const ask = ++asked;
      let found = query
        ? (ctx.S.units || []).filter((u) => !u.archived && `${u.uid} ${u.title || ""}`.toLowerCase().includes(query)).slice(0, 12)
        : candidates();
      // The views load units on their own (Home has none): ask the server.
      if (query && !found.length) {
        found = await api.units({ q: query, limit: 12 }).then((r) => (r.items || r.units || []).filter((u) => !u.archived)).catch(() => []);
        if (ask !== asked) return;
      }
      clear(rows);
      if (!found.length) rows.appendChild(h("div", { class: "ssb-muted ssb-picker-empty" }, t(query ? "session.context.no_units" : "session.sidebar.no_selection")));
      for (const unit of found) {
        rows.appendChild(h("button", { class: "ssb-picker-row", type: "button", disabled: taken.has(unit.uid),
          onclick: () => { pickerOpen = false; attach(unit.uid); input.focus(); } },
        icon(unit.type === "task" ? "tasks" : "target", "sm"), h("b", null, unit.uid), h("span", { class: "ssb-picker-title" }, unit.title || "")));
      }
    };
    search.addEventListener("input", fill);
    search.addEventListener("keydown", (event) => { if (event.key === "Escape") { pickerOpen = false; paintComposer(); input.focus(); } });
    fill();
    picker.append(h("div", { class: "ssb-picker-head" }, h("b", null, t("session.context.add")), h("span", { class: "spacer" }),
      h("button", { class: "icon-btn", type: "button", title: t("action.close"), onclick: () => { pickerOpen = false; paintComposer(); } }, icon("x", "sm"))),
    search, rows);
    requestAnimationFrame(() => search.focus());
  }

  function paintComposer() {
    clear(chips);
    const list = attached();
    chips.appendChild(h("button", { class: `sw-chip ssb-add ${pickerOpen ? "on" : ""}`.trim(), type: "button", title: t("conv.add_ref"),
      "aria-label": t("conv.add_ref"), onclick: () => { pickerOpen = !pickerOpen; paintComposer(); } }, icon("plus", "sm")));
    for (const uid of list) {
      chips.appendChild(h("span", { class: "sw-chip ssb-ctx", title: uid, dataset: { extRef: uid } }, icon("target", "sm"),
        h("span", { class: "ssb-ctx-label" }, refLabel(uid, ctx.S.units)),
        h("button", { class: "ssb-ctx-x", type: "button", title: t("action.remove"), "aria-label": t("action.remove"),
          onclick: () => setRefs(attached().filter((x) => x !== uid)) }, icon("x", "sm"))));
    }
    const suggestion = candidates().find((c) => !list.includes(c.uid));
    if (suggestion && list.length < MAX_REFS) {
      chips.appendChild(h("button", { class: "sw-chip ssb-suggest", type: "button", title: t("session.sidebar.attach_hint", { uid: suggestion.uid }),
        onclick: () => attach(suggestion.uid) }, icon("plus", "sm"),
      h("span", { class: "ssb-ctx-label" }, suggestion.title ? `${suggestion.uid} · ${suggestion.title}` : suggestion.uid)));
    }
    paintPicker();
    input.placeholder = t("conv.placeholder", { name: labelOf(target) });
    hint.textContent = t("conv.how");
    paintSend();
  }

  function paintSend() {
    const empty = !input.value.trim();
    sendButton.classList.toggle("empty", empty);
    sendButton.disabled = busy;
    sendButton.title = t("conv.send");
    sendButton.setAttribute("aria-label", t("conv.send"));
    clear(sendButton);
    sendButton.appendChild(busy ? h("span", { class: "spinner" }) : icon("arrowUp", "sm"));
  }

  function autoGrow() {
    input.style.height = "auto";
    input.style.height = `${Math.min(input.scrollHeight || 0, 220)}px`;
  }

  const imeState = trackImeComposition(input);
  input.addEventListener("input", () => { autoGrow(); paintSend(); drafts.set(target, input.value); });
  input.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && !event.shiftKey && !isImeComposing(event, imeState)) { event.preventDefault(); send(); }
  });
  sendButton.addEventListener("click", () => send());

  async function send() {
    if (busy || !target) return;
    const problem = sendProblem(input.value, MESSAGE_MAX);
    if (problem) { if (input.value.trim()) ctx.toast?.(t(problem), "err"); input.focus(); return; }
    const want = target;
    busy = true;
    paintSend();
    try {
      const data = await api.sendAgentMessage(sendPayload(want, input.value, attached()));
      if (data.message && want === target) {
        latest = [...latest, { ...data.message, kind: "message", key: `m${data.message.id}`, at: data.message.created_at }];
        jumpPill.setStickToBottom(true);
        paint();
      }
      refs.delete(want);
      drafts.delete(want);
      input.value = "";
      autoGrow();
      const index = pending.indexOf(want);
      if (index >= 0) pending.splice(index, 1);
      refreshList(true);
      fetchThread().catch(() => {});
    } catch (err) {
      ctx.toast?.(err.message, "err");
    } finally {
      busy = false;
      paintComposer();
      input.focus();
    }
  }

  // ------------------------------------------------------------ open/close
  function open(next, { unit = "" } = {}) {
    if (target) drafts.set(target, input.value);
    const switched = next !== target;
    target = next;
    if (!list.some((x) => x.target === next) && !pending.includes(next)) { pending.unshift(next); onList(); }
    if (unit) attach(unit);
    el.hidden = false;
    if (switched) {
      latest = [];
      older = [];
      version = "";
      loadedFor = "";
      more = false;
      before = 0;
      error = "";
      jumpPill.reset();
      nodes.clear();
      clear(column);
      pickerOpen = false;
      input.value = drafts.get(next) || "";
      autoGrow();
    }
    paint();
    paintComposer();
    fetchThread({ seen: visible() }).catch(() => {});
    refreshList();
  }

  function close() {
    if (target) drafts.set(target, input.value);
    target = "";
    el.hidden = true;
  }

  /** The status line of the sidebar head for the open conversation. */
  function status() {
    const entry = list.find((x) => x.target === target);
    const agents = (entry?.agents || []).map(agentName).filter(Boolean);
    const seen = conversationPresence(entry);
    return [
      h("span", { class: "ssb-ext-badge", title: t("conv.external_hint"), dataset: { extBadge: "" } }, icon("cpu", "sm"), t("conv.external")),
      h("span", { class: "ssb-meta", title: agents.join(", ") }, agents.length ? t("conv.agents", { names: agents.join(", ") }) : t("conv.no_agent_yet")),
      h("span", { class: "spacer" }),
      seen ? presenceMark(seen) : null,
      entry?.last_at ? h("span", { class: "ssb-muted" }, relativeTime(entry.last_at)) : null,
    ];
  }

  return {
    el,
    open,
    close,
    /** The owner is gone: drop the window listener that keeps this view in memory. */
    destroy() {
      close();
      jumpPill.destroy();
      if (typeof window !== "undefined") window.removeEventListener("ark:agents-changed", onAgents);
    },
    tick,
    refreshList,
    status,
    labelOf,
    conversations,
    focus: () => requestAnimationFrame(() => input.focus()),
    shown: () => { if (target) { paint(); fetchThread({ seen: true }).catch(() => {}); } refreshList(true); },
    relocalize: () => { nodes.clear(); clear(column); paint(); paintComposer(); },
    get target() { return target; },
  };
}
