// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared Marker / Bookmark filter controls for BOTH Simple Mode and Full Mode,
// plus compact icon-only Bookmarks (★) & History (⏱) channel tabs.

import { h } from "../dom.js";
import { icon, markerIconEl } from "../icons.js";
import { t } from "../i18n.js";
import { markerGroups, markerForTag, MARKER_NS } from "../markers.js";
import {
  CUSTOM_FOLDER_GLYPH,
  CUSTOM_FOLDER_COLOR,
  collectCustomFoldersFromUnits,
  mergeCustomFolderCatalog,
  summarizeBookmarkCounts,
  loadCustomBookmarkFolders,
} from "../bookmarks-model.js";
import { currentUsername } from "../users.js";

/**
 * Renders the compact icon-only Bookmarks (★) and History (⏱) logo tabs for
 * Simple Mode & Full Mode channel bars (tight width, tooltip + aria-label).
 */
export function renderUtilityChannelTabs({
  selectedChannel = "all",
  onSelect,
} = {}) {
  const bmActive = selectedChannel === "bookmarks";
  const histActive = selectedChannel === "history";
  return [
    h("span", { class: "sf-ch-sep sf-ch-sep-util", "aria-hidden": "true" }),
    h("button", {
      type: "button",
      role: "tab",
      class: `sf-ch-btn sf-ch-icon-btn${bmActive ? " is-active" : ""}`,
      "aria-selected": bmActive ? "true" : "false",
      "data-sf-channel": "bookmarks",
      title: t("bookmarks.tab_title"),
      "aria-label": t("bookmarks.tab_title"),
      onclick: () => onSelect?.("bookmarks"),
    }, icon(bmActive ? "starFilled" : "star", "sm")),
    h("button", {
      type: "button",
      role: "tab",
      class: `sf-ch-btn sf-ch-icon-btn${histActive ? " is-active" : ""}`,
      "aria-selected": histActive ? "true" : "false",
      "data-sf-channel": "history",
      title: t("history.tab_title"),
      "aria-label": t("history.tab_title"),
      onclick: () => onSelect?.("history"),
    }, icon("clock", "sm")),
  ];
}

function markerFilterSummary(selectedMarker, groups) {
  if (!selectedMarker || selectedMarker === "all") return t("bookmarks.filter_trigger_all");
  if (selectedMarker === "any") return t("bookmarks.filter_any");
  if (selectedMarker === "custom") return t("bookmarks.my_folders");
  if (selectedMarker.startsWith("folder:")) {
    return `${CUSTOM_FOLDER_GLYPH} ${selectedMarker.slice("folder:".length)}`;
  }
  if (selectedMarker.startsWith("group:")) {
    const gid = selectedMarker.slice("group:".length);
    const g = (groups || []).find((x) => x.id === gid);
    return g ? `${g.markers[0]?.glyph || "★"} ${g.label}` : gid;
  }
  if (selectedMarker.startsWith(`${MARKER_NS}:`)) {
    const m = markerForTag(selectedMarker);
    if (m) return `${m.glyph} ${m.label}`;
    return `${CUSTOM_FOLDER_GLYPH} ${selectedMarker.slice(MARKER_NS.length + 1)}`;
  }
  return selectedMarker;
}

/**
 * Renders the dedicated Marker / Bookmark filter capsule dropdown for Simple Home's
 * `.sf-channel-tools` (both Simple Mode & Full Mode Home/MyBoard).
 */
export function renderSimpleMarkerFilter({
  items = [],
  selectedMarker = "",
  isOpen = false,
  onToggleOpen,
  onSelect,
} = {}) {
  const groups = markerGroups();
  const username = currentUsername() || "";
  const savedLocal = loadCustomBookmarkFolders(username);
  const discovered = collectCustomFoldersFromUnits(items, groups);
  const catalog = mergeCustomFolderCatalog(savedLocal, discovered, groups);
  const { totalBookmarked, folderCounts, groupCounts } = summarizeBookmarkCounts(items, catalog, groups);

  const label = markerFilterSummary(selectedMarker, groups);
  const trigger = h("button", {
    type: "button",
    class: `sf-filter-trigger${selectedMarker ? " is-filtered" : ""}`,
    "aria-expanded": isOpen ? "true" : "false",
    "data-sf-filter": "marker",
    title: t("bookmarks.filter_title"),
    onclick: (e) => {
      e.stopPropagation();
      onToggleOpen?.(!isOpen);
    },
  },
    icon(selectedMarker ? "starFilled" : "star", "xs"),
    h("span", { class: "sf-filter-trigger-text" }, label),
    icon("chevronDown", "xs"));

  let pop = null;
  if (isOpen) {
    const pick = (val) => (e) => {
      e.stopPropagation();
      onSelect?.(val);
    };
    const row = ({ value, glyph = "", color = "", text, count = null }) => h("button", {
      type: "button",
      class: `bm-filter-opt${selectedMarker === value ? " is-active" : ""}`,
      onclick: pick(value),
    },
      glyph ? h("span", { class: "bm-filter-opt-glyph", style: color ? { color } : null }, glyph) : null,
      h("span", { class: "bm-filter-opt-text" }, text),
      count != null ? h("span", { class: "bm-filter-opt-cnt" }, String(count)) : null);

    const sections = [
      h("div", { class: "bm-filter-sec" },
        row({ value: "", text: t("bookmarks.filter_all") }),
        row({ value: "any", glyph: "★", color: "#f59e0b", text: t("bookmarks.filter_any"), count: totalBookmarked })),
    ];

    if (catalog.length) {
      sections.push(h("div", { class: "bm-filter-sec" },
        h("div", { class: "bm-filter-sec-head" }, t("bookmarks.my_folders")),
        ...catalog.map((name) => row({
          value: `folder:${name}`,
          glyph: CUSTOM_FOLDER_GLYPH,
          color: CUSTOM_FOLDER_COLOR,
          text: name,
          count: folderCounts.get(name) || 0,
        }))));
    }

    sections.push(h("div", { class: "bm-filter-sec" },
      h("div", { class: "bm-filter-sec-head" }, t("bookmarks.default_markers")),
      ...groups.map((g) => h("div", { class: "bm-filter-group-block" },
        row({
          value: `group:${g.id}`,
          glyph: g.markers[0]?.glyph || "★",
          color: g.markers[0]?.color || "#f59e0b",
          text: g.label,
          count: groupCounts.get(g.id) || 0,
        }),
        h("div", { class: "bm-filter-subchips" },
          ...g.markers.map((m) => h("button", {
            type: "button",
            class: `bm-filter-subchip${selectedMarker === m.tag ? " is-active" : ""}`,
            style: { "--bm-color": m.color || "#f59e0b" },
            title: m.label,
            "aria-label": m.label,
            onclick: pick(m.tag),
          }, m.glyph)))))));

    pop = h("div", {
      class: "sf-filter-pop bm-filter-pop",
      role: "listbox",
      "aria-label": t("bookmarks.filter_title"),
      onclick: (e) => e.stopPropagation(),
    }, ...sections);
  }

  return h("div", { class: "sf-filter-dd bm-filter-dd" }, trigger, pop);
}

