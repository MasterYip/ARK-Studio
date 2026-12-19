// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The graph's layout of the topic pages: one choice for every topic and
// research line of the project, so switching topics keeps it.  Force until
// another one (Node: the topic's saved arrangement, Mind, Timeline, Roadmap
// where the page has one) is picked in the graph toolbar.
const LAYOUT_KEY = "ark.topic.layout.v2";

export function topicLayout(ctx, { roadmap = false } = {}) {
  try {
    const saved = localStorage.getItem(`${LAYOUT_KEY}:${ctx.S.project?.path || ""}`);
    return ["force", "mind", "node", "timeline", ...(roadmap ? ["roadmap"] : [])].includes(saved) ? saved : "force";
  } catch { return "force"; }
}

export function rememberTopicLayout(ctx, layout) {
  try { localStorage.setItem(`${LAYOUT_KEY}:${ctx.S.project?.path || ""}`, layout); } catch { /* storage unavailable */ }
}
