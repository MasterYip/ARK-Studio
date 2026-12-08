// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Links in rich text that point at this ARK server open inside the app
// (ark-links.js); only links to other sites open a new tab or, in the
// desktop app, the system browser.  DOM-free so Node's test runner can import
// it (tests/js/ark_link_model.test.mjs).
//
// "This server" is the page's own origin plus every address the server
// answers under (bootstrap server.hosts: the public URL, the tunnel, LAN and
// loopback addresses, ARK_ALLOWED_HOSTS), so a link an agent wrote with the
// address it talks to opens in the app whichever address the page uses.

import { parseUnitHref, SESSION_ID, UNIT_REF } from "./rich-model.js";

export { parseUnitHref };

function defaultPort(protocol) {
  return protocol === "https:" ? "443" : protocol === "http:" ? "80" : "";
}

/** "host:port" of a URL (default port filled in), lower case. */
export function hostKey(url) {
  return `${String(url.hostname).toLowerCase()}:${url.port || defaultPort(url.protocol)}`;
}

/**
 * The set of addresses that are this ARK server: the page origin and the
 * server's list ("host:port", or a bare host for HTTP(S) default ports; full URLs are
 * accepted too).
 */
export function arkHosts({ origin = "", hosts = [] } = {}) {
  const out = new Set();
  const addUrl = (text) => {
    try {
      const url = new URL(text);
      if (url.protocol === "http:" || url.protocol === "https:") out.add(hostKey(url));
    } catch { /* not a URL */ }
  };
  if (origin) addUrl(origin);
  for (const raw of hosts || []) {
    const text = String(raw || "").trim().toLowerCase();
    if (!text) continue;
    if (/^https?:\/\//.test(text)) addUrl(text);
    else out.add(text);
  }
  return out;
}

/** True when url (a URL) is served by this ARK server. */
export function isArkUrl(url, known) {
  if (url.protocol !== "http:" && url.protocol !== "https:") return false;
  const key = hostKey(url);
  if (known.has(key)) return true;
  // A bare alias identifies the standard web ports. A custom port needs its own entry.
  return !url.port && known.has(String(url.hostname).toLowerCase());
}

const MEDIA_PATH = /^\/api\/(?:agent\/v1\/)?media\/(\d+)(?:\/raw)?\/?$/;
const PROJECT_MEDIA_PATH = /^\/api\/(?:agent\/v1\/)?media\/project\/(\d+)(?:\/raw)?\/?$/;
const UNIT_PATH = /^\/api\/(?:agent\/v1\/)?units\/([^/?#]+)\/?$/;
const WORKSPACE_PATH = /^\/api\/workspace\/(?:raw|file)\/?$/;
const SESSION_PATH = /^\/api\/(?:agent-sessions|agent\/v1\/sessions)\/([^/?#]+)(?:\/[^?#]*)?$/;
const CONVERSATION_PATH = /^\/api\/agent-conversations\/thread\/?$/;

/**
 * What a link means inside the app, or null when it is not this server
 * (an external link, or not http(s) at all).
 *   { kind: "unit", ref, anchor }       ?unit=F-0021, /api/units/F-0021, the agent API's /units/F-0021
 *   { kind: "media", mediaId }          /api/media/7/raw, /api/agent/v1/media/7/raw (an attachment of a unit)
 *   { kind: "project-media", mediaId }  /api/media/project/7/raw (an image of the project, no unit)
 *   { kind: "workspace", path }         /api/workspace/raw?path=notes/a.md
 *   { kind: "session", id }             ?session=s_…, /api/agent-sessions/s_…(/transcript)
 *   { kind: "conversation", target }    ?conversation=…, /api/agent-conversations/thread?target=…
 *   { kind: "anchor", anchor }          #section on the current page
 *   { kind: "route", href, hashOnly }   any other app page (?view=, #/research/…)
 *   { kind: "download", href }          an explicit download (?download=1): left to the browser
 *   { kind: "api", href }               any other API URL (JSON)
 * Unit, media and workspace links carry `project` when the URL names one
 * (?project= / ?ark_project=), else "".
 * href is the same place on the page's own origin (an alternate address of
 * the server becomes the one the page uses, so the session cookie applies).
 * @param {string} raw link target (absolute or relative to `page`)
 * @param {object} opts { page: location.href, hosts: bootstrap server.hosts, base: app base path ("/" or "/ark/") }
 */
export function classifyArkLink(raw, { page = "", hosts = [], base = "/" } = {}) {
  const text = String(raw ?? "").trim();
  if (!text || /^(?:javascript|data|vbscript|blob):/i.test(text)) return null;
  let here, url;
  try {
    here = new URL(page);
    url = new URL(text, here);
  } catch { return null; }
  if (!isArkUrl(url, arkHosts({ origin: here.origin, hosts }))) return null;
  const prefix = `/${String(base || "/").replace(/^\/+|\/+$/g, "")}`.replace(/\/$/, "");
  let path = url.pathname;
  if (prefix && (path === prefix || path.startsWith(`${prefix}/`))) path = path.slice(prefix.length) || "/";
  const href = `${here.origin}${url.pathname}${url.search}${url.hash}`;
  const hash = url.hash.slice(1);
  let anchor = hash;
  try { anchor = decodeURIComponent(hash); } catch { /* keep raw */ }
  const project = url.searchParams.get("project") || url.searchParams.get("ark_project") || "";
  const decode = (value) => { try { return decodeURIComponent(value); } catch { return value; } };

  if (path.startsWith("/api/") && ["1", "true"].includes(url.searchParams.get("download"))) return { kind: "download", href };
  const media = MEDIA_PATH.exec(path);
  if (media) return { kind: "media", mediaId: Number(media[1]), project, href };
  const projectMedia = PROJECT_MEDIA_PATH.exec(path);
  if (projectMedia) return { kind: "project-media", mediaId: Number(projectMedia[1]), project, href };
  const unitPath = UNIT_PATH.exec(path);
  if (unitPath) {
    const ref = decode(unitPath[1]);
    if (UNIT_REF.test(ref)) return { kind: "unit", ref, anchor, project, href };
  }
  if (WORKSPACE_PATH.test(path) && url.searchParams.get("path")) {
    return { kind: "workspace", path: url.searchParams.get("path"), project, href };
  }
  const sessionPath = SESSION_PATH.exec(path);
  if (sessionPath && SESSION_ID.test(sessionPath[1])) return { kind: "session", id: sessionPath[1], project, href };
  const context = /^\/api\/(?:agent\/v1\/sessions|session-contexts)\/(ark-ses-[a-z0-9]{6,32})(?:\/transcript)?\/?$/.exec(path);
  if (context) return { kind: "session-context", id: context[1], project, href };
  if (CONVERSATION_PATH.test(path) && url.searchParams.get("target")) {
    return { kind: "conversation", target: url.searchParams.get("target"), project, href };
  }
  if (path.startsWith("/api/")) return { kind: "api", href };

  const appPage = path === "/" || path === "/index.html";
  if (appPage) {
    const sessionContext = url.searchParams.get("session_context");
    if (sessionContext && /^ark-ses-[a-z0-9]{6,32}$/.test(sessionContext)) {
      return { kind: "session-context", id: sessionContext, project, href };
    }
    const unit = url.searchParams.get("unit");
    if (unit && UNIT_REF.test(unit)) {
      // "#/..." is an app route, any other fragment a heading in the unit.
      return { kind: "unit", ref: unit, anchor: hash.startsWith("/") ? "" : anchor, project, href };
    }
    const session = url.searchParams.get("session");
    if (session) return { kind: "session", id: session, project, href };
    const conversation = url.searchParams.get("conversation");
    if (conversation) return { kind: "conversation", target: conversation, project, href };
    const samePage = url.origin === here.origin && url.pathname === here.pathname && url.search === here.search;
    if (samePage && hash && !hash.startsWith("/")) return { kind: "anchor", anchor, href };
    return { kind: "route", href, hashOnly: samePage && Boolean(url.hash) };
  }
  return { kind: "route", href, hashOnly: false };
}
