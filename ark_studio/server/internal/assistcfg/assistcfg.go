// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package assistcfg ports assistant_config.py: the private assistant/LLM
// configuration ($ARK_PRIVATE_DIR/assistant.json, environment fallbacks).
package assistcfg

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
)

const (
	DefaultBaseURL         = "https://tokenhub.tencentmaas.com/v1"
	DefaultModel           = "deepseek-v4.1-flash-1017"
	DefaultReasoningEffort = "high"
	DefaultTimeout         = int64(300)

	PermissionReadOnly    = "read_only"
	PermissionReadWrite   = "read_write"
	PermissionFullAccess  = "full_access"
	DefaultPermissionMode = PermissionReadWrite
)

// ValidPermissionMode reports whether v is an accepted Assistant permission_mode.
func ValidPermissionMode(v string) bool {
	switch pytext.Lower(strip(v)) {
	case PermissionReadOnly, PermissionReadWrite, PermissionFullAccess:
		return true
	}
	return false
}

// NormalizePermissionMode canonicalizes an Assistant permission_mode value,
// defaulting to read_write when empty or unrecognized.
func NormalizePermissionMode(v string) string {
	s := pytext.Lower(strip(v))
	if ValidPermissionMode(s) {
		return s
	}
	return DefaultPermissionMode
}

func strip(s string) string { return pytext.Strip(s) }

// EnvValue is _env_value: os.environ, then (Windows) the registry.
func EnvValue(name string) string {
	if v := strip(os.Getenv(name)); v != "" {
		return v
	}
	return registryEnv(name)
}

// PrivateDir is assistant_config.private_dir().
func PrivateDir() string {
	if v := EnvValue("ARK_PRIVATE_DIR"); v != "" {
		return pyos.ExpandUser(v)
	}
	return filepath.Join(pyos.Home(), ".ark")
}

// ConfigPath is assistant_config.config_path().
func ConfigPath() string { return filepath.Join(PrivateDir(), "assistant.json") }

func fileValues() *pyjson.Object {
	raw, err := os.ReadFile(ConfigPath())
	if err != nil || !utf8.Valid(raw) {
		return pyjson.NewObject()
	}
	v, err := pyjson.Loads(string(raw))
	if o, ok := v.(*pyjson.Object); ok && err == nil {
		return o
	}
	return pyjson.NewObject()
}

// Error is a Python exception raised while reading the configuration
// (ValueError / TypeError / OverflowError of int()).
type Error struct {
	Type, Message string
}

func (e *Error) Error() string { return e.Message }

func orStr(v any, fallback string) string {
	if pyjson.Truthy(v) {
		return pyjson.Str(v)
	}
	return fallback
}

// PyInt is int(v) for a decoded JSON value or a str.
func PyInt(v any) (int64, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case int64:
		return x, nil
	case float64:
		if math.IsInf(x, 0) {
			return 0, &Error{"OverflowError", "cannot convert float infinity to integer"}
		}
		if math.IsNaN(x) {
			return 0, &Error{"ValueError", "cannot convert float NaN to integer"}
		}
		return int64(x), nil
	case string:
		n, err := pytext.Int(x)
		if err != nil {
			return 0, &Error{"ValueError", err.Error()}
		}
		return n, nil
	}
	name := "NoneType"
	switch v.(type) {
	case []any:
		name = "list"
	case *pyjson.Object:
		name = "dict"
	}
	if v != nil && name == "NoneType" {
		name = "int"
	}
	return 0, &Error{"TypeError", "int() argument must be a string, a bytes-like object or a real number, not '" + name + "'"}
}

// Load is assistant_config.load().
func Load() (*pyjson.Object, error) {
	fv := fileValues()
	envKey := EnvValue("DEEPSEEK_API_KEY")
	if envKey == "" {
		envKey = EnvValue("ARK_DEEPSEEK_API_KEY")
	}
	apiKey := envKey
	if fv.Has("api_key") {
		apiKey = orStr(fv.Value("api_key"), "")
	}
	base := strings.TrimRight(orStr(fv.Value("base_url"), orStr(EnvValue("DEEPSEEK_BASE_URL"), DefaultBaseURL)), "/")
	model := orStr(fv.Value("model"), orStr(EnvValue("DEEPSEEK_MODEL"), DefaultModel))
	effort := pytext.Lower(orStr(fv.Value("reasoning_effort"), orStr(EnvValue("DEEPSEEK_REASONING_EFFORT"), DefaultReasoningEffort)))
	permMode := NormalizePermissionMode(orStr(fv.Value("permission_mode"), orStr(EnvValue("ARK_ASSISTANT_PERMISSION_MODE"), DefaultPermissionMode)))
	var timeoutV any = DefaultTimeout
	if t := fv.Value("timeout"); pyjson.Truthy(t) {
		timeoutV = t
	} else if e := EnvValue("DEEPSEEK_TIMEOUT"); e != "" {
		timeoutV = e
	}
	timeout, err := PyInt(timeoutV)
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject("api_key", apiKey, "base_url", base, "model", model,
		"reasoning_effort", effort, "timeout", timeout, "permission_mode", permMode), nil
}

