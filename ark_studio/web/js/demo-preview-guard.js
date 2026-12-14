// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Read-only Demo preview UI & action guard helpers for Phase 1 onboarding (T-0616).
// Gives overview.js and app.js compact primitives to display the sticky return
// banner, topbar return pill, and polite action-blocked toast while a new user
// explores the Demo project before completing Phase 1 walkthrough.
import { h } from "./dom-core.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { toast } from "./components.js";
import {
  isAllowedInDemoPreview,
  isOnboardingDemoPreview,
} from "./onboarding-flow-model.js";
import {
  currentOnboardingFlow,
  returnToOnboardingWalkthrough,
} from "./views/onboarding-walkthrough.js";

function resolveReturnHandler(ctx, onReturn) {
  return typeof onReturn === "function"
    ? onReturn
    : () => returnToOnboardingWalkthrough(ctx);
}

/** Whether the current user session is actively in read-only Demo preview mode. */
export function isDemoPreviewActive(ctx) {
  return isOnboardingDemoPreview(currentOnboardingFlow(ctx));
}

/**
 * Prominent, non-dismissible sticky banner reminding the user they are in
 * read-only Demo preview with unfinished onboarding and offering a one-click
 * CTA to return to the walkthrough.
 */
export function demoPreviewBanner(ctx, { onReturn = null } = {}) {
  const handleReturn = resolveReturnHandler(ctx, onReturn);
  return h("section", {
    class: "demo-preview-banner",
    "data-demo-preview-banner": "1",
    role: "status",
    "aria-live": "polite",
    "aria-label": t("onboard.demo_preview.banner_aria"),
  },
  h("div", { class: "demo-preview-banner-main" },
    h("span", { class: "demo-preview-banner-badge" },
      icon("eye", "xs"),
      t("onboard.demo_preview.badge")),
    h("div", { class: "demo-preview-banner-copy" },
      h("strong", { class: "demo-preview-banner-title" }, t("onboard.demo_preview.banner_title")),
      h("span", { class: "demo-preview-banner-sub" }, t("onboard.demo_preview.banner_sub")))),
  h("div", { class: "demo-preview-banner-actions" },
    h("button", {
      class: "btn primary sm demo-preview-return-btn",
      type: "button",
      "data-demo-return-onboarding": "1",
      onclick: handleReturn,
    }, icon("arrowLeft", "xs"), t("onboard.demo_preview.return_cta"))));
}

/**
 * Compact topbar pill button ("返回引导") visible across allowed preview views.
 */
export function demoPreviewTopbarPill(ctx, { onReturn = null } = {}) {
  const handleReturn = resolveReturnHandler(ctx, onReturn);
  return h("button", {
    class: "demo-preview-top-pill top-ctl",
    type: "button",
    "data-demo-return-topbar": "1",
    title: t("onboard.demo_preview.topbar_title"),
    "aria-label": t("onboard.demo_preview.topbar_title"),
    onclick: handleReturn,
  },
  h("span", { class: "demo-preview-top-dot", "aria-hidden": "true" }),
  icon("arrowLeft", "xs"),
  h("span", { class: "demo-preview-top-label" }, t("onboard.demo_preview.topbar_pill")));
}

/**
 * Displays a polite info toast explaining that settings/mutations are disabled
 * during Demo preview, with a one-click action to return to onboarding.
 * Returns `false` so callers can write `return blockDemoPreviewAction(ctx)`.
 */
export function blockDemoPreviewAction(
  ctx,
  reasonKey = "onboard.demo_preview.blocked_toast",
  { onReturn = null } = {},
) {
  const key = reasonKey || "onboard.demo_preview.blocked_toast";
  const handleReturn = resolveReturnHandler(ctx, onReturn);
  toast(t(key), "info", {
    action: {
      label: t("onboard.demo_preview.topbar_pill"),
      onClick: handleReturn,
    },
    duration: 5000,
  });
  return false;
}

/**
 * Checks whether `{ workspace, tab, action }` is allowed right now.
 * When Demo preview is active and the target is disallowed, triggers the polite
 * blocked toast and returns `false`; otherwise returns `true`.
 */
export function guardDemoPreview(
  ctx,
  check = {},
  reasonKey = "onboard.demo_preview.blocked_toast",
) {
  if (!isDemoPreviewActive(ctx)) return true;
  if (isAllowedInDemoPreview(check)) return true;
  return blockDemoPreviewAction(ctx, reasonKey);
}
