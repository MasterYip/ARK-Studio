// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure grouping, duplicate-session aggregation, and stale-token selection helpers
// for Settings › Personal › Agent access (T-1053). No DOM or network.

/* i18n-ignore-start */
export const SESSION_PREFIX = "ARK session ";
const STARTER_PREFIX = "Home starter prompt";
/* i18n-ignore-end */
const SESSION_ID_RE = /^ARK session\s+(s_[A-Za-z0-9]+)\b/;
const DAY_MS = 86400 * 1000;

export function classifyAgentToken(item) {
  const label = String(item?.label || "").trim();
  const m = label.match(SESSION_ID_RE);
  if (m) return { kind: "session", sessionId: m[1] };
  if (label.startsWith(SESSION_PREFIX)) return { kind: "session", sessionId: label.slice(SESSION_PREFIX.length).trim() };
  if (label.startsWith(STARTER_PREFIX)) {
    const scope = label.replace(/\s+[–-]\s+\d{4}-\d{2}-\d{2}$/, "");
    return { kind: "starter", sessionId: "", starterScope: scope };
  }
  return { kind: "personal", sessionId: "", starterScope: "" };
}

function tokenTimeMs(item) {
  const raw = item?.last_used_at || item?.created_at || "";
  const ts = Date.parse(raw);
  return Number.isFinite(ts) ? ts : 0;
}

function matchesQuery(item, cls, q) {
  if (!q) return true;
  const hay = `${item?.label || ""} ${item?.prefix || ""} ${cls.sessionId || ""}`.toLowerCase();
  return hay.includes(q);
}

export function groupAgentTokens(tokens = [], { query = "", hideExpired = false } = {}) {
  const q = String(query || "").trim().toLowerCase();
  const personal = [];
  const starter = [];
  const session = [];
  const bySession = new Map();

  for (const item of tokens || []) {
    if (hideExpired && item?.expired) continue;
    const cls = classifyAgentToken(item);
    if (!matchesQuery(item, cls, q)) continue;
    if (cls.kind === "personal") {
      personal.push(item);
    } else if (cls.kind === "starter") {
      starter.push(item);
    } else {
      session.push(item);
      const key = cls.sessionId || String(item?.label || item?.id || "");
      if (!bySession.has(key)) bySession.set(key, []);
      bySession.get(key).push(item);
    }
  }

  const byNewest = (a, b) => tokenTimeMs(b) - tokenTimeMs(a);
  personal.sort(byNewest);
  starter.sort(byNewest);
  session.sort(byNewest);

  const sessionGroups = [...bySession.entries()]
    .map(([sessionId, items]) => {
      const sorted = [...items].sort(byNewest);
      return {
        sessionId,
        label: sorted[0]?.label || `${SESSION_PREFIX}${sessionId}`,
        tokens: sorted,
        latestAt: sorted[0]?.last_used_at || sorted[0]?.created_at || "",
        allExpired: sorted.every((t) => Boolean(t?.expired)),
      };
    })
    .sort((a, b) => tokenTimeMs(b.tokens[0]) - tokenTimeMs(a.tokens[0]));

  return { personal, starter, session, sessionGroups };
}

export function staleCandidateTokens(
  tokens = [],
  { days = 90, includeExpired = true, sessionOnly = true, includePersonal = false, nowMs = Date.now() } = {},
) {
  const cutoffMs = nowMs - Math.max(1, Number(days) || 90) * DAY_MS;
  // Keep the newest token per starter scope safe unless it is already expired.
  const newestStarterId = new Map();
  for (const item of tokens || []) {
    const cls = classifyAgentToken(item);
    if (cls.kind !== "starter") continue;
    const prev = newestStarterId.get(cls.starterScope);
    if (!prev || tokenTimeMs(item) > tokenTimeMs(prev)) newestStarterId.set(cls.starterScope, item);
  }
  const protectedStarterIds = new Set([...newestStarterId.values()].map((item) => item.id));

  return (tokens || [])
    .filter((item) => {
      const cls = classifyAgentToken(item);
      if (sessionOnly && cls.kind !== "session") return false;
      if (cls.kind === "personal" && !includePersonal) return false;
      if (cls.kind === "starter" && protectedStarterIds.has(item.id) && !item.expired) return false;
      if (includeExpired && item.expired) return true;
      const last = tokenTimeMs(item);
      return last > 0 && last <= cutoffMs;
    })
    .sort((a, b) => tokenTimeMs(a) - tokenTimeMs(b));
}
