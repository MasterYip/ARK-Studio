// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// config_write.go: safe YAML serialization and admin-only CRUD for gpu_servers.yaml.
//
// Security invariants:
//   - Only org admins (or local single-user mode) may invoke these endpoints (enforced in HTTP layer).
//   - Every write passes full Validate() schema checks (rejecting credential fields, invalid hosts,
//     and non-absolute or '..'-containing adapter script paths) and round-trip ParseYAML + Validate
//     before touching disk.
//   - Writes create a .bak backup and atomically rename a 0600 temp file in the same directory.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
)

func yamlQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func yamlScalar(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if float64(int64(x)) == x {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return yamlQuote(x)
	default:
		return yamlQuote(pyjson.Str(v))
	}
}

func writeYAMLStringList(b *strings.Builder, indent, key string, list []any) {
	if len(list) == 0 {
		b.WriteString(indent + key + ": []\n")
		return
	}
	b.WriteString(indent + key + ":\n")
	for _, item := range list {
		b.WriteString(indent + "  - " + yamlScalar(item) + "\n")
	}
}

// FormatConfigYAML serializes a validated gpu_servers.yaml object using only
// the safe YAML subset accepted by ParseYAML.
func FormatConfigYAML(cfg *pyjson.Object) string {
	var b strings.Builder
	b.WriteString("enabled: " + yamlScalar(pyjson.Truthy(cfg.Value("enabled"))) + "\n")
	if ds, ok := cfg.Value("default_scope").(string); ok && ds != "" {
		b.WriteString("default_scope: " + yamlQuote(ds) + "\n")
	}
	if def, ok := cfg.Value("defaults").(*pyjson.Object); ok && def != nil {
		b.WriteString("defaults:\n")
		if v, has := def.Get("port"); has && v != nil {
			b.WriteString("  port: " + yamlScalar(v) + "\n")
		}
		if u, ok := def.Value("user").(string); ok && u != "" {
			b.WriteString("  user: " + yamlQuote(u) + "\n")
		}
		if v, has := def.Get("timeout_seconds"); has && v != nil {
			b.WriteString("  timeout_seconds: " + yamlScalar(v) + "\n")
		}
	}
	servers, _ := cfg.Value("servers").([]any)
	if len(servers) == 0 {
		b.WriteString("servers: []\n")
	} else {
		b.WriteString("servers:\n")
		for _, item := range servers {
			srv, ok := item.(*pyjson.Object)
			if !ok || srv == nil {
				continue
			}
			b.WriteString("  - name: " + yamlQuote(pyjson.Str(srv.Value("name"))) + "\n")
			if h, ok := srv.Value("host").(string); ok && h != "" {
				b.WriteString("    host: " + yamlQuote(h) + "\n")
			}
			if v, has := srv.Get("port"); has && v != nil {
				b.WriteString("    port: " + yamlScalar(v) + "\n")
			}
			if u, ok := srv.Value("user").(string); ok && u != "" {
				b.WriteString("    user: " + yamlQuote(u) + "\n")
			}
			if v, has := srv.Get("enabled"); has && v != nil {
				b.WriteString("    enabled: " + yamlScalar(v) + "\n")
			}
			if v, has := srv.Get("no_dispatch"); has && v != nil {
				b.WriteString("    no_dispatch: " + yamlScalar(v) + "\n")
			}
			if v, has := srv.Get("timeout_seconds"); has && v != nil {
				b.WriteString("    timeout_seconds: " + yamlScalar(v) + "\n")
			}
			if bk, ok := srv.Value("backend").(string); ok && bk != "" {
				b.WriteString("    backend: " + yamlQuote(bk) + "\n")
			}
			if v, has := srv.Get("gpu"); has && v != nil {
				b.WriteString("    gpu: " + yamlScalar(v) + "\n")
			}
			if sc, ok := srv.Value("scope").(string); ok && sc != "" {
				b.WriteString("    scope: " + yamlQuote(sc) + "\n")
			}
			if ow, ok := srv.Value("owner").(string); ok && ow != "" {
				b.WriteString("    owner: " + yamlQuote(ow) + "\n")
			}
			if au, ok := srv.Value("allowed_users").([]any); ok && len(au) > 0 {
				writeYAMLStringList(&b, "    ", "allowed_users", au)
			}
			if at, ok := srv.Value("allowed_teams").([]any); ok && len(at) > 0 {
				writeYAMLStringList(&b, "    ", "allowed_teams", at)
			}
			if projs, ok := srv.Value("projects").([]any); ok && len(projs) > 0 {
				writeYAMLStringList(&b, "    ", "projects", projs)
			}
			if tags, ok := srv.Value("tags").([]any); ok && len(tags) > 0 {
				writeYAMLStringList(&b, "    ", "tags", tags)
			}
			if note, ok := srv.Value("note").(string); ok && note != "" {
				b.WriteString("    note: " + yamlQuote(note) + "\n")
			}
			if bc, ok := srv.Value("backend_config").(*pyjson.Object); ok && bc != nil && len(bc.Keys()) > 0 {
				b.WriteString("    backend_config:\n")
				for _, k := range bc.Keys() {
					val := bc.Value(k)
					if val == nil {
						continue
					}
					if list, isList := val.([]any); isList {
						writeYAMLStringList(&b, "      ", k, list)
					} else {
						b.WriteString("      " + k + ": " + yamlScalar(val) + "\n")
					}
				}
			}
		}
	}
	if q, ok := cfg.Value("queue").(*pyjson.Object); ok && q != nil {
		b.WriteString("queue:\n")
		for _, k := range []string{"enabled", "state_dir", "poll_seconds", "default_timeout_minutes",
			"max_jobs_per_gpu", "max_utilization_pct", "min_free_memory_mb", "max_cpu_jobs_per_host",
			"state_ttl_days", "allow_colocation"} {
			if v, has := q.Get(k); has && v != nil {
				b.WriteString("  " + k + ": " + yamlScalar(v) + "\n")
			}
		}
		if setup, ok := q.Value("setup").(string); ok && setup != "" {
			b.WriteString("  setup: " + yamlQuote(setup) + "\n")
		}
		if pm, ok := q.Value("path_map").([]any); ok && len(pm) > 0 {
			b.WriteString("  path_map:\n")
			for _, item := range pm {
				entry, ok := item.(*pyjson.Object)
				if !ok || entry == nil {
					continue
				}
				b.WriteString("    - from: " + yamlQuote(pyjson.Str(entry.Value("from"))) + "\n")
				b.WriteString("      to: " + yamlQuote(pyjson.Str(entry.Value("to"))) + "\n")
				if srvs, ok := entry.Value("servers").([]any); ok && len(srvs) > 0 {
					writeYAMLStringList(&b, "      ", "servers", srvs)
				}
			}
		}
		if env, ok := q.Value("env").(*pyjson.Object); ok && env != nil && len(env.Keys()) > 0 {
			b.WriteString("  env:\n")
			for _, k := range env.Keys() {
				b.WriteString("    " + k + ": " + yamlQuote(pyjson.Str(env.Value(k))) + "\n")
			}
		}
	}
	return b.String()
}

