// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Links in rich text (unit bodies, comments, review notes) that point at
// this ARK server open in ARK itself, the way the place would be opened from
// ARK's own views, instead of a browser tab (or, in the desktop app, the
// system browser):
//   unit         the node details (at the linked heading), and the node
//                selected and pulsed in the current view (Map, board, topic)
//   attachment   the file in the Editor (its viewer for PDF, video, image,
//                HTML, text), and its unit's details with the attachment
//                marked in the attachment list
//   project file the Editor, with the file shown in the Explorer
//   session      the Sessions panel (or Execute > Runs)
//   app page     in-app navigation
// Links to other sites keep the browser's new tab; Ctrl/Cmd/Shift-click and
// middle-click too.  Classification: ark-link-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { openModal, toast } from "./components.js";
import { api, authenticatedUrl } from "./api.js";
import { dispositionName } from "./download-link.js";
import { revealAnchor } from "./needs-ui.js";
import { parseCrossRef } from "./import-ark-model.js";
import { revealElement } from "./comment-reveal.js";
import { mediaSource } from "./editor-media.js";
import { revealActiveFile } from "./editor-entry.js";
import { classifyArkLink } from "./ark-link-model.js";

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
// Rich text shown inside the Editor (Markdown files, node pages): project
// files there resolve against the file's folder and are opened by the Editor
// itself; an attachment opens as an Editor tab without the node details.
const IN_EDITOR = ".ed-markdown, .nd-preview";

const failed = (err) => toast(t("links.ark.open_failed", { error: err?.message || String(err) }), "err");

/** Switch to the project a link names (?project=) when it is not the open one. */
async function inProject(ctx, project) {
  if (project && project !== ctx.S.project?.id) await ctx.switchProject?.({ id: project });
  return !project || ctx.S.project?.id === project;
}

async function openUnitAt(ctx, { ref, anchor = "", project = "" }) {
  const cross = parseCrossRef(ref);
  if (!await inProject(ctx, cross?.project || project)) return;
  const uid = cross ? cross.uid : ref;
  if (anchor) await revealAnchor(ctx, { kind: "heading", unit: uid, slug: anchor, label: "" });
  else await ctx.openUnit?.(uid, null, { revealPane: true });
  ctx.revealUnitInView?.(uid);
}

/** Mark an attachment in the open node details' attachment list. */
function markAttachment(mediaId) {
  const find = () => document.querySelector(`.drawer .media-item[data-media-id="${Number(mediaId)}"]`);
  return revealElement(find, { flashClass: "link-flash", flashMs: 1800 }).then((el) => {
    if (!el) return;
    for (const other of document.querySelectorAll(".drawer .media-item.is-linked")) other.classList.remove("is-linked");
    el.classList.add("is-linked");
  });
}

async function openAttachment(ctx, { mediaId, project = "" }, link) {
  if (!await inProject(ctx, project)) return;
  let item;
  try {
    item = await api.mediaInfo(mediaId);
  } catch (err) { failed(err); return; }
  const unit = { uid: item.unit || "", title: item.unit_title || "" };
  await ctx.openInEditor?.(mediaSource(item, unit), { preview: true });
  if (link.closest(IN_EDITOR) || !unit.uid) return;
  await ctx.openUnit?.(unit.uid, null, { revealPane: true });
  markAttachment(item.id);
}

// An image of the project (no unit): its name (for the viewer) comes from
// the response headers.
async function openProjectMedia(ctx, { mediaId, project }) {
  if (!await inProject(ctx, project)) return;
  const path = `/api/media/project/${mediaId}/raw`;
  let name = "";
  try {
    const response = await fetch(authenticatedUrl(path), { method: "HEAD", credentials: "same-origin" });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    name = dispositionName(response.headers.get("content-disposition")) || "";
  } catch (err) { failed(err); return; }
  const url = new URL(path.slice(1), new URL("./", document.baseURI)).href;
  await ctx.openInEditor?.({ kind: "url", url, name: name || `image-${mediaId}.png`, title: name || undefined }, { preview: true });
}

async function openProjectFile(ctx, { path, project = "" }) {
  if (!await inProject(ctx, project)) return;
  await ctx.openInEditor?.({ kind: "ws", path }, { preview: true });
  revealActiveFile();
}

async function openSession(ctx, target) {
  if (!await inProject(ctx, target.project)) return;
  if (target.kind === "session-context") {
    const { session } = await api.sessionContext(target.id);
    const { openTranscript } = await import("./session-library.js");
    return openTranscript(session, ctx);
  }
  const { OPEN_AGENT_CONVERSATION } = await import("./agent-messages.js");
  const detail = target.kind === "session" ? { to: "session", id: target.id } : { to: "conversation", target: target.target };
  window.dispatchEvent(new CustomEvent(OPEN_AGENT_CONVERSATION, { detail, cancelable: true }));
}

async function showJson(target) {
  const src = authenticatedUrl(target.href);
  let response, text;
  try {
    response = await fetch(src, { credentials: "same-origin", headers: { Accept: "application/json" } });
    text = await response.text();
  } catch (err) { failed(err); return; }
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

/** Open what a link to this server points at; false when the browser should follow it. */
export function followArkLink(ctx, target, link) {
  const run = (promise) => { Promise.resolve(promise).catch(failed); return true; };
  switch (target.kind) {
    case "anchor": return scrollToAnchor(link, target.anchor);
    case "route":
      if (target.hashOnly) location.hash = new URL(target.href).hash;
      else location.assign(target.href);
      return true;
    case "unit": return run(openUnitAt(ctx, target));
    case "media": return run(openAttachment(ctx, target, link));
    case "project-media": return run(openProjectMedia(ctx, target));
    case "workspace":
      // The Editor's own previews resolve and open project files themselves.
      if (link.dataset.wsPath && link.closest(IN_EDITOR)) return false;
      return run(openProjectFile(ctx, target));
    case "session-context":
    case "session":
    case "conversation": return run(openSession(ctx, target));
    case "api": return run(showJson(target));
    default: return false; // "download": the browser saves it
  }
}

// A shared URL entered directly (including a return from login) opens the
// same authorized library record as a link clicked inside the workspace.
export function openSessionContextFromUrl(ctx, href) {
  const target = classifyArkLink(href, { page: location.href, hosts: serverHosts, base: appBase() });
  if (target?.kind === "session-context") followArkLink(ctx, target);
}

export function installArkLinks(ctx) {
  if (document.__arkLinks) return;
  document.__arkLinks = true;
  document.addEventListener("click", (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = event.target instanceof Element ? event.target.closest("a[href]") : null;
    // Web links rendered outside a .rich block (inline Markdown such as
    // review notes) carry .rich-ext-link and are classified the same way.
    if (!link || !(link.closest(".rich") || link.matches(".rich-ext-link")) || link.matches(SKIP)) return;
    const target = arkLinkTarget(link);
    if (!target) return; // another site: new tab / system browser as before
    if (!target.project) {
      const host = link.closest("[data-project], [data-hc-project]");
      const inferred = host?.dataset?.project || host?.dataset?.hcProject || "";
      if (inferred) target.project = inferred;
    }
    if (!followArkLink(ctx, target, link)) return;
    event.preventDefault();
    event.stopPropagation();
  }, true);
}
