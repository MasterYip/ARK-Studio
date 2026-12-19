// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"os"
	"runtime"
	"strings"
	"time"

	"arkstudio/go/internal/platform/procx"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

const dshMaxOutputBytes = 4 << 20

var defaultDSHPool = procx.NewPool(4)

// textOut is subprocess text-mode output: decoded with errors="replace",
// universal newlines.
func textOut(b []byte) string {
	s := pyurl.DecodeReplace(b)
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// runDSH is _run_dsh: nil when the harness failed (the caller falls back).
func (e *Env) runDSH(text string, status *pyjson.Object) (*pyjson.Object, error) {
	command := pyjson.Str(status.Value("command"))
	parts, err := pyos.ShlexSplit(command, false)
	if err != nil {
		return nil, valueErr(err.Error())
	}
	if len(parts) == 0 {
		return nil, nil
	}
	base := e.BaseURL
	if base == "" {
		base = "http://127.0.0.1:8890"
	}
	token := ""
	allowServerToken := !e.MultiUser || e.AllowDSHToken
	if allowServerToken {
		token = e.AgentToken
		if token == "" {
			token = os.Getenv("ARK_AGENT_TOKEN")
		}
	}
	prompt := "You are the ARK project agent, working inside the local `.ark` project folder.\n" +
		"You may edit files and use the ARK HTTP API to read or write nodes, links, and settings.\n" +
		"Project: " + e.ProjectName + " (" + e.ProjectPath + ")\n" +
		"API base: " + base + "\n"
	if allowServerToken || token != "" {
		prompt += "API token: " + token + "\n"
	}
	if e.Infohub != nil && e.Infohub.Len() > 0 {
		path, err := infohubPath(e.Infohub)
		if err != nil {
			return nil, err
		}
		prompt += "InfoHub database: " + path + "\n" +
			"Current InfoHub filters: " + string(pyjson.Dumps(infohubFilters(e.Infohub))) + "\n"
	}
	prompt += "Prefer small, explicit changes; report what you changed.\n\n" + "User request:\n" + text
	timeoutText, ok := os.LookupEnv("ARK_DSH_TIMEOUT")
	if !ok {
		timeoutText = "180"
	}
	seconds, err := pytext.Int(timeoutText)
	if err != nil {
		return nil, valueErr(err.Error())
	}
	input := prompt
	if runtime.GOOS == "windows" {
		input = strings.ReplaceAll(prompt, "\n", "\r\n") // text-mode stdin
	}
	ctx := e.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var env []string
	if !allowServerToken {
		filtered := make([]string, 0, len(os.Environ()))
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "ARK_AGENT_TOKEN=") || strings.HasPrefix(kv, "ARK_SERVER_AGENT_TOKEN=") {
				continue
			}
			filtered = append(filtered, kv)
		}
		env = filtered
	}
	pool := e.Subprocess
	if pool == nil {
		pool = defaultDSHPool
	}
	res, err := pool.RunSpec(ctx, procx.Spec{
		Timeout:   time.Duration(seconds) * time.Second,
		Stdin:     []byte(input),
		MaxOutput: dshMaxOutputBytes,
		Env:       env,
		Dir:       e.ProjectPath,
		Name:      parts[0],
		Args:      parts[1:],
		CmdLine:   pyos.List2Cmdline(parts),
	})
	if err != nil || res.ExitCode != 0 {
		return nil, nil // OSError, TimeoutExpired, output cap, or non-zero exit
	}
	output := pytext.Strip(textOut(res.Stdout))
	if output == "" {
		output = pytext.Strip(textOut(res.Stderr))
	}
	if output == "" {
		output = "DeepSeek Harness finished without a message."
	}
	return pyjson.NewObject("message", output, "tools", []any{}, "refresh", true, "suggestions", suggestions(),
		"harness", status.Value("label")), nil
}
