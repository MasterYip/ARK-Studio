// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package modelaccounts holds the model accounts of a server (D-0064): more
// than one account per agent CLI on one machine, chosen per session.
//
// An account is a harness (harness.go: codex, claude, gemini, opencode,
// cursor, dsh) and a way in:
//
//	subscription  a ChatGPT, Claude, Google or OpenCode sign-in.  ARK gives
//	              the account its own configuration folder, <private
//	              dir>/model-accounts/<id> (0700, owned by the server's
//	              account), used as CODEX_HOME, CLAUDE_CONFIG_DIR,
//	              GEMINI_CLI_HOME or XDG_DATA_HOME; the sign-in is done once
//	              in a login terminal and stays in that folder.
//	api_key       the NAME of an environment variable of the server that
//	              holds the key, and an optional base_url (an OpenAI-,
//	              Anthropic- or Gemini-compatible relay).  The value is read
//	              from the server's environment at launch; it is never
//	              stored by ARK and never returned by the API.
//
// Every account may also name extra models (Models) the launch dialog
// offers besides the ones listed by its relay (models.go).
//
// Who may use an account: every member or the listed ones, in every project
// or the listed ones (org admins decide; Allowed).  The server's own sign-in
// of each sign-in harness is an account entry too (Host, host.go).  A
// session without an account starts with its member's personal default,
// else the project's default; there is no server-wide default.
//
// The list lives in the organization database (org_options, key
// OptionKey) as JSON; changes go to the audit log.
//
// Sessions that run under a member's own Linux account (session isolation,
// D-0044) cannot use subscription accounts: the folder holds the account's
// refresh token, which the CLI rotates, so it can neither be shared with
// another Linux account nor copied (a copy that refreshes would sign the
// original out).  Such a launch is refused with ErrIsolated; API-key
// accounts work there (their settings travel on the command line and in the
// environment).
package modelaccounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

// OptionKey is the org option that holds the JSON list.
const OptionKey = "model_accounts"

// Harnesses and methods.
const (
	MethodSubscription = "subscription"
	MethodAPIKey       = "api_key"

	// Claude: how the key is sent (ANTHROPIC_API_KEY or, for relays that
	// want a bearer token, ANTHROPIC_AUTH_TOKEN).
	KeyKindAPIKey    = "api_key"
	KeyKindAuthToken = "auth_token"
)

// Limits.
const (
	MaxAccounts = 40
	maxLabel    = 60
	maxBaseURL  = 300
	maxList     = 200
	// MaxModels: the extra models an account may name.
	MaxModels = 100
)

// Error is a refusal with an HTTP status and a stable code.
type Error struct {
	Message string
	Status  int
	Code    string
}

func (e *Error) Error() string { return e.Message }

func errf(status int, code, format string, args ...any) *Error {
	return &Error{Message: fmt.Sprintf(format, args...), Status: status, Code: code}
}

