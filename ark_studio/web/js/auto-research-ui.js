// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Zero-intrusion Auto-Research / RRSI Web UI (T-0713):
//   - 4-element setup modal with preset templates
//   - compact live status strip & collapsible per-round cards (hidden 0px when off)
//   - inline SVG convergence curve for ```ark-metrics blocks with S* envelope

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import {
  AUTO_RESEARCH_POLL_MS,
  buildConvergenceSeries,
  buildRoundCardDetails,
  fmtScore,
  isAutoResearchNonTerminal,
  parseArkMetricsBlocks,
  sessionOwnsAutoResearch,
  statusTone,
} from "./auto-research-model.js";
import { openAutoResearchSetupModal } from "./auto-research-setup-modal.js";

export { openAutoResearchSetupModal };

const SESSION_UID_STORE_KEY = "ark.ar.sessionUid.v1";
const memSessionUids = new Map();
const sessionOwnershipCache = new Map();
const activeHosts = new Set();
let globalListenerBound = false;

function readSessionUidMap() {
  try {
    const raw = typeof sessionStorage !== "undefined" ? sessionStorage.getItem(SESSION_UID_STORE_KEY) : null;
    const p = raw ? JSON.parse(raw) : {};
    return p && typeof p === "object" && !Array.isArray(p) ? p : {};
  } catch { return {}; }
}

function writeSessionUidMap(map) {
  try { if (typeof sessionStorage !== "undefined") sessionStorage.setItem(SESSION_UID_STORE_KEY, JSON.stringify(map)); } catch { /* ignore */ }
}

export function rememberSessionAutoResearchUid(sessionId, uid) {
  const sid = String(sessionId || "").trim(), clean = String(uid || "").trim();
  if (!sid || !clean) return;
  memSessionUids.set(sid, clean);
  const map = readSessionUidMap();
  map[sid] = clean;
  writeSessionUidMap(map);
}

export function recallSessionAutoResearchUid(sessionId) {
  const sid = String(sessionId || "").trim();
  if (!sid) return "";
  if (memSessionUids.has(sid)) return memSessionUids.get(sid);
  const val = String(readSessionUidMap()[sid] || "").trim();
  if (val) memSessionUids.set(sid, val);
  return val;
}

export function forgetSessionAutoResearchUid(sessionId) {
  const sid = String(sessionId || "").trim();
  if (!sid) return;
  memSessionUids.delete(sid);
  const map = readSessionUidMap();
  if (sid in map) { delete map[sid]; writeSessionUidMap(map); }
}

function resolveSessionAutoResearchUid(session) {
  const direct = String(session?.task_ref || "").trim();
  if (direct) return { uid: direct, fromHint: false };
  const hint = recallSessionAutoResearchUid(session?.id);
  return hint ? { uid: hint, fromHint: true } : { uid: "", fromHint: false };
}

function emitAutoResearchChanged(detail = {}) {
  if (typeof window !== "undefined" && typeof window.dispatchEvent === "function" && typeof CustomEvent === "function") {
    window.dispatchEvent(new CustomEvent("ark:auto-research-changed", { detail }));
  }
}

function sweepHosts(now = Date.now()) {
  for (const entry of [...activeHosts]) {
    if (!entry.host.isConnected && (entry.seenConnected || now - entry.createdAt > 5000)) {
      entry.dispose();
      activeHosts.delete(entry);
    } else if (entry.host.isConnected) entry.seenConnected = true;
  }
}

function registerHost(entry) {
  sweepHosts();
  activeHosts.add(entry);
  if (!globalListenerBound && typeof window !== "undefined" && typeof window.addEventListener === "function") {
    globalListenerBound = true;
    window.addEventListener("ark:auto-research-changed", (ev) => {
      sweepHosts();
      for (const item of [...activeHosts]) item.onChanged(ev);
    });
  }
}

function isCrossProjectSessionRef(ctx, session) {
  const projId = String(ctx?.S?.project?.id || "").trim();
  const sessProjId = String(session?.project_id || session?.project?.id || "").trim();
  return Boolean(projId && sessProjId && projId !== sessProjId);
}

function isModeRrsiActive(entry) {
  if (!entry?.owned) return false;
  const st = String(entry.status || "").trim().toLowerCase();
  return st !== "paused" && isAutoResearchNonTerminal({ status: st });
}

const SVG_NS = "http://www.w3.org/2000/svg";

