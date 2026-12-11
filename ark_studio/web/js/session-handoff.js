// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { openModal } from "./components.js";
import { loadSessionPresets, presetLabel } from "./session-presets.js";
import { CUSTOM_MODEL, effortChoices, launchProviders, modelChoices } from "./launch-dialog-model.js";
import { ACCOUNT_SERVER, accountChoices, accountModelOptions, chosenAccountOption, initialAccount } from "./model-accounts-model.js";
import { isActiveSession, modelEfforts, modelOptions, permissionModeLabel, sessionLaunchBlock, sessionPermissionModes } from "./session-model.js";
import { sessionStream, allSessionStream, sessionApiFor, rememberSessionProject } from "./session-stream.js";
import { sessionProjectId } from "./session-sidebar-model.js";

export function handoffMenuItems(ctx, session, onOpened) {
  return [
    { label: t("session.handoff.fork"), icon: "git", onClick: () => openHandoff(ctx, session, true, onOpened) },
    { label: t("session.handoff.switch"), icon: "cpu", onClick: () => openHandoff(ctx, session, false, onOpened) },
  ];
}

export function messageForkButton(ctx, session, item, onOpened) {
  if (!session || !item.fork_at) return null;
  const label = t("session.handoff.fork_here");
  return h("button", {
    class: "sw-act-btn sw-fork-here", type: "button", title: label, "aria-label": label,
    onclick: (event) => {
      event.stopPropagation();
      openHandoff(ctx, session, true, onOpened, item.fork_at);
    },
  }, icon("git", "sm"), t("session.tabs.fork"));
}

