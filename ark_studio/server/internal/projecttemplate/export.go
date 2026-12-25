// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package projecttemplate implements portable, secret-and-path-scrubbed
// project/workflow template export and import (`ark-template.json`, T-0766).
// Every exported package passes double-pass secretredact + path scrubbing and
// a fail-closed zero-hit verification scan before emission.
package projecttemplate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"arkstudio/go/internal/agentrules"
	"arkstudio/go/internal/autoresearch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/promptlib"
	"arkstudio/go/internal/publicshare"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

const (
	// Format identifies a portable ARK Studio workflow template file.
	Format = "ark-studio-workflow-template"
	// Version is the current ark-template.json schema version.
	Version = 1
	// AutoResearchSpecsFile stores imported reusable Auto-Research specs inside a project.
	AutoResearchSpecsFile = "autoresearch-specs.json"
)

var (
	// ErrInvalidTemplate indicates malformed or unsupported template JSON.
	ErrInvalidTemplate = errors.New("invalid ark-template.json")
	// ErrScrubFailed indicates residual secrets or paths survived sanitization (fail closed).
	ErrScrubFailed = errors.New("template sanitization failed residual leak verification")

	reCustomRuleID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

// BranchSettings holds portable work-line namespace configuration.
type BranchSettings struct {
	Prefix string `json:"prefix,omitempty"`
}

// TopicSpec is a portable TP-* line/topic definition (no runtime row IDs or assignees).
type TopicSpec struct {
	Title             string         `json:"title"`
	Body              string         `json:"body,omitempty"`
	Status            string         `json:"status,omitempty"`
	Importance        string         `json:"importance,omitempty"`
	Tags              []string       `json:"tags,omitempty"`
	DefaultKey        string         `json:"default_key,omitempty"`
	SubgraphRule      map[string]any `json:"subgraph_rule,omitempty"`
	SubgraphRelations []string       `json:"subgraph_relations,omitempty"`
}

// ScheduleSpec is a portable scheduled/heartbeat task template (always disabled on import).
type ScheduleSpec struct {
	Name              string         `json:"name"`
	Prompt            string         `json:"prompt"`
	Template          string         `json:"template,omitempty"`
	Schedule          schedules.Spec `json:"schedule"`
	Mode              string         `json:"mode,omitempty"`
	MaxSteps          int            `json:"max_steps,omitempty"`
	MaxWrites         int            `json:"max_writes,omitempty"`
	MaxTokens         int64          `json:"max_tokens,omitempty"`
	TargetKind        string         `json:"target_kind,omitempty"`
	Platform          string         `json:"platform,omitempty"`
	Model             string         `json:"model,omitempty"`
	AccessMode        string         `json:"access_mode,omitempty"`
	SkipWhenIdle      bool           `json:"skip_when_idle,omitempty"`
	MaxDailyRuns      int            `json:"max_daily_runs,omitempty"`
	MaxDailyUSD       float64        `json:"max_daily_usd,omitempty"`
	CoalesceWindowSec int            `json:"coalesce_window_sec,omitempty"`
}

// PromptSpec is a portable project prompt entry (no author/timestamp metadata).
type PromptSpec struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Body        string `json:"body"`
}

// AutoResearchSpec is a portable sanitized Auto-Research specification.
type AutoResearchSpec struct {
	Label  string                 `json:"label"`
	Config autoresearch.RunConfig `json:"config"`
}

// Template is the canonical ark-template.json skeleton bundle.
type Template struct {
	Format            string                  `json:"format"`
	Version           int                     `json:"version"`
	ExportedAt        string                  `json:"exported_at"`
	Name              string                  `json:"name"`
	Description       string                  `json:"description,omitempty"`
	Branches          BranchSettings          `json:"branches,omitempty"`
	Topics            []TopicSpec             `json:"topics"`
	AgentRules        agentrules.Settings     `json:"agent_rules"`
	Schedules         []ScheduleSpec          `json:"schedules"`
	Prompts           []PromptSpec            `json:"prompts"`
	AutoResearchSpecs []AutoResearchSpec      `json:"autoresearch_specs"`
	ScrubReport       publicshare.ScrubReport `json:"scrub_report"`
}

// ExportInput provides the project handles and extra redaction literals for export.
type ExportInput struct {
	ProjectDir     string
	Store          *store.Store
	AutoResearch   *autoresearch.Manager
	ExtraSecrets   []string
	ExtraForbidden []string
}

// ImportItem records the disposition of one template item during preview or apply.
type ImportItem struct {
	Category string `json:"category"` // branches | topic | agent_rule | custom_rule | schedule | prompt | autoresearch_spec
	Name     string `json:"name"`
	Final    string `json:"final,omitempty"`
	Action   string `json:"action"` // create | rename | skip | update
	Reason   string `json:"reason,omitempty"`
}

