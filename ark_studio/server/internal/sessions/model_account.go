// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Model accounts (D-0064, internal/modelaccounts): the account a session
// runs with (every harness with accounts: Codex, Claude Code, Gemini CLI,
// OpenCode, Cursor, DSH).  The launch request names one
// (body.model_account: an account id, "" = the member's personal default,
// else the project's, AccountServer = the server's own setup, which a sign-in
// harness maps to its account entry); the session keeps it
// for every later turn (meta.model_account, model_account_label), so a
// resumed or forked conversation finds its history in the same Codex home.
// Each process start resolves the account again, so a revoked permission,
// a removed account or a missing key stops the next turn with a clear
// message.
//
// The account adds environment (CODEX_HOME / CLAUDE_CONFIG_DIR /
// GEMINI_CLI_HOME / XDG_DATA_HOME, or the key variable and base URL) and,
// for a Codex API-key account, the provider settings as `-c` arguments
// after `codex exec`.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
)

// AccountServer in body.model_account: the server's own setup, not the
// project's default account.
const AccountServer = "server"

// accountPlatform reports a platform that can have model accounts.
func accountPlatform(platform string) bool {
	return modelaccounts.Supports(platform)
}

// isolatedActor reports whether actor's sessions run under their own Linux
// account (errors are left to the spawn, which refuses the launch).
func isolatedActor(h *Hooks, actor string) bool {
	if h == nil || h.LinuxAccount == nil {
		return false
	}
	account, err := h.LinuxAccount(actor)
	return err == nil && strings.TrimSpace(account) != ""
}

// overrideProjectEnabled reports whether project settings allow this platform.
func overrideProjectEnabled(override *pyjson.Object) bool {
	if v, ok := override.Get("project_enabled"); ok && v != nil {
		return pyjson.Truthy(v)
	}
	if v, ok := override.Get("enabled"); ok && v == false && pyjson.Str(override.Value("disabled_by")) == "project" {
		return false
	}
	return true
}

// overridePersonalDisabled reports whether personal settings explicitly switched off this platform.
func overridePersonalDisabled(override *pyjson.Object) bool {
	if v, ok := override.Get("personal_disabled"); ok && v != nil {
		return pyjson.Truthy(v)
	}
	if v, ok := override.Get("enabled"); ok && v == false && pyjson.Str(override.Value("disabled_by")) != "project" {
		return true
	}
	return false
}

// startAccount resolves the account of a new session ("" id: none).
func (m *Manager) startAccount(h *Hooks, actor, platform, requested string) (*modelaccounts.Launch, error) {
	requested = strings.TrimSpace(requested)
	override := objOr(AgentOverrides(h, actor).Value(platform))
	if overridePersonalDisabled(override) {
		return nil, serr("this agent is disabled in your personal settings", 403, "AGENT_DISABLED_PERSONAL")
	}
	if !overrideProjectEnabled(override) {
		if !accountPlatform(platform) {
			return nil, serr("this agent is disabled in project settings", 403, "AGENT_DISABLED_PROJECT")
		}
		if h == nil || h.ModelAccount == nil || requested == "" || requested == AccountServer {
			return nil, serr("this agent is disabled in project settings; choose one of your personal model accounts to start a session", 403, "MODEL_ACCOUNT_PERSONAL_REQUIRED")
		}
		l, err := h.ModelAccount(actor, platform, requested, isolatedActor(h, actor))
		if err != nil {
			return nil, accountError(err)
		}
		if l == nil || l.Scope != modelaccounts.ScopePersonal {
			return nil, serr("this agent is disabled in project settings; only your personal model accounts may be used", 403, "MODEL_ACCOUNT_PERSONAL_REQUIRED")
		}
		return l, nil
	}
	if !accountPlatform(platform) {
		if requested != "" && requested != AccountServer {
			return nil, serr("this agent has no model accounts", 400, "MODEL_ACCOUNT_PLATFORM")
		}
		return nil, nil
	}
	if h == nil || h.ModelAccount == nil {
		if requested != "" && requested != AccountServer {
			return nil, serr("model accounts are not available on this server", 400, "MODEL_ACCOUNT_UNAVAILABLE")
		}
		return nil, nil
	}
	id := requested
	if id == "" && h.ModelAccountDefault != nil {
		id = h.ModelAccountDefault(actor, platform)
	}
	if id == "" && h.ModelAccountPick != nil {
		id = h.ModelAccountPick(actor, platform)
	}
	if id == "" || id == AccountServer {
		// No personal or project default (D-0390): a sign-in harness does not
		// fall back to the server's own sign-in; asking for it by name means
		// its account entry.
		if h.ModelAccountFallback != nil {
			next, err := h.ModelAccountFallback(actor, platform, id == AccountServer)
			if err != nil {
				return nil, accountError(err)
			}
			id = next
		} else {
			id = ""
		}
		if id == "" {
			return serverLaunch(h, platform), nil
		}
	}
	l, err := h.ModelAccount(actor, platform, id, isolatedActor(h, actor))
	if err != nil {
		return nil, accountError(err)
	}
	return l, nil
}

