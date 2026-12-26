// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Robust PDF lightbox stage & HEAD Content-Type sniffing helpers (T-0993).
// Extracted from image-viewer.js to keep the viewer module compact.
import { h } from "./dom-core.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { saveDownload, saveDownloadAs } from "./download-link.js";
import { openImageInNewTab } from "./image-copy.js";

const PDF_LARGE_BYTES = 20 * 1024 * 1024;
const RAW_MEDIA_PATH_RE = /\/api\/(?:[^?#]*\/)?media\/(?:project\/)?\d+\/raw$/i;

function formatPdfSize(bytes) {
  const n = Number(bytes) || 0;
  if (n <= 0) return "";
  if (n < 1024) return `${n} B`; // i18n-ignore: byte size unit
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`; // i18n-ignore: byte size unit
  return `${(n / (1024 * 1024)).toFixed(1)} MB`; // i18n-ignore: byte size unit
}

function resolveUrl(src) {
  const raw = String(src || "").trim();
  if (!raw) return null;
  try {
    const base = (typeof document !== "undefined" && document.baseURI)
      || (typeof location !== "undefined" && location.href)
      || "http://localhost/";
    return new URL(raw, base);
  } catch {
    return null;
  }
}

function currentOrigin() {
  try {
    if (typeof location !== "undefined" && location.origin && location.origin !== "null") return location.origin;
    if (typeof document !== "undefined" && document.baseURI) return new URL(document.baseURI).origin;
  } catch { /* ignore */ }
  return "";
}

export function isSameOriginRawMediaUrl(src) {
  const parsed = resolveUrl(src);
  if (!parsed) return false;
  const origin = currentOrigin();
  if (origin && parsed.origin !== origin) return false;
  return RAW_MEDIA_PATH_RE.test(parsed.pathname);
}

/**
 * Probes a same-origin URL via HEAD to detect `application/pdf` when the
 * caller had no filename/extension (e.g. bare `media:N` or `/api/media/N/raw`).
 */
export function probePdfHead({ src, isStale, setAbort, onPdf, onNotPdf } = {}) {
  const resolved = resolveUrl(src);
  const origin = currentOrigin();
  if (!resolved || typeof fetch !== "function" || (origin && resolved.origin !== origin)) {
    onNotPdf?.();
    return;
  }
  const controller = typeof AbortController === "function" ? new AbortController() : null;
  setAbort?.(controller);
  fetch(resolved.href, { method: "HEAD", credentials: "same-origin", signal: controller?.signal })
    .then((res) => {
      if (isStale?.()) return;
      setAbort?.(null);
      const ctype = String(res?.headers?.get?.("content-type") || "").toLowerCase();
      if (res?.ok && ctype.includes("application/pdf")) {
        onPdf?.(res);
        return;
      }
      onNotPdf?.();
    })
    .catch(() => {
      if (isStale?.()) return;
      setAbort?.(null);
      onNotPdf?.();
    });
}

/**
 * Renders a PDF inside the shared media lightbox stage with:
 * - cross-origin / engine-unsupported / Android native bridge fallback cards,
 * - abortable same-origin HEAD pre-check (HTTP error, attachment, Content-Length),
 * - full-bleed `.iv-pdf-stage` (`iframe.iv-pdf` + compact `.iv-pdf-bar`).
 */
export function renderPdfLightboxStage({
  stage,
  src,
  label,
  filename,
  isStale,
  setAbort,
  onOpenTab,
  prefetchedHead = null,
} = {}) {
  const openTab = (href) => {
    if (onOpenTab) { onOpenTab(href); return; }
    openImageInNewTab(href);
  };
  const resolved = resolveUrl(src);
  const openHref = resolved ? resolved.href : src;
  const androidBridge = typeof window !== "undefined" && typeof window.ARKAndroidPdf?.open === "function"
    ? window.ARKAndroidPdf : null;

  const renderFallback = (hint) => {
    stage.dataset.kind = "file";
    stage.replaceChildren(
      h("div", { class: "iv-file iv-pdf-fallback" },
        h("span", { class: "iv-file-ext is-ext-doc" }, "PDF"), // i18n-ignore: uppercase file-type badge code
        h("div", { class: "iv-file-name" }, label),
        hint ? h("p", { class: "iv-pdf-fallback-hint" }, hint) : null,
        h("div", { class: "iv-file-actions" },
          androidBridge && openHref ? h("button", {
            class: "btn primary sm iv-pdf-open-native",
            type: "button",
            onclick: () => androidBridge.open(openHref, label),
          }, icon("external", "sm"), t("media.pdf_open_native")) : null,
          openHref ? h("button", {
            class: `btn sm ${androidBridge ? "ghost" : "primary"} iv-pdf-open-tab`,
            type: "button",
            onclick: () => openTab(openHref),
          }, icon("external", "sm"), t("media.open_tab")) : null,
          src ? h("button", {
            class: "btn sm ghost",
            type: "button",
            onclick: () => saveDownload(src, { filename }),
          }, icon("download", "sm"), t("action.download")) : null,
          src ? h("button", {
            class: "btn sm ghost",
            type: "button",
            onclick: () => saveDownloadAs(src, { filename }),
          }, icon("save", "sm"), t("download.save_as")) : null)),
    );
  };

  if (!src || !resolved) {
    renderFallback(t("editor.load_failed"));
    return;
  }

  const origin = currentOrigin();
  if (resolved.protocol !== "blob:" && origin && resolved.origin !== origin) {
    renderFallback(t("media.pdf_cross_origin"));
    return;
  }

  // Windows Tauri WebView2 (Chromium/Edge) reports navigator.pdfViewerEnabled === false
  // even though its built-in PDF viewer renders <iframe> PDFs natively (T-1020).
  // Only block inline iframe embedding when pdfViewerEnabled === false on mobile
  // browsers or non-Chromium desktop engines (e.g. Linux WebKitGTK).
  const ua = typeof navigator !== "undefined" ? String(navigator.userAgent || "") : "";
  const isMobileUa = /\b(?:Android|iPhone|iPad|iPod|Mobile)\b/i.test(ua);
  const isChromiumDesktop = !isMobileUa && /\b(?:Chrome|Chromium|Edg)\//.test(ua);
  const noInlinePdf = typeof navigator !== "undefined"
    && navigator.pdfViewerEnabled === false
    && !isChromiumDesktop;
  if (androidBridge || noInlinePdf) {
    renderFallback(t("media.pdf_no_inline"));
    return;
  }

  const mountPdfIframe = (bytes = 0) => {
    const sizeText = formatPdfSize(bytes);
    const isLarge = bytes >= PDF_LARGE_BYTES;
    const noteParts = [
      sizeText ? h("span", { class: "iv-pdf-size" }, sizeText) : null,
      isLarge ? h("span", { class: "iv-pdf-large" }, t("editor.pdf_large")) : null,
      h("span", { class: "iv-pdf-note" }, t("editor.pdf_note")),
    ].filter(Boolean);
    const frame = h("iframe", { class: "iv-pdf", src, title: label });
    const bar = h("div", { class: "iv-pdf-bar" },
      h("div", { class: "iv-pdf-meta" }, ...noteParts),
      h("button", {
        class: "btn sm ghost iv-pdf-open-tab",
        type: "button",
        onclick: () => openTab(openHref),
      }, icon("external", "sm"), t("media.open_tab")));
    stage.dataset.kind = "pdf";
    stage.replaceChildren(h("div", { class: "iv-pdf-stage" }, frame, bar));
  };

  const applyHeadResponse = (res) => {
    if (!res || !res.ok) {
      const status = res?.status || 0;
      const hint = status === 403 ? t("media.error_forbidden")
        : status === 404 ? t("media.error_not_found")
          : t("editor.load_failed");
      renderFallback(hint);
      return;
    }
    const disp = String(res.headers?.get?.("content-disposition") || "").trim().toLowerCase();
    if (disp.startsWith("attachment")) {
      renderFallback(t("media.pdf_no_inline"));
      return;
    }
    const bytes = Number(res.headers?.get?.("content-length")) || 0;
    mountPdfIframe(bytes);
  };

  if (prefetchedHead) {
    applyHeadResponse(prefetchedHead);
    return;
  }

  if (typeof fetch !== "function" || resolved.protocol === "blob:") {
    mountPdfIframe(0);
    return;
  }

  stage.dataset.kind = "pdf";
  stage.replaceChildren(
    h("div", { class: "iv-doc-loading", role: "status" }, h("span", { class: "spinner" }), t("action.loading")),
  );
  const controller = typeof AbortController === "function" ? new AbortController() : null;
  setAbort?.(controller);
  fetch(resolved.href, { method: "HEAD", credentials: "same-origin", signal: controller?.signal })
    .then((res) => {
      if (isStale?.()) return;
      setAbort?.(null);
      applyHeadResponse(res);
    })
    .catch(() => {
      if (isStale?.()) return;
      setAbort?.(null);
      renderFallback(t("editor.load_failed"));
    });
}
