// The @ member picker: typing "@" in a comment, reply or note box opens a
// small list of the project's members (GET /api/project/assignees, the
// people with access to the project), filtered as you type; ↑ / ↓ move,
// Enter or Tab inserts "@username ", Esc closes.  The server turns the
// name into a mention notice (store/mentions.go).  Attached by delegation
// to every box matching MENTION_BOXES, so new boxes need no wiring.
// Pure parts: mention-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { tabProjectId } from "./api.js";
import { loadAssignees } from "./assignee.js";
import { currentUsername, userAvatar } from "./users.js";
import { filterMembers, insertMention, mentionQuery, moveIndex } from "./mention-model.js";

export const MENTION_BOXES = ".comments-input, .comment-reply-input, .needs-inline-input, .mb-input, textarea[data-mentions]";

let state = null; // { box, start, items, at, el }

function close() {
  state?.el.remove();
  state = null;
}

function place(el, box) {
  const r = box.getBoundingClientRect();
  el.style.left = `${Math.max(8, Math.min(r.left, innerWidth - 268))}px`;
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
  const next = insertMention(box.value, start, box.selectionStart, m.username);
  box.value = next.text;
  box.setSelectionRange(next.caret, next.caret);
  box.dispatchEvent(new Event("input", { bubbles: true }));
  box.focus();
}

function paint() {
  const { el, items, at } = state;
  el.replaceChildren(...(items.length ? items.map((m, i) => h("div", {
    class: `mention-item${i === at ? " on" : ""}`, role: "option", "aria-selected": String(i === at), dataset: { username: m.username },
    onmousedown: (event) => { event.preventDefault(); pick(i); },
  }, userAvatar(m.username, { size: "sm", title: false }), h("span", { class: "mention-name" }, m.display_name || m.username),
  h("span", { class: "mention-user" }, `@${m.username}`))) : [h("div", { class: "mention-empty" }, t("mention.none"))]));
}

async function update(box) {
  const q = mentionQuery(box.value, box.selectionStart);
  if (!q) { if (state?.box === box) close(); return; }
  const host = box.closest?.("[data-project], [data-hc-project]");
  const projectId = host?.dataset?.project || host?.dataset?.hcProject || tabProjectId();
  const data = await loadAssignees(projectId).catch(() => null);
  if (document.activeElement !== box) return;
  const again = mentionQuery(box.value, box.selectionStart);
  if (!again) return;
  const items = filterMembers(data?.users || [], again.query, { exclude: currentUsername() || data?.me || "" });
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
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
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
