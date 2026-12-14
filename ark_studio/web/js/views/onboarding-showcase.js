// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Right-hand 4-scene live animated showcase carousel for the Phase 1 forced
// onboarding panel (T-0613 / RG-165 #1247).  Embeds the verbatim ARK website
// interactive 3D/2D stages inside a borderless, transparent-background iframe
// (with built-in website auto performance tier, mouse tilt/focus interaction,
// and real-time light/dark + ZH/EN sync).
import { h } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import {
  ONBOARDING_SHOWCASE_SLIDES,
  SHOWCASE_AUTO_MS,
  nextShowcaseIndex,
  normalizeShowcaseIndex,
  normalizeShowcaseTheme,
  onboardingShowcaseSlide,
} from "./onboarding-showcase-model.js";

let persistedIndex = 0;

function readDocumentTheme() {
  if (typeof document === "undefined") return "light";
  const ds = document.documentElement?.dataset?.theme;
  if (ds) return normalizeShowcaseTheme(ds);
  if (typeof window !== "undefined" && typeof window.matchMedia === "function"
      && window.matchMedia("(prefers-color-scheme: dark)").matches) return "dark";
  return "light";
}

function buildShowcaseFrameSrc(item) {
  const q = new URLSearchParams({
    slide: item.id,
    lang: item.lang,
    theme: item.theme,
    q: "auto",
  });
  return `./onboarding-showcase/index.html?${q.toString()}`;
}

/**
 * Renders the right-hand 4-scene live animated showcase carousel reusing the
 * verbatim official website 3D/2D stages (hero-3d-stage, promo-shot-player,
 * promo-pillars-2d) inside a borderless transparent iframe.
 */
