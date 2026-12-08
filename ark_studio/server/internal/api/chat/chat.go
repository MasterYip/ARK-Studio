// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package chat is the HTTP side of the Assistant: chat (GET/POST /api/chat,
// /api/chat/status, the NDJSON /api/chat/stream), assistant dispatch, apply
// and extract, and the InfoHub browse/graph/unit/preview/import routes (the
// matching branches of arkstudio/server.py over internal/chat,
// internal/assistant and internal/infohub).  internal/server registers it.
package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/agentdocs"
	"arkstudio/go/internal/api"
	"arkstudio/go/internal/assistant"
	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/infohub"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

// UserChatStore persists one unified Assistant conversation per user across
// all projects (backed by *org.Manager in org.sqlite3; T-0415).
type UserChatStore interface {
	ChatHistory(ctx context.Context, user string, limit int) ([]*pyjson.Object, error)
	AddChat(ctx context.Context, user, role, content string, tools []any, meta *pyjson.Object) (*pyjson.Object, error)
	ImportLegacyChat(ctx context.Context, user string, legacy []*pyjson.Object) error
	ClearChat(ctx context.Context, user string) (int64, error)
}

// Handlers answers the Assistant routes for one server.
type Handlers struct {
	// Effective is App.effective_assistant() for the request's viewer.
	Effective func(c api.Ctx) (*pyjson.Object, error)
	// EffectivePublic is App.effective_assistant_public().
	EffectivePublic func(c api.Ctx) (*pyjson.Object, error)
	// AgentToken is the server's agent API token (chat tools call back).
	AgentToken func() string
	// LocalMode is a server without accounts: the local user's thread also
	// holds the pre-v10 rows with an empty user (store.ChatHistory legacy).
	LocalMode bool
	// Scope is the viewer's other projects for the Assistant's tools, at
	// their own access there (nil: the current project only). ctx is the
	// execution context (detached runCtx for streaming runs).
	Scope func(ctx context.Context, c api.Ctx, p *project.Project) *chat.Scope
	// Docs returns the server's loaded product documentation set (optional).
	Docs func() *agentdocs.Set
	// Sessions builds the authorized Agent Session bridge for one request (optional).
	// ctx is the execution context (detached runCtx for streaming runs).
	Sessions func(ctx context.Context, c api.Ctx, p *project.Project) chat.SessionBridge
	// Who builds the write-attribution resolver bound to ctx (optional; falls back to c.Who(p)).
	Who func(ctx context.Context, c api.Ctx, p *project.Project) store.Who
	// Runs tracks live /api/chat/stream executions for Detached execution, Stop & Steer (T-0397/T-0415).
	Runs *RunRegistry
	// UserChat stores each user's unified cross-project Assistant conversation (optional; falls back to p.Store).
	UserChat UserChatStore
}

func (h *Handlers) loadChatHistory(ctx context.Context, p *project.Project, who string, limit int) ([]*pyjson.Object, error) {
	if h.UserChat != nil {
		rows, err := h.UserChat.ChatHistory(ctx, who, limit)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 || p == nil || p.Store == nil {
			return rows, nil
		}
		return p.Store.ChatHistory(ctx, int64(limit), &who, h.LocalMode)
	}
	if p == nil || p.Store == nil {
		return nil, nil
	}
	return p.Store.ChatHistory(ctx, int64(limit), &who, h.LocalMode)
}

func (h *Handlers) appendChatMessage(ctx context.Context, p *project.Project, who, role, content string, tools []any, meta *pyjson.Object) (*pyjson.Object, error) {
	if h.UserChat != nil {
		if role == "user" && p != nil && p.Store != nil {
			if existing, err := h.UserChat.ChatHistory(ctx, who, 1); err == nil && len(existing) == 0 {
				if legacy, err := p.Store.ChatHistory(ctx, 0, &who, h.LocalMode); err == nil && len(legacy) > 0 {
					_ = h.UserChat.ImportLegacyChat(ctx, who, legacy)
				}
			}
		}
		return h.UserChat.AddChat(ctx, who, role, content, tools, meta)
	}
	return p.Store.AddChat(ctx, role, content, tools, meta, who)
}

