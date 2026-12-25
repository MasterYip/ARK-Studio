// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Lines (project): the line tag namespace (settings.branches,
// default "branch") and "Suggest line tags" (GET /api/project/branches/suggest,
// read only; rows are applied with POST /api/units/batch only when the
// person confirms).  Settings › Scheduled tasks (project): fixed prompts the
// built-in Assistant runs on a schedule with the project Assistant key
// (GET/POST /api/project/schedules; server internal/schedules).  Without a
// project key, tasks cannot be switched on and saved tasks that are on wait.
import { h, clear, fmtDateTime, relativeTime } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { openModal, toast, confirmDialog } from "../components.js";
import { foldSection } from "../fold-section.js";
import {
  validPrefix, suggestionRows, applyBatches, scheduleLabel, taskFromForm, formFor, runStatus, runSuggestionState, browserOffset, SCHEDULE_KINDS,
  TARGET_KINDS, needsProjectKey, projectKeyState, enableToggle, taskBlocked,
} from "../schedules-model.js";
import { lineLabel, validLinePath, branchTopicEntries } from "../needs-model.js";
import { canCap } from "../capabilities.js";

export const LINES_SECTION = "lines";
export const SCHEDULES_SECTION = "schedules";
// Settings › Agents & AI › Assistant (project), where the key variable is named.
export const PROJECT_ASSISTANT_SECTION = "projectAssistant";

// Suggest/apply line tags and rename a line: edit_graph. The branch prefix
// is routine config: manage_project (T-0571).
const canWrite = (ctx) => canCap(ctx.S.session, "edit_graph");
const isAdmin = (ctx) => canCap(ctx.S.session, "manage_project");

// ------------------------------------------------------------------ lines

export function linesPanel(ctx, { onDirtyChange = null } = {}) {
  const current = () => ctx.S.project?.settings?.branches?.prefix || "branch";
  const admin = isAdmin(ctx);
  const input = h("input", { class: "input", value: current(), maxlength: "24", style: { width: "160px" },
    disabled: admin ? undefined : true, "aria-label": t("lines.prefix") });
  const preview = h("code", { class: "muted", "data-lines-prefix-preview": "" });
  const syncDirty = () => {
    onDirtyChange?.(admin && input.value.trim() !== current());
  };
  const updatePreview = () => {
    preview.textContent = `${input.value.trim() || "branch"}:<${t("lines.name")}>`; // i18n-ignore: default tag namespace prefix
    syncDirty();
  };
  input.addEventListener("input", updatePreview);
  updatePreview();
  const status = h("span", { class: "muted" });
  const save = h("button", {
    class: "btn sm primary", type: "button", disabled: admin ? undefined : true,
    onclick: async () => {
      const value = input.value.trim();
      if (!validPrefix(value)) { status.textContent = t("lines.prefix_invalid"); return; }
      try {
        const data = await api.updateSettings({ branches: value === "branch" ? null : { prefix: value } });
        if (data?.settings && ctx.S.project) ctx.S.project = { ...ctx.S.project, settings: data.settings };
        onDirtyChange?.(false);
        status.textContent = t("lines.prefix_saved", { prefix: value });
        ctx.S.branches = null;
      } catch (err) { toast(err.message, "err"); }
    },
  }, t("action.save"));
  const results = h("div", { class: "lines-suggest", "data-lines-suggest": "" });
  const suggest = h("button", {
    class: "btn sm", type: "button", "data-lines-suggest-run": "1", disabled: canWrite(ctx) ? undefined : true,
    onclick: () => runSuggest(ctx, results),
  }, icon("sparkles", "sm"), t("lines.suggest"));
  return h("section", { class: "panel settings-panel lines-panel", "data-lines-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("lines.title"))),
    h("p", { class: "settings-lead" }, t("lines.lead")),
    h("div", { class: "settings-list" },
      h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" },
          h("label", { class: "settings-row-title settings-label" }, t("lines.prefix")),
          h("div", { class: "settings-row-desc" }, admin ? t("lines.prefix_hint") : t("lines.prefix_admin"))),
        h("div", { class: "settings-row-control" },
          input, preview, save, status))),
    h("div", { class: "settings-sub" }, t("lines.list_title")),
    linesList(ctx),
    h("div", { class: "settings-sub" }, t("lines.suggest_title")),
    h("p", { class: "muted small" }, t("lines.suggest_hint")),
    h("div", { class: "row tight" }, suggest,
      h("button", { class: "btn sm ghost", type: "button", onclick: () => ctx.openSettingsAt?.(SCHEDULES_SECTION) },
        icon("clock", "sm"), t("lines.to_schedules"))),
    results);
}

