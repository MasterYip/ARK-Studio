// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings → Project → Resources: Interactive one-line deployment & remote
// computer onboarding command generator (`install.sh` + `ark-server` / `worker`).
import { h, clear, copyText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { openModal, toast } from "../components.js";
import {
  DEPLOY_MODES,
  TUNNEL_SCOPES,
  INSTALL_SOURCES,
  DOCS_BASE_URL,
  DEFAULT_DEPLOY_OPTIONS,
  normalizeDeployOptions,
  buildDeployCommand,
  buildVerifyCommands,
  loadDeployDraft,
  saveDeployDraft,
} from "../deploy-command-model.js";
import { tunnelDevicesListPanel } from "../tunnel-devices-panel.js";

function defaultOrigin() {
  try {
    const loc = globalThis.location;
    if (loc && /^https?:$/.test(loc.protocol) && loc.origin && loc.origin !== "null") {
      return loc.origin;
    }
  } catch { /* non-browser test env */ }
  return "";
}

function isLocalSession(ctx) {
  return Boolean(ctx?.S?.session?.local);
}

function isAuthenticated(ctx) {
  const s = ctx?.S?.session;
  return Boolean(s && !s.local && s.authenticated);
}

/**
 * Renders the interactive deployment command generator panel inside
 * Settings → Project → Resources.
 *
 * Exposes `panel.setSuggestedDirs(paths)` so `setup-resources.js` can feed
 * registered project repository/workspace paths as one-click chips.
 */
export function deployCommandPanel(ctx, { modal = false } = {}) {
  const projectId = ctx?.S?.project?.id || "";
  const projectName = ctx?.S?.project?.name || "";
  const origin = defaultOrigin();
  const storage = globalThis.localStorage;
  const saved = loadDeployDraft(storage, projectId);

  let state = normalizeDeployOptions({
    ...DEFAULT_DEPLOY_OPTIONS,
    workerServer: origin || "https://ark.example.com",
    workerName: "",
    ...saved,
  }, { origin });

  let suggestedDirs = [];
  let mintingToken = false;
  let mintedLabel = "";
  let showToken = false;

  const panel = h(modal ? "div" : "section", {
    class: modal ? "deploy-cmd-panel is-modal" : "panel settings-panel deploy-cmd-panel",
    "data-deploy-command-panel": "1",
  });

  const docsLink = h("a", {
    class: "ghost-btn sm",
    href: `${DOCS_BASE_URL}#remote-worker`,
    target: "_blank",
    rel: "noopener noreferrer",
  }, icon("external", "sm"), t("deploy_cmd.open_docs"));

  const modeSeg = h("div", { class: "seg deploy-cmd-modes", role: "tablist", "aria-label": t("deploy_cmd.mode_label") });
  const sourceWrap = h("div", { class: "deploy-cmd-source-row" });
  const formBody = h("div", { class: "deploy-cmd-form" });
  const dirsHost = h("div", { class: "deploy-cmd-dirs" });
  const chipsHost = h("div", { class: "deploy-cmd-chips" });
  const previewPre = h("pre", { class: "deploy-cmd-code", "data-deploy-preview": "1" });
  const warnHost = h("div", { class: "deploy-cmd-warns" });
  const verifyPre = h("pre", { class: "deploy-cmd-verify" });
  const verifyWrap = h("details", { class: "deploy-cmd-details" },
    h("summary", null, t("deploy_cmd.verify_summary")),
    h("div", { class: "deploy-cmd-verify-box" },
      verifyPre,
      h("button", {
        class: "ghost-btn sm",
        type: "button",
        onclick: async () => {
          const ok = await copyText(verifyPre.textContent || "");
          toast(ok ? t("deploy_cmd.copied_verify") : t("start.copy_failed"), ok ? "ok" : "err");
        },
      }, icon("copy", "sm"), t("deploy_cmd.copy_verify"))));

  const persist = () => saveDeployDraft(storage, projectId, state);

  const updatePreview = () => {
    const built = buildDeployCommand(state, { origin });
    previewPre.textContent = built.command;
    docsLink.href = `${DOCS_BASE_URL}${built.docsAnchor}`;
    const verify = buildVerifyCommands(state, { origin });
    verifyPre.textContent = verify.join("\n");

    clear(warnHost);
    for (const w of built.warnings) {
      if (w === "missing_token") {
        warnHost.appendChild(h("div", { class: "deploy-cmd-hint" },
          icon("info", "sm"),
          h("span", null, t("deploy_cmd.warn_token"))));
      } else if (w === "missing_server") {
        warnHost.appendChild(h("div", { class: "deploy-cmd-hint warn" },
          icon("alert", "sm"),
          h("span", null, t("deploy_cmd.warn_server"))));
      } else if (w === "missing_dir") {
        warnHost.appendChild(h("div", { class: "deploy-cmd-hint warn" },
          icon("alert", "sm"),
          h("span", null, t("deploy_cmd.warn_dir"))));
      } else if (w === "root_dir") {
        warnHost.appendChild(h("div", { class: "deploy-cmd-hint warn" },
          icon("alert", "sm"),
          h("span", null, t("deploy_cmd.warn_root_dir"))));
      } else if (w === "localhost_source") {
        warnHost.appendChild(h("div", { class: "deploy-cmd-hint" },
          icon("info", "sm"),
          h("span", null, t("deploy_cmd.warn_localhost_source"))));
      }
    }
    if (mintedLabel && state.workerToken) {
      warnHost.appendChild(h("div", { class: "deploy-cmd-hint ok" },
        icon("check", "sm"),
        h("span", null, t("deploy_cmd.token_minted_note", { label: mintedLabel }))));
    }
  };

  const renderDirRows = () => {
    clear(dirsHost);
    const list = state.workerDirs.length ? state.workerDirs : [""];
    list.forEach((dir, idx) => {
      const inp = h("input", {
        class: "input",
        type: "text",
        value: dir,
        placeholder: "/data/workspace",
        "data-deploy-dir": String(idx),
        oninput: (e) => {
          const next = [...list];
          next[idx] = e.target.value;
          state = { ...state, workerDirs: next.map((v) => v.trim()).filter(Boolean) };
          persist();
          updatePreview();
        },
      });
      const rmBtn = list.length > 1 ? h("button", {
        class: "ghost-btn sm icon-only",
        type: "button",
        title: t("action.remove"),
        onclick: () => {
          const next = list.filter((_, i) => i !== idx);
          state = { ...state, workerDirs: next.map((v) => v.trim()).filter(Boolean) };
          persist();
          renderDirRows();
          updatePreview();
        },
      }, icon("x", "sm")) : null;
      dirsHost.appendChild(h("div", { class: "deploy-cmd-dir-row" }, inp, rmBtn));
    });

    dirsHost.appendChild(h("button", {
      class: "ghost-btn sm",
      type: "button",
      "data-deploy-add-dir": "1",
      onclick: () => {
        const next = [...(state.workerDirs.length ? state.workerDirs : [""]), ""];
        state = { ...state, workerDirs: next };
        renderDirRows();
        const inputs = dirsHost.querySelectorAll("input[data-deploy-dir]");
        inputs[inputs.length - 1]?.focus?.();
      },
    }, icon("plus", "sm"), t("deploy_cmd.add_dir")));
  };

  const renderSuggestedChips = () => {
    clear(chipsHost);
    if (!suggestedDirs.length) return;
    chipsHost.appendChild(h("span", { class: "muted small" }, t("deploy_cmd.quick_dirs")));
    for (const p of suggestedDirs) {
      const active = state.workerDirs.includes(p);
      chipsHost.appendChild(h("button", {
        class: `deploy-cmd-chip ${active ? "is-active" : ""}`.trim(),
        type: "button",
        onclick: () => {
          const current = state.workerDirs.filter(Boolean);
          const next = current.includes(p)
            ? current.filter((d) => d !== p)
            : [...current.filter((d) => d !== "/data/workspace"), p];
          state = { ...state, workerDirs: next };
          persist();
          renderDirRows();
          renderSuggestedChips();
          updatePreview();
        },
      }, icon("folder", "xs"), h("span", null, p)));
    }
  };

  const field = (labelText, control, hintText = "") => h("label", { class: "deploy-cmd-field" },
    h("span", { class: "deploy-cmd-label" }, labelText),
    control,
    hintText ? h("small", { class: "muted" }, hintText) : null);

  const checkbox = (labelText, checked, onChange, dataAttr = {}) => h("label", { class: "deploy-cmd-check" },
    h("input", {
      type: "checkbox",
      checked,
      ...dataAttr,
      onchange: (e) => onChange(Boolean(e.target.checked)),
    }),
    h("span", null, labelText));

  const renderModeSeg = () => {
    clear(modeSeg);
    for (const m of DEPLOY_MODES) {
      modeSeg.appendChild(h("button", {
        type: "button",
        role: "tab",
        class: state.mode === m ? "is-active" : "",
        "aria-selected": state.mode === m ? "true" : "false",
        "data-deploy-mode": m,
        onclick: () => {
          if (state.mode === m) return;
          state = { ...state, mode: m };
          persist();
          renderAll();
        },
      }, t(`deploy_cmd.mode.${m}`)));
    }
  };

  const renderForm = () => {
    clear(formBody);
    const isTunnel = state.mode === "tunnel";
    const showWorker = isTunnel || state.mode === "worker" || state.mode === "both";
    const showServer = state.mode === "server" || state.mode === "both";

    if (showWorker) {
      const tokenInput = h("input", {
        class: "input",
        type: showToken ? "text" : "password",
        value: state.workerToken,
        autocomplete: "off",
        placeholder: "$ARK_TOKEN (arka_...)", // i18n-ignore: env var and token prefix
        "data-deploy-token": "1",
        oninput: (e) => {
          state = { ...state, workerToken: e.target.value.trim() };
          mintedLabel = "";
          updatePreview();
        },
      });

      const toggleVisBtn = h("button", {
        class: "ghost-btn sm icon-only",
        type: "button",
        title: showToken ? t("deploy_cmd.hide_token") : t("deploy_cmd.show_token"),
        onclick: () => {
          showToken = !showToken;
          tokenInput.type = showToken ? "text" : "password";
          toggleVisBtn.title = showToken ? t("deploy_cmd.hide_token") : t("deploy_cmd.show_token");
        },
      }, icon("eye", "sm"));

      const canMint = isAuthenticated(ctx) && typeof api?.createAgentToken === "function";
      const mintBtn = canMint ? h("button", {
        class: "ghost-btn sm",
        type: "button",
        "data-deploy-mint-token": "1",
        disabled: mintingToken,
        onclick: async () => {
          if (mintingToken) return;
          mintingToken = true;
          mintBtn.disabled = true;
          const nodeTag = state.workerName || projectName || "remote-node";
          const label = `Worker: ${nodeTag}`.slice(0, 78);
          try {
            const res = await api.createAgentToken({ label, scope: "write", expires_days: 0 });
            if (res?.token) {
              state = { ...state, workerToken: res.token };
              mintedLabel = label;
              tokenInput.value = res.token;
              updatePreview();
              toast(t("deploy_cmd.token_minted_toast"), "ok");
            }
          } catch (err) {
            toast(err?.message || t("deploy_cmd.token_mint_failed"), "err");
          } finally {
            mintingToken = false;
            mintBtn.disabled = false;
          }
        },
      }, icon("key", "sm"), t("deploy_cmd.mint_token")) : null;

      const workerGrid = h("div", { class: "deploy-cmd-grid" },
        field(t("deploy_cmd.worker_server"), h("input", {
          class: "input",
          type: "text",
          value: state.workerServer,
          placeholder: origin || "https://ark.example.com",
          "data-deploy-worker-server": "1",
          oninput: (e) => {
            state = { ...state, workerServer: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
        field(t("deploy_cmd.worker_name"), h("input", {
          class: "input",
          type: "text",
          value: state.workerName,
          placeholder: "gpu-node-1",
          "data-deploy-worker-name": "1",
          oninput: (e) => {
            state = { ...state, workerName: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
      );

      const tokenRow = h("div", { class: "deploy-cmd-token-row" }, tokenInput, toggleVisBtn, mintBtn);
      renderDirRows();
      renderSuggestedChips();

      const workerFlags = h("div", { class: "deploy-cmd-checks" },
        checkbox(t("deploy_cmd.worker_read_only"), state.workerReadOnly, (v) => {
          state = { ...state, workerReadOnly: v }; persist(); updatePreview();
        }, { "data-deploy-ro": "1" }),
        checkbox(t("deploy_cmd.worker_no_exec"), state.workerNoExec, (v) => {
          state = { ...state, workerNoExec: v }; persist(); updatePreview();
        }, { "data-deploy-noexec": "1" }),
        checkbox(t("deploy_cmd.worker_insecure"), state.workerInsecure, (v) => {
          state = { ...state, workerInsecure: v }; persist(); updatePreview();
        }),
      );

      const scopeSelect = isTunnel ? field(t("deploy_cmd.worker_scope"), h("select", {
        class: "select",
        "data-deploy-scope": "1",
        onchange: (e) => {
          state = { ...state, workerScope: e.target.value };
          persist();
          updatePreview();
        },
      }, ...TUNNEL_SCOPES.map((sc) => h("option", { value: sc, selected: state.workerScope === sc }, t(`deploy_cmd.scope.${sc}`))))) : null;

      formBody.appendChild(h("div", { class: "deploy-cmd-group" },
        h("div", { class: "deploy-cmd-group-title" }, icon("monitor", "sm"), t(isTunnel ? "deploy_cmd.group_tunnel" : "deploy_cmd.group_worker")),
        workerGrid,
        scopeSelect,
        field(t("deploy_cmd.worker_token"), tokenRow,
          isLocalSession(ctx) ? t("deploy_cmd.token_local_hint") : t("deploy_cmd.token_hint")),
        !isTunnel ? h("div", { class: "deploy-cmd-field" },
          h("span", { class: "deploy-cmd-label" }, t("deploy_cmd.worker_dirs")),
          dirsHost,
          chipsHost) : null,
        workerFlags));
      if (isTunnel) formBody.appendChild(tunnelDevicesListPanel(ctx, { compact: true }));
    }

    if (showServer) {
      const srvGrid = h("div", { class: "deploy-cmd-grid" },
        field(t("deploy_cmd.server_port"), h("input", {
          class: "input",
          type: "number",
          min: 1,
          max: 65535,
          value: state.port,
          "data-deploy-port": "1",
          oninput: (e) => {
            state = { ...state, port: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
        field(t("deploy_cmd.server_root"), h("input", {
          class: "input",
          type: "text",
          value: state.root,
          placeholder: "~/ark/projects",
          "data-deploy-root": "1",
          oninput: (e) => {
            state = { ...state, root: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
        field(t("deploy_cmd.server_public_url"), h("input", {
          class: "input",
          type: "text",
          value: state.publicUrl,
          placeholder: "https://ark-new.example.com",
          "data-deploy-public-url": "1",
          oninput: (e) => {
            state = { ...state, publicUrl: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
        field(t("deploy_cmd.server_instance"), h("input", {
          class: "input",
          type: "text",
          value: state.instance,
          placeholder: "main", // i18n-ignore: systemd instance identifier
          oninput: (e) => {
            state = { ...state, instance: e.target.value.trim() };
            persist();
            updatePreview();
          },
        })),
      );
      const srvFlags = h("div", { class: "deploy-cmd-checks" },
        checkbox(t("deploy_cmd.server_trust_proxy"), state.trustProxy, (v) => {
          state = { ...state, trustProxy: v }; persist(); updatePreview();
        }),
      );
      formBody.appendChild(h("div", { class: "deploy-cmd-group" },
        h("div", { class: "deploy-cmd-group-title" }, icon("cpu", "sm"), t("deploy_cmd.group_server")),
        srvGrid,
        srvFlags));
    }

    const genFlags = h("div", { class: "deploy-cmd-checks deploy-cmd-checks-foot" },
      checkbox(t("deploy_cmd.single_line"), state.singleLine, (v) => {
        state = { ...state, singleLine: v }; persist(); updatePreview();
      }, { "data-deploy-single-line": "1" }),
      checkbox(t("deploy_cmd.dry_run"), state.dryRun, (v) => {
        state = { ...state, dryRun: v }; persist(); updatePreview();
      }, { "data-deploy-dry-run": "1" }),
      checkbox(t("deploy_cmd.no_start"), state.noStart, (v) => {
        state = { ...state, noStart: v }; persist(); updatePreview();
      }),
    );
    formBody.appendChild(genFlags);
  };

  const renderSourceSeg = () => {
    clear(sourceWrap);
    const seg = h("div", {
      class: "seg deploy-cmd-modes deploy-cmd-source-seg",
      role: "radiogroup",
      "aria-label": t("deploy_cmd.source_label"),
    }, ...INSTALL_SOURCES.map((src) => h("button", {
      type: "button",
      role: "radio",
      class: state.installSource === src ? "is-active" : "",
      "aria-checked": state.installSource === src ? "true" : "false",
      "data-deploy-source": src,
      onclick: () => {
        if (state.installSource === src) return;
        state = { ...state, installSource: src };
        persist();
        renderSourceSeg();
        updatePreview();
      },
    }, t(`deploy_cmd.source.${src}`))));
    sourceWrap.append(
      h("div", { class: "deploy-cmd-source-head" },
        h("span", { class: "deploy-cmd-label" }, t("deploy_cmd.source_label")),
        seg),
      h("small", { class: "muted deploy-cmd-source-hint" }, t(`deploy_cmd.source_hint.${state.installSource}`)),
    );
  };

  const renderAll = () => {
    renderModeSeg();
    renderSourceSeg();
    renderForm();
    updatePreview();
  };

  const copyBtn = h("button", {
    class: "primary-btn sm",
    type: "button",
    "data-deploy-copy": "1",
    onclick: async () => {
      const ok = await copyText(previewPre.textContent || "");
      toast(ok ? t("deploy_cmd.copied") : t("start.copy_failed"), ok ? "ok" : "err");
    },
  }, icon("copy", "sm"), t("deploy_cmd.copy_cmd"));

  panel.append(...[
    modal
      ? h("div", { class: "deploy-cmd-modal-intro" },
        h("p", { class: "settings-lead" }, t("deploy_cmd.lead")),
        docsLink)
      : h("div", { class: "panel-head" },
        h("div", { class: "deploy-cmd-head-title" },
          icon("terminal", "sm"),
          h("h3", null, t("deploy_cmd.title"))),
        docsLink),
    modal ? null : h("p", { class: "settings-lead" }, t("deploy_cmd.lead")),
    modeSeg,
    sourceWrap,
    formBody,
    h("div", { class: "deploy-cmd-output" },
      h("div", { class: "deploy-cmd-output-head" },
        h("span", { class: "muted small" }, t("deploy_cmd.preview_label")),
        copyBtn),
      previewPre,
      warnHost),
    verifyWrap,
  ].filter(Boolean));

  panel.setSuggestedDirs = (paths) => {
    const uniq = [...new Set((paths || []).map((p) => String(p || "").trim()).filter((p) => p && (p.startsWith("/") || p.startsWith("~"))))].slice(0, 6);
    suggestedDirs = uniq;
    renderSuggestedChips();
  };

  renderAll();
  return panel;
}

/** Opens the interactive deploy command generator inside a floating modal. */
export function openDeployCommandModal(ctx, { suggestedDirs = [] } = {}) {
  const body = deployCommandPanel(ctx, { modal: true });
  if (suggestedDirs.length) body.setSuggestedDirs(suggestedDirs);
  return openModal({
    title: t("deploy_cmd.title"),
    body,
    wide: true,
    actions: [{ label: t("action.close"), ghost: true }],
  });
}
