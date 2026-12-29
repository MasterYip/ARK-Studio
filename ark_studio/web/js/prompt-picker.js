// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The / prompt candidate picker for session composers (sidebar .ssb-input and
// main Sessions page .sw-composer-input). Mirrors mention-picker.js via
// document event delegation, reusing starter-prompts.js and GET /api/prompts
// (zero backend changes). Pure parts: prompt-picker-model.js.
import { h } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { api, appUrl, projectRequest, tabProjectId } from "./api.js";
import { currentUsername } from "./users.js";
import { isImeComposing, trackImeComposition } from "./ime-guard.js";
import { BUILTIN_PROMPTS, DEFAULT_PINS, promptLang, sessionStartText } from "./starter-prompts.js";
import {
  buildPromptCandidates, filterPromptCandidates, insertPromptText, movePromptIndex, promptSlashQuery,
} from "./prompt-picker-model.js";

export const PROMPT_BOXES = ".sw-composer-input, .ssb-input, [data-prompt-picker]";

const CACHE_TTL_MS = 15_000;
const promptCache = new Map(); // projectKey -> { data, at, promise }
const imeByBox = new WeakMap();

let state = null; // { box, el, listEl, start, query, items, at, reqSeq, projectId, projectName, taskRef }
let dismissed = null; // { box, start }
let reqCounter = 0;

function ensureIme(box) {
  let ime = imeByBox.get(box);
  if (!ime) {
    ime = trackImeComposition(box);
    imeByBox.set(box, ime);
  }
  return ime;
}

function emptyPromptData() {
  return { personal: [], project: [], pins: null };
}

function loadPrompts(projectId = "") {
  const tabPid = String(tabProjectId() || "");
  const key = String(projectId || tabPid || "");
  const cached = promptCache.get(key);
  if (cached?.data && Date.now() - cached.at < CACHE_TTL_MS) return Promise.resolve(cached.data);
  if (cached?.promise) return cached.promise;
  const entry = cached || { data: null, at: 0, promise: null };
  promptCache.set(key, entry);
  const fetcher = key && key !== tabPid
    ? projectRequest(key, "/api/prompts")
    : api.prompts();
  entry.promise = fetcher
    .then((data) => {
      const normalized = {
        personal: Array.isArray(data?.personal) ? data.personal : [],
        project: Array.isArray(data?.project) ? data.project : [],
        pins: Array.isArray(data?.pins) ? data.pins : null,
      };
      entry.data = normalized;
      entry.at = Date.now();
      return normalized;
    })
    .catch(() => {
      const fallback = emptyPromptData();
      entry.data = entry.data || fallback;
      entry.at = Date.now();
      return entry.data;
    })
    .finally(() => { entry.promise = null; });
  return entry.promise;
}

function boxContext(box) {
  const host = box.closest?.("[data-prompt-project], [data-project]");
  const projectId = host?.dataset?.promptProject || host?.dataset?.project || tabProjectId() || "";
  const projectName = host?.dataset?.promptProjectName || "";
  const taskRef = host?.dataset?.promptTaskRef || "";
  return { projectId: String(projectId || ""), projectName: String(projectName || ""), taskRef: String(taskRef || "") };
}

function close() {
  state?.el.remove();
  state = null;
}

function place(el, box) {
  const r = box.getBoundingClientRect();
  const width = Math.min(440, Math.max(260, Math.min(Math.max(r.width, 300), innerWidth - 16)));
  el.style.width = `${width}px`;
  el.style.left = `${Math.max(8, Math.min(r.left, innerWidth - width - 8))}px`;
  const below = innerHeight - r.bottom;
  // Session composers sit near the bottom edge: open upward when room allows.
  if (r.top > 240 || r.top >= below) {
    el.style.bottom = `${Math.max(8, innerHeight - r.top + 6)}px`;
    el.style.top = "";
    el.style.maxHeight = `${Math.max(140, Math.min(340, r.top - 16))}px`;
  } else {
    el.style.top = `${Math.max(8, r.bottom + 6)}px`;
    el.style.bottom = "";
    el.style.maxHeight = `${Math.max(140, Math.min(340, below - 16))}px`;
  }
}

function badgeLabel(item) {
  if (item.pinned) return t("prompt_picker.badge.pinned");
  if (item.scope === "personal") return t("prompt_picker.badge.personal");
  if (item.scope === "project") return t("prompt_picker.badge.project");
  return t("prompt_picker.badge.builtin");
}

function pick(i) {
  if (!state) return;
  const item = state.items[i];
  const { box, start, projectId, projectName, taskRef } = state;
  close();
  dismissed = null;
  if (!item) return;
  const lang = promptLang(getLang());
  const project = projectId ? { id: projectId, name: projectName || projectId } : null;
  const inserted = sessionStartText(item.entry, project, {
    lang,
    unit: taskRef,
    user: currentUsername() || "",
    url: appUrl("").replace(/\/+$/, ""),
  }).trimEnd();
  const next = insertPromptText(box.value, start, box.selectionStart, inserted);
  box.value = next.text;
  box.setSelectionRange(next.caret, next.caret);
  box.dispatchEvent(new Event("input", { bubbles: true }));
  box.focus();
}

