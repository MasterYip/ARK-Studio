// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0766 / P2-3): Portable sanitized project/workflow template package
// export (`ark-template.json`), dry-run preview & conflict-resolved import, and
// creating a new project directly from a workflow template.
//
//   GET  /api/project/template/export     export sanitized ark-template.json (read)
//   POST /api/project/template/import     preview (dry_run) or apply template (manage_project)
//   POST /api/projects/from-template      create a new project initialized from template

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/projecttemplate"
	"arkstudio/go/internal/settings"
)

const (
	projectTemplateExportPath = "/api/project/template/export"
	projectTemplateImportPath = "/api/project/template/import"
	projectsFromTemplatePath  = "/api/projects/from-template"
)

var templateRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + projectTemplateExportPath, "GET,HEAD"},
	{"goonly:exact:" + projectTemplateImportPath, "POST"},
	{"goonly:exact:" + projectsFromTemplatePath, "POST"},
}

func init() {
	GoOnlyRoutes = append(GoOnlyRoutes, templateRoutesGoOnly...)
	globalAPIPaths[projectsFromTemplatePath] = true
}

func (c *reqCtx) projectTemplateExportGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	forbidden := []string{filepath.Clean(p.Path), filepath.Clean(c.app.Root)}
	if hn, err := os.Hostname(); err == nil && len(strings.TrimSpace(hn)) >= 4 {
		forbidden = append(forbidden, strings.TrimSpace(hn))
	}
	tpl, raw, err := projecttemplate.Export(c.ctx, projecttemplate.ExportInput{
		ProjectDir:     p.Path,
		Store:          p.Store,
		AutoResearch:   c.app.AutoResearch,
		ExtraSecrets:   c.app.assistantExtraSecrets(),
		ExtraForbidden: forbidden,
	})
	if err != nil {
		return apiErr(500, err.Error(), "TEMPLATE_EXPORT_FAILED")
	}

	slug := sanitizeFilenameSlug(tpl.Name)
	if slug == "" {
		slug = "ark-workflow"
	}
	filename := slug + ".ark-template.json"
	if c.qTrue("download") {
		c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
		c.w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		c.w.Header().Set("Cache-Control", "no-store")
		c.w.WriteHeader(http.StatusOK)
		_, _ = c.w.Write(raw)
		return nil
	}
	c.w.Header().Set("Content-Type", "application/json")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(c.w).Encode(map[string]any{
		"ok":           true,
		"filename":     filename,
		"template":     tpl,
		"scrub_report": tpl.ScrubReport,
	})
	return nil
}

func (c *reqCtx) parseTemplateFromBody(body *pyjson.Object) (projecttemplate.Template, error) {
	if rawStr := strings.TrimSpace(strOrEmpty(body.Value("template_json"))); rawStr != "" {
		return projecttemplate.Parse([]byte(rawStr))
	}
	if tplObj, ok := body.Value("template").(*pyjson.Object); ok && tplObj != nil {
		return projecttemplate.Parse(pyjson.Dumps(tplObj))
	}
	if body.Value("format") != nil {
		return projecttemplate.Parse(pyjson.Dumps(body))
	}
	return projecttemplate.Template{}, projecttemplate.ErrInvalidTemplate
}

func (c *reqCtx) applyBranchPrefix(p *project.Project, prefix string) error {
	encoded, err := p.Manifest.Mutate(func(m *pyjson.Object) error {
		patch := pyjson.NewObject("branches", pyjson.NewObject("prefix", prefix))
		s, err := settings.SettingsPatch(m, patch, settings.PresetIDs())
		if err != nil {
			return err
		}
		m.Set("settings", s).Set("updated", clock.UTCNow())
		return nil
	})
	if err != nil {
		return err
	}
	return c.writeManifest(p, encoded)
}

func (c *reqCtx) projectTemplateImportPost() error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	tpl, err := c.parseTemplateFromBody(c.body)
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_TEMPLATE")
	}
	policy := strings.TrimSpace(strOrEmpty(c.body.Value("conflict_policy")))
	dryRun := pyjson.Truthy(c.body.Value("dry_run"))

	rep, err := projecttemplate.Apply(c.ctx, projecttemplate.ApplyInput{
		ProjectDir:     p.Path,
		Store:          p.Store,
		Template:       tpl,
		ConflictPolicy: policy,
		DryRun:         dryRun,
		Actor:          c.writeActor(),
		SetBranchPrefix: func(prefix string) error {
			return c.applyBranchPrefix(p, prefix)
		},
	})
	if err != nil {
		return apiErr(400, err.Error(), "TEMPLATE_IMPORT_FAILED")
	}
	if !dryRun {
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "project.template.import", nil,
			pyjson.NewObject("created", int64(rep.Created), "renamed", int64(rep.Renamed), "skipped", int64(rep.Skipped)))
	}
	c.w.Header().Set("Content-Type", "application/json")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(c.w).Encode(map[string]any{
		"ok":     true,
		"report": rep,
	})
	return nil
}

func (c *reqCtx) projectsFromTemplatePost() error {
	tpl, err := c.parseTemplateFromBody(c.body)
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_TEMPLATE")
	}
	name := strings.TrimSpace(strOrEmpty(c.body.Value("name")))
	if name == "" {
		name = strings.TrimSpace(tpl.Name)
	}
	if name == "" {
		return apiErr(400, "Project name is required", "INVALID_REQUEST")
	}
	desc := strings.TrimSpace(strOrEmpty(c.body.Value("description")))
	if desc == "" {
		desc = tpl.Description
	}
	createBody := pyjson.NewObject("name", name, "description", desc, "template", "blank")
	p, err := c.createProjectRecord(createBody)
	if err != nil {
		return err
	}
	policy := strings.TrimSpace(strOrEmpty(c.body.Value("conflict_policy")))
	rep, err := projecttemplate.Apply(c.ctx, projecttemplate.ApplyInput{
		ProjectDir:     p.Path,
		Store:          p.Store,
		Template:       tpl,
		ConflictPolicy: policy,
		DryRun:         false,
		Actor:          c.writeActor(),
		SetBranchPrefix: func(prefix string) error {
			return c.applyBranchPrefix(p, prefix)
		},
	})
	if err != nil {
		return apiErr(400, err.Error(), "TEMPLATE_IMPORT_FAILED")
	}
	if err := c.switchProject(p); err != nil {
		return err
	}
	summary, err := p.Summary()
	if err != nil {
		return err
	}
	c.w.Header().Set("Content-Type", "application/json")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(c.w).Encode(map[string]any{
		"ok":         true,
		"project_id": p.ID(),
		"name":       p.Name(),
		"project":    json.RawMessage(pyjson.Dumps(summary)),
		"report":     rep,
	})
	return nil
}

func sanitizeFilenameSlug(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.TrimRight(b.String(), "-")
}
