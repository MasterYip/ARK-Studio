// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Local storage persistence for Message Board / MyBoard layout & filter prefs.
import {
  normalizeGlobalBoardMode,
  normalizeSelectedProjects,
  normalizeUnifiedGroupMode,
} from "./board-model.js";

const BOARD_PREFS = "ark.messageBoard";

export function loadBoardPrefs() {
  const defaults = {
    kind: "all",
    group: "kind",
    onlyUnread: false,
    viewMode: "unified",
    unifiedKind: "all",
    unifiedGroup: "project-line",
    unifiedProject: "all",
    selectedProjects: null,
  };
  try {
    const parsed = JSON.parse(localStorage.getItem(BOARD_PREFS) || "{}");
    const raw = { ...defaults, ...parsed };
    raw.viewMode = normalizeGlobalBoardMode(raw.viewMode);
    raw.unifiedGroup = normalizeUnifiedGroupMode(raw.unifiedGroup);
    if (!Object.prototype.hasOwnProperty.call(parsed || {}, "selectedProjects")
      && raw.unifiedProject && raw.unifiedProject !== "all") {
      raw.selectedProjects = [raw.unifiedProject];
    }
    raw.selectedProjects = normalizeSelectedProjects(raw.selectedProjects);
    return raw;
  } catch {
    return defaults;
  }
}

export function saveBoardPrefs(prefs) {
  try { localStorage.setItem(BOARD_PREFS, JSON.stringify(prefs)); } catch { /* storage unavailable */ }
}
