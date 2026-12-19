// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// GPU server configuration schema validators and Validate entrypoint (split from config.go).

import (
	"fmt"
	"math/big"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ---------------------------------------------------------------- schema

func cfgIsInt(v any) bool {
	switch v.(type) {
	case int, int64, *big.Int:
		return true
	}
	return false
}

func cfgIsNumber(v any) bool {
	if _, ok := v.(float64); ok {
		return true
	}
	return cfgIsInt(v)
}

// get is dict.get(key, def).
func cfgGet(o *pyjson.Object, key string, def any) any {
	if v, ok := o.Get(key); ok {
		return v
	}
	return def
}

func cfgRequireMapping(v any, label string) (*pyjson.Object, error) {
	o, ok := v.(*pyjson.Object)
	if !ok || o == nil {
		return nil, cfgErr("%s must be a mapping", label)
	}
	return o, nil
}

func cfgCheckFields(v *pyjson.Object, allowed []string, label string) error {
	for _, k := range v.Keys() {
		if !cfgContains(allowed, k) {
			if label != "config" {
				return cfgErr("unknown field %s.%s", label, k)
			}
			return cfgErr("unknown field %s", k)
		}
	}
	return nil
}

func cfgBoolean(v any, label string) (bool, error) {
	if b, ok := v.(bool); ok {
		return b, nil
	}
	return false, cfgErr("%s must be true or false", label)
}

func cfgInteger(v any, label string, low, high int64) (int64, error) {
	if !cfgIsInt(v) {
		return 0, cfgErr("%s must be an integer", label)
	}
	var n int64
	inRange := false
	switch x := v.(type) {
	case int:
		n, inRange = int64(x), true
	case int64:
		n, inRange = x, true
	case *big.Int:
		if x.IsInt64() {
			n, inRange = x.Int64(), true
		}
	}
	if !inRange || n < low || n > high {
		return 0, cfgErr("%s must be between %d and %d", label, low, high)
	}
	return n, nil
}

func cfgText(v any, label string, limit int, allowEmpty bool) (string, error) {
	if v == nil && allowEmpty {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", cfgErr("%s must be a string", label)
	}
	s = pytext.Strip(s)
	if s == "" && !allowEmpty {
		return "", cfgErr("%s is required", label)
	}
	if pytext.Len(s) > limit {
		return "", cfgErr("%s must be at most %d characters", label, limit)
	}
	if cfgHasControl(s) {
		return "", cfgErr("%s must not contain control characters", label)
	}
	return s, nil
}

func cfgHost(v any, label string) (string, error) {
	h, err := cfgText(v, label, 253, false)
	if err != nil {
		return "", err
	}
	if !(hostRE.MatchString(h) || hostV6RE.MatchString(h)) {
		return "", cfgErr("%s must be a plain hostname or IP address (no spaces, user@, URLs or shell characters)", label)
	}
	return h, nil
}

func cfgUser(v any, label string) (string, error) {
	u, err := cfgText(v, label, 32, true)
	if err != nil {
		return "", err
	}
	if u != "" && !userRE.MatchString(u) {
		return "", cfgErr("%s must contain only letters, digits, dot, dash or underscore", label)
	}
	return u, nil
}

func cfgName(v any, label string) (string, error) {
	n, err := cfgText(v, label, 60, false)
	if err != nil {
		return "", err
	}
	if !nameRE.MatchString(n) {
		return "", cfgErr("%s must use letters, digits, dot, dash or underscore", label)
	}
	return n, nil
}

func cfgTags(v any, label string) ([]any, error) {
	if v == nil {
		return []any{}, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, cfgErr("%s must be a list of short strings", label)
	}
	if len(list) > 12 {
		return nil, cfgErr("%s can have at most 12 tags", label)
	}
	out := []any{}
	seen := map[string]bool{}
	for _, item := range list {
		if cfgIsNumber(item) {
			item = pyjson.Str(item)
		}
		tag, err := cfgText(item, label, 40, false)
		if err != nil {
			return nil, err
		}
		if !tagRE.MatchString(tag) {
			return nil, cfgErr("%s tag %s may only use letters, digits, '.', ':', '-' or '_'", label, pyjson.Repr(tag))
		}
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out, nil
}

func cfgScope(v any, label string) (string, error) {
	s, err := cfgText(v, label, 20, false)
	if err != nil {
		return "", err
	}
	s = pytext.Lower(s)
	if !cfgContains(validScopes, s) {
		return "", cfgErr("%s must be one of %s", label, strings.Join(validScopes, ", "))
	}
	return s, nil
}

func cfgProjects(v any, label string) ([]any, error) {
	return cfgIdentifierList(v, label, "project ids")
}

func cfgIdentifierList(v any, label, noun string) ([]any, error) {
	if v == nil {
		return []any{}, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, cfgErr("%s must be a list of %s", label, noun)
	}
	if len(list) > 64 {
		return nil, cfgErr("%s can have at most 64 items", label)
	}
	out := []any{}
	seen := map[string]bool{}
	for _, item := range list {
		val, err := cfgText(item, label, 120, false)
		if err != nil {
			return nil, err
		}
		k := pytext.Lower(val)
		if !seen[k] {
			seen[k] = true
			out = append(out, val)
		}
	}
	return out, nil
}

func cfgOwner(v any, label string) (string, error) {
	return cfgText(v, label, 64, true)
}

func cfgAbsNoDotDot(p string) bool {
	if !strings.HasPrefix(p, "/") {
		return false
	}
	return !cfgContains(strings.Split(p, "/"), "..")
}

func cfgQueue(value any) (*pyjson.Object, error) {
	if !pyjson.Truthy(value) {
		value = pyjson.NewObject()
	}
	raw, err := cfgRequireMapping(value, "queue")
	if err != nil {
		return nil, err
	}
	if err := cfgCheckFields(raw, queueFields, "queue"); err != nil {
		return nil, err
	}
	stateDir, err := cfgText(cfgGet(raw, "state_dir", "/tmp/ark-gpu-queue"), "queue.state_dir", 240, false)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(stateDir, "/") {
		return nil, cfgErr("queue.state_dir must be an absolute POSIX path")
	}
	if cfgContains(strings.Split(stateDir, "/"), "..") {
		return nil, cfgErr("queue.state_dir must not contain '..'")
	}
	setup, err := cfgText(cfgGet(raw, "setup", ""), "queue.setup", 2000, true)
	if err != nil {
		return nil, err
	}
	envRaw := raw.Value("env")
	if !pyjson.Truthy(envRaw) {
		envRaw = pyjson.NewObject()
	}
	envMap, err := cfgRequireMapping(envRaw, "queue.env")
	if err != nil {
		return nil, err
	}
	env := pyjson.NewObject()
	for _, key := range envMap.Keys() {
		value := envMap.Value(key)
		if !envKeyRE.MatchString(key) {
			return nil, cfgErr("queue.env keys must be environment variable names")
		}
		var s string
		switch x := value.(type) {
		case bool:
			s = "0"
			if x {
				s = "1"
			}
		case string:
			s = x
		default:
			if !cfgIsNumber(value) {
				return nil, cfgErr("queue.env.%s must be a string", key)
			}
			s = pyjson.Str(value)
		}
		if cfgHasControl(s) || pytext.Len(s) > 500 {
			return nil, cfgErr("queue.env.%s must be a short single-line value", key)
		}
		env.Set(key, s)
	}
	mapsRaw := raw.Value("path_map")
	if !pyjson.Truthy(mapsRaw) {
		mapsRaw = []any{}
	}
	maps, ok := mapsRaw.([]any)
	if !ok {
		return nil, cfgErr("queue.path_map must be a list")
	}
	pathMap := []any{}
	for i, itemRaw := range maps {
		index := i + 1
		label := fmt.Sprintf("queue.path_map[%d]", index)
		item, err := cfgRequireMapping(itemRaw, label)
		if err != nil {
			return nil, err
		}
		if err := cfgCheckFields(item, pathMapFields, label); err != nil {
			return nil, err
		}
		source, err := cfgText(item.Value("from"), label+".from", 240, false)
		if err != nil {
			return nil, err
		}
		target, err := cfgText(item.Value("to"), label+".to", 240, false)
		if err != nil {
			return nil, err
		}
		for _, pair := range [][2]string{{"from", source}, {"to", target}} {
			if !cfgAbsNoDotDot(pair[1]) {
				return nil, cfgErr("%s.%s must be an absolute path without '..'", label, pair[0])
			}
		}
		serversRaw := item.Value("servers")
		if !pyjson.Truthy(serversRaw) {
			serversRaw = []any{}
		}
		list, ok := serversRaw.([]any)
		if !ok {
			return nil, cfgErr("%s.servers must be a list", label)
		}
		servers := []any{}
		for _, n := range list {
			if s := pytext.Strip(pyjson.Str(n)); s != "" {
				servers = append(servers, s)
			}
		}
		pathMap = append(pathMap, pyjson.NewObject(
			"from", strings.TrimRight(source, "/"),
			"to", strings.TrimRight(target, "/"),
			"servers", servers))
	}
	enabled, err := cfgBoolean(cfgGet(raw, "enabled", false), "queue.enabled")
	if err != nil {
		return nil, err
	}
	ints := []struct {
		key       string
		def       int64
		low, high int64
	}{
		{"poll_seconds", 5, 1, 300},
		{"default_timeout_minutes", 240, 1, 1440},
		{"max_jobs_per_gpu", 0, 0, 16},
		{"max_utilization_pct", 10, 0, 100},
		{"min_free_memory_mb", 1024, 0, 1_000_000},
	}
	out := pyjson.NewObject("enabled", enabled, "state_dir", stateDir)
	for _, spec := range ints {
		n, err := cfgInteger(cfgGet(raw, spec.key, spec.def), "queue."+spec.key, spec.low, spec.high)
		if err != nil {
			return nil, err
		}
		out.Set(spec.key, n)
	}
	if v, ok := raw.Get("max_cpu_jobs_per_host"); ok && v != nil {
		n, err := cfgInteger(v, "queue.max_cpu_jobs_per_host", 0, 1024)
		if err != nil {
			return nil, err
		}
		out.Set("max_cpu_jobs_per_host", n)
	}
	if v, ok := raw.Get("state_ttl_days"); ok && v != nil {
		n, err := cfgInteger(v, "queue.state_ttl_days", 0, 365)
		if err != nil {
			return nil, err
		}
		out.Set("state_ttl_days", n)
	}
	colocation, err := cfgBoolean(cfgGet(raw, "allow_colocation", true), "queue.allow_colocation")
	if err != nil {
		return nil, err
	}
	out.Set("allow_colocation", colocation)
	out.Set("setup", setup)
	out.Set("path_map", pathMap)
	out.Set("env", env)
	return out, nil
}

// Validate is validate(data): the normalized server list.
func Validate(data any) (*pyjson.Object, error) {
	cfg, err := cfgRequireMapping(data, "config")
	if err != nil {
		return nil, err
	}
	if err := cfgCheckFields(cfg, topFields, "config"); err != nil {
		return nil, err
	}
	enabled, err := cfgBoolean(cfgGet(cfg, "enabled", false), "enabled")
	if err != nil {
		return nil, err
	}
	defaultScope := ""
	if rawDS, ok := cfg.Get("default_scope"); ok && rawDS != nil {
		ds, err := cfgScope(rawDS, "default_scope")
		if err != nil {
			return nil, err
		}
		defaultScope = ds
	}
	defaultsRaw := cfg.Value("defaults")
	if !pyjson.Truthy(defaultsRaw) {
		defaultsRaw = pyjson.NewObject()
	}
	defaults, err := cfgRequireMapping(defaultsRaw, "defaults")
	if err != nil {
		return nil, err
	}
	if err := cfgCheckFields(defaults, defaultFields, "defaults"); err != nil {
		return nil, err
	}
	defaultPort, err := cfgInteger(cfgGet(defaults, "port", int64(22)), "defaults.port", 1, 65535)
	if err != nil {
		return nil, err
	}
	defaultUser, err := cfgUser(cfgGet(defaults, "user", ""), "defaults.user")
	if err != nil {
		return nil, err
	}
	defaultTimeout, err := cfgInteger(cfgGet(defaults, "timeout_seconds", int64(8)), "defaults.timeout_seconds", 1, 60)
	if err != nil {
		return nil, err
	}
	serversRaw := cfg.Value("servers")
	if serversRaw == nil {
		serversRaw = []any{}
	}
	list, ok := serversRaw.([]any)
	if !ok {
		return nil, cfgErr("servers must be a list")
	}
	if len(list) > MaxServers {
		return nil, cfgErr("at most %d servers can be configured", MaxServers)
	}
	servers := []any{}
	seen := map[string]bool{}
	for i, raw := range list {
		label := fmt.Sprintf("servers[%d]", i+1)
		item, err := cfgRequireMapping(raw, label)
		if err != nil {
			return nil, err
		}
		if err := cfgCheckFields(item, serverFields, label); err != nil {
			return nil, err
		}
		n, err := cfgName(item.Value("name"), label+".name")
		if err != nil {
			return nil, err
		}
		if seen[n] {
			return nil, cfgErr("duplicate server name %s", pyjson.Repr(n))
		}
		seen[n] = true
		backend := "ssh_gpu"
		hasBackend := false
		if rawB, ok := item.Get("backend"); ok && rawB != nil {
			b, err := cfgText(rawB, label+".backend", 40, false)
			if err != nil {
				return nil, err
			}
			if !cfgContains(validBackends, b) {
				return nil, cfgErr("%s.backend must be one of %s", label, strings.Join(validBackends, ", "))
			}
			backend = b
			hasBackend = true
		}
		var hasGPU bool
		var gpuVal bool
		if rawG, ok := item.Get("gpu"); ok && rawG != nil {
			g, err := cfgBoolean(rawG, label+".gpu")
			if err != nil {
				return nil, err
			}
			gpuVal = g
			hasGPU = true
		}
		var bcObj *pyjson.Object
		if rawBC, ok := item.Get("backend_config"); ok && rawBC != nil {
			bc, err := cfgBackendConfig(backend, rawBC, label+".backend_config")
			if err != nil {
				return nil, err
			}
			bcObj = bc
		} else if backend == "external_script" {
			return nil, cfgErr("%s.backend_config.script is required for external_script backend", label)
		}
		isLocal := backend == "local_exec" || backend == "external_script" || backend == "worker_tunnel" ||
			(backend == "slurm" && bcObj != nil && pyjson.Truthy(bcObj.Value("local")))
		var h string
		if isLocal && (!item.Has("host") || item.Value("host") == nil || item.Value("host") == "") {
			h = "localhost"
		} else {
			h, err = cfgHost(item.Value("host"), label+".host")
			if err != nil {
				return nil, err
			}
		}
		port, err := cfgInteger(cfgGet(item, "port", defaultPort), label+".port", 1, 65535)
		if err != nil {
			return nil, err
		}
		u, err := cfgUser(cfgGet(item, "user", defaultUser), label+".user")
		if err != nil {
			return nil, err
		}
		timeout, err := cfgInteger(cfgGet(item, "timeout_seconds", defaultTimeout), label+".timeout_seconds", 1, 60)
		if err != nil {
			return nil, err
		}
		tg, err := cfgTags(item.Value("tags"), label+".tags")
		if err != nil {
			return nil, err
		}
		note, err := cfgText(cfgGet(item, "note", ""), label+".note", 200, true)
		if err != nil {
			return nil, err
		}
		en, err := cfgBoolean(cfgGet(item, "enabled", true), label+".enabled")
		if err != nil {
			return nil, err
		}
		var hasNoDispatch, noDispatchVal bool
		if rawND, ok := item.Get("no_dispatch"); ok && rawND != nil {
			nd, err := cfgBoolean(rawND, label+".no_dispatch")
			if err != nil {
				return nil, err
			}
			noDispatchVal = nd
			hasNoDispatch = true
		}
		var scopeVal string
		if rawScope, ok := item.Get("scope"); ok && rawScope != nil {
			sv, err := cfgScope(rawScope, label+".scope")
			if err != nil {
				return nil, err
			}
			scopeVal = sv
		}
		var projectsVal []any
		hasProjects := false
		if rawProjs, ok := item.Get("projects"); ok && rawProjs != nil {
			pv, err := cfgProjects(rawProjs, label+".projects")
			if err != nil {
				return nil, err
			}
			projectsVal = pv
			hasProjects = true
		}
		var ownerVal string
		if rawOwner, ok := item.Get("owner"); ok && rawOwner != nil {
			ov, err := cfgOwner(rawOwner, label+".owner")
			if err != nil {
				return nil, err
			}
			ownerVal = ov
		}
		var allowedUsersVal []any
		hasAllowedUsers := false
		if rawUsers, ok := item.Get("allowed_users"); ok && rawUsers != nil {
			uv, err := cfgIdentifierList(rawUsers, label+".allowed_users", "usernames")
			if err != nil {
				return nil, err
			}
			allowedUsersVal = uv
			hasAllowedUsers = true
		}
		var allowedTeamsVal []any
		hasAllowedTeams := false
		if rawTeams, ok := item.Get("allowed_teams"); ok && rawTeams != nil {
			tv, err := cfgIdentifierList(rawTeams, label+".allowed_teams", "team names or ids")
			if err != nil {
				return nil, err
			}
			allowedTeamsVal = tv
			hasAllowedTeams = true
		}
		srvObj := pyjson.NewObject(
			"name", n, "host", h, "port", port, "user", u, "tags", tg, "note", note,
			"enabled", en, "timeout_seconds", timeout)
		if hasNoDispatch {
			srvObj.Set("no_dispatch", noDispatchVal)
		}
		if hasBackend {
			srvObj.Set("backend", backend)
		}
		if hasGPU {
			srvObj.Set("gpu", gpuVal)
		}
		if bcObj != nil {
			srvObj.Set("backend_config", bcObj)
		}
		if scopeVal != "" {
			srvObj.Set("scope", scopeVal)
		}
		if hasProjects {
			srvObj.Set("projects", projectsVal)
		}
		if ownerVal != "" {
			srvObj.Set("owner", ownerVal)
		}
		if hasAllowedUsers {
			srvObj.Set("allowed_users", allowedUsersVal)
		}
		if hasAllowedTeams {
			srvObj.Set("allowed_teams", allowedTeamsVal)
		}
		servers = append(servers, srvObj)
	}
	q, err := cfgQueue(cfg.Value("queue"))
	if err != nil {
		return nil, err
	}
	out := pyjson.NewObject(
		"enabled", enabled,
		"defaults", pyjson.NewObject("port", defaultPort, "user", defaultUser, "timeout_seconds", defaultTimeout),
		"servers", servers,
		"queue", q,
	)
	if defaultScope != "" {
		out.Set("default_scope", defaultScope)
	}
	return out, nil
}