function renderItem(item, i, at) {
  const badgeClass = `prompt-badge is-${item.pinned ? "pinned" : item.scope}`;
  return h("div", {
    class: `mention-item prompt-item${i === at ? " on" : ""}`,
    role: "option",
    "aria-selected": String(i === at),
    dataset: { promptId: item.id, promptScope: item.scope },
    title: item.desc ? `${item.title} — ${item.desc}` : item.title,
    onmousedown: (event) => { event.preventDefault(); pick(i); },
  },
  h("div", { class: "prompt-row" },
    h("span", { class: "mention-name prompt-title" }, item.title),
    h("span", { class: badgeClass }, badgeLabel(item))),
  item.desc
    ? h("div", { class: "prompt-desc" }, item.desc)
    : h("div", { class: "prompt-desc is-id" }, item.custom ? item.scope : `/${item.id}`));
}

function paint() {
  if (!state) return;
  const { listEl, items, at } = state;
  if (!items.length) {
    listEl.replaceChildren(h("div", { class: "mention-empty" }, t("prompt_picker.empty")));
    return;
  }
  const nodes = items.map((item, i) => renderItem(item, i, at));
  listEl.replaceChildren(...nodes);
  nodes[at]?.scrollIntoView?.({ block: "nearest" });
}

function showCandidates(box, qInfo, ctxInfo, promptData) {
  const lang = promptLang(getLang());
  const candidates = buildPromptCandidates({
    builtin: BUILTIN_PROMPTS,
    personal: promptData?.personal || [],
    project: promptData?.project || [],
    pins: promptData?.pins ?? null,
    defaultPins: DEFAULT_PINS,
    lang,
  });
  const items = filterPromptCandidates(candidates, qInfo.query, { limit: 12 });
  if (!state || state.box !== box) {
    close();
    const listEl = h("div", { class: "prompt-list" });
    const el = h("div", {
      class: "mention-pop prompt-pop",
      role: "listbox",
      "aria-label": t("prompt_picker.title"),
    },
    h("div", { class: "prompt-head" }, t("prompt_picker.title")),
    listEl,
    h("div", { class: "prompt-foot" }, t("prompt_picker.hint")));
    document.body.appendChild(el);
    state = { box, el, listEl, start: qInfo.start, query: qInfo.query, items, at: 0, ...ctxInfo };
  } else {
    const queryChanged = state.query !== qInfo.query || state.start !== qInfo.start;
    Object.assign(state, {
      start: qInfo.start,
      query: qInfo.query,
      items,
      at: queryChanged ? 0 : Math.min(state.at, Math.max(0, items.length - 1)),
      ...ctxInfo,
    });
  }
  place(state.el, box);
  paint();
}

function update(box) {
  ensureIme(box);
  const q = promptSlashQuery(box.value, box.selectionStart);
  if (!q) {
    if (dismissed?.box === box) dismissed = null;
    if (state?.box === box) close();
    return;
  }
  if (dismissed && dismissed.box === box && dismissed.start === q.start) {
    if (state?.box === box) close();
    return;
  }
  const ctxInfo = boxContext(box);
  const seq = ++reqCounter;
  const cached = promptCache.get(ctxInfo.projectId || String(tabProjectId() || ""));
  // Paint immediately from cache (or built-ins) so typing "/" feels instant.
  showCandidates(box, q, ctxInfo, cached?.data || emptyPromptData());
  if (cached?.data && Date.now() - cached.at < CACHE_TTL_MS) return;
  loadPrompts(ctxInfo.projectId).then((data) => {
    if (seq !== reqCounter) return;
    if (document.activeElement !== box) return;
    const again = promptSlashQuery(box.value, box.selectionStart);
    if (!again) return;
    if (dismissed && dismissed.box === box && dismissed.start === again.start) return;
    showCandidates(box, again, boxContext(box), data);
  });
}

function enable() {
  if (typeof document === "undefined" || document.__arkPromptPicker) return;
  document.__arkPromptPicker = true;
  document.addEventListener("focusin", (event) => {
    const box = event.target;
    if (box?.matches?.(PROMPT_BOXES)) ensureIme(box);
  }, true);
  document.addEventListener("input", (event) => {
    const box = event.target;
    if (box?.matches?.(PROMPT_BOXES)) update(box);
  }, true);
  document.addEventListener("click", (event) => {
    const box = event.target;
    if (box?.matches?.(PROMPT_BOXES) && state?.box === box) update(box);
  }, true);
  // Capture phase so the menu wins over composer Enter-to-send / Esc while open.
  document.addEventListener("keydown", (event) => {
    if (!state || event.target !== state.box) return;
    if (isImeComposing(event, ensureIme(state.box))) return;
    const n = state.items.length;
    if ((event.key === "ArrowDown" || event.key === "ArrowUp") && n > 0) {
      event.preventDefault(); event.stopImmediatePropagation();
      state.at = movePromptIndex(state.at, event.key === "ArrowDown" ? 1 : -1, n);
      paint();
    } else if ((event.key === "Enter" || event.key === "Tab") && !event.ctrlKey && !event.metaKey && !event.shiftKey && n > 0) {
      event.preventDefault(); event.stopImmediatePropagation();
      pick(state.at);
    } else if (event.key === "Escape") {
      event.preventDefault(); event.stopImmediatePropagation();
      dismissed = { box: state.box, start: state.start };
      close();
    }
  }, true);
  document.addEventListener("focusout", (event) => {
    if (state && event.target === state.box) {
      setTimeout(() => { if (state && document.activeElement !== state.box) close(); }, 120);
    }
  }, true);
  addEventListener("resize", close);
  document.addEventListener("scroll", () => { if (state) place(state.el, state.box); }, true);
}

enable();
