// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for Settings › Lines and Settings › Scheduled tasks
// (views/settings-lines.js; server: store/branches.go, internal/schedules).
// Dependency-free; see tests/js/schedules_model.test.mjs.

/** The line tag namespace: lowercase letter first, then letters, digits, - or _, at most 24. */
export function validPrefix(value) {
  const v = String(value ?? "").trim();
  return /^[a-z][a-z0-9_-]{0,23}$/.test(v) && !["type", "status", "importance", "needs", "marker"].includes(v);
}

/**
 * The suggestion helper's answer as reviewable rows:
 * `[{ key, kind: "inherit" | "line", units: [uid], tags: [tag], label, reason, count }]`.
 * Inherit rows are one per unit; a new line is one row for all its units
 * (its root topic or goal included, so a topic carrying the tag shows the line).
 */
export function suggestionRows(data = {}) {
  const rows = [];
  for (const item of data.inherit || []) {
    if (!item?.uid || !(item.tags || []).length) continue;
    rows.push({ key: `i:${item.uid}`, kind: "inherit", units: [item.uid], tags: [...item.tags],
      label: `${item.uid} · ${item.title || ""}`, reason: (item.via || []).join(", "), status: item.status || "", count: 1 });
  }
  for (const line of data.new_lines || []) {
    if (!line?.tag || !(line.units || []).length) continue;
    const units = [...new Set([...(line.include_root || []), ...line.units])];
    rows.push({ key: `n:${line.tag}`, kind: "line", units, tags: [line.tag],
      label: `${line.root?.uid || ""} · ${line.root?.title || ""}`, reason: line.root?.uid || "", count: units.length });
  }
  return rows;
}

/**
 * POST /api/units/batch bodies applying `rows` (at most `max` units per
 * call): `[{ updates: [{ unit, tags_add }] }]`, one update per unit with every
 * tag the rows give it.
 */
export function applyBatches(rows = [], max = 400) {
  const byUnit = new Map();
  for (const row of rows) {
    for (const uid of row.units || []) {
      const tags = byUnit.get(uid) || new Set();
      for (const tag of row.tags || []) tags.add(tag);
      byUnit.set(uid, tags);
    }
  }
  const updates = [...byUnit].map(([unit, tags]) => ({ unit, tags_add: [...tags] }));
  const out = [];
  for (let i = 0; i < updates.length; i += max) out.push({ updates: updates.slice(i, i + max) });
  return out;
}

// ------------------------------------------------------- scheduled tasks

export const SCHEDULE_KINDS = ["daily", "weekly", "hours"];
export const MAX_SCHEDULE_STEPS = 200;
export const MAX_SCHEDULE_WRITES = 500;
export const MAX_SCHEDULE_TOKENS = 5_000_000;
export const TARGET_KINDS = ["assistant", "session"];

/** Whether a scheduled task target requires the project Assistant API key. */
export function needsProjectKey(targetKind = "assistant") {
  return String(targetKind || "assistant").toLowerCase() !== "session";
}

