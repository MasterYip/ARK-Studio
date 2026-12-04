// #/myboard: the person's board across projects (board-ui.js globalBoard).
// Reached from the project picker and the top bar; it does not depend on
// the open project, and its actions never switch it.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { globalBoard } from "../board-ui.js";
import { getCurveWindow, PULSE_WINDOW_CHANGED } from "../home-widgets.js";
import { isSimpleMode } from "../ui-mode.js";
import { renderSimpleHome } from "./simple-home.js";

let timer = 0;

export function renderMyBoard(host, ctx) {
  clear(host);
  clearInterval(timer);
  const head = h("div", { class: "page-head" },
    h("div", null,
      h("div", { class: "eyebrow" }, t("mb.global_eyebrow")),
      h("h1", { class: "page-title" }, t("mb.global_title")),
      h("p", { class: "page-sub" }, t("mb.global_sub"))));
  if (isSimpleMode(ctx.S?.session?.user)) {
    const simplePage = renderSimpleHome(ctx, null, { scope: "all", banners: [head], renderLinesView: () => globalBoard(ctx) });
    simplePage.classList.add("myboard-page");
    host.appendChild(simplePage);
    timer = setInterval(() => {
      if (!simplePage.isConnected) { clearInterval(timer); return; }
      if (!document.hidden) simplePage.reload?.(false);
    }, 30000);
    return;
  }
  const page = h("div", { class: "page myboard-page", dataset: { pulseWindow: getCurveWindow() } });
  const syncMode = (mode) => {
    page.classList.toggle("is-unified", mode === "unified");
  };
  const board = globalBoard(ctx, { onModeChange: syncMode });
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
    if (!document.hidden) board.reload(false);
  }, 30000);
}
