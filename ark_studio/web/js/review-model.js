// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for review requests (dependency-free; see
// tests/js/review_model.test.mjs): the anchors of a review note, the parts
// of a note to render, headline numbers of a result, and the labels of the
// "changes since the last review" toggle.  The server resolves anchors
// (store/anchors.go); this module splits and labels them, and finds the
// closest heading for a slug that no longer matches (resolveHeadingAnchor).

// Anchor syntax (docs/agents/working-mode.md "Review anchors"):
//   [label](#slug)            heading / {#id} block in the reviewed unit
//   [label](T-0042)           another unit
//   [label](T-0042#slug)      heading / block in another unit
//   [label](media:421@0:08-0:12) or a bare media:421@0:08  attachment, video time
const LINK_RE = /\[([^\]\n]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)/g;
const BARE_MEDIA_RE = /(^|[^\w/(:])(media:\d+(?:@[0-9:.]+(?:-[0-9:.]+)?)?)/g;
const UNIT_RE = /^([A-Z]{1,4}-\d{1,9})(?:#(.+))?$/;
const MEDIA_RE = /^media:(\d+)(?:@([0-9:.]+)(?:-([0-9:.]+))?)?$/;

/** "8", "0:08", "1:02:03" -> seconds, or null. */
export function parseClock(text) {
  const parts = String(text || "").split(":");
  if (!parts.length || parts.length > 3 || parts.some((p) => p === "")) return null;
  let total = 0;
  for (let i = 0; i < parts.length; i++) {
    const v = Number(parts[i]);
    if (!Number.isFinite(v) || v < 0 || (i > 0 && v >= 60)) return null;
    total = total * 60 + v;
  }
  return total;
}

/** Seconds -> "0:08" / "1:02:03". */
export function clockLabel(seconds) {
  const s = Math.max(0, Math.floor(Number(seconds) || 0));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60;
  const pad = (n) => String(n).padStart(2, "0");
  return h ? `${h}:${pad(m)}:${pad(r)}` : `${m}:${pad(r)}`;
}

/** One anchor target -> `{raw, kind, unit, slug, media, start, end}` or null. */
export function parseAnchor(raw) {
  const text = String(raw || "").trim();
  if (text.startsWith("#") && text.length > 1) return { raw: text, kind: "heading", unit: "", slug: text.slice(1) };
  let match = MEDIA_RE.exec(text);
  if (match) {
    const start = match[2] ? parseClock(match[2]) : null;
    const end = match[3] ? parseClock(match[3]) : null;
    if ((match[2] && start == null) || (match[3] && (end == null || end < start))) return null;
    return { raw: text, kind: "media", media: Number(match[1]), start, end };
  }
  match = UNIT_RE.exec(text);
  if (match) return match[2]
    ? { raw: text, kind: "heading", unit: match[1], slug: match[2] }
    : { raw: text, kind: "unit", unit: match[1], slug: "" };
  return null;
}

/** The anchors of a note, in order, once each (labels from the link text). */
export function parseAnchors(note) {
  const out = [];
  const seen = new Set();
  const add = (raw, label = "") => {
    const anchor = parseAnchor(raw);
    if (!anchor || seen.has(anchor.raw)) return;
    seen.add(anchor.raw);
    out.push({ ...anchor, label: String(label).trim() });
  };
  const text = String(note || "");
  for (const m of text.matchAll(LINK_RE)) add(m[2], m[1]);
  const rest = text.replace(LINK_RE, " ");
  for (const m of rest.matchAll(BARE_MEDIA_RE)) add(m[2]);
  return out;
}

/**
 * A note as parts to render: `{text}` runs and `{anchor}` chips (links to
 * anchors and bare media references); other Markdown links keep their text.
 */
export function noteParts(note) {
  const text = String(note || "");
  const parts = [];
  const push = (value) => { if (value) parts.push({ text: value }); };
  let last = 0;
  const tokens = [];
  for (const m of text.matchAll(LINK_RE)) tokens.push({ index: m.index, length: m[0].length, raw: m[2], label: m[1] });
  for (const m of text.matchAll(BARE_MEDIA_RE)) {
    const index = m.index + m[1].length;
    if (!tokens.some((tok) => index >= tok.index && index < tok.index + tok.length)) {
      tokens.push({ index, length: m[2].length, raw: m[2], label: "" });
    }
  }
  tokens.sort((a, b) => a.index - b.index);
  for (const tok of tokens) {
    push(text.slice(last, tok.index));
    const anchor = parseAnchor(tok.raw);
    if (anchor) parts.push({ anchor: { ...anchor, label: tok.label.trim() } });
    else push(tok.label || tok.raw);
    last = tok.index + tok.length;
  }
  push(text.slice(last));
  return parts.map((part) => (part.text != null
    ? { text: part.text.replace(/(\*\*|__|`|~~)/g, "") }
    : part));
}

// Paired inline emphasis wrappers that may surround a review anchor link,
// e.g. `**[Results](#results)**` or `_[T-1](T-1)_`.
const ANCHOR_WRAPPERS = [
  { open: "**", close: "**", wrap: "strong" },
  { open: "__", close: "__", wrap: "strong" },
  { open: "~~", close: "~~", wrap: "del" },
  { open: "*", close: "*", wrap: "em" },
  { open: "_", close: "_", wrap: "em" },
];

/**
 * Splits a review note into `{ markdown }` runs and `{ anchor }` chips while
 * keeping non-anchor Markdown links (https://, workspace, task:, file:) and
 * inline formatting (`**bold**`, `` `code` ``, `$math$`, `[[UID]]`) intact
 * for rich inline rendering.
 */
export function richNoteParts(note) {
  const text = String(note || "");
  if (!text) return [];
  const tokens = [];
  for (const m of text.matchAll(LINK_RE)) {
    const anchor = parseAnchor(m[2]);
    if (!anchor) continue;
    tokens.push({ index: m.index, length: m[0].length, anchor: { ...anchor, label: m[1].trim() } });
  }
  for (const m of text.matchAll(BARE_MEDIA_RE)) {
    const index = m.index + m[1].length;
    if (tokens.some((tok) => index >= tok.index && index < tok.index + tok.length)) continue;
    const anchor = parseAnchor(m[2]);
    if (anchor) tokens.push({ index, length: m[2].length, anchor: { ...anchor, label: "" } });
  }
  if (!tokens.length) return [{ markdown: text }];
  tokens.sort((a, b) => a.index - b.index);

  const rawSlices = [];
  let last = 0;
  for (const tok of tokens) {
    if (tok.index < last) continue;
    rawSlices.push({ markdown: text.slice(last, tok.index) });
    rawSlices.push({ anchor: tok.anchor, wrap: "" });
    last = tok.index + tok.length;
  }
  rawSlices.push({ markdown: text.slice(last) });

  // Unwrap paired formatting delimiters like `**[Results](#results)**` so the
  // anchor chip renders cleanly without stray `**` markers on either side.
  for (let i = 1; i < rawSlices.length - 1; i += 1) {
    const cur = rawSlices[i];
    if (!cur.anchor) continue;
    const prev = rawSlices[i - 1];
    const next = rawSlices[i + 1];
    if (prev?.markdown == null || next?.markdown == null) continue;
    for (const w of ANCHOR_WRAPPERS) {
      if (prev.markdown.endsWith(w.open) && next.markdown.startsWith(w.close)) {
        prev.markdown = prev.markdown.slice(0, -w.open.length);
        next.markdown = next.markdown.slice(w.close.length);
        cur.wrap = w.wrap;
        break;
      }
    }
  }

  return rawSlices.filter((part) => (part.anchor ? true : Boolean(part.markdown)));
}

/** A short label for an anchor chip when the link has no text. */
export function anchorLabel(anchor = {}, selfUid = "") {
  if (anchor.label) return anchor.label;
  if (anchor.kind === "media") {
    const range = anchor.start != null
      ? ` @${clockLabel(anchor.start)}${anchor.end != null ? `–${clockLabel(anchor.end)}` : ""}` : "";
    return `media:${anchor.media}${range}`;
  }
  const unit = anchor.unit && anchor.unit !== selfUid ? anchor.unit : "";
  if (anchor.kind === "heading") return unit ? `${unit} › ${anchor.slug}` : `§ ${anchor.slug}`;
  return unit || anchor.raw || "";
}

// -------------------------------------------------- adaptive anchors
// A "#slug" comes from the heading text when the note was written; a later
// edit of the heading changes its slug.  resolveHeadingAnchor finds the
// heading the link still means (Go store/anchorresolve.go resolveHeading
// mirrors it): an explicit {#id}, an automatic slug, a loose match
// (trailing parentheticals like "（DEX-1c）", punctuation, case and width
// ignored; slug or link label against the heading text), then the clearly
// best fuzzy match.  `headings`: [{ id, text, explicit }] in body order
// (text "" for a {#id} block).  Returns { id, text, how } or null.
const FUZZY_MIN = 0.6;
const FUZZY_MARGIN = 0.08;
const TRAILING_PAREN_RE = /\s*[(\[【〔][^()[\]【】〔〕]*[)\]】〕]\s*$/u;

function foldWidth(text) {
  return String(text || "").replace(/[！-～]/g, (ch) => String.fromCharCode(ch.charCodeAt(0) - 0xFEE0))
    .replace(/　/g, " ");
}

function lettersOnly(text) { return foldWidth(text).toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ""); }

/** The text a loose anchor match compares (see resolveHeadingAnchor). */
export function anchorKey(text) {
  let s = foldWidth(text).toLowerCase();
  for (;;) {
    const next = s.replace(TRAILING_PAREN_RE, "");
    if (next === s || !next.trim()) break;
    s = next;
  }
  return lettersOnly(s);
}

/** Dice coefficient of the character bigrams of a and b (0..1). */
export function textSimilarity(a, b) {
  if (!a || !b) return 0;
  if (a === b) return 1;
  const grams = (s) => {
    const chars = [...s];
    const out = new Map();
    if (chars.length === 1) { out.set(s, 1); return out; }
    for (let i = 0; i + 1 < chars.length; i++) {
      const g = chars[i] + chars[i + 1];
      out.set(g, (out.get(g) || 0) + 1);
    }
    return out;
  };
  const ga = grams(a);
  const gb = grams(b);
  let na = 0, nb = 0, common = 0;
  for (const [g, n] of ga) { na += n; common += Math.min(n, gb.get(g) || 0); }
  for (const n of gb.values()) nb += n;
  return (2 * common) / (na + nb);
}

export function resolveHeadingAnchor(slug, label = "", headings = []) {
  const list = (headings || []).filter((x) => x && x.id);
  const pick = (x, how) => ({ id: x.id, text: x.text || "", how });
  const explicit = list.find((x) => x.explicit && x.explicit === slug);
  if (explicit) return pick(explicit, "explicit");
  const auto = list.find((x) => !x.explicit && x.id === slug);
  if (auto) return pick(auto, "slug");
  const slugKey = anchorKey(slug);
  const labelKey = anchorKey(label);
  const loose = list.filter((x) => {
    const keys = [anchorKey(x.id)];
    if (x.text) keys.push(anchorKey(x.text), lettersOnly(x.text));
    return keys.some((k) => k && (k === slugKey || k === labelKey));
  });
  if (loose.length === 1) return pick(loose[0], "normalized");
  if (loose.length > 1) return null;
  let best = 0, second = 0, at = null;
  for (const x of list) {
    const key = anchorKey(x.text || x.id);
    const score = Math.max(textSimilarity(slugKey, key), textSimilarity(labelKey, key));
    if (score > best) { second = best; best = score; at = x; } else if (score > second) second = score;
  }
  return at && best >= FUZZY_MIN && best - second >= FUZZY_MARGIN ? pick(at, "fuzzy") : null;
}

/** The unit an anchor opens ("" for media). */
export function anchorUnit(anchor = {}, selfUid = "") {
  if (anchor.kind === "media") return anchor.media_item?.unit || "";
  return anchor.unit || selfUid || "";
}

// --------------------------------------------------------- results table
// Headline number of a result's title: percentages first, then durations,
// sizes, factors, then any decimal.  "" when the title has none.
// Each pattern matches the character before the number (not a word
// character, "." or "-") and the headline in group 1: no lookbehind, which
// WebKit before Safari 16.4 cannot parse (tests/js/web_syntax.test.mjs).
const BEFORE = String.raw`(?:^|[^\w.-])`;
const NUMBER = String.raw`[~≈<>≤≥]?\d+(?:[.,]\d+)?(?:\s?[–-]\s?\d+(?:[.,]\d+)?)?`;
const NUMBER_PATTERNS = [
  new RegExp(`${BEFORE}(${NUMBER}\\s?%)`),
  new RegExp(`${BEFORE}(${NUMBER}\\s?(?:ms|µs|us|ns|s|sec|min|h)\\b)`),
  new RegExp(`${BEFORE}(${NUMBER}\\s?(?:[KMGT]i?B|[kKMG]\\b|mm|cm|m\\b))`),
  new RegExp(`${BEFORE}(${NUMBER}\\s?[x×](?![\\d]))`),
  /(?:^|[^\w.-])([~≈]?\d+\.\d+)/,
];

export function keyNumber(title = "") {
  const text = String(title || "");
  for (const re of NUMBER_PATTERNS) {
    const m = re.exec(text);
    if (m) return m[1].replace(/\s+/g, " ").trim();
  }
  return "";
}

/** "+12 −3 · 2 new files"-style parts of the changes toggle (null = nothing to show). */
export function changeSummary(changes) {
  if (!changes) return null;
  const added = Number(changes.added) || 0;
  const removed = Number(changes.removed) || 0;
  const media = Number(changes.media) || 0;
  return { added, removed, media, empty: !added && !removed && !media };
}

/** The diff hunks to render: consecutive add/del lines stay together; skip keeps its count. */
export function diffBlocks(hunks = []) {
  return (Array.isArray(hunks) ? hunks : []).map((hunk) => (hunk.op === "skip"
    ? { op: "skip", n: Number(hunk.n) || 0 }
    : { op: hunk.op, text: (hunk.lines || []).join("\n") }));
}

/**
 * Whether the inspector offers Accept / Send back for a unit: it is in
 * review and the person may write (project permission not "read", not a
 * read-only phone pairing).
 */
export function canDecideReview(unit, { permission = "", mobilePermission = "" } = {}) {
  if (unit?.status !== "review") return false;
  if (String(permission).toLowerCase() === "read") return false;
  if (/read/i.test(String(mobilePermission || ""))) return false;
  return true;
}

/** The changes toggle's text, e.g. "Since your last review · +3 −1 · 2 new files". `tr` is i18n t(). */
export function changesText(changes, base, tr) {
  const sum = changeSummary(changes);
  if (!sum) return "";
  const head = base?.kind === "review" ? tr("review_req.since_review") : tr("review_req.since_entered");
  if (sum.empty) return `${head} · ${tr("review_req.no_changes")}`;
  const parts = [];
  if (sum.added || sum.removed) parts.push(`+${sum.added} −${sum.removed}`);
  if (sum.media) parts.push(tr("review_req.new_files", { n: sum.media }));
  return `${head} · ${parts.join(" · ")}`;
}

/**
 * What a review card shows, as text (`tr` is i18n t()): the round, the lead
 * ("Review this" with the note, or "No note on what to review" with the
 * newest part of the body), the previous round and the changes toggle.
 */
export function reviewCardText(item = {}, tr = (key) => key) {
  const prev = item.review_prev;
  const hasPrev = Boolean(prev && (prev.outcome || (prev.comments || []).length));
  return {
    round: item.review_round ? tr("review_req.round", { n: item.review_round }) : "",
    lead: item.review_note ? tr("review_req.look_here") : tr("review_req.no_note"),
    note: item.review_note || "",
    focus: item.review_note ? "" : (item.review_focus || item.excerpt_plain || ""),
    prev: hasPrev
      ? [prev.round ? tr("review_req.prev_round", { n: prev.round }) : tr("review_req.prev_feedback"),
        prev.outcome ? tr(reviewOutcomeLabelKey(prev.outcome, prev)) : ""].filter(Boolean).join(" · ")
      : "",
    open: hasPrev ? (prev.comments || []).filter((c) => !c.resolved).length : 0,
    changes: changesText(item.review_changes, item.review_base, tr),
  };
}

// ------------------------------------------------------ dual-stage review
// Both stages sit in the unified "review" queue (T-0228):
//   approval   plan / design approval: approve -> active, send back -> open
//   acceptance delivery acceptance (default): accept -> done, send back -> active

/** Normalizes a review item's or review group's review_kind ("approval" | "acceptance"). */
export function reviewKindOf(item) {
  return String(item?.review_kind || "").trim().toLowerCase() === "approval" ? "approval" : "acceptance";
}

/** True when the item is in the plan-approval stage (rather than final acceptance). */
export function isApprovalReview(item) {
  return reviewKindOf(item) === "approval";
}

/** Target status when the person approves / accepts a review item. */
export function reviewAcceptStatus(item) {
  return isApprovalReview(item) ? "active" : "done";
}

/** Target status when the person sends back a review item. */
export function reviewSendBackStatus(item) {
  return isApprovalReview(item) ? "open" : "active";
}

/** i18n key for the review stage badge ("Approval" vs "Acceptance"). */
export function reviewChipKey(item) {
  return isApprovalReview(item) ? "needs.kind.approval" : "needs.kind.acceptance";
}

/** i18n key for the primary action button ("Approve" vs "Accept"). */
export function reviewAcceptLabelKey(item) {
  return isApprovalReview(item) ? "needs.approve" : "needs.accept";
}

/** i18n key for the dialog title when approving / accepting a single unit. */
export function reviewAcceptTitleKey(item) {
  return isApprovalReview(item) ? "needs.approve_title" : "needs.accept_title";
}

/** i18n key for the optional note prompt when approving / accepting. */
export function reviewAcceptNoteKey(item) {
  return isApprovalReview(item) ? "needs.approve_note" : "needs.accept_note";
}

/** i18n key for the success toast after approving / accepting a single unit. */
export function reviewAcceptedToastKey(item) {
  return isApprovalReview(item) ? "needs.approved" : "needs.accepted";
}

/** i18n key for a review group's stage chip ("Approval group" vs "Acceptance group"). */
export function reviewGroupChipKey(group) {
  return isApprovalReview(group) ? "review_req.group_approval" : "review_req.group_acceptance";
}

/** i18n key for a review round/member/history outcome ("Approved" vs "Accepted" for approval rounds). */
export function reviewOutcomeLabelKey(outcome, itemOrKind) {
  const kind = typeof itemOrKind === "string"
    ? itemOrKind.trim().toLowerCase()
    : (isApprovalReview(itemOrKind) || (outcome === "accepted" && itemOrKind?.status === "active") ? "approval" : "acceptance");
  if (outcome === "accepted" && kind === "approval") return "needs.value.approved";
  return outcome ? `needs.value.${outcome}` : "";
}