/** Parse an optional non-negative integer limit (blank -> 0 = unlimited; invalid -> null). */
export function parseIntLimit(value) {
  const raw = String(value ?? "").trim();
  if (!raw) return 0;
  if (!/^\d+$/.test(raw)) return null;
  const parsed = Number(raw);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

/**
 * Parse a token limit entered as a number or a compact K/M/G value.
 * Blank (or "0") is unlimited (0). Non-blank invalid strings and tiny positive
 * fractions that would round down to 0 return null so form validation fails closed.
 */
export function parseTokenLimit(value) {
  const raw = String(value ?? "").trim().toUpperCase();
  if (!raw) return 0;
  const match = raw.match(/^(\d+(?:\.\d+)?)\s*([KMG]?)$/);
  if (!match) return null;
  const multiplier = { K: 1e3, M: 1e6, G: 1e9 }[match[2]] || 1;
  const parsed = Number(match[1]) * multiplier;
  if (!Number.isFinite(parsed) || parsed < 0 || parsed > Number.MAX_SAFE_INTEGER) return null;
  const rounded = Math.round(parsed);
  if (parsed > 0 && rounded === 0) return null;
  return rounded;
}

/** Minutes east of UTC of this browser (the schedule's time zone). */
export function browserOffset(date = new Date()) {
  return -date.getTimezoneOffset();
}

/** A task's schedule in words: `t(key, vars)` translates. */
export function scheduleLabel(spec = {}, t = (key, vars) => `${key} ${JSON.stringify(vars || {})}`) {
  const tz = Number(spec.tz_offset) || 0;
  const zone = `UTC${tz >= 0 ? "+" : "-"}${Math.floor(Math.abs(tz) / 60)}${Math.abs(tz) % 60 ? `:${String(Math.abs(tz) % 60).padStart(2, "0")}` : ""}`;
  if (spec.kind === "hours") return t("schedule.every_hours", { n: spec.every || 1 });
  if (spec.kind === "weekly") return t("schedule.weekly_at", { day: t(`schedule.weekday.${spec.weekday || 0}`), at: spec.at || "", zone });
  return t("schedule.daily_at", { at: spec.at || "", zone });
}

/** The form's values as a task body for POST {action: "save"}; `errors` lists what is wrong. */
export function taskFromForm(form = {}, limits = null) {
  const errors = [];
  const name = String(form.name || "").trim();
  const prompt = String(form.prompt || "").trim();
  if (!name) errors.push("name");
  if (!prompt) errors.push("prompt");
  const kind = SCHEDULE_KINDS.includes(form.kind) ? form.kind : "daily";
  const schedule = { kind, tz_offset: Number(form.tz_offset) || 0 };
  if (kind === "hours") {
    const every = Math.round(Number(form.every));
    if (!(every >= 1 && every <= 168)) errors.push("every");
    schedule.every = every;
  } else {
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(String(form.at || ""))) errors.push("at");
    schedule.at = String(form.at || "");
    if (kind === "weekly") schedule.weekday = Math.min(6, Math.max(0, Number(form.weekday) || 0));
  }
  const maxStepsCap = Number(limits?.max_steps) > 0 ? Number(limits.max_steps) : MAX_SCHEDULE_STEPS;
  const maxWritesCap = Number(limits?.max_writes) > 0 ? Number(limits.max_writes) : MAX_SCHEDULE_WRITES;
  const maxTokensCap = Number(limits?.max_tokens) > 0 ? Number(limits.max_tokens) : MAX_SCHEDULE_TOKENS;
  const maxSteps = parseIntLimit(form.max_steps);
  const maxWrites = parseIntLimit(form.max_writes);
  const maxTokens = parseTokenLimit(form.max_tokens);
  if (maxSteps === null || maxSteps > maxStepsCap) errors.push("max_steps");
  if (maxWrites === null || maxWrites > maxWritesCap) errors.push("max_writes");
  if (maxTokens === null || maxTokens > maxTokensCap) errors.push("max_tokens");
  const targetKind = TARGET_KINDS.includes(form.target_kind) ? form.target_kind : "assistant";
  const maxDailyRuns = Math.max(0, Math.round(Number(form.max_daily_runs) || 0));
  const maxDailyUSD = Math.max(0, Number(form.max_daily_usd) || 0);
  const coalesceSec = Math.max(0, Math.round(Number(form.coalesce_window_sec) || 0));
  const task = {
    name, prompt, schedule, mode: form.mode === "apply" ? "apply" : "suggest", enabled: form.enabled !== false,
    template: form.template || "",
    target_kind: targetKind,
    session_id: String(form.session_id || "").trim(),
    platform: String(form.platform || "").trim(),
    task_ref: String(form.task_ref || "").trim(),
    skip_when_idle: Boolean(form.skip_when_idle),
    max_daily_runs: maxDailyRuns,
    max_daily_usd: maxDailyUSD,
    coalesce_window_sec: coalesceSec,
    max_steps: maxSteps ?? 0, max_writes: maxWrites ?? 0, max_tokens: maxTokens ?? 0,
  };
  if (form.id) task.id = form.id;
  return { task, errors };
}

