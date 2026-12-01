// Links in rich text (unit bodies, comments, review notes) that point at
// this ARK server open inside the app instead of a new browser tab (or, in
// the desktop app, the system browser): units in the inspector (at the
// linked heading), attachments in the media lightbox or the Editor, project
// files in the Editor, app pages by in-app navigation, API JSON in a viewer.
// Ctrl/Cmd/Shift-click and middle-click keep the browser's new tab.
// Classification: ark-link-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { openModal, toast } from "./components.js";
import { authenticatedUrl } from "./api.js";
import { openMediaLightbox } from "./image-viewer.js";
import { dispositionName, saveDownload } from "./download-link.js";
import { revealAnchor } from "./needs-ui.js";
import { parseCrossRef } from "./import-ark-model.js";
import { classifyArkLink, mediaKindOf, mediaOpenMode } from "./ark-link-model.js";

let serverHosts = [];

/** Addresses the server answers under (bootstrap server.hosts). */
export function setArkLinkHosts(hosts) {
  serverHosts = Array.isArray(hosts) ? hosts.map(String) : [];
}

function appBase() {
  try { return new URL("./", document.baseURI).pathname; } catch { return "/"; }
}

/** The in-app meaning of a link element, or null (external or not a link). */
export function arkLinkTarget(link) {
  const href = link?.getAttribute?.("href");
  if (!href) return null;
  return classifyArkLink(href, { page: location.href, hosts: serverHosts, base: appBase() });
}

const SKIP = "a[download], a[data-local-href], a[data-task-ref], a.rich-unit-link";
// Previews with their own handling of project files and attachments.
const OWN_PREVIEW = ".ed-markdown, .nd-preview";

async function openUnitAt(ctx, ref, anchor) {
  const cross = parseCrossRef(ref);
  if (cross && cross.project !== ctx.S.project?.id) {
    await ctx.switchProject?.({ id: cross.project });
    await ctx.openUnit?.(cross.uid, null, { revealPane: true });
    return;
  }
  const uid = cross ? cross.uid : ref;
  if (anchor) await revealAnchor(ctx, { kind: "heading", unit: uid, slug: anchor, label: "" });
  else await ctx.openUnit?.(uid, null, { revealPane: true });
}

async function openMedia(ctx, target, link) {
  const src = authenticatedUrl(`/api/media/${target.mediaId}/raw`);
  let response;
  try {
    response = await fetch(src, { method: "HEAD", credentials: "same-origin" });
  } catch (err) {
    toast(t("links.ark.open_failed", { error: err?.message || String(err) }), "err");
    return;
  }
  if (!response.ok) {
    toast(t("links.ark.open_failed", { error: `HTTP ${response.status}` }), "err");
    return;
  }
  const type = response.headers.get("content-type") || "";
  const name = dispositionName(response.headers.get("content-disposition")) || "";
  const label = String(link.textContent || "").trim();
  const mode = mediaOpenMode(type);
  if (mode === "lightbox") {
    openMediaLightbox({
      items: [{ url: src, kind: mediaKindOf(type), caption: label || name }],
      index: 0, srcOf: (item) => item.url,
    });
  } else if (mode === "editor" && ctx.openInEditor) {
    ctx.openInEditor({ kind: "media", mediaId: target.mediaId, name: name || label, caption: label }, { preview: true });
  } else {
    saveDownload(src, { filename: name });
  }
}

async function showJson(target) {
  const src = authenticatedUrl(target.href);
  let response, text;
  try {
    response = await fetch(src, { credentials: "same-origin", headers: { Accept: "application/json" } });
    text = await response.text();
  } catch (err) {
    toast(t("links.ark.open_failed", { error: err?.message || String(err) }), "err");
    return;
  }
  const type = response.headers.get("content-type") || "";
  if (!/json/i.test(type)) { location.assign(target.href); return; }
  try { text = JSON.stringify(JSON.parse(text), null, 2); } catch { /* show as sent */ }
  const url = new URL(target.href);
  openModal({
    title: `${url.pathname}${url.search}`,
    wide: true,
    body: h("pre", { class: "code-box", style: { whiteSpace: "pre-wrap", wordBreak: "break-all", maxHeight: "60vh", overflow: "auto" } }, text),
    actions: [{ label: t("action.close"), ghost: true }],
  });
}

function scrollToAnchor(link, anchor) {
  const scope = link.closest(".drawer, .rich") || document;
  const escape = (value) => (globalThis.CSS?.escape ? CSS.escape(value) : String(value).replace(/["\\]/g, "\\$&"));
  const el = scope.querySelector(`[data-anchor="${escape(anchor)}"], [id="${escape(anchor)}"]`);
  if (!el) return false;
  el.scrollIntoView({ block: "start", behavior: "smooth" });
  return true;
}

export function installArkLinks(ctx) {
  if (document.__arkLinks) return;
  document.__arkLinks = true;
  document.addEventListener("click", (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = event.target instanceof Element ? event.target.closest("a[href]") : null;
    if (!link || !link.closest(".rich") || link.matches(SKIP)) return;
    const target = arkLinkTarget(link);
    if (!target) return; // another site: new tab / system browser as before
    const ownPreview = link.closest(OWN_PREVIEW);
    if (ownPreview && (target.kind === "workspace" || target.kind === "media")) return;
    if (target.kind === "anchor") {
      if (!scrollToAnchor(link, target.anchor)) return;
    } else if (target.kind === "route") {
      if (target.hashOnly) location.hash = new URL(target.href).hash;
      else location.assign(target.href);
    } else if (target.kind === "unit") {
      openUnitAt(ctx, target.ref, target.anchor);
    } else if (target.kind === "media") {
      openMedia(ctx, target, link);
    } else if (target.kind === "workspace") {
      ctx.openInEditor?.({ kind: "ws", path: target.path }, { preview: true });
    } else if (target.kind === "api") {
      showJson(target);
    } else return;
    event.preventDefault();
    event.stopPropagation();
  }, true);
}