function svgEl(tag, attrs = {}, text = "") {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v != null) el.setAttribute(k, String(v));
  }
  if (text) el.textContent = text;
  return el;
}

function statusText(status) {
  const key = `auto_research.status.${String(status || "idle").toLowerCase()}`;
  const label = t(key);
  return label === key ? String(status || "idle") : label;
}

function verdictBadge(verdict) {
  const v = String(verdict || "pending").toLowerCase();
  if (v === "keep" || v === "accepted") return h("span", { class: "ar-verdict is-keep" }, t("auto_research.verdict.keep"));
  if (v === "discard" || v === "rejected") return h("span", { class: "ar-verdict is-discard" }, t("auto_research.verdict.discard"));
  if (v === "escalate" || v === "escalate_human") return h("span", { class: "ar-verdict is-escalate" }, t("auto_research.verdict.escalate"));
  if (v === "rolled_back") return h("span", { class: "ar-verdict is-muted" }, t("auto_research.verdict.rolled_back"));
  return h("span", { class: "ar-verdict is-muted" }, v);
}

/**
 * Render a lightweight inline SVG convergence chart with per-round Keep/Discard
 * markers, the best-so-far envelope S*, and optional target threshold line.
 */
export function renderConvergenceChart(entries, opts = {}) {
  const initial = buildConvergenceSeries(entries, opts);
  if (!initial) return null;
  let showDiscarded = Boolean(opts.includeDiscarded);
  const card = h("div", { class: "ar-chart-card", "data-ar-chart": "1" });
  const W = 440, H = 148, padL = 44, padR = 16, padT = 14, padB = 24;
  const plotW = W - padL - padR, plotH = H - padT - padB;
  const draw = (series = buildConvergenceSeries(entries, { ...opts, includeDiscarded: showDiscarded })) => {
    if (!series) return;
    const dirLabel = t(series.direction === "lower_is_better" ? "auto_research.dir.lower" : "auto_research.dir.higher");
    const toggleBtn = series.discardedCount > 0 ? h("button", {
      class: "ar-chart-toggle", type: "button", "data-ar-chart-toggle": "1",
      "aria-pressed": String(showDiscarded),
      onclick: () => { showDiscarded = !showDiscarded; draw(); },
    }, t(showDiscarded ? "auto_research.chart.hide_discarded" : "auto_research.chart.hidden_discarded", { n: series.discardedCount })) : null;
    const legacyHint = opts.metricsSource === "markdown" && Number(opts.legacyMetricsCount) > 0
      ? h("span", { class: "ar-chart-legacy", "data-ar-legacy-hint": "1" }, t("auto_research.chart.legacy_filtered", { n: Number(opts.legacyMetricsCount) }))
      : null;
    const head = h("div", { class: "ar-chart-head" },
      h("span", { class: "ar-chart-title" }, `${t("auto_research.chart.title")} · ${series.metric}`),
      h("div", { class: "ar-chart-head-right" },
        legacyHint,
        h("span", { class: "ar-chart-meta" }, `${dirLabel} · S* ${fmtScore(series.bestScore)}`),
        toggleBtn));
    if (!series.points.length) {
      card.replaceChildren(head, h("div", { class: "ar-chart-empty" }, t("auto_research.chart.all_discarded", { n: series.discardedCount })));
      return;
    }
    const n = series.points.length;
    const xAt = (i) => (n <= 1 ? padL + plotW / 2 : padL + (i / (n - 1)) * plotW);
    const yAt = (v) => padT + ((series.maxY - v) / (series.maxY - series.minY || 1)) * plotH;
    const svg = svgEl("svg", { class: "ar-chart-svg", viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": t("auto_research.chart.aria", { metric: series.metric }) });
    for (let i = 0; i <= 2; i++) {
      const val = series.minY + ((series.maxY - series.minY) * (2 - i)) / 2;
      const y = padT + (plotH * i) / 2;
      svg.appendChild(svgEl("line", { class: "ar-chart-grid", x1: padL, y1: y, x2: W - padR, y2: y }));
      svg.appendChild(svgEl("text", { class: "ar-chart-axis", x: padL - 6, y: y + 3, "text-anchor": "end" }, fmtScore(val)));
    }
    if (series.targetScore != null) {
      const ty = yAt(series.targetScore);
      svg.appendChild(svgEl("line", { class: "ar-chart-target", x1: padL, y1: ty, x2: W - padR, y2: ty }));
      svg.appendChild(svgEl("text", { class: "ar-chart-target-lbl", x: W - padR, y: Math.max(padT + 9, ty - 4), "text-anchor": "end" }, `${t("auto_research.chart.target")} ${fmtScore(series.targetScore)}`));
    }
    if (n > 1) {
      svg.appendChild(svgEl("polyline", { class: "ar-chart-raw", fill: "none", points: series.points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.score).toFixed(1)}`).join(" ") }));
      svg.appendChild(svgEl("polyline", { class: "ar-chart-env", fill: "none", points: series.points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.best).toFixed(1)}`).join(" ") }));
    }
    series.points.forEach((p, i) => {
      const cx = xAt(i), cy = yAt(p.score);
      const cls = p.verdict === "keep" || p.verdict === "accepted" ? "ar-dot-keep" : p.verdict === "escalate" || p.verdict === "escalate_human" ? "ar-dot-escalate" : "ar-dot-discard";
      const dot = svgEl("circle", { class: `ar-chart-dot ${cls}`, cx: cx.toFixed(1), cy: cy.toFixed(1), r: 4 });
      dot.appendChild(svgEl("title", {}, `R${p.round}: ${fmtScore(p.score)} (${p.verdict})`));
      svg.appendChild(dot);
      if (n <= 12 || i === 0 || i === n - 1 || i % Math.ceil(n / 6) === 0) {
        svg.appendChild(svgEl("text", { class: "ar-chart-axis", x: cx.toFixed(1), y: H - 6, "text-anchor": "middle" }, `R${p.round}`));
      }
    });
    card.replaceChildren(head, svg);
  };
  draw(initial);
  return card;
}

