// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Run in an ARK session" on Home's prompt cards (views/onboarding.js): the
// Run dialog opens with the card's prompt as its start option (the same
// options launch-dialog-model.js startOptions offers), so the session gets
// the prompt's task part as its start and no pasted prompt; ARK adds the
// project context, the rules and the session's own token itself.  "setup"
// is composed by the server from live facts (sessionstart.Compose).  Pure,
// tested in tests/js/prompt_run_model.test.mjs.
import { sessionLaunchBlock } from "./session-model.js";

/**
 * Whether a card offers "Run in an ARK session": not on an example project
 * and only for people who may start sessions in this project (write
 * permission, D-0043; local mode always).
 */
export function canRunInArk({ project = null, session = null, entry = null } = {}) {
  if (!entry || !entry.id) return false;
  if (!project || project.demo || project.id === "ark-demo") return false;
  return !sessionLaunchBlock({
    permission: session?.project_permission || "", local: Boolean(session?.local),
    capabilities: session?.project_capabilities || null,
  });
}

/** The Run dialog prefill for a card: its prompt as the start, the new session shown in the sidebar. */
export function runPrefill(entry, { inLibrary = true } = {}) {
  const prefill = { start: entry.id, reveal: "sidebar" };
  if (!inLibrary) prefill.startEntry = entry;
  return prefill;
}
