// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Anchored floating popover for Roadmap point details (T-1022).
// Styled after the floating unit-reference preview card (.drawer.floating /
// .unit-ref-preview) and mounted inside .graph-roadmap so it remains visible
// in fullscreen mode and never clips or squeezes the horizontal swimlanes.
import { clear, h } from "./dom.js";
import { t } from "./i18n.js";

const POP_MAX_W = 420;
const POP_GAP = 10;
const POP_PAD = 12;
const MOBILE_BP = 700;

/**
 * Pure geometry helper: compute popover placement relative to containerRect.
 * Prefers below -> above -> right -> left around anchorRect, clamped cleanly
 * within [pad, width - pad] x [topInset + pad, height - bottomInset - pad].
 * Narrow viewports (<= 700px) collapse to a rounded floating bottom sheet.
 */
export function computeRoadmapPopoverPos(anchorRect, popSize, containerRect, opts = {}) {
  const cw = Math.max(0, Number(containerRect?.width) || 0);
  const ch = Math.max(0, Number(containerRect?.height) || 0);
  const gap = Number.isFinite(opts.gap) ? opts.gap : POP_GAP;
  const pad = Number.isFinite(opts.pad) ? opts.pad : POP_PAD;
  const topInset = Math.max(0, Number(opts.topInset) || 0);
  const bottomInset = Math.max(0, Number(opts.bottomInset) || 0);

  if (cw > 0 && cw <= MOBILE_BP) {
    return { mode: "sheet", placement: "sheet", left: 10, top: null, bottom: 10 };
  }

  const pw = Math.min(Math.max(120, Number(popSize?.width) || POP_MAX_W), Math.max(120, cw - pad * 2));
  const maxAvailH = Math.max(120, ch - topInset - bottomInset - pad * 2);
  const ph = Math.min(Math.max(80, Number(popSize?.height) || 220), maxAvailH);
  const minX = pad;
  const maxX = Math.max(minX, cw - pad - pw);
  const minY = topInset + pad;
  const maxY = Math.max(minY, ch - bottomInset - pad - ph);
  const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));

  if (!anchorRect || !Number.isFinite(anchorRect.left)) {
    return { mode: "floating", placement: "center", left: Math.round(clamp((cw - pw) / 2, minX, maxX)), top: Math.round(clamp(minY + 12, minY, maxY)), bottom: null };
  }

  const al = anchorRect.left;
  const ar = anchorRect.right;
  const at = anchorRect.top;
  const ab = anchorRect.bottom;
  const fitsY = (y) => y >= minY && y + ph <= ch - bottomInset - pad;
  const fitsX = (x) => x >= minX && x + pw <= cw - pad;
  const alignX = clamp(al - 8, minX, maxX);
  const alignY = clamp(at - 6, minY, maxY);

  if (fitsY(ab + gap)) {
    return { mode: "floating", placement: "bottom", left: Math.round(alignX), top: Math.round(ab + gap), bottom: null };
  }
  if (fitsY(at - gap - ph)) {
    return { mode: "floating", placement: "top", left: Math.round(alignX), top: Math.round(at - gap - ph), bottom: null };
  }
  if (fitsX(ar + gap)) {
    return { mode: "floating", placement: "right", left: Math.round(ar + gap), top: Math.round(alignY), bottom: null };
  }
  if (fitsX(al - gap - pw)) {
    return { mode: "floating", placement: "left", left: Math.round(al - gap - pw), top: Math.round(alignY), bottom: null };
  }

  const spaceBelow = ch - bottomInset - pad - ab;
  const spaceAbove = at - minY;
  const fallbackY = spaceBelow >= spaceAbove ? ab + gap : at - gap - ph;
  return {
    mode: "floating",
    placement: spaceBelow >= spaceAbove ? "bottom" : "top",
    left: Math.round(alignX),
    top: Math.round(clamp(fallbackY, minY, maxY)),
    bottom: null,
  };
}

function buildRelationRow(labelKey, list, onJump) {
  if (!list.length) return null;
  return h("div", { class: "graph-roadmap-relations" },
    h("span", { class: "rm-rel-kicker muted" }, t(labelKey)),
    h("div", { class: "rm-rel-list" },
      list.map((target) => h("button", {
        class: "btn sm ghost rm-rel-chip",
        type: "button",
        style: `--rm:${target.color}`,
        title: target.label,
        onclick: (event) => { event?.stopPropagation?.(); onJump?.(target); },
      },
      h("i", { class: "rm-rel-dot", "aria-hidden": "true" }),
      h("span", { class: "rm-rel-label" }, target.label)))));
}