/**
 * Render an inline convergence chart directly from a unit's markdown body when
 * it contains fenced ```ark-metrics JSON blocks (zero extra network requests).
 */
export function buildBodyMetricsChart(unit) {
  if (!unit?.body) return null;
  const entries = parseArkMetricsBlocks(unit.body);
  if (!entries.length) return null;
  return renderConvergenceChart(entries);
}

/**
 * Menu entry for unit-menu.js (only for task & experiment units).
 */
export function autoResearchLaunchAction(ctx, getTask) {
  return {
    label: t("auto_research.launch.toggle"),
    ghost: true,
    close: false,
    onClick: () => {
      const u = getTask?.();
      if (!u) { ctx?.toast?.(t("auto_research.setup.invalid", { fields: "task" }), "err"); return; }
      openAutoResearchSetupModal(ctx, u);
    },
  };
}

export function autoResearchMenuItem(ctx, unit) {
  if (!unit || ctx?.crossProject) return null;
  if (unit.type !== "task" && unit.type !== "experiment") return null;
  return {
    id: "auto-research-setup",
    label: t("auto_research.menu.enable"),
    icon: "activity",
    onClick: () => openAutoResearchSetupModal(ctx, unit),
  };
}

function findUnitByUid(ctx, uid) {
  const list = Array.isArray(ctx?.S?.units) ? ctx.S.units : [];
  return list.find((u) => String(u?.uid || u?.id || "") === uid) || { uid, id: uid, type: "task" };
}

async function openSetupForBoundUid(ctx, uid, session, onChanged) {
  const unit = findUnitByUid(ctx, uid);
  let existingRun = null;
  try {
    const data = await api.autoResearchGet(uid);
    existingRun = data?.run || null;
  } catch {
    // Allow opening setup modal cleanly even if no run exists yet.
  }
  openAutoResearchSetupModal(ctx, unit, existingRun, (res) => {
    if (session?.id && res?.run) {
      rememberSessionAutoResearchUid(session.id, uid);
      sessionOwnershipCache.set(session.id, { uid, owned: true, status: res.run.status || "proposing" });
    }
    if (typeof onChanged === "function") onChanged(res);
  }, { sessionId: String(session?.id || "").trim() });
}