/** The form for a template (a new task) or a saved task (editing). */
export function formFor(source = {}, offset = 0) {
  const spec = source.schedule || {};
  return {
    id: source.owner ? source.id : "", template: source.owner ? source.template || "" : source.id || "",
    name: source.owner ? source.name : source.name || "", prompt: source.prompt || "",
    kind: spec.kind || "daily", at: spec.at || "07:00", weekday: spec.weekday || 0, every: spec.every || 6,
    tz_offset: source.owner ? spec.tz_offset || 0 : offset,
    mode: source.mode || "suggest", enabled: source.owner ? Boolean(source.enabled) : true,
    target_kind: TARGET_KINDS.includes(source.target_kind) ? source.target_kind : "assistant",
    session_id: source.session_id || "", platform: source.platform || "claude", task_ref: source.task_ref || "",
    skip_when_idle: Boolean(source.skip_when_idle),
    max_daily_runs: source.max_daily_runs || "", max_daily_usd: source.max_daily_usd || "",
    coalesce_window_sec: source.coalesce_window_sec || "",
    max_steps: source.max_steps || "", max_writes: source.max_writes || "", max_tokens: source.max_tokens || "",
  };
}

/**
 * Whether tasks can be switched on: scheduled tasks run with the project
 * Assistant key (a server environment variable named in Project › Agents ›
 * Assistant, else the server's Assistant key), never a personal one.  `projectKey` is GET's `project_key`
 * (`{ ready, reason, env }`); returns `{ ready, reason, env, hint }`, `hint`
 * being the i18n key that says what is missing ("" when ready).
 */
export function projectKeyState(projectKey) {
  const ready = projectKey?.ready !== false;
  const reason = ready ? "" : (["no_env", "not_allowed", "unset"].includes(projectKey?.reason) ? projectKey.reason : "no_env");
  return { ready, reason, env: String(projectKey?.env || ""), hint: ready ? "" : `schedule.needs_key.${reason}` };
}

/**
 * The form's On switch: disabled (and off) while an Assistant task has no usable
 * key. Coding-session heartbeat tasks (`targetKind === "session"`) do not need
 * the project Assistant key (T-0763).
 */
export function enableToggle(projectKey, enabled, targetKind = "assistant") {
  if (!needsProjectKey(targetKind)) {
    return { disabled: false, checked: Boolean(enabled), hint: "" };
  }
  const { ready, hint } = projectKeyState(projectKey);
  return { disabled: !ready, checked: ready ? Boolean(enabled) : false, hint };
}

/** A task that is on but waits for the project key (GET's `blocked`). */
export function taskBlocked(task) {
  return Boolean(task?.enabled) && needsProjectKey(task?.target_kind) && task?.blocked === "no_project_key";
}

/** Status of a run or a task's last run: "ok" | "failed" | "stopped" | "running" | "skipped" | "queued" | "never". */
export function runStatus(state = {}) {
  if (state?.running_since) return "running";
  return ["ok", "failed", "stopped", "skipped", "queued"].includes(state?.last_status) ? state.last_status : "never";
}


// ---------------------------------------------- roadmap proposal acceptance
// Scheduled roadmap suggestions (T-0818): the propose run files a review unit
// whose meta.roadmap_proposal points at the run; Home/Needs cards jump to
// Map > Roadmap, where the preview endpoint feeds a current/proposed toggle
// and accept_roadmap writes the roadmap and closes the unit.

/** The roadmap_proposal metadata carried by a review unit, needs item or feed item. */
export function roadmapProposalMeta(source) {
  if (!source || typeof source !== "object") return null;
  const candidates = [
    source.roadmap_proposal,
    source.roadmapProposal,
    source.meta?.roadmap_proposal,
    source.unit?.meta?.roadmap_proposal,
    source.rawItem?.roadmap_proposal,
    source.rawItem?.meta?.roadmap_proposal,
  ];
  for (const c of candidates) {
    if (c && typeof c === "object" && typeof c.run === "string" && c.run) return c;
  }
  return null;
}

/** Whether a Home / Needs / Review card is a scheduled roadmap suggestion. */
export function isRoadmapProposalItem(item) {
  return Boolean(roadmapProposalMeta(item));
}

