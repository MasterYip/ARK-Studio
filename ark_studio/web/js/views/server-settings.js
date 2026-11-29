// Settings › Server: what the machine ARK runs on provides, read-only
// (GET /api/server/settings, routes_serversettings.go): the global Assistant
// layer (assistant.json in the private folder and the DEEPSEEK_* variables,
// the last fallback after a person's and a project's settings) and the
// server environment.  Changed on the server itself; nothing here is a key.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";

let pending = null;
// One request for both panels of a Settings page.
function load() {
  if (!pending) {
    pending = api.serverSettings().finally(() => { setTimeout(() => { pending = null; }, 0); });
  }
  return pending;
}

const fact = (label, value, title = "") => h("div", { class: "sw-fact" },
  h("span", { class: "k" }, label), h("span", { class: "v mono", title }, value));

function failed(host, err) {
  clear(host);
  host.append(h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, err.message)));
}

/** Where a global value comes from: assistant.json, a variable or the default. */
export function layerSource(source, envName) {
  if (source === "file") return ["settings.server.source_file", {}];
  if (source === "env") return ["settings.server.source_env", { name: envName || "" }];
  return ["settings.server.source_default", {}];
}

export function serverAssistantPanel() {
  const facts = h("div", { class: "sw-facts", "data-server-assistant": "" }, h("div", { class: "muted" }, t("action.loading")));
  load().then((data) => {
    const a = data.assistant || {};
    clear(facts);
    const row = (key, label) => {
      const [k, params] = layerSource(a.sources?.[key], a.env_names?.[key]);
      return fact(label, `${a[key] ?? ""} · ${t(k, params)}`);
    };
    const keyText = !a.has_key ? t("settings.server.key_none")
      : a.key_source === "file" ? t("settings.server.key_file") : t("settings.server.key_env", { name: a.key_env || "" });
    facts.append(
      row("base_url", t("settings.api.base_url")),
      row("model", t("tasks.models.label")),
      row("reasoning_effort", t("settings.api.effort")),
      fact(t("settings.api.key"), keyText),
      fact(t("settings.server.file"), `${a.file || ""} · ${t(a.file_present ? "settings.server.file_present" : "settings.server.file_missing")}`, a.file || ""));
  }).catch((err) => failed(facts, err));
  return h("section", { class: "panel settings-panel", "data-server-assistant-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.server.assistant_title")),
      h("span", { class: "pill" }, t("settings.server.read_only"))),
    h("p", { class: "settings-lead" }, t("settings.server.assistant_lead")),
    facts);
}

export function serverEnvironmentPanel() {
  const facts = h("div", { class: "sw-facts", "data-server-env": "" }, h("div", { class: "muted" }, t("action.loading")));
  const keys = h("div", { class: "row tight settings-server-keys" });
  load().then((data) => {
    const env = data.environment || {};
    clear(facts);
    facts.append(
      fact(t("settings.server.mode"), t(env.mode === "local" ? "settings.server.mode_local" : "settings.server.mode_server")),
      fact(t("settings.server.version"), env.version || "—"),
      fact(t("settings.server.platform"), env.platform || "—"),
      fact(t("settings.server.private_dir"), env.private_dir || "—", env.private_dir || ""),
      fact(t("settings.server.projects_root"), env.projects_root || "—", env.projects_root || ""),
      fact(t("settings.server.proxy"), env.proxy_var ? t("settings.server.proxy_from", { name: env.proxy_var }) : t("settings.server.proxy_none")));
    clear(keys);
    for (const item of env.key_envs || []) {
      keys.append(h("span", { class: `pill ${item.set ? "ok" : ""}`.trim(), "data-key-env": item.name,
        title: t(item.set ? "settings.server.key_env_set" : "settings.server.key_env_unset") }, item.name));
    }
  }).catch((err) => failed(facts, err));
  return h("section", { class: "panel settings-panel", "data-server-env-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.server.env_title")),
      h("span", { class: "pill" }, t("settings.server.read_only"))),
    h("p", { class: "settings-lead" }, t("settings.server.env_lead")),
    facts,
    h("div", { class: "physics-name", style: { marginTop: "12px" } }, t("settings.server.key_envs")),
    h("p", { class: "physics-hint", style: { maxWidth: "none", margin: "2px 0 8px" } }, t("settings.server.key_envs_hint")),
    keys);
}
