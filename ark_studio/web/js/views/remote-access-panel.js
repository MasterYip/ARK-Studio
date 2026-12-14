// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Admin › Remote access: turn this computer's ARK into a small
// server (an owner account, then members and invite links) and reach it
// from the internet through a Cloudflare Tunnel. Server side:
// ark_studio/server/internal/server/remote_access.go; pure helpers in
// remote-access-model.js.

import { h, clear, copyText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { confirmDialog } from "../components.js";
import {
  PASSWORD_MIN, accountFormProblem, passwordStrength, remoteAccessView, remoteAddress,
} from "../remote-access-model.js";

const problemText = (code) => t(`settings.remote_access.problem.${code}`);

export function remoteAccessPanel(ctx, { isActive = () => true } = {}) {
  let status = null;
  let timer = null;
  let busy = false;
  let showQr = false;

  const pill = h("span", { class: "pill" });
  const body = h("div", { class: "stack", style: { gap: "10px" } });
  const el = h("section", { class: "panel settings-panel remote-access-panel", "data-remote-access": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.remote_access.title")), pill),
    h("p", { class: "settings-lead" }, t("settings.remote_access.lead")),
    body);

  // ---------------------------------------------------------- account form
  const userInput = h("input", { class: "input", autocomplete: "username", autocapitalize: "off", spellcheck: "false",
    "data-ra-username": "", maxlength: "64" });
  const passInput = h("input", { class: "input", type: "password", autocomplete: "new-password", "data-ra-password": "" });
  const confirmInput = h("input", { class: "input", type: "password", autocomplete: "new-password", "data-ra-confirm": "" });
  const meter = h("div", { class: "ra-meter", "data-level": "0" }, h("span"), h("span"), h("span"));
  const meterText = h("span", { class: "physics-hint", "data-ra-strength": "" });
  const enableBtn = h("button", { class: "btn primary", type: "button", "data-ra-enable": "" },
    icon("shield", "sm"), t("settings.remote_access.enable_accounts"));

  function syncForm() {
    const strength = passwordStrength(userInput.value, passInput.value);
    meter.dataset.level = String(strength.level);
    meterText.textContent = strength.code ? problemText(strength.code)
      : strength.level ? t(`settings.remote_access.strength_${strength.level}`) : t("settings.remote_access.rules", { n: PASSWORD_MIN });
    const problem = accountFormProblem({ username: userInput.value, password: passInput.value, confirm: confirmInput.value });
    enableBtn.disabled = busy || Boolean(problem);
    enableBtn.title = problem ? problemText(problem) : "";
  }
  for (const input of [userInput, passInput, confirmInput]) input.addEventListener("input", syncForm);

  enableBtn.addEventListener("click", async () => {
    const problem = accountFormProblem({ username: userInput.value, password: passInput.value, confirm: confirmInput.value });
    if (problem) { ctx.toast(problemText(problem), "err"); return; }
    const ok = await post({ action: "enable_accounts", username: userInput.value.trim(), password: passInput.value });
    passInput.value = "";
    confirmInput.value = "";
    if (!ok) { syncForm(); return; }
    ctx.toast(t("settings.remote_access.accounts_on"), "ok");
    // The whole app switches to account mode (members, invites, the
    // account menu): load it again, this window stays signed in.
    setTimeout(() => location.reload(), 600);
  });

  function accountForm() {
    const acc = status.accounts || {};
    if (!userInput.value && acc.previous_owner) userInput.value = acc.previous_owner;
    syncForm();
    return h("div", { class: "settings-step", "data-ra-account-form": "" },
      h("div", { class: "settings-step-head" },
        h("span", { class: "settings-step-num" }, "1"),
        h("h4", { class: "ra-step" }, t("settings.remote_access.step_account"))),
      h("p", { class: "physics-hint", style: { margin: 0 } }, t("settings.remote_access.account_lead")),
      acc.dormant ? h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("settings.remote_access.dormant", { owner: acc.previous_owner || "" }))) : null,
      h("div", { class: "settings-grid-3" },
        h("div", { class: "field" }, h("label", null, t("settings.remote_access.username")), userInput),
        h("div", { class: "field" }, h("label", null, t("settings.remote_access.password")), passInput),
        h("div", { class: "field" }, h("label", null, t("settings.remote_access.password_confirm")), confirmInput)),
      h("div", { class: "row tight", style: { gap: "8px", alignItems: "center" } }, meter, meterText),
      h("div", { class: "mobile-actions" }, enableBtn));
  }

  function accountSummary() {
    const acc = status.accounts || {};
    const disable = h("button", { class: "btn sm danger", type: "button", "data-ra-disable": "" },
      t("settings.remote_access.disable_accounts"));
    disable.addEventListener("click", async () => {
      const ok = await confirmDialog(t("settings.remote_access.disable_confirm"),
        { title: t("settings.remote_access.disable_accounts"), danger: true, confirmLabel: t("settings.remote_access.disable_accounts") });
      if (!ok) return;
      if (await post({ action: "disable_accounts" })) {
        ctx.toast(t("settings.remote_access.accounts_off"), "ok");
        setTimeout(() => location.reload(), 600);
      }
    });
    const signedIn = (acc.signed_in || []).join(", ");
    return h("div", { class: "settings-step", "data-ra-account": "" },
      h("div", { class: "settings-step-head" },
        h("span", { class: "settings-step-num" }, "1"),
        h("h4", { class: "ra-step" }, t("settings.remote_access.step_account")),
        h("div", { class: "panel-head-actions" }, disable)),
      h("div", { class: "row tight", style: { gap: "8px", flexWrap: "wrap" } },
        icon("check", "sm"), h("span", null, t("settings.remote_access.accounts_summary", { owner: acc.owner || "" }))),
      h("div", { class: "physics-hint" }, t("settings.remote_access.members_hint")),
      acc.sessions ? h("div", { class: "physics-hint", "data-ra-sessions": "" },
        t("settings.remote_access.sessions", { n: acc.sessions, users: signedIn })) : null);
  }

  // ---------------------------------------------------------- tunnel summary
  // Tunnel configuration and lifecycle live once in the authoritative
  // Cloudflare Tunnel panel below on this same Admin › Remote access tab
  // (mobile-tunnel-panel.js) so there is never a second conflicting form.
  function tunnelBlock() {
    const tunnel = status.tunnel || {};
    const view = remoteAccessView(status);
    const on = view.step === "on";
    const host = h("div", { class: "settings-step", "data-ra-tunnel": "" },
      h("div", { class: "settings-step-head" },
        h("span", { class: "settings-step-num" }, "2"),
        h("h4", { class: "ra-step" }, t("settings.remote_access.step_tunnel"))));
    if (view.step === "account") {
      host.append(h("p", { class: "physics-hint", style: { margin: 0 } }, t("settings.remote_access.tunnel_needs_account")));
      return host;
    }
    host.append(h("p", { class: "physics-hint", style: { margin: 0 } }, t("settings.remote_access.tunnel_managed_below")));
    if (on) host.append(tunnelState(tunnel, view));
    return host;
  }

  function tunnelState(tunnel, view) {
    const box = h("div", { class: "stack", style: { gap: "6px" }, "data-ra-state": "" });
    if (view.busy) {
      const dl = tunnel.download || {};
      const mb = (n) => (n / 1048576).toFixed(1);
      box.append(h("div", { class: "physics-hint" }, h("span", { class: "spinner" }),
        tunnel.state === "downloading"
          ? `${t("settings.tunnel.downloading", { version: tunnel.cloudflared?.version || "" })}${dl.done ? ` ${mb(dl.done)}${dl.total ? ` / ${mb(dl.total)}` : ""} MB` : ""}`
          : t("settings.tunnel.starting")));
    }
    const url = remoteAddress(status);
    if (url) {
      const copy = h("button", { class: "btn sm ghost", type: "button", "data-ra-copy": "" }, icon("copy", "sm"), t("action.copy_link"));
      copy.addEventListener("click", async () => {
        const ok = await copyText(url);
        ctx.toast(t(ok ? "settings.remote_access.copied" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
      });
      const qrBtn = h("button", { class: "btn sm ghost", type: "button", "data-ra-qr-toggle": "" }, icon("smartphone", "sm"),
        t(showQr ? "settings.remote_access.hide_qr" : "settings.remote_access.show_qr"));
      qrBtn.addEventListener("click", () => { showQr = !showQr; render(); });
      box.append(h("div", { class: "row tight", style: { flexWrap: "wrap", gap: "8px" } },
        h("span", { class: "physics-name" }, t("settings.tunnel.address")),
        h("a", { class: "tunnel-url", href: url, target: "_blank", rel: "noopener noreferrer", "data-ra-url": "" }, url),
        copy, qrBtn));
      if (showQr && tunnel.qr_svg) {
        const qr = h("div", { class: "mobile-pair-qr", "data-ra-qr": "" });
        qr.innerHTML = tunnel.qr_svg; // generated by the server's own QR encoder
        box.append(qr);
      }
      if (tunnel.mode === "quick") {
        box.append(h("div", { class: "physics-hint" }, t("settings.remote_access.quick_note")));
      }
    }
    if (tunnel.error && tunnel.state !== "running") {
      box.append(h("div", { class: "settings-note" }, icon("alert", "sm"),
        h("div", null, h("b", null, t("settings.tunnel.error")), " ", tunnel.error)));
    }
    return box;
  }

  // ---------------------------------------------------------- render
  async function post(request) {
    if (busy) return false;
    busy = true;
    render();
    try {
      status = await api.setRemoteAccess(request);
      return true;
    } catch (err) {
      ctx.toast(err.message, "err");
      return false;
    } finally {
      busy = false;
      render();
      schedule();
    }
  }

  function render() {
    if (!status) return;
    clear(body);
    const view = remoteAccessView(status);
    pill.hidden = view.step === "unavailable";
    pill.textContent = view.stateKey ? t(view.stateKey) : "";
    pill.className = `pill ${view.tone}`.trim();
    if (view.step === "unavailable") {
      body.append(h("div", { class: "settings-note" }, icon("info", "sm"), h("div", null,
        t(status.reason === "not_local" ? "settings.remote_access.only_here" : "settings.remote_access.not_personal"))));
      return;
    }
    body.append(
      h("div", { class: "settings-note warn" }, icon("alert", "sm"), h("div", null,
        h("b", null, t("settings.remote_access.warning_title")), " ", t("settings.remote_access.warning"))),
      status.accounts?.enabled ? accountSummary() : accountForm(),
      tunnelBlock());
  }

  function stop() {
    if (timer) clearTimeout(timer);
    timer = null;
  }

  function schedule() {
    stop();
    const view = remoteAccessView(status);
    if (view.step !== "on" || !isActive() || !el.isConnected) return;
    timer = setTimeout(async () => {
      timer = null;
      if (!el.isConnected || !isActive()) return; // Settings closed or tab inactive: stop polling
      await refresh();
    }, view.busy ? 2000 : 8000);
  }

  async function refresh() {
    if (busy || !isActive()) return;
    try {
      status = await api.remoteAccess();
    } catch {
      status = { available: false, reason: "not_local" };
    }
    if (!isActive()) { stop(); return; }
    // Typing in the form must not be interrupted by a refresh.
    if (!el.contains(document.activeElement) || document.activeElement === document.body) render();
    schedule();
  }

  return { el, refresh, stop };
}
