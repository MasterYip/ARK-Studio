// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// ARK first-run health check (Go only; Q-0005, D-0041, D-0042).
//
//   GET /api/setup/status
//   GET /api/agent/v1/setup/status
//   (?refresh=1 probes the agent CLIs again instead of using the cache)
//
// A read-only list of cheap checks on the machine ARK runs on, for Settings ›
// Admin › Server status and for the external agent that runs the "ARK & dependency
// config" prompt:
//
//   {ready, mode, platform, version, generated_at,
//    checks: [{id, label, ok, level, state, detail, fix, fix_by}],
//    not_ready: [ids of failing required and recommended checks]}
//
// level: "required" (ARK cannot run agents without it), "recommended" or
// "optional".  fix_by: "agent" (an agent on this machine can do it) or
// "person" (a sign-in, a setting in the app window, a choice).
//
// The checks describe the machine the server runs on, so they are for the
// people who run it: local mode (the desktop app or a loopback server
// without sign-in), an organization admin or owner, or the legacy server
// token.  Everyone else, project admins included, gets 403
// SETUP_STATUS_ADMIN, and the web app hides the card and the prompt.
// Nothing here
// returns a secret: key checks say only whether a key exists and on which
// layer; the proxy check says which variable is set, never its value.  The
// Assistant check resolves the caller's own settings; other people's are
// never read.

import (
	"context"
	"crypto/subtle"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
)

const (
	agentSetupStatusPath = "/api/agent/v1/setup/status"
	setupStatusPath      = "/api/setup/status"
)

var setupStatusGoOnly = []PortedRoute{
	{"goonly:exact:" + agentSetupStatusPath, "GET,HEAD"},
	{"goonly:exact:" + setupStatusPath, "GET,HEAD"},
}

// The agent CLIs listed even when they are not installed; other CLI
// providers appear once they are on PATH.
var setupMainCLIs = map[string]bool{"claude": true, "codex": true}

type setupCheck struct {
	ID, Label, Level, State, Detail, Fix, FixBy string
	OK                                          bool
}

func (s setupCheck) object() *pyjson.Object {
	return pyjson.NewObject("id", s.ID, "label", s.Label, "ok", s.OK, "level", s.Level, "state", s.State,
		"detail", s.Detail, "fix", s.Fix, "fix_by", s.FixBy)
}

// setupStatusGet answers both status routes.
func (c *reqCtx) setupStatusGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	// ?refresh=1 probes the agent CLIs again (after an install or sign-in);
	// task-agent read tokens get the cached catalog.
	refresh := c.query.First("refresh", "") == "1" && c.rejectTaskAgentReadToken("") == nil
	checks := c.setupCLIChecks(refresh)
	checks = append(checks, setupToolChecks()...)
	rel := c.app.appRelease.seen()
	checks = append(checks, c.setupNetworkCheck(rel), c.setupUpdateCheck(rel), c.setupAssistantCheck())
	if pc, ok := c.setupProjectCheck(p); ok {
		checks = append(checks, pc)
	}
	list := make([]any, 0, len(checks))
	notReady := []any{}
	ready := true
	for _, ch := range checks {
		list = append(list, ch.object())
		if !ch.OK && ch.Level != "optional" {
			notReady = append(notReady, ch.ID)
		}
		if !ch.OK && ch.Level == "required" {
			ready = false
		}
	}
	mode := "server"
	if c.app.Auth() == nil {
		mode = "local"
	}
	c.ok(pyjson.NewObject("ready", ready, "mode", mode, "platform", runtime.GOOS,
		"version", c.app.Cfg.ReleaseVersion, "generated_at", clock.WallUTCNow(),
		"checks", list, "not_ready", notReady))
	return nil
}

// requireServerOperator admits local mode, the legacy server token and
// organization admins and owners.
func (c *reqCtx) requireServerOperator() error {
	if c.app.Auth() == nil {
		return nil
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return apiErr(403, "The ARK server check is not available on a paired device.", "SETUP_STATUS_ADMIN")
	}
	if bearer := c.agentToken(); c.token == nil && bearer != "" &&
		subtle.ConstantTimeCompare([]byte(bearer), []byte(c.app.AgentToken())) == 1 {
		return nil
	}
	user := c.actor()
	if user == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	if err := c.app.Org.RequireOrgAdmin(c.ctx, user); err != nil {
		var oe *org.Error
		if errors.As(err, &oe) {
			return apiErr(403, "The ARK server check is for organization admins and owners.", "SETUP_STATUS_ADMIN")
		}
		return err
	}
	return nil
}