func (s *Service) writeValidatedConfigLocked(cfg *pyjson.Object) (*pyjson.Object, string, error) {
	validated, err := Validate(cfg)
	if err != nil {
		var ce *ConfigError
		if errors.As(err, &ce) {
			return nil, "", &Error{400, ce.Error(), "config_invalid"}
		}
		return nil, "", err
	}
	yamlText := FormatConfigYAML(validated)
	parsed, err := ParseYAML(yamlText)
	if err != nil {
		return nil, "", &Error{500, "serialized config failed YAML parse check: " + err.Error(), "config_write_failed"}
	}
	validated, err = Validate(parsed)
	if err != nil {
		return nil, "", &Error{500, "serialized config failed schema check: " + err.Error(), "config_write_failed"}
	}
	path := s.ConfigPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, "", &Error{500, "cannot create config directory: " + err.Error(), "config_write_failed"}
	}
	mode := os.FileMode(0o600)
	if existing, err := os.ReadFile(path); err == nil {
		if fi, statErr := os.Stat(path); statErr == nil {
			mode = fi.Mode().Perm()
			if mode == 0 {
				mode = 0o600
			}
		}
		_ = os.WriteFile(path+".bak", existing, 0o600)
	}
	tmp, err := os.CreateTemp(dir, ".gpu_servers.*.tmp")
	if err != nil {
		return nil, "", &Error{500, "cannot create temp config file: " + err.Error(), "config_write_failed"}
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return nil, "", &Error{500, "cannot set config permissions: " + err.Error(), "config_write_failed"}
	}
	if _, err := tmp.WriteString(yamlText); err != nil {
		_ = tmp.Close()
		return nil, "", &Error{500, "cannot write temp config file: " + err.Error(), "config_write_failed"}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, "", &Error{500, "cannot sync temp config file: " + err.Error(), "config_write_failed"}
	}
	if err := tmp.Close(); err != nil {
		return nil, "", &Error{500, "cannot close temp config file: " + err.Error(), "config_write_failed"}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return nil, "", &Error{500, "cannot replace config file: " + err.Error(), "config_write_failed"}
	}
	cleanup = false
	return validated, path, nil
}