// spawnAccount resolves the session's account for a process start.
func (m *Manager) spawnAccount(h *Hooks, s *Session, actor, platform string) (*modelaccounts.Launch, error) {
	override := objOr(AgentOverrides(h, actor).Value(platform))
	if overridePersonalDisabled(override) {
		return nil, serr("this agent is disabled in your personal settings", 403, "AGENT_DISABLED_PERSONAL")
	}
	m.mu.Lock()
	id := strOr(s.Meta.Value("model_account"))
	m.mu.Unlock()
	projectEnabled := overrideProjectEnabled(override)
	if !projectEnabled && !accountPlatform(platform) {
		return nil, serr("this agent is disabled in project settings", 403, "AGENT_DISABLED_PROJECT")
	}
	if id == "" {
		if !projectEnabled {
			return nil, serr("this agent is disabled in project settings; choose one of your personal model accounts to continue this session", 403, "MODEL_ACCOUNT_PERSONAL_REQUIRED")
		}
		return serverLaunch(h, platform), nil
	}
	if h == nil || h.ModelAccount == nil {
		return nil, serr("model accounts are not available on this server", 409, "MODEL_ACCOUNT_UNAVAILABLE")
	}
	l, err := h.ModelAccount(actor, platform, id, false) // isolation is checked once the Linux account is known
	if err != nil {
		return nil, err
	}
	if !projectEnabled && (l == nil || l.Scope != modelaccounts.ScopePersonal) {
		return nil, serr("this agent is disabled in project settings; only your personal model accounts may be used", 403, "MODEL_ACCOUNT_PERSONAL_REQUIRED")
	}
	return l, nil
}

// serverLaunch is what the server's own setup of platform adds (its
// proxy); nil when nothing.
func serverLaunch(h *Hooks, platform string) *modelaccounts.Launch {
	if h == nil || h.ModelAccountServer == nil || !accountPlatform(platform) {
		return nil
	}
	return h.ModelAccountServer(platform)
}

// accountError is a session error for an account refusal.
func accountError(err error) *Error {
	var me *modelaccounts.Error
	if errors.As(err, &me) {
		return serr(me.Message, me.Status, me.Code)
	}
	var se *Error
	if errors.As(err, &se) {
		return se
	}
	return serr(err.Error(), 409, "MODEL_ACCOUNT_UNAVAILABLE")
}

func envKey(k string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(k)
	}
	return k
}