// orDefault is `value or default`.
func orDefault(v any, def any) any {
	if pyjson.Truthy(v) {
		return v
	}
	return def
}

// chatErr maps the errors of chat.run_chat like the Python callers.
func chatErr(err error) error {
	var ce *assistcfg.Error
	var pe *chat.PyError
	switch {
	case errors.As(err, &ce):
		if ce.Type == "ValueError" {
			return &pyerr.ValueError{Message: ce.Message}
		}
		return &pyerr.InternalError{Message: ce.Message}
	case errors.As(err, &pe):
		if chat.IsValueError(pe) {
			return &pyerr.ValueError{Message: pe.Message}
		}
		return &pyerr.InternalError{Message: pe.Message}
	}
	return err
}

func (h *Handlers) chatGet(c api.Ctx, path string) error {
	if path == "/api/chat/status" {
		status, err := chat.HarnessStatus(nil)
		if err != nil {
			return chatErr(err)
		}
		c.OK(status)
		return nil
	}
	limit := api.QInt(c.Query(), "limit", 100, 1, 400)
	p, err := c.Require("read")
	if err != nil {
		return err
	}
	who := c.Actor()
	messages, err := h.loadChatHistory(c.Context(), p, who, int(limit))
	if err != nil {
		return err
	}
	list := make([]any, len(messages))
	for i, m := range messages {
		if content := m.Value("content"); pyjson.Truthy(content) {
			m.Set("content", chat.CleanMessage(pyjson.Str(content)))
		}
		list[i] = m
	}
	config, err := h.Effective(c)
	if err != nil {
		return err
	}
	harness, err := chat.HarnessStatus(config)
	if err != nil {
		return chatErr(err)
	}
	public, err := h.EffectivePublic(c)
	if err != nil {
		return err
	}
	summary, err := p.Summary()
	if err != nil {
		return err
	}
	resp := pyjson.NewObject("messages", list, "harness", harness, "assistant", public, "project", summary)
	if run := h.Runs.Active(who, ""); run != nil {
		if runSummary := run.Summary(); runSummary != nil {
			resp.Set("active_run", runSummary)
		}
	}
	c.OK(resp)
	return nil
}

// chatMessage is str(body.get("message") or "").strip() with its checks.
func chatMessage(body *pyjson.Object) (string, error) {
	msg, _, err := chatInput(body)
	return msg, err
}

// chatInput parses `message` and optional `attachments` (T-0406).
// Allows empty `message` when at least one valid attachment is supplied.
func chatInput(body *pyjson.Object) (string, []chat.Attachment, error) {
	atts, err := chat.ParseAttachments(body.Value("attachments"))
	if err != nil {
		return "", nil, api.Err(400, pyStr(err), "")
	}
	message := ""
	if v := body.Value("message"); pyjson.Truthy(v) {
		message = pyjson.Str(v)
	}
	message = pytext.Strip(message)
	if message == "" {
		if len(atts) > 0 {
			message = chat.DefaultAttachmentPrompt(atts)
		} else {
			return "", nil, api.Err(400, "message is required", "")
		}
	}
	if pytext.Len(message) > 8000 {
		return "", nil, api.Err(400, "message is too long", "")
	}
	return message, atts, nil
}

