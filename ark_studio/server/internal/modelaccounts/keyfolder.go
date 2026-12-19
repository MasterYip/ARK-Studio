// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Key-based folders (T-0732, D-0598): a subscription account whose folder's
// CLI signs in with a stored key instead of a ChatGPT account (Codex:
// auth.json OPENAI_API_KEY, often with config.toml's model_provider pointing
// at a relay).  LoginKind already calls these KindAPIKey; this file is the
// single place that decides it for the model list and the quota probes, and
// that hands the folder's key and relay base URL to the server's own
// requests.  The key stays in this process: never logged, never in an
// error, never in JSON.
//
// Scope: Codex (D-0597) and, since T-0735 (D-0599), Claude Code: a Claude
// folder whose settings.json "env" sets ANTHROPIC_AUTH_TOKEN or
// ANTHROPIC_API_KEY (with ANTHROPIC_BASE_URL for a relay) is a key folder
// (providers.ClaudeFolderKey; the env key wins over Claude.ai credentials,
// as in Claude Code).  Its models come from {base}/v1/models (Bearer for an
// auth token, x-api-key for an API key) and its quota from the relay
// chain, never from the Claude.ai usage probe.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"arkstudio/go/internal/providers"
)

// keyFolder is what a key-based folder signs in with.
type keyFolder struct {
	key  string // the stored key: server-side requests only
	base string // the relay's base URL ("" = the harness's official API)
	kind string // Claude: KeyKindAuthToken or KeyKindAPIKey ("" for Codex)
	fp   string // fingerprint of the sign-in files (fingerprint)
}

type keyFolderEntry struct {
	fp string
	kf keyFolder
	ok bool
}

var keyFolderCache = struct {
	sync.Mutex
	m map[string]keyFolderEntry
}{m: map[string]keyFolderEntry{}}

// keyFolderFiles are the files that decide a folder's sign-in and relay.
// Claude: only settings.json decides (its env key wins over
// .credentials.json, and .claude.json's primaryApiKey is not a key folder),
// so the frequent writes to the other two do not drop the cached lists.
var keyFolderFiles = map[string][]string{
	HarnessCodex:  {"auth.json", "config.toml"},
	HarnessClaude: {"settings.json"},
}

// accountFolder is the configuration folder ARK reads for a subscription
// account (imported, ARK's own, or the server's own for a host entry).
func accountFolder(a Account) string {
	return probeDirForAccount(Root(), a)
}

// folderFingerprint changes when one of the folder's sign-in files is
// written, replaced or removed (size and modification time; no content).
func folderFingerprint(dir string, files []string) string {
	var b strings.Builder
	for _, name := range files {
		b.WriteString(name)
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
			b.WriteString(":" + strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10))
		} else {
			b.WriteString(":-")
		}
		b.WriteString(";")
	}
	return b.String()
}

// keyFolderOf reports a key-based folder and what it signs in with.
func keyFolderOf(a Account) (keyFolder, bool) {
	files, ok := keyFolderFiles[a.Harness]
	if !ok || !a.Subscription() {
		return keyFolder{}, false
	}
	dir := accountFolder(a)
	if dir == "" {
		return keyFolder{}, false
	}
	fp := folderFingerprint(dir, files)
	keyFolderCache.Lock()
	e, hit := keyFolderCache.m[dir]
	keyFolderCache.Unlock()
	if hit && e.fp == fp {
		return e.kf, e.ok
	}
	e = keyFolderEntry{fp: fp}
	if LoginKind(a.Harness, a.Method, FolderLogin(a.Harness, dir)) == KindAPIKey {
		switch a.Harness {
		case HarnessCodex:
			e.kf.key, e.kf.base = providers.CodexFolderKey(dir)
		case HarnessClaude:
			e.kf.key, e.kf.kind, e.kf.base = claudeFolderKey(dir)
		}
		e.kf.fp = fp
		e.ok = e.kf.key != ""
	}
	keyFolderCache.Lock()
	keyFolderCache.m[dir] = e
	keyFolderCache.Unlock()
	return e.kf, e.ok
}

// IsKeyFolder reports a subscription account whose folder signs in with a
// stored key (Codex, D-0597; Claude Code settings.json env, D-0599).
func IsKeyFolder(a Account) bool {
	_, ok := keyFolderOf(a)
	return ok
}

// KeyFolderBaseURL is the relay base URL of a key-based folder ("" when
// none or not a key folder).  Shown on the account row; no secret.
func KeyFolderBaseURL(a Account) string {
	kf, ok := keyFolderOf(a)
	if !ok {
		return ""
	}
	return kf.base
}

// relayAccount is the account as the API-key code paths see it: a
// key-based folder gets the folder's relay base URL (key comes from
// relayKey).  ok false for any other subscription account.
func relayAccount(a Account) (Account, keyFolder, bool) {
	if !a.Subscription() {
		return a, keyFolder{}, true
	}
	kf, ok := keyFolderOf(a)
	if !ok {
		return a, keyFolder{}, false
	}
	a.BaseURL = kf.base
	if kf.kind != "" {
		a.KeyKind = kf.kind // discover: Bearer or x-api-key
	}
	return a, kf, true
}

// relayKey is the key of an account: the folder's stored key for a key
// folder, else the account's own key (sealed or its variable).
func relayKey(a Account, kf keyFolder, getenv func(string) string) (string, error) {
	if a.Subscription() {
		return kf.key, nil
	}
	return ResolveAPIKey(a, getenv)
}

// foreignQuota reports a cached quota a key folder must not show: windows
// (or their auth error) from the ChatGPT / Claude.ai usage probes, or the
// folder's old rollouts, read before the folder signed in with a key.
func foreignQuota(a Account, q Quota) bool {
	if !IsKeyFolder(a) {
		return false
	}
	switch q.Source {
	case QuotaSourceRollout:
		return true
	case QuotaSourcePollAPI, "":
		// The relay probe answers with a credit (or unsupported) kind;
		// windows here came from the ChatGPT / Claude.ai usage probe.
		return q.Kind == QuotaKindWindow || q.Limits != nil
	}
	return false
}

// dropForeignQuota forgets such a quota so the relay probe runs at once.
func dropForeignQuota(a Account, key string) {
	if q, ok := CachedQuota(key); ok && foreignQuota(a, q) {
		ForgetQuota(key)
	}
}
