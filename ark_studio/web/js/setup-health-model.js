// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The ARK health check (GET /api/setup/status) for Settings › Overview,
// without DOM: which i18n keys name each check and its fix hint, its tone,
// and the summary line.  The server's English label, detail and fix stay
// the fallback for checks this module does not know.

// Checks named by the UI dictionaries; agent CLIs (cli.*) and programs
// (tool.*) keep the server's label, which is a product or program name.
const LABEL_KEYS = {
  agent_cli: "setup.health.agent_cli",
  network: "setup.health.network",
  updates: "setup.health.updates",
  assistant_key: "setup.health.assistant_key",
  project_setup: "setup.health.project_setup",
};

// Fix hints by check and state; "*" is any failing state.
const FIX_KEYS = {
  agent_cli: { missing: "setup.health.fix.agent_cli_missing", unauthenticated: "setup.health.fix.agent_cli_login" },
  updates: { "*": "setup.health.fix.updates" },
  assistant_key: { "*": "setup.health.fix.assistant_key" },
  project_setup: { proposed: "setup.health.fix.project_proposed", "*": "setup.health.fix.project_setup" },
  cli: { missing: "setup.health.fix.cli_missing", unauthenticated: "setup.health.fix.cli_login", "*": "setup.health.fix.cli_check" },
  tool: { "*": "setup.health.fix.tool" },
};

// Checks about a person or a project rather than the machine: Settings ›
// Server leaves them out (the key shows in Personal › Assistant, the project
// setup in Project › Resources).
export const NOT_SERVER_CHECKS = ["assistant_key", "project_setup"];

/** The status with only the checks about the server machine. */
export function serverStatus(status) {
  if (!status || !Array.isArray(status.checks)) return status;
  const checks = status.checks.filter((c) => !NOT_SERVER_CHECKS.includes(c.id));
  const notReady = (Array.isArray(status.not_ready) ? status.not_ready : []).filter((id) => !NOT_SERVER_CHECKS.includes(id));
  return { ...status, checks, not_ready: notReady,
    ready: !checks.some((c) => c.ok !== true && c.level === "required") };
}

/** The family of a check id: "cli.claude" -> "cli", "network" -> "network". */
export function checkFamily(id) {
  const s = String(id || "");
  return s.startsWith("cli.") ? "cli" : s.startsWith("tool.") ? "tool" : s;
}

/**
 * One row per check: {id, ok, level, tone, labelKey | label, fixKey,
 * fixVars, fix, detail}.  tone: "ok", "warn" (required or recommended and
 * failing) or "" (optional and failing).
 */
export function healthRows(status) {
  const checks = Array.isArray(status?.checks) ? status.checks : [];
  return checks.map((c) => {
    const family = checkFamily(c.id);
    const ok = c.ok === true;
    // The proxy is set in a different place on a desktop and on a server.
    const fixes = family === "network" ? { "*": status?.mode === "server" ? "setup.health.fix.network_server" : "setup.health.fix.network_local" }
      : FIX_KEYS[family] || {};
    return {
      id: String(c.id || ""),
      ok,
      level: c.level || "optional",
      tone: ok ? "ok" : c.level === "optional" ? "" : "warn",
      labelKey: LABEL_KEYS[c.id] || "",
      label: String(c.label || c.id || ""),
      fixKey: ok ? "" : fixes[c.state] || fixes["*"] || "",
      fixVars: { name: String(c.label || "") },
      fix: ok ? "" : String(c.fix || ""),
      detail: String(c.detail || ""),
    };
  });
}

/** {ready, failing, total}: failing counts required and recommended checks. */
export function healthSummary(status) {
  const rows = healthRows(status);
  return {
    ready: status?.ready === true,
    failing: rows.filter((r) => r.tone === "warn").length,
    total: rows.length,
  };
}

/** Rows in display order: failing required/recommended first, then the rest as sent. */
export function orderedRows(status) {
  const rows = healthRows(status);
  return [...rows.filter((r) => r.tone === "warn"), ...rows.filter((r) => r.tone !== "warn")];
}

/** Ids of not-ready checks that belong to the machine (project_setup has
 * its own prompt). */
export function machineNotReady(status) {
  const ids = Array.isArray(status?.not_ready) ? status.not_ready : [];
  return ids.filter((id) => id !== "project_setup");
}

/** Whether the ARK config prompt is offered: the check answered (only for
 * local mode and organization admins) and something on the machine is not
 * ready. */
export function offerArkConfig(status) {
  if (!status || !Array.isArray(status.checks)) return false;
  return status.ready === false || machineNotReady(status).length > 0;
}

/**
 * Returns highlight metadata for Home starter cards when attention is needed:
 * - "ark-config": highlighted while ARK server/dependencies are not ready.
 * - "setup": highlighted when the project has never been configured (unset,
 *   no prior confirmation). Demo projects and unloaded setup states stay neutral.
 */
export function starterCardHighlight(promptId, { arkStatus = null, setupState = null, isDemo = false } = {}) {
  if (isDemo) return null;
  if (promptId === "ark-config" && offerArkConfig(arkStatus)) {
    const failing = machineNotReady(arkStatus).length;
    return {
      kind: "ark-config",
      tone: arkStatus?.ready === false ? "warn" : "accent",
      badgeKey: "start.badge.needs_setup",
      failing,
    };
  }
  if (promptId === "setup" && setupState) {
    const projLayer = setupState?.layers?.project || null;
    const projState = projLayer?.state || setupState?.state || "unset";
    const hasConfirmedBefore = Boolean(
      projLayer?.confirmation
      || setupState?.confirmation
      || projLayer?.changes?.baseline === "confirmed"
    );
    if (projState === "unset" && !hasConfirmedBefore) {
      return {
        kind: "setup",
        tone: "accent",
        badgeKey: "start.badge.never_configured",
        failing: 0,
      };
    }
  }
  return null;
}
