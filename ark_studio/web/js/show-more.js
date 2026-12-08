// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Long lists fold instead of scrolling inside the page: the first rows,
// then a "Show more (N)" button.  An inner scroll area under the page's own
// scroll catches the wheel as soon as the pointer lands on it (T-0165), so
// boards, Home and the review page grow with their content and use this.
import { h } from "./dom.js";
import { t } from "./i18n.js";

const opened = new Set(); // keys the person unfolded, kept across repaints

/** How many of `total` rows to show: all when unfolded, else `limit` (no button for one hidden row). */
export function visibleCount(total, limit, open = false) {
  if (open || total <= limit + 1) return total;
  return Math.max(0, limit);
}

/**
 * Appends `nodes` to `list`, the first `limit` at once and the rest behind
 * a toggle, the list's last child (a full row in grids).  `key` keeps the unfolded state across repaints.
 * Returns the toggle (or null when everything fits).
 */
export function appendFolded(list, nodes, { limit = 8, key = "", cls = "" } = {}) {
  const all = nodes.filter(Boolean);
  const open = Boolean(key) && opened.has(key);
  const shown = visibleCount(all.length, limit, open);
  list.append(...all.slice(0, shown));
  if (all.length <= limit + 1) return null;
  const rest = all.slice(limit);
  const button = h("button", { class: `link show-more ${cls}`.trim(), type: "button", "aria-expanded": String(open) });
  const label = () => {
    const on = button.getAttribute("aria-expanded") === "true";
    button.textContent = on ? t("list.show_less") : t("list.show_more", { n: rest.length });
  };
  button.addEventListener("click", () => {
    const on = button.getAttribute("aria-expanded") !== "true";
    button.setAttribute("aria-expanded", String(on));
    if (on) { button.before(...rest); if (key) opened.add(key); } else { for (const n of rest) n.remove(); if (key) opened.delete(key); }
    label();
  });
  label();
  list.append(button);
  return button;
}

/**
 * Like appendFolded, but rows are built only when shown: `render(item)`
 * makes the row of an item.  Unfolded, the rest is built `chunk` at a time
 * as the end of the list comes near the viewport (a long Needs you of a
 * large project must not build hundreds of rows at once).
 */
export function appendFoldedLazy(list, items, render, { limit = 8, key = "", cls = "", chunk = 20 } = {}) {
  const all = items.filter(Boolean);
  const rows = [];
  let shown = 0;
  const add = (upTo, before = null) => {
    const fragment = document.createDocumentFragment();
    for (; shown < Math.min(all.length, upTo); shown += 1) {
      const node = render(all[shown]);
      if (node) { rows.push(node); fragment.appendChild(node); }
    }
    if (before) before.before(fragment); else list.appendChild(fragment);
  };
  if (all.length <= limit + 1) { add(all.length); return null; }
  let open = Boolean(key) && opened.has(key);
  add(open ? limit + chunk : limit);
  const button = h("button", { class: `link show-more ${cls}`.trim(), type: "button", "aria-expanded": String(open) });
  const label = () => { button.textContent = open ? t("list.show_less") : t("list.show_more", { n: all.length - limit }); };
  let observer = null;
  const watch = () => {
    if (typeof IntersectionObserver === "undefined") { add(all.length, button); return; }
    observer = new IntersectionObserver((records) => {
      if (!button.isConnected) { observer.disconnect(); return; }
      if (open && records.some((r) => r.isIntersecting) && shown < all.length) add(shown + chunk, button);
      if (shown >= all.length) observer.disconnect();
    }, { rootMargin: "800px" });
    observer.observe(button);
  };
  button.addEventListener("click", () => {
    open = !open;
    button.setAttribute("aria-expanded", String(open));
    if (open) {
      if (key) opened.add(key);
      add(limit + chunk, button);
      watch();
    } else {
      if (key) opened.delete(key);
      observer?.disconnect();
      for (const node of rows.splice(limit)) node.remove();
      shown = limit;
    }
    label();
  });
  label();
  list.appendChild(button);
  if (open) watch();
  return button;
}