async function runSuggest(ctx, host) {
  clear(host);
  host.appendChild(h("div", { class: "muted" }, t("topic.loading")));
  let data;
  try { data = await api.branchSuggest({ limit: 400 }); } catch (err) { clear(host); host.appendChild(h("div", { class: "muted" }, err.message)); return; }
  const rows = suggestionRows(data);
  const picked = new Set(rows.map((row) => row.key));
  const paint = () => {
    clear(host);
    if (!rows.length) { host.appendChild(h("div", { class: "empty sm" }, t("lines.suggest_none"))); return; }
    const units = rows.reduce((n, row) => n + row.count, 0);
    host.appendChild(h("div", { class: "lines-suggest-head" },
      h("span", null, t("lines.suggest_found", { rows: rows.length, units, total: data.inherit_total ?? rows.length })),
      h("button", { class: "btn sm primary", type: "button", "data-lines-apply-all": "1",
        disabled: picked.size ? undefined : true, onclick: () => apply(rows.filter((row) => picked.has(row.key))) },
      t("lines.apply_selected", { n: picked.size }))));
    const table = h("div", { class: "lines-suggest-list", role: "table" });
    for (const row of rows) {
      const box = h("input", { type: "checkbox", checked: picked.has(row.key),
        onchange: (event) => { if (event.target.checked) picked.add(row.key); else picked.delete(row.key); paint(); } });
      table.appendChild(h("div", { class: `lines-suggest-row kind-${row.kind}`, role: "row", dataset: { key: row.key } },
        box,
        h("button", { class: "linklike lines-suggest-unit", type: "button", title: row.label,
          onclick: () => ctx.openUnit?.(row.units[row.kind === "line" ? 0 : 0]) }, row.label),
        h("span", { class: "lines-suggest-tags" }, row.tags.map((tag) => h("span", { class: "tag tag-branch" }, tag))),
        h("span", { class: "muted lines-suggest-why" },
          row.kind === "line" ? t("lines.new_line", { n: row.count }) : t("lines.from", { via: row.reason })),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => apply([row]) }, t("lines.apply"))));
    }
    host.appendChild(table);
  };
  const apply = async (chosen) => {
    if (!chosen.length) return;
    const n = chosen.reduce((sum, row) => sum + row.count, 0);
    if (!(await confirmDialog(t("lines.apply_confirm", { n }), { confirmLabel: t("lines.apply") }))) return;
    try {
      for (const body of applyBatches(chosen)) await api.batchUpdate(body);
      toast(t("lines.applied", { n }), "ok");
      for (const row of chosen) { rows.splice(rows.indexOf(row), 1); picked.delete(row.key); }
      ctx.S.branches = null;
      paint();
    } catch (err) { toast(err.message, "err"); }
  };
  paint();
}

// ------------------------------------------------------- scheduled tasks

