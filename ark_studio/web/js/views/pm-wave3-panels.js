// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings panels for Wave 3:
//   - publicSharesPanel (T-0765, project): revocable anonymous read-only
//     roadmap/Quest share links. The raw token is shown once after creation.
//   - templatesPanel (T-0766, project): export the project skeleton as a
//     sanitized workflow template, import one (dry-run preview, then apply),
//     or create a new project from a template.
//   - mcpOAuthPanel (T-0764, personal › Agent access): remote MCP endpoint and
//     the project-pinned OAuth grants issued to external MCP clients.

import { h, clear, copyText, download, fmtDateTime, relativeTime } from "../dom.js";
import { icon } from "../icons.js";
import { t } from "../i18n.js";
import { projectRequest, tabProjectId } from "../api.js";
import { confirmDialog, toast } from "../components.js";
import {
  SHARE_EXPIRY_DAYS,
  TEMPLATE_CONFLICT_POLICIES,
  dedupeGrantFamilies,
  mcpClientConfig,
  oauthGrantState,
  oauthScopeLevel,
  parseTemplateText,
  scrubSummary,
  shareCreateBody,
  shareLinkState,
  shareUrlFor,
  sortShareLinks,
  summarizeImportReport,
  templateContentCounts,
  templateFilename,
} from "../pm-wave3-model.js";

function jsonReq(ctx, url, { method = "GET", body = null } = {}) {
  const pid = ctx?.S?.project?.id || tabProjectId() || "";
  return projectRequest(pid, url, { method, ...(body !== null ? { body } : {}) });
}

function when(iso) {
  return iso ? fmtDateTime(iso) : "—";
}

function copyBtn(text) {
  return h("button", {
    type: "button", class: "btn sm ghost",
    onclick: async () => { toast(await copyText(text) ? t("action.copied") : t("pshare.copy_failed"), "ok"); },
  }, icon("copy", "sm"), t("action.copy"));
}

function panelShell(cls, title, lead, body) {
  return h("section", { class: `panel settings-panel ${cls}` },
    h("div", { class: "panel-head" }, h("h3", null, title)),
    h("p", { class: "settings-lead" }, lead),
    body);
}

// ============================================================ T-0765 Public share links

