// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom-core.js";
import { icon } from "./icons.js";

let active = null;
let returnTo = null;
let targetEl = null;
let openedAt = 0;

export function closeContextMenu() {
  if (!active) return;
  // A menu that had the keyboard focus gives it back to what opened it.
  const back = returnTo;
  const marked = targetEl;
  returnTo = null;
  targetEl = null;
  marked?.classList?.remove("ctx-target");
  const hadFocus = active.contains(document.activeElement);
  active.remove();
  active = null;
  if (hadFocus && back?.isConnected) back.focus();
  document.removeEventListener("pointerdown", onOutside, true);
  document.removeEventListener("keydown", onKey, true);
  window.removeEventListener("resize", closeContextMenu);
  window.removeEventListener("scroll", onScroll, true);
}

function onOutside(event) {
  if (active && !active.contains(event.target)) closeContextMenu();
}

// Scrolling the page closes the menu; scrolling inside a long menu does not.
function onScroll(event) {
  if (active && event.target instanceof Node && active.contains(event.target)) return;
  // The right-click focused the item under the pointer, which may scroll it
  // into view a moment later: that is not the user scrolling away.
  if (performance.now() - openedAt < 200) return;
  closeContextMenu();
}

/** True while a context menu is open (dialogs leave its keys to it). */
export function contextMenuOpen() {
  return Boolean(active?.isConnected);
}

function onKey(event) {
  if (event.key === "Escape") {
    event.preventDefault();
    // Only the menu closes, not the dialog it was opened from.
    event.stopPropagation();
    closeContextMenu();
    return;
  }
  // Arrow keys walk the menu's own items (keyboard-opened menus); leave inputs alone.
  if (document.activeElement?.tagName === "INPUT") return;
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key) || !active?.contains(document.activeElement)) return;
  const items = [...active.querySelectorAll(":scope > button:not([disabled])")];
  if (!items.length) return;
  event.preventDefault();
  const index = items.indexOf(document.activeElement);
  const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
    : (index + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
  items[next].focus();
}

function itemButton(item, close) {
  const hasChildren = Array.isArray(item.children) && item.children.length;
  const hasSubPanel = typeof item.renderSubPanel === "function";
  const hasSub = hasChildren || hasSubPanel;
  const button = h("button", {
    class: `graph-menu-item ${item.danger ? "danger" : ""}`.trim(),
    type: "button", role: item.checked !== undefined ? "menuitemradio" : "menuitem", disabled: item.disabled,
    title: item.title || undefined, "data-menu-id": item.id || undefined,
    "aria-checked": item.checked !== undefined ? String(Boolean(item.checked)) : undefined,
    onclick: (event) => {
      event.stopPropagation();
      if (hasSub) return;
      try {
        item.onClick?.();
      } finally {
        close();
      }
    },
    onmouseenter: (event) => {
      const menu = event.currentTarget.closest(".graph-menu");
      menu?.querySelectorAll(".graph-menu-sub").forEach((sub) => sub.remove());
      if (!hasSub) return;
      const sub = hasSubPanel ? item.renderSubPanel({ close: closeContextMenu }) : buildMenu(item.children, closeContextMenu);
      sub.classList.add("graph-menu-sub");
      const rect = event.currentTarget.getBoundingClientRect();
      if (hasSubPanel && menu) {
        menu.appendChild(sub);
        sub.style.top = `${event.currentTarget.offsetTop - 4}px`;
        sub.style.left = "calc(100% + 2px)";
        sub.style.right = "";
        const subRect = sub.getBoundingClientRect();
        if (rect.right + subRect.width > window.innerWidth - 4) {
          sub.style.left = "";
          sub.style.right = "calc(100% + 2px)";
        }
        if (subRect.bottom > window.innerHeight - 4) {
          const overflow = subRect.bottom - (window.innerHeight - 8);
          sub.style.top = `${Math.max(-menu.getBoundingClientRect().top + 8, event.currentTarget.offsetTop - 4 - overflow)}px`;
        }
        return;
      }
      event.currentTarget.appendChild(sub);
      const subRect = sub.getBoundingClientRect();
      if (rect.right + subRect.width > window.innerWidth - 4) sub.style.right = "100%";
      if (rect.top + subRect.height > window.innerHeight - 4) sub.style.top = "auto";
    },
  },
    // `checked` (radio-style submenus) shows a check mark in the icon slot.
    item.checked ? icon("check", "sm") : item.checked === false ? h("span", { class: "graph-menu-dot" })
      : item.lead ? item.lead : item.icon ? icon(item.icon, "sm") : h("span", { class: "graph-menu-dot" }),
    h("span", { class: "graph-menu-label" }, item.label,
      item.hint ? h("span", { class: "graph-menu-hint" }, ` · ${item.hint}`) : null),
    item.shortcut ? h("kbd", null, item.shortcut) : null,
    hasSub ? h("span", { class: "graph-menu-arrow" }, "›") : null);
  return button;
}

function buildMenu(items, onDone) {
  const menu = h("div", { class: "graph-menu", role: "menu" });
  for (const item of items || []) {
    if (!item) continue;
    if (item.heading) {
      menu.appendChild(h("div", { class: "graph-menu-heading" }, item.heading));
      continue;
    }
    if (item.separator) {
      menu.appendChild(h("div", { class: "graph-menu-sep", role: "separator" }));
      continue;
    }
    menu.appendChild(itemButton(item, onDone || closeContextMenu));
  }
  return menu;
}

export function openContextMenu({ x, y, items, className = "", returnFocus = null, target = null }) {
  closeContextMenu();
  returnTo = returnFocus;
  targetEl = target || null;
  targetEl?.classList?.add("ctx-target");
  openedAt = performance.now();
  const menu = buildMenu(items, closeContextMenu);
  if (className) menu.classList.add(...className.split(/\s+/).filter(Boolean));
  menu.style.left = `${Math.max(4, Math.min(x, window.innerWidth - 250))}px`;
  menu.style.top = `${Math.max(4, y)}px`;
  // A fullscreen element (a fullscreen graph) is the only thing shown.
  (document.fullscreenElement || document.body).appendChild(menu);
  const rect = menu.getBoundingClientRect();
  if (rect.bottom > window.innerHeight - 4) menu.style.top = `${Math.max(4, y - rect.height)}px`;
  if (rect.right > window.innerWidth - 4) menu.style.left = `${Math.max(4, x - rect.width)}px`;
  active = menu;
  document.addEventListener("pointerdown", onOutside, true);
  document.addEventListener("keydown", onKey, true);
  window.addEventListener("resize", closeContextMenu);
  window.addEventListener("scroll", onScroll, true);
  menu.querySelector("button:not([disabled])")?.focus();
  return closeContextMenu;
}
