// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Anchored floating popover for adding tags in the Inspector (T-1021).
// Replaces the permanent inline <input class="tag-input"> so the tags section
// matches the "+ Bookmarks & Markers" button aesthetic directly above it.
import { h, clear } from "./dom-core.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { isMarkerTag } from "./markers.js";

const RESERVED_RE = /^(?:type|status|importance):/i;
let activeCleanup = null;
let activeAnchor = null;

/** Returns true when a tag uses a reserved system namespace or marker prefix. */
export function isReservedTag(raw) {
  const s = String(raw || "").trim();
  if (!s) return true;
  return RESERVED_RE.test(s) || isMarkerTag(s);
}

/** Normalizes user tag input (strips trailing commas/whitespace). */
export function normalizeTagInput(raw) {
  return String(raw || "").trim().replace(/,+$/, "").trim();
}

/**
 * Collects unique non-reserved plain tags used across project units, sorted by
 * frequency descending then lexicographically, excluding already-present tags.
 */
export function collectProjectTags(units = [], excludeTags = []) {
  const excluded = new Set((excludeTags || []).map((x) => String(x || "").trim()));
  const counts = new Map();
  for (const u of units || []) {
    for (const raw of u?.tags || []) {
      const tag = String(raw || "").trim();
      if (!tag || excluded.has(tag) || isReservedTag(tag)) continue;
      counts.set(tag, (counts.get(tag) || 0) + 1);
    }
  }
  return [...counts.entries()]
    .sort((a, b) => (b[1] - a[1]) || a[0].localeCompare(b[0]))
    .map(([tag]) => tag);
}

/** Filters candidate tags by case-insensitive substring match up to `limit`. */
export function filterTagSuggestions(candidates = [], query = "", limit = 18) {
  const q = normalizeTagInput(query).toLowerCase();
  const out = [];
  for (const tag of candidates || []) {
    if (!q || tag.toLowerCase().includes(q)) {
      out.push(tag);
      if (out.length >= limit) break;
    }
  }
  return out;
}

export function closeTagPicker() {
  const fn = activeCleanup;
  activeCleanup = null;
  activeAnchor = null;
  fn?.();
}

function positionPopover(pop, anchor) {
  if (!pop || !anchor || typeof window === "undefined") return;
  const r = anchor.getBoundingClientRect?.();
  if (!r) return;
  const vw = window.innerWidth || 1280;
  const vh = window.innerHeight || 720;
  const margin = 8;
  const pw = pop.offsetWidth || 276;
  const ph = pop.offsetHeight || 180;
  let left = r.left;
  if (left + pw > vw - margin) left = Math.max(margin, vw - margin - pw);
  if (left < margin) left = margin;
  const spaceBelow = vh - r.bottom - margin;
  const spaceAbove = r.top - margin;
  let top = r.bottom + 6;
  if (spaceBelow < Math.min(ph, 160) && spaceAbove > spaceBelow) {
    top = Math.max(margin, r.top - ph - 6);
  }
  pop.style.left = `${Math.round(left)}px`;
  pop.style.top = `${Math.round(top)}px`;
}

/**
 * Opens an anchored floating tag editor popover next to `anchor`.
 * Clicking the same anchor toggles it closed. Pressing Enter or clicking a
 * suggested tag invokes `onAdd(tag)` and refreshes suggestions in place.
 */
export function openTagPicker({
  anchor = null,
  ctx = null,
  getTags = () => [],
  onAdd = null,
  onClose = null,
} = {}) {
  if (!anchor || typeof document === "undefined") return null;
  if (activeAnchor === anchor && activeCleanup) {
    closeTagPicker();
    return null;
  }
  closeTagPicker();

  const pop = h("div", {
    class: "tag-picker-pop",
    role: "dialog",
    "aria-label": t("inspector.add_tag"),
    onclick: (e) => e.stopPropagation(),
    onmousedown: (e) => e.stopPropagation(),
  });

  const input = h("input", {
    class: "tag-picker-input",
    type: "text",
    placeholder: t("inspector.add_tag"),
    "aria-label": t("inspector.add_tag"),
    autocomplete: "off",
    spellcheck: "false",
  });
  const addBtn = h("button", { class: "btn sm primary tag-picker-submit", type: "button" }, t("action.add"));
  const formRow = h("div", { class: "tag-picker-row" }, input, addBtn);
  const hint = h("div", { class: "tag-picker-hint" }, t("inspector.tags_hint"));
  const list = h("div", { class: "tag-picker-list" });
  pop.append(formRow, hint, list);

  const renderSuggestions = () => {
    clear(list);
    const current = getTags?.() || [];
    const candidates = collectProjectTags(ctx?.S?.units || [], current);
    const matches = filterTagSuggestions(candidates, input.value, 18);
    list.hidden = matches.length === 0;
    for (const tag of matches) {
      list.appendChild(h("button", {
        class: "tag-picker-chip",
        type: "button",
        onclick: () => submit(tag),
      }, icon("plus", "xs"), tag));
    }
    positionPopover(pop, anchor);
  };

  const submit = (rawValue = input.value) => {
    const value = normalizeTagInput(rawValue);
    if (!value) {
      input.focus?.();
      return false;
    }
    if (isReservedTag(value)) {
      hint.classList.add("is-err");
      input.focus?.();
      return false;
    }
    const current = getTags?.() || [];
    if (current.includes(value)) {
      input.value = "";
      hint.classList.remove("is-err");
      renderSuggestions();
      input.focus?.();
      return false;
    }
    hint.classList.remove("is-err");
    input.value = "";
    onAdd?.(value);
    renderSuggestions();
    input.focus?.();
    return true;
  };

  addBtn.addEventListener("click", () => submit());
  input.addEventListener("input", () => {
    hint.classList.remove("is-err");
    renderSuggestions();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      submit();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeTagPicker();
      anchor.focus?.();
    }
  });

  const onDocDown = (e) => {
    if (pop.contains(e.target) || anchor.contains?.(e.target)) return;
    closeTagPicker();
  };
  const onDocKey = (e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeTagPicker();
      anchor.focus?.();
    }
  };
  const onResize = () => positionPopover(pop, anchor);

  document.body.appendChild(pop);
  document.addEventListener("mousedown", onDocDown, true);
  document.addEventListener("keydown", onDocKey, true);
  window?.addEventListener?.("resize", onResize);
  window?.addEventListener?.("scroll", onResize, true);

  activeAnchor = anchor;
  activeCleanup = () => {
    document.removeEventListener("mousedown", onDocDown, true);
    document.removeEventListener("keydown", onDocKey, true);
    window?.removeEventListener?.("resize", onResize);
    window?.removeEventListener?.("scroll", onResize, true);
    pop.remove();
    onClose?.();
  };

  renderSuggestions();
  input.focus?.();
  return { el: pop, close: closeTagPicker, submit };
}