// Layer describes where each value of the global Assistant layer comes from,
// for Settings › Server (read-only): "file" (assistant.json), "env" (the
// named environment variable) or "default".  It never returns the key.
type Layer struct {
	Values      *pyjson.Object    // base_url, model, reasoning_effort, timeout
	Sources     map[string]string // field -> file | env | default
	EnvNames    map[string]string // field -> the environment variable read
	HasKey      bool
	KeySource   string // file | env | none
	KeyEnv      string // the variable the key came from (KeySource "env")
	File        string // assistant.json path
	FilePresent bool
}

var layerEnv = map[string]string{"base_url": "DEEPSEEK_BASE_URL", "model": "DEEPSEEK_MODEL",
	"reasoning_effort": "DEEPSEEK_REASONING_EFFORT", "timeout": "DEEPSEEK_TIMEOUT",
	"permission_mode": "ARK_ASSISTANT_PERMISSION_MODE"}

// Describe reports the global layer as Load resolves it.
func Describe() (Layer, error) {
	loaded, err := Load()
	if err != nil {
		return Layer{}, err
	}
	fv := fileValues()
	_, statErr := os.Stat(ConfigPath())
	out := Layer{Values: pyjson.NewObject(), Sources: map[string]string{}, EnvNames: map[string]string{},
		File: ConfigPath(), FilePresent: statErr == nil, KeySource: "none"}
	for _, key := range []string{"base_url", "model", "reasoning_effort", "timeout", "permission_mode"} {
		out.Values.Set(key, loaded.Value(key))
		out.EnvNames[key] = layerEnv[key]
		switch {
		case pyjson.Truthy(fv.Value(key)):
			out.Sources[key] = "file"
		case EnvValue(layerEnv[key]) != "":
			out.Sources[key] = "env"
		default:
			out.Sources[key] = "default"
		}
	}
	if pyjson.Truthy(loaded.Value("api_key")) {
		out.HasKey = true
		if fv.Has("api_key") {
			out.KeySource = "file"
		} else {
			out.KeySource = "env"
			out.KeyEnv = "DEEPSEEK_API_KEY"
			if EnvValue("DEEPSEEK_API_KEY") == "" {
				out.KeyEnv = "ARK_DEEPSEEK_API_KEY"
			}
		}
	}
	return out, nil
}

var validReasoningEfforts = map[string]bool{
	"none": true, "minimal": true, "low": true, "medium": true, "high": true, "max": true, "xhigh": true,
}

// Save updates $ARK_PRIVATE_DIR/assistant.json atomically (0600 permissions),
// preserving unknown fields. Empty string values clear that override from the
// file so it falls back to environment variables or defaults. api_key is only
// modified when non-empty or when clear_api_key is true.
func Save(patch *pyjson.Object) error {
	if patch == nil {
		return nil
	}
	cur := fileValues()
	if patch.Has("base_url") {
		v := strings.TrimRight(strip(pyjson.Str(patch.Value("base_url"))), "/")
		if v == "" {
			cur.Delete("base_url")
		} else {
			if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
				return &Error{"ValueError", "base_url must start with http:// or https://"}
			}
			cur.Set("base_url", v)
		}
	}
	if patch.Has("model") {
		v := strip(pyjson.Str(patch.Value("model")))
		if v == "" {
			cur.Delete("model")
		} else {
			cur.Set("model", v)
		}
	}
	if patch.Has("reasoning_effort") {
		v := pytext.Lower(strip(pyjson.Str(patch.Value("reasoning_effort"))))
		if v == "" {
			cur.Delete("reasoning_effort")
		} else {
			if !validReasoningEfforts[v] {
				return &Error{"ValueError", fmt.Sprintf("invalid reasoning_effort %q", v)}
			}
			cur.Set("reasoning_effort", v)
		}
	}
	if patch.Has("permission_mode") {
		raw := patch.Value("permission_mode")
		v := ""
		if raw != nil {
			v = pytext.Lower(strip(pyjson.Str(raw)))
		}
		if v == "" {
			cur.Delete("permission_mode")
		} else {
			if !ValidPermissionMode(v) {
				return &Error{"ValueError", fmt.Sprintf("invalid permission_mode %q (must be read_only, read_write, or full_access)", v)}
			}
			cur.Set("permission_mode", v)
		}
	}
	if patch.Has("timeout") {
		raw := patch.Value("timeout")
		if raw == nil || strip(pyjson.Str(raw)) == "" {
			cur.Delete("timeout")
		} else {
			n, err := PyInt(raw)
			if err != nil {
				return err
			}
			if n < 5 || n > 600 {
				return &Error{"ValueError", "timeout must be between 5 and 600 seconds"}
			}
			cur.Set("timeout", n)
		}
	}
	if pyjson.Truthy(patch.Value("clear_api_key")) {
		cur.Delete("api_key")
	} else if patch.Has("api_key") {
		v := strip(pyjson.Str(patch.Value("api_key")))
		if v != "" {
			cur.Set("api_key", v)
		}
	}
	path := ConfigPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	encoded := pyjson.DumpsIndent(cur, 2)
	tmp, err := os.CreateTemp(dir, ".assistant-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(encoded, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
