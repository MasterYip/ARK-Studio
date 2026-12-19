// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// APK-aligned History View (`SimpleReviewHistoryActivity` & Web `views/review.js` parity):
// merges ALL handled units (`GET /api/units?tags=needs:accepted,needs:sent-back,needs:decided,needs:dismissed`)
// with `GET /api/needs/history` across the active project or ALL active projects (`/api/projects`),
// filterable by All / Review / Decision / Assigned / Reply.

import { h, clear, relativeTime } from "../dom.js";
import { icon } from "../icons.js";
import { t, hasKey } from "../i18n.js";
import { api, projectApi } from "../api.js";
import { needsOutcomeTags } from "../needs-model.js";
import { mergeHistory, historyTimestampMs } from "../history-model.js";
import { reviewOutcomeLabelKey } from "../review-model.js";
import { extractUnitsArray } from "./feed-bookmarks-view.js";
import { renderAutoApprovalCardStrip } from "../auto-approval-ui.js";

const HISTORY_FILTERS = ["all", "review", "decision", "assigned", "reply"];
const MAX_ALL_PROJECTS = 12;
const SINGLE_PROJECT_LIMIT = 200;
const MULTI_PROJECT_LIMIT = 60;
const MAX_VISIBLE_GROUP_MEMBERS = 4;

function outcomeLabel(entry) {
  const key = entry?.outcome || entry?.state || "";
  if (!key) return "";
  if (entry?.kind === "review" && key === "accepted") {
    const rk = reviewOutcomeLabelKey(key, entry);
    if (rk === "needs.value.approved" && hasKey(rk)) return t(rk);
  }
  const candidates = [
    `history.outcome.${key}`,
    `needs.outcome.${key}`,
    `review.state.${key}`,
  ];
  for (const k of candidates) {
    if (hasKey(k)) return t(k);
  }
  return key;
}

function outcomeTone(entry) {
  const key = entry?.outcome || entry?.state || "";
  if (key === "accepted" || key === "decided" || key === "done" || key === "resolved" || key === "answered") return "ok";
  if (key === "sent-back" || key === "sent_back" || key === "partial") return "warn";
  return "";
}

function kindLabel(entry) {
  if (entry?.sub === "review_group") return hasKey("history.kind.review_group") ? t("history.kind.review_group") : t("mb.kind.review");
  if (entry?.sub === "mention") return t("mb.badge.mention");
  const k = `mb.kind.${entry?.kind || "review"}`;
  return hasKey(k) ? t(k) : String(entry?.kind || "");
}

/**
 * Stateful controller for the History channel panel inside Simple Home (Simple & Full modes).
 */
