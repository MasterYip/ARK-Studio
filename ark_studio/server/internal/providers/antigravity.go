// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Antigravity CLI detection (2026-11-30, agy 1.5.20).  Antigravity CLI is
// Google's successor of Gemini CLI for personal accounts: one Go binary,
// `agy` (Linux and macOS: ~/.local/bin, Windows: %LOCALAPPDATA%\agy\bin).
//
//   folder   ~/.gemini (agy's "gemini dir"; another one with the hidden
//            --gemini_dir=<abs> flag), its own files in <dir>/antigravity-cli
//   sign-in  a Google login: the OS keyring, or the file
//            <dir>/antigravity-cli/antigravity-oauth-token (over SSH, or with
//            AGY_CLI_FORCE_FILE_TOKEN_STORAGE set); or a Gemini API key:
//            "modelProvider": "gemini" in <dir>/antigravity-cli/settings.json
//            (or a per-run --settings) plus GEMINI_API_KEY (the variable
//            alone does nothing)
//   models   `agy models`: "<slug>\t<name>" lines, slugs such as
//            gemini-3.8-flash-high whose last part is the effort; it needs
//            a sign-in (or the API-key setup) and the network
//
// ARK reads only whether the token file exists, never its content.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// AntigravityID is the preset id of Antigravity CLI.
const AntigravityID = "antigravity"

// AntigravityTokenFile is the sign-in file inside a gemini dir.
const AntigravityTokenFile = "antigravity-cli/antigravity-oauth-token"

// AntigravityEfforts are the --effort values of agy.
var AntigravityEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// AntigravityEffortSuffixRe matches a model slug that already encodes its effort.
var AntigravityEffortSuffixRe = regexp.MustCompile(`-(?:low|medium|high|xhigh|max)$`)

// AntigravityHasEffortSuffix reports whether modelID already encodes its reasoning effort.
func AntigravityHasEffortSuffix(modelID string) bool {
	return AntigravityEffortSuffixRe.MatchString(strings.ToLower(strings.TrimSpace(modelID)))
}

// AntigravityDir is the server's own gemini dir of agy.
func AntigravityDir(home string) string { return filepath.Join(home, ".gemini") }

// AntigravityTokenPath is the sign-in file of a gemini dir.
func AntigravityTokenPath(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(AntigravityTokenFile))
}

// AntigravitySignedIn reports a non-empty sign-in file in a gemini dir.
func AntigravitySignedIn(dir string) bool {
	fi, err := os.Stat(AntigravityTokenPath(dir))
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
}

// antigravityProvider is "modelProvider" of the folder's settings.json.
func antigravityProvider(dir string) string {
	state, raw := readJSONConfig(filepath.Join(dir, "antigravity-cli", "settings.json"))
	if state != "present" {
		return ""
	}
	data, ok := asObject(raw)
	if !ok {
		return ""
	}
	return pytext.Lower(strStrip(data.Value("modelProvider")))
}

// AntigravityLogin is the sign-in of a gemini dir (no secret).
func AntigravityLogin(dir string) LoginInfo {
	if AntigravitySignedIn(dir) {
		return LoginInfo{State: LoginSignedIn, Method: "google"}
	}
	return LoginInfo{State: LoginSignedOut}
}

// antigravityAuth is the auth record of the server's own setup.  listed:
// what `agy models` last said ("" not run, "ok", "signin" or "error").
func antigravityAuth(home, listed string) *pyjson.Object {
	dir := AntigravityDir(home)
	settings := fileLabel(filepath.Join(dir, "antigravity-cli", "settings.json"), home)
	if antigravityProvider(dir) == "gemini" {
		if pytext.Strip(os.Getenv("GEMINI_API_KEY")) != "" {
			return authRecord("authenticated", true, "api_key", []any{"env:GEMINI_API_KEY", settings},
				"Antigravity CLI uses the Gemini API key in GEMINI_API_KEY (modelProvider gemini in settings.json).")
		}
		return authRecord("unauthenticated", false, nil, []any{settings},
			"settings.json of Antigravity CLI sets modelProvider gemini, but GEMINI_API_KEY is not set.")
	}
	if AntigravitySignedIn(dir) {
		return authRecord("authenticated", true, "credentials_file",
			[]any{fileLabel(AntigravityTokenPath(dir), home)}, "Antigravity CLI login found in ~/.gemini/antigravity-cli.")
	}
	switch listed {
	case "ok":
		return authRecord("authenticated", true, "cli", []any{"cli:agy models"},
			"Antigravity CLI is signed in (agy models lists the account's models).")
	case "signin":
		return authRecord("unauthenticated", false, nil, []any{}, authDetail[AntigravityID])
	}
	return authRecord("unknown", nil, nil, []any{}, authDetail[AntigravityID])
}