/**
 * Renders the dedicated Marker & Bookmarks group inside Full Mode's Filter Rail
 * (`components.js`), cleanly separating custom folders (`📁`) and built-in markers
 * (`★/⚑/①/◑/✓`) with colors & localized labels instead of raw `marker:*` text.
 */
export function renderFullModeMarkerFilterGroup({
  values = [],
  unsetCount = 0,
  selectedTags = [],
  tagsUnset = [],
  onToggleTag,
  onToggleUnset,
  attachRailChip,
  openDefault = false,
  onToggleOpen = null,
} = {}) {
  const allTagStrings = values.map((v) => v.tag);
  const unsetOn = tagsUnset.includes(MARKER_NS);

  const customItems = [];
  const builtinItems = [];
  for (const item of values) {
    const builtin = markerForTag(item.tag);
    if (builtin) builtinItems.push({ ...item, marker: builtin });
    else customItems.push({ ...item, folderName: item.value });
  }

  const makeChip = (item, { marker = null, color, label, isFolder = false }) => {
    const on = selectedTags.includes(item.tag);
    const chip = h("button", {
      type: "button",
      class: `tag-filter bm-rail-chip${isFolder ? " is-folder" : ""}${on ? " on" : ""}`,
      style: !isFolder && color ? { "--bm-color": color } : null,
      title: `${label} (${item.count})`,
      dataset: { filterGroup: `tag:${MARKER_NS}`, value: item.tag },
      onclick: (e) => onToggleTag?.(item.tag, e.currentTarget),
    },
      h("span", { class: "bm-rail-glyph", "aria-hidden": "true" }, isFolder ? icon("folder", "xs") : markerIconEl(marker, "xs")),
      h("span", { class: "tag-value" }, label),
      h("span", { class: "n" }, String(item.count)));
    return typeof attachRailChip === "function" ? attachRailChip(chip, `tag:${MARKER_NS}`, allTagStrings, item.tag) : chip;
  };

  const bodyParts = [];
  if (customItems.length) {
    bodyParts.push(h("div", { class: "bm-rail-subhead" }, t("bookmarks.my_folders")));
    bodyParts.push(h("div", { class: "tag-filter-cloud" },
      ...customItems.map((it) => makeChip(it, {
        color: CUSTOM_FOLDER_COLOR,
        label: it.folderName,
        isFolder: true,
      }))));
  }
  if (builtinItems.length) {
    if (customItems.length) bodyParts.push(h("div", { class: "bm-rail-subhead" }, t("bookmarks.default_markers")));
    bodyParts.push(h("div", { class: "tag-filter-cloud" },
      ...builtinItems.map((it) => makeChip(it, {
        marker: it.marker,
        color: it.marker.color,
        label: it.marker.label,
      }))));
  }
  bodyParts.push(h("div", { class: "tag-filter-cloud bm-rail-unset-row" },
    h("button", {
      type: "button",
      class: `tag-filter unset-filter${unsetOn ? " on" : ""}`,
      title: t("filters.unset_hint"),
      dataset: { focusKey: `unset:${MARKER_NS}` },
      onclick: () => onToggleUnset?.(MARKER_NS),
    }, h("span", { class: "tag-value" }, `∅ ${t("filters.unset")}`), h("span", { class: "n" }, String(unsetCount)))));

  const details = h("details", { class: "tag-filter-wrap bm-rail-group", open: openDefault ? true : undefined, dataset: { ns: MARKER_NS } },
    h("summary", {
      dataset: { focusKey: `ns:${MARKER_NS}` },
      onclick: () => onToggleOpen?.(!details.open),
    }, `${t("bookmarks.rail_title")} (${values.length})`),
    ...bodyParts);
  return details;
}

/**
 * Formats a selected `marker:*` tag chip cleanly for Full Mode's Filter Rail selected-tags row.
 */
export function formatSelectedMarkerTag(tag) {
  if (!String(tag || "").startsWith(`${MARKER_NS}:`)) return null;
  const builtin = markerForTag(tag);
  if (builtin) return { iconEl: markerIconEl(builtin, "xs"), color: builtin.color, label: builtin.label };
  const name = String(tag).slice(MARKER_NS.length + 1);
  return { iconEl: icon("folder", "xs"), color: "var(--sub)", label: name };
}
