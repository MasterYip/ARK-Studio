// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Core DOM element builders, badges, date/time formatters and pure utilities.
// Kept free of rich-text / viz / lightbox dependencies so low-level UI modules
// (viz, context-menu, image-viewer, components) can import here without cycles.
// dom.js re-exports every symbol here for backward compatibility.

import { icon } from "./icons.js";
import { t, locale, typeLabel } from "./i18n.js";
import { displayColor } from "./dark-soft.js";
import { TYPE_COLORS as FORCE_TYPE_COLORS, typeColor as graphTypeColor } from "./graph-core.js";

export const TYPE_COLORS = FORCE_TYPE_COLORS;
export function typeColor(type) { return graphTypeColor(type); }
export const STATUS_COLORS = {
  inbox: "#94a3b8", open: "#60a5fa", active: "#22c55e", review: "#f59e0b",
  blocked: "#ef4444", done: "#14b8a6", abandoned: "#b45309", archived: "#64748b",
};
export const IMP_COLORS = { p0: "#ef4444", p1: "#f59e0b", p2: "#3b82f6", p3: "#64748b" };

export function statusColor(status) { return displayColor(STATUS_COLORS[status] || "#94a3b8"); }
export function impColor(imp) { return displayColor(IMP_COLORS[imp] || "#94a3b8"); }

export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  if (props && typeof props === "object" && !(props instanceof Node) && !Array.isArray(props)) {
    for (const [key, value] of Object.entries(props)) {
      if (value === undefined || value === null || value === false) continue;
      if (key === "class" || key === "className") el.className = value;
      else if (key === "text") el.textContent = value;
      else if (key === "html") el.innerHTML = value;
      else if (key === "style") {
        if (typeof value === "string") el.setAttribute("style", value.replace(/(font-size\s*:\s*)([\d.]+)px/gi,
          (_, prefix, size) => `${prefix}${Number(size) / 16}rem`));
        else {
          for (const [prop, raw] of Object.entries(value)) {
            if (raw === null || raw === undefined) continue;
            if (prop.startsWith("--")) el.style.setProperty(prop, String(raw));
            else el.style[prop] = prop === "fontSize" && /^[\d.]+px$/.test(String(raw))
              ? `${parseFloat(raw) / 16}rem` : raw;
          }
        }
      } else if (key === "dataset") Object.assign(el.dataset, value);
      else if (key.startsWith("on") && typeof value === "function") {
        el.addEventListener(key.slice(2).toLowerCase(), value);
      } else if (key === "value") el.value = value;
      else if (key === "checked" || key === "disabled" || key === "selected") el[key] = Boolean(value);
      else if (key === "muted") { el.muted = Boolean(value); if (value) el.setAttribute("muted", ""); }
      else if (key === "playsInline" || key === "playsinline") { el.playsInline = Boolean(value); if (value) el.setAttribute("playsinline", ""); }
      else if (key === "ref" && typeof value === "function") value(el);
      else if (value === true) el.setAttribute(key, "");
      else el.setAttribute(key, value);
    }
  } else if (props !== undefined) {
    children.unshift(props);
  }
  append(el, children);
  return el;
}

/**
 * Size a textarea to its content (shown whole by default) and keep it in
 * step while typing; the person can still drag it taller or shorter.
 */
export function autoGrowTextarea(el, { max = 0, resizable = false } = {}) {
  let dragged = false;
  let lastWidth = -1;
  const fit = () => {
    if (dragged) return;
    if (!el.isConnected) { requestAnimationFrame(fit); return; }
    if (el.offsetParent === null && el.clientWidth === 0) return;
    el.style.height = "auto";
    const full = el.scrollHeight + 2;
    if (full <= 2) return;
    const capped = max && full > max;
    el.style.height = `${capped ? max : full}px`;
    el.style.overflowY = capped ? "auto" : "hidden";
  };
  el.classList.add("autogrow");
  if (!resizable) el.classList.add("autogrow-auto");
  el.addEventListener("input", fit);
  if (resizable) {
    // A drag on the resize handle wins over auto-fit for this textarea.
    el.addEventListener("pointerdown", (event) => {
      const r = el.getBoundingClientRect();
      if (event.clientX > r.right - 18 && event.clientY > r.bottom - 18) dragged = true;
    });
  }
  if (typeof ResizeObserver === "function") {
    const ro = new ResizeObserver(() => {
      if (!el.isConnected) { ro.disconnect(); return; }
      const w = el.clientWidth;
      if (w > 0 && w !== lastWidth) {
        lastWidth = w;
        fit();
      }
    });
    ro.observe(el);
  }
  requestAnimationFrame(fit);
  return el;
}

export function append(el, children) {
  for (const child of children.flat(Infinity)) {
    if (child === null || child === undefined || child === false) continue;
    if (Array.isArray(child)) append(el, child);
    else if (child instanceof Node) el.appendChild(child);
    else el.appendChild(document.createTextNode(String(child)));
  }
  return el;
}

export function clear(el) {
  while (el.firstChild) el.removeChild(el.firstChild);
  return el;
}

export function mount(el, ...children) {
  clear(el);
  append(el, children);
  return el;
}

export function iconBtn(name, title, onclick, cls = "icon-btn") {
  return h("button", { class: cls, title, "aria-label": title, onclick }, icon(name));
}

export function typeBadge(type, extra = "") {
  return h("span", { class: `type-badge ${extra}`.trim(), style: { "--type-color": typeColor(type) } }, typeLabel(type));
}