export function schedulesPanel(ctx) {
  const body = h("div", { class: "schedules-body", "data-schedules": "" }, h("div", { class: "muted" }, t("topic.loading")));
  const panel = h("section", { class: "panel settings-panel schedules-panel", "data-schedules-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("schedule.title"))),
    h("p", { class: "settings-lead" }, t("schedule.lead")),
    body);
  const load = async () => {
    try { paintSchedules(ctx, body, await api.schedules(), load); } catch (err) { clear(body); body.appendChild(h("div", { class: "muted" }, err.message)); }
  };
  load();
  return panel;
}

const statusPill = (status) => h("span", { class: `schedule-status status-${status}` }, t(`schedule.status.${status}`));

function paintSchedules(ctx, host, data, reload) {
  clear(host);
  const edit = Boolean(data.can_edit);
  const post = async (body) => {
    try { paintSchedules(ctx, host, await api.schedulesPost(body), reload); return true; } catch (err) { toast(err.message, "err"); return false; }
  };
  if ((data.failing || []).length) {
    host.appendChild(h("div", { class: "schedule-failing", role: "alert" }, icon("alert", "sm"),
      data.failing.map((f) => h("span", null, t("schedule.failed_line", { name: f.name, error: f.error || "" })))));
  }
  const key = projectKeyState(data.project_key);
  if (!key.ready) host.appendChild(projectKeyNotice(ctx, key));
  const templates = data.templates || [];
  if (edit) {
    host.appendChild(h("div", { class: "row tight schedule-new" },
      h("span", { class: "muted" }, t("schedule.new_from")),
      ...templates.map((tpl) => h("button", { class: "btn sm", type: "button", dataset: { template: tpl.id },
        onclick: () => editTask(ctx, { ...tpl, name: getLang() === "zh" ? tpl.name : tpl.name_en }, post, data.project_key, { limits: data.limits, sessions: data.sessions || [] }) },
      icon("plus", "sm"), tpl.optional ? `${t("schedule.optional")} · ` : "", getLang() === "zh" ? tpl.name : tpl.name_en)),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => editTask(ctx, {}, post, data.project_key, { limits: data.limits, sessions: data.sessions || [] }) }, icon("plus", "sm"), t("schedule.blank"))));
  } else {
    host.appendChild(h("p", { class: "muted small" }, t("schedule.admin_only")));
  }
  const tasks = data.tasks || [];
  const builtin = edit ? data.builtin || [] : [];
  if (!tasks.length && !builtin.length) host.appendChild(h("div", { class: "empty sm" }, t("schedule.none")));
  // Built-in tasks every project has, off until switched on (saved from the template).
  for (const tpl of builtin) {
    const name = getLang() === "zh" ? tpl.name : tpl.name_en;
    const canEnable = !needsProjectKey(tpl.target_kind) || key.ready;
    const enable = async () => {
      const { task } = taskFromForm({ ...formFor({ ...tpl, name }, browserOffset()), enabled: true }, data.limits);
      if (await post({ action: "save", task })) toast(t("schedule.enabled_toast", { name }), "ok");
    };
    host.appendChild(h("article", { class: "schedule-row off", dataset: { scheduleBuiltin: tpl.id } },
      h("div", { class: "schedule-main" },
        h("div", { class: "schedule-line" },
          h("b", null, name),
          h("span", { class: `schedule-mode mode-${tpl.mode}` }, t(`schedule.mode.${tpl.mode}`)),
          h("span", { class: "muted" }, tpl.optional ? t("schedule.optional") : t("schedule.builtin_off"))),
        h("div", { class: "muted small" }, scheduleLabel(tpl.schedule, t))),
      h("div", { class: "schedule-actions" },
        h("button", { class: "btn sm primary", type: "button", "data-schedule-enable": tpl.id,
          disabled: canEnable ? undefined : true, title: canEnable ? undefined : t(key.hint, { env: key.env }), onclick: enable },
        t("schedule.enable")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => editTask(ctx, { ...tpl, name }, post, data.project_key, { limits: data.limits, sessions: data.sessions || [] }) }, t("action.edit")))));
  }
  for (const task of tasks) {
    const status = runStatus(task.state);
    const blocked = taskBlocked(task);
    const targetKind = task.target_kind === "session" ? "session" : "assistant";
    const canRunTask = !needsProjectKey(targetKind) || key.ready;
    const guardParts = [];
    if (targetKind === "session" && task.session_id) guardParts.push(task.session_id);
    if (targetKind === "session" && task.task_ref) guardParts.push(task.task_ref);
    if (task.skip_when_idle) guardParts.push(t("schedule.guard.skip_idle"));
    if (task.max_daily_runs) guardParts.push(t("schedule.guard.daily_runs", { used: task.state?.daily_runs || 0, max: task.max_daily_runs }));
    if (task.max_daily_usd) guardParts.push(t("schedule.guard.daily_usd", { used: Number(task.state?.daily_usd || 0).toFixed(2), max: Number(task.max_daily_usd).toFixed(2) }));
    host.appendChild(h("article", { class: `schedule-row ${task.enabled && !blocked ? "" : "off"}`.trim(), dataset: { schedule: task.id, targetKind } },
      h("div", { class: "schedule-main" },
        h("div", { class: "schedule-line" },
          h("b", null, task.name),
          h("span", { class: `schedule-target-pill target-${targetKind}` }, t(`schedule.target.${targetKind}`)),
          targetKind === "session" ? null : h("span", { class: `schedule-mode mode-${task.mode}` }, t(`schedule.mode.${task.mode}`)),
          task.enabled ? null : h("span", { class: "muted" }, t("schedule.disabled")),
          blocked ? h("span", { class: "schedule-status status-blocked", "data-schedule-blocked": "" }, t("schedule.status.blocked")) : statusPill(status)),
        h("div", { class: "muted small" },
          scheduleLabel(task.schedule, t), " · ",
          task.enabled && !blocked ? t("schedule.next", { at: fmtDateTime(task.next_at) }) : "",
          task.state?.last_run_at ? ` · ${t("schedule.last", { age: relativeTime(task.state.last_run_at) })}` : "",
          task.owner ? ` · ${t("schedule.saved_by", { owner: task.owner })}` : ""),
        guardParts.length ? h("div", { class: "muted small" }, guardParts.join(" · ")) : null,
        blocked ? h("div", { class: "schedule-error" }, t(key.hint, { env: key.env })) : null,
        status === "failed" ? h("div", { class: "schedule-error" }, task.state.last_error || "") : null),
      edit ? h("div", { class: "schedule-actions" },
        h("button", { class: "btn sm", type: "button", disabled: status === "running" || !canRunTask ? true : undefined,
          title: canRunTask ? undefined : t(key.hint, { env: key.env }),
          onclick: async () => { if (await post({ action: "run", id: task.id })) toast(t("schedule.started", { name: task.name }), "ok"); setTimeout(reload, 4000); } },
        icon("play", "sm"), t("schedule.run_now")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => editTask(ctx, task, post, data.project_key, { limits: data.limits, sessions: data.sessions || [] }) }, t("action.edit")),
        h("button", { class: "btn sm ghost", type: "button",
          onclick: async () => { if (await confirmDialog(t("schedule.delete_confirm", { name: task.name }), { danger: true })) post({ action: "delete", id: task.id }); } },
        icon("trash", "sm"))) : null));
  }
  const pendingWakes = data.heartbeat_queue?.pending || [];
  if (pendingWakes.length) {
    host.appendChild(h("div", { class: "schedule-heartbeat-queue", "data-heartbeat-queue": "" },
      h("strong", null, t("schedule.queue.title", { n: pendingWakes.length })),
      ...pendingWakes.map((w) => h("div", { class: "schedule-wake-row", dataset: { wakeId: w.id } },
        h("span", { class: "mono" }, `${w.session_id || w.schedule_id || w.id}${w.unit_uid ? ` · ${w.unit_uid}` : ""} (${t("schedule.queue.coalesced", { n: w.coalesced_count || 1 })})`),
        edit ? h("button", { type: "button", class: "btn sm ghost", onclick: () => post({ action: "cancel_wake", id: w.id }) }, t("action.cancel")) : null))));
  }
  const runs = data.runs || [];
  if (runs.length) {
    const runsEl = h("div", { class: "schedule-runs" }, runs.map((run) => {
      const sug = runSuggestionState(run);
      const applyRoadmap = async () => {
        if (!(await confirmDialog(t("schedule.apply_roadmap_confirm", { name: run.name }), { confirmLabel: t("schedule.apply_roadmap") }))) return;
        try {
          const res = await api.schedulesPost({ action: "apply_roadmap", run: run.id });
          paintSchedules(ctx, host, res, reload);
          toast(t("schedule.apply_roadmap_ok", { rev: res?.applied?.revision || "" }), "ok");
        } catch (err) {
          toast(err.message, "err");
        }
      };
      return h("div", { class: `schedule-run status-${run.status}`, dataset: { run: run.id } },
        h("div", { class: "schedule-line" },
          statusPill(run.status === "running" ? "running" : run.status),
          h("b", null, run.name),
          h("span", { class: "muted", title: fmtDateTime(run.started_at) }, relativeTime(run.started_at)),
          h("span", { class: "muted" }, t("schedule.run_stats", { steps: run.steps || 0, tokens: run.tokens || 0, n: (run.touched || []).length })),
          run.review ? h("button", { class: "linklike", type: "button", onclick: () => ctx.openUnit?.(run.review) }, t("schedule.review", { uid: run.review })) : null,
          sug.canApplyRoadmap && edit ? h("button", { class: "btn sm primary", type: "button", "data-apply-roadmap": run.id, onclick: applyRoadmap }, t("schedule.apply_roadmap")) : null,
          sug.kind === "roadmap_applied" ? h("span", { class: "schedule-status status-ok" }, t("schedule.applied_roadmap", { rev: sug.appliedRevision })) : null,
          h("button", { class: "linklike", type: "button", onclick: () => showTranscript(run) }, t("schedule.transcript"))),
        run.error ? h("div", { class: "schedule-error" }, run.error) : null,
        sug.summary ? h("div", { class: "schedule-proposal-summary" }, sug.summary) : null,
        sug.canApplyRoadmap && edit ? h("div", { class: "muted small" }, t("schedule.apply_roadmap_hint")) : null,
        sug.kind === "empty_stopped" ? h("div", { class: "muted small" }, t("schedule.no_proposals_stopped")) : null,
        sug.kind === "empty" ? h("div", { class: "muted small" }, t("schedule.no_proposals")) : null,
        run.summary ? h("div", { class: "schedule-summary" }, run.summary) : null,
        (run.touched || []).length ? h("div", { class: "muted small" }, run.touched.slice(0, 20).map((uid) =>
          h("button", { class: "linklike", type: "button", onclick: () => ctx.openUnit?.(uid) }, uid, " "))) : null);
    }));
    if (runs.length > 3) {
      host.appendChild(h("div", { class: "settings-fold-stack" },
        foldSection({ id: "schedule-runs", title: t("schedule.log"),
          summary: t("settings.fold.count", { n: runs.length }), body: runsEl }).el));
    } else {
      host.appendChild(h("div", { class: "settings-sub" }, t("schedule.log")));
      host.appendChild(runsEl);
    }
  }
}

