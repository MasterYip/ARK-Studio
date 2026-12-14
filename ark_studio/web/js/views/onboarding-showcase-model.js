// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure slide descriptors and index helpers for the Phase 1 forced onboarding
// 4-scene live animated showcase carousel (T-0613 / RG-164).  DOM-free for Node tests.

export const SHOWCASE_AUTO_MS = 6500;
export const SHOWCASE_THEMES = Object.freeze(["light", "dark"]);

export const ONBOARDING_SHOWCASE_SLIDES = Object.freeze([
  Object.freeze({
    id: "sync",
    titleKey: "onboard.showcase.sync.title",
    descKey: "onboard.showcase.sync.desc",
    altKey: "onboard.showcase.sync.alt",
  }),
  Object.freeze({
    id: "team",
    titleKey: "onboard.showcase.team.title",
    descKey: "onboard.showcase.team.desc",
    altKey: "onboard.showcase.team.alt",
  }),
  Object.freeze({
    id: "graph",
    titleKey: "onboard.showcase.graph.title",
    descKey: "onboard.showcase.graph.desc",
    altKey: "onboard.showcase.graph.alt",
  }),
  Object.freeze({
    id: "resources",
    titleKey: "onboard.showcase.resources.title",
    descKey: "onboard.showcase.resources.desc",
    altKey: "onboard.showcase.resources.alt",
  }),
]);

export function normalizeShowcaseIndex(index, total = ONBOARDING_SHOWCASE_SLIDES.length) {
  if (!total) return 0;
  const n = Number(index);
  if (!Number.isFinite(n)) return 0;
  return ((Math.trunc(n) % total) + total) % total;
}

export function nextShowcaseIndex(current, delta = 1, total = ONBOARDING_SHOWCASE_SLIDES.length) {
  return normalizeShowcaseIndex((Number(current) || 0) + (Number(delta) || 0), total);
}

export function normalizeShowcaseTheme(theme = "light") {
  return String(theme || "").toLowerCase() === "dark" ? "dark" : "light";
}

export function onboardingShowcaseSlide(index, lang = "en", theme = "light") {
  const idx = normalizeShowcaseIndex(index);
  const slide = ONBOARDING_SHOWCASE_SLIDES[idx];
  const resolvedTheme = normalizeShowcaseTheme(theme);
  const resolvedLang = String(lang || "en").toLowerCase().startsWith("zh") ? "zh" : "en";
  return {
    ...slide,
    index: idx,
    total: ONBOARDING_SHOWCASE_SLIDES.length,
    lang: resolvedLang,
    theme: resolvedTheme,
  };
}