func (h *Handlers) chatEnv(runCtx context.Context, c api.Ctx, p *project.Project, body *pyjson.Object, config *pyjson.Object, baseURL string, who string) *chat.Env {
	if runCtx == nil {
		runCtx = c.RequestContext()
	}
	var hub *pyjson.Object
	if o, ok := body.Value("infohub").(*pyjson.Object); ok {
		hub = o
	}
	var scope *chat.Scope
	if h.Scope != nil {
		scope = h.Scope(runCtx, c, p)
	}
	var docs *agentdocs.Set
	if h.Docs != nil {
		docs = h.Docs()
	}
	var sess chat.SessionBridge
	if h.Sessions != nil {
		sess = h.Sessions(runCtx, c, p)
	}
	whoResolver := c.Who(p)
	if h.Who != nil {
		whoResolver = h.Who(runCtx, c, p)
	}
	return &chat.Env{Ctx: runCtx, Store: p.Store, ProjectID: p.ID(), ProjectName: p.Name(), ProjectPath: p.Path, Config: config,
		Infohub: hub, AgentToken: h.AgentToken(), BaseURL: baseURL, HistoryUser: &who, HistoryLegacy: h.LocalMode,
		HistoryLoader: func(ctx context.Context, limit int) ([]*pyjson.Object, error) {
			return h.loadChatHistory(ctx, p, who, limit)
		},
		Who: whoResolver, Scope: scope, Docs: docs, Sessions: sess}
}

// assistantMeta is the meta of the stored assistant reply.
func assistantMeta(result, config *pyjson.Object) (*pyjson.Object, error) {
	harness := result.Value("harness")
	if !pyjson.Truthy(harness) {
		status, err := chat.HarnessStatus(config)
		if err != nil {
			return nil, err
		}
		harness = status.Value("label")
	}
	sugg := result.Value("suggestions")
	if !pyjson.Truthy(sugg) {
		sugg = []any{}
	}
	reasoning := result.Value("reasoning")
	if !pyjson.Truthy(reasoning) {
		reasoning = ""
	}
	meta := pyjson.NewObject("harness", harness, "suggestions", sugg, "refresh", pyjson.Truthy(result.Value("refresh")),
		"reasoning", reasoning)
	if actions, ok := result.Value("ui_actions").([]any); ok && len(actions) > 0 {
		meta.Set("ui_actions", actions)
	}
	return meta, nil
}

func toolsOf(result *pyjson.Object) []any {
	if t, ok := result.Value("tools").([]any); ok && len(t) > 0 {
		return t
	}
	return nil
}

// chatSend is App.chat_send (POST /api/chat).
func (h *Handlers) chatSend(c api.Ctx, body *pyjson.Object) error {
	p, err := c.Require("write")
	if err != nil {
		return err
	}
	message, atts, err := chatInput(body)
	if err != nil {
		return err
	}
	config, err := h.Effective(c)
	if err != nil {
		return err
	}
	who := c.Actor()
	ephemeral := pyjson.Truthy(body.Value("ephemeral"))
	userMeta := pyjson.NewObject("source", "ui", "project_id", p.ID())
	if am := chat.AttachmentMeta(atts); len(am) > 0 {
		userMeta.Set("attachments", am)
	}
	var user *pyjson.Object
	if !ephemeral {
		user, err = h.appendChatMessage(c.Context(), p, who, "user", message, nil, userMeta)
		if err != nil {
			return err
		}
	}
	host := c.Header("Host")
	if host == "" {
		host = "127.0.0.1"
	}
	c.DetachFromRequestLimits()
	env := h.chatEnv(c.RequestContext(), c, p, body, config, "http://"+host, who)
	env.Attachments = atts
	env.Ephemeral = ephemeral
	result, err := env.Run(message)
	if err != nil {
		err = chatErr(err)
		var ve *pyerr.ValueError
		var se *store.Error
		if errors.As(err, &ve) {
			return api.Err(400, ve.Message, "")
		}
		if errors.As(err, &se) {
			return api.Err(400, se.Message, "")
		}
		return infohubErr(err, true)
	}
	meta, err := assistantMeta(result, config)
	if err != nil {
		return chatErr(err)
	}
	meta.Set("user", who).Set("project_id", p.ID())
	var assistantMsg *pyjson.Object
	if !ephemeral {
		saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(c.Context()), 15*time.Second)
		defer saveCancel()
		assistantMsg, err = h.appendChatMessage(saveCtx, p, who, "assistant", pyjson.Str(result.Value("message")), toolsOf(result), meta)
		if err != nil {
			return err
		}
	} else {
		assistantMsg = pyjson.NewObject("role", "assistant", "content", pyjson.Str(result.Value("message")), "tools", toolsOf(result), "meta", meta)
	}
	harness, err := chat.HarnessStatus(config)
	if err != nil {
		return chatErr(err)
	}
	c.OK(pyjson.NewObject("user", user, "assistant", assistantMsg, "refresh", pyjson.Truthy(result.Value("refresh")),
		"harness", harness))
	return nil
}