async function showTranscript(run) {
  let data;
  try { data = await api.scheduleTranscript(run.id); } catch (err) { toast(err.message, "err"); return; }
  const list = (data.transcript || []).filter((m) => m && m.role !== "system");
  openModal({
    title: `${run.name} · ${fmtDateTime(run.started_at)}`, wide: true,
    body: h("div", { class: "schedule-transcript" }, list.map((m) => h("div", { class: `schedule-msg role-${m.role}` },
      h("b", null, m.role), " ",
      h("pre", null, [m.content || "", ...(m.tool_calls || []).map((c) => `→ ${c.function?.name}(${c.function?.arguments || ""})`)].filter(Boolean).join("\n"))))),
    actions: [{ label: t("action.close"), ghost: true }],
  });
}

// Why tasks cannot be switched on, with the way to Project › Agents ›
// Assistant (project).  `onOpen` runs before the jump (closes a dialog).
export function projectKeyNotice(ctx, key, onOpen = null) {
  return h("div", { class: "schedule-key-notice", role: "status", "data-schedule-key": key.reason },
    icon("alert", "sm"),
    h("span", null, t(key.hint, { env: key.env }), " ", t("schedule.needs_key.admin")),
    h("button", { class: "linklike", type: "button", "data-open-project-assistant": "",
      onclick: () => { onOpen?.(); ctx.openSettingsAt?.(PROJECT_ASSISTANT_SECTION); } }, t("schedule.open_project_assistant")));
}

