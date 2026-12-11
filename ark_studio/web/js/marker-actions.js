// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Saving marker changes: one POST /api/units/batch with tags_add /
// tags_remove for every target unit (one activity entry per unit, one batch
// id), and the undo that puts each unit's own tags back.  Used by the graph
// menu and marker shortcuts (mind.js onMarkers) and the inspectors.

import { api, apiFor } from "./api.js";
import { h, clear } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { toast } from "./components.js";
import { openBookmarkPicker, closeBookmarkPicker, isBookmarkPickerOpenFor } from "./bookmark-picker.js";
import { markersFor, markerGroups, applyMarkerChange } from "./markers.js";
import { activeBookmarksForTags } from "./bookmarks-model.js";
import { batchTagsPayload, undoPayload, changedBefore } from "./selection-model.js";
import { syncUnitLocally, announceUnitSaved } from "./unit-edit.js";

function publish(ctx, units, origin = "markers") {
  for (const unit of units || []) {
    syncUnitLocally(ctx, unit);
    announceUnitSaved(unit, origin);
  }
}

/**
 * Apply `change` ({add, remove} marker tags) to the units `refs` (ids or
 * uids).  Returns null when there is nothing to change, else
 * `{ updated, skipped, undo }`; `undo()` restores the changed units and
 * resolves to their saved rows (null when nothing changed).
 */
export async function saveMarkerChange(ctx, refs, change, { origin = "markers" } = {}) {
  if (!refs?.length || (!change?.add?.length && !change?.remove?.length)) return null;
  const before = (await api.unitsBatch(refs)).units || [];
  if (!before.length) return null;
  const reply = await api.batchUpdate(batchTagsPayload(before, change));
  publish(ctx, reply.updated, origin);
  const changed = changedBefore(before, reply);
  return {
    updated: reply.updated || [],
    skipped: reply.skipped || [],
    undo: changed.length ? async () => {
      const back = await api.batchUpdate(undoPayload(changed, { tags: true }));
      publish(ctx, back.updated, "markers");
      return back.updated || [];
    } : null,
  };
}

/**
 * APK-aligned Star / Node Marker button for Reading Feed, Waterfall & Research Lines cards.
 * Displays an outline star when unmarked, or a filled marker-tinted star (+ count if >1) when marked.
 * Clicking opens the ARK Marker Picker menu and persists marker tags via the unit's project API.
 */
export function createMarkerStarButton({
  ctx,
  unitUid,
  initialTags = [],
  resolveTags = null,
  onTagsUpdated = null,
  className = "sf-util-btn sf-star-btn",
  iconSize = "sm",
} = {}) {
  let liveTags = Array.isArray(initialTags) ? initialTags.filter((x) => typeof x === "string") : [];
  let hydrated = false;
  let busy = false;

  const btn = h("button", {
    type: "button",
    class: className,
    dataset: { sfAction: "toggle-marker", markerUid: unitUid || "" },
    title: t("simple_feed.star_action"),
    "aria-label": t("simple_feed.star_action"),
    "aria-pressed": "false",
  });

  const syncVisual = (tags = liveTags) => {
    liveTags = Array.isArray(tags) ? tags.filter((x) => typeof x === "string") : [];
    const active = activeBookmarksForTags(liveTags, {
      builtinMarkers: markersFor({ tags: liveTags }),
      groups: markerGroups(),
    });
    clear(btn);
    if (!active.length) {
      btn.classList.remove("is-starred");
      btn.style.removeProperty("--star-color");
      btn.setAttribute("aria-pressed", "false");
      btn.title = t("simple_feed.star_action");
      btn.appendChild(icon("star", iconSize));
      return;
    }
    const first = active[0];
    const tint = first.color || "#f59e0b";
    btn.classList.add("is-starred");
    btn.style.setProperty("--star-color", tint);
    btn.setAttribute("aria-pressed", "true");
    btn.title = active.map((m) => m.label).join(" · ");
    btn.appendChild(icon("starFilled", iconSize));
    if (active.length > 0) {
      btn.appendChild(h("span", { class: "sf-util-cnt" }, String(active.length)));
    }
  };

  syncVisual(liveTags);

  const applyChange = async (change) => {
    if (!unitUid || busy || (!change?.add?.length && !change?.remove?.length)) return;
    busy = true;
    const prevTags = liveTags.slice();
    const nextTags = applyMarkerChange(liveTags, change);
    syncVisual(nextTags);
    onTagsUpdated?.(nextTags);
    try {
      const res = await apiFor(ctx).updateUnit(unitUid, { tags: nextTags });
      const savedUnit = res?.unit || null;
      const finalTags = Array.isArray(savedUnit?.tags) ? savedUnit.tags : nextTags;
      if (savedUnit) {
        syncUnitLocally(ctx, savedUnit);
        announceUnitSaved(savedUnit, "markers");
      }
      hydrated = true;
      syncVisual(finalTags);
      onTagsUpdated?.(finalTags);
    } catch (err) {
      syncVisual(prevTags);
      onTagsUpdated?.(prevTags);
      toast(err?.message || t("simple_feed.error"), "err");
    } finally {
      busy = false;
    }
  };

  btn.addEventListener("click", async (event) => {
    event.stopPropagation();
    if (!unitUid || busy) return;
    if (isBookmarkPickerOpenFor(btn, unitUid)) {
      closeBookmarkPicker();
      return;
    }
    // Always hydrate authoritative server tags before first write so non-marker tags are preserved.
    if (!hydrated) {
      try {
        const external = resolveTags ? await resolveTags() : null;
        if (Array.isArray(external)) {
          liveTags = external.filter((x) => typeof x === "string");
          hydrated = true;
        } else {
          const data = await apiFor(ctx).unit(unitUid);
          if (Array.isArray(data?.unit?.tags)) {
            liveTags = data.unit.tags.filter((x) => typeof x === "string");
            hydrated = true;
          }
        }
        syncVisual(liveTags);
        onTagsUpdated?.(liveTags);
      } catch {
        // Proceed with local tags if fetch fails
      }
    }
    openBookmarkPicker({
      anchor: btn,
      ctx,
      unitUid,
      getTags: () => liveTags,
      applyChange,
      onCatalogChanged: () => {
        if (typeof window !== "undefined") {
          try { window.dispatchEvent(new CustomEvent("ark:bookmarks-changed")); } catch { /* ignore */ }
        }
      },
    });
  });

  btn.syncTags = syncVisual;
  return btn;
}
