package server

// Settings › Server (Go only): what the machine ARK runs on provides,
// read-only.
//
//   GET /api/server/settings
//
//   {assistant: {base_url, model, reasoning_effort, timeout, sources:
//                {field: "file"|"env"|"default"}, env_names: {field: name},
//                has_key, key_source: "file"|"env"|"none", key_env, file,
//                file_present},
//    environment: {mode, platform, version, private_dir, projects_root,
//                  proxy_var, key_envs: [{name, set}]}}
//
// assistant is the global Assistant layer (assistant.json in the private
// folder and the DEEPSEEK_* variables), the last fallback after a person's
// and a project's settings.  key_envs are the variables a project's
// Assistant may name as its key, and whether this process has each one.
// For the people who run the server (requireServerOperator: local mode,
// organization admins and owners).  No secret value is returned: keys only
// say whether they exist and where they come from.

import (
	"os"
	"runtime"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/settings"
)

const serverSettingsPath = "/api/server/settings"

var serverSettingsGoOnly = []PortedRoute{{"goonly:exact:" + serverSettingsPath, "GET,HEAD"}}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, serverSettingsGoOnly...) }

// serverSettingsGet answers GET /api/server/settings.
func (c *reqCtx) serverSettingsGet() error {
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	layer, err := assistcfg.Describe()
	if err != nil {
		return err
	}
	sources, envNames := pyjson.NewObject(), pyjson.NewObject()
	for _, key := range []string{"base_url", "model", "reasoning_effort", "timeout"} {
		sources.Set(key, layer.Sources[key])
		envNames.Set(key, layer.EnvNames[key])
	}
	assistant := pyjson.NewObject()
	for _, key := range layer.Values.Keys() {
		assistant.Set(key, layer.Values.Value(key))
	}
	assistant.Set("sources", sources).Set("env_names", envNames).Set("has_key", layer.HasKey).
		Set("key_source", layer.KeySource).Set("key_env", layer.KeyEnv).
		Set("file", layer.File).Set("file_present", layer.FilePresent)
	keys := []any{}
	for _, name := range settings.ProjectKeyEnvs() {
		keys = append(keys, pyjson.NewObject("name", name, "set", strings.TrimSpace(os.Getenv(name)) != ""))
	}
	mode := "server"
	if c.app.Auth() == nil {
		mode = "local"
	}
	environment := pyjson.NewObject("mode", mode, "platform", runtime.GOOS, "version", c.app.Cfg.ReleaseVersion,
		"private_dir", assistcfg.PrivateDir(), "projects_root", c.app.Root, "proxy_var", setupProxyVar(),
		"key_envs", keys)
	c.ok(pyjson.NewObject("assistant", assistant, "environment", environment))
	return nil
}
