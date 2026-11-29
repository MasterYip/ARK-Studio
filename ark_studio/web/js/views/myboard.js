// #/myboard: the person's board across projects (board-ui.js globalBoard).
// Reached from the project picker and the top bar; it does not depend on
// the open project, and its actions never switch it.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { globalBoard } from "../board-ui.js";

let timer = 0;

export function renderMyBoard(host, ctx) {
  clear(host);
  clearInterval(timer);
  const board = globalBoard(ctx);
  host.appendChild(h("div", { class: "page myboard-page" },
    h("div", { class: "page-head" },
      h("div", null,
        h("div", { class: "eyebrow" }, t("mb.global_eyebrow")),
        h("h1", { class: "page-title" }, t("mb.global_title")),
        h("p", { class: "page-sub" }, t("mb.global_sub")))),
    board));
  // Fresh every 30 s while shown.
  timer = setInterval(() => {
    if (!board.isConnected) { clearInterval(timer); return; }
    if (!document.hidden) board.reload(false);
  }, 30000);
}
