// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Per-user custom display names (aliases) for devices shown in the Home / MyBoard
// Monitor Deck (T-0275):
//
//   GET  /api/me/device-aliases
//   POST /api/me/device-aliases   {device_id, alias} or {aliases: {id: label}}
//
// Stored atomically in <Root>/.device-aliases.json keyed by lower-cased user name
// (or "local" in loopback mode). Empty alias deletes the override so the device
// reverts to its default label.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	deviceAliasesPath = "/api/me/device-aliases"
	deviceAliasesFile = ".device-aliases.json"
	maxDeviceAliases  = 200
	maxDeviceIDLen    = 200
	maxDeviceAliasLen = 80
)

var deviceAliasesGoOnly = []PortedRoute{
	{"goonly:exact:" + deviceAliasesPath, "GET,HEAD,POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, deviceAliasesGoOnly...) }

var deviceAliasesMu sync.Mutex

func (c *reqCtx) deviceAliasUserKey() string {
	u := strings.ToLower(strings.TrimSpace(c.actor()))
	if u == "" {
		return "local"
	}
	return u
}

func (c *reqCtx) deviceAliasesFilePath() string {
	if c == nil || c.app == nil || strings.TrimSpace(c.app.Root) == "" {
		return ""
	}
	return filepath.Join(c.app.Root, deviceAliasesFile)
}

func readDeviceAliasesStoreLocked(path string) map[string]map[string]string {
	out := map[string]map[string]string{}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return out
	}
	var parsed map[string]map[string]string
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
		return out
	}
	return parsed
}

func writeDeviceAliasesStoreLocked(path string, data map[string]map[string]string) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".device-aliases-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func cleanDeviceAliasID(raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > maxDeviceIDLen {
		return "", false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return id, true
}

func cleanDeviceAliasLabel(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	runes := []rune(s)
	if len(runes) > maxDeviceAliasLen {
		s = strings.TrimSpace(string(runes[:maxDeviceAliasLen]))
	}
	return s, true
}

func (c *reqCtx) userDeviceAliases() map[string]string {
	path := c.deviceAliasesFilePath()
	userKey := c.deviceAliasUserKey()
	deviceAliasesMu.Lock()
	defer deviceAliasesMu.Unlock()
	store := readDeviceAliasesStoreLocked(path)
	src := store[userKey]
	out := make(map[string]string, len(src))
	for k, v := range src {
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

func deviceAliasesPyObj(m map[string]string) *pyjson.Object {
	obj := pyjson.NewObject()
	for k, v := range m {
		if k != "" && v != "" {
			obj.Set(k, v)
		}
	}
	return obj
}

func (c *reqCtx) deviceAliasesGet() error {
	if c.app.Auth() != nil && strings.TrimSpace(c.actor()) == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	aliases := c.userDeviceAliases()
	c.ok(pyjson.NewObject("aliases", deviceAliasesPyObj(aliases)))
	return nil
}

func (c *reqCtx) deviceAliasesPost(body *pyjson.Object) error {
	if c.app.Auth() != nil && strings.TrimSpace(c.actor()) == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	if body == nil {
		return apiErr(400, "JSON body required", "INVALID_BODY")
	}
	updates := map[string]string{}
	if body.Has("device_id") {
		id, ok := cleanDeviceAliasID(pyjson.Str(body.Value("device_id")))
		if !ok {
			return apiErr(400, "Invalid device_id", "INVALID_DEVICE_ID")
		}
		var rawAlias string
		if v := body.Value("alias"); v != nil {
			s, ok := v.(string)
			if !ok {
				return apiErr(400, "alias must be a string or null", "INVALID_ALIAS")
			}
			rawAlias = s
		}
		label, ok := cleanDeviceAliasLabel(rawAlias)
		if !ok {
			return apiErr(400, "Invalid alias", "INVALID_ALIAS")
		}
		updates[id] = label
	} else if rawMap, ok := body.Value("aliases").(*pyjson.Object); ok && rawMap != nil {
		for _, k := range rawMap.Keys() {
			id, ok := cleanDeviceAliasID(k)
			if !ok {
				return apiErr(400, "Invalid device_id", "INVALID_DEVICE_ID")
			}
			var rawAlias string
			if v := rawMap.Value(k); v != nil {
				s, ok := v.(string)
				if !ok {
					return apiErr(400, "alias must be a string or null", "INVALID_ALIAS")
				}
				rawAlias = s
			}
			label, ok := cleanDeviceAliasLabel(rawAlias)
			if !ok {
				return apiErr(400, "Invalid alias", "INVALID_ALIAS")
			}
			updates[id] = label
		}
	} else {
		return apiErr(400, "device_id or aliases required", "INVALID_BODY")
	}

	path := c.deviceAliasesFilePath()
	userKey := c.deviceAliasUserKey()
	deviceAliasesMu.Lock()
	defer deviceAliasesMu.Unlock()
	store := readDeviceAliasesStoreLocked(path)
	cur := store[userKey]
	if cur == nil {
		cur = map[string]string{}
	}
	for id, label := range updates {
		if label == "" {
			delete(cur, id)
		} else {
			cur[id] = label
		}
	}
	if len(cur) > maxDeviceAliases {
		return apiErr(400, "Too many device aliases", "TOO_MANY_ALIASES")
	}
	if len(cur) == 0 {
		delete(store, userKey)
	} else {
		store[userKey] = cur
	}
	if err := writeDeviceAliasesStoreLocked(path, store); err != nil {
		return err
	}
	c.ok(pyjson.NewObject("aliases", deviceAliasesPyObj(cur)))
	return nil
}
