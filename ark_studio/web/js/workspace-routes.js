// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Workspace route constants and tab-to-workspace mapping shared by app.js.

// The preview shell groups the legacy views into six user-intent workspaces.
// Existing routes remain valid aliases so deep links and saved tabs keep working.
export const WORKSPACES = [
  ["home", "nav.home", "home"],
  ["research", "nav.research", "bulb"],
  ["map", "nav.map", "map"],
  ["execute", "nav.execute", "play"],
  ["output", "nav.output", "layers"],
  ["editor", "nav.editor", "edit"],
];

export const WORKSPACE_TABS = {
  home: ["overview", "myboard"],
  research: ["ideas", "plan", "review"],
  map: ["map"],
  execute: ["tasks"],
  output: ["production", "distribution"],
  editor: ["editor"],
  plugin: ["plugin"],
  assistant: ["chat"],
  settings: ["settings"],
};

export function workspaceForTab(tab) {
  for (const [workspace, tabs] of Object.entries(WORKSPACE_TABS)) {
    if (tabs.includes(tab)) return workspace;
  }
  return "home";
}

// Execute › Files moved into the Editor (explorer, Changes view with diffs,
// Terminal view); old #/execute/files links open the Editor.
// "agents" and "library" were lists of agent / artifact nodes; their links
// now open Runs and Resources (the Board's support panel has the live data).
export const EXECUTE_VIEWS = ["board", "sessions", "gpu", "resources"];
export const EXECUTE_VIEW_ALIASES = {
  board: "board",
  runs: "sessions",
  sessions: "sessions",
  gpu: "gpu",
  resources: "resources",
  agents: "sessions",
  library: "resources",
};
