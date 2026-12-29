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
    btn.classList.toggle("is-empty", cnt <= 0);
    let lbl = btn.querySelector(".sf-meta-link-lbl, .sf-btn-lbl");
    if (cnt > 0) {
      if (!lbl) {
        lbl = h("span", { class: "sf-meta-link-lbl" });
        btn.appendChild(lbl);
      }
      lbl.textContent = nextTitle;
    } else {
      lbl?.remove();
    }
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

/** Resolves a bookmarkable unit UID (`members[0].uid` fallback for `review_group` cards per T-0997/T-1077). */
export function resolveCardStarTarget(item) {
  if (item?.unitUid && !/^RG-\d+$/.test(item.unitUid)) {
    return { uid: item.unitUid, initialTags: item.tags || [], isPrimary: true };
  }
  if (item?.targetKind === "review_group") {
    const m0 = (Array.isArray(item?.members) && item.members[0])
      || (Array.isArray(item?.rawItem?.members) && item.rawItem.members[0])
      || null;
    const mUid = String(m0?.uid || "").trim();
    if (mUid && !/^RG-\d+$/.test(mUid)) {
      return { uid: mUid, initialTags: Array.isArray(m0?.tags) ? m0.tags : [], isPrimary: false };
    }
  }
  return null;
}

/** Deterministic signature for comment list changes (new replies, edits, resolved flips). */
export function commentsSignature(comments) {
  if (!Array.isArray(comments) || !comments.length) return "0";
  return comments.map((c) => [
    c?.id ?? "",
    c?.reply_to ?? "",
    c?.kind ?? "",
    c?.resolved || c?.resolved_at ? 1 : 0,
    c?.resolved_at ?? "",
    c?.body ?? "",
  ].join("\x1f")).join("\x1e");
}

function isTypingInModal(modalEl, activeEl) {
  if (!modalEl || !activeEl) return false;
  if (!modalEl.contains?.(activeEl)) return false;
  const tag = String(activeEl.tagName || "").toUpperCase();
  return tag === "TEXTAREA" || tag === "INPUT";
}

/**
 * Reconciles a background-revalidated unit into an open Simple Home comments/attachments
 * modal without discarding active typing or overwriting newer local writes (T-1045).
 */
export function applyRevalidatedUnit({
  prevUnit = null,
  freshUnit = null,
  isClosed = false,
  staleWrite = false,
  modalEl = null,
  activeEl = null,
  onSync = null,
  onRerender = null,
} = {}) {
  if (isClosed || staleWrite || !freshUnit) return false;
  const commentsChanged = !prevUnit
    || commentsSignature(prevUnit.comments) !== commentsSignature(freshUnit.comments);
  const mediaChanged = !prevUnit
    || (Array.isArray(prevUnit.media) ? prevUnit.media.length : 0)
      !== (Array.isArray(freshUnit.media) ? freshUnit.media.length : 0);
  onSync?.(freshUnit);
  if (!prevUnit || ((commentsChanged || mediaChanged) && !isTypingInModal(modalEl, activeEl))) {
    onRerender?.(freshUnit);
    return true;
  }
  return false;
}
