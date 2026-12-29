// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Sub-agents and background tasks of one agent session, derived from its
// transcript alone (no extra requests; a resumed session rebuilds the same
// list).  Two kinds, kept apart everywhere:
//   - sub-agents: Task / Agent calls (in the foreground or the background)
//     and ARK sessions started as sub-agents of this one;
//   - background tasks: commands that run in the background (Bash with
//     run_in_background, a command moved to the background, monitors).
// Dependency-free (tests load it in a bare VM).
//
// Input: transcript items, or the reply's `activity` list (the same items
// without their outputs).  The server keeps Claude Code's task events on the
// tool call that started the task (`task`: id, type, status, background,
// description, last, summary, total_tokens, …); a task whose call is not in
// the transcript is an item {type: "task"}.  Other agents only have the
// calls: a run_in_background input, a KillShell / BashOutput call, an
// "<task-notification>" text.
//
// Entry: { key, id, kind: "subagent" | "background", source: "tool" | "task"
//   | "session", label, detail, model, status: running | completed | failed
//   | stopped, startedAt, endedAt, durationMs, lastOutput, tokens, itemId,
//   sessionId, background }

const AGENT_TOOLS = new Set([
  "task", "agent",
  "spawn_agent",
  "subagent", "dispatch_agent",
  "invoke_subagent", "run_workflow",
  "invoke_agent", "delegate_to_agent",
  "codebase_investigator", "generalist", "cli_help", "browser_agent",
]);
const COMMAND_TOOLS = new Set([
  "bash", "shell", "command", "exec", "execute", "terminal", "powershell",
  "monitor", "exec_command",
  "run_command", "schedule",
  "run_shell_command",
]);
const KILL_TOOLS = new Set(["killshell", "killbash", "taskstop", "kill_shell", "stop_task", "close_agent", "codex.close_agent", "job_kill"]);
const WAKE_TOOLS = new Set(["send_message", "sendmessage", "codex.send_input", "send_input", "codex.resume_agent", "resume_agent"]);
const OUTPUT_TOOLS = new Set(["bashoutput", "taskoutput", "bash_output", "task_output"]);
const DIRECT_AGY_BG_RE = /^(?:(?:Created|Completed) At:[^\n]*\n)*Tool is running as a background task with task id:\s*([^\s"'<>]+)/i;
const GEMINI_BG_PIDS_RE = /(?:^|\n)Background PIDs:\s*(.+)/i;
const ACTIVE_SESSION = ["starting", "running", "idle", "stopping"];
const STATUS_ORDER = { running: 0, failed: 1, stopped: 2, completed: 3 };
// The ARK update watcher (feed listener) is plumbing: it shows in the
// background-task chip but does not keep a session busy.
const WATCHER_RE = /ark[-_ ]?watch|ark[-_ ]?server(?:\.exe)?["']?\s+agent\s+watch|\/api\/agent\/v1\/updates|agentwatch|ark_wake/i;

/** Is this background entry the ARK watcher? */
export function isWatcherEntry(entry) {
  return entry?.kind === "background" && [entry.label, entry.detail, entry.command, entry.CommandLine].some((text) => text && WATCHER_RE.test(text));
}

const lower = (value) => String(value ?? "").trim().toLowerCase();
const obj = (value) => (value && typeof value === "object" && !Array.isArray(value) ? value : {});

function textOf(value) {
  if (value == null) return "";
  if (typeof value === "string") return value;
  if (Array.isArray(value)) return value.map((part) => (typeof part === "string" ? part : part?.text || "")).join("\n");
  if (typeof value === "object" && typeof value.text === "string") return value.text;
  try { return JSON.stringify(value); } catch { return String(value); }
}

export function lastLine(value, limit = 200) {
  const lines = textOf(value).replace(/<\/?[a-z_-]+>/gi, "\n").split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
  const line = lines[lines.length - 1] || "";
  return line.length > limit ? `${line.slice(0, limit - 1)}…` : line;
}

function firstLine(value, limit = 120) {
  const line = textOf(value).split(/\r?\n/).map((part) => part.trim()).find(Boolean) || "";
  return line.length > limit ? `${line.slice(0, limit - 1)}…` : line;
}

/** completed | failed | stopped | running from the many spellings agents use. */
export function normalizeTaskStatus(value) {
  const status = lower(value);
  if (!status) return "";
  if (["completed", "complete", "done", "success", "succeeded", "ok", "finished", "exited"].includes(status)) return "completed";
  if (["failed", "error", "errored", "failure", "timeout", "timed_out"].includes(status)) return "failed";
  if (["killed", "stopped", "cancelled", "canceled", "interrupted", "aborted", "inactive"].includes(status)) return "stopped";
  if (["running", "started", "in_progress", "pending", "queued", "async_launched", "launched"].includes(status)) return "running";
  return "";
}

function isSwarmAdd(item) {
  const input = obj(item?.input);
  return lower(item?.name) === "swarm" && lower(input.action ?? input.Action) === "add";
}

function isSwarmKill(item) {
  const input = obj(item?.input);
  return lower(item?.name) === "swarm" && lower(input.action ?? input.Action) === "kill";
}

function swarmWorkerTaskId(input) {
  const src = obj(input);
  const name = String(src.name || src.Name || "").trim();
  return name ? `swarm:${name}` : "";
}

function hasGeminiBackgroundPids(output) {
  const match = textOf(output).match(GEMINI_BG_PIDS_RE);
  if (!match) return false;
  const val = lower(match[1]).replace(/[\[\]()]/g, "").trim();
  return Boolean(val && val !== "none" && val !== "null" && val !== "-");
}

function backgroundId(item) {
  const name = lower(item?.name);
  const meta = obj(item?.meta);
  const task = obj(item?.task);
  const input = obj(item?.input);
  const direct = task.id || meta.backgroundTaskId || meta.background_task_id || meta.shellId || meta.bash_id || meta.task_id
    || meta.agentId || meta.agent_id || meta.conversationId || meta.conversation_id
    || input.conversation_id || input.conversationId
    || (isSwarmAdd(item) ? swarmWorkerTaskId(input) : "");
  if (direct) return String(direct);
  const output = textOf(item?.output);
  if (COMMAND_TOOLS.has(name) || name === "run_workflow" || !name) {
    const directBg = output.trim().match(DIRECT_AGY_BG_RE);
    if (directBg) return directBg[1].replace(/[.,;]+$/, "");
  }
  const match = output.match(/(?:^|\n)Task:\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\s|$)/i)
    || output.match(/\bwith ID:\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\s|$)/i)
    || output.match(/\bagentId:\s*([A-Za-z0-9_./:-]+)/i)
    || output.match(/\b(?:shell|task) id:\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\s|$)/i)
    || output.match(/"conversation(?:Id|_id)"\s*:\s*"([A-Za-z0-9_.-]+)"/i)
    || output.match(/\bconversation[_ ]?id:\s*([A-Za-z0-9_.-]+)/i);
  return match ? match[1] : "";
}