/** The scheduled run id of a roadmap suggestion card ("" for other cards). */
export function roadmapProposalRunId(item) {
  return roadmapProposalMeta(item)?.run || "";
}

/** Runs in GET /api/project/schedules that still wait for roadmap acceptance. */
export function pendingRoadmapRuns(payload = {}) {
  const runs = Array.isArray(payload?.runs) ? payload.runs : (Array.isArray(payload) ? payload : []);
  return runs.filter((run) => Boolean(run)
    && run.mode === "suggest"
    && run.status === "ok"
    && run.can_apply_roadmap === true
    && !run.applied_at
    && String(run.review || "").trim() !== "");
}

/** Whether a roadmap_preview reply is still waiting for acceptance. */
export function roadmapPreviewPending(preview) {
  if (!preview || preview.applied_at) return false;
  const status = String(preview.review_status || "").trim().toLowerCase();
  if (status && status !== "review") return false;
  return Boolean(preview.proposed && preview.proposed.roadmap);
}

/** Pick the preview to show: preferred run, then project scope, then first pending. */
export function selectRoadmapProposal(previews = [], preferredRun = "") {
  const list = (previews || []).filter(Boolean);
  if (!list.length) return null;
  if (preferredRun) {
    const hit = list.find((p) => p.run === preferredRun);
    if (hit) return hit;
  }
  return list.find((p) => !p.scope && roadmapPreviewPending(p))
    || list.find((p) => roadmapPreviewPending(p))
    || list.find((p) => !p.scope)
    || list[0];
}

function roadmapList(doc, key) {
  return Array.isArray(doc?.[key]) ? doc[key] : [];
}

function roadmapItemKey(item, fallback = null) {
  const id = String(item?.id ?? "").trim();
  if (id) return id;
  return fallback ? fallback(item) : "";
}

function roadmapPointFallbackKey(point) {
  if (!point || typeof point !== "object") return "";
  const parts = [point.lane, point.date, point.label].map((v) => String(v ?? "").trim());
  return parts.some(Boolean) ? parts.join("|") : "";
}

/**
 * Diff point and lane IDs between current and proposed roadmaps in a preview.
 * Points match by stable `id` (with a lane|date|label fallback); lanes match by `id`.
 */
export function roadmapProposalDiff(preview) {
  const empty = () => ({
    hasChanges: false,
    addedPointIds: new Set(),
    removedPointIds: new Set(),
    addedLaneIds: new Set(),
    removedLaneIds: new Set(),
  });
  const prop = preview?.proposed?.roadmap || null;
  if (!prop) return empty();
  const cur = preview?.current?.roadmap || null;
  const keySet = (list, fallback = null) => new Set(list.map((x) => roadmapItemKey(x, fallback)).filter(Boolean));
  const curLaneIds = keySet(roadmapList(cur, "lanes"));
  const propLaneIds = keySet(roadmapList(prop, "lanes"));
  const curPointIds = keySet(roadmapList(cur, "points"), roadmapPointFallbackKey);
  const propPointIds = keySet(roadmapList(prop, "points"), roadmapPointFallbackKey);
  const addedLaneIds = new Set([...propLaneIds].filter((id) => !curLaneIds.has(id)));
  const removedLaneIds = new Set([...curLaneIds].filter((id) => !propLaneIds.has(id)));
  const addedPointIds = new Set([...propPointIds].filter((id) => !curPointIds.has(id)));
  const removedPointIds = new Set([...curPointIds].filter((id) => !propPointIds.has(id)));
  const hasChanges = addedPointIds.size > 0 || removedPointIds.size > 0
    || addedLaneIds.size > 0 || removedLaneIds.size > 0;
  return { hasChanges, addedPointIds, removedPointIds, addedLaneIds, removedLaneIds };
}

/**
 * Highlight sets for the active proposal preview view:
 * - "proposed": added points & lanes (when any exist)
 * - "current": removed points & lanes (when any exist)
 * Returns null when there are no matching highlights for the active view.
 */
