// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom.js";
import { isImeComposing, trackImeComposition } from "./ime-guard.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";

const MAX_ATTACHMENTS = 6;
const MAX_IMAGE_BYTES = 8 * 1024 * 1024;
const MAX_FILE_BYTES = 2 * 1024 * 1024;
const IMAGE_MIME_RE = /^image\/(png|jpe?g|webp|gif)$/i;
const ACCEPT_FILES = "image/png,image/jpeg,image/webp,image/gif,.txt,.md,.markdown,.json,.yaml,.yml,.toml,.csv,.log,.py,.js,.ts,.jsx,.tsx,.go,.rs,.c,.cc,.cpp,.h,.hpp,.java,.sh,.sql,.html,.css,.xml,.pdf";

export function formatAttachmentSize(bytes) {
  const n = Number(bytes) || 0;
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  if (n >= 1024) return `${Math.max(1, Math.round(n / 1024))} KB`;
  return `${n} B`;
}

function readFileAsBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const dataUrl = String(reader.result || "");
      const idx = dataUrl.indexOf(",");
      resolve({ dataUrl, base64: idx >= 0 ? dataUrl.slice(idx + 1) : dataUrl });
    };
    reader.onerror = () => reject(reader.error || new Error("Failed to read file"));
    reader.readAsDataURL(file);
  });
}

/**
 * Renders persisted or pending attachment thumbnails and file chips inside a
 * user message bubble (shared by full Chat tab and Assistant dock).
 */
export function renderAssistantAttachments(attachments = []) {
  if (!Array.isArray(attachments) || !attachments.length) return null;
  const wrap = h("div", { class: "ai-msg-attachments" });
  for (const att of attachments) {
    if (!att || typeof att !== "object") continue;
    const isImg = att.kind === "image" || IMAGE_MIME_RE.test(String(att.mime || ""));
    const src = att.preview_url || att.raw_url || (att.data_base64 && att.mime ? `data:${att.mime};base64,${att.data_base64}` : "");
    if (isImg && src) {
      wrap.appendChild(h("a", {
        class: "ai-msg-img-link",
        href: src,
        target: "_blank",
        rel: "noopener noreferrer",
        title: att.name || t("chat.attachment_image"),
      }, h("img", { class: "ai-msg-img", src, alt: att.name || t("chat.attachment_image"), loading: "lazy" })));
    } else {
      wrap.appendChild(h("span", { class: "ai-msg-file-chip", title: att.name || "" },
        icon(isImg ? "image" : "file", "sm"),
        h("span", { class: "ai-msg-file-name" }, att.name || t("chat.attachment_file")),
        att.size ? h("span", { class: "ai-msg-file-size" }, formatAttachmentSize(att.size)) : null));
    }
  }
  return wrap.childNodes.length ? wrap : null;
}

/**
 * Compact assistant composer used by both the Chat tab and the session dock.
 * The input is one line high by default and grows up to 140px with content.
 * Supports image & file attachments via Ctrl+V paste, drag-and-drop, and the `+`
 * button (T-0406).
 */