// pyStr is str(exc) of an error raised inside the chat stream generator.
func pyStr(err error) string {
	var ae *api.Error
	var se *store.Error
	var ve *pyerr.ValueError
	var ie *pyerr.InternalError
	var oe *org.Error
	var pe *chat.PyError
	var ce *assistcfg.Error
	var sq *infohub.SQLError
	switch {
	case errors.As(err, &ae):
		return ae.Message
	case errors.As(err, &se):
		return se.Message
	case errors.As(err, &ve):
		return ve.Message
	case errors.As(err, &ie):
		return ie.Message
	case errors.As(err, &oe):
		return oe.Message
	case errors.As(err, &pe):
		return pe.Message
	case errors.As(err, &ce):
		return ce.Message
	case errors.As(err, &sq):
		return sq.Message
	}
	return err.Error()
}

// streamPingInterval keeps reverse proxies (Cloudflare 100s idle timeout, nginx, etc.)
// from cutting /api/chat/stream during long reasoning or tool execution pauses.
var streamPingInterval = 15 * time.Second

func startNDJSONWriter(c api.Ctx) (writeLine func([]byte) bool, stopPing func()) {
	c.DetachFromRequestLimits()
	st := c.StartRawStream([][2]string{
		{"Content-Type", "application/x-ndjson; charset=utf-8"},
		{"Cache-Control", "no-store"},
		{"X-Accel-Buffering", "no"},
		{"X-Content-Type-Options", "nosniff"},
		{"Connection", "close"},
	})
	var writeMu sync.Mutex
	failed := false
	writeLine = func(line []byte) bool {
		writeMu.Lock()
		defer writeMu.Unlock()
		if failed {
			return false
		}
		st.SetWriteDeadline(time.Now().Add(30 * time.Second)) //nolint:errcheck
		if _, err := st.Write(append(line, '\n')); err != nil {
			failed = true
			return false
		}
		if st.Flush() != nil {
			failed = true
			return false
		}
		return true
	}
	stopCh := make(chan struct{})
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		if streamPingInterval <= 0 {
			return
		}
		ticker := time.NewTicker(streamPingInterval)
		defer ticker.Stop()
		pingPayload := pyjson.Dumps(pyjson.NewObject("type", "ping"))
		for {
			select {
			case <-stopCh:
				return
			case <-c.RequestContext().Done():
				return
			case <-ticker.C:
				if !writeLine(pingPayload) {
					return
				}
			}
		}
	}()
	stopPing = func() {
		close(stopCh)
		<-pingDone
	}
	return writeLine, stopPing
}

// streamRunToClient replays buffered events of run and streams live events until
// run finishes or the HTTP client disconnects (disconnecting NEVER cancels run).
func (h *Handlers) streamRunToClient(c api.Ctx, run *ActiveRun) error {
	replay, ch, unsub, closed := run.Subscribe()
	defer unsub()
	writeLine, stopPing := startNDJSONWriter(c)
	defer stopPing()
	for _, ev := range replay {
		if !writeLine(pyjson.Dumps(ev)) {
			return nil
		}
	}
	if closed || ch == nil {
		return nil
	}
	reqCtx := c.RequestContext()
	for {
		select {
		case <-reqCtx.Done():
			return nil
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if !writeLine(pyjson.Dumps(ev)) {
				return nil
			}
		}
	}
}

// Attach connects to the caller's in-flight detached Assistant run (GET /api/chat/stream).
func (h *Handlers) Attach(c api.Ctx) error {
	if _, err := c.Require("read"); err != nil {
		return err
	}
	streamID := c.Query().First("stream_id", "")
	run := h.Runs.Active(c.Actor(), streamID)
	if run == nil {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		writeLine(pyjson.Dumps(pyjson.NewObject("type", "idle")))
		return nil
	}
	return h.streamRunToClient(c, run)
}

