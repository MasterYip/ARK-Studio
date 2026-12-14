// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import {
  SETTINGS_MIN_PANES_WIDTH,
  SETTINGS_MIN_SHELL_HEIGHT,
  SETTINGS_HEIGHT_HYSTERESIS_PX,
  parseCssPx,
  settingsPageContentWidth,
  shouldUseSettingsPanes,
  readSettingsBottomReserve,
  computeSettingsShellHeight,
  shouldApplySettingsShellHeight,
  observeSettingsWidthChange,
  mountSettingsShellLayout,
} from "../../ark_studio/web/js/views/settings-layout-model.js";

test("readSettingsBottomReserve reads --wb-status-h from body.wb-on and avoids double-counting", () => {
  // :root declares --wb-status-h: 0px while body.wb-on overrides it to 24px.
  const reserveWb = readSettingsBottomReserve({
    bodyStatusHeight: "24px",
    rootStatusHeight: "0px",
    rootBottomHeight: "0px",
    appPaddingBottom: "24px",
    contentPaddingBottom: "0px",
    pagePaddingBottom: "0px",
  });
  assert.equal(reserveWb, 24);

  // When body.wb-on has --wb-status-h: 24px and workbench bottom panel is open (180px).
  const reserveWithBottom = readSettingsBottomReserve({
    bodyStatusHeight: "24px",
    rootStatusHeight: "0px",
    rootBottomHeight: "180px",
    appPaddingBottom: "24px",
    contentPaddingBottom: "180px",
    pagePaddingBottom: "0px",
  });
  assert.equal(reserveWithBottom, 204);

  // Single-pass shell height leaves exact bottom room + 8px margin with zero overflow.
  const height = computeSettingsShellHeight({
    viewportHeight: 900,
    rootClientHeight: 900,
    shellTop: 66,
    bottomReserve: reserveWb,
  });
  assert.equal(height, 802);
  assert.ok(66 + height + reserveWb <= 900, "single-pass height must not overflow viewport");

  // Falls back to rootStatusHeight if bodyStatusHeight is 0/empty, and respects extra #app padding.
  assert.equal(readSettingsBottomReserve({
    bodyStatusHeight: "",
    rootStatusHeight: "20px",
    appPaddingBottom: "32px",
    contentPaddingBottom: "12px",
  }), 44);
});

test("computeSettingsShellHeight enforces minimum height and uses smaller of innerHeight/clientHeight", () => {
  // Fractional DPR 1px discrepancy between window.innerHeight and root.clientHeight.
  const h = computeSettingsShellHeight({
    viewportHeight: 721,
    rootClientHeight: 720,
    shellTop: 66.4,
    bottomReserve: 24,
  });
  assert.equal(h, Math.floor(720 - 66.4 - 24 - 8));

  // Very short viewport clamps to SETTINGS_MIN_SHELL_HEIGHT.
  const clamped = computeSettingsShellHeight({
    viewportHeight: 350,
    rootClientHeight: 350,
    shellTop: 100,
    bottomReserve: 24,
  });
  assert.equal(clamped, SETTINGS_MIN_SHELL_HEIGHT);
});

test("shouldApplySettingsShellHeight suppresses +/-1px subpixel jitter while allowing >=2px changes", () => {
  assert.equal(SETTINGS_HEIGHT_HYSTERESIS_PX, 2);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: null, nextHeight: 620 }), true);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 620 }), false);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 621 }), false);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 619 }), false);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 622 }), true);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 618 }), true);
  assert.equal(shouldApplySettingsShellHeight({ prevHeight: 620, nextHeight: 621, modeChanged: true }), true);
});

test("content-box width aligns JS threshold with @container settings-page (max-width: 639px)", () => {
  // .page has 20px left + 20px right padding = 40px.
  // In the old code, clientWidth 640..679 entered wide mode while @container saw 600..639px.
  for (const clientWidth of [640, 650, 660, 678, 679]) {
    const contentWidth = settingsPageContentWidth({
      pageClientWidth: clientWidth,
      paddingLeft: 20,
      paddingRight: 20,
      fallbackWidth: 1200,
    });
    assert.ok(contentWidth < SETTINGS_MIN_PANES_WIDTH, `clientWidth=${clientWidth} -> contentWidth=${contentWidth}`);
    assert.equal(shouldUseSettingsPanes({ wideMediaMatches: true, contentWidth }), false);
  }
  // At clientWidth 680 with 20px padding each side, content-box is 640px -> both JS and CSS agree on wide.
  const exactWide = settingsPageContentWidth({
    pageClientWidth: 680,
    paddingLeft: 20,
    paddingRight: 20,
  });
  assert.equal(exactWide, 640);
  assert.equal(shouldUseSettingsPanes({ wideMediaMatches: true, contentWidth: exactWide }), true);
  assert.equal(shouldUseSettingsPanes({ wideMediaMatches: false, contentWidth: exactWide }), false);
  assert.equal(parseCssPx("24px"), 24);
  assert.equal(parseCssPx("0px"), 0);
  assert.equal(parseCssPx("auto"), 0);
});

