// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Server-side accessors for a Codex folder that signs in with a stored key
// (T-0732, D-0598): `codex login --with-api-key` writes OPENAI_API_KEY into
// auth.json, and the folder's config.toml may point model_provider at a
// relay.  CodexLogin already reports such a folder as Method "api_key" with
// the relay's public base URL; these functions hand the key itself to the
// server's own requests (model list, quota probes).  The key never goes into
// a LoginInfo, a log line, an error or any JSON.
//
// The installed CLI version (for the relay's Codex model list,
// GET {base}/models?client_version=...) comes from the catalog's own
// `<cli> --version` probe (versionProbed); nothing else runs the CLI.

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// CodexFolderKey is the stored key and the relay base URL of a Codex folder
// whose CLI signs in with a key ("" key when it signs in with ChatGPT or has
// no readable key; "" base when the folder uses OpenAI's own API).  For
// server-side requests only.
func CodexFolderKey(dir string) (key, baseURL string) {
	if dir == "" || codexAuth(dir).Method != "api_key" {
		return "", ""
	}
	state, data := readJSONStructure(filepath.Join(dir, "auth.json"))
	if state != "present" {
		return "", ""
	}
	d, ok := asObject(data)
	if !ok {
		return "", ""
	}
	key = strStrip(d.Value("OPENAI_API_KEY"))
	if key == "" {
		return "", ""
	}
	return key, codexRelayBaseURL(dir)
}

// codexRelayBaseURL is the base_url of the folder's model_provider as a
// request uses it: http(s) with a host and no user info ("" when the folder
// uses OpenAI or the URL is not usable).
func codexRelayBaseURL(dir string) string {
	state, text := readTextBounded(filepath.Join(dir, "config.toml"))
	if state != "present" {
		return ""
	}
	tables := tomlStrings(text)
	id := pytext.Strip(tables[""]["model_provider"])
	if id == "" || id == "openai" {
		return ""
	}
	raw := pytext.Strip(tables["model_providers."+id]["base_url"])
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" {
		return ""
	}
	return strings.TrimRight(raw, "/")
}

var semverRe = regexp.MustCompile(`\b(\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?)\b`)

// versionNumber is the first x.y.z of a version line ("codex-cli 0.172.0").
func versionNumber(text string) string {
	if m := semverRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

var probedVersions sync.Map // provider id -> version number

// InstalledVersion is the version number of a provider's installed CLI
// (x.y.z, "" when unknown): from the catalog's last snapshot, else one
// `<cli> --version` through the catalog's runner, kept for the process.
// It never waits for a running snapshot.
func (c *Catalog) InstalledVersion(id string) string {
	if c == nil || !versionProbed[id] {
		return ""
	}
	if c.mu.TryLock() {
		v := snapshotVersion(c.cached, id)
		c.mu.Unlock()
		if v != "" {
			probedVersions.Store(id, v)
			return v
		}
	}
	if v, ok := probedVersions.Load(id); ok {
		return v.(string)
	}
	if c.Runner == nil {
		return ""
	}
	program := resolveProgram(id)
	if program == "" {
		return ""
	}
	r := c.Runner.Version(program)
	if r.Error != "" || (r.ReturnCode != nil && *r.ReturnCode != 0) {
		return ""
	}
	v := versionNumber(SanitizeVersion(r.Stdout + " " + r.Stderr))
	if v != "" {
		probedVersions.Store(id, v)
	}
	return v
}

func snapshotVersion(snapshot *pyjson.Object, id string) string {
	if snapshot == nil {
		return ""
	}
	list, _ := snapshot.Value("providers").([]any)
	for _, raw := range list {
		item, ok := raw.(*pyjson.Object)
		if ok && item != nil && pyjson.Str(item.Value("id")) == id {
			if s, ok := item.Value("version").(string); ok {
				return versionNumber(s)
			}
		}
	}
	return ""
}
