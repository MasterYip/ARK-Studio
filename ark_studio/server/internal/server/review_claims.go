// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/setup"
	"arkstudio/go/internal/store"
)

func (c *reqCtx) claimCheckOptions(p *project.Project) store.ClaimCheckOptions {
	var roots []setup.LogicalRoot
	if p != nil {
		if env := c.setupEnv(p); env != nil {
			if viewer, err := c.setupViewer(p, nil, true); err == nil && viewer != nil {
				if r, err := env.LogicalRoots(viewer); err == nil {
					roots = r
				}
			}
		}
	}
	return store.ClaimCheckOptions{
		ResolveTaskPath: func(logical string) (string, bool) {
			rel, space, ok := setup.ParseLogical(logical)
			if !ok {
				return "", false
			}
			for _, root := range roots {
				if space != "" && root.Space != "" && !strings.EqualFold(root.Space, space) {
					continue
				}
				if root.Path == "" {
					continue
				}
				return setup.JoinTaskPath(root.Path, rel), true
			}
			return "", false
		},
		StatLocal: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		SessionStatus: func(id string) (string, bool) {
			if c.app == nil || c.app.Sessions == nil {
				return "", false
			}
			s, err := c.app.Sessions.Get(id)
			if err != nil || s == nil {
				return "", false
			}
			if c.app.Sessions.IsActive(s) {
				return "running", true
			}
			st := pyjson.Str(c.app.Sessions.MetaValue(s, "status"))
			if st == "" {
				st = "stopped"
			}
			return st, true
		},
		GPUJobStatus: func(id string) (string, bool) {
			if c.app == nil {
				return "", false
			}
			g := c.app.GPU()
			if g == nil {
				return "", false
			}
			job, err := g.QueueGet(id)
			if err != nil || job == nil {
				return "", false
			}
			return pyjson.Str(job.Value("status")), true
		},
	}
}

func (c *reqCtx) attachUnitClaimChecks(p *project.Project, ref string, out *pyjson.Object) {
	if p == nil || p.Store == nil || out == nil {
		return
	}
	note := pyjson.Str(out.Value("note"))
	if rep, err := p.Store.VerifyUnitClaims(c.ctx, ref, note, c.claimCheckOptions(p)); err == nil && rep != nil {
		out.Set("claim_checks", rep)
	}
}

func (c *reqCtx) attachGroupClaimChecks(p *project.Project, group *pyjson.Object) {
	if p == nil || p.Store == nil || group == nil {
		return
	}
	c.attachGroupClaimChecksWithOpts(p, group, c.claimCheckOptions(p))
}

func (c *reqCtx) attachGroupClaimChecksWithOpts(p *project.Project, group *pyjson.Object, opts store.ClaimCheckOptions) {
	if p == nil || p.Store == nil || group == nil {
		return
	}
	rawMembers, _ := group.Value("members").([]any)
	var members []struct{ UID, Body string }
	var memberNotes []string
	for _, rm := range rawMembers {
		m, ok := rm.(*pyjson.Object)
		if !ok {
			continue
		}
		uid := pyjson.Str(m.Value("uid"))
		if uid == "" {
			continue
		}
		if mn := strings.TrimSpace(pyjson.Str(m.Value("review_note"))); mn != "" {
			memberNotes = append(memberNotes, mn)
		}
		u, err := p.Store.GetUnit(c.ctx, uid)
		if err != nil || u == nil {
			continue
		}
		members = append(members, struct{ UID, Body string }{
			UID:  uid,
			Body: pyjson.Str(u.Value("body")),
		})
	}
	note := strings.TrimSpace(pyjson.Str(group.Value("review_note")))
	if note == "" && len(memberNotes) > 0 {
		note = strings.Join(memberNotes, "\n")
	}
	rep := p.Store.VerifyTextsClaims(c.ctx, members, note, opts)
	group.Set("claim_checks", rep)
}

func (c *reqCtx) attachNeedsItemClaimChecks(p *project.Project, obj *pyjson.Object, opts store.ClaimCheckOptions) bool {
	if p == nil || p.Store == nil || obj == nil || obj.Value("claim_checks") != nil {
		return false
	}
	typ := strings.ToLower(pyjson.Str(obj.Value("type")))
	kind := strings.ToLower(pyjson.Str(obj.Value("kind")))
	status := strings.ToLower(pyjson.Str(obj.Value("status")))
	if kind == "setup" || typ == "setup" || kind == "decision" || typ == "decision" {
		return false
	}
	if typ == "review_group" || kind == "review_group" || kind == "auto_group" {
		c.attachGroupClaimChecksWithOpts(p, obj, opts)
		return true
	}
	if kind == "review" || status == "review" {
		uid := pyjson.Str(obj.Value("uid"))
		if uid == "" {
			return false
		}
		note := pyjson.Str(obj.Value("review_note"))
		if note == "" {
			note = pyjson.Str(obj.Value("note"))
		}
		if rep, err := p.Store.VerifyUnitClaims(c.ctx, uid, note, opts); err == nil && rep != nil {
			obj.Set("claim_checks", rep)
			return true
		}
	}
	return false
}

func (c *reqCtx) attachNeedsYouClaimChecks(p *project.Project, payload *pyjson.Object) {
	if p == nil || p.Store == nil || payload == nil {
		return
	}
	raw, _ := payload.Value("needs_you").([]any)
	if len(raw) == 0 {
		return
	}
	const maxAttach = 20
	attached := 0
	var opts store.ClaimCheckOptions
	optsReady := false
	for _, item := range raw {
		obj, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		if !optsReady {
			opts = c.claimCheckOptions(p)
			optsReady = true
		}
		if c.attachNeedsItemClaimChecks(p, obj, opts) {
			attached++
			if attached >= maxAttach {
				break
			}
		}
	}
}

func (c *reqCtx) attachBoardClaimChecks(ip *boardProject) {
	if ip == nil || ip.p.id == "" {
		return
	}
	reviews := ip.groups["review"]
	if len(reviews) == 0 {
		return
	}
	hasCheckable := false
	for _, raw := range reviews {
		if obj, ok := raw.(*pyjson.Object); ok {
			k := strings.ToLower(pyjson.Str(obj.Value("kind")))
			if k != "setup" && k != "decision" {
				hasCheckable = true
				break
			}
		}
	}
	if !hasCheckable {
		return
	}
	p, err := c.projectByID(ip.p.id)
	if err != nil || p == nil || p.Store == nil {
		return
	}
	opts := c.claimCheckOptions(p)
	const maxAttach = 20
	attached := 0
	for _, raw := range reviews {
		obj, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if c.attachNeedsItemClaimChecks(p, obj, opts) {
			attached++
			if attached >= maxAttach {
				break
			}
		}
	}
}
