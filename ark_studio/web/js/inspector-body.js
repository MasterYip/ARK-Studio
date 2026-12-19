// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Read-mode node body rendering (rich text, fold toggle, media lightbox)
// shared by the inspector; kept separate so inspector.js stays under the
// architecture ratchet ceiling.
import { h, richText } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openImageLightbox } from "./image-viewer.js";
import { attachImageContextMenu } from "./image-copy.js";
import { openModal } from "./components.js";
import { mediaKinds } from "./node-model.js";
import { reuseMedia } from "./media-keep.js";
import { buildDecisionQuickCapsules } from "./concept-help.js";

export function collapsibleReadBodySection(unit, keptMedia = null) {
  const FOLD_THRESHOLD_PX = 460;
  const bodyEl = h("div", { class: "read-body" }, inspectorRichBody(unit, keptMedia));
  let userToggled = false;
  let folded = false;
  const headToggle = h("button", {
    class: "link read-body-head-toggle",
    type: "button",
    hidden: true,
    onclick: () => setFolded(!folded, true),
  });
  const footToggle = h("button", {
    class: "btn sm ghost read-body-toggle",
    type: "button",
    hidden: true,
    "data-read-body-toggle": "1",
    onclick: () => setFolded(!folded, true),
  });

  const syncLabels = () => {
    bodyEl.classList.toggle("is-folded", folded);
    footToggle.setAttribute("aria-expanded", folded ? "false" : "true");
    footToggle.replaceChildren(
      icon("chevron", "sm"),
      h("span", null, t(folded ? "inspector.body_expand" : "inspector.body_collapse")),
    );
    headToggle.textContent = t(folded ? "inspector.body_expand" : "inspector.body_collapse");
  };

  const setFolded = (next, byUser = false) => {
    if (byUser) userToggled = true;
    folded = Boolean(next);
    syncLabels();
  };

  const measure = () => {
    if (!bodyEl.isConnected) return;
    const prevFolded = bodyEl.classList.contains("is-folded");
    if (prevFolded) bodyEl.classList.remove("is-folded");
    const fullHeight = bodyEl.scrollHeight;
    if (prevFolded) bodyEl.classList.add("is-folded");
    const longBody = fullHeight > FOLD_THRESHOLD_PX;
    headToggle.hidden = !longBody;
    footToggle.hidden = !longBody;
    if (userToggled) {
      syncLabels();
      return;
    }
    if (longBody && !folded) {
      folded = true;
      syncLabels();
    }
  };

  // Expose auto-expand hook for anchor jumps (comment-reveal.js expandAround).
  bodyEl.expandFoldedBody = () => setFolded(false, true);
  requestAnimationFrame(measure);
  setTimeout(measure, 180);

  const quickCapsules = unit?.type === "decision" && unit?.status === "open"
    ? h("div", { class: "inspector-decision-capsules" }, buildDecisionQuickCapsules(unit))
    : null;
  return h("section", { class: "read-section read-body-section" },
    h("div", { class: "read-section-head" },
      h("h4", null, t("inspector.body")),
      headToggle),
    quickCapsules,
    h("div", { class: "read-body-frame" }, bodyEl, footToggle));
}

export function inspectorRichBody(unit, keptMedia = null) {
  const content = richText(unit.body, { mediaKinds: mediaKinds(unit.media) });
  for (const fresh of content.querySelectorAll("img.rich-img, video.rich-video, audio.rich-audio")) {
    // A player of the previous render with the same address keeps playing.
    const media = fresh.tagName === "IMG" ? fresh : reuseMedia(keptMedia, fresh);
    const label = media.alt || media.title || unit.title;
    const image = media.tagName === "IMG";
    const wrap = h("span", { class: `inspector-body-media kind-${media.tagName.toLowerCase()}` });
    const open = () => {
      const src = media.currentSrc || media.src;
      if (image) {
        openImageLightbox({ src, alt: media.alt, title: label });
        return;
      }
      const playing = !media.paused;
      const position = media.currentTime;
      media.pause();
      const player = h(media.tagName.toLowerCase(), {
        class: "inspector-media-player", src, controls: true, playsinline: true, preload: "metadata",
      });
      player.volume = media.volume;
      player.muted = media.muted;
      player.playbackRate = media.playbackRate;
      const ready = () => {
        player.currentTime = position;
        if (playing) player.play().catch(() => {});
      };
      player.addEventListener("loadedmetadata", ready, { once: true });
      const preview = openModal({
        title: label, wide: true, body: player,
        onClose: () => {
          if (player.readyState >= 1) media.currentTime = player.currentTime;
          media.volume = player.volume;
          media.muted = player.muted;
          media.playbackRate = player.playbackRate;
          player.pause();
          player.removeEventListener("loadedmetadata", ready);
          player.removeAttribute("src");
          player.load();
          trigger.focus({ preventScroll: true });
        },
      });
      preview.modal.classList.add("media-preview-dialog", "inspector-media-dialog");
      preview.modal.setAttribute("role", "dialog");
      preview.modal.setAttribute("aria-modal", "true");
      preview.modal.setAttribute("aria-label", label);
      preview.backdrop.classList.add("media-preview-backdrop");
      preview.modal.querySelector(".modal-head button")?.focus({ preventScroll: true });
    };
    const title = t(image ? "viewer.open" : "inspector.expand_media");
    const trigger = h("button", {
      class: image ? "inspector-media-image" : "icon-btn inspector-media-expand", type: "button",
      title, "aria-label": `${title}: ${label}`, onclick: open,
    }, image ? null : icon("maximize", "sm"));
    fresh.replaceWith(wrap);
    if (image) {
      trigger.appendChild(media);
      wrap.appendChild(trigger);
      attachImageContextMenu(trigger, () => ({ src: media.currentSrc || media.src, kind: "image", caption: media.alt }));
    }
    else wrap.append(media, trigger);
  }
  return content;
}