export function createAssistantComposer({
  placeholder,
  onSubmit,
  onStop = null,
  onSteer = null,
  model = "",
  onModelClick = null,
  onPlus = null,
  onError = null,
} = {}) {
  let busy = false;
  let stopping = false;
  let attachments = [];
  const basePlaceholder = placeholder;
  const input = h("textarea", {
    class: "ai-composer-input", rows: "1", placeholder: basePlaceholder,
    "aria-label": basePlaceholder,
  });
  const fileInput = h("input", {
    type: "file",
    multiple: true,
    accept: ACCEPT_FILES,
    hidden: true,
    "aria-hidden": "true",
  });
  const tray = h("div", { class: "ai-composer-attachments", hidden: true });

  const renderTray = () => {
    tray.innerHTML = "";
    tray.hidden = attachments.length === 0;
    for (let idx = 0; idx < attachments.length; idx += 1) {
      const att = attachments[idx];
      const removeBtn = h("button", {
        class: "ai-att-remove",
        type: "button",
        title: t("session.images.remove", { name: att.name }),
        "aria-label": t("session.images.remove", { name: att.name }),
        onclick: () => {
          attachments = attachments.filter((_, i) => i !== idx);
          renderTray();
          syncControls();
        },
      }, icon("x", "sm"));
      if (att.kind === "image" && att.preview_url) {
        tray.appendChild(h("div", { class: "ai-att-thumb", title: `${att.name} (${formatAttachmentSize(att.size)})` },
          h("img", { src: att.preview_url, alt: att.name }),
          removeBtn));
      } else {
        tray.appendChild(h("div", { class: "ai-att-chip", title: `${att.name} (${formatAttachmentSize(att.size)})` },
          icon("file", "sm"),
          h("span", { class: "ai-att-name" }, att.name),
          h("span", { class: "ai-att-size" }, formatAttachmentSize(att.size)),
          removeBtn));
      }
    }
  };

  const addFiles = async (fileList) => {
    const files = Array.from(fileList || []).filter(Boolean);
    if (!files.length) return;
    for (const file of files) {
      if (attachments.length >= MAX_ATTACHMENTS) {
        onError?.(t("chat.attachments_too_many", { n: MAX_ATTACHMENTS }));
        break;
      }
      const mime = String(file.type || "").toLowerCase();
      const isImg = IMAGE_MIME_RE.test(mime) || /\.(png|jpe?g|webp|gif)$/i.test(file.name || "");
      const maxBytes = isImg ? MAX_IMAGE_BYTES : MAX_FILE_BYTES;
      if (file.size > maxBytes) {
        onError?.(t("chat.attachment_too_large", { name: file.name || t("chat.attachment_file"), mb: Math.round(maxBytes / (1024 * 1024)) }));
        continue;
      }
      try {
        const { dataUrl, base64 } = await readFileAsBase64(file);
        const name = file.name || (isImg ? `pasted-${Date.now()}.png` : `file-${Date.now()}.txt`);
        attachments.push({
          name,
          mime: mime || (isImg ? "image/png" : "application/octet-stream"),
          kind: isImg ? "image" : "file",
          size: file.size || 0,
          data_base64: base64,
          preview_url: isImg ? dataUrl : "",
          file,
        });
      } catch (err) {
        onError?.(err?.message || t("chat.attachment_read_failed"));
      }
    }
    renderTray();
    syncControls();
    input.focus();
  };

  const sendIcon = icon("send", "sm");
  const stopIcon = icon("stop", "sm");
  let actionMode = "send"; // "send" | "steer" | "stop"
  const setActionIcon = (mode) => {
    if (actionMode === mode) return;
    actionMode = mode;
    clear(send);
    send.appendChild(mode === "stop" ? stopIcon : sendIcon);
  };
  const syncControls = () => {
    const hasText = Boolean(String(input.value || "").trim());
    const hasAtts = attachments.length > 0;
    const hasInput = hasText || hasAtts;
    const canSteer = busy && typeof onSteer === "function";
    const canStop = busy && typeof onStop === "function";
    const canAttach = !busy || (canSteer && !stopping);
    const isStopMode = canStop && !hasInput;
    const isSteerMode = canSteer && hasInput;
    el.setAttribute("aria-busy", String(busy));
    el.classList?.toggle("is-busy", busy);
    input.placeholder = canSteer ? t("chat.steer_placeholder") : basePlaceholder;
    if (isStopMode) {
      setActionIcon("stop");
      send.disabled = stopping;
      const stopLabel = stopping ? t("chat.stopping") : t("chat.stop");
      send.title = stopLabel;
      send.setAttribute("aria-label", stopLabel);
      send.classList?.add("is-stop");
      send.classList?.remove("is-steer");
    } else if (isSteerMode) {
      setActionIcon("steer");
      send.disabled = stopping;
      const steerLabel = t("chat.steer_send");
      send.title = steerLabel;
      send.setAttribute("aria-label", steerLabel);
      send.classList?.remove("is-stop");
      send.classList?.add("is-steer");
    } else {
      setActionIcon("send");
      send.disabled = busy ? true : !hasInput;
      const sendLabel = t("chat.send");
      send.title = sendLabel;
      send.setAttribute("aria-label", sendLabel);
      send.classList?.remove("is-stop", "is-steer");
    }
    plus.disabled = !canAttach;
    modelBtn.disabled = busy;
  };
  const resize = () => {
    input.style.height = "auto";
    input.style.height = `${Math.min(140, Math.max(30, input.scrollHeight))}px`;
    syncControls();
  };
  const triggerSubmit = ({ fromKey = false } = {}) => {
    const hasInput = Boolean(String(input.value || "").trim()) || attachments.length > 0;
    if (busy) {
      if (hasInput && typeof onSteer === "function" && !stopping) {
        onSteer();
      } else if (!fromKey && !hasInput && typeof onStop === "function" && !stopping) {
        onStop();
      }
      return;
    }
    if (!hasInput) return;
    onSubmit?.();
  };
  const send = h("button", {
    class: "ai-composer-send", type: "button", title: t("chat.send"),
    "aria-label": t("chat.send"), onclick: () => triggerSubmit({ fromKey: false }),
  }, sendIcon);
  const plus = h("button", {
    class: "ai-composer-plus", type: "button", title: t("composer.add_attachment"),
    "aria-label": t("composer.add_attachment"),
    onclick: () => {
      if (typeof onPlus === "function") onPlus();
      else fileInput.click();
    },
  }, icon("plus", "sm"));
  const access = h("button", {
    class: "ai-composer-access", type: "button",
    title: `${t("composer.access_title")}: ${t("composer.full_access")}`,
    "aria-label": t("composer.full_access"),
  }, icon("alert", "sm"), h("span", { class: "ai-composer-access-label" }, t("composer.full_access")));
  const modelLabel = h("span", { class: "ai-composer-model-label" }, model || t("chat.configure_api_short"));
  const modelBtn = h("button", {
    class: "ai-composer-model", type: "button",
    title: model ? `${t("composer.model_title")}: ${model}` : t("chat.configure_api_cta"),
    onclick: () => onModelClick?.(),
  }, modelLabel, icon("chevron", "sm"));
  const el = h("div", { class: "ai-composer" },
    fileInput,
    tray,
    input,
    h("div", { class: "ai-composer-bar" },
      plus, access,
      h("span", { class: "spacer" }),
      modelBtn, send));

  fileInput.addEventListener("change", () => {
    if (fileInput.files?.length) addFiles(fileInput.files);
    fileInput.value = "";
  });

  const allowDropOrPaste = () => !busy || (typeof onSteer === "function" && !stopping);
  let dragDepth = 0;
  el.addEventListener("dragenter", (event) => {
    if (!allowDropOrPaste() || !event.dataTransfer?.types?.includes("Files")) return;
    event.preventDefault();
    dragDepth += 1;
    el.classList.add("is-dragover");
  });
  el.addEventListener("dragover", (event) => {
    if (!allowDropOrPaste() || !event.dataTransfer?.types?.includes("Files")) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "copy";
  });
  el.addEventListener("dragleave", () => {
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) el.classList.remove("is-dragover");
  });
  el.addEventListener("drop", (event) => {
    dragDepth = 0;
    el.classList.remove("is-dragover");
    if (!allowDropOrPaste()) return;
    const files = event.dataTransfer?.files;
    if (files?.length) {
      event.preventDefault();
      addFiles(files);
    }
  });

  const imeState = trackImeComposition(input);
  input.addEventListener("input", resize);
  input.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && !event.shiftKey && !isImeComposing(event, imeState)) {
      const hasInput = Boolean(String(input.value || "").trim()) || attachments.length > 0;
      if (busy && !(typeof onSteer === "function" && hasInput && !stopping)) return;
      event.preventDefault();
      triggerSubmit({ fromKey: true });
    }
  });
  // Intercept pasted files/images (T-0406 / T-0415 steer attachments) as well as graph node references.
  input.addEventListener("paste", (event) => {
    const items = Array.from(event.clipboardData?.items || []);
    const pastedFiles = items
      .filter((it) => it.kind === "file")
      .map((it) => it.getAsFile())
      .filter(Boolean);
    if (pastedFiles.length && allowDropOrPaste()) {
      event.preventDefault();
      addFiles(pastedFiles);
      return;
    }
    const html = event.clipboardData?.getData("text/html") || "";
    const match = html.match(/data-ark-node-refs="([^"]+)"/);
    if (!match) return;
    let refs = [];
    try {
      const payload = JSON.parse(decodeURIComponent(match[1]));
      refs = (payload.items || []).filter((item) => item && item.uid);
    } catch { return; }
    if (!refs.length) return;
    event.preventDefault();
    const lines = refs.map((item) => `- ${item.uid}${item.type ? ` (${item.type})` : ""}${item.title ? ` — ${item.title}` : ""}`);
    const block = `Referenced ARK nodes:\n${lines.join("\n")}\n\n`; // i18n-ignore: message text sent to the assistant
    const start = input.selectionStart ?? input.value.length;
    const end = input.selectionEnd ?? start;
    const prefix = start > 0 && !input.value.slice(0, start).endsWith("\n") ? "\n" : "";
    input.setRangeText(prefix + block, start, end, "end");
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.focus();
  });
  const setBusy = (value) => {
    busy = Boolean(value);
    if (!busy) stopping = false;
    syncControls();
  };
  const setStopping = (value) => {
    stopping = Boolean(value);
    syncControls();
  };
  const setModel = (label, { unconfigured = false } = {}) => {
    const text = String(label || "").trim() || t("chat.configure_api_short");
    modelLabel.textContent = text;
    modelBtn.title = unconfigured ? t("chat.configure_api_cta") : `${t("composer.model_title")}: ${text}`;
    modelBtn.classList?.toggle("is-unconfigured", Boolean(unconfigured));
  };
  syncControls();
  return {
    el, input, send, stopBtn: send, setBusy, setStopping, setModel,
    resize,
    addFiles,
    getAttachments() { return attachments.slice(); },
    takeAttachments() {
      const taken = attachments.slice();
      attachments = [];
      renderTray();
      syncControls();
      return taken;
    },
    setAttachments(list = []) {
      attachments = Array.isArray(list) ? list.slice(0, MAX_ATTACHMENTS) : [];
      renderTray();
      syncControls();
    },
    clear() {
      input.value = "";
      attachments = [];
      renderTray();
      resize();
    },
    focus() { input.focus(); },
  };
}