/**
 * Populate the floating roadmap detail popover with header, metadata, lineage
 * jump chips, note, and linked source units.
 */
export function renderRoadmapPopoverContent(el, point, {
  byId, out, diff = "", onClose, onJump, onSelect,
}) {
  const kindKey = point.displayKind || point.kind;
  const parents = (point.from || []).map((id) => byId.get(id)).filter(Boolean);
  const children = (out?.points || []).filter((p) => (p.from || []).includes(point.id));
  const guessed = (point.from || []).filter((id) => !(point.linked || []).includes(id))
    .map((id) => byId.get(id)?.label).filter(Boolean);
  const metaText = [point.date, t(`graph.roadmap.kind.${kindKey}`), point.owner ? t("graph.roadmap.owner") : ""]
    .filter(Boolean).join(" · ");

  const branchInfo = (point.branchLabel || point.branchPurposeText)
    ? h("div", { class: "graph-roadmap-detail-branch", style: `--rm:${point.color}` },
      h("span", { class: "rm-branch-dot", "aria-hidden": "true" }),
      point.branchLabel ? h("strong", null, point.branchLabel) : null,
      point.branchPurposeText && point.branchPurposeText !== point.branchLabel ? h("span", { class: "muted" }, point.branchPurposeText) : null,
      point.branchStalled
        ? h("span", { class: "rm-branch-state is-stalled" }, t("graph.roadmap.stalled_badge"))
        : point.branchStatus ? h("span", { class: `rm-branch-state is-${point.branchStatus}` }, t(`graph.roadmap.branch_${point.branchStatus}`)) : null)
    : null;

  const head = h("div", { class: "graph-roadmap-detail-head rm-popover-head", style: `--rm:${point.color}` },
    h("div", { class: "rm-popover-title-wrap" },
      h("div", { class: "rm-popover-title-row" },
        h("i", { class: "rm-popover-dot", "aria-hidden": "true" }),
        h("strong", { class: "rm-popover-title" }, point.label),
        diff ? h("span", { class: `rm-diff-badge is-diff-${diff}`, "data-roadmap-diff-badge": diff },
          t(diff === "added" ? "graph.roadmap.diff_added_badge" : "graph.roadmap.diff_removed_badge")) : null),
      metaText ? h("span", { class: "rm-popover-meta" }, metaText) : null),
    h("button", {
      class: "btn sm ghost rm-popover-close",
      type: "button",
      "aria-label": t("graph.roadmap.close"),
      onclick: (event) => { event?.stopPropagation?.(); onClose?.(); },
    }, "×"));

  const sources = (point.units || []).length
    ? h("div", { class: "graph-roadmap-sources" },
      point.units.map((unit) => (unit.found
        ? h("button", {
          class: "btn sm rm-source-chip",
          type: "button",
          title: unit.title,
          onclick: (event) => { onSelect?.({ id: unit.uid, uid: unit.uid }, false, event); onClose?.(); },
        }, h("b", null, unit.uid), h("span", null, unit.title))
        : h("span", { class: "muted" }, t("graph.roadmap.missing", { uid: unit.uid })))))
    : null;

  const body = h("div", { class: "rm-popover-body" },
    branchInfo,
    point.note ? h("p", { class: "rm-popover-note" }, point.note) : null,
    buildRelationRow(parents.length >= 2 ? "graph.roadmap.merged_from" : "graph.roadmap.from_step", parents, onJump),
    buildRelationRow("graph.roadmap.next_steps", children, onJump),
    guessed.length ? h("p", { class: "muted rm-popover-unlinked" }, t("graph.roadmap.unlinked", { steps: guessed.join(" / ") })) : null,
    sources);

  clear(el);
  el.setAttribute?.("aria-label", point.label);
  el.append(head, body);
  return { head, body };
}

/**
 * Position the popover element against an anchor DOM/SVG node inside `root`.
 * Gracefully no-ops in minimal unit-test DOM stubs without layout measurement.
 */