function openBindUnitGuideModal(ctx, session, onChanged) {
  let selectedUid = "";
  const filterBindable = (rows) => rows.filter((u) => u && !u.archived && (u.type === "task" || u.type === "experiment"));
  let units = filterBindable(Array.isArray(ctx?.S?.units) ? ctx.S.units : []);
  const searchIn = h("input", { class: "input", type: "search", placeholder: t("auto_research.bind.search_placeholder"), "aria-label": t("auto_research.bind.search_label") });
  const listEl = h("div", { class: "ar-bind-list" });
  const titleIn = h("input", { class: "input", type: "text", placeholder: t("auto_research.bind.create_placeholder"), "aria-label": t("auto_research.bind.create_label") });
  const errBox = h("div", { class: "ar-form-error", hidden: true });
  const renderList = () => {
    const q = String(searchIn.value || "").trim().toLowerCase();
    const filtered = units.filter((u) => !q || `${u.uid || ""} ${u.title || ""}`.toLowerCase().includes(q)).slice(0, 30);
    if (!filtered.length) { listEl.replaceChildren(h("div", { class: "ar-bind-empty" }, t("auto_research.bind.empty"))); return; }
    listEl.replaceChildren(...filtered.map((u) => {
      const uid = String(u.uid || u.id || "");
      return h("button", {
        class: `ar-bind-item${uid === selectedUid ? " is-selected" : ""}`, type: "button", "data-ar-bind-uid": uid,
        onclick: () => { selectedUid = uid; errBox.hidden = true; renderList(); },
      }, h("span", { class: "mono ar-bind-uid" }, uid), h("span", { class: "ar-bind-title" }, u.title || uid), h("span", { class: "ar-bind-type" }, t(u.type === "experiment" ? "type.experiment" : "type.task")));
    }));
  };
  searchIn.addEventListener("input", renderList);
  renderList();
  if (!units.length && typeof api.units === "function") {
    api.units({ archived: 0 }).then((res) => {
      units = filterBindable(Array.isArray(res?.units) ? res.units : (Array.isArray(res) ? res : []));
      renderList();
    }).catch(() => {});
  }
  const createAndProceed = async (modal) => {
    const title = String(titleIn.value || "").trim();
    if (!title) return false;
    try {
      const res = await api.createUnit({ type: "task", title, status: "active" });
      const created = res?.unit || res;
      const uid = String(created?.uid || created?.id || "").trim();
      if (!uid) throw new Error(t("auto_research.bind.create_failed"));
      if (Array.isArray(ctx?.S?.units) && !ctx.S.units.some((u) => u.uid === uid)) ctx.S.units.unshift(created);
      modal.close();
      openAutoResearchSetupModal(ctx, created, null, (startRes) => {
        if (session?.id && startRes?.run) {
          rememberSessionAutoResearchUid(session.id, uid);
          sessionOwnershipCache.set(session.id, { uid, owned: true, status: startRes.run.status || "proposing" });
        }
        if (typeof onChanged === "function") onChanged(startRes);
      }, { sessionId: String(session?.id || "").trim() });
      return true;
    } catch (err) {
      errBox.textContent = err?.message || t("auto_research.bind.create_failed");
      errBox.hidden = false;
      return false;
    }
  };
  const body = h("div", { class: "ar-modal-body" },
    h("p", { class: "ar-lead" }, t("auto_research.bind.lead")),
    h("div", { class: "ar-group-title" }, t("auto_research.bind.existing_group")),
    searchIn, listEl,
    h("div", { class: "ar-group-title" }, t("auto_research.bind.create_group")),
    h("div", { class: "ar-bind-create" }, titleIn,
      h("button", { class: "btn sm ghost", type: "button", onclick: () => { createAndProceed(modal); } }, t("auto_research.bind.create_btn"))),
    errBox);
  const modal = openModal({
    title: t("auto_research.bind.title"),
    body,
    actions: [
      { label: t("action.cancel"), onClick: () => modal.close() },
      {
        label: t("auto_research.bind.continue"), primary: true,
        onClick: async () => {
          if (selectedUid) { errBox.hidden = true; modal.close(); await openSetupForBoundUid(ctx, selectedUid, session, onChanged); return true; }
          if (String(titleIn.value || "").trim()) return createAndProceed(modal);
          errBox.textContent = t("auto_research.bind.required");
          errBox.hidden = false;
          return false;
        },
      },
    ],
  });
}

/**
 * Shared flow invoked when switching a session's Mode control to RRSI:
 *   - bound task_ref (or remembered session-bound uid): query current run and open setup modal directly
 *   - unbound session: open guide modal to pick an existing task/experiment or create a task first
 */
export async function openSessionAutoResearchFlow(ctx, session, { onChanged = null } = {}) {
  if (!session?.id || isCrossProjectSessionRef(ctx, session)) return;
  const { uid } = resolveSessionAutoResearchUid(session);
  if (uid) { await openSetupForBoundUid(ctx, uid, session, onChanged); return; }
  openBindUnitGuideModal(ctx, session, onChanged);
}