function editTask(ctx, source, post, projectKey, { limits = null, sessions = [] } = {}) {
  const form = formFor(source, browserOffset());
  let wantedEnabled = form.enabled;
  const toggle = enableToggle(projectKey, form.enabled, form.target_kind);
  form.enabled = toggle.checked;
  let modal = null;
  const field = (label, control, hint = "") => h("label", { class: "schedule-field" }, h("span", null, label), control,
    hint ? h("small", { class: "muted" }, hint) : null);
  const input = (key, attrs = {}) => {
    const el = h("input", { class: "input", value: form[key] ?? "", ...attrs });
    el.addEventListener("input", () => { form[key] = el.value; });
    return el;
  };
  const select = (key, options, { onChange = null, attrs = {} } = {}) => {
    const el = h("select", { class: "input", ...attrs }, options.map(([value, label]) => h("option", { value, selected: String(form[key]) === String(value) ? true : undefined }, label)));
    el.addEventListener("change", () => { form[key] = el.value; onChange?.(el.value); });
    return el;
  };
  const prompt = h("textarea", { class: "input", rows: "10" }, form.prompt);
  prompt.addEventListener("input", () => { form.prompt = prompt.value; });
  const kindRow = h("div", { class: "row tight" });
  const paintKind = () => {
    clear(kindRow);
    kindRow.append(select("kind", SCHEDULE_KINDS.map((k) => [k, t(`schedule.kind.${k}`)]), { onChange: paintKind }));
    if (form.kind === "hours") kindRow.append(input("every", { type: "number", min: "1", max: "168", style: { width: "80px" } }), h("span", null, t("schedule.hours")));
    else {
      if (form.kind === "weekly") kindRow.append(select("weekday", [0, 1, 2, 3, 4, 5, 6].map((d) => [d, t(`schedule.weekday.${d}`)])));
      kindRow.append(input("at", { type: "time" }));
    }
  };
  paintKind();

  const sessionOpts = [["", t("schedule.session_auto")]];
  const seenSessions = new Set([""]);
  for (const s of sessions || []) {
    if (!s?.id || seenSessions.has(s.id)) continue;
    seenSessions.add(s.id);
    const meta = [s.platform, s.status].filter(Boolean).join(" · ");
    sessionOpts.push([s.id, `${s.title || s.id}${meta ? ` (${meta})` : ""}`]);
  }
  if (form.session_id && !seenSessions.has(form.session_id)) {
    sessionOpts.push([form.session_id, form.session_id]);
  }
  const platforms = ["claude", "codex", "gemini", "opencode", "cursor", "antigravity"]; // i18n-ignore: harness ids
  if (form.platform && !platforms.includes(form.platform)) platforms.push(form.platform);

  const sessionFields = h("div", { class: "schedule-session-fields", "data-schedule-session-fields": "" },
    field(t("schedule.session_id"), select("session_id", sessionOpts, { attrs: { "data-schedule-session-id": "" } }), t("schedule.session_id_hint")),
    h("div", { class: "row tight" },
      field(t("schedule.platform"), select("platform", platforms.map((p) => [p, p]), { attrs: { "data-schedule-platform": "" } })),
      field(t("schedule.task_ref"), input("task_ref", { maxlength: "32", placeholder: "T-0001", "data-schedule-task-ref": "", style: { width: "120px" } })), // i18n-ignore: example UID
      field(t("schedule.coalesce_sec"), input("coalesce_window_sec", { type: "number", min: "0", max: "300", placeholder: "15", "data-schedule-coalesce": "", style: { width: "96px" } }))));

  const assistantFields = h("div", { class: "schedule-assistant-fields", "data-schedule-assistant-fields": "" },
    field(t("schedule.mode_label"), select("mode", [["suggest", t("schedule.mode.suggest")], ["apply", t("schedule.mode.apply")]]), t("schedule.mode_hint")),
    h("div", { class: "row tight" },
      field(t("schedule.max_steps"), input("max_steps", { type: "number", min: "1", max: String(limits?.max_steps || 200), placeholder: t("schedule.unlimited"), style: { width: "100px" } })),
      field(t("schedule.max_writes"), input("max_writes", { type: "number", min: "1", max: String(limits?.max_writes || 500), placeholder: t("schedule.unlimited"), style: { width: "100px" } })),
      field(t("schedule.max_tokens"), input("max_tokens", { type: "text", inputmode: "decimal", placeholder: t("schedule.unlimited"), style: { width: "110px" } }))));

  const skipIdle = h("input", { type: "checkbox", checked: form.skip_when_idle ? true : undefined, "data-schedule-skip-idle": "" });
  skipIdle.addEventListener("change", () => { form.skip_when_idle = skipIdle.checked; });
  const guardFields = h("div", { class: "schedule-guard-fields", "data-schedule-guard-fields": "" },
    h("label", { class: "row tight" }, skipIdle, t("schedule.skip_when_idle")),
    h("div", { class: "row tight" },
      field(t("schedule.max_daily_runs"), input("max_daily_runs", { type: "number", min: "0", max: "200", placeholder: t("schedule.unlimited"), "data-schedule-max-daily-runs": "", style: { width: "110px" } })),
      field(t("schedule.max_daily_usd"), input("max_daily_usd", { type: "number", step: "0.01", min: "0", placeholder: t("schedule.unlimited"), "data-schedule-max-daily-usd": "", style: { width: "110px" } }))));

  const enabled = h("input", { type: "checkbox", checked: toggle.checked ? true : undefined, disabled: toggle.disabled ? true : undefined,
    "data-schedule-enabled": "" });
  enabled.addEventListener("change", () => { wantedEnabled = enabled.checked; form.enabled = enabled.checked; });
  const keyNoticeHost = h("div", { class: "schedule-key-notice-host" });
  const ownerHint = h("p", { class: "muted small" });
  const syncTarget = () => {
    const isSession = form.target_kind === "session";
    sessionFields.hidden = !isSession;
    assistantFields.hidden = isSession;
    const next = enableToggle(projectKey, wantedEnabled, form.target_kind);
    enabled.disabled = next.disabled;
    enabled.checked = next.checked;
    form.enabled = next.checked;
    clear(keyNoticeHost);
    if (next.disabled) keyNoticeHost.appendChild(projectKeyNotice(ctx, projectKeyState(projectKey), () => modal?.close(false)));
    ownerHint.textContent = isSession ? t("schedule.session_owner_hint") : t("schedule.owner_hint");
  };
  syncTarget();

  const body = h("div", { class: "schedule-form" },
    field(t("schedule.name"), input("name", { maxlength: "80" })),
    field(t("schedule.target_label"), select("target_kind", TARGET_KINDS.map((k) => [k, t(`schedule.target.${k}`)]), {
      onChange: syncTarget,
      attrs: { "data-schedule-target-kind": "" },
    }), t("schedule.target_hint")),
    sessionFields,
    field(t("schedule.prompt"), prompt, t("schedule.prompt_hint")),
    field(t("schedule.when"), kindRow, t("schedule.when_hint")),
    assistantFields,
    guardFields,
    h("label", { class: "row tight" }, enabled, t("schedule.enabled")),
    keyNoticeHost,
    ownerHint);
  modal = openModal({
    title: form.id ? t("schedule.edit_title") : t("schedule.new_title"), body, wide: true,
    actions: [
      { label: t("action.cancel"), ghost: true },
      { label: t("action.save"), primary: true, onClick: async () => {
        const { task, errors } = taskFromForm(form, limits);
        if (errors.length) { toast(t("schedule.form_errors", { fields: errors.join(", ") }), "err"); return false; }
        return post({ action: "save", task });
      } },
    ],
  });
}