// Stream is Handler._stream_chat + App.chat_stream (POST /api/chat/stream).
// Normal Assistant turns run detached from the HTTP request context so leaving
// the panel never cancels the model; ephemeral calls (AI Search) stay bound to
// the request context and never touch the user's unified session.
func (h *Handlers) Stream(c api.Ctx) error {
	body, err := c.ReadJSON()
	if err != nil {
		return err
	}
	host := c.Header("Host")
	baseURL := ""
	if host != "" {
		baseURL = "http://" + host
	}
	if pyjson.Truthy(body.Value("ephemeral")) {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		emit := func(event *pyjson.Object) { writeLine(pyjson.Dumps(event)) }
		if streamErr := h.chatEphemeralStream(c, body, baseURL, emit); streamErr != nil {
			writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(streamErr))))
		}
		return nil
	}
	p, err := c.Require("write")
	if err != nil {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(err))))
		return nil
	}
	message, atts, err := chatInput(body)
	if err != nil {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(err))))
		return nil
	}
	config, err := h.Effective(c)
	if err != nil {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(err))))
		return nil
	}
	who := c.Actor()
	userMeta := pyjson.NewObject("source", "ui", "stream", true, "project_id", p.ID())
	if am := chat.AttachmentMeta(atts); len(am) > 0 {
		userMeta.Set("attachments", am)
	}
	user, err := h.appendChatMessage(c.Context(), p, who, "user", message, nil, userMeta)
	if err != nil {
		writeLine, stopPing := startNDJSONWriter(c)
		defer stopPing()
		writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(err))))
		return nil
	}
	// Detach request limits BEFORE spawning the detached goroutine so c.ctx
	// is never mutated or canceled concurrently with background execution, and
	// bind Scope/Sessions/Who strictly to runCtx (never c.r.Context()).
	c.DetachFromRequestLimits()
	run, runCtx := h.Runs.StartDetached(p.ID(), who)
	env := h.chatEnv(runCtx, c, p, body, config, baseURL, who)
	env.Attachments = atts
	env.DrainSteer = run.DrainSteers
	env.HasSteer = run.HasSteer

	run.Publish(pyjson.NewObject("type", "user", "message", user))
	run.Publish(pyjson.NewObject("type", "stream_start", "stream_id", run.ID))

	go h.executeDetachedStream(run, env, p, config, who, user, message)
	return h.streamRunToClient(c, run)
}

func (h *Handlers) executeDetachedStream(run *ActiveRun, env *chat.Env, p *project.Project, config *pyjson.Object, who string, user *pyjson.Object, message string) {
	defer h.Runs.Finish(run)
	result, err := env.Stream(message, run.Publish)
	if err != nil {
		errMsg := pyStr(err)
		if mapped := chatErr(err); isValueOrStore(mapped) {
			errMsg = pyStr(mapped)
		}
		partial := result
		if partial == nil {
			partial = pyjson.NewObject()
		}
		errMeta, metaErr := assistantMeta(partial, config)
		if metaErr != nil || errMeta == nil {
			errMeta = pyjson.NewObject("harness", "", "suggestions", []any{}, "refresh", false, "reasoning", "")
		}
		errMeta.Set("stream", true).Set("project_id", p.ID()).Set("error", errMsg)
		answer := ""
		if v := partial.Value("message"); pyjson.Truthy(v) {
			answer = pyjson.Str(v)
		}
		errMeta.Set("reasoning", orEmptyStr(partial.Value("reasoning")))
		saveCtx, saveCancel := context.WithTimeout(context.Background(), 15*time.Second)
		assistantMsg, saveErr := h.appendChatMessage(saveCtx, p, who, "assistant", answer, toolsOf(partial), errMeta)
		saveCancel()
		ev := pyjson.NewObject("type", "error", "message", errMsg)
		if saveErr == nil && assistantMsg != nil {
			ev.Set("assistant", assistantMsg)
		}
		run.Publish(ev)
		return
	}
	meta, err := assistantMeta(result, config)
	if err != nil {
		run.Publish(pyjson.NewObject("type", "error", "message", pyStr(err)))
		return
	}
	meta.Set("stream", true).Set("project_id", p.ID())
	interrupted := pyjson.Truthy(result.Value("interrupted"))
	if interrupted {
		meta.Set("interrupted", true)
	}
	answer := ""
	if v := result.Value("message"); pyjson.Truthy(v) {
		answer = pyjson.Str(v)
	}
	meta.Set("reasoning", orEmptyStr(result.Value("reasoning")))
	saveCtx, saveCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer saveCancel()
	assistantMsg, err := h.appendChatMessage(saveCtx, p, who, "assistant", answer, toolsOf(result), meta)
	if err != nil {
		run.Publish(pyjson.NewObject("type", "error", "message", pyStr(err)))
		return
	}
	harness, err := chat.HarnessStatus(config)
	if err != nil {
		run.Publish(pyjson.NewObject("type", "error", "message", pyStr(err)))
		return
	}
	doneEv := pyjson.NewObject("type", "done", "user", user, "assistant", assistantMsg, "harness", harness,
		"refresh", pyjson.Truthy(result.Value("refresh")))
	if interrupted {
		doneEv.Set("interrupted", true)
	}
	run.Publish(doneEv)
}