function extractJsonArray(value) {
  const text = textOf(value).trim();
  if (!text) return [];
  try {
    const parsed = JSON.parse(text);
    if (Array.isArray(parsed)) return parsed;
  } catch {}
  const start = text.indexOf("[");
  const end = text.lastIndexOf("]");
  if (start >= 0 && end > start) {
    try {
      const parsed = JSON.parse(text.slice(start, end + 1));
      if (Array.isArray(parsed)) return parsed;
    } catch {}
  }
  return [];
}

function extractSubagentListSnapshot(value) {
  const text = textOf(value).trim();
  const rows = extractJsonArray(text);
  if (!text || text.includes("<truncated") || text.includes("The tool's output was truncated")) { // i18n-ignore: protocol truncation sentinel
    return { rows, complete: false };
  }
  const m = text.match(/You have (\d+) active subagent/i);
  if (m) return { rows, complete: rows.length === Number(m[1]) };
  if (text.startsWith("[") && text.endsWith("]")) return { rows, complete: true };
  return { rows, complete: false };
}

function extractKilledRoles(value) {
  const m = textOf(value).match(/(?:^|\n)Killed roles:\s*([^\n]+)/i);
  if (!m) return [];
  return m[1].split(",").map((s) => s.trim()).filter(Boolean);
}