export function roadmapHighlightForView(preview, view = "current") {
  const diff = roadmapProposalDiff(preview);
  if (!diff.hasChanges) return null;
  if (view === "proposed") {
    if (!diff.addedPointIds.size && !diff.addedLaneIds.size) return null;
    return { addedPointIds: diff.addedPointIds, addedLaneIds: diff.addedLaneIds };
  }
  if (!diff.removedPointIds.size && !diff.removedLaneIds.size) return null;
  return { removedPointIds: diff.removedPointIds, removedLaneIds: diff.removedLaneIds };
}

/** Current vs proposed roadmap counts and id-based additions/removals. */
export function roadmapProposalSummary(preview) {
  const cur = preview?.current?.roadmap || null;
  const prop = preview?.proposed?.roadmap || null;
  const curLanes = roadmapList(cur, "lanes");
  const propLanes = roadmapList(prop, "lanes");
  const curPoints = roadmapList(cur, "points");
  const propPoints = roadmapList(prop, "points");
  const idSet = (list) => new Set(list.map((x) => String(x?.id ?? "")));
  const countNew = (from, to) => [...to].filter((id) => !from.has(id)).length;
  const curLaneIds = idSet(curLanes), propLaneIds = idSet(propLanes);
  const curPointIds = idSet(curPoints), propPointIds = idSet(propPoints);
  const addedLanes = countNew(curLaneIds, propLaneIds);
  const removedLanes = countNew(propLaneIds, curLaneIds);
  const addedPoints = countNew(curPointIds, propPointIds);
  const removedPoints = countNew(propPointIds, curPointIds);
  const mergeSet = (pts) => new Set(pts.filter((p) => p?.kind === "merge" || (Array.isArray(p?.from) && p.from.length >= 2)).map((p) => String(p?.id ?? "")));
  const branchSet = (pts) => new Set(pts.map((p) => {
    const id = String(p?.branch_id || p?.branch_name || "").trim();
    return id ? `${p?.lane || ""}:${id}` : "";
  }).filter(Boolean));
  const curMerges = mergeSet(curPoints), propMerges = mergeSet(propPoints);
  const curBranches = branchSet(curPoints), propBranches = branchSet(propPoints);
  return {
    currentLanes: curLanes.length,
    currentPoints: curPoints.length,
    proposedLanes: propLanes.length,
    proposedPoints: propPoints.length,
    addedLanes,
    removedLanes,
    addedPoints,
    removedPoints,
    addedBranches: countNew(curBranches, propBranches),
    addedMerges: countNew(curMerges, propMerges),
    laneDelta: propLanes.length - curLanes.length,
    pointDelta: propPoints.length - curPoints.length,
    goalChanged: Boolean(prop && cur && String(cur.goal || "") !== String(prop.goal || "")),
    changed: Boolean(prop) && (!cur || JSON.stringify(cur) !== JSON.stringify(prop)),
  };
}

/** Source kind of a roadmap proposal preview: "schedule" | "agent" | "assistant". */
export function roadmapProposalSourceKind(preview) {
  const raw = String(preview?.source_kind || "").trim().toLowerCase();
  if (raw === "schedule" || raw === "agent" || raw === "assistant") return raw;
  if (String(preview?.task || "").trim().startsWith("s_")) return "agent";
  return "schedule";
}

/** Source-aware i18n keys for roadmap proposal preview copy. */
export function roadmapProposalCopyKeys(preview) {
  const kind = roadmapProposalSourceKind(preview);
  if (kind === "agent") {
    return {
      sourceKind: "agent",
      subtitle: "schedule.roadmap_review_subtitle_agent",
      staleWarning: "schedule.roadmap_stale_warning_agent",
      rerunHint: "schedule.roadmap_rerun_hint_agent",
      retired: "schedule.roadmap_retired_agent",
    };
  }
  if (kind === "assistant") {
    return {
      sourceKind: "assistant",
      subtitle: "schedule.roadmap_review_subtitle_assistant",
      staleWarning: "schedule.roadmap_stale_warning_assistant",
      rerunHint: "schedule.roadmap_rerun_hint_assistant",
      retired: "schedule.roadmap_retired_assistant",
    };
  }
  return {
    sourceKind: "schedule",
    subtitle: "schedule.roadmap_review_subtitle",
    staleWarning: "schedule.roadmap_stale_warning",
    rerunHint: "schedule.roadmap_rerun_hint",
    retired: "schedule.roadmap_retired",
  };
}