export function createOnboardingShowcase({ lang = null, theme = null, autoMs = SHOWCASE_AUTO_MS } = {}) {
  let active = normalizeShowcaseIndex(persistedIndex);
  let paused = false;
  let timer = 0;
  let observer = null;
  let frameReady = false;
  let lastFrameState = "";
  let everConnected = false;

  const currentLang = () => (typeof lang === "function" ? lang() : (lang || getLang()));
  const currentTheme = () => normalizeShowcaseTheme(typeof theme === "function" ? theme() : (theme || readDocumentTheme()));

  const initialItem = onboardingShowcaseSlide(active, currentLang(), currentTheme());
  const eyebrowEl = h("span", { class: "onboard-showcase-eyebrow" }, t("onboard.showcase.eyebrow"));
  const counterEl = h("span", { class: "onboard-showcase-counter", "data-wt-showcase-counter": "1" });
  const frameEl = h("iframe", {
    class: "onboard-showcase-frame",
    src: buildShowcaseFrameSrc(initialItem),
    title: t(initialItem.altKey),
    allowtransparency: "true",
    scrolling: "no",
    "data-wt-showcase-frame": "1",
  });
  const stageEl = h("div", { class: "onboard-showcase-stage", "data-wt-showcase-stage": "1" }, frameEl);
  const titleEl = h("h2", { class: "onboard-showcase-title", "data-wt-showcase-title": "1" });
  const descEl = h("p", { class: "onboard-showcase-desc", "data-wt-showcase-desc": "1" });
  const dotsEl = h("div", {
    class: "onboard-showcase-dots",
    role: "tablist",
    "aria-label": t("onboard.showcase.dots_aria"),
  });
  const dotBtns = [];

  const reducedMotion = typeof window !== "undefined"
    && typeof window.matchMedia === "function"
    && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  const cleanup = () => {
    if (timer) { clearInterval(timer); timer = 0; }
    if (observer) { observer.disconnect(); observer = null; }
    if (typeof window !== "undefined" && typeof window.removeEventListener === "function") {
      window.removeEventListener("ark:theme-applied", onThemeChange);
      window.removeEventListener("message", onFrameReadyMessage);
    }
  };

  const syncFrame = (item, { force = false } = {}) => {
    frameEl.setAttribute?.("title", t(item.altKey));
    frameEl.setAttribute?.("aria-label", t(item.altKey));
    if (frameEl.style) frameEl.style.colorScheme = item.theme;
    const payload = {
      type: "ark-showcase-state",
      slide: item.id,
      lang: item.lang,
      theme: item.theme,
    };
    const stateKey = `${item.id}|${item.lang}|${item.theme}`;
    const win = frameEl.contentWindow;
    const directApply = typeof win?.__arkApplyShowcaseState === "function" ? win.__arkApplyShowcaseState : null;
    if (directApply) frameReady = true;
    if (!frameReady) return;
    if (!force && stateKey === lastFrameState) return;
    lastFrameState = stateKey;
    try {
      if (directApply) {
        directApply(payload);
        return;
      }
      const targetOrigin = typeof location !== "undefined" && location.origin && location.origin !== "null"
        ? location.origin
        : "*";
      win?.postMessage?.(payload, targetOrigin);
    } catch {
      // Ignore cross-context errors in headless/stub environments.
    }
  };

  const paintMeta = ({ forceFrame = false } = {}) => {
    const item = onboardingShowcaseSlide(active, currentLang(), currentTheme());
    persistedIndex = item.index;
    counterEl.textContent = `${String(item.index + 1).padStart(2, "0")} / ${String(item.total).padStart(2, "0")}`;
    stageEl.dataset.theme = item.theme;
    stageEl.dataset.slideId = item.id;
    titleEl.textContent = t(item.titleKey);
    descEl.textContent = t(item.descKey);
    for (const btn of dotBtns) {
      const on = Number(btn.dataset.wtShowcaseDot) === item.index;
      btn.classList?.toggle?.("is-active", on);
      btn.setAttribute?.("aria-selected", on ? "true" : "false");
    }
    syncFrame(item, { force: forceFrame });
  };

  frameEl.addEventListener?.("load", () => {
    frameReady = true;
    const item = onboardingShowcaseSlide(active, currentLang(), currentTheme());
    syncFrame(item, { force: true });
  });

  const relocalize = () => {
    panel.setAttribute?.("aria-label", t("onboard.showcase.aria"));
    eyebrowEl.textContent = t("onboard.showcase.eyebrow");
    dotsEl.setAttribute?.("aria-label", t("onboard.showcase.dots_aria"));
    prevBtn.setAttribute?.("aria-label", t("onboard.showcase.prev"));
    prevBtn.setAttribute?.("title", t("onboard.showcase.prev"));
    nextBtn.setAttribute?.("aria-label", t("onboard.showcase.next"));
    nextBtn.setAttribute?.("title", t("onboard.showcase.next"));
    ONBOARDING_SHOWCASE_SLIDES.forEach((slide, idx) => {
      const btn = dotBtns[idx];
      if (!btn) return;
      btn.setAttribute?.("aria-label", t(slide.titleKey));
      btn.setAttribute?.("title", t(slide.titleKey));
    });
    paintMeta();
  };

  const onFrameReadyMessage = (ev) => {
    if (!ev?.data || ev.data.type !== "ark-showcase-ready") return;
    if (ev.source && frameEl.contentWindow && ev.source !== frameEl.contentWindow) return;
    frameReady = true;
    const item = onboardingShowcaseSlide(active, currentLang(), currentTheme());
    syncFrame(item, { force: true });
  };

  const onThemeChange = () => {
    if (panel.isConnected) everConnected = true;
    else if (everConnected) { cleanup(); return; }
    relocalize();
  };

  const goTo = (nextIdx, { resetTimer = true } = {}) => {
    active = normalizeShowcaseIndex(nextIdx);
    paintMeta();
    if (resetTimer) startAutoTimer();
  };

  const prevBtn = h("button", {
    class: "onboard-showcase-nav",
    type: "button",
    "data-wt-showcase-prev": "1",
    "aria-label": t("onboard.showcase.prev"),
    title: t("onboard.showcase.prev"),
    onclick: () => goTo(nextShowcaseIndex(active, -1)),
  }, icon("arrowLeft", "xs"));

  const nextBtn = h("button", {
    class: "onboard-showcase-nav",
    type: "button",
    "data-wt-showcase-next": "1",
    "aria-label": t("onboard.showcase.next"),
    title: t("onboard.showcase.next"),
    onclick: () => goTo(nextShowcaseIndex(active, 1)),
  }, icon("arrowRight", "xs"));

  ONBOARDING_SHOWCASE_SLIDES.forEach((slide, idx) => {
    const dot = h("button", {
      class: "onboard-showcase-dot",
      type: "button",
      role: "tab",
      "data-wt-showcase-dot": String(idx),
      "aria-label": t(slide.titleKey),
      title: t(slide.titleKey),
      onclick: () => goTo(idx),
    });
    dotBtns.push(dot);
    dotsEl.appendChild(dot);
  });

  const panel = h("aside", {
    class: "onboard-wt-showcase",
    "data-wt-showcase": "1",
    "aria-label": t("onboard.showcase.aria"),
  },
    h("div", { class: "onboard-showcase-head" },
      eyebrowEl,
      counterEl),
    stageEl,
    h("div", { class: "onboard-showcase-caption" }, titleEl, descEl),
    h("div", { class: "onboard-showcase-controls" },
      dotsEl,
      h("div", { class: "onboard-showcase-nav-group" }, prevBtn, nextBtn)));

  const startAutoTimer = () => {
    if (timer) { clearInterval(timer); timer = 0; }
    if (reducedMotion || !autoMs || autoMs <= 0) return;
    timer = setInterval(() => {
      if (panel.isConnected) everConnected = true;
      else if (everConnected) { cleanup(); return; }
      else return;
      if (paused || (typeof document !== "undefined" && document.hidden)) return;
      active = nextShowcaseIndex(active, 1);
      paintMeta();
    }, autoMs);
  };

  panel.addEventListener?.("mouseenter", () => { paused = true; });
  panel.addEventListener?.("mouseleave", () => { paused = false; });
  panel.addEventListener?.("focusin", () => { paused = true; });
  panel.addEventListener?.("focusout", () => { paused = false; });

  if (typeof MutationObserver === "function" && typeof document !== "undefined" && document.documentElement) {
    observer = new MutationObserver(onThemeChange);
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "lang"] });
  }
  if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
    window.addEventListener("ark:theme-applied", onThemeChange);
    window.addEventListener("message", onFrameReadyMessage);
  }
  if (typeof queueMicrotask === "function") {
    queueMicrotask(() => { if (panel.isConnected) everConnected = true; });
  }

  paintMeta();
  startAutoTimer();
  panel.__cleanupShowcase = cleanup;
  panel.__relocalizeShowcase = relocalize;
  return panel;
}