function mapSubagentListState(value) {
  const status = lower(value);
  if (status === "idle") return "completed";
  return normalizeTaskStatus(status);
}

const AGY_TASK_NOTICE_RE = /Task id "([^"]+)" (finished with result:|was cancel+ed(?:\s+with result:)?)/gi;
const AGY_NONZERO_EXIT_RE = /Command exited with code\s+(?!0\b)-?\d+/i;

function applySystemTaskNotices(text, at, byTask, finish) {
  if (!text || !text.includes("Task")) return; // i18n-ignore: fast pre-check for AGY_TASK_NOTICE_RE
  const matches = [...text.matchAll(AGY_TASK_NOTICE_RE)];
  for (let i = 0; i < matches.length; i++) {
    const m = matches[i];
    const entry = byTask.get(m[1]);
    if (!entry) continue;
    const bodyStart = m.index + m[0].length;
    const bodyEnd = i + 1 < matches.length ? matches[i + 1].index : text.length;
    const body = text.slice(bodyStart, bodyEnd).replace(/<\/?SYSTEM_MESSAGE>/gi, "");
    if (lower(m[2]).startsWith("was cancel")) {
      finish(entry, "stopped", at, body);
    } else {
      finish(entry, AGY_NONZERO_EXIT_RE.test(body) ? "failed" : "completed", at, body);
    }
  }
}

function targetId(input) {
  const src = obj(input);
  return String(
    src.shell_id || src.bash_id || src.task_id || src.TaskId || src.taskId
    || src.agent_id || src.conversation_id || src.conversationId || src.ConversationId
    || src.job_id || src.jobId || src.id || ""
  );
}

function manageTaskOutputLine(output) {
  const text = textOf(output);
  const match = text.match(/(?:^|\n)Log output:[ \t]*\r?\n?([\s\S]*)$/i);
  if (match) return lastLine(match[1]);
  return lastLine(text);
}

function outputStatus(output) {
  const text = textOf(output);
  const tag = text.match(/<status>\s*([a-z_]+)\s*<\/status>/i);
  if (tag) return normalizeTaskStatus(tag[1]);
  const field = text.match(/"status"\s*:\s*"([a-z_]+)"/i) || text.match(/\bstatus:\s*([a-z_]+)/i);
  return field ? normalizeTaskStatus(field[1]) : "";
}

function durationMs(start, end, now) {
  const from = Date.parse(start || "");
  const to = end ? Date.parse(end) : now;
  return Number.isFinite(from) && Number.isFinite(to) ? Math.max(0, to - from) : null;
}

function isBackgroundTool(item) {
  const name = lower(item?.name);
  const task = obj(item?.task);
  const input = obj(item?.input);
  const meta = obj(item?.meta);
  if (task.background || input.run_in_background || input.IsDaemon || input.is_daemon
    || input.is_background || meta.isAsync || name === "schedule") {
    return true;
  }
  if (!COMMAND_TOOLS.has(name)) return false;
  const output = textOf(item?.output).trim();
  if (DIRECT_AGY_BG_RE.test(output)) return true;
  if (name === "run_shell_command" && hasGeminiBackgroundPids(output)) return true;
  return false;
}

/** Is this tool item a sub-agent call, a background command, or neither? */
export function toolActivityKind(item) {
  const name = lower(item?.name);
  const task = obj(item?.task);
  if (AGENT_TOOLS.has(name) || lower(task.type) === "agent" || isSwarmAdd(item)) return "subagent";
  if (isBackgroundTool(item)) return "background";
  return "";
}

/**
 * Sub-agents and background tasks of `session` from its transcript `items`;
 * `sessions` (optional) adds ARK child sessions.  Returns
 * { entries, subagents, background, runningSubagents, runningBackground }.
 */