func (h *Handlers) chatEphemeralStream(c api.Ctx, body *pyjson.Object, baseURL string, emit func(*pyjson.Object)) error {
	p, err := c.Require("read")
	if err != nil {
		return err
	}
	message, atts, err := chatInput(body)
	if err != nil {
		return err
	}
	config, err := h.Effective(c)
	if err != nil {
		return err
	}
	who := c.Actor()
	env := h.chatEnv(c.RequestContext(), c, p, body, config, baseURL, who)
	env.Attachments = atts
	env.Ephemeral = true
	result, err := env.Stream(message, emit)
	if err != nil {
		if mapped := chatErr(err); isValueOrStore(mapped) {
			emit(pyjson.NewObject("type", "error", "message", pyStr(mapped)))
			return nil
		}
		return err
	}
	meta, err := assistantMeta(result, config)
	if err != nil {
		return err
	}
	meta.Set("stream", true).Set("ephemeral", true).Set("reasoning", orEmptyStr(result.Value("reasoning")))
	answer := ""
	if v := result.Value("message"); pyjson.Truthy(v) {
		answer = pyjson.Str(v)
	}
	assistantMsg := pyjson.NewObject("role", "assistant", "content", answer, "tools", toolsOf(result), "meta", meta)
	harness, err := chat.HarnessStatus(config)
	if err != nil {
		return err
	}
	emit(pyjson.NewObject("type", "done", "assistant", assistantMsg, "harness", harness,
		"refresh", pyjson.Truthy(result.Value("refresh"))))
	return nil
}

// Stop cancels the caller's active /api/chat/stream turn (POST /api/chat/stop).
func (h *Handlers) Stop(c api.Ctx, body *pyjson.Object) error {
	if _, err := c.Require("write"); err != nil {
		return err
	}
	streamID := ""
	if body != nil {
		if v := body.Value("stream_id"); pyjson.Truthy(v) {
			streamID = pyjson.Str(v)
		}
	}
	stopped := h.Runs.Stop(c.Actor(), streamID)
	c.OK(pyjson.NewObject("ok", true, "stopped", stopped))
	return nil
}

