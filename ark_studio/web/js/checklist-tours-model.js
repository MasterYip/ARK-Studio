// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free descriptors for per-step Getting Started checklist
// micro-tours (T-0614).  guidance.js runs these as ephemeral spotlight
// sequences without overwriting the user's persisted Phase 2 guide state.

export const CHECKLIST_STEP_IDS = [
  "guide_tour",
  "project_setup",
  "idea_team",
  "review_first",
  "tutorial",
  "assistant",
  "session",
  "mobile",
];

export const CHECKLIST_TOURS = {
  guide_tour: {
    id: "guide_tour",
    mode: "full_tour",
  },
  project_setup: {
    id: "project_setup",
    mode: "sequence",
    steps: [
      {
        id: "setup_prompt",
        workspace: "home",
        openAction: "starter",
        target: ".start-card-setup, .start-panel, [data-hero-starter-toggle], .ov-top",
      },
      {
        id: "setup_confirm",
        workspace: "home",
        openAction: "starter",
        target: "[data-setup-review], [data-setup-chip], .start-panel, .ov-top",
      },
    ],
  },
  idea_team: {
    id: "idea_team",
    mode: "sequence",
    steps: [
      {
        id: "idea_capture",
        workspace: "home",
        target: "[data-telemetry-variant='idea'], .hero-secondary, .ov-top",
      },
      {
        id: "team_launch",
        workspace: "home",
        openAction: "starter",
        target: ".start-card-team, .start-panel, .ov-top",
      },
    ],
  },
  review_first: {
    id: "review_first",
    mode: "sequence",
    steps: [
      {
        id: "review_area",
        workspace: "home",
        target: ".needs-panel, .sf-feed-shell",
      },
      {
        id: "review_actions",
        workspace: "home",
        target: ".sf-topbar, .needs-head, .sf-feed-shell, .needs-panel",
      },
    ],
  },
  tutorial: {
    id: "tutorial",
    mode: "sequence",
    steps: [
      {
        id: "tutorial_banner",
        workspace: "home",
        openAction: "demo_project",
        target: ".tutorial-banner, .ov-top",
      },
      {
        id: "tutorial_map",
        workspace: "map",
        target: ".graph-panel, .graph-host-inner, .map-list, .workspace-view-host",
      },
    ],
  },
  assistant: {
    id: "assistant",
    mode: "sequence",
    steps: [
      {
        id: "assistant_open",
        workspace: "home",
        openAction: "assistant",
        target: "[data-view='assistant'], .assistant-dock, .chat-shell, .workspace-view-host",
      },
      {
        id: "assistant_config",
        workspace: "settings",
        settingsTab: "assistant",
        target: "[data-settings-pane='assistant'], .settings-content, .workspace-view-host",
      },
    ],
  },
  session: {
    id: "session",
    mode: "sequence",
    steps: [
      {
        id: "session_open",
        workspace: "home",
        openAction: "sessions",
        target: "[data-view='sessions'], [data-session-sidebar], .ssb, .session-chat-page, .sw-main, .workspace-view-host",
      },
      {
        id: "session_launch",
        workspace: "execute",
        target: "[data-launch-agent], .session-chat-page, .sw-main, .workspace-view-host",
      },
    ],
  },
  mobile: {
    id: "mobile",
    mode: "sequence",
    steps: [
      {
        id: "mobile_settings",
        workspace: "settings",
        settingsTab: "mobile",
        target: ".mobile-panel, [data-tunnel-section], .settings-content",
      },
      {
        id: "mobile_pair",
        workspace: "settings",
        settingsTab: "mobile",
        target: "[data-tunnel-section], .mobile-panel, .settings-content",
      },
    ],
  },
};

/** Returns the checklist micro-tour descriptor for `id`, or null if unknown. */
export function getChecklistTour(id) {
  const key = String(id || "");
  return Object.prototype.hasOwnProperty.call(CHECKLIST_TOURS, key) ? CHECKLIST_TOURS[key] : null;
}

/** Returns the i18n keys for a checklist micro-tour step. */
export function checklistTourStepKeys(tourId, stepId) {
  const prefix = `tour.step.${tourId}.${stepId}`;
  return {
    titleKey: `${prefix}.title`,
    bodyKey: `${prefix}.body`,
    tipsKey: `${prefix}.tips`,
    badgeKey: `${prefix}.badge`,
  };
}