var (
	antigravityModelRe  = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._:/@+-]{0,119})(?:\t+|\s{2,})(.+)$`)
	antigravitySignInRe = regexp.MustCompile(`(?i)sign in|log in|authentication required|not logged in`)
)

// AntigravityModelLines parses the output of `agy models`: [slug, name] pairs.
func AntigravityModelLines(text string) [][2]string {
	var out [][2]string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := antigravityModelRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		if id := CleanModelID(m[1]); id != "" {
			out = append(out, [2]string{id, cleanLabel(m[2], id)})
		}
	}
	return out
}

// antigravityCLIModels reads `agy models`.  The second value is the sign-in
// it shows: "ok", "signin" or "error".
func antigravityCLIModels(program string, list func([]string) RunResult) (discovery, string) {
	label := "agy models"
	method := "cli:" + label
	r := list([]string{program, "models"})
	if f := runFailure(label, r); f != "" {
		state := "error"
		if antigravitySignInRe.MatchString(r.Stdout + "\n" + r.Stderr) {
			state = "signin"
			f = label + ": not signed in"
		}
		return result(method, nil, "", "", f, false), state
	}
	var models []*pyjson.Object
	for _, m := range AntigravityModelLines(r.Stdout) {
		models = append(models, entry(m[0], "detected", "cli", m[1], nil, ""))
	}
	if len(models) == 0 {
		if antigravitySignInRe.MatchString(r.Stdout + "\n" + r.Stderr) {
			return result(method, nil, "", "", label+": not signed in", false), "signin"
		}
		return result(method, nil, "", "", label+" listed no models", false), "error"
	}
	return result(method, models, "", "", "", true), "ok"
}

// antigravityConfigModels reads the default model of agy's settings.json.
func antigravityConfigModels(home string) discovery {
	path := filepath.Join(AntigravityDir(home), "antigravity-cli", "settings.json")
	method := "config:~/.gemini/antigravity-cli/settings.json"
	state, raw := readJSONConfig(path)
	if state == "missing" {
		return result(method, nil, "", "", "", false)
	}
	data, ok := asObject(raw)
	if !ok {
		return result(method, nil, "", "", "settings.json is "+string(state), false)
	}
	def := CleanModelID(data.Value("model"))
	var models []*pyjson.Object
	if def != "" {
		models = append(models, entry(def, "detected", "config", "", nil, ""))
	}
	return result(method, models, def, "", "", false)
}

// antigravityBuiltin is the model list of agy 1.5.20 for when `agy models`
// cannot run (no sign-in yet, no network): the families with the effort
// chosen by --effort.
func antigravityBuiltin() discovery {
	var models []*pyjson.Object
	for _, m := range [][2]string{{"gemini-4-neon", "Gemini 4 Neon"}, {"gemini-4-carbon", "Gemini 4 Carbon"},
		{"gemini-4-argon", "Gemini 4 Argon"}, {"gemini-4-hydrogen", "Gemini 4 Hydrogen"},
		{"gemini-3.8-flash", "Gemini 3.8 Flash"}, {"gemini-3.1-pro", "Gemini 3.1 Pro"}} {
		models = append(models, entry(m[0], "available", "builtin", m[1], AntigravityEfforts, ""))
	}
	return result("builtin:Antigravity CLI models", models, "", "", "", false)
}