// ImportReport summarizes a dry-run preview or applied template import.
type ImportReport struct {
	DryRun         bool         `json:"dry_run"`
	ConflictPolicy string       `json:"conflict_policy"`
	Created        int          `json:"created"`
	Renamed        int          `json:"renamed"`
	Skipped        int          `json:"skipped"`
	Conflicts      int          `json:"conflicts"`
	Items          []ImportItem `json:"items"`
}

// ApplyInput configures importing a Template into a target project.
type ApplyInput struct {
	ProjectDir      string
	Store           *store.Store
	Template        Template
	ConflictPolicy  string // "rename" (default) | "skip"
	DryRun          bool
	Actor           string
	SetBranchPrefix func(prefix string) error
}

// LoadAutoResearchSpecs reads portable specs stored in <projectDir>/autoresearch-specs.json.
func LoadAutoResearchSpecs(projectDir string) ([]AutoResearchSpec, error) {
	p := filepath.Join(projectDir, AutoResearchSpecsFile)
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return []AutoResearchSpec{}, nil
	}
	if err != nil {
		return nil, err
	}
	var specs []AutoResearchSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, err
	}
	return specs, nil
}

func saveAutoResearchSpecs(projectDir string, specs []AutoResearchSpec) error {
	raw, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(projectDir, AutoResearchSpecsFile)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Export builds a fully sanitized ark-template.json from a project's skeleton
// and verifies zero residual secrets or absolute paths before returning.
func Export(ctx context.Context, in ExportInput) (Template, []byte, error) {
	if in.Store == nil {
		return Template{}, nil, errors.New("project store is required")
	}
	forbidden := append([]string(nil), in.ExtraForbidden...)
	if in.ProjectDir != "" {
		forbidden = append(forbidden, filepath.Clean(in.ProjectDir))
	}
	var report publicshare.ScrubReport
	scrub := func(s string) string {
		clean, rep := publicshare.ScrubText(s, in.ExtraSecrets, forbidden)
		report.SecretsRedacted += rep.SecretsRedacted
		report.PathsScrubbed += rep.PathsScrubbed
		return clean
	}
	scrubSlice := func(xs []string) []string {
		if len(xs) == 0 {
			return nil
		}
		out := make([]string, 0, len(xs))
		for _, x := range xs {
			if c := strings.TrimSpace(scrub(x)); c != "" {
				out = append(out, c)
			}
		}
		return out
	}

	snap := in.Store.Manifest.Snapshot()
	tpl := Template{
		Format:            Format,
		Version:           Version,
		ExportedAt:        clock.UTCNow(),
		Name:              scrub(pyjson.Str(snap.Value("name"))),
		Description:       scrub(pyjson.Str(snap.Value("description"))),
		Branches:          BranchSettings{Prefix: in.Store.BranchPrefix()},
		Topics:            []TopicSpec{},
		Schedules:         []ScheduleSpec{},
		Prompts:           []PromptSpec{},
		AutoResearchSpecs: []AutoResearchSpec{},
	}

	units, err := in.Store.UnitsWithTags(ctx)
	if err != nil {
		return Template{}, nil, fmt.Errorf("read units: %w", err)
	}
	for _, u := range units {
		if pyjson.Str(u.Value("type")) != "topic" {
			continue
		}
		ts := TopicSpec{
			Title:      scrub(pyjson.Str(u.Value("title"))),
			Body:       scrub(pyjson.Str(u.Value("body"))),
			Status:     pyjson.Str(u.Value("status")),
			Importance: pyjson.Str(u.Value("importance")),
			Tags:       scrubSlice(anyToStrings(u.Value("tags"))),
		}
		if meta, ok := u.Value("meta").(*pyjson.Object); ok && meta != nil {
			ts.DefaultKey = strings.TrimSpace(pyjson.Str(meta.Value("default")))
			if sg, ok := meta.Value("subgraph").(*pyjson.Object); ok && sg != nil {
				if ruleObj, ok := sg.Value("rule").(*pyjson.Object); ok && ruleObj != nil {
					if m, ok := sanitizeAny(pyToGo(ruleObj), scrub).(map[string]any); ok && len(m) > 0 {
						ts.SubgraphRule = m
					}
				}
				ts.SubgraphRelations = scrubSlice(anyToStrings(sg.Value("relations")))
			}
		}
		if ts.Title != "" {
			tpl.Topics = append(tpl.Topics, ts)
		}
	}
	sort.SliceStable(tpl.Topics, func(i, j int) bool { return tpl.Topics[i].Title < tpl.Topics[j].Title })

	if in.ProjectDir != "" {
		ar, err := agentrules.Load(agentrules.ProjectFile(in.ProjectDir))
		if err != nil {
			return Template{}, nil, fmt.Errorf("load agent-rules: %w", err)
		}
		if len(ar.Rules) > 0 {
			tpl.AgentRules.Rules = map[string]agentrules.RuleSetting{}
			for id, rs := range ar.Rules {
				cleaned := agentrules.RuleSetting{Enabled: rs.Enabled}
				if len(rs.Params) > 0 {
					cleaned.Params = map[string]string{}
					for pk, pv := range rs.Params {
						cleaned.Params[pk] = scrub(pv)
					}
				}
				tpl.AgentRules.Rules[id] = cleaned
			}
		}
		for _, cr := range ar.Custom {
			tpl.AgentRules.Custom = append(tpl.AgentRules.Custom, agentrules.Custom{
				ID:      cr.ID,
				Enabled: cr.Enabled,
				Text:    agentrules.Text{EN: scrub(cr.Text.EN), ZH: scrub(cr.Text.ZH)},
			})
		}

		sf, err := schedules.Load(in.ProjectDir)
		if err != nil {
			return Template{}, nil, fmt.Errorf("load schedules: %w", err)
		}
		for _, t := range sf.Tasks {
			tpl.Schedules = append(tpl.Schedules, ScheduleSpec{
				Name: scrub(t.Name), Prompt: scrub(t.Prompt), Template: t.Template, Schedule: t.Spec,
				Mode: t.Mode, MaxSteps: t.MaxSteps, MaxWrites: t.MaxWrites, MaxTokens: t.MaxTokens,
				TargetKind: t.TargetKind, Platform: t.Platform, Model: t.Model, AccessMode: t.AccessMode,
				SkipWhenIdle: t.SkipWhenIdle, MaxDailyRuns: t.MaxDailyRuns, MaxDailyUSD: t.MaxDailyUSD,
				CoalesceWindowSec: t.CoalesceWindowSec,
			})
		}

		pf, err := promptlib.Load(promptlib.ProjectFile(in.ProjectDir))
		if err != nil {
			return Template{}, nil, fmt.Errorf("load prompts: %w", err)
		}
		for _, p := range pf.Prompts {
			tpl.Prompts = append(tpl.Prompts, PromptSpec{
				Title: scrub(p.Title), Description: scrub(p.Description), Body: scrub(p.Body),
			})
		}

		seenSpec := map[string]bool{}
		addARSpec := func(label string, cfg autoresearch.RunConfig) {
			cfg = cfg.Normalize()
			cfg.GPUServer, cfg.ExperimentUID, cfg.WorktreeBase = "", "", ""
			cfg.Metric = scrub(cfg.Metric)
			cfg.EvalCommand = scrub(cfg.EvalCommand)
			cfg.EditablePaths = scrubSlice(cfg.EditablePaths)
			cfg.ReadonlyPaths = scrubSlice(cfg.ReadonlyPaths)
			cfg.Redlines = scrubSlice(cfg.Redlines)
			cfg.LeakagePatterns = scrubSlice(cfg.LeakagePatterns)
			lbl := strings.TrimSpace(scrub(label))
			if lbl == "" {
				lbl = cfg.Metric + " (" + cfg.Direction + ")"
			}
			key := strings.ToLower(lbl)
			if seenSpec[key] {
				return
			}
			seenSpec[key] = true
			tpl.AutoResearchSpecs = append(tpl.AutoResearchSpecs, AutoResearchSpec{Label: lbl, Config: cfg})
		}
		if savedSpecs, err := LoadAutoResearchSpecs(in.ProjectDir); err == nil {
			for _, sp := range savedSpecs {
				addARSpec(sp.Label, sp.Config)
			}
		}
		if in.AutoResearch != nil {
			if runs, err := in.AutoResearch.ListRuns(ctx, in.ProjectDir); err == nil {
				for _, r := range runs {
					lbl := r.Config.Metric
					if lbl == "" {
						lbl = "auto-research-spec"
					}
					addARSpec(lbl, r.Config)
				}
			}
		}
	}

	tpl.ScrubReport = report
	raw, err := json.MarshalIndent(tpl, "", "  ")
	if err != nil {
		return Template{}, nil, err
	}
	if hits := publicshare.ScanLeaks(string(raw), forbidden); len(hits) > 0 {
		var generic any
		if err := json.Unmarshal(raw, &generic); err == nil {
			generic = sanitizeAny(generic, scrub)
			if rescrubbed, err := json.MarshalIndent(generic, "", "  "); err == nil {
				raw = rescrubbed
				_ = json.Unmarshal(raw, &tpl)
			}
		}
		if hits2 := publicshare.ScanLeaks(string(raw), forbidden); len(hits2) > 0 {
			return Template{}, nil, fmt.Errorf("%w: %s", ErrScrubFailed, strings.Join(hits2, ", "))
		}
	}
	return tpl, append(raw, '\n'), nil
}

// Parse validates raw ark-template.json bytes.
func Parse(raw []byte) (Template, error) {
	var tpl Template
	if err := json.Unmarshal(raw, &tpl); err != nil {
		return Template{}, fmt.Errorf("%w: %v", ErrInvalidTemplate, err)
	}
	if tpl.Format != Format {
		return Template{}, fmt.Errorf("%w: unsupported format %q (expected %q)", ErrInvalidTemplate, tpl.Format, Format)
	}
	if tpl.Version != Version {
		return Template{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidTemplate, tpl.Version)
	}
	return tpl, nil
}