export function createHistoryPanelController({
  projectScoped = false,
  getCurrentProjectId = () => "",
  getProjectOptions = () => [],
  getSelectedProjects = () => new Set(),
  onOpenUnit,
  getAutoApprovalRecord = null,
  onToast = null,
  onAutoApprovalChanged = null,
} = {}) {
  const root = h("div", { class: "bm-panel hist-panel", "data-hist-panel": "1" });
  let selectedKind = "all";
  let entries = [];
  let loading = false;
  let loadedOnce = false;
  let dirty = false;
  let lastScopeKey = "";
  let errorText = "";
  let loadSeq = 0;
  let refreshTimer = null;
  const expandedGroups = new Set();

  const projectNameMap = () => {
    const map = new Map();
    for (const p of getProjectOptions() || []) {
      const id = String(p?.id || p?.projectId || "").trim();
      if (id) map.set(id, String(p?.name || p?.label || id));
    }
    return map;
  };

  const currentScopeKey = () => {
    if (projectScoped) return `p:${String(getCurrentProjectId() || "")}`;
    const sel = [...(getSelectedProjects() || [])].sort().join(",");
    return `all:${sel}`;
  };

  const resolveProjectList = async () => {
    const names = projectNameMap();
    if (projectScoped) {
      const pid = String(getCurrentProjectId() || "").trim();
      return pid ? [{ id: pid, name: names.get(pid) || pid }] : [{ id: "", name: "" }];
    }
    const sel = getSelectedProjects();
    if (sel && sel.size) {
      return [...sel].slice(0, MAX_ALL_PROJECTS).map((id) => ({ id, name: names.get(id) || id }));
    }
    // Mirror APK SimpleReviewHistoryActivity: query ALL active projects via /api/projects
    // (not just projects with pending Needs-you items).
    try {
      const res = await api.projects();
      const raw = Array.isArray(res?.projects) ? res.projects : (Array.isArray(res?.items) ? res.items : (Array.isArray(res) ? res : []));
      const active = raw
        .filter((p) => p && p.id && p.archived !== true && p.missing !== true)
        .map((p) => ({ id: String(p.id), name: String(p.name || p.title || p.id) }));
      if (active.length) return active.slice(0, MAX_ALL_PROJECTS);
    } catch { /* fall back to known options */ }
    const fallback = [...names.entries()].map(([id, name]) => ({ id, name }));
    if (fallback.length) return fallback.slice(0, MAX_ALL_PROJECTS);
    const pid = String(getCurrentProjectId() || "").trim();
    return pid ? [{ id: pid, name: names.get(pid) || pid }] : [{ id: "", name: "" }];
  };

  const load = async ({ silent = false } = {}) => {
    const seq = ++loadSeq;
    const scopeKey = currentScopeKey();
    if (!silent) {
      loading = true;
      errorText = "";
      render();
    }
    try {
      const projects = await resolveProjectList();
      const outcomeTags = needsOutcomeTags();
      const unitLimit = projects.length <= 1 ? SINGLE_PROJECT_LIMIT : MULTI_PROJECT_LIMIT;
      const settled = await Promise.allSettled(projects.map(async (proj) => {
        const client = proj.id ? projectApi(proj.id) : api;
        const [unitRes, noticeRes] = await Promise.all([
          client.units({ tags: outcomeTags, limit: unitLimit, slim: 1, sort: "outcome" }).catch(() => ({ items: [] })),
          client.needsHistory().catch(() => ({ items: [], review_groups: [] })),
        ]);
        const unitList = extractUnitsArray(unitRes);
        const unitByUid = new Map(unitList.map((u) => [String(u?.uid || ""), u]));
        const noticeList = Array.isArray(noticeRes?.items) ? noticeRes.items : [];
        const groupList = Array.isArray(noticeRes?.review_groups) ? noticeRes.review_groups : [];
        const merged = mergeHistory(unitList, noticeList, groupList) || [];
        return merged.map((entry) => {
          const rawUnit = entry?.sub !== "review_group" && entry?.uid ? unitByUid.get(String(entry.uid)) : null;
          const unitBody = rawUnit
            ? String(rawUnit.review_note || rawUnit.excerpt_plain || rawUnit.excerpt || rawUnit.body || "")
            : "";
          return {
            ...entry,
            body: entry.body || unitBody,
            projectId: proj.id || String(getCurrentProjectId() || ""),
            projectName: proj.name || proj.id || "",
          };
        });
      }));
      if (seq !== loadSeq) return;
      const all = [];
      for (const r of settled) {
        if (r.status === "fulfilled") all.push(...r.value);
      }
      all.sort((a, b) => {
        const atA = a.at || a.outcome_at || a.updated_at || "";
        const atB = b.at || b.outcome_at || b.updated_at || "";
        const diff = historyTimestampMs(atB) - historyTimestampMs(atA);
        return diff !== 0 ? diff : String(atB).localeCompare(String(atA));
      });
      entries = all;
      loadedOnce = true;
      dirty = false;
      lastScopeKey = scopeKey;
      loading = false;
      render();
    } catch (err) {
      if (seq !== loadSeq) return;
      loading = false;
      errorText = err?.message || t("simple_feed.error");
      render();
    }
  };

  const render = () => {
    clear(root);
    const counts = { all: entries.length, review: 0, decision: 0, assigned: 0, reply: 0 };
    for (const e of entries) {
      if (e?.kind && e.kind in counts) counts[e.kind] += 1;
    }

    const chipBar = h("div", { class: "bm-chip-bar", role: "tablist", "aria-label": t("history.tab_title") });
    for (const k of HISTORY_FILTERS) {
      const active = selectedKind === k;
      chipBar.appendChild(h("button", {
        type: "button",
        role: "tab",
        class: `bm-view-chip${active ? " is-active" : ""}`,
        "aria-selected": String(active),
        "data-hist-kind": k,
        onclick: () => { selectedKind = k; render(); },
      }, t(`history.filter.${k}`), h("span", { class: "bm-chip-cnt" }, String(counts[k] || 0))));
    }
    chipBar.appendChild(h("button", {
      type: "button",
      class: "bm-refresh-btn",
      title: t("action.refresh"),
      "aria-label": t("action.refresh"),
      onclick: () => load({ silent: false }),
    }, icon("refresh", "xs")));
    root.appendChild(chipBar);

    if (loading && !loadedOnce) {
      root.appendChild(h("div", { class: "sf-empty" }, icon("refresh", "md"), h("b", null, t("history.loading"))));
      return;
    }
    if (errorText) {
      root.appendChild(h("div", { class: "sf-empty" }, icon("alert", "md"), h("b", null, errorText)));
      return;
    }

    const shown = selectedKind === "all" ? entries : entries.filter((e) => e.kind === selectedKind);
    if (!shown.length) {
      root.appendChild(h("div", { class: "sf-empty" },
        icon("clock", "md"),
        h("b", null, t("history.empty_title")),
        h("p", { class: "muted" }, t("history.empty_hint"))));
      return;
    }

    const list = h("div", { class: "bm-card-list" });
    for (const e of shown) {
      const isGroup = e.sub === "review_group";
      const uid = String(e.uid || e.unit?.uid || "");
      const title = String(e.title || e.unit?.title || uid);
      const excerpt = String(e.body || e.excerpt || e.unit?.excerpt || "").replace(/\s+/g, " ").trim().slice(0, 180);
      const who = String(e.whoName || e.who_label || e.who_name || e.who || "").trim();
      const out = outcomeLabel(e);
      const tone = outcomeTone(e);
      const ts = e.at || e.updated_at || e.unit?.updated_at || "";
      const members = isGroup && Array.isArray(e.members) ? e.members : [];
      const groupKey = String(e.key || `${e.projectId}:${uid}:${ts}`);
      const isExpanded = isGroup && expandedGroups.has(groupKey);

      const openMember = (m) => {
        const mUid = String(m?.uid || "").trim();
        if (!mUid) return;
        onOpenUnit?.({
          kind: "node",
          targetKind: "unit",
          uid: mUid,
          unitUid: mUid,
          projectId: e.projectId,
          title: String(m?.title || mUid),
        });
      };

      const aaRec = typeof getAutoApprovalRecord === "function"
        ? getAutoApprovalRecord(
          isGroup
            ? { targetKind: "review_group", reviewGroupId: e.reviewGroupId || uid, uid: e.reviewGroupId || uid, projectId: e.projectId }
            : { unitUid: uid, projectId: e.projectId },
        )
        : null;
      const aaStrip = aaRec ? renderAutoApprovalCardStrip(aaRec, {
        projectId: e.projectId || getCurrentProjectId() || "",
        toast: onToast,
        onChanged: () => { load({ silent: true }); onAutoApprovalChanged?.(); },
      }) : null;

      let membersBar = null;
      if (isGroup && members.length) {
        const visibleMembers = isExpanded ? members : members.slice(0, MAX_VISIBLE_GROUP_MEMBERS);
        const hiddenCount = members.length - visibleMembers.length;
        membersBar = h("div", { class: "hist-members" },
          ...visibleMembers.map((m) => {
            const mOut = String(m?.outcome || "");
            const mTone = mOut === "sent-back" || mOut === "sent_back" ? "warn" : (mOut === "accepted" ? "ok" : "");
            const mGlyph = mTone === "warn" ? "↩" : (mTone === "ok" ? "✓" : "");
            const mLabel = m?.title ? `${m.uid} · ${m.title}` : m.uid;
            return h("button", {
              type: "button",
              class: `hist-member-pill${mTone ? ` is-${mTone}` : ""}`,
              title: mLabel,
              "data-member-uid": m.uid,
              onclick: (ev) => {
                ev.stopPropagation();
                openMember(m);
              },
            },
              h("span", { class: "hist-member-uid" }, m.uid),
              mGlyph ? h("span", { class: "hist-member-mark", "aria-hidden": "true" }, mGlyph) : null);
          }),
          hiddenCount > 0 ? h("button", {
            type: "button",
            class: "hist-member-pill is-more",
            onclick: (ev) => {
              ev.stopPropagation();
              expandedGroups.add(groupKey);
              render();
            },
          }, t("history.group_more_members", { n: hiddenCount })) : null,
          isExpanded && members.length > MAX_VISIBLE_GROUP_MEMBERS ? h("button", {
            type: "button",
            class: "hist-member-pill is-more",
            onclick: (ev) => {
              ev.stopPropagation();
              expandedGroups.delete(groupKey);
              render();
            },
          }, t("history.group_collapse_members")) : null);
      }

      list.appendChild(h("article", {
        class: `bm-card hist-card${isGroup ? " is-group" : ""}`,
        "data-hist-uid": uid,
        ...(isGroup ? { "data-hist-group": e.reviewGroupId || uid } : {}),
        onclick: () => {
          if (isGroup) {
            if (members.length > MAX_VISIBLE_GROUP_MEMBERS && !isExpanded) {
              expandedGroups.add(groupKey);
              render();
              return;
            }
            if (members.length) openMember(members[0]);
            return;
          }
          if (!uid) return;
          onOpenUnit?.({
            kind: "node",
            targetKind: "unit",
            uid,
            unitUid: uid,
            projectId: e.projectId,
            title,
            ...(e.kind === "reply" && e.commentId != null ? { focusCommentId: e.commentId, replyId: e.commentId } : {}),
          });
        },
      },
        h("div", { class: "bm-card-head" },
          h("div", { class: "bm-card-meta" },
            !projectScoped && e.projectName ? h("span", { class: "bm-pill is-proj" }, e.projectName) : null,
            h("span", { class: `bm-pill is-kind kind-${e.kind || "review"}${isGroup ? " is-group" : ""}` }, kindLabel(e)),
            out ? h("span", { class: `bm-pill ${tone ? `is-${tone}` : ""}`.trim() }, out) : null,
            uid ? h("span", { class: "bm-uid" }, uid) : null,
            isGroup && members.length ? h("span", { class: "bm-pill" }, t("history.group_members_count", { n: members.length })) : null,
            who ? h("span", { class: "bm-who" }, who) : null,
            ts ? h("span", { class: "bm-time" }, relativeTime(ts)) : null)),
        h("div", { class: "bm-card-title" }, title),
        excerpt ? h("div", { class: "bm-card-excerpt" }, excerpt) : null,
        membersBar,
        aaStrip));
    }
    root.appendChild(list);
  };

  const invalidate = () => {
    if (!loadedOnce) return;
    dirty = true;
    if (!root.isConnected) return;
    if (refreshTimer) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      if (!root.isConnected) return;
      dirty = false;
      load({ silent: true });
    }, 150);
  };

  return {
    element: root,
    ensureLoaded: () => {
      const scopeKey = currentScopeKey();
      const scopeChanged = scopeKey !== lastScopeKey;
      if ((!loadedOnce || dirty || scopeChanged) && !loading) {
        const silent = loadedOnce && !scopeChanged;
        dirty = false;
        load({ silent });
      } else {
        render();
      }
    },
    invalidate,
    refresh: ({ silent = true } = {}) => {
      dirty = false;
      return load({ silent });
    },
    render,
  };
}
