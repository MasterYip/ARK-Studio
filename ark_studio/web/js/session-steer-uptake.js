// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Steer uptake (T-0733, D-0600): whether a delivered steer was taken into the
// running turn ("received mid-turn") or started the next turn ("received as a
// new turn").  The server sets steer.uptake for Claude Code stream sessions;
// other harnesses keep the plain "delivered" label.  DOM-free for Node tests.
// Confirmation (T-0741, D-0619): a person's tagged steer is "confirmed" once
// the agent wrote "done: steer <tag>"; after the automatic resends it is
// "not confirmed" and the panel offers Resend (steer.confirm).

/* i18n-ignore-start */
const EN = {
  "session.steer.uptake_pending": "delivered · waiting for the agent to take it in",
  "session.steer.uptake_mid_turn": "received mid-turn",
  "session.steer.uptake_new_turn": "received as a new turn",
  "session.steer.uptake_inferred": "inferred",
  "session.toast.steer_delivered_pending": "Steer delivered; the agent takes it in at its next step",
  "session.steer.confirmed": "confirmed",
  "session.steer.not_confirmed": "not confirmed",
  "session.steer.resend_queued": "resend queued for the next turn",
  "session.steer.resend": "Resend",
};
/* i18n-ignore-end */

const UPTAKE_KEYS = {
  pending: "session.steer.uptake_pending",
  mid_turn: "session.steer.uptake_mid_turn",
  new_turn: "session.steer.uptake_new_turn",
};

// How long a settled steer stays in the queue panel after its uptake is known.
export const UPTAKE_SHOWN_MS = 2 * 60 * 1000;

function translator(t) {
  return (key, vars) => {
    const out = typeof t === "function" ? t(key, vars) : key;
    return out && out !== key ? out : EN[key] || key;
  };
}

/** The uptake label of a delivered steer, or "" when the server did not observe it. */
export function steerUptakeLabel(item = {}, { t } = {}) {
  if (item?.status !== "delivered") return "";
  const tr = translator(t);
  const confirm = CONFIRM_KEYS[item.confirm];
  const key = UPTAKE_KEYS[item.uptake];
  // Older/settled records may have a confirmation state without uptake:
  // still show "not confirmed" so the Resend action is explained.
  if (!key) return confirm ? tr(confirm) : "";
  const label = tr(key);
  const shown = item.uptake !== "pending" && item.uptake_source === "stream" ? `${label} (${tr("session.steer.uptake_inferred")})` : label;
  return confirm ? `${shown} · ${tr(confirm)}` : shown;
}

const CONFIRM_KEYS = {
  confirmed: "session.steer.confirmed",
  not_confirmed: "session.steer.not_confirmed",
  // Legacy T-0800 saved value: explicit unconfirmed, manually resendable.
  unknown: "session.steer.not_confirmed",
  resend_queued: "session.steer.resend_queued",
};

/** A delivered steer the agent did not confirm: the panel offers Resend. */
export function steerCanResend(item = {}) {
  return item?.status === "delivered" && ["not_confirmed", "unknown"].includes(item.confirm);
}

/** Whether the steer queue offers Send now / Retry / Resend for an item. */
export function steerCanAct(item = {}) {
  return item?.status === "queued" || item?.status === "failed" || steerCanResend(item);
}

/** Cache key for composer/queue re-renders: includes confirm and uptake transitions. */
export function steerQueueSignature(queue = [], { withText = false } = {}) {
  return (Array.isArray(queue) ? queue : []).map((item) => (
    `${item.id}:${item.status}:${item.confirm || ""}:${item.uptake || ""}${withText ? `:${String(item.text || "").slice(0, 16)}` : ""}`
  )).join(",");
}

/** Heading key and count for a compact steer queue list. */
export function steerQueueHead(items = []) {
  const list = Array.isArray(items) ? items : [];
  const waiting = list.filter((item) => item.status === "queued").length;
  return waiting > 0
    ? { key: "session.steer.queue_waiting", n: waiting }
    : { key: "session.steer.queue_title", n: list.length };
}

/** The label key of a steer's action button: Resend, Retry (failed), else null. */
export function steerRetryKey(item = {}) {
  if (steerCanResend(item)) return "session.steer.resend";
  return item?.status === "failed" ? "session.steer.retry" : null;
}

/**
 * Steers the queue panel lists: waiting or failed ones, delivered ones whose
 * uptake is still pending, and ones whose uptake settled in the last
 * UPTAKE_SHOWN_MS (so the person sees how the agent took it).
 */
export function steerPanelItems(session = {}, now = Date.now()) {
  // Uptake and confirmation states are Claude Code stream features; other
  // harnesses only show messages that still wait or failed.
  const confirmable = session?.platform === "claude";
  return (session?.steer_queue || []).filter((item) => {
    if (item.status === "queued" || item.status === "failed") return true;
    if (!confirmable) return false;
    // Waiting for the agent's confirmation, or not confirmed: until removed.
    if (item.status === "delivered" && ["pending", "not_confirmed", "resend_queued", "unknown"].includes(item.confirm)) return true;
    if (item.status !== "delivered" || !UPTAKE_KEYS[item.uptake]) return false;
    if (item.uptake === "pending") return true;
    const at = Date.parse(item.uptake_at || "");
    return Number.isFinite(at) && now - at <= UPTAKE_SHOWN_MS;
  });
}

/** The toast key after sending a steer. */
export function steerToastKey(steer = {}) {
  if (steer?.status === "delivered") return steer.uptake === "pending" ? "session.toast.steer_delivered_pending" : "session.toast.steer_delivered";
  return steer?.status === "queued" ? "session.toast.steer_queued" : "session.toast.steer_failed";
}

/** The sidebar queue card: waiting/failed messages plus Claude Code delivered
 *  steers that still need confirmation or a resend (other harnesses show only
 *  waiting/failed records). */
export function pendingSteerItems(session = {}) {
  const confirmable = session?.platform === "claude";
  return (session?.steer_queue || []).filter((item) => item.status === "queued" || item.status === "failed"
    || (confirmable && item.status === "delivered" && ["pending", "not_confirmed", "resend_queued", "unknown"].includes(item.confirm)));
}

/** Whether a queued steer message should start folded in the composer queue panel. */
export function isLongSteerText(text, { maxChars = 160, maxLines = 3 } = {}) {
  const str = String(text ?? "");
  if (!str) return false;
  return str.length > maxChars || str.split(/\r?\n/).length > maxLines;
}
