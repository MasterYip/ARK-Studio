// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// The server's own sign-ins as accounts (T-0586, D-0390).  Every sign-in
// harness (codex, claude, gemini, antigravity, opencode) has a login of the
// server's account itself (~/.codex, ~/.claude + ~/.claude.json, ~/.gemini,
// ~/.gemini/antigravity-cli, ~/.local/share/opencode, the key variables of
// its environment).  Each of them is an ordinary account entry (Host set):
// its scope, members, projects, label and proxy are edited, moved to a
// person (ToPersonal) and deleted like any other account.  A host entry
// launches exactly like the server's own setup did (no folder variable, the
// server's key variables kept), so moving it needs no new sign-in.
//
// EnsureHostAccounts creates the entries of an existing install once per
// harness (HostSeeded remembers it, so a deleted entry stays deleted), scoped
// to the server for every member and project as before, and points the
// project defaults and switching orders that named the server's own setup
// at them.
//
// A session that names no account starts with the personal default, else the
// project's (Data.ResolveDefault): never with a server-wide default or the
// server's own sign-in.  Without either, a sign-in harness refuses the start
// (ErrNoAccount).  Key-only harnesses (cursor, dsh) have no sign-in and keep
// the server's environment as their fallback.

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/providers"
)

// HostHarness reports a harness whose server's own sign-in is an account
// entry (and that never falls back to the server's own setup).
func HostHarness(harness string) bool {
	s, ok := SpecOf(harness)
	return ok && s.Subscription
}

// HostDir is the folder of the server's own sign-in of harness (absolute).
func HostDir(harness, home string) string {
	dir := providers.DefaultConfigDir(harness, home)
	if strings.HasPrefix(dir, "~/") && home != "" {
		dir = filepath.Join(home, dir[2:])
	}
	return dir
}

// HostPresent reports whether the server has its own sign-in of harness:
// the CLI's folder exists, or a key variable the CLI reads is set.
func HostPresent(harness, home string, getenv func(string) string) bool {
	if !HostHarness(harness) {
		return false
	}
	if dir := HostDir(harness, home); dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return true
		}
	}
	spec, _ := SpecOf(harness)
	for _, name := range spec.SetupKeys {
		if getenv != nil && !strings.HasSuffix(name, "_BASE_URL") && strings.TrimSpace(getenv(name)) != "" {
			return true
		}
	}
	return false
}

// HostAccountOf is the host entry of harness (false when none).
func (d Data) HostAccountOf(harness string) (Account, bool) {
	for _, a := range d.Accounts {
		if a.Host && a.Harness == harness {
			return a, true
		}
	}
	return Account{}, false
}

// HostLabel is the label a new host entry gets.
func HostLabel(harness string) string { return "Server sign-in (" + HarnessName(harness) + ")" }

// NewHostAccount is the entry of the server's own sign-in of harness.
func NewHostAccount(harness, home string) Account {
	return Account{ID: NewID(), Label: HostLabel(harness), Harness: harness, Method: MethodSubscription, Host: true,
		ConfigDir: HostDir(harness, home), Scope: ScopeServer, AllMembers: true, AllProjects: true,
		CreatedAt: Now().Format(time.RFC3339), CreatedBy: "ark"}
}

func (d Data) seeded(harness string) bool {
	for _, h := range d.HostSeeded {
		if h == harness {
			return true
		}
	}
	return false
}

// EnsureHostAccounts adds the missing host entries (harnesses: the ones to
// look at, nil = every sign-in harness; present: whether the server has that
// sign-in).  force re-creates an entry that was deleted.  It returns the
// entries it added and reports whether d changed (also when only references
// were moved); running it again changes nothing.
func (d *Data) EnsureHostAccounts(harnesses []string, home string, present func(string) bool, force bool) ([]Account, bool) {
	if harnesses == nil {
		harnesses = Harnesses
	}
	var added []Account
	changed := false
	for _, h := range harnesses {
		if !HostHarness(h) {
			continue
		}
		a, ok := d.HostAccountOf(h)
		if !ok && (force || !d.seeded(h)) && len(d.Accounts) < MaxAccounts && (present == nil || present(h)) {
			a, ok = NewHostAccount(h, home), true
			a.Proxy = d.ServerProxies[h] // the proxy its sessions had
			d.Accounts = append(d.Accounts, a)
			added = append(added, a)
			changed = true
		}
		if !ok {
			continue
		}
		if !d.seeded(h) {
			d.HostSeeded = append(d.HostSeeded, h)
			changed = true
		}
		if d.adoptServerRefs(h, a) {
			changed = true
		}
	}
	return added, changed
}

// adoptServerRefs points what named the server's own setup of harness (a
// project default AccountServer, AccountServer in a switching order) at its
// host entry a.
func (d *Data) adoptServerRefs(harness string, a Account) bool {
	changed := false
	for _, byHarness := range d.Defaults {
		if byHarness[harness] == AccountServer {
			byHarness[harness] = a.ID
			changed = true
		}
	}
	if p, ok := d.Switching[harness]; ok {
		order, o := replaceID(p.Order, AccountServer, a.ID)
		exclude, e := replaceID(p.Exclude, AccountServer, a.ID)
		if o || e {
			p.Order, p.Exclude = order, exclude
			d.Switching[harness] = p
			changed = true
		}
	}
	return changed
}