// The project's lines as a tree, each with "Rename / move".
function linesList(ctx) {
  const host = h("div", { class: "lines-list", "data-lines-list": "" }, h("div", { class: "muted" }, t("topic.loading")));
  const load = async () => {
    let data;
    try { data = await api.branches(); } catch (err) { clear(host); host.appendChild(h("div", { class: "muted" }, err.message)); return; }
    clear(host);
    const lines = branchTopicEntries(data.items || []).sort((a, b) => a.name.localeCompare(b.name));
    if (!lines.length) { host.appendChild(h("div", { class: "empty sm" }, t("lines.none", { prefix: data.prefix || "branch" }))); return; }
    for (const line of lines) {
      const depth = line.name.split("/").length - 1;
      host.appendChild(h("div", { class: "lines-list-row", style: { paddingLeft: `${8 + depth * 16}px` }, dataset: { line: line.name } },
        h("button", { class: "linklike", type: "button", title: line.tag, onclick: () => ctx.openTopic?.(line.ref) },
          depth ? line.name.split("/").at(-1) : line.name),
        h("span", { class: "muted small" }, t("lines.units", { n: line.units }), line.pending ? ` · ${t("lines.pending", { n: line.pending })}` : ""),
        line.status !== "active" ? h("span", { class: `branch-badge status-${line.status}` }, t(`branch.status.${line.status}`)) : null,
        canWrite(ctx) ? h("button", { class: "btn sm ghost", type: "button", onclick: () => openLineRename(ctx, line.name, load) },
          t("lines.rename")) : null));
    }
  };
  load();
  return host;
}