test("observeSettingsWidthChange ignores height-only mutations when width is unchanged", () => {
  const first = observeSettingsWidthChange(null, 1000);
  assert.deepEqual(first, { changed: true, nextWidth: 1000 });

  const same = observeSettingsWidthChange(first.nextWidth, 1000);
  assert.deepEqual(same, { changed: false, nextWidth: 1000 });

  const subpixelSame = observeSettingsWidthChange(first.nextWidth, 1000.4);
  assert.deepEqual(subpixelSame, { changed: false, nextWidth: 1000 });

  const resized = observeSettingsWidthChange(first.nextWidth, 820);
  assert.deepEqual(resized, { changed: true, nextWidth: 820 });
});

test("mountSettingsShellLayout writes height once, ignores height-only RO callbacks, and tears down cleanly", () => {
  const listeners = new Map();
  let roCallback = null;
  let roDisconnected = false;
  const rafQueue = [];
  let nextRafId = 1;

  class MockResizeObserver {
    constructor(cb) { roCallback = cb; }
    observe() {}
    disconnect() { roDisconnected = true; }
  }

  const heightWrites = [];
  let shellHeight = "";
  const classes = new Set();
  const page = {
    clientWidth: 1040,
    classList: {
      toggle(name, force) {
        if (force) classes.add(name);
        else classes.delete(name);
      },
      contains(name) { return classes.has(name); },
    },
    closest(sel) { return sel === ".content" ? contentEl : null; },
  };
  const contentEl = { __id: "content" };
  const appEl = { __id: "app" };
  let shellTop = 66.25;
  const shell = {
    isConnected: true,
    getBoundingClientRect: () => ({ top: shellTop }),
    style: {
      get height() { return shellHeight; },
      set height(v) { shellHeight = v; heightWrites.push(v); },
      removeProperty(prop) {
        if (prop === "height") { shellHeight = ""; heightWrites.push(""); }
      },
    },
  };
  const root = { scrollTop: 0, clientHeight: 900 };
  const body = { __id: "body" };
  const styles = new Map([
    [page, { paddingLeft: "20px", paddingRight: "20px", get paddingBottom() { return classes.has("settings-panes") ? "0px" : "40px"; } }],
    [root, { getPropertyValue: (k) => (k === "--wb-status-h" ? "0px" : k === "--wb-bottom-h" ? "0px" : "") }],
    [body, { getPropertyValue: (k) => (k === "--wb-status-h" ? "24px" : "") }],
    [appEl, { paddingBottom: "24px" }],
    [contentEl, { paddingBottom: "0px" }],
  ]);

  let viewportHeight = 900;
  let wideMatches = true;
  const win = {
    get innerHeight() { return viewportHeight; },
    innerWidth: 1440,
    ResizeObserver: MockResizeObserver,
    matchMedia: () => ({ matches: wideMatches }),
    getComputedStyle: (el) => styles.get(el) || { getPropertyValue: () => "" },
    addEventListener(type, fn) { listeners.set(type, fn); },
    removeEventListener(type, fn) { if (listeners.get(type) === fn) listeners.delete(type); },
    requestAnimationFrame(fn) {
      const id = nextRafId++;
      rafQueue.push(fn);
      return id;
    },
  };
  const doc = {
    documentElement: root,
    body,
    getElementById: (id) => (id === "app" ? appEl : null),
  };

  const flushRaf = () => {
    while (rafQueue.length) {
      const fn = rafQueue.shift();
      fn();
    }
  };

  const ctrl = mountSettingsShellLayout({ page, shell, host: { clientWidth: 1040 }, win, doc });
  ctrl.fitShell();
  assert.equal(classes.has("settings-panes"), true);
  assert.deepEqual(heightWrites, ["801px"], "single-pass height write (900 - 66.25 - 24 - 8 = 801.75 -> 801)");

  // Initial rAF runs: height unchanged -> zero extra write.
  flushRaf();
  assert.equal(heightWrites.length, 1);

  // Height-only ResizeObserver firing (clientWidth still 1040): must NOT even queue rAF.
  roCallback();
  assert.equal(rafQueue.length, 0);

  // Subpixel +/-1px jitter on shellTop (e.g. 125%/150%/175% DPR): suppressed by hysteresis.
  shellTop = 65.5; // floor(900 - 65.5 - 24 - 8) = 802 (+1px delta)
  listeners.get("resize")();
  flushRaf();
  assert.equal(heightWrites.length, 1, "+1px fractional DPR jitter must not write shell.style.height");

  shellTop = 67.2; // floor(900 - 67.2 - 24 - 8) = 800 (-1px delta)
  listeners.get("resize")();
  flushRaf();
  assert.equal(heightWrites.length, 1, "-1px fractional DPR jitter must not write shell.style.height");

  // Genuine viewport height resize (>=2px delta) DOES update height.
  viewportHeight = 840;
  root.clientHeight = 840;
  shellTop = 66;
  listeners.get("resize")();
  flushRaf();
  assert.deepEqual(heightWrites, ["801px", "742px"]);

  // Narrowing page into former fight zone (660px border-box -> 620px content-box) exits panes cleanly.
  page.clientWidth = 660;
  roCallback();
  assert.equal(rafQueue.length, 1);
  flushRaf();
  assert.equal(classes.has("settings-panes"), false);
  assert.equal(shell.style.height, "");

  // Disconnecting shell cleans up ResizeObserver and window listeners.
  shell.isConnected = false;
  listeners.get("ark:workbench-changed")();
  flushRaf();
  assert.equal(roDisconnected, true);
  assert.equal(listeners.size, 0);
});
