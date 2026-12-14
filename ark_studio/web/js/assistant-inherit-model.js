// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure inheritance model for Settings › Assistant layers (Global -> Project -> Personal).
// Keeps unset lower-layer inputs empty so gray placeholders always mirror live
// parent values, and saving never freezes an inherited parent value into a
// lower-layer override.

export const ASSISTANT_DEFAULTS = Object.freeze({
  base_url: "https://tokenhub.tencentmaas.com/v1",
  model: "deepseek-v4.1-flash-1017",
  reasoning_effort: "high",
  permission_mode: "read_write",
});

function nonEmpty(value) {
  const text = String(value ?? "").trim();
  return text || "";
}

function personalValuesOf(personal) {
  if (!personal || typeof personal !== "object") return {};
  if (personal.values && typeof personal.values === "object") return personal.values;
  return personal;
}

/**
 * Resolve what Project Assistant inherits from Global / built-in defaults
 * for a given field ("base_url" | "model" | "reasoning_effort").
 */
export function resolveProjectInheritedField(field, { globalAssistant = null, effectiveAssistant = null } = {}) {
  const gVal = nonEmpty(globalAssistant?.[field]);
  if (gVal) {
    const gSrc = globalAssistant?.sources?.[field];
    return { value: gVal, source: gSrc === "default" ? "default" : "global" };
  }
  const effSrc = effectiveAssistant?.sources?.[field];
  const effVal = nonEmpty(effectiveAssistant?.[field]);
  if (effVal && (effSrc === "global" || effSrc === "default")) {
    return { value: effVal, source: effSrc };
  }
  return { value: ASSISTANT_DEFAULTS[field] || "", source: "default" };
}

/**
 * Resolve what Personal Assistant inherits from Project -> Global -> default
 * for a given field, ignoring any personal override so the placeholder beneath
 * always reflects the live parent layer.
 */
export function resolvePersonalInheritedField(field, { projectAssistant = null, globalAssistant = null, effectiveAssistant = null } = {}) {
  const pVal = nonEmpty(projectAssistant?.[field]);
  if (pVal) return { value: pVal, source: "project" };
  const effSrc = effectiveAssistant?.sources?.[field];
  const effVal = nonEmpty(effectiveAssistant?.[field]);
  if (effVal && effSrc === "project") return { value: effVal, source: "project" };
  return resolveProjectInheritedField(field, { globalAssistant, effectiveAssistant });
}

/**
 * Per-field UI state for Personal Assistant inputs:
 * - ownValue: explicit personal override ("" when inheriting)
 * - inheritedValue: live parent value (project > global > default)
 * - inheritedSource: "project" | "global" | "default"
 * - activeSource: "personal" when ownValue is set, else inheritedSource
 * - inherited: true when ownValue is empty
 */
export function personalAssistantFieldState(field, { personal = null, projectAssistant = null, globalAssistant = null, effectiveAssistant = null } = {}) {
  const ownValues = personalValuesOf(personal);
  const ownValue = nonEmpty(ownValues?.[field]);
  const parent = resolvePersonalInheritedField(field, { projectAssistant, globalAssistant, effectiveAssistant });
  return {
    ownValue,
    inheritedValue: parent.value,
    inheritedSource: parent.source,
    activeSource: ownValue ? "personal" : parent.source,
    inherited: !ownValue,
  };
}

/**
 * Per-field UI state for Project Assistant inputs:
 * - ownValue: explicit project override ("" when inheriting)
 * - inheritedValue: live global / default value
 * - inheritedSource: "global" | "default"
 * - activeSource: "project" when ownValue is set, else inheritedSource
 * - inherited: true when ownValue is empty
 */
export function projectAssistantFieldState(field, { projectAssistant = null, globalAssistant = null, effectiveAssistant = null } = {}) {
  const ownValue = nonEmpty(projectAssistant?.[field]);
  const parent = resolveProjectInheritedField(field, { globalAssistant, effectiveAssistant });
  return {
    ownValue,
    inheritedValue: parent.value,
    inheritedSource: parent.source,
    activeSource: ownValue ? "project" : parent.source,
    inherited: !ownValue,
  };
}

/**
 * Personal Assistant API key state: distinguishes own personal key vs inherited
 * project/global key so clearing or inheriting is explicit.
 */
export function personalAssistantKeyState({ personal = null, globalAssistant = null, effectiveAssistant = null } = {}) {
  const ownHasKey = Boolean(personal?.has_key);
  const ownHint = nonEmpty(personal?.key_hint);
  const effSource = effectiveAssistant?.sources?.api_key || "none";
  const effHasKey = Boolean(effectiveAssistant?.has_key);
  const effHint = nonEmpty(effectiveAssistant?.key_hint);
  if (ownHasKey) {
    return { ownHasKey: true, ownHint, inheritedHasKey: Boolean(globalAssistant?.has_key), inheritedSource: globalAssistant?.has_key ? "global" : "none", inheritedHint: "", activeSource: "personal" };
  }
  if (effHasKey && (effSource === "project" || effSource === "global")) {
    return { ownHasKey: false, ownHint: "", inheritedHasKey: true, inheritedSource: effSource, inheritedHint: effHint, activeSource: effSource };
  }
  if (globalAssistant?.has_key) {
    return { ownHasKey: false, ownHint: "", inheritedHasKey: true, inheritedSource: "global", inheritedHint: "", activeSource: "global" };
  }
  return { ownHasKey: false, ownHint: "", inheritedHasKey: false, inheritedSource: "none", inheritedHint: "", activeSource: "none" };
}