// Steer injects a mid-turn follow-up message (with optional image/file attachments)
// into the caller's active /api/chat/stream turn (POST /api/chat/steer).
func (h *Handlers) Steer(c api.Ctx, body *pyjson.Object) error {
	p, err := c.Require("write")
	if err != nil {
		return err
	}
	message, atts, err := chatInput(body)
	if err != nil {
		return err
	}
	streamID := ""
	if body != nil {
		if v := body.Value("stream_id"); pyjson.Truthy(v) {
			streamID = pyjson.Str(v)
		}
	}
	who := c.Actor()
	run, ok := h.Runs.Steer(who, streamID, chat.SteerInput{Message: message, Attachments: atts})
	if !ok {
		c.OK(pyjson.NewObject("ok", true, "steered", false))
		return nil
	}
	steerMeta := pyjson.NewObject("source", "ui", "stream", true, "steer", true, "project_id", p.ID())
	if am := chat.AttachmentMeta(atts); len(am) > 0 {
		steerMeta.Set("attachments", am)
	}
	userMsg, err := h.appendChatMessage(c.Context(), p, who, "user", message, nil, steerMeta)
	if err != nil {
		return err
	}
	run.Publish(pyjson.NewObject("type", "steer_queued", "user", userMsg, "message", message, "stream_id", run.ID))
	c.OK(pyjson.NewObject("ok", true, "steered", true, "stream_id", run.ID, "user", userMsg))
	return nil
}

func orEmptyStr(v any) string {
	if pyjson.Truthy(v) {
		return pyjson.Str(v)
	}
	return ""
}

func isValueOrStore(err error) bool {
	var ve *pyerr.ValueError
	var se *store.Error
	return errors.As(err, &ve) || errors.As(err, &se)
}

func infohubErr(err error, post bool) error {
	var se *infohub.SQLError
	if !errors.As(err, &se) {
		return err
	}
	if post {
		return api.Err(500, "Database error: "+se.Message, "")
	}
	return &pyerr.InternalError{Message: se.Message}
}

// firstInfohubPath is Handler._first_infohub_path.
func firstInfohubPath() (string, error) {
	candidates := infohub.Candidates()
	if len(candidates) == 0 {
		return "", api.Err(400, "No InfoHub database found; set INFOHUB_DB or pass path", "")
	}
	return pyjson.Str(candidates[0].(*pyjson.Object).Value("path")), nil
}

