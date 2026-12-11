// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure presentation labels, badges, file preview tiles, and search highlighting
// shared by Simple Home feed cards (extracted from views/simple-home.js).
import { h } from "../dom.js";
import { t, hasKey } from "../i18n.js";
import { tokenizeSearchQuery, fileExtensionInfo } from "../simple-feed-model.js";

export const KIND_TONE = {
  decision: "warn",
  approval: "warn",
  acceptance: "info",
  delivery: "info",
  comment: "violet",
  assigned: "teal",
  session: "ok",
  node: "node",
  other: "",
};

export const AI_TOOL_KEYS = {
  create_unit: "chat.tool_step.create_unit",
  update_unit: "chat.tool_step.update_unit",
  link_units: "chat.tool_step.link_units",
  search_units: "action.search",
  dispatch_task: "assistant.dispatch_title",
  get_unit: "chat.tool.read",
  list_units: "chat.tool.list",
  get_context: "chat.tool.context",
  get_infohub_context: "chat.tool.infohub",
  search_infohub: "chat.tool.infohub",
  get_infohub_unit: "chat.tool.infohub",
  list_projects: "chat.tool.projects",
  get_neighbors: "chat.tool.neighbors",
  search_ark_docs: "chat.tool.docs_search",
  read_ark_doc: "chat.tool.docs_read",
  search_ui_targets: "chat.tool.ui_search",
  locate_ui: "chat.tool.ui_locate",
};

export function aiToolLabel(name) {
  const key = AI_TOOL_KEYS[name];
  return key && hasKey(key) ? t(key) : String(name || "tool");
}

export function unitStatusLabel(status) {
  const low = String(status || "").trim().toLowerCase();
  if (!low) return "";
  const key = `status.${low}`;
  return hasKey(key) ? t(key) : String(status);
}

export function escapeRegExp(str) {
  return String(str).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/** Safely wraps matching search query tokens in `<mark class="sf-search-hl">` without HTML injection. */
export function highlightSearchText(text, query) {
  const raw = String(text ?? "");
  const q = String(query ?? "").trim();
  if (!raw || !q) return raw;
  const rawTokens = tokenizeSearchQuery(q);
  const tokens = (rawTokens.length ? rawTokens : [q]).sort((a, b) => b.length - a.length).slice(0, 8);
  if (!tokens.length) return raw;
  const re = new RegExp(`(${tokens.map(escapeRegExp).join("|")})`, "gi");
  const frag = document.createDocumentFragment();
  let last = 0;
  let matched = false;
  let m;
  while ((m = re.exec(raw)) !== null) {
    if (!m[0]) { re.lastIndex += 1; continue; }
    matched = true;
    if (m.index > last) frag.appendChild(document.createTextNode(raw.slice(last, m.index)));
    frag.appendChild(h("mark", { class: "sf-search-hl" }, m[0]));
    last = m.index + m[0].length;
  }
  if (!matched) return raw;
  if (last < raw.length) frag.appendChild(document.createTextNode(raw.slice(last)));
  return frag;
}

const COVER_PALETTES = [
  "sf-cover-blue",
  "sf-cover-teal",
  "sf-cover-violet",
  "sf-cover-amber",
];

export function coverPaletteFor(key) {
  let hash = 0;
  for (let i = 0; i < key.length; i += 1) hash = ((hash << 5) - hash + key.charCodeAt(i)) | 0;
  return COVER_PALETTES[Math.abs(hash) % COVER_PALETTES.length];
}

export function kindLabel(item) {
  if (item.targetKind === "setup") return t("simple_feed.kind.setup");
  if (item.targetKind === "review_group") {
    if (item.reviewKind === "approval") return t("review_req.group_approval");
    if (item.reviewKind === "acceptance") return t("review_req.group_acceptance");
    return t("review_req.group");
  }
  if (item.kind === "comment") {
    if (item.replyKind === "owner_notice" && ["accepted", "sent_back", "decided"].includes(item.noticeAction)) {
      return t(`mb.badge.owner_${item.noticeAction}`);
    }
    if (item.replyKind === "mention") return t("simple_feed.kind.mention");
    if (item.replyKind === "agent_reply" || item.replyKind === "question" || item.replyKind === "waiting") {
      return t("simple_feed.kind.waiting_answer");
    }
    return t("simple_feed.kind.comment");
  }
  if (item.kind === "session" && String(item.status || "").toLowerCase() === "waiting") {
    return t("simple_feed.kind.waiting_answer");
  }
  if (item.kind === "node") {
    const ut = String(item.unitType || "").trim().toLowerCase();
    if (ut) return hasKey(`type.${ut}`) ? t(`type.${ut}`) : item.unitType;
    return t("simple_feed.kind.node");
  }
  return t(`simple_feed.kind.${item.kind || "other"}`);
}

export function displayItemTitle(item) {
  if (item?.targetKind === "setup") {
    const layers = Array.isArray(item.setupLayers) ? item.setupLayers : [];
    const hasProj = layers.includes("project");
    const hasUser = layers.includes("user");
    if (hasProj && hasUser) return t("simple_feed.setup.title_both");
    if (hasUser) return t("simple_feed.setup.title_user");
    return t("simple_feed.setup.title_project");
  }
  return item?.title || "";
}

export function setupLayerBadges(item) {
  if (item?.targetKind !== "setup") return [];
  const layers = Array.isArray(item.setupLayers) ? item.setupLayers : [];
  return layers.map((layer) => h("span", { class: "sf-setup-layer-chip" }, t(`setupreview.layer.${layer}`)));
}

export function channelLabel(ch) {
  return t(`simple_feed.tab.${ch}`);
}

export function fileExtLabel(mediaRef) {
  return fileExtensionInfo(mediaRef).label;
}

export function createFilePreviewTile(mediaRef, cls = "sf-thumb-file") {
  const info = fileExtensionInfo(mediaRef);
  return h("div", { class: `${cls} is-ext-${info.kind}`, "data-file-ext": info.label },
    h("span", { class: "sf-file-ext-badge" }, info.label));
}