/** Warning / acceptance state of a roadmap preview. */
export function roadmapProposalState(preview) {
  const applied = Boolean(preview?.applied_at);
  const stale = Boolean(preview?.stale) && !applied;
  const status = String(preview?.review_status || "").trim().toLowerCase();
  const retired = !applied && Boolean(status) && status !== "review";
  const copy = roadmapProposalCopyKeys(preview);
  return {
    applied,
    stale,
    retired,
    sourceKind: copy.sourceKind,
    warningKey: applied ? "schedule.roadmap_applied"
      : stale ? copy.staleWarning
        : retired ? copy.retired : "",
  };
}

/** The roadmap document shown by the current/proposed preview toggle. */
export function roadmapProposalDocument(preview, view = "current") {
  if (!preview) return null;
  return view === "proposed" ? (preview.proposed?.roadmap || null) : (preview.current?.roadmap || null);
}

/** POST /api/project/schedules body accepting a roadmap suggestion. */
export function roadmapAcceptBody(run, unit = "") {
  const body = { action: "accept_roadmap", run: String(run || "") };
  if (unit) body.unit = String(unit);
  return body;
}

/** Map > Roadmap hash that selects a roadmap suggestion preview. */
export function roadmapMapHash(run = "") {
  const id = String(run || "").trim();
  return id ? `#/map?roadmap=1&proposal=${encodeURIComponent(id)}` : "#/map?roadmap=1";
}

/** Read roadmap/proposal deep-link params from a location hash or query string. */
export function parseMapQuery(hashOrSearch = "") {
  const raw = String(hashOrSearch || "");
  const query = raw.includes("?") ? raw.slice(raw.indexOf("?") + 1) : raw.replace(/^\?/, "");
  const params = new URLSearchParams(query);
  const proposal = params.get("proposal") || "";
  return {
    roadmap: params.get("roadmap") === "1" || params.get("view") === "roadmap",
    proposal,
  };
}

/**
 * Suggestion / apply state for a completed scheduled run in the Runs log.
 * Helps the UI surface proposal summaries, one-click roadmap apply, or clear
 * feedback when a suggest-mode run produced no proposals.
 */
export function runSuggestionState(run = {}) {
  if (!run || run.mode !== "suggest" || run.status === "running" || run.status === "failed" || run.status === "skipped" || run.status === "queued") {
    return { kind: "none", summary: "", canApplyRoadmap: false, appliedRevision: 0, review: "" };
  }
  const summary = String(run.proposal_summary || "").trim();
  const review = String(run.review || "").trim();
  const appliedRevision = Number(run.applied_revision) || 0;
  if (run.applied_at) {
    return { kind: "roadmap_applied", summary, canApplyRoadmap: false, appliedRevision, review };
  }
  if (run.can_apply_roadmap) {
    return { kind: "roadmap_ready", summary, canApplyRoadmap: true, appliedRevision: 0, review };
  }
  if ((Number(run.proposals) || 0) > 0 || review || summary) {
    return { kind: "proposals", summary, canApplyRoadmap: false, appliedRevision: 0, review };
  }
  if (run.status === "stopped" || run.stopped) {
    return { kind: "empty_stopped", summary: "", canApplyRoadmap: false, appliedRevision: 0, review: "" };
  }
  return { kind: "empty", summary: "", canApplyRoadmap: false, appliedRevision: 0, review: "" };
}

// -------------------------------------------- roadmap schedule trigger helpers

/** Built-in and legacy scheduled task templates that maintain the project roadmap. */
export const ROADMAP_SCHEDULE_TEMPLATES = ["roadmap", "roadmap-heartbeat", "line-roadmaps"];

function normalizeTemplateId(value) {
  return String(value ?? "").trim().toLowerCase();
}

