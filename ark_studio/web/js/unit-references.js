// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { api, projectApi } from "./api.js";
import { h } from "./dom-core.js";
import { t } from "./i18n.js";
import { activationPoint, placeFloating } from "./floating-position.js";
import { parseCrossRef } from "./import-ark-model.js";

let previewFactory = null;
/** Registered by inspector.js so unit-references.js opens previews without an inspector <-> unit-menu <-> unit-references cycle. */
export function registerUnitPreviewFactory(fn) {
  previewFactory = typeof fn === "function" ? fn : null;
}

const SELECTOR = "a.rich-unit-link[data-unit-ref]";

export function installUnitReferences(ctx) {
  let anchor = null, card = null, showTimer = null, hideTimer = null, request = null;
  let project = null, version = 0, point = null;
  const projectKey = () => ctx.S.project?.id;
  const linkProject = (el) => {
    const host = el?.closest?.("[data-project], [data-hc-project]");
    return host?.dataset?.project || host?.dataset?.hcProject || "";
  };
  const linkAt = (target) => target instanceof Element ? target.closest(SELECTOR) : null;
  const inside = (target) => target instanceof Node && (anchor?.contains(target) || card?.contains(target));

  function close() {
    clearTimeout(showTimer); clearTimeout(hideTimer);
    request?.abort(); request = null;
    version++;
    anchor?.removeAttribute("aria-describedby");
    card?.remove(); anchor = card = null;
  }

  function leave() {
    clearTimeout(showTimer); showTimer = null;
    clearTimeout(hideTimer);
    hideTimer = setTimeout(() => {
      if (!anchor?.matches(":hover") && !card?.matches(":hover")
          && !card?.contains(document.activeElement) && !card?.classList.contains("dragging")) close();
    }, 200);
  }

  // A reference followed from the Read view opens in the Read view too, so
  // a chain of links (the tutorial's next-chapter links) stays readable.
  function openDetails(ref, point = null, link = null) {
    close();
    // [[prj_xxx/T-0042]]: a node in another project (an import's source, or where a moved node went).
    // Also honor an ancestor [data-project]/[data-hc-project] on #/myboard.
    const cross = parseCrossRef(ref);
    const targetProject = cross ? cross.project : linkProject(link);
    const uid = cross ? cross.uid : ref;
    if (targetProject && targetProject !== projectKey()) {
      Promise.resolve(ctx.switchProject?.({ id: targetProject })).then(() => {
        if (targetProject === projectKey()) ctx.openUnit?.(uid, null, { revealPane: true });
      });
      return;
    }
    // The node is also selected in the view on screen (Map, board, topic).
    Promise.resolve(ctx.openUnit?.(uid, point, { revealPane: true, ...(link?.closest(".read-view") ? { readOnly: true } : {}) }))
      .then(() => ctx.revealUnitInView?.(uid));
  }

  function bindCard(link) {
    card.id = "unit-reference-preview";
    card.addEventListener("pointerenter", () => clearTimeout(hideTimer));
    card.addEventListener("pointerleave", (event) => { if (!inside(event.relatedTarget)) leave(); });
    link.setAttribute("aria-describedby", card.id);
  }

  async function show(link) {
    if (link !== anchor || !link.isConnected || project !== projectKey()) return close();
    const ref = link.dataset.unitRef, current = ++version, controller = new AbortController();
    request = controller;
    card = h("aside", { class: "drawer floating unit-ref-preview", role: "complementary", "aria-label": t("refs.preview") },
      h("div", { class: "drawer-body" }, h("p", { class: "unit-ref-message", role: "status" }, t("refs.loading"))));
    document.getElementById("overlay-root").appendChild(card);
    bindCard(link); placeFloating(card, point);
    const cross = parseCrossRef(ref);
    if (cross && cross.project !== projectKey()) {
      card.querySelector(".unit-ref-message").textContent = t("refs.other_project", { uid: cross.uid });
      request = null;
      return;
    }
    const pid = cross ? cross.project : linkProject(link);
    const uid = cross ? cross.uid : ref;
    const isOther = Boolean(pid && pid !== projectKey());
    try {
      const { unit } = isOther
        ? await projectApi(pid).unit(uid, { signal: controller.signal })
        : await api.unit(uid, { signal: controller.signal });
      if (current !== version || project !== projectKey() || !link.isConnected) return;
      card.remove();
      const previewCtx = isOther
        ? {
          ...ctx,
          S: { ...ctx.S, project: { id: pid, name: (ctx.S?.projects || []).find((p) => p.id === pid)?.name || pid } },
          openUnit: (u) => Promise.resolve(ctx.switchProject?.({ id: pid })).then(() => {
            if (pid === projectKey()) ctx.openUnit?.(u, null, { revealPane: true });
          }),
        }
        : ctx;
      card = previewFactory?.(previewCtx, unit, point, () => { link.focus({ preventScroll: true }); close(); }) || null;
      if (card) bindCard(link);
      else anchor?.removeAttribute("aria-describedby");
    } catch (error) {
      if (current !== version || error.name === "AbortError") return;
      card.querySelector(".unit-ref-message").textContent = error.status === 404 ? t("refs.missing", { ref }) : error.message;
    } finally {
      if (current === version) request = null;
    }
  }

  function enter(link, event) {
    clearTimeout(hideTimer);
    if (card?.contains(link) || (anchor === link && (card || showTimer))) return;
    close(); anchor = link; point = activationPoint(event); project = projectKey();
    showTimer = setTimeout(() => { showTimer = null; show(link); }, 450);
  }
  document.addEventListener("pointerover", (event) => {
    if (event.pointerType === "touch") return;
    const link = linkAt(event.target);
    if (link && !link.contains(event.relatedTarget)) enter(link, event);
  });
  document.addEventListener("pointermove", (event) => {
    if (anchor?.contains(event.target) && !card) point = { x: event.clientX, y: event.clientY };
  });
  document.addEventListener("pointerout", (event) => {
    if (anchor && linkAt(event.target) === anchor && !inside(event.relatedTarget)) leave();
  });
  document.addEventListener("focusin", (event) => {
    const link = linkAt(event.target);
    if (link) enter(link, event);
    else if (card?.contains(event.target)) clearTimeout(hideTimer);
  });
  document.addEventListener("focusout", (event) => { if (inside(event.target) && !inside(event.relatedTarget)) leave(); });
  document.addEventListener("click", (event) => {
    const link = linkAt(event.target);
    if (!link || event.defaultPrevented || event.button !== 0) return;
    event.stopPropagation(); close();
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault(); openDetails(link.dataset.unitRef, activationPoint(event), link);
  }, true);
  document.addEventListener("pointerdown", (event) => { if (!inside(event.target)) close(); }, true);
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || !anchor) return;
    event.preventDefault(); event.stopImmediatePropagation();
    if (card?.contains(document.activeElement)) anchor?.focus({ preventScroll: true });
    close();
  }, true);
  document.addEventListener("scroll", (event) => {
    if (card?.contains(event.target)) return;
    const rect = anchor?.getBoundingClientRect();
    if (rect && point && point.x >= rect.left && point.x <= rect.right
        && point.y >= rect.top && point.y <= rect.bottom) return;
    close();
  }, true);
  document.addEventListener("visibilitychange", () => { if (document.hidden) close(); });
  window.addEventListener("resize", close);
  window.addEventListener("hashchange", close);
  window.addEventListener("popstate", close);
  new MutationObserver(() => {
    if (anchor && (!anchor.isConnected || project !== projectKey() || (card && !card.isConnected))) close();
  }).observe(document.body, { childList: true, subtree: true });
}
