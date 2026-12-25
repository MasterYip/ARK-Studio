// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// #/myboard: the person's board across projects (board-ui.js globalBoard).
// Reached from the project picker and the top bar; it does not depend on
// the open project, and its actions never switch it.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { globalBoard } from "../board-ui.js";
import { getCurveWindow, PULSE_WINDOW_CHANGED } from "../home-widgets.js";
import { homeLayoutFor, saveHomeFeedLayout } from "../profile.js";
import { layoutFeed } from "../home-layout-model.js";
import { isSimpleMode } from "../ui-mode.js";
import { renderSimpleHome } from "./simple-home.js";

let timer = 0;

export function renderMyBoard(host, ctx) {
  clear(host);
  clearInterval(timer);
  const simple = isSimpleMode(ctx.S?.session?.user);
  if (simple) {
    const page = h("div", { class: "page home-page ov-page myboard-page is-unified", "data-ui-target": "view.myboard", dataset: { pulseWindow: getCurveWindow() } });
    const layout = homeLayoutFor();
    const board = globalBoard(ctx, {
      simpleMode: true,
      createSimpleFeed: ({ renderLinesView }) => renderSimpleHome(ctx, null, {
        scope: "all",
        externalBoard: true,
        defaultLayout: layoutFeed(layout, "simple"),
        onLayoutChange: (mode) => { saveHomeFeedLayout(mode, "simple").catch(() => {}); },
        renderLinesView,
      }),
    });
    page.append(board);
    host.appendChild(page);
    const onWindowChange = (e) => {
      if (!page.isConnected) {
        window.removeEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
        return;
      }
      page.dataset.pulseWindow = e?.detail?.window || getCurveWindow();
    };
    window.addEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
    timer = setInterval(() => {
      if (!board.isConnected) {
        clearInterval(timer);
        window.removeEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
        return;
      }
      if (!document.hidden) board.reload(false, "", { remote: true });
    }, 30000);
    return;
  }
  const head = h("div", { class: "page-head", "data-ui-target": "view.myboard" },
    h("div", null,
      h("div", { class: "eyebrow" }, t("mb.global_eyebrow")),
      h("h1", { class: "page-title" }, t("mb.global_title")),
      h("p", { class: "page-sub" }, t("mb.global_sub"))));
  const page = h("div", { class: "page myboard-page", dataset: { pulseWindow: getCurveWindow() } });
  const syncMode = (mode) => {
    const unified = mode === "unified";
    page.classList.toggle("is-unified", unified);
    page.classList.toggle("ov-page", unified);
  };
  const board = globalBoard(ctx, {
    onModeChange: syncMode,
    createSimpleFeed: ({ renderLinesView, topBarSlot = null, defaultLayout, onLayoutChange }) => renderSimpleHome(ctx, null, {
      scope: "all",
      externalBoard: true,
      embedded: true,
      topBarSlot,
      defaultLayout: defaultLayout ?? layoutFeed(homeLayoutFor(), "full"),
      layoutStorageKey: "ark.fullFeed.layout.v1",
      showAskAssistant: false,
      renderLinesView,
      onLayoutChange: (mode) => {
        if (onLayoutChange) onLayoutChange(mode);
        else saveHomeFeedLayout(mode, "full").catch(() => {});
      },
    }),
  });
  syncMode(board.dataset.viewMode);
  page.append(head, board);
  host.appendChild(page);
  const onWindowChange = (e) => {
    if (!page.isConnected) {
      window.removeEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
      return;
    }
    page.dataset.pulseWindow = e?.detail?.window || getCurveWindow();
  };
  window.addEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
  // Fresh every 30 s while shown.
  timer = setInterval(() => {
    if (!board.isConnected) {
      clearInterval(timer);
      window.removeEventListener(PULSE_WINDOW_CHANGED, onWindowChange);
      return;
    }
    if (!document.hidden) board.reload(false, "", { remote: true });
  }, 30000);
}