async function openHandoff(ctx, session, fork, onOpened, forkAt = "") {
  const tabPid = ctx.S.project?.id || "";
  const targetPid = sessionProjectId(session) || tabPid;
  const crossProject = Boolean(targetPid && targetPid !== tabPid);
  const client = sessionApiFor(targetPid);
  let data;
  try {
    data = crossProject ? await client.sessionPresets({ fresh: true }) : await loadSessionPresets(ctx.S);
  } catch (error) {
    ctx.toast(error.message, "err");
    return;
  }
  if (!data) return;
  const projectPerm = crossProject
    ? ((ctx.S.projects || []).find((p) => p.id === targetPid)?.permission || "")
    : ctx.S.session?.project_permission;
  const block = sessionLaunchBlock({ permission: projectPerm, local: ctx.S.session?.local,
    launch: data.launch, capabilities: crossProject ? null : ctx.S.session?.project_capabilities || null }, { t });
  if (block) { ctx.toast(block.message, "err"); return; }
  const available = launchProviders(data.presets).filter((item) => item.id !== "shell");
  if (!available.length) { ctx.toast(t("tasks.launch_no_platforms"), "err"); return; }

  const field = (key, control) => h("label", { class: "field" }, h("span", null, t(key)), control);
  const select = (key) => h("select", { class: "select", "aria-label": t(key) });
  const fill = (node, rows, value) => {
    node.replaceChildren(...rows.map((row) => h("option", { value: row.value, disabled: row.disabled }, row.label)));
    if (rows.some((row) => row.value === value && !row.disabled)) node.value = value;
  };
  const provider = select("session.provider");
  const account = select("tasks.launcher.account");
  const model = select("tasks.launch_model");
  const custom = h("input", { class: "input", "aria-label": t("tasks.launcher.model_custom"), autocomplete: "off" });
  const effort = select("tasks.launcher.effort");
  const access = select("session.permission_mode");
  const accountField = field("tasks.launcher.account", account);
  const effortField = field("tasks.launcher.effort", effort);
  const target = () => available.find((item) => item.id === provider.value);
  const same = () => provider.value === session.platform;
  const modelId = () => model.value === CUSTOM_MODEL ? custom.value.trim() : model.value;
  const prompt = h("textarea", { class: "textarea", rows: 3 });
  const active = isActiveSession(session);
  let mustClose = active;
  const title = t(forkAt ? "session.handoff.fork_here" : fork ? "session.handoff.fork" : "session.handoff.switch");

  function fillEffort(wanted) {
    const preset = target();
    const levels = modelEfforts(preset, preset.provider_capabilities, modelId());
    fill(effort, effortChoices(levels, { t }), wanted);
    effortField.classList.toggle("hidden", !levels.length);
  }
  function fillModels(wanted = "", level = "") {
    const preset = target();
    const options = accountModelOptions(modelOptions(preset, preset.provider_capabilities),
      chosenAccountOption(preset, account.value), t);
    const rows = modelChoices(options, { t, defaultModel: preset.provider_capabilities?.default_model });
    const isCustom = wanted && !rows.some((row) => row.value === wanted);
    fill(model, rows, isCustom ? CUSTOM_MODEL : wanted);
    custom.value = isCustom ? wanted : "";
    custom.classList.toggle("hidden", !isCustom);
    fillEffort(level);
  }
  function fillTarget() {
    const preset = target();
    const rows = accountChoices(preset, t);
    fill(account, rows, initialAccount(preset, { prefill: same() ? session.model_account || ACCOUNT_SERVER : "" }));
    accountField.classList.toggle("hidden", !rows.length || (!fork && same()));
    const modes = sessionPermissionModes({}, { permission_modes: preset.permission_modes || preset.access_modes });
    fill(access, modes.map((value) => ({ value, label: permissionModeLabel(value, { t }) })),
      modes.includes(session.access_mode) ? session.access_mode : "read_only");
    fillModels(same() ? session.model : "", same() ? session.effort : "");
  }
  fill(provider, available.map((preset) => ({ value: preset.id, label: presetLabel(preset) })), session.platform);
  fillTarget();
  provider.onchange = fillTarget;
  account.onchange = () => fillModels();
  model.onchange = () => { custom.classList.toggle("hidden", model.value !== CUSTOM_MODEL); fillEffort(effort.value); };
  custom.onchange = () => fillEffort(effort.value);

  openModal({
    title,
    body: h("div", { class: "launch-form" },
      h("div", { class: "full session-hint" }, t(fork ? "session.handoff.fork_hint" : active
        ? "session.handoff.stop_hint" : "session.handoff.switch_hint")),
      field("session.provider", provider), accountField,
      field("tasks.launch_model", h("div", null, model, custom)), effortField,
      field("session.permission_mode", access),
      h("label", { class: "field full" }, t(fork ? "session.handoff.optional_message" : "session.handoff.next_message"), prompt)),
    actions: [{ label: t("action.cancel"), ghost: true }, {
      primary: true, label: active && !fork ? t("session.handoff.stop_switch") : title,
      onClick: async () => {
        if (!crossProject && tabPid !== (ctx.S.project?.id || "")) return true;
        if (model.value === CUSTOM_MODEL && !modelId()) {
          ctx.toast(t("tasks.launcher.model_custom_empty"), "err"); custom.focus(); return false;
        }
        const message = prompt.value.trim();
        if (!fork && !message) { prompt.focus(); return false; }
        const choices = { platform: provider.value, model: modelId(), effort: effort.value, access_mode: access.value };
        if (fork || !same()) choices.model_account = account.value;
        try {
          let result;
          if (fork) {
            result = await client.forkSession(session.id, { ...choices, mode: "fork", prompt: message, ...(forkAt ? { fork_at: forkAt } : {}) });
          } else {
            if (mustClose) {
              await client.closeSession(session.id);
              mustClose = false;
            }
            if (!crossProject && tabPid !== (ctx.S.project?.id || "")) return true;
            result = await client.continueSession(session.id, message, choices);
          }
          if (result?.session) {
            rememberSessionProject(result.session, targetPid);
            if (!crossProject) sessionStream.patchSession(result.session);
            allSessionStream.patchSession(targetPid && !result.session.project_id ? { ...result.session, project_id: targetPid } : result.session);
            onOpened(result.session, fork);
            ctx.toast(t(fork ? "session.toast.forked" : "session.toast.continue_started"), "ok");
          }
          return true;
        } catch (error) {
          ctx.toast(error.message, "err");
          if (!crossProject) sessionStream.refreshSessions().catch(() => {});
          if (allSessionStream.latestSessions()) allSessionStream.refreshSessions().catch(() => {});
          return false;
        }
      },
    }],
  });
}