export function positionRoadmapPopover(el, root, headEl, anchorEl) {
  if (!el || !root || typeof root.getBoundingClientRect !== "function" || typeof el.getBoundingClientRect !== "function") {
    return null;
  }
  const cr = root.getBoundingClientRect();
  if (!cr || (!cr.width && !cr.height)) return null;
  const topInset = headEl && typeof headEl.getBoundingClientRect === "function"
    ? Math.max(0, headEl.getBoundingClientRect().height || 0)
    : 0;
  const ar = anchorEl && typeof anchorEl.getBoundingClientRect === "function"
    ? anchorEl.getBoundingClientRect()
    : null;
  const localAnchor = ar && (ar.width || ar.height)
    ? { left: ar.left - cr.left, top: ar.top - cr.top, right: ar.right - cr.left, bottom: ar.bottom - cr.top }
    : null;

  // Allow body height to fit container cleanly before final placement.
  const isSheet = cr.width > 0 && cr.width <= MOBILE_BP;
  el.classList.toggle("is-sheet", isSheet);
  const popBody = el.querySelector?.(".rm-popover-body");
  const popHead = el.querySelector?.(".rm-popover-head");
  const headH = popHead && typeof popHead.getBoundingClientRect === "function"
    ? (popHead.getBoundingClientRect().height || 52)
    : 52;
  const maxBodyH = isSheet
    ? Math.max(120, Math.floor(cr.height * 0.56) - headH)
    : Math.max(120, Math.floor(cr.height - topInset - POP_PAD * 2 - headH));
  if (popBody?.style) popBody.style.maxHeight = `${maxBodyH}px`;

  const pr = el.getBoundingClientRect();
  const pos = computeRoadmapPopoverPos(
    localAnchor,
    { width: pr.width || POP_MAX_W, height: pr.height || 220 },
    { width: cr.width, height: cr.height },
    { topInset },
  );
  if (el.style) {
    el.dataset.placement = pos.placement;
    if (pos.mode === "sheet") {
      el.style.left = "";
      el.style.top = "";
      el.style.bottom = "";
    } else {
      el.style.bottom = "";
      el.style.left = `${pos.left}px`;
      el.style.top = `${pos.top}px`;
    }
  }
  return pos;
}

/**
 * Gently scroll the target SVG point into the visible area of `scroll` before
 * anchoring the popover (e.g. when jumping via From/Next relation chips).
 */
export function ensureRoadmapPointVisible(scroll, anchorEl) {
  if (!scroll || !anchorEl || typeof scroll.getBoundingClientRect !== "function" || typeof anchorEl.getBoundingClientRect !== "function") {
    return;
  }
  const sr = scroll.getBoundingClientRect();
  const ar = anchorEl.getBoundingClientRect();
  if (!sr?.width || (!ar?.width && !ar?.height)) return;
  const padX = 48;
  const padY = 48;
  if (ar.left < sr.left + padX) scroll.scrollLeft -= (sr.left + padX - ar.left);
  else if (ar.right > sr.right - padX) scroll.scrollLeft += (ar.right - (sr.right - padX));
  if (ar.top < sr.top + padY) scroll.scrollTop -= (sr.top + padY - ar.top);
  else if (ar.bottom > sr.bottom - padY) scroll.scrollTop += (ar.bottom - (sr.bottom - padY));
}

function hasNode(container, node) {
  if (!container || !node) return false;
  if (typeof container.contains === "function") return container.contains(node);
  for (let cur = node; cur; cur = cur.parentNode) if (cur === container) return true;
  return false;
}

/**
 * Auto-dismiss the floating popover on outside click, focus moving outside,
 * window blur, or Escape (closing the popover before CSS fallback fullscreen).
 */
export function bindRoadmapPopoverDismiss({ detail, isActive, isOpen, onClose, onResize }) {
  const isInside = (node) => {
    if (!node) return false;
    if (hasNode(detail, node)) return true;
    if (typeof node.closest === "function") {
      return Boolean(node.closest(".rm-point, .rm-branch-badge, .graph-roadmap-detail"));
    }
    return false;
  };
  const onPointerDown = (event) => {
    if (!isActive() || !isOpen() || !event?.target) return;
    if (!isInside(event.target)) onClose();
  };
  const onFocusOut = (event) => {
    if (!isActive() || !isOpen()) return;
    const next = event?.relatedTarget;
    if (next && !isInside(next)) onClose();
  };
  const onBlur = () => { if (isActive() && isOpen()) onClose(); };
  const onKeyDown = (event) => {
    if (!isActive() || !isOpen() || event?.key !== "Escape") return;
    event.preventDefault();
    event.stopPropagation();
    event.stopImmediatePropagation?.();
    onClose();
  };
  const handleResize = () => { if (isActive()) onResize?.(); };
  window.addEventListener("resize", handleResize);
  window.addEventListener("blur", onBlur);
  document.addEventListener("pointerdown", onPointerDown, true);
  document.addEventListener("focusout", onFocusOut, true);
  document.addEventListener("keydown", onKeyDown, true);
  return () => {
    window.removeEventListener("resize", handleResize);
    window.removeEventListener("blur", onBlur);
    document.removeEventListener("pointerdown", onPointerDown, true);
    document.removeEventListener("focusout", onFocusOut, true);
    document.removeEventListener("keydown", onKeyDown, true);
  };
}
