// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Harnesses with accounts (every agent CLI that signs in or takes a key;
// the Echo demo, the local shell and an operator command have none).
//
//	harness   sign-in folder (subscription)                 key (api_key)
//	codex     CODEX_HOME = folder (auth.json)               -c model_providers.* (any variable)
//	claude    CLAUDE_CONFIG_DIR = folder                    ANTHROPIC_API_KEY / _AUTH_TOKEN, ANTHROPIC_BASE_URL
//	gemini    GEMINI_CLI_HOME = folder (.gemini/oauth_creds) GEMINI_API_KEY, GOOGLE_GEMINI_BASE_URL
//	opencode  XDG_DATA_HOME = folder (opencode/auth.json, opencode/opencode.db) one provider variable (ANTHROPIC_API_KEY, ...)
//	cursor    -                                             CURSOR_API_KEY
//	dsh       -                                             DEEPSEEK_API_KEY / TENCENTHUB_API_KEY / DSH_API_KEY
//	antigravity --gemini_dir=folder (antigravity-cli/antigravity-oauth-token)
//	                                                        GEMINI_API_KEY + --settings modelProvider gemini
//
// Antigravity CLI has no variable for its folder (antigravity.go of this
// package): HomeEnv is empty and the folder travels as an argument.
//
// Gemini CLI 0.71 resolves its home with GEMINI_CLI_HOME (os.homedir()
// otherwise) and keeps everything under <home>/.gemini; the auth type in
// settings.json (security.auth.selectedType) wins over the environment, so
// a Gemini API-key account gets a folder of its own as well, whose
// settings.json is the server's with selectedType "gemini-api-key"
// (launch.go of this package).

import "arkstudio/go/internal/compat/pyjson"

// Harness ids.
const (
	HarnessCodex    = "codex"
	HarnessClaude   = "claude"
	HarnessGemini   = "gemini"
	HarnessOpenCode = "opencode"
	HarnessCursor   = "cursor"
	HarnessDSH      = "dsh"
)

// Model list APIs of a relay or the official endpoint.
const (
	modelAPIOpenAI    = "openai"
	modelAPIAnthropic = "anthropic"
	modelAPIGemini    = "gemini"
	// modelAPIAgy: `agy models` with the account's key (antigravity.go).
	modelAPIAgy = "agy"
)

// Spec is what ARK knows about the accounts of one harness.
type Spec struct {
	ID string
	// Subscription: the harness signs in (its own folder per account).
	Subscription bool
	// HomeEnv is the variable set to the account's folder.
	HomeEnv string
	// CredDir: where the CLI keeps its sign-in inside the folder ("" =
	// the folder itself).
	CredDir string
	// DefaultDir: the server's own folder relative to the home folder
	// (refused when registering a folder); "" = the home folder itself.
	DefaultDir string
	// KeyTargets: variables the CLI reads a key from; [0] is the default.
	// More than one: the account chooses (Account.KeyKind).
	KeyTargets []string
	// BaseURLEnv: the variable of a relay ("" with BaseURL: Codex, which
	// takes it as a -c override).
	BaseURLEnv string
	BaseURL    bool
	// KeyEnvs are removed from an account's sessions (other sign-ins that
	// would win over it).
	KeyEnvs []string
	// SetupKeys: the variables the server's own setup is checked for.
	SetupKeys []string
	// SignInFiles: what sign-out removes, relative to the folder.
	SignInFiles []string
	// ModelAPI and DefaultBase: how an API-key account's models are listed
	// ("" = not listed; the manual list only).
	ModelAPI    string
	DefaultBase string
	// LoginModes: "device" / "browser" choices of the login terminal.
	LoginModes bool
	// Program is the CLI's command ("" = the harness id).
	Program string
}

var codexKeyEnvs = []string{"OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL"}
var claudeKeyEnvs = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"}
var geminiKeyEnvs = []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI",
	"GOOGLE_GENAI_USE_GCA", "GEMINI_DEFAULT_AUTH_TYPE", "GEMINI_CLI_HOME"}

