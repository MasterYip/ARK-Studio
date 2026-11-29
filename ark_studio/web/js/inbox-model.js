// The Inbox (pure helpers for inbox.js; tests in tests/js/inbox_model.test.mjs).
// Items come from GET /api/inbox: things pushed to ARK from outside (InfoHub,
// chat, scripts) that wait until the person files them into a project.

/** Status groups of the filter tabs (server ?status=). */
export const INBOX_GROUPS = ["open", "filed", "rejected"];

/** Known sources and how they are named. */
const SOURCE_NAMES = { infohub: "InfoHub", wechat: "WeChat", feishu: "Feishu", lark: "Lark", ark: "ARK", api: "API", email: "Email" }; // i18n-ignore: product names

export function sourceName(source) {
  const key = String(source || "").toLowerCase();
  return SOURCE_NAMES[key] || (key ? key : "API"); // i18n-ignore: product name
}

/** Item kind to the unit type it files as (server org.InboxKinds). */
export const KIND_TO_TYPE = {
  task: "task", idea: "idea", note: "note", question: "question", event: "milestone",
  decision: "decision", link: "resource", resource: "resource",
};

export const FILE_TYPES = ["task", "idea", "note", "question", "milestone", "decision", "resource"];

export function isOpen(item) {
  return item?.status === "pending" || item?.status === "proposed";
}

/** Items matching the filters, newest first. */
export function filterItems(items, { source = "", project = "", query = "" } = {}) {
  const q = String(query || "").trim().toLowerCase();
  return (items || []).filter((item) => {
    if (source && item.source !== source) return false;
    if (project) {
      const target = item.proposal?.project || item.project || item.filed_project || "";
      if (target !== project) return false;
    }
    if (q) {
      const text = `${item.title || ""}\n${item.body || ""}\n${item.channel || ""}\n${item.sender || ""}`.toLowerCase();
      if (!text.includes(q)) return false;
    }
    return true;
  }).sort((a, b) => String(b.received_at || "").localeCompare(String(a.received_at || "")));
}

/** Open items that can be accepted as proposed (a project is known). */
export function acceptable(items) {
  return (items || []).filter((item) => isOpen(item) && (item.proposal?.project || item.project));
}

/** The values the accept form starts from: the proposal, else the item. */
export function draftFor(item) {
  const p = item?.proposal || {};
  return {
    project: p.project || item?.project || "",
    parent: p.parent || "",
    line: p.line || "",
    type: p.type || KIND_TO_TYPE[item?.kind] || "note",
    title: p.title || item?.title || "",
    agent: p.agent || "",
  };
}

/** The accept request body: only the fields that differ from the proposal,
 *  so an unchanged form files exactly what was proposed. */
export function acceptBody(item, draft) {
  const base = draftFor(item);
  const out = {};
  for (const key of Object.keys(base)) {
    const value = String(draft?.[key] ?? "").trim();
    if (value !== base[key]) out[key] = value;
  }
  if (!base.project && draft?.project) out.project = String(draft.project).trim();
  return out;
}

/** Confidence as a level for the pill: high, medium or low. */
export function confidenceLevel(value) {
  const n = Number(value);
  if (!Number.isFinite(n)) return "low";
  if (n >= 0.8) return "high";
  if (n >= 0.5) return "medium";
  return "low";
}

/** The badge text of the top-bar Inbox button ("" hides it). */
export function badgeText(unseen) {
  const n = Number(unseen) || 0;
  if (n <= 0) return "";
  return n > 99 ? "99+" : String(n); // i18n-ignore: number
}

/** Item ids from a ?inbox=<id> link. */
export function linkedItem(search) {
  try {
    const id = new URLSearchParams(search || "").get("inbox") || "";
    return /^inb_[0-9a-f]{1,32}$/.test(id) ? id : "";
  } catch { return ""; }
}

/** Counts per source of the open items, for the source filter. */
export function sourceCounts(items) {
  const out = {};
  for (const item of items || []) out[item.source || "api"] = (out[item.source || "api"] || 0) + 1;
  return out;
}
