// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Helpers for folded session activity groups: consecutive reasoning notices
// and tool calls share one collapsed row (T-0804).  Kept DOM-free so the
// ordering and summary rules are unit-testable with Node.

/** A reasoning notice emitted by the transcript (DSH `thinking`, Codex reasoning). */
export function isActivityThought(item) {
  return item?.type === "notice" && item?.level === "reasoning";
}

/** Chronological steps of one activity group (thoughts and tools in order). */
export function activitySteps(block = {}) {
  if (Array.isArray(block.steps)) return block.steps;
  return [...(block.thoughts || []), ...(block.items || [])];
}

/** Thought items of one activity group, in chronological order. */
export function activityThoughts(block = {}) {
  return activitySteps(block).filter(isActivityThought);
}

/** True while the newest step is a streaming reasoning notice. */
export function activityThinking(block = {}, { sessionEnded = false } = {}) {
  if (sessionEnded) return false;
  const steps = activitySteps(block);
  const last = steps[steps.length - 1];
  return Boolean(isActivityThought(last) && last.streaming);
}

/**
 * One summary row: thoughts count and tool summary separated by "·", or the
 * shared "Thinking" shimmer state while a reasoning step streams.
 */
export function activitySummaryLabel(thoughts = [], toolText = "", { thinking = false, t = (key) => key } = {}) {
  if (thinking) return t("tasks.thread.thinking");
  const parts = [];
  if (thoughts.length) {
    parts.push(thoughts.length === 1
      ? t("tasks.thread.thought_one", { n: thoughts.length })
      : t("tasks.thread.thought_n", { n: thoughts.length }));
  }
  if (toolText) parts.push(toolText);
  return parts.join(" · ");
}

/** Last non-empty line of a thought, stripped of markdown punctuation, for the row preview. */
export function reasoningSummary(text) {
  const lines = String(text || "").split(/\n+/).map((line) => line.trim()).filter(Boolean);
  const last = lines[lines.length - 1] || "";
  const clean = last.replace(/^[-*#>\s]+/, "").replace(/[*_`]/g, "");
  return clean.length > 110 ? clean.slice(0, 110) + "…" : clean;
}