/**
 * Compact Mode <select> (`Normal` / `RRSI`) shared by session-sidebar.js and session-workspace.js.
 */
export function buildSessionModeSelect(ctx, session, { className = "sw-select sw-mode-select", crossProject = false, onChanged = null } = {}) {
  const sid = String(session?.id || "").trim();
  const isCross = Boolean(crossProject || isCrossProjectSessionRef(ctx, session));
  const currentMode = isModeRrsiActive(sid ? sessionOwnershipCache.get(sid) : null) ? "rrsi" : "normal";
  const rrsiOpt = h("option", {
    value: "rrsi", selected: currentMode === "rrsi", disabled: isCross,
    title: isCross ? t("auto_research.mode.cross_project_hint") : undefined,
  }, t("auto_research.mode.rrsi"));
  const sel = h("select", {
    class: className, "aria-label": t("auto_research.mode.label"),
    title: isCross ? t("auto_research.mode.cross_project_hint") : t("auto_research.mode.title"),
    "data-session-mode-select": sid,
    onchange: async (event) => {
      if (event.target.value === "rrsi") {
        sel.value = currentMode;
        if (!isCross) await openSessionAutoResearchFlow(ctx, session, { onChanged });
        return;
      }
      const live = sid ? sessionOwnershipCache.get(sid) : null;
      if (live?.uid && isModeRrsiActive(live)) {
        try {
          await api.autoResearchAction(live.uid, "pause", {});
          sessionOwnershipCache.set(sid, { ...live, status: "paused" });
          toast(t("auto_research.mode.paused_normal"), "ok");
          emitAutoResearchChanged({ uid: live.uid, sessionId: sid });
          if (typeof onChanged === "function") onChanged();
        } catch (err) {
          sel.value = "rrsi";
          toast(err?.message || t("auto_research.toast.error"), "err");
        }
      }
    },
  }, h("option", { value: "normal", selected: currentMode === "normal" }, t("auto_research.mode.normal")), rrsiOpt);
  return sel;
}