export function sessionActivity(items = [], { session = null, sessions = [], now = Date.now() } = {}) {
  const entries = [];
  const byTask = new Map();   // task / shell id -> entry
  const sessionActive = !session || ACTIVE_SESSION.includes(session.status);

  const remember = (entry) => {
    entries.push(entry);
    if (entry.id) byTask.set(entry.id, entry);
    return entry;
  };
  const finish = (entry, status, at, summary = "") => {
    if (!entry || !status) return;
    entry.status = status;
    if (status === "running") entry.endedAt = null;
    else entry.endedAt = at || entry.endedAt || null;
    if (summary) entry.lastOutput = lastLine(summary);
  };

  const listItems = items || [];
  const parentNativeId = String(session?.native_session_id || "");
  for (let idx = 0; idx < listItems.length; idx++) {
    const item = listItems[idx];
    if (!item) continue;
    if (item.type === "task") {
      // A task whose call is not in this transcript (a resumed session).
      const task = obj(item.task);
      const id = String(task.id || "");
      const normStatus = normalizeTaskStatus(task.status);
      const existing = id ? byTask.get(id) : null;
      if (existing) {
        existing.effectiveIdx = Math.max(existing.effectiveIdx ?? 0, idx);
        finish(existing, normStatus, task.ended_at, task.summary);
        continue;
      }
      const kind = lower(task.type) === "agent" ? "subagent" : "background";
      const status = normStatus || "running";
      remember({
        key: `task:${id || item.id}`, id, kind, source: "task", background: kind === "background" || Boolean(task.background),
        label: firstLine(task.description || task.summary || id), detail: String(task.subagent_type || ""), model: "",
        status, baseRunning: status === "running", effectiveIdx: idx,
        startedAt: task.started_at || item.at || null,
        endedAt: status === "running" ? null : (task.ended_at || null), lastOutput: lastLine(task.summary || task.last || ""),
        tokens: Number(task.total_tokens) || null, itemId: item.id,
      });
      continue;
    }
    if (item.type === "notice" && item.level === "task") {
      // Older transcripts kept task events as notices.
      const entry = byTask.get(String(item.task_id || ""));
      finish(entry, normalizeTaskStatus(item.task_status), item.at, item.summary || item.text);
      if (!entry) applySystemTaskNotices(textOf(item.text ?? item.summary ?? ""), item.at, byTask, finish);
      continue;
    }
    if (item.type === "user" || item.type === "notice" || item.type === "system"
        || (item.type === "message" && (item.role === "user" || item.role === "system"))) {
      applySystemTaskNotices(textOf(item.text ?? item.content ?? item.summary ?? ""), item.at, byTask, finish);
      continue;
    }
    if (item.type !== "tool") continue;
    const name = lower(item.name);
    const input = obj(item.input);
    if (KILL_TOOLS.has(name)) {
      if (item.status !== "error") {
        const directId = targetId(input);
        if (directId) finish(byTask.get(directId), "stopped", item.completed_at || item.at);
        if (Array.isArray(input.receivers)) {
          for (const rawId of input.receivers) {
            const id = String(rawId || "").trim();
            if (id) finish(byTask.get(id), "stopped", item.completed_at || item.at);
          }
        }
      }
      continue;
    }
    if (name === "manage_task") {
      const action = lower(input.Action ?? input.action);
      const id = targetId(input) || backgroundId({ output: item.output });
      let entry = id ? byTask.get(id) : null;
      if (action === "kill") {
        if (item.status !== "error") {
          finish(entry, "stopped", item.completed_at || item.at);
        } else {
          const m = textOf(item.output).match(/task(?:\s+"([^"]+)")?\s+is not running\s*\(\s*status:\s*([A-Za-z_]+)\s*\)/i);
          if (m) {
            if (!entry && m[1]) entry = byTask.get(m[1]);
            finish(entry, normalizeTaskStatus(m[2]) || "completed", item.completed_at || item.at);
          }
        }
      } else if (action === "status") {
        if (entry && item.output != null) {
          const line = manageTaskOutputLine(item.output);
          if (line && entry.status === "running") entry.lastOutput = line;
          const polled = outputStatus(item.output);
          // A historical manage_task(status) snapshot saying RUNNING must never
          // downgrade a task whose authoritative item.task.status already settled.
          if (polled && (polled !== "running" || entry.status === "running")) {
            finish(entry, polled, item.completed_at || item.at);
          }
        }
      }
      continue;
    }
    if (isSwarmKill(item)) {
      if (item.status !== "error") {
        const wid = swarmWorkerTaskId(input);
        if (wid) finish(byTask.get(wid), "stopped", item.completed_at || item.at);
      }
      continue;
    }
    if (WAKE_TOOLS.has(name)) {
      if (item.status !== "error") {
        const targets = [];
        if (name === "send_message" || name === "sendmessage") {
          const rec = String(input.Recipient || input.recipient || input.to || "").trim();
          if (rec) targets.push(rec);
        } else {
          if (Array.isArray(input.receivers)) {
            for (const rawId of input.receivers) {
              const id = String(rawId || "").trim();
              if (id) targets.push(id);
            }
          }
          const single = String(input.agent_id || input.id || input.resume || "").trim();
          if (single) targets.push(single);
        }
        const task = obj(item.task);
        const taskId = String(task.id || "").trim();
        const taskStatus = normalizeTaskStatus(task.status);
        for (const tid of targets) {
          if (!tid || (parentNativeId && tid === parentNativeId)) continue;
          const existing = byTask.get(tid);
          if (existing) {
            existing.effectiveIdx = idx;
            if (taskStatus && (!taskId || taskId === tid)) {
              existing.baseRunning = taskStatus === "running";
              existing.settledByManage = false;
              finish(existing, taskStatus, task.ended_at || item.completed_at || item.at, task.summary);
            } else if (existing.settledByManage && existing.baseRunning) {
              existing.settledByManage = false;
              finish(existing, "running", null);
            }
          } else if (taskId && taskId === tid && taskStatus) {
            const kind = lower(task.type) === "agent" ? "subagent" : "background";
            remember({
              key: `task:${taskId}`, id: taskId, kind, source: "task",
              background: kind === "background" || Boolean(task.background),
              label: firstLine(task.description || task.summary || taskId), detail: String(task.subagent_type || ""),
              model: String(task.model || ""), status: taskStatus, baseRunning: taskStatus === "running",
              effectiveIdx: idx, startedAt: task.started_at || item.at || null,
              endedAt: taskStatus === "running" ? null : (task.ended_at || null),
              lastOutput: lastLine(task.summary || task.last || ""),
              tokens: Number(task.total_tokens) || null, itemId: item.id,
            });
          }
        }
      }
      continue;
    }
    if (name === "manage_subagents") {
      const action = lower(input.Action ?? input.action);
      if (item.status !== "error") {
        if (action === "kill") {
          const ids = [
            ...(Array.isArray(input.ConversationIds) ? input.ConversationIds : []),
            ...(Array.isArray(input.conversation_ids) ? input.conversation_ids : []),
            ...(Array.isArray(input.conversationIds) ? input.conversationIds : []),
          ];
          const single = targetId(input);
          if (single) ids.push(single);
          for (const rawId of ids) {
            const id = String(rawId || "").trim();
            const target = id ? byTask.get(id) : null;
            if (target && (target.effectiveIdx ?? 0) < idx) {
              target.settledByManage = true;
              finish(target, "stopped", item.completed_at || item.at);
            }
          }
          const killedRoles = extractKilledRoles(item.output).map((r) => lower(r));
          if (killedRoles.length) {
            const roleSet = new Set(killedRoles);
            for (const entry of entries) {
              if (entry.toolName === "invoke_subagent" && entry.status === "running" && (entry.effectiveIdx ?? 0) < idx && roleSet.has(lower(entry.label))) {
                entry.settledByManage = true;
                finish(entry, "stopped", item.completed_at || item.at);
              }
            }
          }
        } else if (action === "kill_all") {
          for (const entry of entries) {
            if (entry.kind === "subagent" && entry.status === "running" && (entry.effectiveIdx ?? 0) < idx) {
              entry.settledByManage = true;
              finish(entry, "stopped", item.completed_at || item.at);
            }
          }
        } else if (action === "list" || !action) {
          const { rows, complete } = extractSubagentListSnapshot(item.output);
          const presentIds = new Set();
          for (const row of rows) {
            if (!row || typeof row !== "object") continue;
            const id = String(row.conversationId || row.conversation_id || row.id || "").trim();
            if (!id) continue;
            presentIds.add(id);
            const mappedStatus = mapSubagentListState(row.state ?? row.status);
            const target = byTask.get(id);
            if (mappedStatus && target && (mappedStatus !== "running" || target.status === "running")) {
              if (mappedStatus !== "running") target.settledByManage = true;
              finish(
                target,
                mappedStatus,
                item.completed_at || item.at || row.lastStepTime || row.last_step_time,
                row.stateDetail || row.state_detail || "",
              );
            }
          }
          if (complete) {
            for (const entry of entries) {
              if (entry.toolName !== "invoke_subagent" || entry.status !== "running") continue;
              if ((entry.effectiveIdx ?? 0) >= idx) continue;
              if (presentIds.size === 0 || (entry.id && !presentIds.has(entry.id))) {
                entry.settledByManage = true;
                finish(entry, "stopped", item.completed_at || item.at);
              }
            }
          }
        }
      }
      continue;
    }
    if (OUTPUT_TOOLS.has(name)) {
      const entry = byTask.get(targetId(input));
      if (entry && item.output != null) {
        const line = lastLine(item.output);
        if (line && entry.status === "running") entry.lastOutput = line;
        const polled = outputStatus(item.output);
        if (polled && (polled !== "running" || entry.status === "running")) {
          finish(entry, polled, item.completed_at || item.at);
        }
      }
      continue;
    }
    const kind = toolActivityKind(item);
    if (!kind) continue;
    const task = obj(item.task);
    const meta = obj(item.meta);
    const background = kind === "background" || isBackgroundTool(item) || isSwarmAdd(item);
    const toolStatus = item.status === "error" ? "failed" : item.status === "running" ? "running" : "completed";
    // A task record knows best; a background call returned at once, so
    // without one it runs until a notification says otherwise.
    let status = normalizeTaskStatus(task.status) || (background ? (toolStatus === "failed" ? "failed" : "running") : toolStatus);
    if (!normalizeTaskStatus(task.status) && !background) status = toolStatus;
    const command = String(input.command || input.CommandLine || "");
    const entry = {
      key: `tool:${item.id}`, id: backgroundId(item), kind, source: "tool", toolName: name, background,
      label: kind === "subagent"
        ? firstLine(input.description || input.Description || task.description || input.Role || input.role || input.name || input.Name || input.brief || input.Brief || input.objective || input.query || input.prompt || input.Prompt || input.TypeName || input.type_name || input.agent_name || input.ScriptPath || item.name)
        : firstLine(input.description || input.Description || input.toolSummary || task.description || command || input.Prompt || input.prompt || item.name),
      command,
      detail: kind === "subagent"
        ? String(input.subagent_type || input.agent_type || task.subagent_type || input.TypeName || input.type_name || input.agent_name || (isSwarmAdd(item) ? "swarm" : "") || (name === "run_workflow" ? "workflow" : "") || input.Role || input.role || "")
        : firstLine(command || input.CronExpression || input.Prompt || input.prompt || ""),
      model: String(input.model || input.Model || meta.model || ""),
      status, baseRunning: status === "running", effectiveIdx: idx, startedAt: task.started_at || item.at || null,
      endedAt: status === "running" ? null : (task.ended_at || item.completed_at || null),
      lastOutput: lastLine(task.summary || "") || String(item.last_output || task.last || item.child_tool || ""),
      tokens: Number(meta.totalTokens || task.total_tokens || item.child_tokens) || null,
      itemId: item.id,
    };
    if (!entry.lastOutput && status !== "running" && item.output != null && !background) entry.lastOutput = lastLine(item.output);
    remember(entry);
  }

  // When the session has ended, nothing it started is still running.
  if (!sessionActive) {
    for (const entry of entries) if (entry.status === "running") finish(entry, "stopped", session?.ended_at || null);
  }

  // ARK sessions launched as sub-agents of this one.
  if (session?.id) {
    for (const child of sessions || []) {
      if (!child || child.parent_id !== session.id) continue;
      const status = ACTIVE_SESSION.includes(child.status) ? "running"
        : child.status === "errored" ? "failed" : child.status === "stopped" && child.exit_code != null && child.exit_code !== 0 ? "stopped" : "completed";
      entries.push({
        key: `session:${child.id}`, id: child.id, kind: "subagent", source: "session", background: false,
        label: child.title || child.id, detail: child.platform_label || child.platform || "", model: child.model || "",
        status, startedAt: child.started_at || child.created_at || null, endedAt: child.ended_at || null,
        lastOutput: child.error || "", tokens: null, itemId: "", sessionId: child.id,
      });
    }
  }

  for (const entry of entries) entry.durationMs = durationMs(entry.startedAt, entry.endedAt, now);
  const subagents = entries.filter((entry) => entry.kind === "subagent");
  const background = entries.filter((entry) => entry.kind === "background");
  for (const entry of background) if (isWatcherEntry(entry)) entry.watcher = true;
  const runningBackground = background.filter((entry) => entry.status === "running");
  return {
    entries, subagents, background,
    runningSubagents: subagents.filter((entry) => entry.status === "running").length,
    runningBackground: runningBackground.length,
    // what keeps the session busy between turns (the watcher does not)
    busyBackground: runningBackground.filter((entry) => !entry.watcher).length,
  };
}