var specs = map[string]Spec{
	HarnessCodex: {ID: HarnessCodex, Subscription: true, HomeEnv: "CODEX_HOME", DefaultDir: ".codex",
		KeyTargets: []string{"OPENAI_API_KEY"}, BaseURL: true, KeyEnvs: codexKeyEnvs,
		SetupKeys: []string{"OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL"}, SignInFiles: []string{"auth.json"},
		ModelAPI: modelAPIOpenAI, DefaultBase: DefaultOpenAIBase, LoginModes: true},
	HarnessClaude: {ID: HarnessClaude, Subscription: true, HomeEnv: "CLAUDE_CONFIG_DIR", DefaultDir: ".claude",
		KeyTargets: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}, BaseURLEnv: "ANTHROPIC_BASE_URL", BaseURL: true,
		KeyEnvs:     claudeKeyEnvs,
		SetupKeys:   []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_BASE_URL"},
		SignInFiles: []string{".credentials.json"}, ModelAPI: modelAPIAnthropic, DefaultBase: "https://api.anthropic.com"},
	HarnessGemini: {ID: HarnessGemini, Subscription: true, HomeEnv: "GEMINI_CLI_HOME", CredDir: ".gemini",
		KeyTargets: []string{"GEMINI_API_KEY"}, BaseURLEnv: "GOOGLE_GEMINI_BASE_URL", BaseURL: true, KeyEnvs: geminiKeyEnvs,
		SetupKeys:   []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GEMINI_BASE_URL"},
		SignInFiles: []string{".gemini/oauth_creds.json", ".gemini/google_accounts.json"},
		ModelAPI:    modelAPIGemini, DefaultBase: "https://generativelanguage.googleapis.com"},
	HarnessOpenCode: {ID: HarnessOpenCode, Subscription: true, HomeEnv: "XDG_DATA_HOME", CredDir: "opencode",
		DefaultDir: ".local/share",
		KeyTargets: []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY",
			"DEEPSEEK_API_KEY", "GROQ_API_KEY"},
		SetupKeys:   []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "DEEPSEEK_API_KEY"},
		SignInFiles: []string{"opencode/auth.json", "opencode/opencode.db", "opencode/opencode.db-wal", "opencode/opencode.db-shm"}},
	HarnessCursor: {ID: HarnessCursor, KeyTargets: []string{"CURSOR_API_KEY"}, KeyEnvs: []string{"CURSOR_API_KEY"},
		SetupKeys: []string{"CURSOR_API_KEY"}},
	HarnessDSH: {ID: HarnessDSH, KeyTargets: []string{"DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY"},
		BaseURLEnv: "DEEPSEEK_BASE_URL", BaseURL: true,
		KeyEnvs:   []string{"DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY", "DEEPSEEK_BASE_URL"},
		SetupKeys: []string{"DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY", "DEEPSEEK_BASE_URL"},
		ModelAPI:  modelAPIOpenAI, DefaultBase: "https://api.deepseek.com/v1"},
	HarnessAntigravity: {ID: HarnessAntigravity, Subscription: true, DefaultDir: AntigravityDefaultDir,
		KeyTargets: []string{"GEMINI_API_KEY"}, BaseURLEnv: "GOOGLE_GEMINI_BASE_URL", BaseURL: true,
		KeyEnvs: antigravityKeyEnvs, SetupKeys: []string{"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL"},
		SignInFiles: AntigravitySignInFiles, ModelAPI: modelAPIAgy, DefaultBase: "https://generativelanguage.googleapis.com", Program: "agy"},
}

// Harnesses lists the harnesses that can have accounts, in display order.
var Harnesses = []string{HarnessCodex, HarnessClaude, HarnessGemini, HarnessAntigravity, HarnessOpenCode, HarnessCursor, HarnessDSH}

// SpecOf is the spec of a harness.
func SpecOf(harness string) (Spec, bool) {
	s, ok := specs[harness]
	return s, ok
}

// ProgramOf is the command of a harness's CLI.
func ProgramOf(harness string) string {
	if s, ok := specs[harness]; ok && s.Program != "" {
		return s.Program
	}
	return harness
}

// Supports reports a harness that can have accounts.
func Supports(harness string) bool {
	_, ok := specs[harness]
	return ok
}

// KeyTarget is the variable an API-key account's key is passed under.
func (a Account) KeyTarget() string {
	spec, _ := SpecOf(a.Harness)
	switch {
	case a.Harness == HarnessClaude && a.KeyKind == KeyKindAuthToken:
		return "ANTHROPIC_AUTH_TOKEN"
	case a.Harness == HarnessClaude:
		return "ANTHROPIC_API_KEY"
	case len(spec.KeyTargets) > 1:
		for _, t := range spec.KeyTargets {
			if t == a.KeyKind {
				return t
			}
		}
	}
	if len(spec.KeyTargets) > 0 {
		return spec.KeyTargets[0]
	}
	return ""
}

// SpecPublic is what the settings page needs of each harness.
func SpecPublic(harness string) *pyjson.Object {
	s, _ := SpecOf(harness)
	targets := []any{}
	for _, t := range s.KeyTargets {
		targets = append(targets, t)
	}
	return pyjson.NewObject("id", s.ID, "subscription", s.Subscription, "key_targets", targets,
		"base_url", s.BaseURL, "login_modes", s.LoginModes, "lists_models", s.ModelAPI != "")
}