function mountAutoResearchHost(ctx, { uid, unit = null, session = null, sessionMode = false, fromHint = false } = {}) {
  const sid = String(session?.id || "").trim();
  const host = h("div", {
    class: `ar-strip-host${sessionMode ? " is-session" : ""}`,
    "data-ar-host": uid,
    ...(sessionMode ? { "data-ar-session-host": sid } : {}),
    hidden: true,
  });
  if (!uid) return host;

  let expanded = false;
  let pollTimer = null;
  let disposed = false;

  const stopPoll = () => {
    if (pollTimer != null) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  };

  const entry = {
    host,
    createdAt: Date.now(),
    seenConnected: Boolean(host.isConnected),
    onChanged: (ev) => {
      if (disposed) return;
      if (!ev?.detail?.uid || ev.detail.uid === uid || (sessionMode && ev.detail.sessionId === sid)) load();
    },
    dispose: () => {
      disposed = true;
      stopPoll();
    },
  };

  const syncPoll = (run) => {
    if (disposed) return;
    if (host.isConnected && isAutoResearchNonTerminal(run)) {
      entry.seenConnected = true;
      if (pollTimer == null) {
        pollTimer = setInterval(() => {
          if (disposed || !host.isConnected) {
            entry.dispose();
            activeHosts.delete(entry);
            return;
          }
          load();
        }, AUTO_RESEARCH_POLL_MS);
      }
    } else {
      stopPoll();
    }
  };

  const paint = (data) => {
    const run = data?.run || null;
    const rounds = Array.isArray(data?.rounds) ? data.rounds : [];
    const metrics = Array.isArray(data?.metrics) ? data.metrics : [];

    if (sessionMode) {
      const owned = sessionOwnsAutoResearch(session, run, rounds);
      if (sid) sessionOwnershipCache.set(sid, { uid, owned, status: run?.status || "" });
      if (!owned) {
        if (fromHint && sid) forgetSessionAutoResearchUid(sid);
        host.hidden = true;
        host.replaceChildren();
        stopPoll();
        return;
      }
    } else if (!run && !metrics.length) {
      host.hidden = true;
      host.replaceChildren();
      stopPoll();
      return;
    }

    host.hidden = false;
    const nodes = [];
    const targetUnit = unit || findUnitByUid(ctx, uid);

    if (run) {
      const cfg = run.config || {};
      const maxR = cfg.budget?.max_rounds || 10;
      const curR = run.current_round || 0;
      const pct = Math.max(0, Math.min(100, Math.round((curR / maxR) * 100)));
      const tone = statusTone(run.status);
      const isPaused = run.status === "paused" || run.status === "waiting_human";
      const isTerminal = run.status === "stopped" || run.status === "completed";

      const act = async (action, msgKey) => {
        try {
          await api.autoResearchAction(uid, action, {});
          toast(t(msgKey), "ok");
          emitAutoResearchChanged({ uid, sessionId: sid });
          load();
        } catch (err) {
          toast(err?.message || t("auto_research.toast.error"), "err");
        }
      };

      const scoreSummary = cfg.target_score != null
        ? `${fmtScore(run.incumbent_score)} → ${fmtScore(cfg.target_score)}`
        : `${fmtScore(run.incumbent_score)} (S* ${fmtScore(run.best_score)})`;

      const controls = h("div", { class: "ar-strip-actions" },
        !isTerminal && !isPaused ? h("button", { class: "btn sm ghost", type: "button", onclick: () => act("pause", "auto_research.toast.paused") }, t("auto_research.action.pause")) : null,
        isPaused ? h("button", { class: "btn sm primary", type: "button", onclick: () => act("resume", "auto_research.toast.resumed") }, t("auto_research.action.resume")) : null,
        !isTerminal ? h("button", { class: "btn sm ghost is-danger", type: "button", onclick: () => act("stop", "auto_research.toast.stopped") }, t("auto_research.action.stop")) : null,
        rounds.some((r) => r.verdict === "keep")
          ? h("button", { class: "btn sm ghost", type: "button", onclick: () => act("rollback", "auto_research.toast.rolled_back") }, t("auto_research.action.rollback"))
          : null,
        h("button", {
          class: "btn sm ghost", type: "button",
          onclick: () => openAutoResearchSetupModal(ctx, targetUnit, run, () => load(), sessionMode ? { sessionId: sid } : {}),
        }, t("auto_research.action.config")));

      const strip = h("div", { class: `ar-strip is-${tone}`, "data-ar-strip": run.run_id },
        h("div", { class: "ar-strip-main" },
          h("span", { class: `ar-status-dot is-${tone}` }),
          h("strong", null, t("auto_research.strip.round", { cur: curR, max: maxR })),
          h("span", { class: "ar-sep" }, "·"),
          h("span", { class: "mono ar-score" }, `${cfg.metric || t("auto_research.setup.metric")} ${scoreSummary}`),
          h("span", { class: "ar-sep" }, "·"),
          h("span", { class: `ar-phase is-${tone}` }, statusText(run.status)),
          sessionMode ? h("button", {
            class: "ar-branch mono ar-unit-link", type: "button",
            onclick: () => ctx?.openUnit?.(uid),
          }, t("auto_research.bind.linked_badge", { uid })) : null,
          run.worktree_branch ? h("span", { class: "ar-branch mono" }, run.worktree_branch) : null),
        h("div", {
          class: "ar-progress",
          role: "progressbar",
          "aria-label": t("auto_research.strip.progress_aria", { cur: curR, max: maxR }),
          "aria-valuemin": "0",
          "aria-valuemax": String(maxR),
          "aria-valuenow": String(curR),
        }, h("span", { class: `ar-progress-fill is-${tone}`, style: { width: `${pct}%` } })),
        controls);
      nodes.push(strip);

      if (run.stop_reason) {
        nodes.push(h("div", { class: "ar-stop-note" },
          run.decision_uid
            ? h("button", { class: "link", type: "button", onclick: () => ctx?.openUnit?.(run.decision_uid) }, `${run.decision_uid}: `)
            : null,
          run.stop_reason));
      }

      if (rounds.length) {
        const toggleBtn = h("button", {
          class: "link ar-rounds-toggle", type: "button",
          onclick: () => { expanded = !expanded; paint(data); },
        }, icon("chevron", "sm"), t(expanded ? "auto_research.rounds.hide" : "auto_research.rounds.show", { n: rounds.length }));
        nodes.push(toggleBtn);

        if (expanded) {
          const list = h("div", { class: "ar-rounds-list" },
            ...rounds.slice().reverse().map((rd) => {
              const info = buildRoundCardDetails(rd);
              const meta = [
                info.gpuJobId ? h("span", { class: "mono ar-round-chip", "data-ar-gpu-job": info.gpuJobId }, info.gpuJobId) : null,
                info.changedFilesCount > 0 ? h("span", { class: "ar-round-chip" }, t("auto_research.rounds.files_changed", { n: info.changedFilesCount })) : null,
                info.gpuHours ? h("span", { class: "mono ar-round-chip" }, info.gpuHours) : null,
                info.tokensSpent ? h("span", { class: "mono ar-round-chip" }, info.tokensSpent) : null,
              ].filter(Boolean);
              return h("div", { class: "ar-round-card" },
                h("div", { class: "ar-round-head" },
                  h("strong", null, `R${rd.round_index}`),
                  h("span", { class: "mono" }, rd.variant || ""),
                  verdictBadge(rd.verdict),
                  rd.score != null ? h("span", { class: "mono ar-round-score" }, `${fmtScore(rd.prev_score)} → ${fmtScore(rd.score)}`) : null,
                  rd.auto_approved ? h("span", { class: "ar-auto-chip" }, t("auto_research.rounds.auto_approved")) : null,
                  rd.session_id ? h("button", { class: "link ar-session-link", type: "button", onclick: () => ctx?.openSessionInSidebar?.(rd.session_id, { unit: uid }) }, t("auto_research.rounds.open_session")) : null),
                meta.length ? h("div", { class: "ar-round-meta" }, ...meta) : null,
                info.hypothesis ? h("div", { class: "ar-round-desc" }, info.hypothesis) : null,
                info.diffSummary ? h("div", { class: "ar-round-desc ar-round-diff" }, info.diffSummary) : null,
                info.stopReason ? h("div", { class: "ar-round-stop" }, info.stopReason) : null,
                info.stderrTail ? h("details", { class: "ar-round-stderr" }, h("summary", null, t("auto_research.rounds.stderr_tail")), h("pre", { class: "mono" }, info.stderrTail)) : null);
            }));
          nodes.push(list);
        }
      }
    }

    const chartEntries = metrics.length ? metrics : rounds.filter((r) => r.score != null);
    if (chartEntries.length) {
      const chart = renderConvergenceChart(chartEntries, {
        direction: run?.config?.direction || "",
        baselineScore: run?.config?.baseline_score,
        targetScore: run?.config?.target_score,
        metricsSource: data?.metrics_source || "",
        legacyMetricsCount: data?.legacy_metrics_count || 0,
      });
      if (chart) nodes.push(chart);
    }

    host.replaceChildren(...nodes);
    syncPoll(run);
  };

  const load = async () => {
    if (disposed) return;
    try {
      const data = await api.autoResearchGet(uid);
      if (disposed) return;
      if (host.isConnected || data?.enabled || (data?.metrics || []).length) paint(data);
    } catch {
      stopPoll();
      // Older server or network hiccup: keep zero-intrusion hidden state.
    }
  };

  registerHost(entry);
  load();
  return host;
}