/** Entries of one kind ("subagent" | "background" | "all"): running first, newest first. */
export function activityList(activity, kind = "all") {
  const list = (activity?.entries || []).filter((entry) => kind === "all" || entry.kind === kind);
  return list.slice().sort((a, b) => (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9)
    || String(b.startedAt || "").localeCompare(String(a.startedAt || "")));
}

/**
 * Splits sorted activity rows into immediately visible entries and foldable
 * settled (stopped/completed/failed) entries (T-0409).
 * - When any item is still running, all settled items fold behind a toggle by default.
 * - When nothing is running and there are many settled items, show the newest
 *   `previewSettled` rows and fold the rest so the popover stays compact.
 */
export function partitionActivityRows(rows = [], { previewSettled = 3 } = {}) {
  const list = Array.isArray(rows) ? rows : [];
  const active = [];
  const settled = [];
  for (const entry of list) {
    if (entry?.status === "running") active.push(entry);
    else settled.push(entry);
  }
  if (active.length > 0) {
    return { active, settled, visible: active, folded: settled };
  }
  if (settled.length > previewSettled + 1) {
    return {
      active,
      settled,
      visible: settled.slice(0, previewSettled),
      folded: settled.slice(previewSettled),
    };
  }
  return { active, settled, visible: settled, folded: [] };
}

/** Cheap change detector for repainting chips and lists. */
export function activitySignature(activity) {
  return (activity?.entries || []).map((entry) => [entry.key, entry.status, entry.lastOutput, entry.tokens || ""].join(":")).join("|");
}

/** The transcript block (threadBlocks key) that holds item `itemId`. */
export function blockKeyFor(blocks = [], itemId = "") {
  if (!itemId) return "";
  for (const block of blocks) {
    if (block.key === itemId || block.item?.id === itemId) return block.key;
    if ((block.steps || block.items || []).some((item) => item.id === itemId)) return block.key;
  }
  return "";
}

/** A tool item's task line for its row: "Background · running · Reading p3.md". */
export function taskBadge(item) {
  const task = obj(item?.task);
  const kind = toolActivityKind(item);
  if (!kind && !task.id) return null;
  const status = normalizeTaskStatus(task.status) || (item?.status === "running" ? "running" : "");
  return {
    kind: kind || "command", background: isBackgroundTool(item),
    status, text: lastLine(task.summary || task.last || item?.last_output || item?.child_tool || "", 160),
    tokens: Number(obj(item?.meta).totalTokens || task.total_tokens || item?.child_tokens) || null,
  };
}