func adminServerView(srv, cfg *pyjson.Object, authRequired bool) *pyjson.Object {
	out := srv.Copy()
	vis := ServerEffectiveScopeFor(srv, cfg, authRequired)
	out.Set("effective_scope", vis)
	out.Set("visibility", vis)
	out.Set("backend", ServerBackend(srv))
	out.Set("gpu", ServerHasGPU(srv))
	out.Set("no_dispatch", ServerNoDispatch(srv))
	return out
}

// AdminServers returns the full editable server list from gpu_servers.yaml for
// org admins (local/default mode).
func (s *Service) AdminServers() (*pyjson.Object, error) { return s.AdminServersFor(false) }

// AdminServersFor returns the full editable server list from gpu_servers.yaml
// for org admins, computing effective_scope and visibility for authRequired.
func (s *Service) AdminServersFor(authRequired bool) (*pyjson.Object, error) {
	path := s.ConfigPath()
	present := pyos.IsFile(path)
	var cfg *pyjson.Object
	var cfgErrStr string
	if present {
		loaded, err := LoadConfig(path)
		var ce *ConfigError
		if errors.As(err, &ce) {
			cfgErrStr = ce.Error()
		} else if err != nil {
			return nil, err
		} else {
			cfg = loaded
		}
	}
	outServers := []any{}
	var defaults any
	enabled := false
	defaultScope := "all"
	if authRequired {
		defaultScope = "owner"
	}
	if cfg != nil {
		enabled = s.enabled(cfg)
		defaults = cfg.Value("defaults")
		if ds := ConfigExplicitDefaultScope(cfg); ds != "" {
			defaultScope = ds
		}
		rawServers, _ := cfg.Value("servers").([]any)
		for _, item := range rawServers {
			if srv, ok := item.(*pyjson.Object); ok && srv != nil {
				outServers = append(outServers, adminServerView(srv, cfg, authRequired))
			}
		}
	}
	return pyjson.NewObject(
		"ok", true,
		"enabled", enabled,
		"default_scope", defaultScope,
		"config_path", path,
		"config_present", present,
		"config_error", errOrNil(cfgErrStr),
		"defaults", defaults,
		"servers", outServers,
		"count", int64(len(outServers)),
		"checked_at", clock.UTCNow(),
	), nil
}

