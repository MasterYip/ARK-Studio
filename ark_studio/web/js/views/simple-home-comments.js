// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Comment-count button sync shared by Simple Home cards (T-0542 / AUD-18).
import { h } from "../dom.js";
import { t } from "../i18n.js";

/**
 * Sync one card's real comment-count button after a comment is added or removed.
 * Only `[data-sf-action="open-comments"]` is a count/action button; the inline
 * composer's `[data-sf-action="comment"]` button has its own label and must be
 * left alone.  Returns true when the card had a comment-count button.
 */
export function updateCardCommentButtonInCard(cardEl, cnt) {
  const btn = cardEl?.querySelector?.('[data-sf-action="open-comments"]');
  if (!btn) return false;
  const nextTitle = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("simple_feed.modal.tab_comments");
  if (btn.classList.contains("sf-meta-link-btn")) {
    const lbl = btn.querySelector(".sf-meta-link-lbl, .sf-btn-lbl");
    if (lbl) lbl.textContent = nextTitle;
    btn.title = nextTitle;
    btn.setAttribute("aria-label", nextTitle);
    return true;
  }
  btn.classList.toggle("is-empty", cnt <= 0);
  btn.title = nextTitle;
  btn.setAttribute("aria-label", nextTitle);
  let cntEl = btn.querySelector(".sf-util-cnt");
  if (cnt > 0) {
    if (!cntEl) {
      cntEl = h("span", { class: "sf-util-cnt" });
      btn.appendChild(cntEl);
    }
    cntEl.textContent = String(cnt);
  } else {
    cntEl?.remove();
  }
  return true;
}