function roadmapRunTimestamp(run) {
  const raw = String(run?.started_at || run?.finished_at || "").trim();
  if (!raw) return -Infinity;
  const parsed = Date.parse(raw);
  return Number.isFinite(parsed) ? parsed : -Infinity;
}

/**
 * Saved scheduled tasks in `schedules` that maintain the project roadmap,
 * enriched with running state and project Assistant key runnability metadata.
 * Sorted: enabled + runnable first, then enabled, then disabled (stable otherwise).
 */
export function configuredRoadmapTasks(schedules = {}) {
  const tasks = Array.isArray(schedules?.tasks) ? schedules.tasks : [];
  const runs = Array.isArray(schedules?.runs) ? schedules.runs : [];
  const keyState = projectKeyState(schedules?.project_key);
  const matched = [];
  for (let idx = 0; idx < tasks.length; idx += 1) {
    const task = tasks[idx];
    if (!task || typeof task !== "object") continue;
    const template = normalizeTemplateId(task.template);
    if (!ROADMAP_SCHEDULE_TEMPLATES.includes(template)) continue;
    const id = String(task.id || "");
    const name = String(task.name || id);
    const enabled = Boolean(task.enabled);
    const targetKind = String(task.target_kind || "assistant").trim().toLowerCase() === "session" ? "session" : "assistant";
    const running = Boolean(task.running_since)
      || Boolean(task.state?.running_since)
      || runStatus(task) === "running"
      || runStatus(task.state) === "running"
      || (Boolean(id) && runs.some((run) => String(run?.task || "") === id && run?.status === "running"));
    const keyBlocked = needsProjectKey(targetKind) && !keyState.ready;
    matched.push({
      idx,
      item: {
        task,
        id,
        name,
        enabled,
        template,
        targetKind,
        running,
        canRun: !keyBlocked,
        blockedReason: keyBlocked ? keyState.reason : "",
        blockedHint: keyBlocked ? keyState.hint : "",
        blockedEnv: keyBlocked ? keyState.env : "",
      },
    });
  }
  const rank = (entry) => (entry.item.enabled ? (entry.item.canRun ? 0 : 1) : 2);
  matched.sort((a, b) => rank(a) - rank(b) || a.idx - b.idx);
  return matched.map((entry) => entry.item);
}

/** The highest-priority configured roadmap task, or null when none is configured. */
export function pickPrimaryRoadmapTask(schedules = {}) {
  const tasks = configuredRoadmapTasks(schedules);
  return tasks[0] || null;
}

/** Whether any configured roadmap task (or schedules payload) currently has a running task. */
export function isAnyRoadmapTaskRunning(tasks = []) {
  if (Array.isArray(tasks)) {
    return tasks.some((item) => Boolean(item) && (
      Boolean(item.running)
      || Boolean(item.running_since)
      || Boolean(item.state?.running_since)
      || runStatus(item) === "running"
      || runStatus(item.state) === "running"
    ));
  }
  if (tasks && typeof tasks === "object" && Array.isArray(tasks.tasks)) {
    return configuredRoadmapTasks(tasks).some((item) => item.running);
  }
  return false;
}

/**
 * Latest logged run for a specific roadmap task (or across all configured roadmap tasks).
 * Compares timestamps when available so older synthetic pending proposals prepended by
 * the server do not shadow a newer run.
 */
export function findLatestRoadmapRun(schedules = {}, taskId = "") {
  const runs = Array.isArray(schedules?.runs) ? schedules.runs : [];
  if (!runs.length) return null;
  const wantedId = String(taskId || "").trim();
  const targetIds = wantedId
    ? new Set([wantedId])
    : new Set(configuredRoadmapTasks(schedules).map((item) => item.id).filter(Boolean));
  if (!targetIds.size) return null;
  let best = null;
  let bestTs = -Infinity;
  for (const run of runs) {
    if (!run || !targetIds.has(String(run.task || ""))) continue;
    const ts = roadmapRunTimestamp(run);
    if (!best || ts > bestTs || (ts === bestTs && run.status === "running" && best.status !== "running")) {
      best = run;
      bestTs = ts;
    }
  }
  return best;
}
