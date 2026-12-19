// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Resolves the real session id of a token-series entry. Per-model series use a
// unique synthetic id (`<session>::model:<model>`) while `session_id` keeps the
// link to the actual session for navigation, metadata lookup, and deduplication.
export function tokenSeriesSessionId(entry) {
  const sid = entry?.session_id;
  if (typeof sid === "string" && sid) return sid;
  return String(entry?.id || "");
}