func replaceID(list []string, from, to string) ([]string, bool) {
	var out []string
	changed, seen := false, map[string]bool{}
	for _, id := range list {
		if id == from {
			id, changed = to, true
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, changed
}

// EnsureHost is the whole migration of a stored document (idempotent):
// EnsureHostAccounts, then DropServerDefaults.  It returns the entries
// added, the server-wide defaults dropped and whether d changed.
func (d *Data) EnsureHost(harnesses []string, home string, present func(string) bool, force bool) ([]Account, map[string]string, bool) {
	added, changed := d.EnsureHostAccounts(harnesses, home, present, force)
	var dropped map[string]string
	if len(d.ServerDefaults) > 0 {
		dropped, changed = d.DropServerDefaults(), true
	}
	return added, dropped, changed
}

// DropServerDefaults removes the server-wide defaults (no longer used: a
// session without an account looks at personal and project defaults only)
// and returns what was set.
func (d *Data) DropServerDefaults() map[string]string {
	old := d.ServerDefaults
	d.ServerDefaults = nil
	return old
}

// hostLogin is the login of a host entry: the server's own setup.
func hostLogin(a Account, getenv func(string) string) Login {
	info, _ := providers.DefaultLogin(a.Harness, ServerHome())
	l := Login{LoginInfo: info}
	spec, _ := SpecOf(a.Harness)
	for _, name := range spec.SetupKeys {
		if getenv != nil && !strings.HasSuffix(name, "_BASE_URL") && strings.TrimSpace(getenv(name)) != "" {
			l.KeySet = true
		}
	}
	return l
}

// hostLaunch is the launch of a host entry: what the server's own setup
// gets (nothing but the proxy), with the entry's id.
func hostLaunch(a Account) *Launch {
	return &Launch{ID: a.ID, Label: a.Label, Harness: a.Harness, Method: a.Method, Scope: a.EffectiveScope(), Subscription: true}
}

// ErrHostSignIn refuses signing a host entry in or out from ARK: it is the
// CLI's own folder of the server's account.
func ErrHostSignIn(a Account) *Error {
	return errf(409, "MODEL_ACCOUNT_HOST_SIGNIN",
		"%s is the server's own sign-in; sign in or out with the CLI on the server itself.", a.Label)
}

// HarnessName is the display name of a harness in server messages.
func HarnessName(harness string) string {
	switch harness {
	case HarnessCodex:
		return "Codex"
	case HarnessClaude:
		return "Claude Code"
	case HarnessGemini:
		return "Gemini CLI"
	case HarnessOpenCode:
		return "OpenCode"
	case HarnessCursor:
		return "Cursor"
	case HarnessDSH:
		return "DSH"
	case HarnessAntigravity:
		return "Antigravity CLI"
	}
	return harness
}

// ErrNoAccount refuses a session of a sign-in harness that names no account
// when the member has neither a personal nor a project default: the
// server's own sign-in is not a fallback.
func ErrNoAccount(harness string) *Error {
	return errf(409, "MODEL_ACCOUNT_REQUIRED",
		"No %s account is set for you. Add your own under Settings › Personal › My coding agents "+
			"(or ask for a project default), or pick an account when you start the session.", HarnessName(harness))
}

// ToPersonal makes the server-wide or project account id the personal
// account of ownerUserID, keeping its id, method and folder (a host entry
// stays the server's own sign-in).  Defaults that named it for everyone
// (server-wide, per project) are dropped; it becomes the owner's personal
// default for its harness unless they have one.  The switching order keeps
// it (only its owner can use it now).  An account that names a server
// environment variable cannot become personal (personal keys are stored
// sealed only, AUD-04).
func (d *Data) ToPersonal(id, ownerUserID string) (Account, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" || !memberRe.MatchString(ownerUserID) {
		return Account{}, errf(400, "MODEL_ACCOUNT_OWNER", "Personal model accounts require an owner.")
	}
	idx := -1
	for i := range d.Accounts {
		if d.Accounts[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Account{}, errf(404, "MODEL_ACCOUNT_NOT_FOUND", "That model account was not found.")
	}
	a := d.Accounts[idx]
	if a.EffectiveScope() == ScopePersonal {
		return a, errf(409, "MODEL_ACCOUNT_ALREADY_PERSONAL", "%s is already a personal account.", a.Label)
	}
	if strings.TrimSpace(a.KeyEnv) != "" {
		return a, errf(409, "MODEL_ACCOUNT_KEY_ENV_PERSONAL",
			"%s reads its key from the server variable %s; personal accounts store their key encrypted. "+
				"Add the key as a new personal account instead.", a.Label, a.KeyEnv)
	}
	if strings.TrimSpace(a.APIKeySealed) != "" {
		// The key is sealed with the account id and its owner: a new owner
		// could not open it.
		return a, errf(409, "MODEL_ACCOUNT_SEALED_KEY",
			"%s holds a stored key bound to its scope; add the key as a new personal account instead.", a.Label)
	}
	a.Scope = ScopePersonal
	a.OwnerUserID = ownerUserID
	a, err := normalizeScope(a)
	if err != nil {
		return a, err
	}
	d.Accounts[idx] = a
	harness := a.Harness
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
	if len(d.Defaults) == 0 {
		d.Defaults = nil
	}
	for h, v := range d.ServerDefaults {
		if v == id {
			delete(d.ServerDefaults, h)
		}
	}
	if len(d.ServerDefaults) == 0 {
		d.ServerDefaults = nil
	}
	d.forgetProjectAccount(id) // no longer a server account a project can hold
	if d.PersonalDefault(ownerUserID, harness) == "" {
		if d.PersonalDefaults == nil {
			d.PersonalDefaults = map[string]map[string]string{}
		}
		if d.PersonalDefaults[ownerUserID] == nil {
			d.PersonalDefaults[ownerUserID] = map[string]string{}
		}
		d.PersonalDefaults[ownerUserID][harness] = id
	}
	return a, nil
}