/**
 * "Rename / move line": the new path, a preview of every tag that changes
 * (the line and the lines below it), then the change in one batch with an
 * Undo in the toast.
 */
export function openLineRename(ctx, from, onDone = () => {}) {
  const input = h("input", { class: "input", value: from, "aria-label": t("lines.rename_to") });
  const preview = h("div", { class: "lines-rename-preview" });
  let shown = "";
  const check = async () => {
    const to = input.value.trim();
    clear(preview);
    if (!validLinePath(to) || to === from) { preview.appendChild(h("div", { class: "muted" }, t("lines.rename_invalid"))); return null; }
    try {
      const data = await api.renameLine({ from, to, dry_run: true });
      shown = to;
      preview.appendChild(h("div", null, t("lines.rename_preview", { n: data.units, tags: data.changes.length, topics: data.topics.length })));
      preview.appendChild(h("div", { class: "lines-rename-rows" }, data.changes.slice(0, 200).map((c) =>
        h("div", { class: "muted small" }, `${c.uid} · ${c.from} → ${c.to}`))));
      return data;
    } catch (err) { preview.appendChild(h("div", { class: "muted" }, err.message)); return null; }
  };
  let timer = 0;
  input.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(check, 300); });
  openModal({
    title: t("lines.rename_title", { name: lineLabel(from) }), wide: true,
    body: h("div", { class: "schedule-form" },
      h("label", { class: "schedule-field" }, h("span", null, t("lines.rename_to")), input, h("small", { class: "muted" }, t("lines.rename_hint"))),
      preview),
    actions: [
      { label: t("action.cancel"), ghost: true },
      { label: t("lines.rename"), primary: true, onClick: async () => {
        const to = input.value.trim();
        if (shown !== to && !(await check())) return false;
        try {
          const done = await api.renameLine({ from, to });
          const uids = [...new Set((done.changes || []).map((c) => c.uid))];
          ctx.S.branches = null;
          toast(t("lines.renamed", { from: lineLabel(from), to: lineLabel(to), n: uids.length }), "ok", {
            duration: 10000,
            action: { label: t("lines.undo"), onClick: async () => {
              try { await api.renameLine({ from: to, to: from, units: uids }); ctx.S.branches = null; onDone(); toast(t("lines.rename_undone"), "ok"); } catch (err) { toast(err.message, "err"); }
            } },
          });
          onDone();
          return true;
        } catch (err) { toast(err.message, "err"); return false; }
      } },
    ],
  });
  setTimeout(() => { input.focus(); input.select(); }, 30);
}