func parseStringListArg(v any) []any {
	var out []any
	switch x := v.(type) {
	case string:
		for _, p := range strings.Split(x, ",") {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
	case []any:
		out = x
	}
	return out
}

func normalizeJSONInt(v any) any {
	switch x := v.(type) {
	case float64:
		if float64(int64(x)) == x {
			return int64(x)
		}
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	}
	return v
}

func (s *Service) loadOrInitEditableConfigLocked() (*pyjson.Object, error) {
	path := s.ConfigPath()
	if !pyos.IsFile(path) {
		return Validate(pyjson.NewObject(
			"enabled", true,
			"defaults", pyjson.NewObject("port", int64(22), "user", "", "timeout_seconds", int64(8)),
			"servers", []any{},
		))
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		var ce *ConfigError
		if errors.As(err, &ce) {
			return nil, &Error{422, "GPU server list is invalid: " + ce.Error(), "config_invalid"}
		}
		return nil, err
	}
	return cfg, nil
}

// UpsertServer adds or updates one compute server entry in gpu_servers.yaml,
// validates it strictly, atomically saves the file, and kicks off a background
// warmup probe when enabled.
func (s *Service) UpsertServer(body *pyjson.Object) (*pyjson.Object, error) {
	if body == nil {
		return nil, &Error{400, "request body must be a JSON object", "invalid_request"}
	}
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()

	cfg, err := s.loadOrInitEditableConfigLocked()
	if err != nil {
		return nil, err
	}
	origName := pytext.Strip(strField(body, "original_name"))
	name := pytext.Strip(strField(body, "name"))
	if name == "" {
		return nil, &Error{400, "server name is required", "invalid_request"}
	}
	rawServers, _ := cfg.Value("servers").([]any)
	matchIdx := -1
	lookup := origName
	if lookup == "" {
		lookup = name
	}
	for i, item := range rawServers {
		if srv, ok := item.(*pyjson.Object); ok && srv != nil {
			if pyjson.Str(srv.Value("name")) == lookup {
				matchIdx = i
				break
			}
		}
	}

	var prev *pyjson.Object
	if matchIdx >= 0 {
		prev = rawServers[matchIdx].(*pyjson.Object)
	}
	next := pyjson.NewObject("name", name)
	if prev != nil {
		// Preserve fields not explicitly sent on edit unless overridden below.
		for _, k := range prev.Keys() {
			next.Set(k, prev.Value(k))
		}
		next.Set("name", name)
	}

	if v, ok := body.Get("backend"); ok && v != nil {
		bk := strings.TrimSpace(pyjson.Str(v))
		if bk != "" {
			next.Set("backend", bk)
		}
	}
	backend := ServerBackend(next)

	if v, ok := body.Get("host"); ok {
		h := strings.TrimSpace(pyjson.Str(orEmpty(v)))
		if h == "" {
			next.Delete("host")
		} else {
			next.Set("host", h)
		}
	}
	if v, ok := body.Get("port"); ok {
		nv := normalizeJSONInt(v)
		if nv == nil || nv == "" {
			next.Delete("port")
		} else {
			next.Set("port", nv)
		}
	}
	if v, ok := body.Get("user"); ok {
		u := strings.TrimSpace(pyjson.Str(orEmpty(v)))
		next.Set("user", u)
	}
	if v, ok := body.Get("timeout_seconds"); ok {
		nv := normalizeJSONInt(v)
		if nv == nil || nv == "" {
			next.Delete("timeout_seconds")
		} else {
			next.Set("timeout_seconds", nv)
		}
	}
	if v, ok := body.Get("enabled"); ok && v != nil {
		next.Set("enabled", v)
	} else if prev == nil {
		next.Set("enabled", true)
	}
	if v, ok := body.Get("no_dispatch"); ok {
		if v == nil {
			next.Delete("no_dispatch")
		} else {
			next.Set("no_dispatch", v)
		}
	}
	if v, ok := body.Get("gpu"); ok {
		if v == nil {
			next.Delete("gpu")
		} else {
			next.Set("gpu", v)
		}
	}
	if v, ok := body.Get("note"); ok {
		next.Set("note", pyjson.Str(orEmpty(v)))
	}
	if v, ok := body.Get("tags"); ok {
		switch x := v.(type) {
		case nil:
			next.Set("tags", []any{})
		case string:
			parts := []any{}
			for _, p := range strings.Split(x, ",") {
				if t := strings.TrimSpace(p); t != "" {
					parts = append(parts, t)
				}
			}
			next.Set("tags", parts)
		default:
			next.Set("tags", x)
		}
	}
	// Optional personal owner / user & team allowlists.
	if v, ok := body.Get("owner"); ok {
		ow := strings.TrimSpace(pyjson.Str(orEmpty(v)))
		if ow == "" {
			next.Delete("owner")
		} else {
			next.Set("owner", ow)
		}
	}
	if v, ok := body.Get("allowed_users"); ok {
		if v == nil {
			next.Delete("allowed_users")
		} else if list := parseStringListArg(v); len(list) == 0 {
			next.Delete("allowed_users")
		} else {
			next.Set("allowed_users", list)
		}
	}
	if v, ok := body.Get("allowed_teams"); ok {
		if v == nil {
			next.Delete("allowed_teams")
		} else if list := parseStringListArg(v); len(list) == 0 {
			next.Delete("allowed_teams")
		} else {
			next.Set("allowed_teams", list)
		}
	}
	// Visibility scope handling: "owner", "users", "projects", "project", or "all".
	if v, ok := body.Get("scope"); ok && v != nil {
		scMode := strings.ToLower(strings.TrimSpace(pyjson.Str(v)))
		switch scMode {
		case "", "all":
			next.Set("scope", "all")
			next.Delete("projects")
		case "owner":
			next.Set("scope", "owner")
			next.Delete("projects")
			next.Delete("allowed_users")
			next.Delete("allowed_teams")
		case "users":
			next.Set("scope", "users")
			next.Delete("projects")
		case "project":
			next.Set("scope", "project")
			next.Delete("projects")
			next.Delete("allowed_users")
			next.Delete("allowed_teams")
		case "projects":
			next.Set("scope", "projects")
			next.Delete("allowed_users")
			next.Delete("allowed_teams")
			projsRaw, _ := body.Get("projects")
			projs := parseStringListArg(projsRaw)
			if len(projs) == 0 {
				return nil, &Error{400, "projects list is required when scope is 'projects'", "invalid_request"}
			}
			next.Set("projects", projs)
		default:
			return nil, &Error{400, fmt.Sprintf("invalid scope %q (expected owner, users, projects, project or all)", scMode), "invalid_request"}
		}
	} else if v, ok := body.Get("projects"); ok {
		if v == nil {
			next.Delete("projects")
		} else {
			next.Set("projects", parseStringListArg(v))
		}
	}
	if v, ok := body.Get("backend_config"); ok {
		if v == nil {
			next.Delete("backend_config")
		} else if m, isObj := v.(*pyjson.Object); isObj {
			clean := pyjson.NewObject()
			for _, k := range m.Keys() {
				val := m.Value(k)
				if val == nil || val == "" {
					continue
				}
				if k == "timeout_seconds" {
					val = normalizeJSONInt(val)
					if val == nil {
						continue
					}
				}
				clean.Set(k, val)
			}
			if len(clean.Keys()) == 0 {
				next.Delete("backend_config")
			} else {
				next.Set("backend_config", clean)
			}
		} else {
			next.Set("backend_config", v)
		}
	} else if prev != nil && ServerBackend(prev) != backend {
		next.Delete("backend_config")
	}

	updatedServers := make([]any, len(rawServers))
	copy(updatedServers, rawServers)
	if matchIdx >= 0 {
		updatedServers[matchIdx] = next
	} else {
		updatedServers = append(updatedServers, next)
	}
	cfg.Set("servers", updatedServers)
	if v, ok := body.Get("enable_gpu"); ok && v != nil {
		cfg.Set("enabled", pyjson.Truthy(v))
	} else if !pyjson.Truthy(cfg.Value("enabled")) && len(updatedServers) > 0 {
		// Automatically enable GPU probing when an admin adds a compute server via GUI.
		cfg.Set("enabled", true)
	}

	validated, path, err := s.writeValidatedConfigLocked(cfg)
	if err != nil {
		return nil, err
	}
	if origName != "" && origName != name {
		s.evictServerCache(origName)
	}
	var saved *pyjson.Object
	valServers, _ := validated.Value("servers").([]any)
	outServers := make([]any, 0, len(valServers))
	for _, item := range valServers {
		srv := item.(*pyjson.Object)
		view := adminServerView(srv, validated, false)
		outServers = append(outServers, view)
		if pyjson.Str(srv.Value("name")) == name {
			saved = srv
		}
	}
	if saved != nil {
		if serverEnabled(saved) && s.enabled(validated) {
			s.WarmupAsync(name)
		} else if !serverEnabled(saved) {
			s.evictServerCache(name)
		}
	}
	var savedView any
	if saved != nil {
		savedView = adminServerView(saved, validated, false)
	}
	return pyjson.NewObject(
		"ok", true,
		"enabled", s.enabled(validated),
		"default_scope", ConfigDefaultScope(validated),
		"config_path", path,
		"server", savedView,
		"servers", outServers,
		"count", int64(len(outServers)),
	), nil
}

// ToggleServer enables or disables an existing server in gpu_servers.yaml.
func (s *Service) ToggleServer(body *pyjson.Object) (*pyjson.Object, error) {
	if body == nil {
		return nil, &Error{400, "request body must be a JSON object", "invalid_request"}
	}
	name := pytext.Strip(strField(body, "name"))
	if name == "" {
		return nil, &Error{400, "server name is required", "invalid_request"}
	}
	s.configWriteMu.Lock()
	defer s.configWriteMu.Unlock()

	cfg, err := s.loadOrInitEditableConfigLocked()
	if err != nil {
		return nil, err
	}
	rawServers, _ := cfg.Value("servers").([]any)
	idx := -1
	for i, item := range rawServers {
		if srv, ok := item.(*pyjson.Object); ok && pyjson.Str(srv.Value("name")) == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, &Error{404, "GPU server " + pyjson.Repr(name) + " not found", "server_not_found"}
	}
	srv := rawServers[idx].(*pyjson.Object).Copy()
	var nextEnabled bool
	if v, ok := body.Get("enabled"); ok && v != nil {
		b, okBool := v.(bool)
		if !okBool {
			return nil, &Error{400, "enabled must be true or false", "invalid_request"}
		}
		nextEnabled = b
	} else {
		nextEnabled = !serverEnabled(srv)
	}
	srv.Set("enabled", nextEnabled)
	updatedServers := make([]any, len(rawServers))
	copy(updatedServers, rawServers)
	updatedServers[idx] = srv
	cfg.Set("servers", updatedServers)

	validated, path, err := s.writeValidatedConfigLocked(cfg)
	if err != nil {
		return nil, err
	}
	if nextEnabled && s.enabled(validated) {
		s.WarmupAsync(name)
	} else if !nextEnabled {
		s.evictServerCache(name)
	}
	valServers, _ := validated.Value("servers").([]any)
	var savedView any
	outServers := make([]any, 0, len(valServers))
	for _, item := range valServers {
		sv := item.(*pyjson.Object)
		view := adminServerView(sv, validated, false)
		outServers = append(outServers, view)
		if pyjson.Str(sv.Value("name")) == name {
			savedView = view
		}
	}
	return pyjson.NewObject(
		"ok", true,
		"enabled", s.enabled(validated),
		"config_path", path,
		"server", savedView,
		"servers", outServers,
		"count", int64(len(outServers)),
	), nil
}