func pyBoolQuery(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func infohubGet(c api.Ctx, path string) error {
	q := c.Query()
	sourcePath := q.First("path", "")
	if sourcePath == "" {
		var err error
		if sourcePath, err = firstInfohubPath(); err != nil {
			return err
		}
	}
	key := q.First("key", "")
	if _, ok := q["key"]; !ok {
		key = q.First("id", "")
	}
	if path == "/api/infohub/unit" && key == "" {
		return api.Err(400, "key is required", "")
	}
	src, err := infohub.Open(sourcePath)
	if err != nil {
		return err
	}
	defer src.Close()
	p, err := c.Require("read")
	if err != nil {
		return err
	}
	if path == "/api/infohub/unit" {
		unit, err := src.Unit(c.Context(), key, p.Store)
		if err == nil {
			c.OK(pyjson.NewObject("unit", unit))
		}
		return err
	}
	limitDef := int64(60)
	if path == "/api/infohub/graph" {
		limitDef = 160
	}
	f := infohub.Filter{
		Q: q.First("q", ""), Kind: q.First("kind", ""), Tags: q.First("tags", ""), Status: q.First("status", ""),
		Days: infohub.FloatArg(q.First("days", "0"), 0, 0, 36500), Mine: pyBoolQuery(q.First("mine", "0")),
		Roots: pyBoolQuery(q.First("roots", "0")), Order: q.First("order", "activity"),
		Limit: api.QInt(c.Query(), "limit", limitDef, 1, 1000),
	}
	var out *pyjson.Object
	if path == "/api/infohub/browse" {
		f.Offset = api.QInt(c.Query(), "offset", 0, 0, 100_000)
		out, err = src.Browse(c.Context(), p.Store, f)
	} else {
		out, err = src.Graph(c.Context(), p.Store, f, pyBoolQuery(q.First("connected", "1")), pyBoolQuery(q.First("context", "0")))
	}
	if err == nil {
		c.OK(out)
	}
	return err
}

// pathArg is Path(value) for a JSON value (str only).
func pathArg(v any) (string, error) {
	if s, ok := v.(string); ok {
		return s, nil
	}
	return "", &pyerr.InternalError{Message: "expected str, bytes or os.PathLike object, not " + pyerr.TypeName(v)}
}

func infohubPost(c api.Ctx, path string, body *pyjson.Object, actor string) error {
	p, err := c.Require("read")
	if err != nil {
		return err
	}
	if path == "/api/import/infohub" {
		sp, err := pathArg(orDefault(body.Value("path"), ""))
		if err != nil {
			return err
		}
		src, err := infohub.Open(sp)
		if err != nil {
			return err
		}
		defer src.Close()
		mode := orDefault(body.Value("mode"), "topics")
		switch mode.(type) {
		case []any, *pyjson.Object:
			return &pyerr.InternalError{Message: "unhashable type: '" + pyerr.TypeName(mode) + "'"}
		}
		m, _ := mode.(string) // other values are not "topics" or "all"
		out, err := src.ImportInto(c.Context(), p.Store, m, pyjson.Truthy(body.Value("update")), actor, c.Who(p))
		if err == nil {
			c.OK(out)
		}
		return err
	}
	raw := orDefault(body.Value("path"), nil)
	var sp string
	if raw == nil {
		if sp, err = firstInfohubPath(); err != nil {
			return err
		}
	} else if sp, err = pathArg(raw); err != nil {
		return err
	}
	src, err := infohub.Open(sp)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := src.ImportKey(c.Context(), p.Store, pyjson.Str(orDefault(body.Value("key"), "")), actor,
		pyjson.Truthy(body.Value("as_idea")), pyjson.Truthy(body.Value("copy")), c.Who(p))
	if err == nil {
		c.OK(out)
	}
	return err
}

// servicesPost answers the services POST routes (Handler.do_POST, after the
// JSON body was read).

// Get answers the chat, assistant and InfoHub GET routes (servicesGet).
func (h *Handlers) Get(c api.Ctx, path string) (bool, error) {
	switch path {
	case "/api/chat", "/api/chat/status":
		return true, h.chatGet(c, path)
	case "/api/assistant/dispatch":
		task := c.Query().First("task", "")
		if task == "" {
			return true, api.Err(400, "task is required", "")
		}
		p, err := c.Require("read")
		if err != nil {
			return true, err
		}
		out, err := assistant.Dispatch(c.Context(), p.Store, task)
		if err == nil {
			c.OK(out)
		}
		return true, err
	case "/api/infohub/candidates", "/api/import/infohub/sources":
		name := "candidates"
		if path == "/api/import/infohub/sources" {
			name = "sources"
		}
		c.OK(pyjson.NewObject(name, infohub.Candidates()))
		return true, nil
	case "/api/import/infohub/preview":
		src := c.Query().First("path", "")
		if src == "" {
			return true, api.Err(400, "path is required", "")
		}
		out, err := infohub.Preview(c.Context(), src)
		if err == nil {
			c.OK(out)
		}
		return true, infohubErr(err, false)
	case "/api/infohub/browse", "/api/infohub/graph", "/api/infohub/unit":
		return true, infohubErr(infohubGet(c, path), false)
	}
	return false, nil
}

// Post answers the chat, assistant and InfoHub POST routes (servicesPost).
func (h *Handlers) Post(c api.Ctx, path string, body *pyjson.Object, actor string) (bool, error) {
	switch path {
	case "/api/assistant/apply", "/api/assistant/extract":
		p, err := c.Require("read")
		if err != nil {
			return true, err
		}
		var out *pyjson.Object
		if path == "/api/assistant/apply" {
			out, err = assistant.Apply(c.Context(), p.Store, orDefault(body.Value("insight"), pyjson.NewObject()), actor)
		} else {
			out, err = assistant.Extract(c.Context(), p.Store, orDefault(body.Value("text"), ""), body.Value("source"),
				orDefault(body.Value("limit"), int64(24)), actor, c.Who(p))
		}
		if err == nil {
			c.OK(out)
		}
		return true, err
	case "/api/chat":
		return true, h.chatSend(c, body)
	case "/api/import/infohub", "/api/infohub/import":
		return true, infohubErr(infohubPost(c, path, body, actor), true)
	}
	return false, nil
}
