// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Assistant chat (App.chat_state / chat_send / chat_stream, chat.py).

import (
	"context"

	"arkstudio/go/internal/agentdocs"
	"arkstudio/go/internal/api"
	chatapi "arkstudio/go/internal/api/chat"
	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

// adoptLegacyChat gives a project's pre-v10 Assistant rows (empty user) to
// its owner once (T-0028, store.AdoptLegacyChat; owner from
// org.ProjectOwner).  Local mode keeps them as the local user's thread and
// adopts nothing.
func (a *App) adoptLegacyChat(ctx context.Context, p *project.Project) error {
	if a.Auth() == nil || a.Org == nil || p == nil {
		return nil
	}
	_, err := p.Store.AdoptLegacyChat(ctx, func() (string, error) { return a.Org.ProjectOwner(ctx, p.ID()) })
	return err
}

var chatPorted = []PortedRoute{
	{"exact:/api/chat", "GET,HEAD"},
	{"exact:/api/chat", "POST"},
	{"exact:/api/chat/status", "GET,HEAD"},
	{"exact:/api/chat/stream", "POST"},
}

var chatControlGoOnly = []PortedRoute{
	{"goonly:exact:" + chatapi.ChatStopPath, "POST"},
	{"goonly:exact:" + chatapi.ChatSteerPath, "POST"},
	{"goonly:exact:" + chatapi.ChatAttachPath, "GET,HEAD"},
	{`goonly:regex:^/api/chat/proposals/([^/]+)$`, "GET,HEAD"},
	{`goonly:regex:^/api/chat/proposals/([^/]+)/confirm$`, "POST"},
	{`goonly:regex:^/api/chat/proposals/([^/]+)/cancel$`, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, chatControlGoOnly...) }

// effectiveAssistant is App.effective_assistant().
func (c *reqCtx) effectiveAssistant() (*pyjson.Object, error) {
	summary := pyjson.NewObject()
	p, err := c.currentProject()
	if err != nil {
		return nil, err
	}
	if p != nil {
		s, err := p.Summary()
		if err != nil {
			return nil, err
		}
		summary = s
	}
	global, err := assistcfg.Load()
	if err != nil {
		return nil, err
	}
	return c.app.Org.ResolveAssistant(c.ctx, summary, c.actor(), global)
}

// effectiveAssistantPublic is App.effective_assistant_public().
func (c *reqCtx) effectiveAssistantPublic() (*pyjson.Object, error) {
	resolved, err := c.effectiveAssistant()
	if err != nil {
		return nil, err
	}
	key := pyjson.Str(resolved.Value("api_key"))
	resolved.Delete("api_key")
	resolved.Set("configured", key != "")
	resolved.Set("has_key", key != "")
	hint := resolved.Value("key_hint")
	if !pyjson.Truthy(hint) {
		hint = ""
	}
	resolved.Set("key_hint", hint)
	return resolved, nil
}

// detached returns a request-independent shallow copy of c bound to ctx with
// no reference to the live *http.Request or request-timeout canceler, safe for
// detached background Assistant runs that outlive HTTP client connections.
func (c *reqCtx) detached(ctx context.Context) *reqCtx {
	if c == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cp := *c
	cp.ctx = ctx
	cp.r = nil
	cp.w = nil
	cp.cancelTimeout = nil
	cp.releaseAdmission = nil
	return &cp
}

func (c *reqCtx) chatHandlers() *chatapi.Handlers {
	localMode := c.app.Auth() == nil
	return &chatapi.Handlers{
		Effective:       func(api.Ctx) (*pyjson.Object, error) { return c.effectiveAssistant() },
		EffectivePublic: func(api.Ctx) (*pyjson.Object, error) { return c.effectiveAssistantPublic() },
		AgentToken: func() string {
			if localMode {
				return c.app.AgentToken()
			}
			return ""
		},
		LocalMode:  localMode,
		Subprocess: c.app.Subprocess,
		Scope: func(ctx context.Context, _ api.Ctx, p *project.Project) *chat.Scope {
			return c.detached(ctx).assistantScope(p)
		},
		Sessions: func(ctx context.Context, _ api.Ctx, p *project.Project) chat.SessionBridge {
			return c.assistantSessionBridge(ctx, p)
		},
		API: func(ctx context.Context, _ api.Ctx, p *project.Project) chat.APIBridge {
			return c.assistantAPIBridge(ctx, p)
		},
		Proposals: c.app.Proposals,
		Who:       func(ctx context.Context, _ api.Ctx, p *project.Project) store.Who { return c.detached(ctx).who(p) },
		Runs:      c.app.ChatRuns,
		UserChat:  c.app.Org,
		Docs: func() *agentdocs.Set {
			webDir := ""
			if c.app != nil && c.app.Assets != nil {
				webDir = c.app.Assets.Dir
			}
			return agentdocs.Locate(webDir)
		},
	}
}

// chatStream is POST /api/chat/stream (internal/api/chat).
func (c *reqCtx) chatStream() error { return c.chatHandlers().Stream(c) }

// chatAttach is GET /api/chat/stream (internal/api/chat, T-0415).
func (c *reqCtx) chatAttach() error { return c.chatHandlers().Attach(c) }