/**
 * Zero-intrusion live Auto-Research status strip + round cards + convergence
 * SVG chart mounted inside inspector.js. Stays hidden (0px) whenever the unit
 * has neither an active/persisted Auto-Research run nor ark-metrics entries.
 */
export function buildAutoResearchStrip(ctx, unit) {
  const uid = String(unit?.uid || unit?.id || "");
  if (!uid || (unit?.type !== "task" && unit?.type !== "experiment")) {
    return h("div", { class: "ar-strip-host", "data-ar-host": uid, hidden: true });
  }
  return mountAutoResearchHost(ctx, { uid, unit, sessionMode: false });
}

/**
 * Zero-intrusion RRSI status strip mounted inside the session details pane.
 * Stays hidden (0px) unless the session owns the linked task/experiment's RRSI
 * loop (active_session_id or any round session_id / judge_session_id match).
 */
export function buildSessionAutoResearchStrip(ctx, session) {
  const sid = String(session?.id || "").trim();
  const { uid, fromHint } = resolveSessionAutoResearchUid(session);
  if (!sid || !uid || isCrossProjectSessionRef(ctx, session)) {
    return h("div", { class: "ar-strip-host is-session", "data-ar-session-host": sid, hidden: true });
  }
  return mountAutoResearchHost(ctx, { uid, session, sessionMode: true, fromHint });
}