export function publicSharesPanel(ctx) {
  const body = h("div", { class: "w3-panel-body", "data-public-shares-panel": "" }, h("div", { class: "muted" }, t("topic.loading")));
  const panel = panelShell("public-shares-panel", t("pshare.title"), t("pshare.lead"), body);
  const form = { label: "", include_roadmap: true, include_public_units: true, quest_enabled: false, expiry_days: 30 };
  let reveal = null;

  const load = async () => {
    try { paint(await jsonReq(ctx, "/api/project/public-shares")); } catch (err) {
      clear(body); body.appendChild(h("div", { class: "muted" }, err.message));
    }
  };

  const check = (key, label, hint) => {
    const input = h("input", { type: "checkbox", checked: form[key] ? true : undefined, [`data-share-${key}`]: "" });
    input.addEventListener("change", () => { form[key] = input.checked; });
    return h("label", { class: "w3-check", title: hint || undefined }, input, label);
  };

  const paint = (data) => {
    clear(body);
    const label = h("input", { class: "input", maxlength: 120, placeholder: t("pshare.label_placeholder"), value: form.label });
    label.addEventListener("input", () => { form.label = label.value; });
    const expiry = h("select", { class: "select", "data-share-expiry": "" },
      ...SHARE_EXPIRY_DAYS.map((d) => h("option", { value: String(d), selected: form.expiry_days === d ? true : undefined }, t(`pshare.expiry.${d}`))));
    expiry.addEventListener("change", () => { form.expiry_days = Number(expiry.value); });
    const create = h("button", {
      type: "button", class: "btn sm primary", "data-share-create": "",
      onclick: async () => {
        create.disabled = true;
        try {
          const res = await jsonReq(ctx, "/api/project/public-shares", { method: "POST", body: shareCreateBody(form) });
          reveal = { url: shareUrlFor(data?.share_base_url, res.token) || res.share_url, label: res.share?.label || "" };
          toast(t("pshare.created"), "ok");
          form.label = "";
          await load();
        } catch (err) { toast(err.message, "err"); } finally { create.disabled = false; }
      },
    }, icon("link", "sm"), t("pshare.create"));

    body.appendChild(h("div", { class: "w3-form" },
      h("div", { class: "w3-form-row" }, label, expiry),
      h("div", { class: "w3-form-row" },
        check("include_roadmap", t("pshare.include_roadmap")),
        check("include_public_units", t("pshare.include_public_units"), t("pshare.include_public_units_hint")),
        check("quest_enabled", t("pshare.quest_enabled"), t("pshare.quest_hint"))),
      h("div", { class: "w3-form-row" }, create, h("span", { class: "muted small" }, t("pshare.sanitize_note")))));

    if (reveal?.url) {
      body.appendChild(h("div", { class: "w3-reveal", "data-share-reveal": "" },
        h("strong", null, t("pshare.reveal_title")),
        h("span", { class: "muted small" }, t("pshare.reveal_hint")),
        h("div", { class: "w3-endpoint" }, h("code", null, reveal.url), copyBtn(reveal.url),
          h("a", { class: "btn sm ghost", href: reveal.url, target: "_blank", rel: "noopener noreferrer" }, icon("external", "sm"), t("pshare.open")))));
    }

    const links = sortShareLinks(data?.shares || []);
    if (!links.length) {
      body.appendChild(h("div", { class: "empty sm" }, t("pshare.empty")));
      return;
    }
    body.appendChild(h("div", { class: "w3-list" }, ...links.map((l) => {
      const state = shareLinkState(l);
      return h("div", { class: `w3-item state-${state}`, "data-share-id": l.id },
        h("div", { class: "w3-item-main" },
          h("div", { class: "w3-item-title" },
            h("strong", null, l.label || t("pshare.untitled")),
            h("code", null, `${l.token_hint || ""}…`),
            h("span", { class: `w3-state ${state}` }, t(`pshare.state.${state}`)),
            l.scope === "unit"
              ? h("span", { class: "pill" }, t("pshare.flag.unit", { uid: l.unit_uid || "" }))
              : (l.include_roadmap ? h("span", { class: "pill" }, t("pshare.flag.roadmap")) : null),
            l.scope === "unit"
              ? (l.include_attachments ? h("span", { class: "pill" }, t("pshare.flag.attachments")) : null)
              : (l.include_public_units ? h("span", { class: "pill" }, t("pshare.flag.units")) : null),
            l.scope === "unit"
              ? (l.include_comments ? h("span", { class: "pill" }, t("pshare.flag.comments")) : null)
              : (l.quest_enabled ? h("span", { class: "pill ok" }, t("pshare.flag.quest")) : null),
            l.scope === "unit" && l.scrub_sensitive ? h("span", { class: "pill ok" }, t("pshare.flag.scrubbed")) : null),
          h("div", { class: "w3-item-meta" },
            h("span", null, t("pshare.meta.created", { date: when(l.created_at) })),
            h("span", null, t("pshare.meta.views", { n: Number(l.access_count) || 0 })),
            h("span", null, t("pshare.meta.last", { date: l.last_accessed_at ? relativeTime(l.last_accessed_at) : t("pshare.never") })),
            h("span", null, t("pshare.meta.expires", { date: l.expires_at ? when(l.expires_at) : t("pshare.expiry.0") })))),
        state === "active" ? h("button", {
          type: "button", class: "ghost-btn danger sm", "data-share-revoke": l.id,
          onclick: async () => {
            if (!await confirmDialog(t("pshare.revoke_confirm"), { danger: true })) return;
            try {
              await jsonReq(ctx, `/api/project/public-shares/${encodeURIComponent(l.id)}/revoke`, { method: "POST", body: {} });
              toast(t("pshare.revoked"), "ok");
              reveal = null;
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, icon("ban", "sm"), t("pshare.revoke")) : null);
    })));
  };

  load();
  return panel;
}

// ============================================================ T-0766 Workflow templates

function importReportView(rep) {
  const s = summarizeImportReport(rep);
  return h("div", { class: "w3-report", "data-template-report": s.dryRun ? "preview" : "applied" },
    h("strong", null, s.dryRun ? t("tpl.report.preview") : t("tpl.report.applied")),
    h("div", { class: "w3-kpis" },
      h("span", { class: "w3-kpi ok" }, t("tpl.report.created", { n: s.created })),
      h("span", { class: "w3-kpi" }, t("tpl.report.renamed", { n: s.renamed })),
      h("span", { class: "w3-kpi" }, t("tpl.report.skipped", { n: s.skipped })),
      s.conflicts ? h("span", { class: "w3-kpi warn" }, t("tpl.report.conflicts", { n: s.conflicts })) : null),
    s.categories.length ? h("table", null,
      h("thead", null, h("tr", null,
        h("th", null, t("tpl.report.col.category")),
        h("th", { class: "num" }, t("tpl.report.col.create")),
        h("th", { class: "num" }, t("tpl.report.col.rename")),
        h("th", { class: "num" }, t("tpl.report.col.skip")),
        h("th", { class: "num" }, t("tpl.report.col.update")))),
      h("tbody", null, ...s.categories.map((c) => h("tr", null,
        h("td", null, t(`tpl.cat.${c.category}`) === `tpl.cat.${c.category}` ? c.category : t(`tpl.cat.${c.category}`)),
        h("td", { class: "num" }, String(c.create)),
        h("td", { class: "num" }, String(c.rename)),
        h("td", { class: "num" }, String(c.skip)),
        h("td", { class: "num" }, String(c.update)))))) : h("div", { class: "muted small" }, t("tpl.report.nothing")));
}

export function templatesPanel(ctx) {
  const body = h("div", { class: "w3-panel-body", "data-templates-panel": "" });
  const panel = panelShell("templates-panel", t("tpl.title"), t("tpl.lead"), body);

  // ---- Export
  const exportOut = h("div");
  const exportBtn = h("button", {
    type: "button", class: "btn sm primary", "data-template-export": "",
    onclick: async () => {
      exportBtn.disabled = true;
      try {
        const res = await jsonReq(ctx, "/api/project/template/export");
        const tpl = res.template || {};
        download(res.filename || templateFilename(tpl.name), `${JSON.stringify(tpl, null, 2)}\n`, "application/json;charset=utf-8");
        const scrub = scrubSummary(res.scrub_report || tpl.scrub_report);
        const n = templateContentCounts(tpl);
        clear(exportOut);
        exportOut.appendChild(h("div", { class: "w3-report", "data-template-exported": "" },
          h("div", { class: "w3-kpis" },
            h("span", { class: `w3-kpi ${scrub.clean ? "ok" : "warn"}` },
              scrub.clean ? t("tpl.scrub.clean") : t("tpl.scrub.redacted", { secrets: scrub.secrets, paths: scrub.paths })),
            h("span", { class: "w3-kpi" }, t("tpl.count.topics", { n: n.topics })),
            h("span", { class: "w3-kpi" }, t("tpl.count.schedules", { n: n.schedules })),
            h("span", { class: "w3-kpi" }, t("tpl.count.prompts", { n: n.prompts })),
            h("span", { class: "w3-kpi" }, t("tpl.count.rules", { n: n.rules })),
            h("span", { class: "w3-kpi" }, t("tpl.count.autoresearch", { n: n.autoresearch })))));
        toast(t("tpl.exported"), "ok");
      } catch (err) { toast(err.message, "err"); } finally { exportBtn.disabled = false; }
    },
  }, icon("download", "sm"), t("tpl.export"));
  body.appendChild(h("div", { class: "w3-form" },
    h("strong", null, t("tpl.export_title")),
    h("span", { class: "muted small" }, t("tpl.export_hint")),
    h("div", { class: "w3-form-row" }, exportBtn), exportOut));

  // ---- Import / create from template
  const text = h("textarea", { class: "input w3-textarea", placeholder: t("tpl.paste_placeholder"), spellcheck: "false", "data-template-text": "" });
  const file = h("input", { type: "file", accept: ".json,application/json", class: "input" });
  const policy = h("select", { class: "select", "data-template-policy": "" },
    ...TEMPLATE_CONFLICT_POLICIES.map((p) => h("option", { value: p }, t(`tpl.policy.${p}`))));
  const newName = h("input", { class: "input", maxlength: 120, placeholder: t("tpl.new_name_placeholder") });
  const out = h("div");
  let previewedFor = "";

  const parsed = () => {
    const r = parseTemplateText(text.value);
    if (!r.ok) { toast(t(`tpl.error.${r.error}`), "err"); return null; }
    return r;
  };
  const showReport = (rep) => { clear(out); out.appendChild(importReportView(rep)); };

  file.addEventListener("change", async () => {
    const f = file.files?.[0];
    if (!f) return;
    if (f.size > 4 * 1024 * 1024) { toast(t("tpl.error.too_large"), "err"); return; }
    text.value = await f.text();
    previewedFor = "";
    applyBtn.disabled = true;
  });
  text.addEventListener("input", () => { previewedFor = ""; applyBtn.disabled = true; });
  policy.addEventListener("change", () => { previewedFor = ""; applyBtn.disabled = true; });

  const previewBtn = h("button", {
    type: "button", class: "btn sm", "data-template-preview": "",
    onclick: async () => {
      if (!parsed()) return;
      try {
        const res = await jsonReq(ctx, "/api/project/template/import", {
          method: "POST", body: { template_json: text.value, conflict_policy: policy.value, dry_run: true },
        });
        showReport(res.report);
        previewedFor = `${policy.value}\n${text.value}`;
        applyBtn.disabled = false;
      } catch (err) { toast(err.message, "err"); }
    },
  }, icon("eye", "sm"), t("tpl.preview"));
  const applyBtn = h("button", {
    type: "button", class: "btn sm primary", disabled: true, "data-template-apply": "", title: t("tpl.apply_hint"),
    onclick: async () => {
      if (previewedFor !== `${policy.value}\n${text.value}` || !parsed()) return;
      if (!await confirmDialog(t("tpl.apply_confirm"))) return;
      try {
        const res = await jsonReq(ctx, "/api/project/template/import", {
          method: "POST", body: { template_json: text.value, conflict_policy: policy.value, dry_run: false },
        });
        showReport(res.report);
        applyBtn.disabled = true;
        previewedFor = "";
        toast(t("tpl.applied"), "ok");
        ctx.refresh?.();
      } catch (err) { toast(err.message, "err"); }
    },
  }, icon("check", "sm"), t("tpl.apply"));
  const createBtn = h("button", {
    type: "button", class: "btn sm", "data-template-new-project": "",
    onclick: async () => {
      const r = parsed();
      if (!r) return;
      try {
        const res = await jsonReq(ctx, "/api/projects/from-template", {
          method: "POST", body: { template_json: text.value, conflict_policy: policy.value, name: newName.value.trim() },
        });
        showReport(res.report);
        toast(t("tpl.project_created", { name: res.name || "" }), "ok");
        if (res.project_id) ctx.switchProject?.({ id: res.project_id, name: res.name || "" });
      } catch (err) { toast(err.message, "err"); }
    },
  }, icon("plus", "sm"), t("tpl.new_project"));

  body.appendChild(h("div", { class: "w3-form" },
    h("strong", null, t("tpl.import_title")),
    h("span", { class: "muted small" }, t("tpl.import_hint")),
    h("div", { class: "w3-form-row" }, file, policy),
    text,
    h("div", { class: "w3-form-row" }, previewBtn, applyBtn),
    h("div", { class: "w3-form-row" }, newName, createBtn),
    out));
  return panel;
}

// ============================================================ T-0764 Remote MCP OAuth grants

export function mcpOAuthPanel(ctx) {
  const body = h("div", { class: "w3-panel-body", "data-mcp-oauth-panel": "" }, h("div", { class: "muted" }, t("topic.loading")));
  const panel = panelShell("mcp-oauth-panel", t("mcpoauth.title"), t("mcpoauth.lead"), body);

  const load = async () => {
    try { paint(await jsonReq(ctx, "/api/personal/mcp/oauth")); } catch (err) {
      clear(body); body.appendChild(h("div", { class: "muted" }, err.message));
    }
  };

  const paint = (data) => {
    clear(body);
    const endpoint = String(data?.endpoint || "");
    const snippet = mcpClientConfig(endpoint);
    body.appendChild(h("div", { class: "w3-form" },
      h("strong", null, t("mcpoauth.endpoint")),
      h("div", { class: "w3-endpoint" }, h("code", { "data-mcp-endpoint": "" }, endpoint), endpoint ? copyBtn(endpoint) : null),
      h("span", { class: "muted small" }, t("mcpoauth.endpoint_hint", { n: Number(data?.tool_count) || 0 })),
      snippet ? h("details", null,
        h("summary", null, t("mcpoauth.config_title")),
        h("pre", { class: "w3-snippet" }, h("code", null, snippet)),
        copyBtn(snippet)) : null));

    const grants = dedupeGrantFamilies(data?.grants || []);
    const head = h("div", { class: "w3-item-title" }, h("strong", null, t("mcpoauth.grants")),
      h("span", { class: "pill" }, String(grants.filter((g) => oauthGrantState(g) === "active").length)),
      h("button", { type: "button", class: "btn sm ghost", onclick: load }, icon("refresh", "sm"), t("action.refresh")));
    body.appendChild(head);
    if (!grants.length) {
      body.appendChild(h("div", { class: "empty sm" }, t("mcpoauth.empty")));
      return;
    }
    body.appendChild(h("div", { class: "w3-list" }, ...grants.map((g) => {
      const state = oauthGrantState(g);
      const level = oauthScopeLevel(g.scope);
      return h("div", { class: `w3-item state-${state}`, "data-grant-id": g.id },
        h("div", { class: "w3-item-main" },
          h("div", { class: "w3-item-title" },
            h("strong", null, g.client_name || g.client_id),
            h("span", { class: `pill ${level === "write" ? "ok" : ""}`.trim() }, t(`mcpoauth.scope.${level}`)),
            h("span", { class: `w3-state ${state}` }, t(`mcpoauth.state.${state}`))),
          h("div", { class: "w3-item-meta" },
            h("span", null, t("mcpoauth.meta.project", { name: g.project_name || g.project_id })),
            h("span", null, t("mcpoauth.meta.created", { date: when(g.created_at) })),
            h("span", null, t("mcpoauth.meta.last", { date: g.last_used_at ? relativeTime(g.last_used_at) : t("pshare.never") })),
            h("span", null, t("mcpoauth.meta.expires", { date: when(g.refresh_expires_at) })))),
        state === "active" ? h("button", {
          type: "button", class: "ghost-btn danger sm", "data-grant-revoke": g.id,
          onclick: async () => {
            if (!await confirmDialog(t("mcpoauth.revoke_confirm", { client: g.client_name || g.client_id }), { danger: true })) return;
            try {
              await jsonReq(ctx, "/api/personal/mcp/oauth/revoke", { method: "POST", body: { grant_id: g.family_id || g.id } });
              toast(t("mcpoauth.revoked"), "ok");
              load();
            } catch (err) { toast(err.message, "err"); }
          },
        }, icon("ban", "sm"), t("mcpoauth.revoke")) : null);
    })));
  };

  load();
  return panel;
}