// setupCLIChecks: one summary check (at least one agent CLI installed and
// signed in) and one per agent CLI, from the provider catalog.
func (c *reqCtx) setupCLIChecks(refresh bool) []setupCheck {
	var snap *pyjson.Object
	if refresh {
		snap = c.app.Providers.Refresh()
	} else {
		snap = c.app.Providers.Snapshot(false)
	}
	items, _ := snap.Value("providers").([]any)
	var per []setupCheck
	var states []string
	readyAny, installedAny := false, false
	for _, x := range items {
		item, ok := x.(*pyjson.Object)
		if !ok || pyjson.Str(item.Value("kind")) != "cli" {
			continue
		}
		id, label := pyjson.Str(item.Value("id")), pyjson.Str(item.Value("label"))
		status := pyjson.Str(item.Value("status"))
		if status == "missing" && !setupMainCLIs[id] {
			continue
		}
		installedAny = installedAny || status != "missing"
		readyAny = readyAny || status == "ready"
		ch := setupCheck{ID: "cli." + id, Label: label, Level: "optional", State: status, FixBy: "agent",
			OK: status == "ready"}
		if health, ok := item.Value("health").(*pyjson.Object); ok {
			ch.Detail = pyjson.Str(health.Value("detail"))
		}
		if v := pyjson.Str(item.Value("version")); v != "" && status != "missing" {
			ch.Detail = strings.TrimSpace(ch.Detail + " Version " + v + ".")
		}
		cmd := setupCommandName(pyjson.Str(item.Value("command")))
		switch status {
		case "missing":
			ch.Fix = "Install " + label + " (its official install guide) so that `" + cmd +
				"` is on the PATH of the ARK server process, then sign in."
		case "unauthenticated":
			ch.Fix, ch.FixBy = "Sign in: run `"+cmd+"` once in a terminal on this machine and follow its login.", "person"
		case "unknown":
			ch.Fix = "Run a short prompt with `" + cmd + "` to confirm the sign-in works."
		}
		per = append(per, ch)
		states = append(states, label+": "+status)
	}
	sum := setupCheck{ID: "agent_cli", Label: "Agent CLI", Level: "required", OK: readyAny, FixBy: "agent",
		Detail: strings.Join(states, ", ")}
	switch {
	case readyAny:
		sum.State = "ready"
	case installedAny:
		sum.State, sum.FixBy = "unauthenticated", "person"
		sum.Fix = "Sign in to one installed agent CLI (Claude Code or Codex) on this machine."
	default:
		sum.State = "missing"
		sum.Fix = "Install Claude Code or Codex on this machine and sign in."
	}
	return append([]setupCheck{sum}, per...)
}

// setupCommandName is a provider command without its folder and .exe
// ("C:/x/codex.exe" -> "codex").
func setupCommandName(command string) string {
	if command == "" {
		return ""
	}
	base := filepath.Base(strings.ReplaceAll(command, "\\", "/"))
	return strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".cmd")
}

type setupTool struct {
	id, program, level, why string
}

var setupTools = []setupTool{
	{"git", "git", "recommended", "worktrees, branches and project repositories"},
	{"node", "node", "recommended", "agent CLIs installed with npm"},
	{"ssh", "ssh", "optional", "GPU servers and remote folders"},
	{"rg", "rg", "optional", "fast search for agents"},
	{"ffmpeg", "ffmpeg", "optional", "video renders and thumbnails"},
}

// setupToolChecks: the programs ARK and its agents use, found on PATH.
func setupToolChecks() []setupCheck {
	out := make([]setupCheck, 0, len(setupTools))
	for _, tool := range setupTools {
		ch := setupCheck{ID: "tool." + tool.id, Label: tool.program, Level: tool.level, FixBy: "agent"}
		if _, err := exec.LookPath(tool.program); err == nil {
			ch.OK, ch.State, ch.Detail = true, "found", tool.program+" is on PATH."
		} else {
			ch.State = "missing"
			ch.Detail = tool.program + " was not found on PATH; used for " + tool.why + "."
			ch.Fix = "Install " + tool.program + " with the system package manager and make sure it is on the PATH of the ARK server process."
		}
		out = append(out, ch)
	}
	return out
}

// setupProxyVar is the first proxy variable set for this process (its name only).
func setupProxyVar() string {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "HTTP_PROXY", "http_proxy"} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return name
		}
	}
	return ""
}

// setupNetworkCheck: whether ARK reached GitHub's release API (the update
// and app-download lookup, cached for an hour), and which proxy variable it
// uses.  The check never waits for the network: a missing or stale answer
// starts a lookup in the background and the next request shows its result.
func (c *reqCtx) setupNetworkCheck(rel releaseSeen) setupCheck {
	ch := setupCheck{ID: "network", Label: "Network", Level: "recommended", FixBy: "person"}
	proxy := "no proxy variable is set"
	if v := setupProxyVar(); v != "" {
		proxy = "proxy from " + v
	}
	switch {
	case !rel.known:
		ch.OK, ch.State, ch.Detail = true, "unknown", "Not checked yet ("+proxy+")."
	case rel.reached:
		ch.OK, ch.State, ch.Detail = true, "ok", "GitHub reachable ("+proxy+")."
	default:
		ch.State, ch.Detail = "unreachable", "GitHub could not be reached ("+proxy+")."
		ch.Fix = "Set a proxy: in the desktop app, Settings › Proxy in the app window; on a server, HTTPS_PROXY and NO_PROXY in the service environment, then restart ARK."
	}
	return ch
}