// withAccountEnv removes the account's Unset keys from env (except keys
// explicitly preserved, e.g. a user's personal API keys during fallback), then
// sets its variables.
func withAccountEnv(env []string, l *modelaccounts.Launch) []string {
	if l == nil {
		return env
	}
	preserve := map[string]bool{}
	for _, k := range l.PreserveKeys {
		preserve[envKey(k)] = true
	}
	drop := map[string]bool{}
	for _, k := range l.Unset {
		ek := envKey(k)
		if !preserve[ek] {
			drop[ek] = true
		}
	}
	for _, kv := range l.Env {
		drop[envKey(kv[0])] = true
	}
	out := make([]string, 0, len(env)+len(l.Env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[envKey(k)] {
			out = append(out, kv)
		}
	}
	for _, kv := range l.Env {
		out = append(out, kv[0]+"="+kv[1])
	}
	return out
}

// withPersonalPreserved returns l (shallow-copied when modified) with the
// user's personal secret env keys added to PreserveKeys whenever the account is
// a fallback (not explicitly chosen on the session) or is itself personal, so
// withAccountEnv never silently wipes a user's personal API key.
func (m *Manager) withPersonalPreserved(h *Hooks, s *Session, actor, platform string, l *modelaccounts.Launch) *modelaccounts.Launch {
	if l == nil {
		return nil
	}
	m.mu.Lock()
	explicit := s != nil && pyjson.Truthy(s.Meta.Value("model_account_explicit"))
	m.mu.Unlock()
	if explicit && l.Scope != modelaccounts.ScopePersonal {
		return l
	}
	override := objOr(AgentOverrides(h, actor).Value(platform))
	raw, _ := override.Value("personal_env_keys").([]any)
	if len(raw) == 0 {
		return l
	}
	cp := *l
	cp.PreserveKeys = append([]string(nil), l.PreserveKeys...)
	for _, item := range raw {
		if k, ok := item.(string); ok && strings.TrimSpace(k) != "" {
			cp.PreserveKeys = append(cp.PreserveKeys, strings.TrimSpace(k))
		}
	}
	return &cp
}

// withAccountArgs puts a Codex account's arguments after `exec`.
func withAccountArgs(argv []string, platform string, l *modelaccounts.Launch) []string {
	if l == nil || len(l.Args) == 0 || platform != modelaccounts.HarnessCodex {
		return argv
	}
	at := 1
	if i := indexOf(argv, "exec"); i >= 0 {
		at = i + 1
	}
	if at > len(argv) {
		at = len(argv)
	}
	return insertAt(append([]string(nil), argv...), at, l.Args...)
}

// accountAgentFlag is agentFlag with the named agents of the account's own
// folder (a subscription account's Codex profiles or Claude agents).
func (m *Manager) accountAgentFlag(h *Hooks, platform, agent string, l *modelaccounts.Launch) []string {
	if l == nil || l.ConfigDir == "" || (platform != modelaccounts.HarnessCodex && platform != modelaccounts.HarnessClaude) {
		return m.agentFlag(h, platform, agent)
	}
	return providers.AgentFlagIn(platform, agent, l.ConfigDir, hooksProjectPath(h))
}

// accountOptionsPublic adds the launch dialog's account choice to a preset.
func accountOptionsPublic(h *Hooks, actor, platform string, item *pyjson.Object) bool {
	return accountOptionsPublicFor(h, actor, platform, item, true)
}

// accountOptionsPublicFor adds the launch dialog's account choice to a preset and
// reports whether the actor has at least one ready personal model account for platform.
func accountOptionsPublicFor(h *Hooks, actor, platform string, item *pyjson.Object, projectEnabled bool) bool {
	if h == nil || h.ModelAccountOptions == nil || !accountPlatform(platform) {
		return false
	}
	options, def := h.ModelAccountOptions(actor, platform)
	if options == nil {
		options = []any{}
	}
	personalOpts := []any{}
	firstReadyPersonal := ""
	readyPersonal := map[string]bool{}
	for _, raw := range options {
		opt, ok := raw.(*pyjson.Object)
		if !ok || pyjson.Str(opt.Value("scope")) != modelaccounts.ScopePersonal {
			continue
		}
		personalOpts = append(personalOpts, opt)
		if pyjson.Truthy(opt.Value("ready")) {
			id := pyjson.Str(opt.Value("id"))
			readyPersonal[id] = true
			if firstReadyPersonal == "" {
				firstReadyPersonal = id
			}
		}
	}
	serverAllowed := true
	if !projectEnabled {
		options = personalOpts
		serverAllowed = false
		if !readyPersonal[def] {
			def = firstReadyPersonal
		}
	} else if h.ModelAccountFallback != nil {
		next, err := h.ModelAccountFallback(actor, platform, false)
		serverAllowed = err == nil && next == ""
	}
	item.Set("account_options", options).Set("default_account", def).Set("account_server_allowed", serverAllowed)
	return firstReadyPersonal != ""
}

// ---------------------------------------------------------------- quota

// quotaExhaustedLocked reports a session whose last error says its account
// ran out of usage (caller holds m.mu).
func quotaExhaustedLocked(meta *pyjson.Object, status string) bool {
	texts := []string{}
	if te, ok := meta.Value("turn_end").(*pyjson.Object); ok && strOr(te.Value("outcome")) == "error" {
		texts = append(texts, strOr(te.Value("reason")))
	}
	if status == "errored" || status == "failed" {
		texts = append(texts, strOr(meta.Value("error")))
	}
	for _, t := range texts {
		if modelaccounts.QuotaExhausted(t) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- usage

// AccountUsage is the token use of one model account's sessions, and the
// newest usage-limit snapshot their CLI reported (providers/ratelimits.go;
// nil when none).  Problem: the newest session ended with an error that
// says the account cannot be used (modelaccounts.ProblemOf).
type AccountUsage struct {
	Sessions, RecentSessions         int // RecentSessions: active in the last 7 days
	InputTokens, OutputTokens, Total int64
	DailyTokens, MonthlyTokens       int64
	LastUsed                         string
	RateLimits                       *pyjson.Object
	Problem                          *modelaccounts.Problem
}

// ServerUsageKey is the AccountUsage key of the sessions that ran with the
// server's own setup of a platform.
func ServerUsageKey(platform string) string { return "server:" + platform }

// sessionProblemLocked is the account problem in a session's error
// (caller holds m.mu).
func sessionProblemLocked(meta *pyjson.Object) *modelaccounts.Problem {
	texts := []string{strOr(meta.Value("error"))}
	if te, ok := meta.Value("turn_end").(*pyjson.Object); ok && strOr(te.Value("outcome")) == "error" {
		texts = append(texts, strOr(te.Value("reason")))
	}
	for _, t := range texts {
		if p := modelaccounts.ProblemOf(t, "session"); p != nil {
			return p
		}
	}
	return nil
}

type usageMemo struct {
	size   int64
	usage  *pyjson.Object
	limits *pyjson.Object
}

var usageCache = struct {
	sync.Mutex
	m map[string]usageMemo
}{m: map[string]usageMemo{}}

// reportedUsage sums the usage the agent reported in a session's stdout
// log: Claude Code `result` events of the main conversation and Codex
// `turn.completed` events; and the last usage-limit snapshot in it.  Kept
// per log size, so an unchanged log is read once.
func reportedUsage(s *Session) (*pyjson.Object, *pyjson.Object) {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return pyjson.NewObject(), nil
	}
	usageCache.Lock()
	memo, ok := usageCache.m[s.ID]
	usageCache.Unlock()
	if ok && memo.size == fi.Size() {
		return memo.usage, memo.limits
	}
	s.logMu.Lock()
	raw, err := os.ReadFile(path)
	s.logMu.Unlock()
	if err != nil {
		return pyjson.NewObject(), nil
	}
	total := pyjson.NewObject()
	var limits *pyjson.Object
	text := strings.ReplaceAll(pyurl.DecodeReplace(raw), "\r\n", "\n")
	for _, row := range pytext.SplitLines(text, false) {
		hasLimits := strings.Contains(row, "rate_limit")
		if !hasLimits && !strings.Contains(row, "usage") && !strings.Contains(row, "step_finish") && !strings.Contains(row, "stats") {
			continue
		}
		entry, ok := parseObject(row)
		if !ok {
			continue
		}
		obj, ok := jsonLineObject(strOr(entry.Value("line")))
		if !ok {
			continue
		}
		if hasLimits {
			if rl := providers.RateLimitsFromEvent(obj, strOr(entry.Value("t"))); rl != nil {
				limits = providers.MergeRateLimits(limits, rl)
			}
		}
		var n *pyjson.Object
		switch strOr(obj.Value("type")) {
		case "result":
			if pyjson.Truthy(obj.Value("parent_tool_use_id")) {
				continue
			}
			if stats, ok := obj.Value("stats").(*pyjson.Object); ok && stats != nil && !obj.Has("usage") {
				n = geminiUsage(stats)
			} else {
				n = usageNumbers(obj)
			}
		case "turn.completed":
			n = usageNumbers(obj)
		case "step_finish":
			if obj.Has("sessionID") {
				if part, ok := obj.Value("part").(*pyjson.Object); ok {
					n = opencodeUsage(part)
				}
			}
		default:
			continue
		}
		if n == nil {
			continue
		}
		for _, k := range n.Keys() {
			prev, _ := total.Value(k).(int64)
			v, _ := n.Value(k).(int64)
			total.Set(k, prev+v)
		}
	}
	usageCache.Lock()
	usageCache.m[s.ID] = usageMemo{size: fi.Size(), usage: total, limits: limits}
	usageCache.Unlock()
	return total, limits
}

// AccountUsage sums the reported token use per model account id.
func (m *Manager) AccountUsage() map[string]*AccountUsage {
	out := map[string]*AccountUsage{}
	now := modelaccounts.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, s := range m.all() {
		if s == nil {
			continue
		}
		m.mu.Lock()
		id := strOr(s.Meta.Value("model_account"))
		last := strOr(s.Meta.Value("last_activity_at"))
		platform := strOr(s.Meta.Value("platform"))
		problem := sessionProblemLocked(s.Meta)
		m.mu.Unlock()
		if id == "" {
			// The server's own setup.
			if !accountPlatform(platform) {
				continue
			}
			id = ServerUsageKey(platform)
		}
		u := out[id]
		if u == nil {
			u = &AccountUsage{}
			out[id] = u
		}
		u.Sessions++
		lastT, hasLast := parseTokenTime(last)
		if hasLast && now.Sub(lastT) < 7*24*time.Hour {
			u.RecentSessions++
		}
		if last >= u.LastUsed {
			u.LastUsed, u.Problem = last, withAt(problem, last)
		}
		n, limits := reportedUsage(s)
		if limits != nil {
			u.RateLimits = providers.MergeRateLimits(u.RateLimits, limits)
		}
		in, _ := n.Value("input_tokens").(int64)
		o, _ := n.Value("output_tokens").(int64)
		t, _ := n.Value("total_tokens").(int64)
		if t == 0 {
			t = in + o
		}
		var subTok int64
		if cu := m.cachedUsage(s.ID); cu != nil {
			subTok, _ = pyIntValue(cu.Value("subagent_tokens"))
		}
		if subTok == 0 {
			m.mu.Lock()
			if mu, ok := s.Meta.Value("usage").(*pyjson.Object); ok && mu != nil {
				subTok, _ = pyIntValue(mu.Value("subagent_tokens"))
			}
			m.mu.Unlock()
		}
		if subTok > 0 {
			subIn := (subTok * 3) / 4
			subOut := subTok - subIn
			in += subIn
			o += subOut
			t += subTok
		}
		u.InputTokens += in
		u.OutputTokens += o
		u.Total += t
		if !hasLast || !lastT.Before(monthStart) {
			if mb := m.SessionTokenBuckets(s.ID, monthStart, 32*24*time.Hour, 1); len(mb) == 1 {
				u.MonthlyTokens += mb[0].Total
			}
		}
		if !hasLast || !lastT.Before(dayStart) {
			if db := m.SessionTokenBuckets(s.ID, dayStart, 24*time.Hour, 1); len(db) == 1 {
				u.DailyTokens += db[0].Total
			}
		}
	}
	return out
}

func withAt(p *modelaccounts.Problem, at string) *modelaccounts.Problem {
	if p != nil {
		p.At = at
	}
	return p
}
