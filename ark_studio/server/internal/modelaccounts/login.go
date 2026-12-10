// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Login modes of a Codex account: "device" (a code to enter on another
// device, `codex login --device-auth`; works on a remote server) or
// "browser" (`codex login`, which opens a page that calls back to this
// computer).  Claude Code always shows a link and asks for the code.
const (
	LoginDevice  = "device"
	LoginBrowser = "browser"
)

// LoginCommand is the sign-in of a subscription account: the CLI's
// arguments (after the program, which is the harness), the environment to
// add and the variables to remove (other sign-ins that would win).
func LoginCommand(a Account, dir, mode, proxy string) (args, env, unset []string, err error) {
	if !a.Subscription() {
		return nil, nil, nil, errf(400, "MODEL_ACCOUNT_METHOD", "Only subscription accounts sign in.")
	}
	spec, ok := SpecOf(a.Harness)
	if !ok || !spec.Subscription {
		return nil, nil, nil, errHarness()
	}
	if spec.HomeEnv != "" {
		env = []string{spec.HomeEnv + "=" + dir}
	}
	unset = append([]string(nil), spec.KeyEnvs...)
	switch a.Harness {
	case HarnessCodex:
		args = []string{"login", "--device-auth"}
		if mode == LoginBrowser {
			args = []string{"login"}
		}
	case HarnessClaude:
		args = []string{"/login"}
	case HarnessGemini:
		// Gemini CLI has no login command: its first start asks for the
		// Google sign-in.  NO_BROWSER prints the link and reads the
		// authorization code from the terminal.
		args = nil
		env = append(env, "NO_BROWSER=true", "GEMINI_DEFAULT_AUTH_TYPE="+geminiAuthGoogle, "GEMINI_CLI_TRUST_WORKSPACE=true")
	case HarnessOpenCode:
		args = []string{"auth", "login"}
	case HarnessAntigravity:
		var more []string
		args, more, unset = AntigravityLoginCommand(dir, headlessServer())
		env = append(env, more...)
	}
	pu, pe := proxyEnv(proxy, a.Proxy == ProxyDirect)
	unset = append(unset, pu...)
	for _, kv := range pe {
		env = append(env, kv[0]+"="+kv[1])
	}
	return args, env, unset, nil
}