// releaseSeen is what the release resolver knows right now.
type releaseSeen struct {
	version        string
	known, reached bool
}

// seen returns the cached lookup without waiting for one in progress, and
// starts a background lookup when there is no fresh answer.
func (r *releaseResolver) seen() releaseSeen {
	if !r.mu.TryLock() {
		return releaseSeen{} // a lookup is running
	}
	var out releaseSeen
	if r.good != nil {
		out.version = r.good.Version
	}
	switch {
	case !r.failedAt.IsZero() && (r.good == nil || r.failedAt.After(r.goodAt)):
		out.known = true
	case r.good != nil:
		out.known, out.reached = true, true
	}
	stale := r.good == nil || time.Since(r.goodAt) >= releaseTTL
	r.mu.Unlock()
	if stale {
		go r.resolve(context.Background())
	}
	return out
}

// setupUpdateCheck compares this build with the latest release.
func (c *reqCtx) setupUpdateCheck(rel releaseSeen) setupCheck {
	ch := setupCheck{ID: "updates", Label: "Updates", Level: "recommended", FixBy: "person", OK: true}
	current := strings.TrimPrefix(c.app.Cfg.ReleaseVersion, "v")
	latest := strings.TrimPrefix(rel.version, "v")
	switch {
	case current == "":
		ch.State, ch.Detail = "dev", "Development build."
	case latest == "":
		ch.State, ch.Detail = "unknown", "ARK "+current+"; the latest release is not known yet."
	case versionLess(current, latest):
		ch.OK, ch.State = false, "available"
		ch.Detail = "ARK " + current + " is running; " + latest + " is available."
		ch.Fix = "Desktop app: Settings › About › Update and restart. Server: install the new release and restart the service."
	default:
		ch.State, ch.Detail = "current", "ARK "+current+" is the latest release."
	}
	return ch
}

// versionLess compares dotted numeric versions ("2.1.9" < "2.1.10");
// pre-release suffixes are ignored.
func versionLess(a, b string) bool {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func versionParts(v string) []int {
	v, _, _ = strings.Cut(v, "-")
	var out []int
	for _, s := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(s)
		out = append(out, n)
	}
	return out
}

// setupAssistantCheck: whether the caller's Assistant has a key, and from
// which layer (personal, project or global); never the key.
func (c *reqCtx) setupAssistantCheck() setupCheck {
	ch := setupCheck{ID: "assistant_key", Label: "Assistant key", Level: "optional", FixBy: "person"}
	resolved, err := c.effectiveAssistant()
	if err != nil {
		ch.State, ch.Detail = "unknown", "The Assistant settings could not be read."
		return ch
	}
	if pyjson.Truthy(resolved.Value("api_key")) {
		source := "global"
		if s, ok := resolved.Value("sources").(*pyjson.Object); ok && pyjson.Str(s.Value("api_key")) != "" {
			source = pyjson.Str(s.Value("api_key"))
		}
		ch.OK, ch.State, ch.Detail = true, "set", "A key is set ("+source+" settings)."
		return ch
	}
	ch.State, ch.Detail = "missing", "No Assistant key; the built-in Assistant and scheduled tasks need one."
	ch.Fix = "Settings › Personal › My coding agents › My Assistant: paste an API key (the person does this; never put a key in a prompt or file)."
	return ch
}

// setupProjectCheck: whether this project's setup is confirmed (the
// "Set up this project" prompt).  Skipped when there is no project.
func (c *reqCtx) setupProjectCheck(p *project.Project) (setupCheck, bool) {
	if p == nil {
		return setupCheck{}, false
	}
	ch := setupCheck{ID: "project_setup", Label: "Project setup", Level: "recommended", FixBy: "agent"}
	v, err := c.setupViewer(p, nil, true)
	if err != nil {
		return ch, false
	}
	data, err := c.setupPayloadFor(p, v, false)
	if err != nil {
		return ch, false
	}
	state := "unset"
	if layers, ok := data.Value("layers").(*pyjson.Object); ok {
		if pl, ok := layers.Value("project").(*pyjson.Object); ok && pyjson.Str(pl.Value("state")) != "" {
			state = pyjson.Str(pl.Value("state"))
		}
	} else if s := pyjson.Str(data.Value("state")); s != "" {
		state = s
	}
	ch.State = state
	switch state {
	case "confirmed", "verified":
		ch.OK, ch.Detail = true, "The project setup is "+state+"."
	case "proposed":
		ch.FixBy, ch.Detail = "person", "A proposed setup waits for confirmation."
		ch.Fix = "Confirm it in ARK: Home › Review changes."
	default:
		ch.Detail = "The project setup is not confirmed (" + state + ")."
		ch.Fix = "Run the \"Set up this project\" prompt from Home › Connect your agent."
	}
	return ch, true
}