export function statusPill(status, extra = "") {
  return h("span", { class: `status-pill status-${status} ${extra}`.trim(), style: { "--status-color": statusColor(status) } },
    h("i"), t(`status.${status}`) === `status.${status}` ? status : t(`status.${status}`));
}

export function impDot(importance) {
  return h("span", { class: "importance", style: { "--imp-color": impColor(importance) }, title: `${t("common.importance")}: ${importance}` },
    importance.toUpperCase());
}

export function tagChip(tag, { onClick = null, removable = false, onRemove = null, cls = "" } = {}) {
  const idx = tag.indexOf(":");
  const ns = idx > 0 ? tag.slice(0, idx) : "";
  const value = idx > 0 ? tag.slice(idx + 1) : tag;
  // ``needs:`` is set by ARK: show readable labels and never offer removal.
  const needs = ns === "needs";
  // Line tags (branch:<name>, Q-0003) stand out so lines are visible at a glance.
  const el = h("span", { class: `tag ${ns === "branch" ? "tag-branch" : ""} ${cls}`.replace(/\s+/g, " ").trim(), title: tag, onclick: onClick || undefined },
    ns ? h("span", { class: "tag-ns" }, needs ? t("needs.group") : ns) : null,
    ns ? ":" : null,
    h("span", null, needs ? t(`needs.value.${value}`) : value));
  if (removable && !needs) {
    el.appendChild(h("button", {
      class: "tag-remove", title: t("action.remove"), "aria-label": t("action.remove"),
      onclick: (e) => { e.stopPropagation(); onRemove ? onRemove(tag) : null; },
    }, "×"));
  }
  return el;
}

export function avatarFor(unit, size = "") {
  const name = unit.title || "?";
  const initials = name.replace(/[^\p{L}\p{N} ]/gu, "").split(/\s+/).filter(Boolean).slice(0, 2)
    .map((x) => x[0]).join("").toUpperCase() || "?";
  const color = typeColor(unit.type);
  return h("span", {
    class: `avatar ${size}`.trim(),
    style: { "--agent-color": color },
    title: `${unit.uid} · ${name}`,
  }, initials);
}

export function isImageUrl(url = "") {
  return /\.(png|jpe?g|webp|gif|svg|avif)(\?|#|$)/i.test(url);
}

export function fmtDate(value, { withYear = false } = {}) {
  if (!value) return "—";
  const d = new Date(value.length <= 10 ? `${value}T00:00:00` : value);
  if (Number.isNaN(d.getTime())) return value;
  const opts = { month: "short", day: "numeric" };
  if (withYear || d.getFullYear() !== new Date().getFullYear()) opts.year = "numeric";
  return new Intl.DateTimeFormat(locale(), opts).format(d);
}

export function fmtDateTime(value) {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return new Intl.DateTimeFormat(locale(), {
    year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(d);
}

export function relativeTime(value) {
  const text = String(value ?? "").trim();
  if (!text || ["null", "none", "undefined"].includes(text.toLowerCase())) return "—";
  const d = new Date(text);
  if (Number.isNaN(d.getTime())) return value;
  const diff = d.getTime() - Date.now();
  const abs = Math.abs(diff);
  const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: "auto" });
  if (abs < 60_000) return t("common.just_now");
  if (abs < 3_600_000) return rtf.format(Math.round(diff / 60_000), "minute");
  if (abs < 86_400_000) return rtf.format(Math.round(diff / 3_600_000), "hour");
  if (abs < 2_592_000_000) return rtf.format(Math.round(diff / 86_400_000), "day");
  return fmtDate(value);
}

export function todayISO() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function daysBetween(a, b) {
  const left = new Date(`${a.length <= 10 ? a : a.slice(0, 10)}T00:00:00`);
  const right = new Date(`${b.length <= 10 ? b : b.slice(0, 10)}T00:00:00`);
  return Math.round((right - left) / 86_400_000);
}

export function dueState(unit) {
  if (!unit.end_at || ["done", "abandoned", "archived"].includes(unit.status)) return "";
  const today = todayISO();
  if (unit.end_at < today) return "overdue";
  if (daysBetween(today, unit.end_at) <= 3) return "soon";
  return "";
}

export function slug(text) {
  return String(text || "").toLowerCase().replace(/[^a-z0-9\u4e00-\u9fa5]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 60);
}

export function clamp(n, min, max) { return Math.max(min, Math.min(max, n)); }

export function debounce(fn, ms = 180) {
  let timer = null;
  return (...args) => {
    clearTimeout(timer);
    timer = setTimeout(() => fn(...args), ms);
  };
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = h("textarea", { style: { position: "fixed", left: "-9999px" } });
    area.value = text;
    document.body.appendChild(area);
    area.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch { ok = false; }
    area.remove();
    return ok;
  }
}

export function percent(a, b) { return b ? Math.round((a / b) * 100) : 0; }

export function groupBy(arr, fn) {
  const out = new Map();
  for (const item of arr) {
    const key = fn(item);
    if (!out.has(key)) out.set(key, []);
    out.get(key).push(item);
  }
  return out;
}

export function linksLabel(n) {
  return `${n} ${n === 1 ? t("common.link") : t("common.links")}`;
}

export function emptyState(title, hint = "", action = null) {
  return h("div", { class: "empty" }, h("b", null, title), hint ? h("div", null, hint) : null, action);
}

export function iconText(name, text, cls = "") {
  return h("span", { class: cls, style: { display: "inline-flex", alignItems: "center", gap: "5px" } }, icon(name, "sm"), text);
}