// Account is one model account.
type Account struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Harness string `json:"harness"`
	Method  string `json:"method"`
	KeyEnv  string `json:"key_env,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	KeyKind string `json:"key_kind,omitempty"`
	// ConfigDir: an existing CODEX_HOME / CLAUDE_CONFIG_DIR registered as this subscription
	// account (imported, already signed in); "" = the folder ARK made for it.  ARK never deletes an imported folder.
	ConfigDir string `json:"config_dir,omitempty"`
	// Proxy for the account's sessions and login ("" = the server-wide
	// default of Data.Proxy, ProxyDirect = none).
	Proxy string `json:"proxy,omitempty"`
	// Models: extra model ids the launch dialog offers with this account
	// (a relay's models it does not list, or a subscription's new ones).
	Models       []string `json:"models,omitempty"`
	Scope        string   `json:"scope,omitempty"`
	OwnerUserID  string   `json:"owner_user_id,omitempty"`
	ProjectID    string   `json:"project_id,omitempty"`
	APIKeySealed string   `json:"api_key_sealed,omitempty"`
	APIKeyHint   string   `json:"api_key_hint,omitempty"`
	AllMembers   bool     `json:"all_members"`
	Members      []string `json:"members,omitempty"`
	AllProjects  bool     `json:"all_projects"`
	Projects     []string `json:"projects,omitempty"`
	CreatedAt    string   `json:"created_at,omitempty"`
	CreatedBy    string   `json:"created_by,omitempty"`
	// Host: the server's own sign-in of the harness (its CLI's default folder, ConfigDir; host.go).  Launched like the server's own setup.
	Host   bool    `json:"host,omitempty"`
	Budget *Budget `json:"budget,omitempty"`
	// SteerHold: hold a person's steers for the next turn (nil = SteerHoldDefault; steer_hold.go, T-0733).
	SteerHold *bool `json:"steer_hold,omitempty"`
}

// Subscription reports an account that signs in (its own folder).
func (a Account) Subscription() bool { return a.Method == MethodSubscription }

// Data is the stored document.
type Data struct {
	Accounts []Account `json:"accounts"`
	// Defaults: project id -> harness -> account id.
	Defaults map[string]map[string]string `json:"defaults,omitempty"`
	// ServerDefaults: legacy server-wide defaults (harness -> account id).
	// Not used to resolve a default any more (D-0390); EnsureHostAccounts
	// drops them.
	ServerDefaults map[string]string `json:"server_defaults,omitempty"`
	// PersonalDefaults: owner user id -> harness -> personal account id.
	PersonalDefaults map[string]map[string]string `json:"personal_defaults,omitempty"`
	// PersonalPrefer: owner user id -> whether personal defaults beat project defaults.
	PersonalPrefer map[string]bool `json:"personal_prefer,omitempty"`
	// Proxy is the default proxy of every account without its own.
	Proxy string `json:"proxy,omitempty"`
	// ServerProxies: harness -> the proxy of the server's own setup's
	// sessions ("" = the server's environment, ProxyDirect = none).
	ServerProxies map[string]string `json:"server_proxies,omitempty"`
	// Switching: harness -> what happens when an account runs out of
	// usage, and how new sessions pick one (switching.go);
	// SwitchDefault is the server-wide default.
	Switching     map[string]SwitchPolicy `json:"switching,omitempty"`
	SwitchDefault SwitchPolicy            `json:"switch_default,omitempty"`
	// HostSeeded: the harnesses whose host entry was created once
	// (EnsureHostAccounts does not bring back a deleted one).
	HostSeeded []string `json:"host_seeded,omitempty"`
	// ProjectAccounts: project id -> the server accounts added to the
	// project when it was created or later in its settings (project_seed.go).
	ProjectAccounts map[string][]string `json:"project_accounts,omitempty"`
	// ProjectAccountsConfigured records projects with an explicit allowlist
	// (distinguishing 0 bound server accounts from legacy unconfigured projects).
	ProjectAccountsConfigured map[string]bool `json:"project_accounts_configured,omitempty"`
}

// AccountServer as a default: the server's own setup (no account), also
// when the server-wide default names an account.
const AccountServer = "server"

// Find returns the account with id.
func (d Data) Find(id string) (Account, bool) {
	for _, a := range d.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

// Default is the project's default account id for harness ("" = none,
// AccountServer = the server's own setup).
func (d Data) Default(projectID, harness string) string {
	return d.Defaults[projectID][harness]
}

// DefaultFor is the project's default a new session in projectID starts
// with when the launch names none (no server-wide fallback).
func (d Data) DefaultFor(projectID, harness string) string {
	return d.Default(projectID, harness)
}

// Forget removes every default that names id.
func (d *Data) Forget(id string) {
	for pid, byHarness := range d.Defaults {
		for h, v := range byHarness {
			if v == id {
				delete(byHarness, h)
			}
		}
		if len(byHarness) == 0 {
			delete(d.Defaults, pid)
		}
	}
	for h, v := range d.ServerDefaults {
		if v == id {
			delete(d.ServerDefaults, h)
		}
	}
	if len(d.ServerDefaults) == 0 {
		d.ServerDefaults = nil
	}
	for h, p := range d.Switching {
		p.Order, p.Exclude = without(p.Order, id), without(p.Exclude, id)
		d.Switching[h] = p
	}
	d.forgetPersonal(id)
	d.forgetProjectAccount(id)
}

func without(list []string, id string) []string {
	var out []string
	for _, x := range list {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// Options is the org option store (org.Manager).
type Options interface {
	Option(ctx context.Context, key string) (string, bool, error)
	SetOption(ctx context.Context, actor, key, value, action string, detail *pyjson.Object) error
}

// Store reads and writes the list; one writer at a time.
type Store struct {
	Opts Options
	mu   sync.Mutex
}

// Load reads the list (empty when none is stored).
func (s *Store) Load(ctx context.Context) (Data, error) {
	var d Data
	if s == nil || s.Opts == nil {
		return d, nil
	}
	raw, ok, err := s.Opts.Option(ctx, OptionKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return d, err
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return Data{}, fmt.Errorf("the stored model accounts could not be read: %w", err)
	}
	return d, nil
}

// Update applies change to the stored list and saves it with an audit entry.
func (s *Store) Update(ctx context.Context, actor, action string, detail *pyjson.Object, change func(*Data) error) (Data, error) {
	if s == nil || s.Opts == nil {
		return Data{}, errf(503, "", "The organization database is not available.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.Load(ctx)
	if err != nil {
		return d, err
	}
	if err := change(&d); err != nil {
		return d, err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	return d, s.Opts.SetOption(ctx, actor, OptionKey, string(raw), action, detail)
}

// NewID returns a fresh account id.
func NewID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return "ma_" + hex.EncodeToString(b)
}

var (
	idRe     = regexp.MustCompile(`^ma_[0-9a-f]{6,20}$`)
	envRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	memberRe = regexp.MustCompile(`^[^\x00-\x1f\x7f]{1,80}$`)
)

// ValidID reports a well-formed account id.
func ValidID(id string) bool { return idRe.MatchString(id) }

func cleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxLabel {
		s = string(r[:maxLabel])
	}
	return s
}

func cleanList(in []string, re *regexp.Regexp) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || !re.MatchString(v) || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
		if len(out) >= maxList {
			break
		}
	}
	sort.Strings(out)
	return out
}

// CheckBaseURL accepts an http(s) URL without credentials ("" = none).
func CheckBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > maxBaseURL {
		return "", errf(400, "MODEL_ACCOUNT_BASE_URL", "The base URL is too long.")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errf(400, "MODEL_ACCOUNT_BASE_URL", "The base URL must be an http:// or https:// address.")
	}
	if u.User != nil {
		return "", errf(400, "MODEL_ACCOUNT_BASE_URL", "Put the key in an environment variable, not in the base URL.")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errf(400, "MODEL_ACCOUNT_BASE_URL", "The base URL cannot have a query or fragment.")
	}
	return strings.TrimRight(raw, "/"), nil
}

// Normalize checks a new or changed account and fills its defaults.
func Normalize(a Account) (Account, error) {
	a.Label = cleanLabel(a.Label)
	a.Harness = strings.ToLower(strings.TrimSpace(a.Harness))
	a.Method = strings.ToLower(strings.TrimSpace(a.Method))
	if a.Label == "" {
		return a, errf(400, "MODEL_ACCOUNT_LABEL", "Give the account a name.")
	}
	spec, ok := SpecOf(a.Harness)
	if !ok {
		return a, errHarness()
	}
	if a.Method == MethodSubscription && !spec.Subscription {
		return a, errf(400, "MODEL_ACCOUNT_METHOD", "This agent has no sign-in; add its key as an API-key account.")
	}
	proxy, err := CheckProxy(a.Proxy, true)
	if err != nil {
		return a, err
	}
	a.Proxy = proxy
	a, err = normalizeScope(a)
	if err != nil {
		return a, err
	}
	switch a.Method {
	case MethodSubscription:
		a.KeyEnv, a.BaseURL, a.KeyKind, a.APIKeySealed, a.APIKeyHint = "", "", "", "", ""
	case MethodAPIKey:
		a.KeyEnv = strings.TrimSpace(a.KeyEnv)
		a.APIKeySealed = strings.TrimSpace(a.APIKeySealed)
		if a.APIKeySealed == "" || a.KeyEnv != "" {
			if !envRe.MatchString(a.KeyEnv) {
				return a, errf(400, "MODEL_ACCOUNT_KEY_ENV",
					"Enter the name of the environment variable that holds the key (letters, digits and _), not the key itself.")
			}
			if strings.HasPrefix(strings.ToUpper(a.KeyEnv), "ARK_") {
				return a, errf(400, "MODEL_ACCOUNT_KEY_ENV", "ARK's own variables cannot hold a model key.")
			}
		}
		base, err := CheckBaseURL(a.BaseURL)
		if err != nil {
			return a, err
		}
		a.BaseURL = base
		if !spec.BaseURL {
			a.BaseURL = ""
		}
		switch {
		case a.Harness == HarnessClaude:
			if a.KeyKind != KeyKindAuthToken {
				a.KeyKind = KeyKindAPIKey
			}
		case len(spec.KeyTargets) > 1:
			a.KeyKind = a.KeyTarget()
		default:
			a.KeyKind = ""
		}
	default:
		return a, errf(400, "MODEL_ACCOUNT_METHOD", "Choose subscription sign-in or API key.")
	}
	if a.Method != MethodSubscription {
		a.ConfigDir = ""
	}
	a.Members, a.Projects, a.Models = cleanList(a.Members, memberRe), cleanList(a.Projects, memberRe), CleanModels(a.Models)
	if a.Budget, err = NormalizeBudget(a.Budget); err != nil {
		return a, err
	}
	return a, nil
}

// errHarness refuses a harness without accounts.
func errHarness() *Error {
	return errf(400, "MODEL_ACCOUNT_HARNESS", "This agent has no model accounts.")
}

// CleanModels keeps well-formed, distinct model ids (at most MaxModels),
// in the order given.
func CleanModels(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		id := providers.CleanModelID(strings.TrimSpace(v))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= MaxModels {
			break
		}
	}
	return out
}

// Allowed reports whether user may use the account in projectID.  Org
// admins may use every account in the projects it is open to.  local: a
// server without sign-in (the person at the computer).
func Allowed(a Account, user, projectID string, admin, local bool) bool {
	return AllowedFor(a, user, user, projectID, admin, local)
}

// Root is where account folders live: <private dir>/model-accounts (tests
// replace it).
var Root = func() string { return filepath.Join(assistcfg.PrivateDir(), "model-accounts") }

// Dir is the folder ARK makes for a subscription account.
func Dir(root, id string) string { return filepath.Join(root, id) }

// AccountDir is the configuration folder of a subscription account: the
// imported folder, else the one ARK made.
func AccountDir(root string, a Account) string {
	if a.ConfigDir != "" {
		return a.ConfigDir
	}
	if root == "" || !ValidID(a.ID) {
		return ""
	}
	return Dir(root, a.ID)
}

// ProxyDirect in Account.Proxy: no proxy, also when the server has a default.
const ProxyDirect = "direct"

// CheckProxy accepts an http, https or socks5 proxy URL without
// credentials ("" = none; ProxyDirect when allowDirect).
func CheckProxy(raw string, allowDirect bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if allowDirect && strings.EqualFold(raw, ProxyDirect) {
		return ProxyDirect, nil
	}
	bad := errf(400, "MODEL_ACCOUNT_PROXY", "Enter the proxy as http://host:port (or https://, socks5://).")
	if len(raw) > maxBaseURL {
		return "", bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", bad
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", bad
	}
	if u.User != nil {
		return "", errf(400, "MODEL_ACCOUNT_PROXY", "ARK does not store proxy passwords; use a proxy without one.")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", bad
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host, nil
}

// EffectiveProxy is the proxy of an account's sessions ("" = none).
func EffectiveProxy(d Data, a Account) string {
	if a.Host && a.Proxy == "" {
		return "" // the server's environment, as its own setup
	}
	switch a.Proxy {
	case ProxyDirect:
		return ""
	case "":
		return d.Proxy
	}
	return a.Proxy
}

// proxyEnvNames are the variables a proxy sets (both spellings: Node and
// Rust clients read different ones).
var proxyEnvNames = []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY",
	"https_proxy", "http_proxy", "all_proxy", "no_proxy"}

// NoProxy is the NO_PROXY of a proxied session: the machine itself (ARK's
// own API and local tools).
const NoProxy = "localhost,127.0.0.1,::1"

// proxyEnv is the environment of proxy.  Without one the server's own
// proxy variables stay, unless the account asked for none (direct).
func proxyEnv(proxy string, direct bool) (unset []string, env [][2]string) {
	if proxy == "" {
		if direct {
			return proxyEnvNames, nil
		}
		return nil, nil
	}
	unset = proxyEnvNames
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy"} {
		env = append(env, [2]string{name, proxy})
	}
	env = append(env, [2]string{"NO_PROXY", NoProxy}, [2]string{"no_proxy", NoProxy})
	return unset, env
}

// ---------------------------------------------------------------- import

// CheckImportDir validates an existing configuration folder to register
// as a subscription account: an absolute folder inside home (the server
// account's home), not home itself and not the CLI's default folder (that
// stays the server's own setup).  It is made private (0700).
func CheckImportDir(raw, home, harness string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if home != "" && (raw == "~" || strings.HasPrefix(raw, "~/")) {
		raw = filepath.Join(home, raw[1:])
	}
	if !filepath.IsAbs(raw) {
		return "", errf(400, "MODEL_ACCOUNT_DIR", "Enter the folder as an absolute path (or ~/...).")
	}
	dir := filepath.Clean(raw)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", errf(400, "MODEL_ACCOUNT_DIR", "The folder %s does not exist.", dir)
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.IsDir() {
		return "", errf(400, "MODEL_ACCOUNT_DIR", "%s is not a folder.", dir)
	}
	// Gemini CLI and OpenCode take the folder that holds their own one
	// (GEMINI_CLI_HOME holds .gemini, XDG_DATA_HOME holds opencode): their
	// own folder is accepted and its parent used.
	if spec, ok := SpecOf(harness); ok && spec.CredDir != "" && strings.EqualFold(filepath.Base(real), spec.CredDir) {
		real = filepath.Dir(real)
		dir = filepath.Dir(dir)
	}
	realHome := home
	if h, err := filepath.EvalSymlinks(home); err == nil {
		realHome = h
	}
	rel, err := filepath.Rel(realHome, real)
	if home == "" || err != nil || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errf(400, "MODEL_ACCOUNT_DIR", "The folder must be inside the home folder of the server's account.")
	}
	if spec, _ := SpecOf(harness); spec.DefaultDir != "" && strings.EqualFold(filepath.ToSlash(rel), spec.DefaultDir) {
		return "", errf(400, "MODEL_ACCOUNT_DIR",
			"This is the server's own setup, used by sessions without an account; register another folder.")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(real, 0o700); err != nil {
			return "", errf(400, "MODEL_ACCOUNT_DIR", "Could not make %s private: %v", dir, err)
		}
	}
	return real, nil
}

// EnsureDir creates the account folder (and its parent) private to the
// server's account.
func EnsureDir(root, id string) (string, error) {
	if root == "" || !ValidID(id) {
		return "", errf(500, "", "The model account folder is not available.")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	dir := Dir(root, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(root, 0o700)
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// RemoveDir deletes an account's folder (its sign-in).
func RemoveDir(root, id string) error {
	if root == "" || !ValidID(id) {
		return nil
	}
	return os.RemoveAll(Dir(root, id))
}

// SignOut removes the sign-in files of a subscription account; the folder
// stays.  Host entries are refused here as well so the server's own CLI
// folder is never wiped by accident.
func SignOut(root string, a Account) error {
	if a.Host {
		return ErrHostSignIn(a)
	}
	dir := AccountDir(root, a)
	if dir == "" || !a.Subscription() {
		return nil
	}
	spec, _ := SpecOf(a.Harness)
	for _, name := range spec.SignInFiles {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(name))); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if a.Harness == HarnessClaude {
		dropClaudeAccount(filepath.Join(dir, ".claude.json"))
	}
	return nil
}

// dropClaudeAccount removes the account record (and a stored Console key)
// from a Claude .claude.json, keeping the rest.
func dropClaudeAccount(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	delete(doc, "oauthAccount")
	delete(doc, "primaryApiKey")
	out, err := json.MarshalIndent(doc, "", "  ")
	if err == nil {
		_ = os.WriteFile(path, out, 0o600)
	}
}

// Login is who the account uses: the CLI sign-in of a subscription account,
// or the key variable (name and whether it is set) of an API-key account.
type Login struct {
	providers.LoginInfo
	KeyEnv  string
	KeySet  bool
	BaseURL string
}

// Ready reports an account a session can start with.
func (l Login) Ready(a Account) bool {
	if a.Host {
		return l.SignedIn() || l.KeySet
	}
	if a.Subscription() {
		return l.SignedIn()
	}
	return l.KeySet
}

// LoginOf reads the account's state.  getenv is os.Getenv (tests replace it).
func LoginOf(root string, a Account, getenv func(string) string) Login {
	if a.Host {
		return hostLogin(a, getenv)
	}
	if !a.Subscription() {
		keySet := strings.TrimSpace(a.APIKeySealed) != "" || (a.KeyEnv != "" && strings.TrimSpace(getenv(a.KeyEnv)) != "")
		return Login{KeyEnv: a.KeyEnv, KeySet: keySet, BaseURL: a.BaseURL}
	}
	dir := AccountDir(root, a)
	if dir == "" {
		return Login{LoginInfo: providers.LoginInfo{State: providers.LoginSignedOut}}
	}
	return Login{LoginInfo: FolderLogin(a.Harness, dir)}
}

// FolderLogin reads the sign-in of a harness's account folder.
func FolderLogin(harness, dir string) providers.LoginInfo {
	switch harness {
	case HarnessCodex:
		return providers.CodexLogin(dir)
	case HarnessClaude:
		return providers.ClaudeLogin(dir, filepath.Join(dir, ".claude.json"))
	case HarnessGemini:
		return providers.GeminiLogin(filepath.Join(dir, ".gemini"))
	case HarnessOpenCode:
		return providers.OpenCodeLogin(dir)
	case HarnessAntigravity:
		return AntigravityLoginOf(dir)
	}
	return providers.LoginInfo{State: providers.LoginSignedOut}
}

// Public is the JSON of a login: never a secret value.
func (l Login) Public(a Account) *pyjson.Object {
	out := l.LoginInfo.Public()
	if !a.Subscription() {
		state := "key_missing"
		if l.KeySet {
			state = "key_set"
		}
		out.Set("state", state).Set("method", MethodAPIKey)
	}
	if !a.Subscription() {
		out.Set("base_url", l.BaseURL)
	}
	return out.Set("key_env", l.KeyEnv).Set("key_set", l.KeySet).Set("kind", Kind(a, l)).Set("ready", l.Ready(a))
}

// Kinds of a sign-in, as the settings page and the Run dialog label them.
const (
	KindChatGPT  = "chatgpt"   // a ChatGPT account (Codex)
	KindClaude   = "claude_ai" // a Claude account (Claude Code)
	KindGoogle   = "google"    // a Google account (Gemini CLI)
	KindOpenCode = "opencode"  // an OpenCode provider sign-in
	KindAPIKey   = "api_key"   // a key: a server variable or one stored in the folder
)

// Kind is what an account signs in with: an API-key account, or a folder
// whose CLI uses a stored key (auth.json OPENAI_API_KEY, a Console key),
// is KindAPIKey even though ARK keeps it as a subscription folder.
func Kind(a Account, l Login) string {
	return LoginKind(a.Harness, a.Method, l.LoginInfo)
}

// LoginKind is Kind for a harness, a method ("" for the server's own
// setup) and a CLI sign-in.
func LoginKind(harness, method string, l providers.LoginInfo) string {
	switch {
	case method == MethodAPIKey || l.APIKey():
		return KindAPIKey
	case method == "" && !l.SignedIn():
		return ""
	case harness == HarnessClaude:
		return KindClaude
	case harness == HarnessGemini || harness == HarnessAntigravity:
		return KindGoogle
	case harness == HarnessOpenCode:
		return KindOpenCode
	case harness == HarnessCodex:
		return KindChatGPT
	}
	return KindAPIKey
}

// BaseURLOf is the relay of an account: its own base_url, else the one of
// its folder's config.toml.
func (l Login) BaseURLOf(a Account) string {
	if !a.Subscription() {
		return l.BaseURL
	}
	return l.LoginInfo.BaseURL
}

// Public is the account for org admins (settings page).
func (a Account) Public() *pyjson.Object {
	members, projects := []any{}, []any{}
	for _, m := range a.Members {
		members = append(members, m)
	}
	for _, p := range a.Projects {
		projects = append(projects, p)
	}
	return pyjson.NewObject("id", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method,
		"scope", a.EffectiveScope(), "owner_user_id", a.OwnerUserID, "project_id", a.ProjectID,
		"has_api_key", a.APIKeySealed != "", "api_key_hint", a.APIKeyHint,
		"key_env", a.KeyEnv, "base_url", a.BaseURL, "key_kind", a.KeyKind, "config_dir", a.ConfigDir,
		"imported", a.ConfigDir != "", "host", a.Host, "proxy", a.Proxy, "models", anyList(a.Models),
		"all_members", a.AllMembers, "members", members, "all_projects", a.AllProjects, "projects", projects,
		"budget", a.Budget.Public(), "created_at", a.CreatedAt, "created_by", a.CreatedBy, "steer_hold", a.HoldSteers())
}

func anyList(in []string) []any {
	out := []any{}
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

// Option is the account as the launch dialog lists it for a member.
func (a Account) Option(l Login, isolated bool) *pyjson.Object {
	ready, reason := l.Ready(a), ""
	switch {
	case a.Host && !ready:
		reason = "signed_out"
	case a.Host:
	case a.Subscription() && isolated:
		ready, reason = false, "isolated"
	case !ready && a.Subscription():
		reason = "signed_out"
	case !ready:
		reason = "key_missing"
	}
	out := pyjson.NewObject("id", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method,
		"scope", a.EffectiveScope(), "owner_user_id", a.OwnerUserID, "project_id", a.ProjectID,
		"has_api_key", a.APIKeySealed != "", "api_key_hint", a.APIKeyHint, "host", a.Host,
		"ready", ready, "reason", reason, "kind", Kind(a, l), "base_url", l.BaseURLOf(a), "provider", l.Provider)
	if a.Subscription() && !l.APIKey() {
		out.Set("email", l.Email).Set("plan", l.Plan)
	}
	// Account models (models.go) and redacted quota summary / cooldown.
	ml, _ := CachedModels(a)
	out.Set("models", ModelsPublic(a, ml))
	attachOptionQuota(out, a)
	return out
}

// ---------------------------------------------------------------- launch

// Launch is what a session process gets from its account.
type Launch struct {
	ID, Label, Harness, Method, Scope string
	Subscription                      bool
	// Unset are removed from the session's environment first (keys of
	// another sign-in that would win over the account's).
	Unset []string
	// PreserveKeys are env keys (e.g., personal API keys) that Unset must
	// not wipe unless explicitly replaced by Env.
	PreserveKeys []string
	Env          [][2]string
	// Args go after `codex exec` (Codex provider settings).
	Args []string
	// ConfigDir is the account folder (CODEX_HOME / CLAUDE_CONFIG_DIR) of
	// a subscription account.
	ConfigDir string
	// Proxy is the proxy the session uses ("" = the server's own setting).
	Proxy string
}

// ErrIsolated refuses a subscription account for a session that runs
// under a member's own Linux account.
func ErrIsolated(a Account) *Error {
	return errf(409, "MODEL_ACCOUNT_ISOLATED",
		"%s signs in with a subscription, and its sign-in stays private to the server's account; sessions that run "+
			"under your own Linux account cannot use it. Choose an API-key account or ask an organization admin.", a.Label)
}

// tomlString quotes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// CodexProviderID is the model_providers key ARK uses for an API-key account.
func CodexProviderID(id string) string { return "ark-" + strings.TrimPrefix(id, "ma_") }

// DefaultOpenAIBase is the base URL of a Codex API-key account without one.
const DefaultOpenAIBase = "https://api.openai.com/v1"

// LaunchFor builds the session settings of an account.  isolated: the
// process runs under a member's own Linux account.
func LaunchFor(root string, a Account, proxy string, isolated bool, getenv func(string) string) (*Launch, error) {
	l, err := launchFor(root, a, isolated, getenv)
	if err != nil {
		return nil, err
	}
	unset, env := proxyEnv(proxy, a.Proxy == ProxyDirect)
	l.Unset = append(l.Unset, unset...)
	l.Env = append(l.Env, env...)
	l.Proxy = proxy
	return l, nil
}

func launchFor(root string, a Account, isolated bool, getenv func(string) string) (*Launch, error) {
	if a.Host {
		// Under a member's own Linux account this is their own CLI setup.
		return hostLaunch(a), nil
	}
	l := &Launch{ID: a.ID, Label: a.Label, Harness: a.Harness, Method: a.Method, Scope: a.EffectiveScope(), Subscription: a.Subscription()}
	if a.Harness == HarnessAntigravity { // its folder is an argument (antigravity.go)
		if a.Subscription() && isolated {
			return nil, ErrIsolated(a)
		}
		if err := AntigravityLaunch(l, root, a, getenv); err != nil {
			return nil, err
		}
		return l, nil
	}
	if a.Subscription() {
		if isolated {
			return nil, ErrIsolated(a)
		}
		login := LoginOf(root, a, getenv)
		if !login.SignedIn() {
			return nil, errf(409, "MODEL_ACCOUNT_SIGNED_OUT",
				"%s is not signed in. An organization admin can sign it in under Settings › Agent providers.", a.Label)
		}
		l.ConfigDir = AccountDir(root, a)
		spec, _ := SpecOf(a.Harness)
		l.Unset = append(l.Unset, spec.KeyEnvs...)
		l.Env = append(l.Env, [2]string{spec.HomeEnv, l.ConfigDir})
		if a.Harness == HarnessGemini {
			l.Env = append(l.Env, [2]string{"GEMINI_CLI_TRUST_WORKSPACE", "true"})
		}
		return l, nil
	}
	value, err := ResolveAPIKey(a, getenv)
	if err != nil {
		return nil, err
	}
	if value == "" {
		return nil, errf(409, "MODEL_ACCOUNT_KEY_MISSING",
			"The key variable %s of %s is not set on the server.", a.KeyEnv, a.Label)
	}
	if a.Harness == HarnessCodex {
		// The provider entry of a config.toml, given as -c overrides: the
		// session keeps its own Codex home (history, profiles) and nothing
		// is written where an isolated account could not read it.
		envKey := a.KeyEnv
		if envKey == "" {
			envKey = a.KeyTarget()
		}
		l.Unset = append(l.Unset, codexKeyEnvs...)
		l.Env = append(l.Env, [2]string{envKey, value})
		base := a.BaseURL
		if base == "" {
			base = DefaultOpenAIBase
		}
		pid := CodexProviderID(a.ID)
		prefix := "model_providers." + pid + "."
		l.Args = []string{
			"-c", "model_provider=" + tomlString(pid),
			"-c", prefix + "name=" + tomlString(a.Label),
			"-c", prefix + "base_url=" + tomlString(base),
			"-c", prefix + "env_key=" + tomlString(envKey),
			"-c", prefix + "wire_api=" + tomlString("responses"),
		}
		return l, nil
	}
	spec, ok := SpecOf(a.Harness)
	if !ok {
		return nil, errHarness()
	}
	l.Unset = append(l.Unset, spec.KeyEnvs...)
	name := a.KeyTarget()
	if a.KeyEnv != "" && a.KeyEnv != name {
		l.Unset = append(l.Unset, a.KeyEnv) // passed on under the name the CLI reads
	}
	l.Env = append(l.Env, [2]string{name, value})
	if a.BaseURL != "" && spec.BaseURLEnv != "" {
		l.Env = append(l.Env, [2]string{spec.BaseURLEnv, a.BaseURL})
	}
	if a.Harness == HarnessGemini {
		l.Env = append(l.Env, [2]string{"GEMINI_CLI_TRUST_WORKSPACE", "true"})
		// The server's settings.json may choose the Google login, which
		// wins over the key: the account's own home chooses the key.
		if !isolated {
			if home, err := geminiKeyHome(root, a); err == nil && home != "" {
				l.Env = append(l.Env, [2]string{"GEMINI_CLI_HOME", home})
			}
		}
	}
	return l, nil
}

// ---------------------------------------------------------------- quota

var quotaRe = regexp.MustCompile(`(?i)(usage limit|rate[ _-]?limit(ed)?|quota|insufficient[_ ]quota|too many requests|\b429\b|` +
	`credit balance is too low|out of credits|limit reached|limit has been reached|hit your (usage )?limit|` +
	`exceeded your current|usage cap|try again (at|in) )`)

// QuotaExhausted reports an error text that says the account ran out of
// usage (a plan limit, a quota or a rate limit).
func QuotaExhausted(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && quotaRe.MatchString(text)
}

// Now is the clock of CreatedAt (tests replace it).
var Now = func() time.Time { return time.Now().UTC() }
