// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Layout math and shell-fitting controller for Settings two-pane mode (settings.js).
// Prevents Win11 high-DPI (125%/150%/175%) fractional-pixel scrollbar jitter:
//   1. Aligns wide-pane threshold with `@container settings-page (max-width: 639px)`
//      using content-box width (clientWidth minus horizontal padding).
//   2. Reads `--wb-status-h` from body.wb-on (falling back to :root), `--wb-bottom-h`
//      from :root, and bottom paddings directly so target height is computed in a
//      single pass without an oversized write + overflow shrink cycle.
//   3. Applies ±1px hysteresis to height writes and ignores height-only
//      ResizeObserver notifications when width is unchanged.

export const SETTINGS_MIN_PANES_WIDTH = 640;
export const SETTINGS_MIN_SHELL_HEIGHT = 320;
export const SETTINGS_SHELL_BOTTOM_MARGIN = 8;
export const SETTINGS_HEIGHT_HYSTERESIS_PX = 2;
export const SETTINGS_WIDE_MEDIA = "(min-width: 901px)";

export function parseCssPx(value) {
  const n = Number.parseFloat(value);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

/**
 * Compute `.settings-page` content-box width so JS matches CSS
 * `@container settings-page (max-width: 639px)` (which evaluates content-box width).
 */
export function settingsPageContentWidth({
  pageClientWidth = 0,
  paddingLeft = 0,
  paddingRight = 0,
  fallbackWidth = 0,
} = {}) {
  const pw = Number(pageClientWidth) || 0;
  if (pw > 0) {
    const padX = Math.max(0, Number(paddingLeft) || 0) + Math.max(0, Number(paddingRight) || 0);
    return Math.max(0, pw - padX);
  }
  return Math.max(0, Number(fallbackWidth) || 0);
}

/**
 * Decide whether the Settings page should enter wide two-pane mode.
 * Requires both the desktop media query (`(min-width: 901px)`) and a content-box
 * width >= 640px so JS never fights `@container settings-page (max-width: 639px)`.
 */
export function shouldUseSettingsPanes({
  wideMediaMatches = false,
  contentWidth = 0,
  minWidth = SETTINGS_MIN_PANES_WIDTH,
} = {}) {
  return Boolean(wideMediaMatches) && Number(contentWidth) >= minWidth;
}

/**
 * Resolve effective `--wb-status-h` (declared on `body.wb-on`, falling back to `:root`),
 * `--wb-bottom-h` (from `:root`), and bottom paddings on `#app`, `.content`, and `.page`
 * so target shell height fits in a single pass with zero document overflow.
 */
export function readSettingsBottomReserve({
  bodyStatusHeight = 0,
  rootStatusHeight = 0,
  rootBottomHeight = 0,
  appPaddingBottom = 0,
  contentPaddingBottom = 0,
  pagePaddingBottom = 0,
} = {}) {
  const statusH = parseCssPx(bodyStatusHeight) || parseCssPx(rootStatusHeight);
  const bottomH = parseCssPx(rootBottomHeight);
  const appPadB = parseCssPx(appPaddingBottom);
  const contentPadB = parseCssPx(contentPaddingBottom);
  const pagePadB = parseCssPx(pagePaddingBottom);
  // In wb-on, `#app` carries `padding-bottom: var(--wb-status-h)` and `.content`
  // carries `padding-bottom: var(--wb-bottom-h)` (or `--session-h` in classic dock).
  // Taking max() avoids double-counting while still reserving any extra padding.
  return Math.max(statusH, appPadB) + Math.max(bottomH, contentPadB) + pagePadB;
}

/**
 * Compute single-pass target pixel height for `.settings-shell` in wide panes mode.
 */
export function computeSettingsShellHeight({
  viewportHeight = 0,
  rootClientHeight = 0,
  shellTop = 0,
  bottomReserve = 0,
  minHeight = SETTINGS_MIN_SHELL_HEIGHT,
  bottomMargin = SETTINGS_SHELL_BOTTOM_MARGIN,
} = {}) {
  const vh = Number(viewportHeight) || 0;
  const rch = Number(rootClientHeight) || 0;
  const effectiveVh = rch > 0 && vh > 0 ? Math.min(vh, rch) : (vh || rch);
  const top = Number.isFinite(Number(shellTop)) ? Number(shellTop) : 0;
  const reserve = Math.max(0, Number(bottomReserve) || 0);
  const margin = Math.max(0, Number(bottomMargin) || 0);
  return Math.max(minHeight, Math.floor(effectiveVh - top - reserve - margin));
}

/**
 * Determine whether `shell.style.height` should be written.
 * Uses ±1px hysteresis (default 2px threshold) when staying in wide panes mode so
 * Win11 fractional DPR (125%/150%/175%) subpixel rounding cannot oscillate.
 */
export function shouldApplySettingsShellHeight({
  prevHeight = null,
  nextHeight = 0,
  modeChanged = false,
  hysteresisPx = SETTINGS_HEIGHT_HYSTERESIS_PX,
} = {}) {
  if (modeChanged || prevHeight === null || prevHeight === undefined || !Number.isFinite(prevHeight)) {
    return true;
  }
  return Math.abs(nextHeight - prevHeight) >= hysteresisPx;
}

/**
 * Width-only ResizeObserver guard for `.settings-page`.
 * Returns `{ changed, nextWidth }` so height-only mutations induced by
 * `shell.style.height` never re-trigger `fitShell()`.
 */
export function observeSettingsWidthChange(lastObservedWidth, currentClientWidth) {
  const rounded = Math.round(Number(currentClientWidth) || 0);
  if (lastObservedWidth === null || lastObservedWidth === undefined) {
    return { changed: true, nextWidth: rounded };
  }
  if (rounded === lastObservedWidth) {
    return { changed: false, nextWidth: lastObservedWidth };
  }
  return { changed: true, nextWidth: rounded };
}

/**
 * Mount the Settings two-pane shell fitter with width-only ResizeObserver guard,
 * single-pass height calculation, and ±1px hysteresis.
 */
export function mountSettingsShellLayout({
  page,
  shell,
  host,
  win = globalThis.window,
  doc = globalThis.document,
  wideQuery = SETTINGS_WIDE_MEDIA,
} = {}) {
  let fitRaf = 0;
  let pageResizeObserver = null;
  let lastObservedWidth = null;
  let lastShellHeight = null;
  let lastWideMode = null;

  const getStyle = (el) => (el && typeof win?.getComputedStyle === "function" ? win.getComputedStyle(el) : null);
  const raf = (fn) => (typeof win?.requestAnimationFrame === "function" ? win.requestAnimationFrame(fn) : 0);

  function teardown() {
    win?.removeEventListener?.("resize", scheduleFitShell);
    win?.removeEventListener?.("ark:workbench-changed", scheduleFitShell);
    pageResizeObserver?.disconnect();
    pageResizeObserver = null;
  }

  function fitShell() {
    if (!shell?.isConnected) {
      teardown();
      return;
    }
    const pageCss = getStyle(page);
    if (page.clientWidth > 0) lastObservedWidth = Math.round(page.clientWidth);
    const contentWidth = settingsPageContentWidth({
      pageClientWidth: page.clientWidth,
      paddingLeft: parseCssPx(pageCss?.paddingLeft),
      paddingRight: parseCssPx(pageCss?.paddingRight),
      fallbackWidth: host?.clientWidth || win?.innerWidth || 0,
    });
    const wide = shouldUseSettingsPanes({
      wideMediaMatches: Boolean(win?.matchMedia?.(wideQuery)?.matches),
      contentWidth,
    });
    const modeChanged = lastWideMode !== wide;
    lastWideMode = wide;
    page.classList.toggle("settings-panes", wide);
    if (!wide) {
      if (shell.style.height) shell.style.removeProperty("height");
      lastShellHeight = null;
      return;
    }
    const root = doc?.documentElement;
    const rootCss = getStyle(root);
    const bodyCss = getStyle(doc?.body);
    const appCss = getStyle(doc?.getElementById?.("app"));
    const contentCss = getStyle(page.closest?.(".content"));
    const pageBottomCss = modeChanged ? getStyle(page) : pageCss;
    const bottomReserve = readSettingsBottomReserve({
      bodyStatusHeight: bodyCss?.getPropertyValue?.("--wb-status-h"),
      rootStatusHeight: rootCss?.getPropertyValue?.("--wb-status-h"),
      rootBottomHeight: rootCss?.getPropertyValue?.("--wb-bottom-h"),
      appPaddingBottom: appCss?.paddingBottom,
      contentPaddingBottom: contentCss?.paddingBottom,
      pagePaddingBottom: pageBottomCss?.paddingBottom,
    });
    const top = (shell.getBoundingClientRect?.().top || 0) + (root?.scrollTop || 0);
    const nextHeight = computeSettingsShellHeight({
      viewportHeight: win?.innerHeight || 0,
      rootClientHeight: root?.clientHeight || 0,
      shellTop: top,
      bottomReserve,
    });
    const prevHeight = shell.style.height ? parseCssPx(shell.style.height) : lastShellHeight;
    if (shouldApplySettingsShellHeight({ prevHeight, nextHeight, modeChanged })) {
      shell.style.height = `${nextHeight}px`;
      lastShellHeight = nextHeight;
    }
  }

  function scheduleFitShell() {
    if (fitRaf) return;
    fitRaf = raf(() => {
      fitRaf = 0;
      fitShell();
    });
  }

  win?.addEventListener?.("resize", scheduleFitShell);
  win?.addEventListener?.("ark:workbench-changed", scheduleFitShell);
  const RO = win?.ResizeObserver || globalThis.ResizeObserver;
  if (typeof RO === "function") {
    pageResizeObserver = new RO(() => {
      const obs = observeSettingsWidthChange(lastObservedWidth, page.clientWidth);
      lastObservedWidth = obs.nextWidth;
      if (!obs.changed) return;
      scheduleFitShell();
    });
    pageResizeObserver.observe(page);
  }
  raf(fitShell);

  return { fitShell, scheduleFitShell, teardown };
}
