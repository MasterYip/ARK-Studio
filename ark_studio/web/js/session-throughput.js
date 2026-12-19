// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Real-time and settled session output throughput (tok/s) view model and in-place DOM updaters.
// Dependency-free so unit tests can import directly and Web JS maintains zero import cycles.

export const THROUGHPUT_STALL_MS = 5000;

function fallbackT(key, vars) {
  if (!vars) return key;
  return String(key).replace(/\{(\w+)\}/g, (_, k) => (vars[k] !== undefined ? String(vars[k]) : `{${k}}`));
}

function positiveNumber(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

function withCommas(intVal) {
  return String(Math.round(intVal)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/**
 * Pick the freshest non-null throughput snapshot between session.Public() and /transcript.
 */
export function pickThroughput(session, transcript) {
  const a = session?.throughput && typeof session.throughput === "object" ? session.throughput : null;
  const b = transcript?.throughput && typeof transcript.throughput === "object" ? transcript.throughput : null;
  if (!a) return b;
  if (!b) return a;
  const ua = Number(a.updated_ms) || 0;
  const ub = Number(b.updated_ms) || 0;
  return ua > ub ? a : b;
}

/**
 * Format numeric tok/s value with tier-appropriate precision.
 * - Estimated (Tier 1 live): integer for >= 10 (e.g. "68"), 1 decimal for < 10 (e.g. "4.2").
 * - Reported (Tier 2 exact): 1 decimal for < 1000 (e.g. "64.2"), comma-grouped integer for >= 1000.
 */
export function formatTpsNumber(tps, source = "reported") {
  const n = positiveNumber(tps);
  if (!n) return "";
  if (n >= 1000) return withCommas(n);
  if (source === "estimated") {
    return n >= 10 ? String(Math.round(n)) : n.toFixed(1);
  }
  return n.toFixed(1);
}

/**
 * Format rate with `~` prefix for estimated values and no prefix for exact reported values.
 */
export function formatTpsRate(tps, source = "reported", t = fallbackT) {
  const num = formatTpsNumber(tps, source);
  if (!num) return "";
  const prefix = source === "estimated" ? "~" : "";
  return t("session.tps.rate", { prefix, n: num });
}

/**
 * Format a millisecond duration cleanly for TTFT, active generation, tool wait, and stall hints.
 */
export function formatThroughputDuration(ms, t = fallbackT) {
  const n = positiveNumber(ms);
  if (!n) return "";
  if (n < 1000) return t("session.tps.dur_ms", { n: Math.round(n) });
  if (n < 60000) {
    const sec = n / 1000;
    return t("session.tps.dur_s", { n: sec < 10 ? sec.toFixed(2) : sec.toFixed(1) });
  }
  const totalSec = Math.round(n / 1000);
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return t("session.tps.dur_m", { m, s });
}

/**
 * Derive normalized presentation state from a backend throughput snapshot.
 * Returns null when no meaningful throughput metric should be shown.
 */
export function throughputViewModel(tp, t = fallbackT) {
  if (!tp || typeof tp !== "object") return null;
  const phase = String(tp.phase || "idle");
  const liveTps = positiveNumber(tp.live_tps);
  const lastTps = positiveNumber(tp.last_turn_tps);
  const avgTps = positiveNumber(tp.session_avg_tps);
  const liveSource = tp.live_source === "reported" ? "reported" : "estimated";
  const lastSource = tp.last_turn_source === "estimated" ? "estimated" : "reported";
  const avgSource = tp.session_source === "estimated" ? "estimated" : "reported";
  const stalledMs = Math.max(0, Number(tp.stalled_ms) || 0);
  const stalled = phase === "generating" && stalledMs > THROUGHPUT_STALL_MS;

  if (phase === "generating") {
    if (liveTps > 0) {
      const mode = stalled ? "stalled" : (liveSource === "reported" ? "live-reported" : "live-estimated");
      return {
        phase,
        mode,
        tps: liveTps,
        source: liveSource,
        stalled,
        stalledMs,
        showInLiveRow: true,
        text: formatTpsRate(liveTps, liveSource, t),
      };
    }
    if (lastTps > 0) {
      return {
        phase,
        mode: "settled",
        tps: lastTps,
        source: lastSource,
        stalled: false,
        stalledMs: 0,
        showInLiveRow: false,
        text: formatTpsRate(lastTps, lastSource, t),
      };
    }
    return null;
  }

  if (phase === "tool_executing") {
    const rate = liveTps > 0 ? liveTps : lastTps;
    if (rate <= 0) return null;
    const source = liveTps > 0 ? liveSource : lastSource;
    return {
      phase,
      mode: "frozen",
      tps: rate,
      source,
      stalled: false,
      stalledMs: 0,
      showInLiveRow: false,
      text: formatTpsRate(rate, source, t),
    };
  }

  const settledRate = lastTps > 0 ? lastTps : avgTps;
  if (settledRate <= 0) return null;
  const settledSource = lastTps > 0 ? lastSource : avgSource;
  return {
    phase,
    mode: "settled",
    tps: settledRate,
    source: settledSource,
    stalled: false,
    stalledMs: 0,
    showInLiveRow: false,
    text: formatTpsRate(settledRate, settledSource, t),
  };
}

/**
 * Build hover tooltip explaining the active/settled throughput reading and supporting metrics.
 */
export function throughputTooltip(tp, view, t = fallbackT) {
  if (!tp || !view) return "";
  const parts = [];
  if (view.mode === "live-reported") parts.push(t("session.tps.mode_live_reported"));
  else if (view.mode === "live-estimated") parts.push(t("session.tps.mode_live_estimated"));
  else if (view.mode === "frozen") parts.push(t("session.tps.mode_frozen"));
  else if (view.mode === "stalled") parts.push(t("session.tps.mode_stalled", { dur: formatThroughputDuration(view.stalledMs, t) }));
  else parts.push(t("session.tps.mode_settled"));

  const lastTps = positiveNumber(tp.last_turn_tps);
  const lastSource = tp.last_turn_source === "estimated" ? "estimated" : "reported";
  if (lastTps > 0 && view.mode !== "settled") {
    parts.push(t("session.tps.tip_last_turn", { rate: formatTpsRate(lastTps, lastSource, t) }));
  }

  const avgTps = positiveNumber(tp.session_avg_tps);
  const avgSource = tp.session_source === "estimated" ? "estimated" : "reported";
  if (avgTps > 0) {
    parts.push(t("session.tps.tip_session_avg", { rate: formatTpsRate(avgTps, avgSource, t) }));
  }

  const ttftMs = positiveNumber(tp.ttft_ms);
  if (ttftMs > 0 && tp.ttft_exact) {
    parts.push(t("session.tps.tip_ttft", { dur: formatThroughputDuration(ttftMs, t) }));
  }

  const activeGenMs = positiveNumber(tp.active_gen_ms);
  const toolWaitMs = positiveNumber(tp.tool_wait_ms);
  if (activeGenMs > 0 && toolWaitMs > 0) {
    parts.push(t("session.tps.tip_active_tool", {
      gen: formatThroughputDuration(activeGenMs, t),
      tool: formatThroughputDuration(toolWaitMs, t),
    }));
  }
  return parts.join(" · ");
}

/**
 * Compact deterministic signature for skipping redundant DOM mutations.
 */
export function throughputSignature(tp) {
  if (!tp || typeof tp !== "object") return "";
  const stalledBucket = (Number(tp.stalled_ms) || 0) > THROUGHPUT_STALL_MS ? Math.floor((Number(tp.stalled_ms) || 0) / 1000) : 0;
  return [
    tp.phase || "",
    tp.live_tps ?? "",
    tp.live_source || "",
    tp.last_turn_tps ?? "",
    tp.last_turn_source || "",
    tp.session_avg_tps ?? "",
    tp.session_source || "",
    tp.ttft_exact ? (tp.ttft_ms ?? "") : "",
    Math.round((Number(tp.active_gen_ms) || 0) / 100),
    Math.round((Number(tp.tool_wait_ms) || 0) / 100),
    tp.calib_factor ?? "",
    stalledBucket,
    tp.partial ? 1 : 0,
  ].join("|");
}

/**
 * Build rows and explanation note for the right-rail `.sw-usage-detail` panel.
 */
export function throughputDetailModel(tp, t = fallbackT) {
  if (!tp || typeof tp !== "object") return null;
  const phase = String(tp.phase || "idle");
  const liveTps = positiveNumber(tp.live_tps);
  const lastTps = positiveNumber(tp.last_turn_tps);
  const avgTps = positiveNumber(tp.session_avg_tps);
  const liveSource = tp.live_source === "reported" ? "reported" : "estimated";
  const lastSource = tp.last_turn_source === "estimated" ? "estimated" : "reported";
  const avgSource = tp.session_source === "estimated" ? "estimated" : "reported";
  const ttftMs = positiveNumber(tp.ttft_ms);
  const activeGenMs = positiveNumber(tp.active_gen_ms);
  const toolWaitMs = positiveNumber(tp.tool_wait_ms);
  const stalledMs = Math.max(0, Number(tp.stalled_ms) || 0);
  const stalled = phase === "generating" && stalledMs > THROUGHPUT_STALL_MS;

  const rows = [];
  if ((phase === "generating" || phase === "tool_executing") && liveTps > 0) {
    const rate = formatTpsRate(liveTps, liveSource, t);
    let value = rate;
    let cls = liveSource === "reported" ? "sw-tps-val-live" : "sw-tps-val-estimated";
    if (phase === "tool_executing") {
      value = t("session.tps.status_frozen", { rate });
      cls = "sw-tps-val-frozen";
    } else if (stalled) {
      value = t("session.tps.status_stalled", { rate, dur: formatThroughputDuration(stalledMs, t) });
      cls = "sw-tps-val-stalled";
    }
    rows.push({ label: t("session.tps.fact_live"), value, cls });
  }
  if (lastTps > 0) {
    rows.push({ label: t("session.tps.fact_last_turn"), value: formatTpsRate(lastTps, lastSource, t), cls: "" });
  }
  if (avgTps > 0) {
    rows.push({ label: t("session.tps.fact_session_avg"), value: formatTpsRate(avgTps, avgSource, t), cls: "" });
  }
  if (ttftMs > 0 && tp.ttft_exact) {
    rows.push({ label: t("session.tps.fact_ttft"), value: formatThroughputDuration(ttftMs, t), cls: "" });
  }
  if (activeGenMs > 0) {
    if (toolWaitMs > 0) {
      rows.push({
        label: t("session.tps.fact_active_time"),
        value: t("session.tps.gen_vs_tool", {
          gen: formatThroughputDuration(activeGenMs, t),
          tool: formatThroughputDuration(toolWaitMs, t),
        }),
        cls: "",
      });
    } else {
      rows.push({ label: t("session.tps.fact_gen_time"), value: formatThroughputDuration(activeGenMs, t), cls: "" });
    }
  }
  if (!rows.length) return null;

  const usesEstimate = ((phase === "generating" || phase === "tool_executing") && liveTps > 0 && liveSource === "estimated")
    || (liveTps <= 0 && lastTps > 0 && lastSource === "estimated")
    || (liveTps <= 0 && lastTps <= 0 && avgTps > 0 && avgSource === "estimated");
  const calib = positiveNumber(tp.calib_factor) || 1;
  const noteParts = [
    usesEstimate
      ? t("session.tps.note_estimated", { factor: calib.toFixed(2) })
      : t("session.tps.note_reported"),
  ];
  if (tp.partial) noteParts.push(t("session.tps.note_partial"));
  return { rows, note: noteParts.join(" · ") };
}

function applyBadgeElement(el, tp, t) {
  const view = throughputViewModel(tp, t);
  if (!view) {
    el.hidden = true;
    el.dataset.tpsSig = "";
    return false;
  }
  const sig = throughputSignature(tp);
  if (!el.hidden && el.dataset.tpsSig === sig) return false;
  const tip = throughputTooltip(tp, view, t);
  el.hidden = false;
  el.className = `sw-tps ${view.mode}`;
  el.title = tip;
  el.setAttribute("aria-label", `${view.text} · ${tip}`);
  el.dataset.tpsSig = sig;
  const val = el.querySelector?.(".sw-tps-val");
  if (val) val.textContent = view.text;
  return true;
}

/**
 * Create a stable `.sw-tps` pill element that stays mounted and updates in-place on ticks.
 */
export function createThroughputBadge(tp, { h, icon, t = fallbackT, onClick } = {}) {
  const val = h("span", { class: "sw-tps-val" });
  const el = h("button", {
    class: "sw-tps",
    type: "button",
    hidden: true,
    dataset: { tpsBadge: "" },
    title: t("session.tps.open_detail"),
    onclick: onClick,
  }, icon("activity", "sm"), val);
  applyBadgeElement(el, tp, t);
  return el;
}

/**
 * Update all mounted `.sw-tps` pills inside `roots` in-place without rebuilding headers or transcripts.
 */
export function syncThroughputBadges(roots, tp, { t = fallbackT } = {}) {
  let updated = 0;
  for (const root of roots || []) {
    if (!root || typeof root.querySelectorAll !== "function") continue;
    for (const el of root.querySelectorAll("[data-tps-badge]")) {
      if (applyBadgeElement(el, tp, t)) updated += 1;
    }
  }
  return updated;
}

/**
 * Update an inline `.sw-live-tps` span inside `.sw-live-row` in-place.
 */
export function syncLiveThroughputNode(node, tp, { t = fallbackT } = {}) {
  if (!node) return false;
  const view = throughputViewModel(tp, t);
  if (!view || !view.showInLiveRow) {
    const changed = !node.hidden || Boolean(node.textContent);
    node.hidden = true;
    node.textContent = "";
    node.dataset.tpsSig = "";
    return changed;
  }
  const sig = throughputSignature(tp);
  if (!node.hidden && node.dataset.tpsSig === sig) return false;
  node.hidden = false;
  node.className = `sw-live-tps ${view.mode}`;
  node.textContent = t("session.tps.live_inline", { rate: view.text });
  node.title = throughputTooltip(tp, view, t);
  node.dataset.tpsSig = sig;
  return true;
}

/**
 * Create a single inline `.sw-live-tps` span for compact live rows (e.g. session sidebar).
 * Returns null when hidden (idle, tool_executing, settled, or warm-up).
 */
export function createLiveThroughputNode(tp, { h, t = fallbackT } = {}) {
  const view = throughputViewModel(tp, t);
  if (!view || !view.showInLiveRow) return null;
  return h("span", {
    class: `sw-live-tps ${view.mode}`,
    title: throughputTooltip(tp, view, t),
  }, t("session.tps.live_inline", { rate: view.text }));
}

function fillDetailContainer(container, tp, { h, icon, t }) {
  const model = throughputDetailModel(tp, t);
  if (!model) {
    container.hidden = true;
    container.dataset.tpsSig = "";
    while (container.firstChild) container.removeChild(container.firstChild);
    return false;
  }
  const sig = throughputSignature(tp);
  if (!container.hidden && container.dataset.tpsSig === sig) return false;
  container.hidden = false;
  container.dataset.tpsSig = sig;
  while (container.firstChild) container.removeChild(container.firstChild);
  const facts = h("div", { class: "sw-facts sw-tps-facts" },
    model.rows.map((row) => h("div", { class: "sw-fact" },
      h("span", { class: "k" }, row.label),
      h("span", { class: `v num ${row.cls}`.trim() }, row.value))));
  container.appendChild(facts);
  if (model.note) {
    container.appendChild(h("div", { class: "sw-usage-note sw-tps-note" }, icon("activity", "sm"), model.note));
  }
  return true;
}

/**
 * Render the throughput sub-block mounted inside `.sw-usage-detail`.
 */
export function renderThroughputDetail(tp, { h, icon, t = fallbackT } = {}) {
  const container = h("div", { class: "sw-tps-detail", hidden: true, dataset: { tpsDetail: "" } });
  fillDetailContainer(container, tp, { h, icon, t });
  return container;
}

/**
 * Update the mounted `[data-tps-detail]` container inside `sideBody` in-place.
 * Returns true if a mounted container was found and synchronized.
 */
export function syncThroughputDetail(root, tp, { h, icon, t = fallbackT } = {}) {
  const container = root?.querySelector?.("[data-tps-detail]");
  if (!container) return false;
  fillDetailContainer(container, tp, { h, icon, t });
  return true;
}
