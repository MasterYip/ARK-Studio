// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The @ mention picker: typing "@" in a comment, reply or note box opens a
// list of the project's members and mentionable agents (GET /api/project/mentions,
// falling back to /api/project/assignees on older servers), filtered as you type;
// ↑ / ↓ move, Enter or Tab inserts "@handle ", Esc closes.  Attached by
// delegation to every box matching MENTION_BOXES, so new boxes need no wiring.
// Pure parts: mention-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api, tabProjectId } from "./api.js";
import { loadAssignees } from "./assignee.js";
import { currentUsername, userAvatar } from "./users.js";
import { filterMentionCandidates, insertMention, mentionQuery, moveIndex } from "./mention-model.js";

export const MENTION_BOXES = ".comments-input, .comment-reply-input, .needs-inline-input, .mb-input, .sf-quick-comment-input, [data-mentions]";

const CACHE_TTL_MS = 15_000;
const fallbackAgents = () => [{ handle: "agent", label: t("mention.agent"), kind: "generic", online: true }];
const mentionCache = new Map(); // projectKey -> { data, at, promise }

let state = null; // { box, start, items, at, el }

function loadMentions(projectId = "") {
  const key = String(projectId || tabProjectId() || "");
  let entry = mentionCache.get(key);
  if (!entry) { entry = { data: null, at: 0, promise: null }; mentionCache.set(key, entry); }
  if (entry.promise) return entry.promise;
  if (entry.data && Date.now() - entry.at < CACHE_TTL_MS) return Promise.resolve(entry.data);
  entry.promise = api.projectMentions(key)
    .then((data) => {
      const normalized = {
        users: Array.isArray(data?.users) ? data.users : [],
        agents: Array.isArray(data?.agents) ? data.agents : fallbackAgents(),
        me: data?.me || "",
      };
      entry.data = normalized;
      entry.at = Date.now();
      return normalized;
    })
    .catch(async () => {
      const fallback = await loadAssignees(key).catch(() => null);
      const normalized = {
        users: Array.isArray(fallback?.users) ? fallback.users : [],
        agents: fallbackAgents(),
        me: fallback?.me || "",
      };
      entry.data = normalized;
      entry.at = Date.now();
      return normalized;
    })
    .finally(() => { entry.promise = null; });
  return entry.promise;
}

function close() {
  state?.el.remove();
  state = null;
}

function place(el, box) {
  const r = box.getBoundingClientRect();
  el.style.left = `${Math.max(8, Math.min(r.left, innerWidth - 348))}px`;
  const below = innerHeight - r.bottom;
  if (below > 230 || below > r.top) { el.style.top = `${r.bottom + 4}px`; el.style.bottom = ""; }
  else { el.style.bottom = `${innerHeight - r.top + 4}px`; el.style.top = ""; }
}

function pick(i) {
  if (!state) return;
  const m = state.items[i];
  const { box, start } = state;
  close();
  if (!m) return;
  const next = insertMention(box.value, start, box.selectionStart, m.handle);
  box.value = next.text;
  box.setSelectionRange(next.caret, next.caret);
  box.dispatchEvent(new Event("input", { bubbles: true }));
  box.focus();
}

function renderItem(m, i, at) {
  const common = {
    class: `mention-item${m.kind === "agent" ? " is-agent" : ""}${i === at ? " on" : ""}`,
    role: "option",
    "aria-selected": String(i === at),
    dataset: { handle: m.handle, kind: m.kind, ...(m.kind === "user" ? { username: m.handle } : {}) },
    title: `${m.label} (@${m.handle})`,
    onmousedown: (event) => { event.preventDefault(); pick(i); },
  };
  if (m.kind === "agent") {
    return h("div", common,
      h("span", { class: `mention-dot${m.online ? " on" : ""}`, "aria-hidden": "true" }),
      h("span", { class: "mention-agent-badge" }, t("mention.agent")),
      h("span", { class: "mention-name" }, m.label),
      m.platform ? h("span", { class: "mention-meta" }, m.platform) : null,
      h("span", { class: "mention-user" }, m.sublabel));
  }
  return h("div", common,
    userAvatar(m.handle, { size: "sm", title: false }),
    h("span", { class: "mention-name" }, m.label),
    h("span", { class: "mention-user" }, m.sublabel));
}

function paint() {
  const { el, items, at } = state;
  el.replaceChildren(...(items.length
    ? items.map((m, i) => renderItem(m, i, at))
    : [h("div", { class: "mention-empty" }, t("mention.none"))]));
}

async function update(box) {
  const q = mentionQuery(box.value, box.selectionStart);
  if (!q) { if (state?.box === box) close(); return; }
  const host = box.closest?.("[data-project], [data-hc-project]");
  const projectId = host?.dataset?.project || host?.dataset?.hcProject || tabProjectId();
  const data = await loadMentions(projectId).catch(() => null);
  if (document.activeElement !== box) return;
  const again = mentionQuery(box.value, box.selectionStart);
  if (!again) return;
  const items = filterMentionCandidates(
    { users: data?.users || [], agents: data?.agents || [] },
    again.query,
    { exclude: currentUsername() || data?.me || "" },
  );
  if (!state || state.box !== box) {
    close();
    const el = h("div", { class: "mention-pop", role: "listbox", "aria-label": t("mention.title") });
    document.body.appendChild(el);
    state = { box, el, start: again.start, items, at: 0 };
  }
  Object.assign(state, { start: again.start, items, at: Math.min(state.at, Math.max(0, items.length - 1)) });
  place(state.el, box);
  paint();
}

function enable() {
  if (typeof document === "undefined" || document.__arkMentions) return;
  document.__arkMentions = true;
  document.addEventListener("input", (event) => {
    const box = event.target;
    if (box?.matches?.(MENTION_BOXES)) update(box);
  }, true);
  // Before the boxes' own keys (Ctrl+Enter, Esc), so the list wins while open.
  document.addEventListener("keydown", (event) => {
    if (!state || event.target !== state.box) return;
    const n = state.items.length;
    if ((event.key === "ArrowDown" || event.key === "ArrowUp") && n > 0) {
      event.preventDefault(); event.stopImmediatePropagation();
      state.at = moveIndex(state.at, event.key === "ArrowDown" ? 1 : -1, n);
      paint();
    } else if ((event.key === "Enter" || event.key === "Tab") && !event.ctrlKey && !event.metaKey && n) {
      event.preventDefault(); event.stopImmediatePropagation();
      pick(state.at);
    } else if (event.key === "Escape") {
      event.preventDefault(); event.stopImmediatePropagation();
      close();
    }
  }, true);
  document.addEventListener("focusout", (event) => { if (state && event.target === state.box) setTimeout(() => { if (state && document.activeElement !== state.box) close(); }, 120); }, true);
  addEventListener("resize", close);
  document.addEventListener("scroll", () => { if (state) place(state.el, state.box); }, true);
}

enable();
